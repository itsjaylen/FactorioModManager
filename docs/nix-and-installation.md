# Installation, Nix Flake & Build Variants

FMM ships three optional builds from a single repository, sharing 100% of the same Go core, Mod Cache Pool, and SQLite API cache:

| Variant | Nix Flake Output | Build Command | What's Included |
|---|---|---|---|
| **All-in-One (`fmm`)** | `packages.<system>.fmm` (default) | `CGO_ENABLED=0 go build -o fmm ./cmd/fmm` | CLI + Bubble Tea TUI + embedded Svelte 5 Web UI (`fmm web`) |
| **Standalone CLI (`fmm-cli`)** | `packages.<system>.fmm-cli` | `CGO_ENABLED=0 go build -tags noweb -o fmm ./cmd/fmm` | Headless CLI + TUI only (no embedded Web UI or HTTP server) |
| **Native Desktop (`fmm-desktop`)** | `packages.<system>.fmm-desktop` | `cd desktop && CGO_ENABLED=1 go build -tags desktop,production,webkit2_41 -o ../fmm-desktop .` | Native Wails v2 window (GTK3/WebKitGTK 4.1 on Linux, WebView2 on Windows, WKWebView on macOS) + `.desktop` launcher |

---

## NixOS, `nix-darwin` & Home Manager Flake

Add FMM to your flake inputs:

```nix
{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    fmm.url = "github:<user>/Factorio-ModPackManager"; # or path:/path/to/Factorio-ModPackManager
  };
}
```

### Home Manager (Declarative Config + Optional Desktop App)

Because FMM stores mutable runtime state (`active_pack`, plus live UI theme selections) separately in `<data_dir>/state.json`, Home Manager can safely manage `~/.config/fmm/config.json` as a read-only symlink into `/nix/store`:

```nix
{ pkgs, inputs, ... }: {
  imports = [ inputs.fmm.homeManagerModules.default ];

  programs.fmm = {
    enable = true;
    # Choose .fmm (AIO, default) or .fmm-cli (standalone CLI + TUI):
    # package = inputs.fmm.packages.${pkgs.stdenv.hostPlatform.system}.fmm-cli;

    # Optional: also install native Wails desktop app (`fmm-desktop`) + XDG launcher
    desktop.enable = true;

    settings = {
      factorio_version = "2.1";
      # launch_wrapper = "gamemoderun steam-run"; # optional: auto-uses steam-run on NixOS by default
      link_mode = "reflink";        # auto | symlink | hardlink | reflink | copy
      concurrency = 8;
      cache_ttl_hours = 24;
      auto_sync_catalog = true;     # auto-sync SQLite catalog on startup when empty/stale (0 API calls when fresh)
      auto_sync_interval_hours = 0; # 0 = startup check only; >0 = periodic background sync for web/desktop
      auto_backup_on_activate = true;
      auto_sync_settings_back = true;
      default_space_age = true;
      default_isolated_saves = false;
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
        show_thumbnails = true;   # render mod icons in Web & Desktop UI
        thumbnail_cache_mb = 150; # soft disk cap for cached thumbnails (MiB)
        compact = false;          # tighter 34px rows for 440+ mod packs
        ui_scale = 100;           # UI scale % (75-130)
        theme = "prism";          # prism | catppuccin-mocha | gruvbox | nord | tokyo-night | factorio | oled
        # theme_colors = { accent = "#cba6f7"; bg = "#1e1e2e"; }; # optional custom hex overrides
      };

      desktop = {
        width = 1120;
        height = 720;
        start_state = "normal";         # normal | maximised | fullscreen
        frameless = false;
        disable_dmabuf_renderer = true; # avoids blank WebKitGTK window on Linux Wayland/NVIDIA
        clear_wayland_hints = true;     # avoids Wayland tiling/fullscreen max-size gaps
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

### NixOS Factorio Launch Compatibility

Factorio 2.1's Steam install uses a `#!/bin/bash` multi-arch shim at `bin/x64/factorio`, which fails with `no such file or directory` on NixOS if invoked directly. By default (`launch_wrapper = ""`), FMM automatically detects NixOS and wraps launches with `steam-run` (setting `SteamAppId=427520` so `--mod-directory` is preserved), falling back to `bin/x64_/factorio` / `bin/arm64/factorio` or `steam -applaunch 427520` if `steam-run` is unavailable. You can also override per launch with `fmm pack launch <pack> --via steam|direct|auto`, the **Launch ▾** dropdown in the Web/Desktop UI, or per-pack in **Edit → Instance**.

### NixOS System-Wide Module

```nix
{ inputs, ... }: {
  imports = [ inputs.fmm.nixosModules.default ];
  programs.fmm = {
    enable = true;
    desktop.enable = true; # optional native desktop app
  };
}
```

---

## Build from Source & Cross-Compile

### Pure-Go CLI / TUI / Web UI (`CGO_ENABLED=0`)

```bash
# All-in-One (CLI + TUI + Web UI)
CGO_ENABLED=0 go build -o fmm ./cmd/fmm

# Standalone CLI + TUI only (zero embedded web assets)
CGO_ENABLED=0 go build -tags noweb -o fmm-cli ./cmd/fmm

# Cross-compile for macOS & Windows from Linux
GOOS=darwin  GOARCH=arm64 CGO_ENABLED=0 go build -o fmm-macos-arm64 ./cmd/fmm
GOOS=darwin  GOARCH=amd64 CGO_ENABLED=0 go build -o fmm-macos-amd64 ./cmd/fmm
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o fmm.exe ./cmd/fmm
```

### Native Wails Desktop App (`fmm-desktop`) & Svelte Frontend Development

The Svelte 5 + TypeScript + Tailwind CSS frontend lives in `web/` and builds into `internal/web/static/` (embedded by Go, so `nix build` and `go build` never require Bun/Node):

```bash
# Enter Nix desktop dev shell (Go + Bun + Wails + GTK3 + WebKitGTK 4.1)
nix develop .#desktop

# Rebuild Svelte frontend
bun install --cwd web
bun run --cwd web check
bun run --cwd web build

# Build native desktop binary (Linux)
cd desktop && CGO_ENABLED=1 go build -tags desktop,production,webkit2_41 -o ../fmm-desktop .
```

---

## Shell Autocompletion (Nix & Non-Nix)

The Nix flake automatically installs **Bash**, **Zsh**, and **Fish** completions via `installShellFiles` (including live Tab-completion for modpack IDs, installed mods, snapshot IDs, `mod-settings.dat` keys, config keys, and keybinds).

For non-Nix installations:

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
