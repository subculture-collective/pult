package apply

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"go.yaml.in/yaml/v3"

	"git.subcult.tv/subculture-collective/pult/internal/changes"
	"git.subcult.tv/subculture-collective/pult/internal/color"
	"git.subcult.tv/subculture-collective/pult/internal/owner"
	"git.subcult.tv/subculture-collective/pult/internal/registry"
	"git.subcult.tv/subculture-collective/pult/internal/render"
)

// fakeSys answers version probes, records every command, and fails the
// commands listed in fail.
type fakeSys struct {
	versions map[string]string
	running  map[string]bool
	fail     map[string]bool
	ran      [][]string
	answers  map[string]string // joined argv -> output
}

func (f *fakeSys) LookPath(name string) (string, error) {
	if _, ok := f.versions[name]; ok {
		return "/usr/bin/" + name, nil
	}
	return "", errors.New("not found")
}

func (f *fakeSys) Run(argv []string) ([]byte, error) {
	f.ran = append(f.ran, argv)
	if out, ok := f.answers[strings.Join(argv, " ")]; ok {
		return []byte(out), nil
	}
	if f.fail[argv[0]] {
		return []byte("bad color"), errors.New("exit status 1")
	}
	if len(argv) == 2 && (argv[1] == "--version" || argv[1] == "-V") {
		return []byte(f.versions[argv[0]]), nil
	}
	return nil, nil
}

func (f *fakeSys) Running(name string) bool { return f.running[name] }

func (f *fakeSys) ranCommand(prefix ...string) bool {
	return slices.ContainsFunc(f.ran, func(a []string) bool { return len(a) >= len(prefix) && slices.Equal(a[:len(prefix)], prefix) })
}

type world struct {
	t    *testing.T
	home string
	sys  *fakeSys
	opts Options
}

// configs is a fixture home with a config for each of the eight M1 apps.
var configs = map[string]string{
	".config/Code/User/settings.json":  "{\n  // mine\n  \"editor.fontSize\": 14,\n}\n",
	".config/kitty/kitty.conf":         "font_size 12\n",
	".config/ghostty/config":           "font-size = 12\n",
	".config/alacritty/alacritty.toml": "[window]\nopacity = 0.9\n",
	".config/tmux/tmux.conf":           "set -g mouse on\n",
	".config/starship.toml":            "add_newline = false\n",
	".config/lazygit/config.yml":       "gui:\n  showIcons: true\n",
	".config/yazi/theme.toml":          "[mgr]\ncwd = { fg = \"#ffffff\" }\n",
	".config/btop/btop.conf":           "color_theme = \"Default\"\ntheme_background = True\n",
	".config/helix/config.toml":        "[editor]\nline-number = \"relative\"\n",
	".config/cava/config":              "[general]\nframerate = 60\n\n[color]\ngradient = 0\n",
	".config/eza/theme.yml":            "# mine\nfilenames:\n  Cargo.toml: {icon: {glyph: C}}\n",
	".config/foot/foot.ini":            "[main]\nfont=monospace:size=11\n",
	".config/lsd/config.yaml":          "icons:\n  when: never\n",
	".config/zellij/config.kdl":        "// mine\nmouse_mode true\ntheme \"dracula\"\n",
	".config/bat/config":               "# mine\n--style=plain\n",
	".gitconfig":                       "[user]\n\tname = U\n[delta]\n\tsyntax-theme = Dracula\n\tline-numbers = true\n",
}

func newWorld(t *testing.T, extra map[string]string) *world {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, home: home, sys: &fakeSys{
		versions: map[string]string{
			"code": "1.108.0\n0123456789abcdef\nx64", "obsidian": "1.11.0",
			"kitty": "kitty 0.49.2 created by Kovid Goyal", "ghostty": "Ghostty 1.2.3", "alacritty": "alacritty 0.15.1",
			"tmux": "tmux 3.8", "starship": "starship 1.27.0", "lazygit": "commit=x, version=0.66.2, os=linux",
			"yazi": "Yazi\n    Version: 26.9.1", "btop": "btop version: \x1b[1m1.4.7\x1b[0m",
			"helix": "helix 25.07.1 (a05c151b)", "cava": "cava 1.0.0", "foot": "foot version: 1.28.0 (Sep 08 2026)", "lsd": "lsd 1.2.0", "zellij": "zellij 0.45.1", "delta": "delta 0.20.1", "fish": "fish, version 4.9.3", "wezterm": "wezterm 20260716-195552-76b606ec", "batcat": "bat 0.26.1 (979ba22)", "eza": "eza - A modern, maintained replacement for ls\nv0.23.5 [+git]", "subcult": "subcult 0.0.0", "fzf": "0.74.5 (c0a193e0)", "gtk-launch": "gtk-launch 3.24.52", "gtk4-launch": "gtk4-launch 4.24.1", "kreadconfig6": "kreadconfig6 6.31.0", "swayimg": "swayimg version 5.7.\nhttps://github.com/artemsen/swayimg",
		},
		running: map[string]bool{"kitty": true, "btop": true},
		fail:    map[string]bool{},
	}}
	for rel, content := range configs {
		w.write(rel, content)
	}
	w.write("Vaults/Notes/.obsidian/appearance.json", "{\"baseFontSize\":16}\n")
	vaults, err := json.Marshal(map[string]any{"vaults": map[string]any{"notes": map[string]any{"path": filepath.Join(home, "Vaults/Notes")}}})
	if err != nil {
		t.Fatal(err)
	}
	w.write(".config/obsidian/obsidian.json", string(vaults))
	for rel, content := range extra {
		w.write(rel, content)
	}
	vars := map[string]string{"HOME": home, "XDG_CONFIG_HOME": filepath.Join(home, ".config")}
	getenv := func(k string) string { return vars[k] }
	reg, err := registry.Load(os.DirFS("../../registry"), "")
	if err != nil {
		t.Fatal(err)
	}
	return w.with(reg, getenv)
}

