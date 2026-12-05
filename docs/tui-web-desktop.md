# TUI, Web UI (`fmm web`) & Native Desktop App (`fmm-desktop`)

FMM offers three interactive interfaces on top of the exact same CLI core and caches.

---

## 1. Interactive Terminal UI (`fmm` / `fmm tui`)

Run `fmm` (or `fmm tui`) for a Prism-style split-pane Bubble Tea terminal interface. All keys below can be remapped in `config.json` or Nix Home Manager.

| Context | Default Key | Config Action | Description |
|---|---|---|---|
| **Global** | `Tab` | `switch_pane` | Switch focus between Modpacks pane and Right pane |
| | `1`–`5` | `tab_installed` .. `tab_deps` | Jump directly to Installed, Portal, Health, Settings, or Deps |
| | `[` / `]` | `tab_prev`, `tab_next` | Cycle right-pane tabs |
| | `?` | `help` | Show active keybindings overlay |
| | `q` / `Ctrl+C` | `quit` | Quit FMM |
| **Modpacks Pane** | `j`/`k` or `↑`/`↓` | `down` / `up` | Select modpack |
| | `n` / `c` / `d` | `new_pack`, `clone_pack`, `delete_pack` | Create / Clone / Delete modpack |
| | `s` / `P` / `D` | `snapshot_pack`, `pool_manager`, `diagnose` | CoW Snapshots / Pool & Storage / Crash Log Analyzer |
| | `i` / `e` | `import`, `export` | Import (dir/save/pack/mod-list) / Export pack |
| | `a` / `L` | `activate_pack`, `launch_pack` | Activate pack / Launch Factorio |
| **1 Installed** | `Space` / `Enter` | `toggle_mod` | Enable / Disable mod (syncs `mod-list.json` live) |
| | `/` | `filter` | Live filter installed mods |
| | `p` / `w` / `b` | `pin_mod`, `why_mod`, `rollback_mod` | Pin version / Why installed / Rollback version |
| | `a` / `u` / `f` | `add_local`, `update_mods`, `fix_deps` | Add local mod / Pre-update changelog & update / Fix deps |
| | `r` / `d` | `refresh`, `remove_mod` | Rescan `mods/` / Remove mod |
| **2 Portal** | `/` / `S` / `s` | `filter`, `sync_portal`, `cycle_sort` | Offline SQLite search / Sync catalog / Cycle sort |
| | `Enter` / `i` | `install_mod` | Install selected mod + transitive dependencies |
| **3 Health** | `f` / `r` | `fix_deps`, `refresh` | Auto-fix missing/disabled deps / Re-run check |
| **4 Settings** | `Space` / `Enter` | `edit_setting` | Toggle bool or edit value in `mod-settings.dat` |
| | `/` / `s` / `d` | `filter`, `cycle_scope`, `reset_setting` | Filter / Cycle scope / Reset to default |
| **5 Deps** | `/` / `f` / `Enter` | `filter`, role filter, drill-in | Interactive dependency explorer for 400+ mod packs |

---

## 2. Built-in Localhost Web UI (`fmm web`)

Embedded directly inside the single pure-Go `fmm` AIO binary (zero external runtime dependencies):

```bash
# Start on http://127.0.0.1:4777 and open your browser
fmm web

# Custom port, headless, or disable disk thumbnail caching for this session
fmm web --addr 127.0.0.1:8080 --no-open --no-thumb-cache
```

## 3. Native Desktop App (`fmm-desktop`)

Wraps the exact same Svelte 5 + TypeScript UI and Go backend in a native **Wails v2** window (zero open TCP ports — all JSON API calls and live progress events run in-process over native Wails IPC):

```bash
# Run directly (or install via Nix `programs.fmm.desktop.enable = true`)
fmm-desktop

# Optional: open WebKit DevTools & log IPC calls
FMM_DESKTOP_DEBUG=1 fmm-desktop
```

