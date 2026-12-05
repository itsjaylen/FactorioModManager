# Configuration & Keybinds Reference

Config file locations:
- **Linux**: `~/.config/fmm/config.json` (respects `XDG_CONFIG_HOME`)
- **macOS**: `~/Library/Application Support/fmm/config.json` (or `$XDG_CONFIG_HOME/fmm/config.json`)
- **Windows**: `%APPDATA%\fmm\config.json`

Mutable runtime state (`active_pack`) is stored separately in `<data_dir>/state.json` so NixOS/Home Manager can safely manage `config.json` as a read-only symlink.

> **Tip:** In `config.json` and Nix (`programs.fmm.settings`), `retention`, `compression`, `web`, `desktop`, and `keybinds` are **nested objects/attrsets** (`snake_case`). In the CLI (`fmm config set <key> <value>`), they use flat `kebab-case` keys.

---

## Managing Config via CLI

```bash
fmm config init                              # Write full default config.json
fmm config show                              # Inspect active settings & credentials
fmm config set --help                        # List all configurable keys

fmm config set link-mode reflink             # CoW reflinks (Btrfs/XFS/APFS)
fmm config set workers 10                    # Parallel downloads, scans & updates
fmm config set auto-sync-catalog true        # Auto-sync SQLite catalog when empty/stale
fmm config set auto-sync-interval-hours 0    # 0 = startup only; >0 = periodic background sync
fmm config set web-compact true              # Compact 46px mod rows in Web/Desktop UI
fmm config set desktop-start-state maximised # normal | maximised | fullscreen
```

### Customizing Keybinds

```bash
fmm config keybinds                          # List all 30+ TUI keybind actions
fmm config set-keybind launch_pack P ctrl+l  # Multiple keys per action ("space" for spacebar)
fmm config set-keybind toggle_mod space enter
fmm config reset-keybinds
```

---

## Core & Auto-Sync Options

