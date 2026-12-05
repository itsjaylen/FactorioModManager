# FMM — Factorio ModPack Manager

A **Prism Launcher-style** external modpack manager for Factorio written in Go, offering a **CLI**, **Bubble Tea TUI**, embedded **Svelte 5 Web UI (`fmm web`)**, and optional native **Wails Desktop App (`fmm-desktop`)** — backed by a **SQLite-cached Mod Portal API**, **Copy-on-Write (CoW) snapshots**, **lossless archive compression & cold deduplication**, **external `mod-settings.dat` editing**, and first-class **NixOS / Home Manager / macOS / Windows** support.

---

## Highlights

- **Prism-Style Desktop & Web UI**: Grouped instance grid with custom pack images, drag-to-group, right-click context menus, live running indicators & `Kill` control, playtime & last-played tracking, `Create Shortcut` (`.desktop`/`.bat`/`.command`), vertical action sidebar (`Launch ▾` Auto/Steam/Direct, `Folder ▾`, `Export`, `Sync to Save`, `Compare`), dedicated **Saves** browser (mod-compatibility check + direct `--load-game` launch), per-pack Factorio logs, Markdown notes, interactive crash bisect, drag-and-drop local `.zip` mod installs, and 7 built-in + custom color themes.
- **Isolated Modpacks & Multi-Version Support**: Per-pack `mods/`, `mod-list.json`, `mod-settings.dat`, `logs/`, per-pack `factorio_binary` & launch wrapper/args overrides (run Factorio 1.1 alongside 2.1), and optional `--config` isolated `saves/` that never touch `~/.factorio/saves`.
- **Built for 400+ Mod Packs**: Virtualized UI lists, interactive Canvas dependency graph, stray library detection, cascade disable, crash log analyzer, `git bisect`-style crash bisector, and `<1ms` toggle presets.
- **Offline-First Caching**: SQLite Mod Portal catalog with configurable auto-sync, Factorio version + category + tag filters, batch install queue, per-mod release version picker, permanently cached Markdown descriptions, local `thumbnail.png` extraction & disk cache, and negative-cached 404s for private/local dev mods.
- **Zero-Waste Storage**: Shared Mod Cache Pool with CoW reflinks/hardlinks, lossless `oxipng` + `DEFLATE-9` optimization, cold file-level blob deduplication, version retention, and instant rollbacks.
- **Declarative & Nix-Friendly**: Read-only `~/.config/fmm/config.json` works cleanly alongside mutable `state.json` (`active_pack` + live UI theme), automatic NixOS `steam-run` launch wrapping, and full Home Manager & NixOS modules.

---

## Build Variants

All three builds ship from this single repository and share the same data directory, pool, and caches:

| Variant | Nix Output | Description |
|---|---|---|
| **`fmm`** *(default AIO)* | `packages.<system>.fmm` | Pure-Go (`CGO_ENABLED=0`) CLI + Bubble Tea TUI + embedded `fmm web` UI |
| **`fmm-cli`** | `packages.<system>.fmm-cli` | Pure-Go standalone CLI + TUI only (`-tags noweb`, no embedded Web UI) |
| **`fmm-desktop`** | `packages.<system>.fmm-desktop` | Native Wails v2 desktop window + `.desktop` launcher |

## Platform Support

| Platform | Factorio Data Dir | CoW Reflinks | Pack Activation |
|---|---|---|---|
| **Linux / NixOS** | `~/.factorio` (or Steam Flatpak) | Kernel `FICLONE` (Btrfs/XFS/bcachefs) | Symlink (or copy) |
| **macOS** (Apple Silicon & Intel) | `~/Library/Application Support/factorio` | APFS `clonefile(2)` | Symlink (or copy) |
| **Windows** | `%APPDATA%\Factorio` | NTFS hardlinks | Zero-admin NTFS Junction (`mklink /J`) |

---

## Quick Start

### NixOS / Home Manager

```nix
{ inputs, ... }: {
  imports = [ inputs.fmm.homeManagerModules.default ];

  programs.fmm = {
    enable = true;
    desktop.enable = true; # optional native Wails desktop app
    settings = {
      factorio_version = "2.1";
      link_mode = "reflink";
      auto_sync_catalog = true;
      web.theme = "prism";
      web.cache_thumbnails = true;
    };
  };
}
```

### Build from Source

```bash
# All-in-One (CLI + TUI + Web UI)
CGO_ENABLED=0 go build -o fmm ./cmd/fmm

# Standalone CLI + TUI only
CGO_ENABLED=0 go build -tags noweb -o fmm-cli ./cmd/fmm
```

### First Run

```bash
fmm                    # Launch interactive Bubble Tea TUI
fmm web                # Launch built-in localhost Web UI (http://127.0.0.1:4777)
fmm-desktop            # Launch native Wails desktop app
fmm pack import-dir main && fmm pack activate main
```

**Factorio Credentials**: FMM automatically reads `service-username` and `service-token` from your Factorio `player-data.json` (no setup needed if you've logged into Factorio once). You can also set `FACTORIO_USERNAME` / `FACTORIO_TOKEN` or run `fmm config set username ...`.

---

## Documentation

| Guide | Contents |
|---|---|
| **[Installation, Nix Flake & Build Variants](docs/nix-and-installation.md)** | Home Manager & NixOS modules, `fmm` / `fmm-cli` / `fmm-desktop` builds, cross-compiling, Svelte dev shell, and shell completions |
| **[Configuration & Keybinds Reference](docs/configuration.md)** | Every `config.json` / Nix `programs.fmm.settings` / CLI option (core, auto-sync, retention, compression, `web.*`, `desktop.*`, keybinds, env vars) |
| **[CLI Guide](docs/cli-guide.md)** | Managing modpacks, Portal cache, local/unpacked dev mods, dependency trees, crash diagnose & bisect, toggle presets, `mod-settings.dat`, export/import |
| **[Mod Cache Pool, Compression & Snapshots](docs/storage-and-snapshots.md)** | Pool deduplication, `oxipng` + `DEFLATE-9` optimization, cold blob dedup, version retention, single-mod rollbacks, and CoW snapshots |
| **[TUI, Web UI & Desktop App Guide](docs/tui-web-desktop.md)** | Full TUI keybind table, `fmm web` flags, `fmm-desktop` usage, and UI features |