func (w *world) with(reg *registry.Registry, getenv func(string) string) *world {
	w.t.Helper()
	store, err := changes.Open(filepath.Join(w.home, ".local/state/pult"))
	if err != nil {
		w.t.Fatal(err)
	}
	det, err := owner.New(owner.Env{Root: w.home, Home: w.home, Getenv: getenv,
		LookPath: func(string) (string, error) { return "", errors.New("no chezmoi") },
		Run:      func([]string) ([]byte, error) { return nil, errors.New("not run") }})
	if err != nil {
		w.t.Fatal(err)
	}
	w.opts = Options{Home: w.home, Root: w.home, Platform: registry.Linux, Getenv: getenv, Registry: reg,
		Templates: os.DirFS("../../templates"), Store: store, Owners: det, Sys: w.sys,
		Meta: changes.Meta{Theme: "catppuccin-mocha", PultVersion: "test"}}
	return w
}

func (w *world) write(rel, content string) {
	w.t.Helper()
	p := filepath.Join(w.home, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) read(rel string) string {
	w.t.Helper()
	b, err := os.ReadFile(filepath.Join(w.home, rel))
	if err != nil {
		w.t.Fatal(err)
	}
	return string(b)
}

// snapshot is every file under home except Pult's own state.
func (w *world) snapshot() map[string]string {
	out := map[string]string{}
	filepath.Walk(w.home, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() || strings.Contains(p, "/.local/state/pult/") {
			return nil
		}
		rel, _ := filepath.Rel(w.home, p)
		b, _ := os.ReadFile(p)
		out[rel] = string(b)
		return nil
	})
	return out
}

func mocha(t *testing.T) Theme {
	t.Helper()
	p := color.Palette{color.Background: color.MustHex("#1e1e2e"), color.Foreground: color.MustHex("#cdd6f4"),
		color.Cursor: color.MustHex("#f5e0dc")}
	for i, h := range []string{"#45475a", "#f38ba8", "#a6e3a1", "#f9e2af", "#89b4fa", "#f5c2e7", "#94e2d5", "#a6adc8",
		"#585b70", "#f37799", "#89d88b", "#ebd391", "#74a8fc", "#f2aede", "#6bd7ca", "#bac2de"} {
		p[color.ANSIRoles[i]] = color.MustHex(h)
	}
	full, _, err := color.Derive(p)
	if err != nil {
		t.Fatal(err)
	}
	return Theme{render.Theme{Name: "Catppuccin Mocha", Slug: "catppuccin-mocha", Author: "Catppuccin", Appearance: "dark"}, full}
}

