# Homelab Starship palettes

These MIT-licensed Pult palettes adapt the effective Starship palettes found
on the maintainer's machines on 2026-12-10. The catalog build includes them by
default, using the same name as both the theme ID and display name. Search with
`pult search homelab` or apply one directly, such as `pult apply kvant`.

| File | Theme ID |
|---|---|
| `almaz.json` | `almaz` |
| `nuc.json` | `nuc` |
| `dozor.json` | `dozor` |
| `kvant.json` | `kvant` |
| `sputnik.json` | `sputnik` |
| `soyuz.json` | `soyuz` |

Starship defines named prompt colors, not a complete terminal palette, so
each file expands the source palette's `color_*` names into Pult roles by
name: `color_bg0` is base/background, `color_bg1` mantle, `color_black`
crust and ANSI 0, `color_pane` surface0, `color_bg3` surface1, `color_dim`
overlay1 and ANSI 8, and `color_fg1` text/foreground and ANSI 7/15. The
accent names map the same way: red, green, yellow and blue keep their
names, `color_aqua` is teal and ANSI 6, `color_orange` is peach and
ANSI 11, `color_purple` is mauve and ANSI 13, green and magenta fill their
ANSI slots, and `color_pink` is the pink role and ANSI 9 — except in
the `soyuz` palette, where `color_pink` duplicates `color_purple`, so the pink role
takes `color_magenta` instead. ANSI 10 is `color_green_bright`.
Roles no prompt name covers (flamingo, maroon, sky, sapphire, lavender,
rosewater, surface2, overlay0/2 and the subtexts) are derived by Pult from
these anchored values, so apps such as btop, which theme by role, use the
prompt's own colours for the roles they share rather than guesses.

The catalog build imports the JSON files from this directory. For example:

```bash
pult apply -dry-run kvant
pult apply kvant
```

## Source

For the four palettes from Linux servers, the active Starship palettes come from
a generated `~/.config/estate-terminal/starship.toml`. The older
`~/.config/starship.toml` files are not active there. The other two palettes
come from `~/.config/starship.toml`. The original Starship configuration files
were not changed.