### Shared Web & Desktop Features
- **Prism-style native desktop UI**: top toolbar (`Add Instance` with New / Import File or Save / Import `mods/` Folder tabs, `Instances`, `Discover`, `Pool & Folders`, `Settings`), sortable & collapsible instance groups with **drag-to-group** and **right-click context menus**, custom pack images (`Change Icon` — stored per pack as `<pack>/icon.<ext>`), live running indicators with **Kill** process control, automatic **Playtime** & **Last Played** tracking, right-hand vertical action sidebar (`Launch ▾`, `Kill`, `Activate`, `Edit`, `Factorio Log`, `Notes`, `Change Group`, `Change Icon`, `Folder ▾`, `Export`, `Sync to Save`, `Compare`, `Check Updates`, `Snapshot`, `Copy`, `Isolated Saves`, `Delete`, `Create Shortcut ▾`), and an Edit Instance workspace (`Mods` with **drag-and-drop local `.zip`** & dev-dir symlink support, `Saves`, `Factorio Log`, `Notes`, `Instance` options with per-pack `factorio_binary` / launch wrapper / launch args & Factorio version switcher, `Deps Graph`, `Snapshots`, `Mod Settings`, `Crash & Health` with interactive binary-search Crash Bisect).
- **Dedicated Saves Tab (`Edit → Saves`)**: lists all isolated or global Factorio `.zip` saves with live mod-list compatibility checks (missing, disabled, extra, and version-mismatched mods), 1-click **Launch into Save** (`--load-game`), **Sync Pack**, timestamped **Backup**, and **Delete**.
- **OS Launcher Shortcuts (`Create Shortcut`)**: generates a native Linux `.desktop` entry (Application Menu or Desktop, using your pack's custom icon), macOS `.command`, or Windows `.bat` wired to `fmm pack launch <id>`.
- **Custom Theming**: 7 built-in presets (`prism`, `catppuccin-mocha`, `gruvbox`, `nord`, `tokyo-night`, `factorio`, `oled`) plus 12 live custom color pickers (`web.theme` & `web.theme_colors`), persisted immediately to mutable `<data_dir>/state.json` (even on read-only NixOS configs) with 1-click Nix snippet export.
- **Per-Pack Factorio Logs & Instance Notes**: every FMM launch captures Factorio stdout/stderr into a dedicated `<pack>/logs/launch-*.log` (retaining the last 12 launches, with live follow, search, error/warning filter, and automatic Crash Analyzer integration), alongside Markdown-capable per-pack **Notes** stored in `pack.json`.
- **Discover Mod Portal, Tags, Batch Queue & Version Picker**: filter the Mod Portal by real Factorio categories, popular **Tags** (`Logistics`, `Trains`, `Planets`, `Combat`, `Circuits`, `Power`, `Storage`, `Mining`, `Manufacturing`, `Blueprints`, `QoL`, etc.), and Factorio game version (`Pack`, `All`, `2.1`, `2.0`, `1.1`, `1.0`); queue multiple mods into the **Install Queue** for a single batch install; and pick or switch to any specific mod release version (`mod@version`) straight from the inspector's **Versions** tab or version dropdown.
- **Virtualized lists for massive packs**: handles 440+ mods and 3,000+ `mod-settings.dat` entries with `<5ms` tab switching, Compact/Cozy density (`web.compact`), UI zoom (`Ctrl`+`+`/`-`/`0` or `web.ui_scale`), and floating multi-select Bulk Action Bar.
- **Offline-first cached thumbnails & cached Markdown descriptions**: extracts `thumbnail.png` straight from installed mod `.zip`/folders (0 API calls), caches Mod Portal thumbnails locally (`web.cache_thumbnails`), and caches full descriptions permanently in SQLite `mod_details` (manual `↻` refresh only).
- **Configurable Auto-Sync** (`auto_sync_catalog`, `auto_sync_interval_hours`, `cache_ttl_hours`) — automatically keeps the SQLite catalog fresh without unnecessary API calls.
- **Interactive HTML5 Canvas dependency graph** with pan/zoom/click inspector, role filters, and 1-click stray library cleanup.
- **Nix-aware Settings & Theming page**: displays all active settings, lets you switch/customize themes live, and generates a copyable `programs.fmm` NixOS/Home Manager snippet when `config.json` is managed by Nix.
