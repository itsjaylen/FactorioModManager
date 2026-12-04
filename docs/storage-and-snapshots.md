# Mod Cache Pool, Lossless Compression & CoW Snapshots

All mod `.zip` archives live once inside `<data_dir>/pool/` and are linked into each modpack (via CoW reflinks on Btrfs/XFS/APFS, hardlinks, symlinks, or copies).

---

## Mod Cache Pool & Smart Lossless Optimization

FMM can shrink large graphics-heavy mod pools losslessly using **`oxipng`** (bundled automatically in releases & Nix) + pure-Go **`DEFLATE-9`**, and deduplicate shared inner assets across inactive/retained mod versions into `pool/blobs/` (cold dedup — transparently materialized back to a normal `.zip` whenever you roll back or restore a snapshot):

```bash
# Inspect pool disk usage, savings & retained rollback count
fmm pool stats
fmm pool list

# Concurrently ingest an existing directory of mod zips
fmm pool ingest ~/.factorio/mods

# Preview or run smart lossless optimization + cold file-level dedup
fmm pool optimize --dry-run
fmm pool optimize
fmm pool optimize --mode zip             # Pure-Go DEFLATE-9 only (byte-identical inner files)
fmm pool optimize --mode off --dedup     # Cold-dedup inactive/retained versions only

# Prune expired unreferenced zips & orphaned blobs (protects active packs, snapshots & retention window)
fmm pool prune
fmm pool prune --force                   # Ignore retention days (still protects active packs & snapshots)
```

---

## Version Retention & Instant Single-Mod Rollbacks

When a mod updates, the superseded version is kept in `pool/` for `retention.days` (default 30 days) and tracked in `pack.json` history:

```bash
# View retained previous versions & expiry dates
fmm mod history main
fmm mod history main flib

# Instant rollback from the pool (0 downloads)
fmm mod rollback main flib
fmm mod rollback main flib 0.14.0
```

---

## Copy-on-Write (CoW) Modpack Snapshots

Snapshots capture the entire pack state (`pack.json`, `mod-list.json`, `mod-settings.dat`, unpacked local mods via Linux `FICLONE` / macOS APFS `clonefile(2)`, and pool zip references) in milliseconds with near-zero extra disk space:

```bash
fmm snapshot create main --label "before-overhaul"
fmm snapshot list main
fmm snapshot diff main <snapshot-id>
fmm snapshot restore main <snapshot-id>
fmm snapshot delete main <snapshot-id>
```

*(By default, `fmm pack update` automatically takes a `pre-update` snapshot whenever `retention.auto_snapshot_on_update` is `true`.)*
