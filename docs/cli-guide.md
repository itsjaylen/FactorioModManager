# CLI Guide (Packs, Mods, Dependencies, Debugging & Settings)

Each modpack is isolated in `<data_dir>/packs/<id>/mods/` with its own `mod-list.json` and `mod-settings.dat`.

---

## Managing Modpacks

```bash
# Create a fresh pack (auto-detects your installed Factorio version)
fmm pack create "Space Age Mega" --space-age
fmm pack create "Pyanodons" --isolated-saves   # Steam Cloud-safe isolated saves/ via --config
fmm pack create "Vanilla QoL" --version 2.1 --space-age=false --desc "Light QoL only"

# Import your existing ~/.factorio/mods folder (pools zips, keeps mod-settings.dat & local mods)
fmm pack import-dir main
fmm pack import-dir restored ~/.factorio/mods.fmm-backup-20261129-220518

# List, inspect, clone, or switch Factorio target version
fmm pack list
fmm pack info main
fmm pack clone main experimental
fmm pack set-version main 2.1

# Toggle Steam Cloud-safe isolated saves (never touches ~/.factorio/saves!)
fmm pack set-isolated-saves main true
fmm pack saves main

# Activate as Factorio's live mods/ (symlink on Unix, NTFS junction on Windows)
fmm pack activate main

# Or launch Factorio directly with --mod-directory (no activation needed!)
fmm pack launch experimental
fmm pack launch experimental --via steam                      # Launch via Steam (-applaunch 427520)
fmm pack launch experimental --via direct                     # Launch native binary directly (no wrapper)
fmm pack launch experimental --via auto                       # Auto-detect (uses steam-run on NixOS)
fmm pack launch experimental -- --load-game my-save.zip

# Sync an existing pack to match a save file (auto-snapshots first)
fmm pack sync-save main ~/Downloads/coop-factory.zip --exact --pin

# Diff mods & mod-settings.dat between two packs or against a snapshot
fmm pack diff main experimental
fmm snapshot diff main <snapshot-id>

# Delete a pack (cached zips remain in the shared pool)
fmm pack delete experimental
```

---

## Mod Portal Cache & Managing Mods

```bash
# Sync / search the local SQLite Mod Portal cache (instant, works offline)
fmm portal sync
fmm portal sync --version 2.1 --force
fmm portal search "rate calculator"
fmm portal search "space" --sort updated --limit 20
fmm portal info flib
fmm portal changelog flib --since 0.14.0

# Cache stats & cleanup
fmm cache stats
fmm cache clear                 # Clear SQLite metadata
fmm cache clear --thumbnails    # Clear cached thumbnail images only
fmm cache clear --all           # Clear both SQLite metadata and thumbnails

# Install mods (supports exact version pinning via mod@version)
fmm mod install main rate-calculator helmod
fmm mod install main flib@0.14.0

# Enable, disable, toggle, pin, or remove mods
fmm mod disable main helmod
fmm mod enable main helmod space-age recycler
fmm mod toggle main rate-calculator
fmm mod pin main flib
fmm mod unpin main flib
fmm mod remove main helmod

# Check & auto-fix missing/disabled dependencies
fmm pack check main
fmm pack fix-deps main

# Preview updates & changelogs, then update (auto-snapshots first, skips pinned & local mods)
fmm pack update main --check --changelog
fmm pack update main
```

---

## Dependency Exploration, Cleanup & Crash Debugging (400+ Mod Packs)

```bash
# Smart dependency summary, filters, and offline interactive graph export
fmm mod tree main                 # Summary for large packs; compact tree for small packs
fmm mod tree main --orphans       # Suspected stray/unused library or graphics mods
fmm mod tree main --standalone    # Mods with 0 non-builtin deps & 0 dependents
fmm mod tree main --roots         # Top-level mods nothing depends on
fmm mod tree main --shared        # Most-depended-on shared libraries (e.g. flib ↑42)
fmm mod tree main --html deps.html
fmm mod tree main --dot deps.dot  # dot -Tsvg deps.dot -o deps.svg
fmm mod why main flib             # Trace full chains from root mods -> flib

# Cascade disable dependents + prune newly orphaned library mods
fmm mod disable main flib --cascade --with-orphans
fmm mod prune-orphans main --dry-run

# Analyze Factorio crash logs & binary-search crashing mods (~9 launches for 400+ mods!)
fmm pack diagnose main
fmm pack bisect start main
fmm pack bisect good main         # or: fmm pack bisect bad main
fmm pack bisect status main
fmm pack bisect reset main

# Zero-copy named toggle presets inside pack.json (<1ms switching)
fmm pack preset save main solo --desc "Solo run"
fmm pack preset list main
fmm pack preset apply main solo
fmm pack preset delete main solo
```

---

## Non-Uploaded Local & Unpacked Dev Mods

Private, custom, GitHub-only, and WIP mods are first-class citizens:

```bash
# Pool a local .zip mod (tracked as [local])
fmm mod add-local main ~/Downloads/my-private-mod_0.4.0.zip

# Symlink an unpacked dev mod directory (code edits apply immediately!)
fmm mod add-local main ~/Projects/my-wip-mod --symlink

# Or copy an unpacked mod folder into the pack
fmm mod add-local main ~/Projects/my-wip-mod
```

- `info.json` is parsed directly from the `.zip` or folder (handles UTF-8 BOMs and single-string `dependencies`).
- Mod Portal 404s are negative-cached so FMM never spams the API.
- `pack check` / `pack fix-deps` resolve portal dependencies declared by local mods, and `pack update` cleanly skips local mods.

---

## External `mod-settings.dat` Editor

Decodes and edits Factorio's binary PropertyTree `mod-settings.dat` directly (Factorio 1.1, 2.0, and 2.1, including 64-bit ints and colors), backing up `mod-settings.dat.bak` before every write:

```bash
fmm settings list main
fmm settings list main --scope startup --filter stack
fmm settings set main stack-size-multiplier 10 --scope startup
fmm settings set main enable-hard-mode false --scope startup
fmm settings set main custom-tint "#ff8800ff" --scope runtime-per-user --type color
fmm settings delete main stack-size-multiplier --scope startup
fmm settings copy main experimental
fmm settings export main ./main-settings.json
```

---

## Export & Import

```bash
# Export portable .zip bundle INCLUDING non-uploaded local mods & mod-settings.dat
fmm pack export main ./my-modpack.fmmpack.zip --include-local

# Export lightweight JSON manifest only
fmm pack export main ./my-modpack.fmmpack.json

# Import auto-detects: .fmmpack.zip, .fmmpack.json, mod-list.json, or Factorio save .zip!
fmm pack import ./my-modpack.fmmpack.zip --name "Friends Pack"
fmm pack import ~/.factorio/saves/megabase.zip --name "Megabase Save"
fmm pack import ./mod-list.json --name "From ModList" --no-download
```