// TestApplyAndUninstallAllApps is the end-to-end check for the eight M1
// apps: plan without writing, apply, inspect each config, uninstall back
// to the original bytes.
func TestApplyAndUninstallAllApps(t *testing.T) {
	w := newWorld(t, nil)
	original := w.snapshot()
	plan, err := Prepare(w.opts, mocha(t))
	if err != nil {
		t.Fatal(err)
	}
	if got := w.snapshot(); !equal(got, original) {
		t.Fatal("Prepare changed files")
	}
	for _, ap := range plan.Apps {
		if !slices.Contains(ap.Entry.Platforms, registry.Linux) {
			continue // macOS-only apps have their own tests
		}
		if ap.Skip != "" || len(ap.Edits) == 0 || len(ap.Diffs) != len(ap.Edits) {
			t.Errorf("%s: skip %q, %d edits, %d diffs", ap.ID, ap.Skip, len(ap.Edits), len(ap.Diffs))
		}
	}
	if len(plan.Omarchy) != 0 {
		t.Error("Omarchy edits without Omarchy")
	}

	res, err := Execute(w.opts, plan)
	if err != nil {
		t.Fatal(err)
	}
	if res.Tx.Status != "complete" {
		t.Fatalf("status %s: %s", res.Tx.Status, res.Tx.Error)
	}
	cfg := filepath.Join(w.home, ".config")

	if got := w.read(".config/kitty/kitty.conf"); got != "font_size 12\ninclude pult.conf\n" {
		t.Errorf("kitty.conf = %q", got)
	}
	if !strings.Contains(w.read(".config/kitty/pult.conf"), "background              #1e1e2e") {
		t.Error("kitty theme file not rendered")
	}
	if got := w.read(".config/ghostty/config"); got != "font-size = 12\nconfig-file = ?pult.ghostty\n" {
		t.Errorf("ghostty config = %q", got)
	}
	var alacritty struct{ General struct{ Import []string } }
	if err := toml.Unmarshal([]byte(w.read(".config/alacritty/alacritty.toml")), &alacritty); err != nil ||
		!slices.Equal(alacritty.General.Import, []string{filepath.Join(cfg, "alacritty/pult.toml")}) {
		t.Errorf("alacritty general.import = %v, %v", alacritty.General.Import, err)
	}
	if got := w.read(".config/tmux/tmux.conf"); got != "set -g mouse on\nsource-file -q \""+filepath.Join(cfg, "tmux/pult.conf")+"\"\n" {
		t.Errorf("tmux.conf = %q", got)
	}
	var starship struct {
		AddNewline bool                         `toml:"add_newline"`
		Palette    string                       `toml:"palette"`
		Palettes   map[string]map[string]string `toml:"palettes"`
	}
	if err := toml.Unmarshal([]byte(w.read(".config/starship.toml")), &starship); err != nil ||
		starship.Palette != "pult" || starship.Palettes["pult"]["red"] != "#f38ba8" {
		t.Errorf("starship = %+v, %v", starship, err)
	}
	var lazygit map[string]map[string]any
	if err := yaml.Unmarshal([]byte(w.read(".config/lazygit/config.yml")), &lazygit); err != nil ||
		lazygit["gui"]["showIcons"] != true || lazygit["gui"]["theme"] == nil {
		t.Errorf("lazygit = %v, %v", lazygit, err)
	}
	if got := w.read(".config/yazi/theme.toml"); !strings.Contains(got, "[flavor]\ndark = \"pult\"\nlight = \"pult\"\n") {
		t.Errorf("yazi theme.toml = %q", got)
	}
	if !strings.Contains(w.read(".config/yazi/flavors/pult.yazi/flavor.toml"), "[mgr]") {
		t.Error("yazi flavor not rendered")
	}
	if got := w.read(".config/btop/btop.conf"); got != "color_theme = \"catppuccin-mocha\"\ntheme_background = True\n" {
		t.Errorf("btop.conf = %q", got)
	}
	if !strings.Contains(w.read(".config/btop/themes/catppuccin-mocha.theme"), `theme[main_bg]="#1e1e2e"`) {
		t.Error("btop theme not rendered")
	}

	if got := w.read(".config/helix/config.toml"); got != "theme = \"pult\"\n\n[editor]\nline-number = \"relative\"\n" {
		t.Errorf("helix config.toml = %q", got)
	}
	if !strings.Contains(w.read(".config/helix/themes/pult.toml"), `base = "#1e1e2e"`) {
		t.Error("helix theme not rendered")
	}
	if got := w.read(".config/cava/config"); !strings.Contains(got, "[color]\ngradient = 0\ntheme = \"pult\"\n") || !strings.HasPrefix(got, "[general]\nframerate = 60\n") {
		t.Errorf("cava config = %q", got)
	}
	if !strings.Contains(w.read(".config/cava/themes/pult"), "gradient_color_1 = '#94e2d5'") {
		t.Error("cava theme not rendered")
	}
	var eza map[string]any
	if got := w.read(".config/eza/theme.yml"); !strings.HasPrefix(got, "# mine\nfilenames:\n") || yaml.Unmarshal([]byte(got), &eza) != nil || eza["filekinds"] == nil || eza["filenames"] == nil {
		t.Errorf("eza theme.yml = %q", got)
	}

	if got := w.read(".config/foot/foot.ini"); got != "include="+filepath.Join(cfg, "foot/pult.ini")+"\n[main]\nfont=monospace:size=11\n" {
		t.Errorf("foot.ini = %q", got)
	}
	if !strings.Contains(w.read(".config/foot/pult.ini"), "[colors-dark]\ncursor=1e1e2e f5e0dc\nbackground=1e1e2e\n") {
		t.Error("foot theme not rendered for 1.26+")
	}
	var lsd map[string]map[string]any
	if err := yaml.Unmarshal([]byte(w.read(".config/lsd/config.yaml")), &lsd); err != nil || lsd["color"]["theme"] != "custom" || lsd["icons"]["when"] != "never" {
		t.Errorf("lsd config = %v, %v", lsd, err)
	}
	if got := w.read(".config/lsd/colors.yaml"); !strings.Contains(got, "\nuser: [") || !strings.Contains(got, "  conflicted: [") {
		t.Error("lsd colors not rendered")
	}

	if got := w.read(".config/zellij/config.kdl"); got != "// mine\nmouse_mode true\ntheme \"pult\"\n" {
		t.Errorf("zellij config.kdl = %q", got)
	}
	if !strings.Contains(w.read(".config/zellij/themes/pult.kdl"), "    pult {\n") {
		t.Error("zellij theme not rendered")
	}
	if got := w.read(".config/bat/config"); got != "# mine\n--style=plain\n--theme=\"ansi\"\n" {
		t.Errorf("bat config = %q", got)
	}

	if got := w.read(".gitconfig"); got != "[user]\n\tname = U\n[delta]\n\tsyntax-theme = ansi\n\tline-numbers = true\n" {
		t.Errorf(".gitconfig = %q", got)
	}
	if !strings.Contains(w.read(".config/fish/conf.d/pult.fish"), "set -g fish_color_command ") {
		t.Error("fish colors not rendered")
	}
	if !strings.Contains(w.read(".config/wezterm/colors/pult.toml"), "name = \"Pult\"") {
		t.Error("wezterm scheme not rendered")
	}

	// Validators ran with real paths; reloads ran for running apps only.
	if !w.sys.ranCommand("tmux", "-L", "pult-validate") || !w.sys.ranCommand("kitty", "+runpy") || !w.sys.ranCommand("foot", "--check-config", "-c", filepath.Join(cfg, "foot/foot.ini")) ||
		!w.sys.ranCommand("zellij", "--config", filepath.Join(cfg, "zellij/themes/pult.kdl"), "setup", "--check") || !w.sys.ranCommand("batcat", "--version") ||
		!w.sys.ranCommand("fish", "--no-execute", filepath.Join(cfg, "fish/conf.d/pult.fish")) || !w.sys.ranCommand("git", "config", "--file", filepath.Join(w.home, ".gitconfig"), "--list") {
		t.Errorf("validators not run: %v", w.sys.ran)
	}
	if !w.sys.ranCommand("pkill", "-USR1", "-x", "kitty") || !w.sys.ranCommand("pkill", "-USR2", "-x", "btop") {
		t.Errorf("reloads not run: %v", w.sys.ran)
	}
	if w.sys.ranCommand("tmux", "source-file") {
		t.Error("tmux reloaded although not running")
	}
	for _, a := range w.sys.ran {
		if strings.Contains(strings.Join(a, " "), "{") {
			t.Errorf("unsubstituted placeholder in %v", a)
		}
	}

	// A second apply of the same theme changes nothing.
	plan2, err := Prepare(w.opts, mocha(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, ap := range plan2.Apps {
		if len(ap.Edits) != 0 {
			t.Errorf("%s: second apply has edits: %v", ap.ID, ap.Diffs)
		}
	}

	if _, conflicts, err := Uninstall(w.opts, false); err != nil || len(conflicts) != 0 {
		t.Fatalf("Uninstall: %v %v", conflicts, err)
	}
	if got := w.snapshot(); !equal(got, original) {
		for k := range union(got, original) {
			if got[k] != original[k] {
				t.Errorf("after uninstall %s = %q, want %q", k, got[k], original[k])
			}
		}
	}
}

func TestValidationFailureKeepsOtherApps(t *testing.T) {
	w := newWorld(t, nil)
	w.sys.fail["kitty"] = true
	plan, err := Prepare(w.opts, mocha(t))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Execute(w.opts, plan)
	if err != nil {
		t.Fatal(err)
	}
	if res.Tx.Status != "failed" || !strings.Contains(res.Tx.Error, "bad color") {
		t.Errorf("tx = %s %q", res.Tx.Status, res.Tx.Error)
	}
	if w.read(".config/kitty/kitty.conf") != "font_size 12\n" {
		t.Error("kitty not restored")
	}
	if w.sys.ranCommand("pkill", "-USR1", "-x", "kitty") {
		t.Error("kitty reloaded after failing validation")
	}
	if !strings.Contains(w.read(".config/btop/btop.conf"), "catppuccin-mocha") {
		t.Error("btop lost its change")
	}
}

func TestOwnedConfigNeedsConfirmation(t *testing.T) {
	for _, confirm := range []bool{false, true} {
		t.Run(fmt.Sprint("confirm=", confirm), func(t *testing.T) {
			w := newWorld(t, map[string]string{"dotfiles/kitty/.config/kitty/kitty.conf": "font_size 12\n"})
			os.RemoveAll(filepath.Join(w.home, ".config/kitty"))
			if err := os.Symlink("../dotfiles/kitty/.config/kitty", filepath.Join(w.home, ".config/kitty")); err != nil {
				t.Fatal(err)
			}
			var asked []string
			w.opts.Confirm = func(app string, o owner.Owner) bool { asked = append(asked, app+" "+o.Record()); return confirm }
			plan, err := Prepare(w.opts, mocha(t))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(asked, []string{"kitty stow"}) {
				t.Fatalf("asked %v", asked)
			}
			if _, err := Execute(w.opts, plan); err != nil {
				t.Fatal(err)
			}
			got := w.read("dotfiles/kitty/.config/kitty/kitty.conf")
			if confirm != strings.Contains(got, "include pult.conf") {
				t.Errorf("confirm=%v: dotfiles kitty.conf = %q", confirm, got)
			}
			if fi, err := os.Lstat(filepath.Join(w.home, ".config/kitty")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
				t.Error("stow link replaced")
			}
		})
	}
}

func TestOmarchy(t *testing.T) {
	w := newWorld(t, map[string]string{
		".local/share/omarchy/version":            "4.5\n",
		".local/state/omarchy/current/theme.name": "subcult-minimal\n",
		".config/kitty/kitty.conf":                "include ~/.local/state/omarchy/current/theme/kitty.conf\n",
	})
	original := w.snapshot()
	plan, err := Prepare(w.opts, mocha(t))
	if err != nil {
		t.Fatal(err)
	}
	kitty := plan.Apps[slices.IndexFunc(plan.Apps, func(a AppPlan) bool { return a.ID == "kitty" })]
	if !strings.HasPrefix(kitty.Skip, "Omarchy themes it") {
		t.Errorf("kitty skip = %q", kitty.Skip)
	}
	if _, err := Execute(w.opts, plan); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(w.read(".config/omarchy/themes/pult-catppuccin-mocha/colors.toml"), `background = "#1e1e2e"`) {
		t.Error("Omarchy theme not written")
	}
	if !w.sys.ranCommand("omarchy-theme-set", "pult-catppuccin-mocha") {
		t.Errorf("no switch: %v", w.sys.ran)
	}
	if w.read(".config/kitty/kitty.conf") != original[".config/kitty/kitty.conf"] {
		t.Error("Omarchy-owned kitty.conf was edited")
	}

	// omarchy-theme-set would have recorded the new theme.
	w.write(".local/state/omarchy/current/theme.name", "pult-catppuccin-mocha\n")
	w = w.with(w.opts.Registry, w.opts.Getenv)
	if _, _, err := Uninstall(w.opts, false); err != nil {
		t.Fatal(err)
	}
	if !w.sys.ranCommand("omarchy-theme-set", "subcult-minimal") {
		t.Errorf("no switch back: %v", w.sys.ran)
	}
	if _, err := os.Stat(filepath.Join(w.home, ".config/omarchy/themes/pult-catppuccin-mocha/colors.toml")); !os.IsNotExist(err) {
		t.Error("Omarchy theme not removed")
	}
}

func TestNotInstalledAndUnknownVersion(t *testing.T) {
	w := newWorld(t, nil)
	delete(w.sys.versions, "ghostty")
	w.sys.versions["yazi"] = "Yazi 0.3.0"
	plan, err := Prepare(w.opts, mocha(t))
	if err != nil {
		t.Fatal(err)
	}
	skips := map[string]string{}
	for _, ap := range plan.Apps {
		skips[ap.ID] = ap.Skip
	}
	if skips["ghostty"] != "not installed" || !strings.HasPrefix(skips["yazi"], "manual setup") {
		t.Errorf("skips = %v", skips)
	}
}

func equal(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func union(a, b map[string]string) map[string]bool {
	out := map[string]bool{}
	for k := range a {
		out[k] = true
	}
	for k := range b {
		out[k] = true
	}
	return out
}

// TestSubarchyLayeredDefaults: a user file that already includes
// Pult's file, in its own spelling, is left as it is and only the owned
// file is written; a config that is a Subarchy default is never edited.
func TestSubarchyLayeredDefaults(t *testing.T) {
	w := newWorld(t, map[string]string{
		".config/kitty/kitty.conf":                 "# Subarchy overrides\ninclude ~/.config/kitty/pult.conf\n",
		"etc/os-release":                           "ID=subarchy\n",
		"usr/share/subcult/default/btop/btop.conf": "color_theme = \"pult\"\n",
	})
	os.Remove(filepath.Join(w.home, ".config/btop/btop.conf"))
	if err := os.Symlink(filepath.Join(w.home, "usr/share/subcult/default/btop/btop.conf"), filepath.Join(w.home, ".config/btop/btop.conf")); err != nil {
		t.Fatal(err)
	}
	w = w.with(w.opts.Registry, w.opts.Getenv)
	plan, err := Prepare(w.opts, mocha(t))
	if err != nil {
		t.Fatal(err)
	}
	apps := map[string]AppPlan{}
	for _, ap := range plan.Apps {
		apps[ap.ID] = ap
	}
	if k := apps["kitty"]; k.Skip != "" || len(k.Edits) != 1 || k.Edits[0].Path != filepath.Join(w.home, ".config/kitty/pult.conf") {
		t.Errorf("kitty plan: skip %q, edits %+v", k.Skip, k.Edits)
	}
	if b := apps["btop"]; !strings.HasPrefix(b.Skip, "Subarchy default, left alone") {
		t.Errorf("btop skip = %q", b.Skip)
	}
	if !w.opts.Owners.System().Subarchy {
		t.Error("Subarchy not detected")
	}
	if _, err := Execute(w.opts, plan); err != nil {
		t.Fatal(err)
	}
	if got := w.read(".config/kitty/kitty.conf"); got != "# Subarchy overrides\ninclude ~/.config/kitty/pult.conf\n" {
		t.Errorf("kitty.conf edited: %q", got)
	}
	if !strings.Contains(w.read(".config/kitty/pult.conf"), "#1e1e2e") {
		t.Error("owned file not written")
	}
}

func TestIncludesFile(t *testing.T) {
	const f = "/home/u/.config/kitty/pult.conf"
	for cfg, want := range map[string]bool{
		"include pult.conf\n":                                  true,
		"include ~/.config/kitty/pult.conf\n":                  true,
		"config-file = ?pult.conf\n":                           true,
		"source-file -q \"/home/u/.config/kitty/pult.conf\"\n": true,
		"# include pult.conf\n":                                false,
		"include my-pult.conf\n":                               false,
		"include pult.conf.bak\n":                              false,
		"include=/home/u/.config/kitty/pult.conf\n":            true,
		"source ~/.config/kitty/pult.conf\n":                   true,
		"bind T source-file ~/.config/kitty/pult.conf\n":       false,
		"// include pult.conf\n":                               false,
		"font_family pult.conf\n":                              false,
		"":                                                     false,
	} {
		if got := includesFile([]byte(cfg), f); got != want {
			t.Errorf("includesFile(%q) = %v, want %v", cfg, got, want)
		}
	}
}

// validateFails fails kitty's validator but answers everything else.
type validateFails struct{ *fakeSys }

func (v validateFails) Run(argv []string) ([]byte, error) {
	if slices.Contains(argv, "+runpy") {
		v.ran = append(v.ran, argv)
		return []byte("unknown option"), errors.New("exit status 1")
	}
	return v.fakeSys.Run(argv)
}

// TestUpgrades: after an apply, doctor's check reports apps whose version
// changed, whether apply would now choose another integration, and the
// validator's verdict on the current files.
func TestUpgrades(t *testing.T) {
	w := newWorld(t, nil)
	plan, err := Prepare(w.opts, mocha(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Execute(w.opts, plan); err != nil {
		t.Fatal(err)
	}
	if ups, err := Upgrades(w.opts); err != nil || len(ups) != 0 {
		t.Fatalf("no upgrades yet: %+v %v", ups, err)
	}
	w.sys.versions["yazi"] = "Yazi 25.2.11"             // before [mgr]: manual
	w.sys.versions["kitty"] = "kitty 0.50.1 created by" // validator runs
	w.sys.versions["tmux"] = "tmux 3.9"                 // validator runs
	w.sys.versions["lazygit"] = "version=0.67.0"        // no validator
	ups, err := Upgrades(w.opts)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Upgrade{}
	for _, u := range ups {
		got[u.App] = u
	}
	if len(got) != 4 {
		t.Fatalf("upgrades = %+v", ups)
	}
	if y := got["yazi"]; y.Was != "26.9.1" || y.Now != "25.2.11" || y.WasIntegration != "owned (>=25.5.28)" || y.NowIntegration != "manual" {
		t.Errorf("yazi = %+v", y)
	}
	if k := got["kitty"]; k.WasIntegration != "include" || k.NowIntegration != "include" || !k.Validated || k.ValidateErr != nil {
		t.Errorf("kitty = %+v", k)
	}
	if !w.sys.ranCommand("kitty", "+runpy") {
		t.Error("kitty's validator did not run")
	}
	if l := got["lazygit"]; l.Validated || l.Was != "0.66.2" || l.Now != "0.67.0" {
		t.Errorf("lazygit = %+v", l)
	}
	w.opts.Sys = validateFails{w.sys}
	ups, _ = Upgrades(w.opts)
	for _, u := range ups {
		if u.App == "kitty" && (u.ValidateErr == nil || !strings.Contains(u.ValidateErr.Error(), "unknown option")) {
			t.Errorf("failing validator: %+v", u)
		}
	}
	// After uninstall nothing is themed, so nothing is reported.
	if _, _, err := Uninstall(w.opts, false); err != nil {
		t.Fatal(err)
	}
	if ups, _ := Upgrades(w.opts); len(ups) != 0 {
		t.Errorf("after uninstall: %+v", ups)
	}
}

// TestITerm2 applies on macOS: the Dynamic Profile is written as a whole
// file Pult owns, parses as JSON, and uninstall removes it.
func TestITerm2(t *testing.T) {
	w := newWorld(t, nil)
	w.opts.Platform = registry.MacOS
	if err := os.MkdirAll(filepath.Join(w.home, "Applications/iTerm.app"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := w.snapshot()
	plan, err := Prepare(w.opts, mocha(t))
	if err != nil {
		t.Fatal(err)
	}
	var ap AppPlan
	for _, a := range plan.Apps {
		if a.ID == "iterm2" {
			ap = a
		}
	}
	profile := filepath.Join(w.home, "Library/Application Support/iTerm2/DynamicProfiles/pult.json")
	if ap.Skip != "" || len(ap.Edits) != 1 || ap.Edits[0].Path != profile {
		t.Fatalf("iterm2 plan = skip %q, %d edits %v", ap.Skip, len(ap.Edits), ap.Edits)
	}
	if _, err := Execute(w.opts, plan); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Profiles []map[string]any
	}
	if err := json.Unmarshal([]byte(w.read("Library/Application Support/iTerm2/DynamicProfiles/pult.json")), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Profiles) != 1 || doc.Profiles[0]["Name"] != "Pult" || doc.Profiles[0]["Background Color"] == nil {
		t.Errorf("profile = %v", doc.Profiles)
	}
	if _, _, err := Uninstall(w.opts, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(profile); !os.IsNotExist(err) {
		t.Error("uninstall left the profile")
	}
	after := w.snapshot()
	for k := range union(before, after) {
		if before[k] != after[k] {
			t.Errorf("%s changed: %q -> %q", k, before[k], after[k])
		}
	}
}

// TestStarshipCustomPaletteNames: a config whose format uses colour names
// from its own palette (color_bg3 and friends) keeps those names in
// palettes.pult, with their old values, instead of losing every style
// that referenced them. A second apply changes nothing, and uninstall
// restores the file.
func TestStarshipCustomPaletteNames(t *testing.T) {
	src := "palette = \"mine\"\nformat = \"[x](fg:color_bg3)\"\n\n[palettes.mine]\ncolor_bg3 = \"#45475a\"\ncolor_fg1 = \"#cdd6f4\"\nred = \"#000000\"\n"
	w := newWorld(t, map[string]string{".config/starship.toml": src})
	plan, err := Prepare(w.opts, mocha(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Execute(w.opts, plan); err != nil {
		t.Fatal(err)
	}
	got := w.read(".config/starship.toml")
	for _, want := range []string{
		"palette = \"pult\"",
		"color_bg3 = \"#45475a\"",
		"color_fg1 = \"#cdd6f4\"",
		"[palettes.mine]",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("starship config missing %q:\n%s", want, got)
		}
	}
	if !strings.Contains(got, "\nred = \"#f38ba8\"") {
		t.Errorf("red did not take the theme's value in palettes.pult:\n%s", got)
	}
	plan2, err := Prepare(w.opts, mocha(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, ap := range plan2.Apps {
		if ap.ID == "starship" && len(ap.Edits) != 0 {
			t.Errorf("second apply edits starship: %v", ap.Diffs)
		}
	}
	if _, _, err := Uninstall(w.opts, false); err != nil {
		t.Fatal(err)
	}
	if got := w.read(".config/starship.toml"); got != src {
		t.Errorf("after uninstall starship config = %q, want %q", got, src)
	}
}

// TestPreserveStarshipColorsRecoversDormantNames: when an earlier apply
// already switched palette to pult and orphaned custom names in another
// palette table, the next apply brings them back into palettes.pult.
func TestPreserveStarshipColorsRecoversDormantNames(t *testing.T) {
	before := []byte("palette = \"pult\"\n\n[palettes.mine]\ncolor_bg3 = \"#45475a\"\n\n[palettes.pult]\nred = \"#f38ba8\"\n")
	after := []byte("palette = \"pult\"\n\n[palettes.mine]\ncolor_bg3 = \"#45475a\"\n\n[palettes.pult]\nred = \"#ff0000\"\n")
	got, err := preserveStarshipColors(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "color_bg3 = \"#45475a\"") || strings.Count(string(got), "color_bg3") != 2 {
		t.Errorf("recovered config:\n%s", got)
	}
	// Idempotent: preserving again changes nothing.
	again, err := preserveStarshipColors(got, got)
	if err != nil || string(again) != string(got) {
		t.Errorf("second preserve changed the file (err %v):\n%s", err, again)
	}
}

// TestBtopPerThemeFiles: each applied theme gets its own btop theme file,
// selected by name, and earlier files stay behind when the theme switches.
// Every file Pult created stays in the change record, so uninstall removes
// them all and restores the config.
func TestBtopPerThemeFiles(t *testing.T) {
	w := newWorld(t, nil)
	w.opts.Wants = func(app string) bool { return app == "btop" }
	apply := func(th Theme) {
		t.Helper()
		plan, err := Prepare(w.opts, th)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Execute(w.opts, plan); err != nil {
			t.Fatal(err)
		}
	}
	apply(mocha(t))
	first := w.read(".config/btop/themes/catppuccin-mocha.theme")
	if got := w.read(".config/btop/btop.conf"); !strings.Contains(got, `color_theme = "catppuccin-mocha"`) {
		t.Errorf("btop.conf after first apply = %q", got)
	}
	other := mocha(t)
	other.Slug = "dracula"
	other.Name = "Dracula"
	other.Palette[color.Background] = color.MustHex("#282a36")
	other.Palette[color.Base] = color.MustHex("#282a36")
	apply(other)
	if got := w.read(".config/btop/themes/catppuccin-mocha.theme"); got != first {
		t.Errorf("switching themes rewrote the first btop theme:\n%s", got)
	}
	if got := w.read(".config/btop/themes/dracula.theme"); !strings.Contains(got, `theme[main_bg]="#282a36"`) {
		t.Errorf("dracula btop theme = %q", got)
	}
	if got := w.read(".config/btop/btop.conf"); !strings.Contains(got, `color_theme = "dracula"`) {
		t.Errorf("btop.conf after switch = %q", got)
	}
	if _, _, err := Uninstall(w.opts, false); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"dracula.theme", "catppuccin-mocha.theme"} {
		if _, err := os.Stat(filepath.Join(w.home, ".config/btop/themes", name)); !os.IsNotExist(err) {
			t.Errorf("uninstall left the %s theme file", name)
		}
	}
	if got := w.read(".config/btop/btop.conf"); got != "color_theme = \"Default\"\ntheme_background = True\n" {
		t.Errorf("btop.conf after uninstall = %q", got)
	}
}

// TestMacBinaryFallback: on macOS a binary missing from PATH is found in
// Homebrew's bin or in its .app bundle, and commands are rewritten to the
// full path; a binary PATH can find is left alone.
func TestMacBinaryFallback(t *testing.T) {
	w := newWorld(t, nil)
	w.opts.Platform = registry.MacOS
	root := w.t.TempDir()
	w.opts.Root = root
	kittyBin := filepath.Join(w.home, "Applications/kitty.app/Contents/MacOS/kitty")
	if err := os.MkdirAll(filepath.Dir(kittyBin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kittyBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	brewBin := filepath.Join(root, "opt/homebrew/bin/btop")
	if err := os.MkdirAll(filepath.Dir(brewBin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(brewBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	kitty, _ := w.opts.Registry.Get("kitty")
	btop, _ := w.opts.Registry.Get("btop")
	delete(w.sys.versions, "kitty")
	delete(w.sys.versions, "btop")
	if got := w.opts.resolveCommand([]string{"kitty", "+runpy", "x"}, kitty); got[0] != kittyBin {
		t.Errorf("kitty argv = %v, want %s first", got, kittyBin)
	}
	if got := w.opts.resolveCommand([]string{"btop", "--version"}, btop); got[0] != brewBin {
		t.Errorf("btop argv = %v, want %s first", got, brewBin)
	}
	// With the fake PATH answering, names are left as written.
	w.sys.versions["kitty"] = "kitty 0.49.2"
	if got := w.opts.resolveCommand([]string{"kitty", "--version"}, kitty); got[0] != "kitty" {
		t.Errorf("PATH-found kitty argv = %v, want unchanged", got)
	}
	if !w.opts.installed(btop) {
		t.Error("btop not detected via Homebrew fallback")
	}
	if !w.opts.installed(kitty) {
		t.Error("kitty not detected via .app bundle fallback")
	}
}

// TestTerminalApp: the profile file is written where the entry's comment
// tells the user to import it from, and uninstall removes it.
func TestTerminalApp(t *testing.T) {
	w := newWorld(t, nil)
	w.opts.Platform = registry.MacOS
	if err := os.MkdirAll(filepath.Join(w.home, "Applications/Terminal.app"), 0o755); err != nil {
		t.Fatal(err)
	}
	plan, err := Prepare(w.opts, mocha(t))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(w.home, "Library/Application Support/pult/terminal-app/pult.terminal")
	i := slices.IndexFunc(plan.Apps, func(a AppPlan) bool { return a.ID == "terminal-app" })
	if ap := plan.Apps[i]; ap.Skip != "" || len(ap.Edits) != 1 || ap.Edits[0].Path != file {
		t.Fatalf("terminal-app plan = skip %q, edits %v", ap.Skip, ap.Edits)
	}
	if _, err := Execute(w.opts, plan); err != nil {
		t.Fatal(err)
	}
	if got := w.read("Library/Application Support/pult/terminal-app/pult.terminal"); !strings.Contains(got, "<string>Pult</string>") {
		t.Errorf("profile:\n%s", got)
	}
	if _, _, err := Uninstall(w.opts, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("uninstall left the profile")
	}
}

// TestPort: a port flavor is downloaded from its pinned revision, checked
// against its hash, cached and installed; a bad hash or another theme falls
// back to the generated template.
func TestPort(t *testing.T) {
	w := newWorld(t, nil)
	port := []byte("theme[main_bg]=\"#000000\"\n")
	sum := sha256.Sum256(port)
	userDir := filepath.Join(w.home, "registry.d")
	w.write("registry.d/btop.yaml", `schema: 1
id: btop
integrations:
  - method: port
    url: https://github.com/catppuccin/btop
    revision: f437574b600f1c6d932627050b15ff5153b58fa3
    flavors:
      catppuccin-mocha: { path: themes/catppuccin_mocha.theme, sha256: `+hex.EncodeToString(sum[:])+` }
    target: themes/pult.theme
    select:
      format: ini
      set: { color_theme: pult }
  - method: owned
    template: btop/pult.theme.mustache
    target: themes/pult.theme
    select:
      format: ini
      set: { color_theme: pult }
`)
	reg, err := registry.Load(os.DirFS("../../registry"), userDir)
	if err != nil || len(reg.Problems) > 0 {
		t.Fatal(err, reg.Problems)
	}
	w.opts.Registry = reg
	w.opts.CacheDir = filepath.Join(w.home, ".cache/pult")
	var got []string
	serve := port
	// Only btop's downloads are recorded; helix has a port of its own.
	record := func(u string) {
		if strings.Contains(u, "/catppuccin/btop/") {
			got = append(got, u)
		}
	}
	w.opts.Get = func(u string) ([]byte, error) { record(u); return serve, nil }
	btop := func(th Theme) AppPlan {
		t.Helper()
		plan, err := Prepare(w.opts, th)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(plan.Apps, func(a AppPlan) bool { return a.ID == "btop" })
		return plan.Apps[i]
	}

	// A theme with a flavor uses the port.
	ap := btop(mocha(t))
	want := "https://raw.githubusercontent.com/catppuccin/btop/f437574b600f1c6d932627050b15ff5153b58fa3/themes/catppuccin_mocha.theme"
	if ap.Integration.Method != registry.Port || len(ap.Notes) != 0 || !slices.Equal(got, []string{want}) {
		t.Fatalf("port plan: %s %v, downloads %v", ap.Integration.Method, ap.Notes, got)
	}
	plan, _ := Prepare(w.opts, mocha(t))
	if _, err := Execute(w.opts, plan); err != nil {
		t.Fatal(err)
	}
	if w.read(".config/btop/themes/pult.theme") != string(port) || !strings.Contains(w.read(".config/btop/btop.conf"), `color_theme = "pult"`) {
		t.Error("port not installed and selected")
	}
	// Survey (doctor, list) reports the port for the active theme, from
	// the cache, without downloading.
	survey, _ := Survey(w.opts)
	if i := slices.IndexFunc(survey, func(a AppPlan) bool { return a.ID == "btop" }); survey[i].Integration.Method != registry.Port {
		t.Errorf("survey after a port apply: %s", survey[i].Integration.Method)
	}
	// The next plan uses the cache, without downloading.
	got = nil
	w.opts.Get = func(u string) ([]byte, error) { record(u); return nil, errors.New("offline") }
	if ap := btop(mocha(t)); ap.Integration.Method != registry.Port || len(got) != 0 {
		t.Errorf("cached port: %s, downloads %v", ap.Integration.Method, got)
	}

	// A download that does not match the pinned hash is not used.
	os.RemoveAll(w.opts.CacheDir)
	serve = []byte("tampered\n")
	w.opts.Get = func(u string) ([]byte, error) { return serve, nil }
	ap = btop(mocha(t))
	if ap.Integration.Method != registry.Owned || len(ap.Notes) != 1 || !strings.Contains(ap.Notes[0], "does not match its pinned SHA-256") {
		t.Errorf("tampered port: %s %v", ap.Integration.Method, ap.Notes)
	}
	// A theme without a flavor uses the template and downloads nothing.
	got = nil
	w.opts.Get = func(u string) ([]byte, error) { record(u); return port, nil }
	other := mocha(t)
	other.Slug = "dracula"
	if ap := btop(other); ap.Integration.Method != registry.Owned || len(ap.Notes) != 0 || len(got) != 0 {
		t.Errorf("other theme: %s %v %v", ap.Integration.Method, ap.Notes, got)
	}
	// Uninstall removes the port file like any other.
	if _, _, err := Uninstall(w.opts, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(w.home, ".config/btop/themes/pult.theme")); !os.IsNotExist(err) {
		t.Error("uninstall left the port file")
	}
}

// TestByteOrderMark: a config starting with a UTF-8 BOM keeps it in front,
// and the edit lands after it.
func TestByteOrderMark(t *testing.T) {
	w := newWorld(t, map[string]string{".config/kitty/kitty.conf": "\ufefffont_size 12\n", ".config/btop/btop.conf": "\ufeffcolor_theme = \"Default\"\n"})
	plan, err := Prepare(w.opts, mocha(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Execute(w.opts, plan); err != nil {
		t.Fatal(err)
	}
	if got := w.read(".config/kitty/kitty.conf"); got != "\ufefffont_size 12\ninclude pult.conf\n" {
		t.Errorf("kitty.conf = %q", got)
	}
	if got := w.read(".config/btop/btop.conf"); got != "\ufeffcolor_theme = \"catppuccin-mocha\"\n" {
		t.Errorf("btop.conf = %q", got)
	}
}

// TestFrameworkBackend: with Noctalia found, apply writes its palette file
// and switches to it, and uninstall switches back to the scheme before.
func TestFrameworkBackend(t *testing.T) {
	w := newWorld(t, map[string]string{".config/noctalia/config.toml": "[bar]\n"})
	w.sys.versions["noctalia"] = "noctalia 5.4.1"
	w.sys.answers = map[string]string{"noctalia msg color-scheme-get": "builtin Noctalia"}
	// owner.New scans for frameworks, so rebuild the options now that the
	// marker exists.
	reg := w.opts.Registry
	w = w.with(reg, w.opts.Getenv)
	plan, err := Prepare(w.opts, mocha(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Frameworks) != 1 || len(plan.Frameworks[0].Switch) != 1 {
		t.Fatalf("frameworks: %+v", plan.Frameworks)
	}
	if _, err := Execute(w.opts, plan); err != nil {
		t.Fatal(err)
	}
	if !w.sys.ranCommand("noctalia", "msg", "color-scheme-set", "custom", "pult-catppuccin-mocha") {
		t.Errorf("no switch: %v", w.sys.ran)
	}
	if !strings.Contains(w.read(".config/noctalia/palettes/pult-catppuccin-mocha.json"), `"version": 2`) {
		t.Error("palette file not written")
	}
	w.sys.answers["noctalia msg color-scheme-get"] = "custom pult-catppuccin-mocha"
	if _, _, err := Uninstall(w.opts, false); err != nil {
		t.Fatal(err)
	}
	if !w.sys.ranCommand("noctalia", "msg", "color-scheme-set", "builtin", "Noctalia") {
		t.Errorf("no switch back: %v", w.sys.ran)
	}
	if _, err := os.Stat(filepath.Join(w.home, ".config/noctalia/palettes/pult-catppuccin-mocha.json")); !os.IsNotExist(err) {
		t.Error("uninstall left the palette file")
	}
}