| JSON / Nix (`settings.*`) | CLI (`fmm config set`) | Default | Description |
|---|---|---|---|
| `data_dir` | `data-dir` | OS data dir (`~/.local/share/fmm`) | Stores modpacks, `pool/`, `cache.db`, `thumbnails/`, and `state.json`. |
| `factorio_data_dir` | `factorio-data-dir` | Auto-detected | Factorio user data directory (`mods/` and `player-data.json`). |
| `factorio_binary` | `factorio-binary` | Auto-detected | Factorio executable used by `pack launch` and built-in DLC detection. |
| `launch_wrapper` | `launch-wrapper` | `""` (`auto`) | Launch wrapper: `""`/`auto` (auto-uses `steam-run` on NixOS & handles Factorio 2.1's `#!/bin/bash` shim), `direct`, `steam` (`-applaunch 427520`), or custom command / env prefix (e.g. `gamemoderun steam-run`, `LD_PRELOAD=...`, `mangohud %command%`). |
| `factorio_version` | `factorio-version` | Auto-detected (`"2.0"`) | Default target Factorio major.minor version (e.g. `"2.1"`). |
| `username` / `token` | `username` / `token` | Read from `player-data.json` | Factorio Mod Portal credentials for downloading mods. |
| `cache_ttl_hours` | `cache-ttl-hours` | `24` | Hours before the SQLite Mod Portal catalog cache is considered stale. |
| `auto_sync_catalog` | `auto-sync-catalog` | `true` | Auto-sync the SQLite Mod Portal catalog on startup when empty or expired (0 API calls when fresh). |
| `auto_sync_interval_hours` | `auto-sync-interval-hours` | `0` | Optional periodic background sync interval (hours) while `fmm web` or `fmm-desktop` stays open (`0` = startup check only). |
| `link_mode` | `link-mode` | `"auto"` | Pool/pack link strategy: `auto`, `reflink`, `hardlink`, `symlink`, or `copy`. |
| `concurrency` | `workers` | `6` | Parallel worker count (`1`–`32`) for downloads, imports, snapshots, and optimization. |
| `auto_backup_on_activate` | `auto-backup` | `true` | Back up an existing unmanaged Factorio `mods/` folder before first activation. |
| `auto_sync_settings_back` | `auto-sync-settings` | `true` | In `copy` mode, sync edited `mod-settings.dat` back before switching packs. |
| `default_space_age` | `default-space-age` | `true` | Enable Space Age DLC built-ins on newly created packs. |
| `default_isolated_saves` | `default-isolated-saves` | `false` | Give new packs Steam Cloud-safe isolated `saves/` via `--config` on launch. |
| `default_portal_sort` | `default-portal-sort` | `"downloads"` | Default Portal sort: `downloads`, `updated`, `score`, or `name`. |
| `auto_resolve_deps` | `auto-resolve-deps` | `true` | Automatically resolve transitive dependencies on install. |

### Launch Modes (`launch_wrapper`, Per-Pack Overrides & `--via`)

You can configure a global default launch method in `launch_wrapper`, set per-pack `launch_wrapper` / extra `launch_args` overrides in **Edit → Instance** (`pack.json`), or override per launch via `fmm pack launch <pack> --via <mode>` or the **Launch ▾** dropdown in the Web/Desktop UI:

| Mode | Command Used | Best For |
|---|---|---|
| `""` / `"auto"` *(default)* | On NixOS: `steam-run <factorio> --mod-directory ...` (with `SteamAppId=427520`); falls back to sibling native binary (`../x64_/factorio` / `../arm64/factorio`), `bash` on `PATH`, or `steam -applaunch 427520` | Instant launch with zero Steam popup, full FHS graphics/audio/Steam libs, and handles Factorio 2.1's `#!/bin/bash` shim automatically. |
| `"steam"` | `steam -applaunch 427520 --mod-directory ...` | Full Steam Overlay, Steam Input, Steam Cloud sync, and Steam Library Launch Options (note: Steam may prompt to confirm custom arguments). |
| `"direct"` / `"none"` | Native Factorio binary directly (still resolves `bin/x64_/factorio` if `/bin/bash` is missing) | Lowest overhead when host libs / `nix-ld` are configured directly. |
| Custom string | e.g. `"gamemoderun steam-run"`, `"LD_PRELOAD=/path/libmimalloc.so"`, or `"mangohud %command% --fullscreen"` | Custom wrappers and leading `KEY=VAL` env vars (env-only values still auto-combine with `steam-run` on NixOS). |

---

## Retention & Snapshot Options (`settings.retention.*`)

| JSON / Nix (`retention.*`) | CLI (`fmm config set`) | Default | Description |
|---|---|---|---|
| `enabled` | `retention-enabled` | `true` | Retain superseded mod versions in `pool/` for instant single-mod rollbacks. |
| `days` | `retention-days` | `30` | Days to protect superseded versions from `fmm pool prune`. |
| `max_versions_per_mod` | `retention-max-versions` | `5` | Maximum historical versions tracked per mod per pack. |
| `max_snapshots` | `retention-max-snapshots` | `15` | Maximum CoW snapshots retained per pack (oldest trimmed automatically). |
| `auto_snapshot_on_update` | `retention-auto-snapshot` | `true` | Automatically create a `pre-update` CoW snapshot before `pack update`. |
| `auto_prune` | `retention-auto-prune` | `false` | Automatically prune expired unreferenced pool zips after `pack update`. |

---

## Compression & Cold Dedup Options (`settings.compression.*`)

| JSON / Nix (`compression.*`) | CLI (`fmm config set`) | Default | Description |
|---|---|---|---|
| `enabled` | `compression-enabled` | `true` | Master toggle for lossless optimization and cold version deduplication. |
| `mode` | `compression-mode` | `"auto"` | `auto` (`oxipng` if available, else `DEFLATE-9`), `zip`, `oxipng`, or `off`. |
| `level` | `compression-level` | `2` | `oxipng` optimization effort (`1`–`6`). |
| `min_size_mb` | `compression-min-size-mb` | `1` | Skip optimizing/deduping archives smaller than this size in MiB. |
| `min_savings_percent` | `compression-min-savings` | `2` | Minimum percentage (`1`–`90`) required to replace an archive; zips never grow. |
| `auto_optimize_on_ingest` | `compression-auto-optimize` | `false` | Auto-optimize newly downloaded zips on ingest. |
| `cold_dedup` | `compression-cold-dedup` | `true` | Deduplicate shared inner files across ≥2 inactive/retained versions into `pool/blobs/`. |
| `auto_cold_dedup` | `compression-auto-dedup` | `false` | Auto cold-dedup superseded inactive versions after `pack update`. |
| `oxipng_path` | `compression-oxipng-path` | `""` (auto) | Optional custom path to `oxipng` (bundled in releases & Nix wrapper). |

---

## Web UI & Shared UI Options (`settings.web.*`)

| JSON / Nix (`web.*`) | CLI (`fmm config set`) | Default | Description |
|---|---|---|---|
| `addr` | `web-addr` | `"127.0.0.1:4777"` | Default listen address for `fmm web`. |
| `open_browser` | `web-open-browser` | `true` | Automatically open your browser when running `fmm web`. |
| `cache_thumbnails` | `web-cache-thumbnails` | `true` | Cache extracted/portal mod thumbnails on disk in `<data_dir>/thumbnails/`. |
| `show_thumbnails` | `web-show-thumbnails` | `true` | Render mod icons in Installed Mods, Discover Portal, and Inspector. |
| `thumbnail_cache_mb` | `web-thumbnail-cache-mb` | `150` | Soft disk budget in MiB for cached thumbnails (oldest evicted first). |
| `compact` | `web-compact` | `false` | Default to compact 34px single-line mod rows instead of 48px cozy rows. |
| `ui_scale` | `web-ui-scale` | `100` | Default UI scale percentage (`75`–`130`; adjustable with `Ctrl +/-/0`). |
| `theme` | `web-theme` | `"prism"` | Built-in UI theme preset: `prism`, `catppuccin-mocha`, `gruvbox`, `nord`, `tokyo-night`, `factorio`, or `oled` (UI changes also persist in `<data_dir>/state.json` on NixOS). |
| `theme_colors` | *(JSON / Nix / Settings UI)* | `{}` | Optional hex color overrides (`bg`, `surface`, `well`, `elevated`, `hover`, `border`, `divider`, `text`, `muted`, `accent`, `accent_text`, `secondary`). |

---

## Desktop App Options (`settings.desktop.*`)

| JSON / Nix (`desktop.*`) | CLI (`fmm config set`) | Default | Description |
|---|---|---|---|
| `width` | `desktop-width` | `1120` | Initial desktop window width in logical pixels. |
| `height` | `desktop-height` | `720` | Initial desktop window height in logical pixels. |
| `start_state` | `desktop-start-state` | `"normal"` | Initial window state: `normal`, `maximised`, or `fullscreen`. |
| `frameless` | `desktop-frameless` | `false` | Hide OS window titlebar and borders. |
| `disable_dmabuf_renderer` | `desktop-disable-dmabuf` | `true` | Automatically set `WEBKIT_DISABLE_DMABUF_RENDERER=1` on Linux Wayland to prevent blank WebKitGTK windows. |
| `clear_wayland_hints` | `desktop-clear-wayland-hints` | `true` | Clear GTK max-size geometry hints so Wayland tiling compositors tile and fullscreen edge-to-edge without gaps. |
| `debug_inspector` | `desktop-debug-inspector` | `false` | Open WebKit DevTools inspector on startup (or set `FMM_DESKTOP_DEBUG=1`). |

---

## TUI Keybind Actions & Environment Variables

### TUI Keybind Actions (`settings.keybinds.*` / `programs.fmm.keybinds.*`)
- **Global**: `quit` (`q`, `ctrl+c`), `help` (`?`), `switch_pane` (`tab`), `tab_prev` (`[`), `tab_next` (`]`), `tab_installed` (`1`), `tab_portal` (`2`), `tab_health` (`3`), `tab_settings` (`4`), `tab_deps` (`5`)
- **Navigation**: `up` (`k`, `up`), `down` (`j`, `down`), `left` (`h`, `left`), `right` (`l`, `right`), `filter` (`/`)
- **Packs Pane**: `new_pack` (`n`), `clone_pack` (`c`), `import` (`i`), `export` (`e`), `activate_pack` (`a`), `launch_pack` (`L`), `delete_pack` (`d`, `x`), `snapshot_pack` (`s`), `pool_manager` (`P`), `refresh` (`r`)
- **Installed Mods**: `toggle_mod` (` `, `enter`), `pin_mod` (`p`), `why_mod` (`w`), `add_local` (`a`), `update_mods` (`u`), `fix_deps` (`f`), `rollback_mod` (`b`), `remove_mod` (`d`, `x`)
- **Portal Browser**: `install_mod` (`enter`, `i`), `sync_portal` (`S`), `cycle_sort` (`s`)
- **Settings**: `edit_setting` (` `, `enter`), `cycle_scope` (`s`), `reset_setting` (`d`, `x`)

### Environment Variables

| Variable | Description |
|---|---|
| `FMM_CONFIG` | Override path to `config.json`. |
| `FMM_DATA_DIR` | Override `data_dir` (packs, pool, SQLite cache, thumbnails, `state.json`). |
| `FACTORIO_USERNAME` | Override Factorio Mod Portal username. |
| `FACTORIO_TOKEN` | Override Factorio Mod Portal service token. |
| `FMM_DESKTOP_DEBUG` | Set to `1` to enable debug logging & WebKit DevTools in `fmm-desktop`. |
| `XDG_CONFIG_HOME` / `XDG_DATA_HOME` | Standard XDG base directories on Linux. |
