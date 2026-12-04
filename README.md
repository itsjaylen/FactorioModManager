# FMM — Factorio ModPack Manager

A **Prism Launcher-style** external modpack manager for Factorio written in pure Go (zero CGO), featuring an interactive **Bubble Tea TUI**, full **CLI**, **SQLite-cached Factorio Mod Portal API**, **Copy-on-Write (CoW) deduplicated snapshots**, **version retention & instant rollbacks**, an **external `mod-settings.dat` editor**, **fully configurable keybinds**, and native **Linux / NixOS / macOS / Windows** support.

---

## Table of Contents

1. [Platform Support & Installation](#platform-support--installation)
2. [NixOS, nix-darwin & Home Manager Flake](#nixos-nix-darwin--home-manager-flake)
3. [Configuration & Custom Keybinds (Without Nix)](#configuration--custom-keybinds-without-nix)
4. [Managing Modpacks (Create, Import, Activate, Launch)](#managing-modpacks)
5. [Managing Mods & Factorio Mod Portal Cache](#managing-mods--factorio-mod-portal-cache)
6. [Non-Uploaded Local & Unpacked Dev Mods](#non-uploaded-local--unpacked-dev-mods)
7. [Mod Cache Pool & Parallel Workers](#mod-cache-pool--parallel-workers)
8. [Retention Policy, Mod Rollbacks & CoW Snapshots](#retention-policy-mod-rollbacks--cow-snapshots)
9. [External `mod-settings.dat` Config Editor](#external-mod-settingsdat-config-editor)
10. [Export & Import (Bundles, JSON, Saves, Backups)](#export--import)
11. [Interactive TUI Guide & Keybinds](#interactive-tui-guide--keybinds)
12. [Optional Built-in Web UI (`fmm web`)](#optional-built-in-web-ui-fmm-web)

---

## Platform Support & Installation

FMM runs natively on all platforms supported by Factorio with zero CGO dependencies:

| Platform | Factorio Data Dir | CoW Reflink Support | Pack Activation |
|---|---|---|---|
| **Linux / NixOS** | `~/.factorio` (or Steam Flatpak) | Kernel `FICLONE` (Btrfs, XFS, bcachefs) | Symlink (or copy) |
| **macOS** (Apple Silicon & Intel) | `~/Library/Application Support/factorio` | Native APFS `clonefile(2)` | Symlink (or copy) |
| **Windows** | `%APPDATA%\Factorio` | NTFS hardlinks for pool zips | Zero-admin NTFS Junction (`mklink /J`) |

### Build from Source / Cross-Compile

```bash
# Build for your current OS
go build -o fmm ./cmd/fmm

# Cross-compile for macOS (Apple Silicon M1/M2/M3/M4)
GOOS=darwin GOARCH=arm64 go build -o fmm-macos-arm64 ./cmd/fmm

# Cross-compile for macOS (Intel)
GOOS=darwin GOARCH=amd64 go build -o fmm-macos-amd64 ./cmd/fmm

# Cross-compile for Windows (64-bit)
GOOS=windows GOARCH=amd64 go build -o fmm.exe ./cmd/fmm
```

### Factorio Credentials (for Downloading Mods)

FMM automatically reads `service-username` and `service-token` from your Factorio `player-data.json` (no setup needed if you've logged into Factorio once!). You can also override credentials via environment variables or config:

```bash
export FACTORIO_USERNAME="your-username"
export FACTORIO_TOKEN="your-service-token"
# Or persist in config:
fmm config set username "your-username"
fmm config set token "your-service-token"
```

---

## NixOS, nix-darwin & Home Manager Flake

Add FMM to your system or Home Manager `flake.nix` inputs:

```nix
{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    fmm.url = "path:/path/to/Factorio-ModPackManager"; # or github:<user>/Factorio-ModPackManager
  };
}
```

### Home Manager (NixOS or macOS `nix-darwin`)

Because FMM stores mutable runtime state (`active_pack`) separately in `state.json`, Home Manager can safely manage `~/.config/fmm/config.json` as a read-only symlink into `/nix/store`:

```nix
{ inputs, ... }: {
  imports = [ inputs.fmm.homeManagerModules.default ];

  programs.fmm = {
    enable = true;
    settings = {
      factorio_version = "2.1";
      link_mode = "reflink"; # auto | symlink | hardlink | reflink | copy
      concurrency = 8;
      cache_ttl_hours = 24;
      auto_backup_on_activate = true;
      auto_sync_settings_back = true;
      default_space_age = true;
      default_portal_sort = "downloads";
      auto_resolve_deps = true;
      retention = {
        enabled = true;
        days = 30;
        max_versions_per_mod = 5;
        max_snapshots = 15;
        auto_snapshot_on_update = true;
        auto_prune = false;
      };
      compression = {
        enabled = true;
        mode = "auto"; # auto | zip | oxipng | off
        level = 2;     # 1-6 (oxipng effort)
        min_size_mb = 1;
        min_savings_percent = 2;
        auto_optimize_on_ingest = false;
        cold_dedup = true;
        auto_cold_dedup = false;
      };
      web = {
        addr = "127.0.0.1:4777";
        open_browser = true;
        cache_thumbnails = true;  # cache Mod Portal images locally on disk
        show_thumbnails = true;   # render mod thumbnails in fmm web
        thumbnail_cache_mb = 150; # soft disk cap for cached thumbnails (MiB)
      };
    };
    keybinds = {
      quit = [ "q" "ctrl+c" ];
      launch_pack = [ "L" ];
      rollback_mod = [ "b" ];
      snapshot_pack = [ "s" ];
      toggle_mod = [ " " "enter" ];
    };
  };
}
```

### NixOS System-Wide Module

```nix
{ inputs, ... }: {
  imports = [ inputs.fmm.nixosModules.default ];
  programs.fmm.enable = true;
}
```

### Shell Autocompletion (Nix & Non-Nix)

The Nix flake automatically generates and installs **Bash**, **Zsh**, and **Fish** completion scripts via `installShellFiles` (including live dynamic Tab-completion for your modpack IDs, installed mods, snapshot IDs, `mod-settings.dat` keys, config keys, and keybinds):
- **NixOS / Home Manager**: works automatically as long as your shell completion is enabled (`programs.bash.completion.enable = true`, `programs.zsh.enableCompletion = true`, or `programs.fish.enable = true`).
- **Manual / non-Nix shells**:
  ```bash
  # Bash (add to ~/.bashrc)
  source <(fmm completion bash)

  # Zsh (add to ~/.zshrc)
  source <(fmm completion zsh)

  # Fish
  fmm completion fish > ~/.config/fish/completions/fmm.fish

  # PowerShell (add to $PROFILE)
  fmm completion powershell | Out-String | Invoke-Expression
  ```

---

## Configuration & Custom Keybinds (Without Nix)

Config file locations:
- **Linux**: `~/.config/fmm/config.json` (respects `XDG_CONFIG_HOME`)
- **macOS**: `~/Library/Application Support/fmm/config.json` (or `$XDG_CONFIG_HOME/fmm/config.json` if set)
- **Windows**: `%APPDATA%\fmm\config.json`

### Generate & Edit Config

```bash
# Write a complete config.json with every option & default keybind
fmm config init

# Inspect active settings, detected Factorio version, and auth source
fmm config show

# List all configurable keys
fmm config set --help

# Common tweaks
fmm config set link-mode reflink              # Use CoW reflinks (Btrfs/XFS/APFS)
fmm config set workers 10                     # Parallel downloads, scans & update checks
fmm config set retention-days 45              # Keep old versions for 45 days
fmm config set retention-max-versions 8       # Keep up to 8 previous versions per mod
fmm config set retention-max-snapshots 20     # Keep up to 20 snapshots per pack
fmm config set retention-auto-snapshot true   # Auto-snapshot before every `pack update`
fmm config set retention-auto-prune false     # Manual prune vs auto-prune after updates
fmm config set default-portal-sort updated    # downloads | updated | score | name
```

### Customizing Keybinds

```bash
# List all 30+ configurable keybind actions
fmm config keybinds

# Rebind actions (accepts multiple keys per action; use "space" for spacebar)
fmm config set-keybind launch_pack P ctrl+l
fmm config set-keybind toggle_mod space enter
fmm config set-keybind rollback_mod R

# Restore defaults
fmm config reset-keybinds
```

Or edit `config.json` directly — you only need to include the fields/keybinds you want to override:

```json
{
  "factorio_version": "2.1",
  "link_mode": "auto",
  "concurrency": 8,
  "retention": {
    "enabled": true,
    "days": 30,
    "max_versions_per_mod": 5,
    "max_snapshots": 15,
    "auto_snapshot_on_update": true,
    "auto_prune": false
  },
  "compression": {
    "enabled": true,
    "mode": "auto",
    "level": 2,
    "min_size_mb": 1,
    "min_savings_percent": 2,
    "auto_optimize_on_ingest": false,
    "cold_dedup": true,
    "auto_cold_dedup": false
  },
  "keybinds": {
    "launch_pack": ["P", "ctrl+l"],
    "rollback_mod": ["b"],
    "snapshot_pack": ["s"]
  }
}
```

### Complete Configuration Reference

> **Tip:** In `config.json` and Nix Home Manager (`programs.fmm.settings`), `retention`, `compression`, and `keybinds` are **nested objects/attrsets** (using `snake_case`). In the CLI (`fmm config set <key> <value>`), they use flat `kebab-case` keys.

#### Core Options

| JSON / Nix (`settings.*`) | CLI (`fmm config set`) | Default | Description |
|---|---|---|---|
| `data_dir` | `data-dir` | OS data dir (`~/.local/share/fmm`) | Where FMM stores modpacks, the Mod Cache Pool (`pool/`), SQLite `cache.db`, and mutable `state.json`. |
| `factorio_data_dir` | `factorio-data-dir` | Auto-detected (`~/.factorio`, `~/Library/Application Support/factorio`, `%APPDATA%\Factorio`) | Factorio user data directory containing `mods/` and `player-data.json`. |
| `factorio_binary` | `factorio-binary` | Auto-detected (Steam, `.app`, PATH) | Path to the Factorio executable used by `fmm pack launch` and built-in DLC detection. |
| `factorio_version` | `factorio-version` | Auto-detected (fallback `"2.0"`) | Default target Factorio major.minor version (e.g. `"2.1"`) for new packs and portal searches. |
| `username` | `username` | Auto-read from `player-data.json` | Factorio Mod Portal username for downloading mods. |
| `token` | `token` | Auto-read from `player-data.json` | Factorio Mod Portal service token for downloading mods. |
| `cache_ttl_hours` | `cache-ttl-hours` | `24` | Hours before the local SQLite Mod Portal API cache is considered stale. |
| `link_mode` | `link-mode` | `"auto"` | How pooled `.zip`s and activated packs are linked: `auto`, `reflink` (CoW), `hardlink`, `symlink`, or `copy`. |
| `concurrency` | `workers` | `6` | Parallel worker count (`1`–`32`) for downloads, imports, snapshots, update checks, and optimization. |
| `auto_backup_on_activate` | `auto-backup` | `true` | Automatically back up an existing non-FMM Factorio `mods/` directory before activating a pack. |
| `auto_sync_settings_back` | `auto-sync-settings` | `true` | In `copy` link mode, copy edited `mod-settings.dat` back from Factorio's live `mods/` before switching packs. |
| `default_space_age` | `default-space-age` | `true` | Enable Space Age DLC built-ins (`space-age`, `quality`, `elevated-rails`) by default on newly created packs. |
| `default_isolated_saves` | `default-isolated-saves` | `false` | Give newly created packs an isolated `saves/` folder via `--config` on launch (never touches `~/.factorio/saves`, so Steam Cloud Sync stays 100% safe). |
| `default_portal_sort` | `default-portal-sort` | `"downloads"` | Default sort order in the Portal browser: `downloads`, `updated`, `score`, or `name`. |
| `auto_resolve_deps` | `auto-resolve-deps` | `true` | Automatically resolve and install transitive dependencies when installing mods. |

#### Retention & Snapshot Options (`settings.retention.*`)

| JSON / Nix (`retention.*`) | CLI (`fmm config set`) | Default | Description |
|---|---|---|---|
| `enabled` | `retention-enabled` | `true` | Retain superseded mod versions in `pool/` so you can roll back individual mods instantaneously. |
| `days` | `retention-days` | `30` | Days to protect superseded versions from `fmm pool prune`. |
| `max_versions_per_mod` | `retention-max-versions` | `5` | Maximum historical versions tracked per mod in each pack's rollback history. |
| `max_snapshots` | `retention-max-snapshots` | `15` | Maximum CoW snapshots retained per pack (oldest are trimmed automatically). |
| `auto_snapshot_on_update` | `retention-auto-snapshot` | `true` | Automatically take a `pre-update` CoW snapshot before `fmm pack update` modifies a pack. |
| `auto_prune` | `retention-auto-prune` | `false` | Automatically prune expired unreferenced pool zips after `pack update`. |

#### Lossless Compression & Cold Dedup Options (`settings.compression.*`)

| JSON / Nix (`compression.*`) | CLI (`fmm config set`) | Default | Description |
|---|---|---|---|
| `enabled` | `compression-enabled` | `true` | Master toggle for lossless archive optimization and cold version deduplication. |
| `mode` | `compression-mode` | `"auto"` | `auto` (lossless `oxipng` PNG optimization if available, else pure-Go `DEFLATE-9`), `zip` (pure-Go `DEFLATE-9` only), `oxipng` (require `oxipng`), or `off`. |
| `level` | `compression-level` | `2` | `oxipng` optimization effort `1`–`6` (`2` is fast & effective; `4`–`6` squeeze extra % on large graphics packs at higher CPU cost). |
| `min_size_mb` | `compression-min-size-mb` | `1` | Skip optimizing/deduplicating archives smaller than this size in MiB. |
| `min_savings_percent` | `compression-min-savings` | `2` | Only replace an archive if at least this percentage (`1`–`90`) is saved; archives never grow. |
| `auto_optimize_on_ingest` | `compression-auto-optimize` | `false` | Automatically run lossless optimization right after downloading a new mod zip (otherwise run manually via `fmm pool optimize`). |
| `cold_dedup` | `compression-cold-dedup` | `true` | Deduplicate shared inner files (sprites/audio/scripts) across ≥2 inactive/retained versions into `pool/blobs/` (materializes transparently on rollback/restore). |
| `auto_cold_dedup` | `compression-auto-dedup` | `false` | Automatically run cold file-level dedup on superseded inactive versions after `pack update`. |
| `oxipng_path` | `compression-oxipng-path` | `""` (auto-detected) | Optional explicit path to `oxipng`. The Nix flake wraps `fmm` with `pkgs.oxipng` automatically. |

#### TUI Keybind Actions (`settings.keybinds.*` / `programs.fmm.keybinds.*`)

Each action accepts an array of key strings (e.g. `["q", "ctrl+c"]`, `[" ", "enter"]`; `"space"` is accepted as an alias for `" "`):
- **Global**: `quit` (`q`, `ctrl+c`), `help` (`?`), `switch_pane` (`tab`), `tab_prev` (`[`), `tab_next` (`]`), `tab_installed` (`1`), `tab_portal` (`2`), `tab_health` (`3`), `tab_settings` (`4`), `tab_deps` (`5`)
- **Navigation**: `up` (`k`, `up`), `down` (`j`, `down`), `left` (`h`, `left`), `right` (`l`, `right`), `filter` (`/`)
- **Packs Pane**: `new_pack` (`n`), `clone_pack` (`c`), `import` (`i`), `export` (`e`), `activate_pack` (`a`), `launch_pack` (`L`), `delete_pack` (`d`, `x`), `snapshot_pack` (`s`), `pool_manager` (`P`), `refresh` (`r`)
- **Installed Mods Tab**: `toggle_mod` (` `, `enter`), `pin_mod` (`p`), `why_mod` (`w`), `add_local` (`a`), `update_mods` (`u`), `fix_deps` (`f`), `rollback_mod` (`b`), `remove_mod` (`d`, `x`)
- **Portal Browser Tab**: `install_mod` (`enter`, `i`), `sync_portal` (`S`), `cycle_sort` (`s`)
- **Settings Tab**: `edit_setting` (` `, `enter`), `cycle_scope` (`s`), `reset_setting` (`d`, `x`)

#### Environment Variables

| Variable | Description |
|---|---|
| `FMM_CONFIG` | Override path to `config.json`. |
| `FMM_DATA_DIR` | Override `data_dir` (packs, pool, SQLite cache, and `state.json`). |
| `FACTORIO_USERNAME` | Override Factorio Mod Portal username (takes priority over `config.json` and `player-data.json`). |
| `FACTORIO_TOKEN` | Override Factorio Mod Portal service token (takes priority over `config.json` and `player-data.json`). |
| `XDG_CONFIG_HOME` | Standard XDG config base directory (defaults to `~/.config` on Linux). |
| `XDG_DATA_HOME` | Standard XDG data base directory (defaults to `~/.local/share` on Linux). |

---

## Managing Modpacks

Each pack is completely isolated in `<data_dir>/packs/<id>/mods/` with its own `mod-list.json` and `mod-settings.dat`.

```bash
# Create a fresh pack (auto-detects your installed Factorio version, e.g. 2.1)
fmm pack create "Space Age Mega" --space-age
fmm pack create "Pyanodons" --isolated-saves   # Steam Cloud-safe isolated saves/ via --config on launch
fmm pack create "Vanilla QoL" --version 2.1 --space-age=false --desc "Light QoL only"

# Toggle Steam Cloud-safe isolated saves on an existing pack (never touches ~/.factorio/saves!)
fmm pack set-isolated-saves main true
fmm pack saves main

# Diff mods & mod-settings.dat between two packs or against a snapshot
fmm pack diff main experimental
fmm snapshot diff main <snapshot-id>

# Sync an existing pack to match a friend's / server's save file (auto-snapshots first)
fmm pack sync-save main ~/Downloads/coop-factory.zip --exact --pin

# Pin/unpin exact mod versions (skipped by `pack update`), inspect dep tree, and preview changelogs
fmm mod install main flib@0.14.0
fmm mod pin main flib
fmm mod unpin main flib
fmm mod tree main                 # Smart summary for large (400-mod) packs; compact tree for small packs
fmm mod tree main --orphans       # Suspected stray/unused library or graphics mods nothing requires
fmm mod tree main --standalone    # Standalone mods (0 non-builtin deps & 0 dependents)
fmm mod tree main --roots         # Top-level mods nothing depends on
fmm mod tree main --shared        # Most-depended-on shared libraries (e.g. flib ↑42)
fmm mod tree main --html deps.html # Self-contained offline interactive browser dependency graph!
fmm mod tree main --dot deps.dot  # Graphviz DOT graph (`dot -Tsvg deps.dot -o deps.svg`)
fmm mod why main flib             # Trace full dependency chains explaining why a mod is installed
fmm mod disable main flib --cascade --with-orphans # Disable mod + dependents + newly orphaned libs
fmm mod prune-orphans main --dry-run               # Preview or disable/remove stray library mods

# Crash debugging, bisecting 400+ mod packs & lightweight toggle presets
fmm pack diagnose main            # Analyze factorio-current.log for crashing mods & rollback fixes
fmm pack bisect start main        # Auto-snapshot & binary-search 400+ mods (~9 launches to find culprit)
fmm pack bisect good main         # Mark current test launch as good (or `bad`), then `bisect reset`
fmm pack preset save main rampant # Save/switch named mod toggle presets in <1ms (zero disk duplication)
fmm pack preset apply main rampant
fmm pack update main --check --changelog
fmm portal changelog flib --since 0.14.0

# Import your existing Factorio mods/ folder (auto-detects version from mods, pools zips, keeps mod-settings.dat & local mods!)
fmm pack import-dir main

# Or import from a specific directory (e.g. a backup folder)
fmm pack import-dir restored ~/.factorio/mods.fmm-backup-20261129-220518

# List all modpacks (shows active ★, Factorio version, enabled/total mods, local count, settings size)
fmm pack list

# Inspect a pack's mods, paths, and mod-settings.dat summary
fmm pack info main

# Clone a pack (copies mod-list.json, mod-settings.dat, local mods, and pool links)
fmm pack clone main experimental

# Change a pack's target Factorio version
fmm pack set-version main 2.1

# Activate a pack as Factorio's live mods/ directory
# (Automatically backs up an unmanaged mods/ folder on first run; uses symlink on Unix, NTFS junction on Windows)
fmm pack activate main

# Launch Factorio directly with --mod-directory (no need to activate first!)
fmm pack launch experimental
fmm pack launch experimental -- --load-game my-save.zip

# Delete a pack (pooled .zip files remain cached for other packs)
fmm pack delete experimental
```

---

## Managing Mods & Factorio Mod Portal Cache

FMM caches the Factorio Mod Portal catalog locally in SQLite (`cache.db`) for instant offline-capable search and fast dependency resolution.

```bash
# Sync the Factorio Mod Portal catalog into SQLite
fmm portal sync
fmm portal sync --version 2.1 --force

# Search locally (instant, works offline)
fmm portal search "rate calculator"
fmm portal search "space" --sort updated --limit 20
fmm portal search "" --sort downloads --limit 15

# View full mod info & recent releases (cached with TTL)
fmm portal info flib
fmm portal info space-exploration --refresh

# Check or clear the SQLite API cache
fmm cache stats
fmm cache clear

# Install mod(s) with automatic transitive dependency resolution (fetches /full metadata & checks pool first!)
fmm mod install main rate-calculator helmod

# Enable, disable, or toggle mods externally without opening Factorio (updates mod-list.json immediately)
fmm mod disable main helmod
fmm mod enable main helmod space-age recycler
fmm mod toggle main rate-calculator

# Check dependency & conflict health across built-in, portal, and local mods
fmm pack check main

# Auto-enable disabled dependencies & download missing portal dependencies
fmm pack fix-deps main

# Check for updates or install updates (auto-snapshots first, skips local mods safely)
fmm pack update main --check
fmm pack update main

# Remove a mod from a pack (leaves the zip in the shared pool)
fmm mod remove main helmod
```

---

## Non-Uploaded Local & Unpacked Dev Mods

FMM treats private, custom, GitHub-only, and WIP mods as first-class citizens without breaking updates or dependency checks:

```bash
# Add a non-uploaded local .zip mod (pooled & tracked as [local])
fmm mod add-local main ~/Downloads/my-private-mod_0.4.0.zip

# Add an unpacked dev mod directory via symlink (edits in your code editor apply immediately!)
fmm mod add-local main ~/Projects/my-wip-mod --symlink

# Or copy an unpacked mod directory into the pack
fmm mod add-local main ~/Projects/my-wip-mod

# You can also drop any .zip or unpacked folder directly into <pack>/mods/ — FMM auto-indexes it!
fmm mod list main
```

What happens automatically for local/non-uploaded mods:
- `info.json` is read directly from the `.zip` or folder (handles UTF-8 BOMs and single-string `dependencies`).
- Portal 404 responses are negative-cached so FMM never spams the Factorio API.
- `fmm pack check` and `fmm pack fix-deps` resolve portal dependencies declared by your local mods, and satisfy other mods' dependencies on your local mods.
- `fmm pack update` cleanly reports them as `local` and skips them without errors.

---

## Mod Cache Pool & Parallel Workers

All `.zip` archives (whether imported from `~/.factorio/mods` or downloaded from the portal) live once in `<data_dir>/pool/` and are linked into each pack.

```bash
# Check pool size, cached zip count, and retained rollback count
fmm pool stats

# List all pooled mod archives
fmm pool list

# Concurrently ingest a directory of mod zips into the pool
fmm pool ingest ~/.factorio/mods
fmm pool ingest ~/Downloads/factorio-zips

# Smart lossless optimization (oxipng PNG compression + DEFLATE-9) + cold file-level dedup for older versions
fmm pool optimize --dry-run                   # Preview space savings without touching disk
fmm pool optimize                             # Uses oxipng automatically when installed (bundled in Nix flake!)
fmm pool optimize --mode zip                  # Pure-Go DEFLATE-9 repack only (byte-identical inner files)
fmm pool optimize --mode off --dedup          # Only cold-deduplicate inactive/retained mod versions

# Configure smart compression defaults
fmm config set compression-mode auto          # auto | zip | oxipng | off
fmm config set compression-level 2            # 1 (fast) to 6 (max effort)
fmm config set compression-min-size-mb 1      # Skip tiny zips under 1 MiB
fmm config set compression-min-savings 2      # Only replace if >= 2% saved
fmm config set compression-cold-dedup true    # Deduplicate shared files across older retained versions
fmm config set compression-auto-dedup true    # Auto-dedup superseded versions after `pack update`

# Prune unreferenced zips & orphaned cold blobs (preserves zips needed by snapshots or active retention windows!)
fmm pool prune

# Force-prune ALL unreferenced zips (ignoring retention days, still protecting active packs & snapshots)
fmm pool prune --force
```

---

## Retention Policy, Mod Rollbacks & CoW Snapshots

If a mod update breaks your factory or corrupts a recipe chain, you can roll back either a **single mod** or the **entire modpack** in under a second with zero downloads!

### Single-Mod Rollback

```bash
# See retained previous versions & retention expiry dates
fmm mod history main
fmm mod history main flib

# Roll back to the most recent previous version instantaneously from the pool
fmm mod rollback main flib

# Or roll back to a specific retained version
fmm mod rollback main flib 0.14.0
```

### Copy-on-Write (CoW) Modpack Snapshots

Snapshots deduplicate `.zip` archives via the shared Mod Cache Pool and clone `mod-settings.dat` + unpacked local mods using **Linux `FICLONE`** (Btrfs/XFS/bcachefs) or **macOS APFS `clonefile(2)`** (falling back seamlessly to regular copies on ext4/NTFS).

```bash
# Create a manual snapshot before making big changes
fmm snapshot create main --label "before-overhaul"

# List snapshots (newest first, showing mod counts, settings & CoW reflink count)
fmm snapshot list main

# Restore the ENTIRE pack (exact mod versions, mod-list.json, mod-settings.dat, unpacked mods)
fmm snapshot restore main 20261130-130000-before-overhaul

# Delete an old snapshot
fmm snapshot delete main 20261130-130000-before-overhaul
```

*(Note: `fmm pack update` automatically creates a `pre-update` snapshot whenever `retention.auto_snapshot_on_update` is `true`!)*

---

## External `mod-settings.dat` Config Editor

Factorio stores all startup, runtime-global, and runtime-per-user mod settings in `<pack>/mods/mod-settings.dat`. FMM decodes and edits this binary PropertyTree format directly (Factorio 1.1, 2.0, and 2.1, including 64-bit ints and colors), automatically creating `mod-settings.dat.bak` before every write:

```bash
# List all saved mod settings in a pack
fmm settings list main

# Filter by scope (startup | runtime-global | runtime-per-user) or substring
fmm settings list main --scope startup --filter stack

# Edit a setting externally (automatically preserves bool/int/uint/double/string/color type!)
fmm settings set main stack-size-multiplier 10 --scope startup
fmm settings set main enable-hard-mode false --scope startup
fmm settings set main custom-tint "#ff8800ff" --scope runtime-per-user --type color

# Reset a setting back to the mod's default value
fmm settings delete main stack-size-multiplier --scope startup

# Copy mod-settings.dat from one pack to another
fmm settings copy main experimental
# (or: fmm pack copy-settings main experimental)

# Export decoded mod-settings.dat to human-readable JSON
fmm settings export main ./main-settings.json
```

---

## Export & Import

```bash
# Export a portable .zip bundle INCLUDING non-uploaded local mods & mod-settings.dat
fmm pack export main ./my-modpack.fmmpack.zip --include-local

# Export a lightweight JSON manifest only
fmm pack export main ./my-modpack.fmmpack.json

# Import auto-detects the format:
#   - FMM .fmmpack.zip bundle (extracts bundled local mods + mod-settings.dat + downloads portal mods)
#   - FMM .fmmpack.json manifest
#   - Standard Factorio mod-list.json
#   - Factorio save file .zip (reads level.dat0 / level-init.dat!)
fmm pack import ./my-modpack.fmmpack.zip --name "Friends Pack"
fmm pack import ~/.factorio/saves/megabase.zip --name "Megabase Save"
fmm pack import ./mod-list.json --name "From ModList" --no-download
```

---

## Interactive TUI Guide & Keybinds

Run `fmm` (or `fmm tui`) to open the Prism-style split-pane interface. All keys below are defaults and can be remapped in `config.json` or NixOS Home Manager.

| Context | Default Key | Config Action | Description |
|---|---|---|---|
| **Global** | `Tab` | `switch_pane` | Switch focus between Modpacks pane and Right pane |
| | `1` / `2` / `3` / `4` | `tab_installed`, `tab_portal`, `tab_health`, `tab_settings` | Jump directly to a tab |
| | `[` / `]` | `tab_prev`, `tab_next` | Cycle right-pane tabs |
| | `?` | `help` | Show active keybindings overlay |
| | `q` / `Ctrl+C` | `quit` | Quit FMM |
| **Modpacks Pane** | `j`/`k` or `↑`/`↓` | `down` / `up` | Select modpack |
| | `n` / `c` / `d` | `new_pack`, `clone_pack`, `delete_pack` | Create / Clone / Delete modpack |
| | `s` | `snapshot_pack` | Open CoW Snapshots modal (create, restore, delete) |
| | `i` / `e` | `import`, `export` | Import (dir/save/pack/mod-list) / Export pack |
| | `a` / `L` | `activate_pack`, `launch_pack` | Activate pack / Launch Factorio with `--mod-directory` |
| **1 Installed** | `Space` / `Enter` | `toggle_mod` | Enable / Disable mod (syncs `mod-list.json`) |
| | `/` | `filter` | Live filter installed mods |
| | `a` | `add_local` | Add non-uploaded local `.zip` or unpacked folder |
| | `u` | `update_mods` | Auto-snapshot & update portal mods (skips local) |
| | `b` | `rollback_mod` | Open Rollback modal for retained previous versions |
| | `f` | `fix_deps` | Auto-enable & download missing dependencies |
| | `r` / `d` | `refresh`, `remove_mod` | Rescan `mods/` folder / Remove mod from pack |
| **2 Portal** | `/` | `filter` | Instant local SQLite search |
| | `S` / `s` | `sync_portal`, `cycle_sort` | Sync Factorio Mod Portal catalog / Cycle sort order |
| | `Enter` / `i` | `install_mod` | Install selected mod + resolve transitive deps |
| **3 Health** | `f` / `r` | `fix_deps`, `refresh` | Auto-fix missing/disabled deps / Re-run check |
| **4 Settings** | `Space` / `Enter` | `edit_setting` | Toggle bool or edit value in `mod-settings.dat` |
| | `/` / `s` | `filter`, `cycle_scope` | Filter settings / Cycle scope (`all`/`startup`/`global`/`user`) |
| | `d` / `r` | `reset_setting`, `refresh` | Reset setting to mod default / Reload `mod-settings.dat` |

---

## Optional Built-in Web UI (`fmm web`)

Prefer a graphical browser UI without any Electron/WebView bloat? FMM embeds a self-contained localhost Web UI directly inside the single `fmm` binary:

```bash
# Start the local Web UI on http://127.0.0.1:4777 and open your browser
fmm web

# Custom port or headless mode (don't auto-open browser)
fmm web --addr 127.0.0.1:8080 --no-open
```

Features included in `fmm web`:
- **Live SSE progress bar** for installs, updates, CoW snapshots, portal sync, and pool optimization
- **Interactive HTML5 Canvas dependency graph** (pan/zoom/click nodes, filter Roots/Standalone/Stray/Shared Libs, 1-click disable stray libraries)
- **Mod Portal browser with locally cached thumbnails** (configurable via `web.cache_thumbnails`, `web.show_thumbnails`, and `web.thumbnail_cache_mb` in Nix/Home Manager or `fmm config set`), fast 440+ mod search/filter, cascade disable, version pinning & rollbacks
- **Pre-update changelog preview**, **snapshot diff viewer**, **toggle presets**, **Steam Cloud-safe isolated saves**, **`mod-settings.dat` editor**, and **Factorio crash log analyzer**
- **Localhost-only with Origin/CSRF protection** — zero external dependencies, stays 100% `CGO_ENABLED=0` pure Go.
