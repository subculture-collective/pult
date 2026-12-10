// Command catalog-build builds the zstd-compressed catalog.db from the
// sources in catalog/sources.json. It runs in CI; see
// docs/reference/catalog-schema.md.
package main

import (
	"crypto/sha256"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"git.subcult.tv/subculture-collective/pult/internal/catalog"
)

func main() {
	manifest := flag.String("manifest", "catalog/sources.json", "sources manifest")
	src := flag.String("src", ".cache/catalog-src", "directory holding one checkout per source")
	out := flag.String("out", ".cache/catalog.db.zst", "output file")
	fetch := flag.Bool("fetch", false, "check out the pinned sources into -src first (needs git and network)")
	flag.Parse()
	if err := run(*manifest, *src, *out, *fetch); err != nil {
		fmt.Fprintln(os.Stderr, "catalog-build:", err)
		os.Exit(1)
	}
}

func run(manifestPath, src, out string, fetch bool) error {
	m, err := catalog.ReadManifest(manifestPath)
	if err != nil {
		return err
	}
	if fetch {
		if err := catalog.Fetch(m, src); err != nil {
			return err
		}
	}
	if err := stageLocalSources(m, manifestPath, src); err != nil {
		return err
	}
	f, err := os.CreateTemp(".", ".catalog-build-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	st, err := catalog.Build(m, src, io.MultiWriter(f, h))
	if err == nil {
		err = f.Chmod(0o644)
	}
	if err == nil {
		err = f.Close()
	}
	if err != nil {
		f.Close()
		return err
	}
	if err := os.Rename(f.Name(), out); err != nil {
		return err
	}
	fmt.Printf("%s sha256 %x\nthemes %d: %d bundled, %d listed without colors; %d nonfree left out; %d ports\n",
		out, h.Sum(nil), st.Themes, st.Bundled, st.Listed, st.Excluded, st.Ports)
	return nil
}

func stageLocalSources(m catalog.Manifest, manifestPath, root string) error {
	for _, source := range m.Sources {
		if source.LocalPath == "" {
			continue
		}
		from := filepath.Clean(filepath.Join(filepath.Dir(manifestPath), source.LocalPath))
		to := filepath.Join(root, source.ID)
		if err := os.RemoveAll(to); err != nil {
			return err
		}
		if err := filepath.WalkDir(from, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(from, path)
			if err != nil {
				return err
			}
			if rel == "." {
				return nil
			}
			target := filepath.Join(to, rel)
			if entry.IsDir() {
				return os.MkdirAll(target, 0o755)
			}
			if !entry.Type().IsRegular() {
				return fmt.Errorf("local catalog source %s contains a non-regular file", path)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			return os.WriteFile(target, data, 0o644)
		}); err != nil {
			return fmt.Errorf("catalog: stage local source %s: %w", source.ID, err)
		}
	}
	return nil
}
