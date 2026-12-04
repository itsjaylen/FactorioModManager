{
  description = "FMM — Prism-style Factorio ModPack Manager with cached Mod Portal API, CoW snapshots, retention rollbacks, and configurable keybinds";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
  };

  outputs = { self, nixpkgs }:
    let
      supportedSystems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];
      forAllSystems = nixpkgs.lib.genAttrs supportedSystems;

      mkPackage = { pkgs, withWeb ? true }:
        pkgs.buildGoModule {
          pname = if withWeb then "fmm" else "fmm-cli";
          version = "0.3.0";
          src = ./.;
          subPackages = [ "cmd/fmm" ];

          # Pure Go (modernc.org/sqlite requires no CGO).
          env.CGO_ENABLED = 0;

          # Run `nix build` once and replace with the computed sha256 if dependencies change.
          vendorHash = "sha256-GBsvKjVcuzi9KtK6Jk42vGMRIV6rVJshDXynjrrHiSU=";

          tags = pkgs.lib.optionals (!withWeb) [ "noweb" ];

          nativeBuildInputs = [
            pkgs.installShellFiles
            pkgs.makeWrapper
          ];

          ldflags = [
            "-s"
            "-w"
          ];

          postInstall = ''
            ${pkgs.lib.optionalString (pkgs.stdenv.buildPlatform.canExecute pkgs.stdenv.hostPlatform) ''
              installShellCompletion --cmd fmm \
                --bash <($out/bin/fmm completion bash) \
                --fish <($out/bin/fmm completion fish) \
                --zsh <($out/bin/fmm completion zsh)
            ''}
            wrapProgram $out/bin/fmm \
              --suffix PATH : ${pkgs.lib.makeBinPath [ pkgs.oxipng ]}
          '';

          meta = with pkgs.lib; {
            description =
              if withWeb then
                "Prism-style external Factorio ModPack Manager (CLI + TUI + Web UI)"
              else
                "Prism-style external Factorio ModPack Manager (Standalone CLI + TUI)";
            mainProgram = "fmm";
            license = licenses.mit;
            platforms = platforms.unix;
          };
        };

      mkDesktopPackage = pkgs:
        let
          desktopItem = pkgs.makeDesktopItem {
            name = "fmm-desktop";
            desktopName = "Factorio ModPack Manager";
            genericName = "Factorio Mod Manager";
            comment = "Prism-style external Factorio ModPack Manager";
            exec = "fmm-desktop";
            categories = [ "Game" "Utility" ];
            terminal = false;
          };
        in
        pkgs.buildGoModule {
          pname = "fmm-desktop";
          version = "0.3.0";
          src = ./.;
          modRoot = "desktop";
          subPackages = [ "." ];

          env.CGO_ENABLED = 1;
          # Use proxyVendor so `replace => ..` always compiles live ../internal/* sources
          # instead of freezing an older copy of ../internal/* into the vendor FOD!
          proxyVendor = true;
          vendorHash = "sha256-27qtaivuaP+EHglDHJigLKnPC6iiIKsDFyvVU1HXHAM=";

          tags =
            [ "desktop" "production" ]
            ++ pkgs.lib.optionals pkgs.stdenv.hostPlatform.isLinux [ "webkit2_41" ];

          nativeBuildInputs = [
            pkgs.pkg-config
            pkgs.makeWrapper
          ] ++ pkgs.lib.optionals pkgs.stdenv.hostPlatform.isLinux [
            pkgs.copyDesktopItems
          ];

          buildInputs = pkgs.lib.optionals pkgs.stdenv.hostPlatform.isLinux [
            pkgs.gtk3
            pkgs.webkitgtk_4_1
          ];

          desktopItems = pkgs.lib.optionals pkgs.stdenv.hostPlatform.isLinux [ desktopItem ];

          ldflags = [ "-s" "-w" ];

          postInstall = ''
            if [ -f "$out/bin/desktop" ]; then
              mv "$out/bin/desktop" "$out/bin/fmm-desktop"
            fi
            wrapProgram "$out/bin/fmm-desktop" \
              --suffix PATH : ${pkgs.lib.makeBinPath [ pkgs.oxipng ]}
          '';

          meta = with pkgs.lib; {
            description = "Native Wails Desktop UI for Factorio ModPack Manager (FMM)";
            mainProgram = "fmm-desktop";
            license = licenses.mit;
            platforms = platforms.unix;
          };
        };
    in
    {
      packages = forAllSystems (system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
          fmm = mkPackage { inherit pkgs; withWeb = true; };
          fmm-cli = mkPackage { inherit pkgs; withWeb = false; };
          fmm-desktop = mkDesktopPackage pkgs;
        in
        {
          inherit fmm fmm-cli fmm-desktop;
          default = fmm;
        });

      overlays.default = final: prev: {
        fmm = mkPackage { pkgs = final; withWeb = true; };
        fmm-cli = mkPackage { pkgs = final; withWeb = false; };
        fmm-desktop = mkDesktopPackage final;
      };

      # NixOS system-wide module:
      #   imports = [ inputs.fmm.nixosModules.default ];
      #   programs.fmm.enable = true;
      #   programs.fmm.desktop.enable = true; # optional native Wails desktop app
      nixosModules.default = { config, lib, pkgs, ... }:
        let
          cfg = config.programs.fmm;
        in
        {
          options.programs.fmm = {
            enable = lib.mkEnableOption "Factorio ModPack Manager (fmm)";
            package = lib.mkOption {
              type = lib.types.package;
              default = self.packages.${pkgs.stdenv.hostPlatform.system}.fmm;
              description = "The fmm package to install (use .fmm for AIO or .fmm-cli for CLI/TUI only).";
            };
            desktop = {
              enable = lib.mkEnableOption "FMM native Wails Desktop App (fmm-desktop)";
              package = lib.mkOption {
                type = lib.types.package;
                default = self.packages.${pkgs.stdenv.hostPlatform.system}.fmm-desktop;
                description = "The fmm-desktop package to install.";
              };
            };
          };

          config = lib.mkIf cfg.enable {
            environment.systemPackages =
              [ cfg.package ]
              ++ lib.optional cfg.desktop.enable cfg.desktop.package;
          };
        };

      # Home Manager module:
      #   imports = [ inputs.fmm.homeManagerModules.default ];
      #   programs.fmm = {
      #     enable = true;
      #     # package = inputs.fmm.packages.${pkgs.stdenv.hostPlatform.system}.fmm-cli; # optional standalone CLI+TUI
      #     desktop.enable = true; # optional native Wails desktop app (fmm-desktop) + .desktop launcher
      #     settings = {
      #       factorio_version = "2.1";
      #       link_mode = "reflink"; # auto | symlink | hardlink | reflink | copy
      #       concurrency = 8;
      #       cache_ttl_hours = 24;
      #       auto_sync_catalog = true;      # auto-sync SQLite catalog on startup when empty/stale
      #       auto_sync_interval_hours = 0;  # 0 = startup check only; >0 = periodic sync while web/desktop is open
      #       retention = {
      #         enabled = true;
      #         days = 30;
      #         max_versions_per_mod = 5;
      #         max_snapshots = 15;
      #         auto_snapshot_on_update = true;
      #       };
      #       compression = {
      #         enabled = true;
      #         mode = "auto"; # auto (oxipng if available, else deflate-9) | zip | oxipng | off
      #         level = 2;     # 1-6
      #         min_size_mb = 1;
      #         min_savings_percent = 2;
      #         auto_optimize_on_ingest = false;
      #         cold_dedup = true;
      #         auto_cold_dedup = false;
      #       };
      #       web = {
      #         addr = "127.0.0.1:4777";
      #         open_browser = true;
      #         cache_thumbnails = true; # cache Mod Portal images locally in ~/.local/share/fmm/thumbnails
      #         show_thumbnails = true;
      #         thumbnail_cache_mb = 150;
      #         compact = false;
      #         ui_scale = 100;
      #       };
      #       desktop = {
      #         width = 1120;
      #         height = 720;
      #         start_state = "normal"; # normal | maximised | fullscreen
      #         frameless = false;
      #         disable_dmabuf_renderer = true;
      #         clear_wayland_hints = true;
      #       };
      #     };
      #     keybinds = {
      #       quit = [ "q" "ctrl+c" ];
      #       launch_pack = [ "L" ];
      #       rollback_mod = [ "b" ];
      #       snapshot_pack = [ "s" ];
      #     };
      #   };
      homeManagerModules.default = { config, lib, pkgs, ... }:
        let
          cfg = config.programs.fmm;
          jsonFormat = pkgs.formats.json { };
          mergedSettings =
            cfg.settings
            // lib.optionalAttrs (cfg.keybinds != { }) {
              keybinds = (cfg.settings.keybinds or { }) // cfg.keybinds;
            };
        in
        {
          options.programs.fmm = {
            enable = lib.mkEnableOption "Factorio ModPack Manager (fmm)";

            package = lib.mkOption {
              type = lib.types.package;
              default = self.packages.${pkgs.stdenv.hostPlatform.system}.fmm;
              description = "The fmm package to install (use .fmm for AIO or .fmm-cli for CLI/TUI only).";
            };

            desktop = {
              enable = lib.mkEnableOption "FMM native Wails Desktop App (fmm-desktop)";
              package = lib.mkOption {
                type = lib.types.package;
                default = self.packages.${pkgs.stdenv.hostPlatform.system}.fmm-desktop;
                description = "The fmm-desktop package to install.";
              };
            };

            settings = lib.mkOption {
              type = jsonFormat.type;
              default = { };
              description = ''
                Declarative configuration written to ~/.config/fmm/config.json.
                Runtime state (such as active_pack) is stored separately in ~/.local/share/fmm/state.json
                so this Nix-managed config file can remain read-only.
              '';
            };

            keybinds = lib.mkOption {
              type = lib.types.attrsOf (lib.types.listOf lib.types.str);
              default = { };
              description = ''
                Custom TUI keybindings merged into ~/.config/fmm/config.json under "keybinds".
                Run `fmm config keybinds` to see all available action names.
              '';
            };
          };

          config = lib.mkIf cfg.enable {
            home.packages =
              [ cfg.package ]
              ++ lib.optional cfg.desktop.enable cfg.desktop.package;

            xdg.configFile."fmm/config.json" = lib.mkIf (mergedSettings != { }) {
              source = jsonFormat.generate "fmm-config.json" mergedSettings;
            };
          };
        };

      devShells = forAllSystems (system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
        in
        {
          default = pkgs.mkShell {
            packages = with pkgs; [
              go
              gopls
              gotools
              bun
            ];
          };

          desktop = pkgs.mkShell {
            nativeBuildInputs = with pkgs; [
              pkg-config
              go
              bun
              wails
            ];
            buildInputs = with pkgs;
              pkgs.lib.optionals pkgs.stdenv.hostPlatform.isLinux [
                gtk3
                webkitgtk_4_1
              ];
          };
        });
    };
}
