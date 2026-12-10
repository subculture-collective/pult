# Homelab Starship palettes

These MIT-licensed Pult palettes adapt the effective Starship palettes found
on homelab hosts on 2026-12-10. The catalog build includes them by default, using
the host name as both the theme ID and display name. Search with `pult search
homelab` or apply one directly, such as `pult apply dozor`.

| File | Theme ID | Host | Starship palette |
|---|---|---|---|
| `almaz.json` | `almaz` | Almaz | `kvant-almaz` |
| `nuc.json` | `nuc` | NUC | `kvant-nuc` |
| `dozor.json` | `dozor` | Dozor | `kvant-tty` |
| `kvant.json` | `kvant` | Kvant | `omarchy` |
| `sputnik.json` | `sputnik` | Sputnik | `omarchy` |
| `soyuz.json` | `soyuz` | Soyuz | `kvant-soyuz` |

Starship defines named prompt colors, not a complete terminal ANSI palette.
The files map those names into Pult's required ANSI slots: black, red, green,
yellow, blue, magenta, cyan and foreground fill ANSI 0–7; dim fills ANSI 8;
available named bright/accent colors fill ANSI 9–14; foreground fills ANSI 15.
The background and foreground use the host palette's `color_bg0` and
`color_fg1`. Pult derives its other color roles from those values.

The catalog build imports the JSON files from this directory. For example:

```bash
pult apply -dry-run dozor
pult apply dozor
```

The scan also reached Kuznya and Surfcult; neither had a Starship executable or
configuration. Buran timed out over SSH, so its configuration was not checked.

## Source

On Almaz, NUC, Dozor and Kvant, the active Starship palettes come from
Estate Config's generated `~/.config/estate-terminal/starship.toml`. The older
`~/.config/starship.toml` files are not active there. Sputnik and Soyuz use
`~/.config/starship.toml`. The original Starship configuration files were not
changed.
