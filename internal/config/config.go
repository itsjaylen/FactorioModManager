package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// RetentionConfig controls how long superseded mod versions and snapshots are kept for rollback.
type RetentionConfig struct {
	Enabled              *bool `json:"enabled"`                 // Keep old mod versions in the pool for rollback (default: true)
	Days                 int   `json:"days"`                    // Days to retain superseded versions & snapshots before prune (default: 30)
	MaxVersionsPerMod    int   `json:"max_versions_per_mod"`    // Max historical versions tracked per mod (default: 5)
	MaxSnapshots         int   `json:"max_snapshots"`           // Max snapshots kept per pack (default: 15)
	AutoSnapshotOnUpdate *bool `json:"auto_snapshot_on_update"` // Auto-create a CoW snapshot before `pack update` (default: true)
	AutoPrune            *bool `json:"auto_prune"`              // Auto-prune expired pool versions after updates (default: false)
}

func boolPtr(v bool) *bool { return &v }

func (r *RetentionConfig) IsEnabled() bool {
	return r == nil || r.Enabled == nil || *r.Enabled
}

func (r *RetentionConfig) IsAutoSnapshotOnUpdate() bool {
	return r == nil || r.AutoSnapshotOnUpdate == nil || *r.AutoSnapshotOnUpdate
}

func (r *RetentionConfig) IsAutoPrune() bool {
	return r != nil && r.AutoPrune != nil && *r.AutoPrune
}

func (r *RetentionConfig) EffectiveDays() int {
	if r == nil || r.Days <= 0 {
		return 30
	}
	return r.Days
}

func (r *RetentionConfig) EffectiveMaxVersions() int {
	if r == nil || r.MaxVersionsPerMod <= 0 {
		return 5
	}
	return r.MaxVersionsPerMod
}

func (r *RetentionConfig) EffectiveMaxSnapshots() int {
	if r == nil || r.MaxSnapshots <= 0 {
		return 15
	}
	return r.MaxSnapshots
}

func (r *RetentionConfig) applyDefaults() {
	if r.Enabled == nil {
		r.Enabled = boolPtr(true)
	}
	if r.Days <= 0 {
		r.Days = 30
	}
	if r.MaxVersionsPerMod <= 0 {
		r.MaxVersionsPerMod = 5
	}
	if r.MaxSnapshots <= 0 {
		r.MaxSnapshots = 15
	}
	if r.AutoSnapshotOnUpdate == nil {
		r.AutoSnapshotOnUpdate = boolPtr(true)
	}
	if r.AutoPrune == nil {
		r.AutoPrune = boolPtr(false)
	}
}

// CompressionConfig controls smart lossless mod archive optimization and
// file-level cold deduplication for inactive/retained mod versions.
type CompressionConfig struct {
	Enabled              *bool  `json:"enabled"`                           // Enable lossless compression & cold dedup features (default: true)
	Mode                 string `json:"mode"`                              // "auto" (oxipng if available, else deflate-9), "zip", "oxipng", "off"
	Level                int    `json:"level"`                             // Compression effort 1-6 (default: 2; higher = slower oxipng passes)
	MinSizeMB            int    `json:"min_size_mb"`                       // Skip archives smaller than this in MiB (default: 1)
	MinSavingsPercent    int    `json:"min_savings_percent"`               // Only replace an archive if at least this % is saved (default: 2)
	AutoOptimizeOnIngest *bool  `json:"auto_optimize_on_ingest"`           // Auto-optimize new zips on download/import (default: false)
	ColdDedup            *bool  `json:"cold_dedup"`                        // Enable file-level deduplication for inactive/retained versions (default: true)
	AutoColdDedup        *bool  `json:"auto_cold_dedup"`                   // Auto-deduplicate superseded versions after pack updates (default: false)
	OxipngPath           string `json:"oxipng_path,omitempty"`             // Optional custom path to oxipng binary (default: auto-detected on PATH)
}

func (c *CompressionConfig) IsEnabled() bool {
	return c == nil || c.Enabled == nil || *c.Enabled
}

func (c *CompressionConfig) EffectiveMode() string {
	if c == nil || !c.IsEnabled() {
		return "off"
	}
	switch strings.ToLower(strings.TrimSpace(c.Mode)) {
	case "off", "zip", "oxipng", "auto":
		return strings.ToLower(strings.TrimSpace(c.Mode))
	default:
		return "auto"
	}
}

func (c *CompressionConfig) EffectiveLevel() int {
	if c == nil || c.Level <= 0 {
		return 2
	}
	if c.Level > 6 {
		return 6
	}
	return c.Level
}

func (c *CompressionConfig) EffectiveMinSizeMB() int {
	if c == nil || c.MinSizeMB <= 0 {
		return 1
	}
	return c.MinSizeMB
}

func (c *CompressionConfig) EffectiveMinSizeBytes() int64 {
	return int64(c.EffectiveMinSizeMB()) * 1024 * 1024
}

func (c *CompressionConfig) EffectiveMinSavingsPercent() int {
	if c == nil || c.MinSavingsPercent <= 0 {
		return 2
	}
	if c.MinSavingsPercent > 90 {
		return 90
	}
	return c.MinSavingsPercent
}

func (c *CompressionConfig) IsAutoOptimizeOnIngest() bool {
	return c != nil && c.IsEnabled() && c.AutoOptimizeOnIngest != nil && *c.AutoOptimizeOnIngest
}

func (c *CompressionConfig) IsColdDedupEnabled() bool {
	return c == nil || (c.IsEnabled() && (c.ColdDedup == nil || *c.ColdDedup))
}

func (c *CompressionConfig) IsAutoColdDedup() bool {
	return c != nil && c.IsColdDedupEnabled() && c.AutoColdDedup != nil && *c.AutoColdDedup
}

// ResolveOxipng returns the executable path to oxipng if configured, bundled next to
// the running fmm executable (release archives), or found on PATH (Nix wrapper / system).
func (c *CompressionConfig) ResolveOxipng() string {
	if c != nil && strings.TrimSpace(c.OxipngPath) != "" {
		custom := strings.TrimSpace(c.OxipngPath)
		if p, err := exec.LookPath(custom); err == nil {
			return p
		}
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			return custom
		}
		return ""
	}

	binName := "oxipng"
	if runtime.GOOS == "windows" {
		binName = "oxipng.exe"
	}
	if exe, err := os.Executable(); err == nil {
		dirs := []string{filepath.Dir(exe)}
		if realExe, rerr := filepath.EvalSymlinks(exe); rerr == nil && filepath.Dir(realExe) != dirs[0] {
			dirs = append(dirs, filepath.Dir(realExe))
		}
		for _, dir := range dirs {
			cand := filepath.Join(dir, binName)
			if st, serr := os.Stat(cand); serr == nil && !st.IsDir() {
				return cand
			}
		}
	}

	if p, err := exec.LookPath("oxipng"); err == nil {
		return p
	}
	return ""
}

func (c *CompressionConfig) applyDefaults() {
	if c.Enabled == nil {
		c.Enabled = boolPtr(true)
	}
	if strings.TrimSpace(c.Mode) == "" {
		c.Mode = "auto"
	}
	if c.Level <= 0 {
		c.Level = 2
	} else if c.Level > 6 {
		c.Level = 6
	}
	if c.MinSizeMB <= 0 {
		c.MinSizeMB = 1
	}
	if c.MinSavingsPercent <= 0 {
		c.MinSavingsPercent = 2
	}
	if c.AutoOptimizeOnIngest == nil {
		c.AutoOptimizeOnIngest = boolPtr(false)
	}
	if c.ColdDedup == nil {
		c.ColdDedup = boolPtr(true)
	}
	if c.AutoColdDedup == nil {
		c.AutoColdDedup = boolPtr(false)
	}
}

// WebConfig controls the optional built-in localhost Web UI (`fmm web`) and shared UI preferences.
type WebConfig struct {
	Addr             string            `json:"addr,omitempty"`               // Default listen address (default: "127.0.0.1:4777")
	OpenBrowser      *bool             `json:"open_browser"`                 // Auto-open browser when launching `fmm web` (default: true)
	CacheThumbnails  *bool             `json:"cache_thumbnails"`             // Cache Mod Portal thumbnail images locally on disk (default: true)
	ShowThumbnails   *bool             `json:"show_thumbnails"`              // Render mod thumbnail images in the UI (default: true)
	ThumbnailCacheMB int               `json:"thumbnail_cache_mb,omitempty"` // Soft disk budget for cached thumbnails in MiB (default: 150)
	Compact          *bool             `json:"compact"`                      // Compact mod list density (default: false)
	UIScale          int               `json:"ui_scale,omitempty"`           // UI scale percentage 75-130 (default: 100)
	Theme            string            `json:"theme,omitempty"`              // Built-in theme preset: "prism", "catppuccin-mocha", "gruvbox", "nord", "tokyo-night", "factorio", "oled"
	ThemeColors      map[string]string `json:"theme_colors,omitempty"`       // Optional custom hex color overrides (bg, surface, well, hover, border, text, muted, accent, accent_text, secondary)
}

func (w *WebConfig) EffectiveTheme() string {
	if w == nil || strings.TrimSpace(w.Theme) == "" {
		return "prism"
	}
	return strings.ToLower(strings.TrimSpace(w.Theme))
}

func (w *WebConfig) EffectiveAddr() string {
	if w == nil || strings.TrimSpace(w.Addr) == "" {
		return "127.0.0.1:4777"
	}
	return strings.TrimSpace(w.Addr)
}

func (w *WebConfig) IsOpenBrowser() bool {
	return w == nil || w.OpenBrowser == nil || *w.OpenBrowser
}

func (w *WebConfig) IsCacheThumbnails() bool {
	return w == nil || w.CacheThumbnails == nil || *w.CacheThumbnails
}

func (w *WebConfig) IsShowThumbnails() bool {
	return w == nil || w.ShowThumbnails == nil || *w.ShowThumbnails
}

func (w *WebConfig) IsCompact() bool {
	return w != nil && w.Compact != nil && *w.Compact
}

func (w *WebConfig) EffectiveUIScale() int {
	if w == nil || w.UIScale <= 0 {
		return 100
	}
	if w.UIScale < 75 {
		return 75
	}
	if w.UIScale > 130 {
		return 130
	}
	return w.UIScale
}

func (w *WebConfig) EffectiveThumbnailCacheMB() int {
	if w == nil || w.ThumbnailCacheMB <= 0 {
		return 150
	}
	return w.ThumbnailCacheMB
}

func (w *WebConfig) EffectiveThumbnailCacheBytes() int64 {
	return int64(w.EffectiveThumbnailCacheMB()) * 1024 * 1024
}

func (w *WebConfig) applyDefaults() {
	if strings.TrimSpace(w.Addr) == "" {
		w.Addr = "127.0.0.1:4777"
	}
	if w.OpenBrowser == nil {
		w.OpenBrowser = boolPtr(true)
	}
	if w.CacheThumbnails == nil {
		w.CacheThumbnails = boolPtr(true)
	}
	if w.ShowThumbnails == nil {
		w.ShowThumbnails = boolPtr(true)
	}
	if w.ThumbnailCacheMB <= 0 {
		w.ThumbnailCacheMB = 150
	}
	if w.Compact == nil {
		w.Compact = boolPtr(false)
	}
	if w.UIScale <= 0 {
		w.UIScale = 100
	}
	if strings.TrimSpace(w.Theme) == "" {
		w.Theme = "prism"
	}
}

// DesktopConfig controls the optional native Wails desktop window (`fmm-desktop`).
// Fully declarative in ~/.config/fmm/config.json and NixOS Home Manager.
type DesktopConfig struct {
	Width             int    `json:"width,omitempty"`          // Initial window width (default: 1120)
	Height            int    `json:"height,omitempty"`         // Initial window height (default: 720)
	StartState        string `json:"start_state,omitempty"`    // "normal", "maximised", or "fullscreen" (default: "normal")
	Frameless         *bool  `json:"frameless"`                // Hide OS window titlebar/borders (default: false)
	DisableDMABUF     *bool  `json:"disable_dmabuf_renderer"`  // Set WEBKIT_DISABLE_DMABUF_RENDERER=1 on Linux Wayland (default: true)
	ClearWaylandHints *bool  `json:"clear_wayland_hints"`      // Clear GTK max-size hints so tiling/fullscreen fills edge-to-edge (default: true)
	DebugInspector    *bool  `json:"debug_inspector"`          // Open WebKit DevTools inspector on startup (default: false)
}

func (d *DesktopConfig) EffectiveWidth() int {
	if d == nil || d.Width < 400 {
		return 1120
	}
	return d.Width
}

func (d *DesktopConfig) EffectiveHeight() int {
	if d == nil || d.Height < 300 {
		return 720
	}
	return d.Height
}

func (d *DesktopConfig) EffectiveStartState() string {
	if d == nil {
		return "normal"
	}
	switch strings.ToLower(strings.TrimSpace(d.StartState)) {
	case "maximised", "maximized":
		return "maximised"
	case "fullscreen":
		return "fullscreen"
	default:
		return "normal"
	}
}

func (d *DesktopConfig) IsFrameless() bool {
	return d != nil && d.Frameless != nil && *d.Frameless
}

func (d *DesktopConfig) IsDisableDMABUF() bool {
	return d == nil || d.DisableDMABUF == nil || *d.DisableDMABUF
}

func (d *DesktopConfig) IsClearWaylandHints() bool {
	return d == nil || d.ClearWaylandHints == nil || *d.ClearWaylandHints
}

func (d *DesktopConfig) IsDebugInspector() bool {
	return d != nil && d.DebugInspector != nil && *d.DebugInspector
}

func (d *DesktopConfig) applyDefaults() {
	if d.Width < 400 {
		d.Width = 1120
	}
	if d.Height < 300 {
		d.Height = 720
	}
	d.StartState = d.EffectiveStartState()
	if d.Frameless == nil {
		d.Frameless = boolPtr(false)
	}
	if d.DisableDMABUF == nil {
		d.DisableDMABUF = boolPtr(true)
	}
	if d.ClearWaylandHints == nil {
		d.ClearWaylandHints = boolPtr(true)
	}
	if d.DebugInspector == nil {
		d.DebugInspector = boolPtr(false)
	}
}

// Config holds declarative user and application configuration for FMM (~/.config/fmm/config.json).
// Works seamlessly both as a normal editable file and as a read-only NixOS Home Manager symlink!
type Config struct {
	DataDir              string            `json:"data_dir"`
	FactorioDataDir      string            `json:"factorio_data_dir"`
	FactorioBinary       string            `json:"factorio_binary"`
	LaunchWrapper        string            `json:"launch_wrapper,omitempty"` // "", "auto", "direct", "steam", or custom wrapper e.g. "gamemoderun steam-run"
	FactorioVersion      string            `json:"factorio_version"`
	Username             string            `json:"username,omitempty"`
	Token                string            `json:"token,omitempty"`
	CacheTTLHours         int               `json:"cache_ttl_hours"`
	AutoSyncCatalog       *bool             `json:"auto_sync_catalog"`                  // Auto-sync Mod Portal SQLite catalog on startup when empty/stale (default: true)
	AutoSyncIntervalHours int               `json:"auto_sync_interval_hours,omitempty"` // Optional periodic background sync interval in hours for web/desktop (0 = startup check only)
	LinkMode              string            `json:"link_mode"`                          // "auto", "symlink", "hardlink", "reflink", "copy"
	Concurrency          int               `json:"concurrency"`
	AutoBackupOnActivate *bool             `json:"auto_backup_on_activate"`
	AutoSyncSettingsBack *bool             `json:"auto_sync_settings_back"`
	DefaultSpaceAge      *bool             `json:"default_space_age"`
	DefaultIsolatedSaves *bool             `json:"default_isolated_saves"` // Give new packs isolated saves (Steam Cloud-safe via --config, default: false)
	DefaultPortalSort    string            `json:"default_portal_sort"`    // "downloads", "updated", "score", "name"
	AutoResolveDeps      *bool             `json:"auto_resolve_deps"`
	Retention            RetentionConfig   `json:"retention"`
	Compression          CompressionConfig `json:"compression"`
	Web                  WebConfig         `json:"web"`
	Desktop              DesktopConfig     `json:"desktop"`
	Keybinds             KeybindsConfig    `json:"keybinds"`

	// Runtime state (persisted in <DataDir>/state.json so read-only Nix configs never fail on activate!).
	ActivePack string `json:"active_pack,omitempty"`
}

// RuntimeState is stored in <DataDir>/state.json separately from declarative config.json.
type RuntimeState struct {
	ActivePack    string            `json:"active_pack,omitempty"`
	UITheme       string            `json:"ui_theme,omitempty"`
	UIThemeColors map[string]string `json:"ui_theme_colors,omitempty"`
}

// Credentials holds Factorio Mod Portal authentication details.
type Credentials struct {
	Username string
	Token    string
	Source   string // "env", "config", "player-data.json", or ""
}

func (c *Config) IsAutoBackupOnActivate() bool {
	return c.AutoBackupOnActivate == nil || *c.AutoBackupOnActivate
}

func (c *Config) IsAutoSyncSettingsBack() bool {
	return c.AutoSyncSettingsBack == nil || *c.AutoSyncSettingsBack
}

func (c *Config) IsDefaultSpaceAge() bool {
	return c.DefaultSpaceAge == nil || *c.DefaultSpaceAge
}

func (c *Config) IsDefaultIsolatedSaves() bool {
	return c.DefaultIsolatedSaves != nil && *c.DefaultIsolatedSaves
}

func (c *Config) IsAutoResolveDeps() bool {
	return c.AutoResolveDeps == nil || *c.AutoResolveDeps
}

func (c *Config) IsAutoSyncCatalog() bool {
	return c.AutoSyncCatalog == nil || *c.AutoSyncCatalog
}

func (c *Config) EffectiveAutoSyncInterval() time.Duration {
	if c == nil || c.AutoSyncIntervalHours <= 0 {
		return 0
	}
	return time.Duration(c.AutoSyncIntervalHours) * time.Hour
}

// DefaultConfigDir returns the config directory path (~/.config/fmm or OS equivalent).
func DefaultConfigDir() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "fmm"), nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "fmm"), nil
}

// DefaultDataDir returns the data directory path (~/.local/share/fmm or OS equivalent).
func DefaultDataDir() (string, error) {
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		return filepath.Join(xdg, "fmm"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "fmm"), nil
	case "windows":
		if appData := os.Getenv("LOCALAPPDATA"); appData != "" {
			return filepath.Join(appData, "fmm"), nil
		}
		return filepath.Join(home, "AppData", "Local", "fmm"), nil
	default:
		return filepath.Join(home, ".local", "share", "fmm"), nil
	}
}

// ConfigFilePath returns the path to config.json.
func ConfigFilePath() (string, error) {
	if custom := os.Getenv("FMM_CONFIG"); custom != "" {
		return custom, nil
	}
	dir, err := DefaultConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// Default returns a Config populated with sensible OS-aware and auto-detected Factorio defaults.
func Default() (*Config, error) {
	dataDir, err := DefaultDataDir()
	if err != nil {
		return nil, err
	}
	if customData := os.Getenv("FMM_DATA_DIR"); customData != "" {
		dataDir = customData
	}
	facData := detectFactorioDataDir()
	facBin := detectFactorioBinary()
	facVer, _ := DetectFactorioVersion(facBin, facData)
	if facVer == "" {
		facVer = "2.0"
	}
	cfg := &Config{
		DataDir:              dataDir,
		FactorioDataDir:      facData,
		FactorioBinary:       facBin,
		FactorioVersion:      facVer,
		CacheTTLHours:         24,
		AutoSyncCatalog:       boolPtr(true),
		AutoSyncIntervalHours: 0,
		LinkMode:              "auto",
		Concurrency:          6,
		AutoBackupOnActivate: boolPtr(true),
		AutoSyncSettingsBack: boolPtr(true),
		DefaultSpaceAge:      boolPtr(true),
		DefaultIsolatedSaves: boolPtr(false),
		DefaultPortalSort:    "downloads",
		AutoResolveDeps:      boolPtr(true),
		Keybinds:             DefaultKeybinds(),
	}
	cfg.Retention.applyDefaults()
	cfg.Compression.applyDefaults()
	cfg.Web.applyDefaults()
	cfg.Desktop.applyDefaults()
	return cfg, nil
}

// Load reads config.json and runtime state.json from disk, filling any missing options with defaults.
func Load() (*Config, error) {
	cfg, err := Default()
	if err != nil {
		return nil, err
	}
	path, err := ConfigFilePath()
	if err == nil {
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			if !errors.Is(readErr, os.ErrNotExist) {
				return nil, readErr
			}
		} else {
			// Reset Keybinds before unmarshal so user overrides merge cleanly on top of defaults.
			cfg.Keybinds = KeybindsConfig{}
			if err := json.Unmarshal(raw, cfg); err != nil {
				return nil, fmt.Errorf("parse config %s: %w", path, err)
			}
		}
	}

	if cfg.DataDir == "" {
		if d, err := DefaultDataDir(); err == nil {
			cfg.DataDir = d
		}
	}
	if customData := os.Getenv("FMM_DATA_DIR"); customData != "" {
		cfg.DataDir = customData
	}
	if cfg.FactorioDataDir == "" {
		cfg.FactorioDataDir = detectFactorioDataDir()
	}
	if cfg.FactorioBinary == "" {
		cfg.FactorioBinary = detectFactorioBinary()
	}
	if cfg.FactorioVersion == "" {
		if v, _ := DetectFactorioVersion(cfg.FactorioBinary, cfg.FactorioDataDir); v != "" {
			cfg.FactorioVersion = v
		} else {
			cfg.FactorioVersion = "2.0"
		}
	}
	if cfg.CacheTTLHours <= 0 {
		cfg.CacheTTLHours = 24
	}
	if cfg.AutoSyncCatalog == nil {
		cfg.AutoSyncCatalog = boolPtr(true)
	}
	if cfg.AutoSyncIntervalHours < 0 {
		cfg.AutoSyncIntervalHours = 0
	}
	if cfg.LinkMode == "" {
		cfg.LinkMode = "auto"
	}
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 6
	}
	if cfg.DefaultPortalSort == "" {
		cfg.DefaultPortalSort = "downloads"
	}
	if cfg.AutoBackupOnActivate == nil {
		cfg.AutoBackupOnActivate = boolPtr(true)
	}
	if cfg.AutoSyncSettingsBack == nil {
		cfg.AutoSyncSettingsBack = boolPtr(true)
	}
	if cfg.DefaultSpaceAge == nil {
		cfg.DefaultSpaceAge = boolPtr(true)
	}
	if cfg.DefaultIsolatedSaves == nil {
		cfg.DefaultIsolatedSaves = boolPtr(false)
	}
	if cfg.AutoResolveDeps == nil {
		cfg.AutoResolveDeps = boolPtr(true)
	}
	cfg.Retention.applyDefaults()
	cfg.Compression.applyDefaults()
	cfg.Web.applyDefaults()
	cfg.Desktop.applyDefaults()
	cfg.Keybinds.MergeDefaults()

	// Load mutable runtime state (ActivePack, live UI theme override) from <DataDir>/state.json.
	if st, err := cfg.loadState(); err == nil {
		if st.ActivePack != "" {
			cfg.ActivePack = st.ActivePack
		}
		if st.UITheme != "" {
			cfg.Web.Theme = st.UITheme
		}
		if len(st.UIThemeColors) > 0 {
			cfg.Web.ThemeColors = st.UIThemeColors
		}
	}

	return cfg, nil
}

// Save writes the declarative configuration to ~/.config/fmm/config.json.
// If config.json is managed as a read-only Nix store symlink, returns a clear, helpful error.
func (c *Config) Save() error {
	path, err := ConfigFilePath()
	if err != nil {
		return err
	}
	if isReadOnlyNixLink(path) {
		return fmt.Errorf("%s is managed by Nix (/nix/store) and is read-only — edit it in your NixOS/Home Manager config instead", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// Do not clutter declarative config.json with mutable ActivePack (stored in state.json).
	copyCfg := *c
	copyCfg.ActivePack = ""
	data, err := json.MarshalIndent(copyCfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o600)
}

// SaveActivePack persists ActivePack to mutable <DataDir>/state.json so it works seamlessly
// even when ~/.config/fmm/config.json is a read-only NixOS Home Manager symlink!
func (c *Config) SaveActivePack(packID string) error {
	c.ActivePack = packID
	st, _ := c.loadState()
	st.ActivePack = packID
	return c.saveState(st)
}

// SaveUITheme persists the selected Web/Desktop UI theme and optional custom color overrides
// to mutable <DataDir>/state.json so theme changes persist across restarts and never revert
// even when ~/.config/fmm/config.json is a read-only NixOS symlink or WebKitGTK blocks localStorage.
func (c *Config) SaveUITheme(theme string, colors map[string]string) error {
	t := strings.ToLower(strings.TrimSpace(theme))
	if t == "" {
		t = "prism"
	}
	c.Web.Theme = t
	if len(colors) == 0 {
		c.Web.ThemeColors = nil
	} else {
		cp := make(map[string]string, len(colors))
		for k, v := range colors {
			cp[k] = v
		}
		c.Web.ThemeColors = cp
	}
	st, _ := c.loadState()
	st.UITheme = c.Web.Theme
	st.UIThemeColors = c.Web.ThemeColors
	return c.saveState(st)
}

// StateFilePath returns the path to mutable runtime state.json.
func (c *Config) StateFilePath() string {
	return filepath.Join(c.DataDir, "state.json")
}

func (c *Config) loadState() (RuntimeState, error) {
	var st RuntimeState
	raw, err := os.ReadFile(c.StateFilePath())
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return st, err
	}
	return st, nil
}

func (c *Config) saveState(st RuntimeState) error {
	p := c.StateFilePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func isReadOnlyNixLink(path string) bool {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	return strings.HasPrefix(target, "/nix/store/")
}

// IsNixManaged reports whether config.json is a read-only symlink into /nix/store.
func (c *Config) IsNixManaged() bool {
	path, err := ConfigFilePath()
	if err != nil {
		return false
	}
	return isReadOnlyNixLink(path)
}

// EnsureDirs creates the application data directories.
func (c *Config) EnsureDirs() error {
	dirs := []string{
		c.DataDir,
		c.PacksDir(),
		c.PoolDir(),
		c.DownloadsDir(),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// PacksDir returns the directory containing isolated modpack folders.
func (c *Config) PacksDir() string {
	return filepath.Join(c.DataDir, "packs")
}

// PoolDir returns the deduplicated shared mod cache pool directory.
func (c *Config) PoolDir() string {
	return filepath.Join(c.DataDir, "pool")
}

// DownloadsDir returns the legacy/secondary download cache directory.
func (c *Config) DownloadsDir() string {
	return filepath.Join(c.DataDir, "downloads")
}

// ThumbnailsDir returns the local disk cache directory for Mod Portal thumbnail images.
func (c *Config) ThumbnailsDir() string {
	return filepath.Join(c.DataDir, "thumbnails")
}

// CacheDBPath returns the path to the SQLite API cache database.
func (c *Config) CacheDBPath() string {
	return filepath.Join(c.DataDir, "cache.db")
}

// FactorioModsDir returns the live Factorio mods directory.
func (c *Config) FactorioModsDir() string {
	if c.FactorioDataDir == "" {
		return ""
	}
	return filepath.Join(c.FactorioDataDir, "mods")
}

// WorkerCount returns the bounded number of worker goroutines configured.
func (c *Config) WorkerCount() int {
	if c.Concurrency <= 0 {
		return 6
	}
	if c.Concurrency > 32 {
		return 32
	}
	return c.Concurrency
}

// ResolveCredentials finds Factorio credentials from env, config, or player-data.json.
func (c *Config) ResolveCredentials() Credentials {
	if u, t := os.Getenv("FACTORIO_USERNAME"), os.Getenv("FACTORIO_TOKEN"); u != "" && t != "" {
		return Credentials{Username: u, Token: t, Source: "env"}
	}
	if c.Username != "" && c.Token != "" {
		return Credentials{Username: c.Username, Token: c.Token, Source: "config"}
	}
	if c.FactorioDataDir != "" {
		p := filepath.Join(c.FactorioDataDir, "player-data.json")
		if u, t, ok := readPlayerData(p); ok {
			return Credentials{Username: u, Token: t, Source: p}
		}
	}
	for _, dir := range candidateFactorioDataDirs() {
		p := filepath.Join(dir, "player-data.json")
		if u, t, ok := readPlayerData(p); ok {
			return Credentials{Username: u, Token: t, Source: p}
		}
	}
	return Credentials{}
}

var logVersionRegex = regexp.MustCompile(`Factorio\s+(\d+\.\d+)(?:\.\d+)?`)

// BuiltinModInfo describes an official built-in mod discovered inside Factorio's data/ folder.
type BuiltinModInfo struct {
	Name    string
	Title   string
	Version string
}

// DetectFactorioInstallDataDir locates Factorio's read-only data/ folder (containing base/, space-age/, recycler/, etc.).
func DetectFactorioInstallDataDir(factorioBinary string) string {
	if factorioBinary == "" {
		return ""
	}
	resolved := factorioBinary
	if target, err := filepath.EvalSymlinks(factorioBinary); err == nil {
		resolved = target
	}
	dir := filepath.Dir(resolved)
	for i := 0; i < 4; i++ {
		candidates := []string{
			filepath.Join(dir, "data"),
			filepath.Join(dir, "Resources", "data"),
		}
		for _, c := range candidates {
			if _, err := os.Stat(filepath.Join(c, "base", "info.json")); err == nil {
				return c
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

// DetectBuiltinMods scans Factorio's installed data/ directory for every built-in/DLC mod
// (such as base, elevated-rails, quality, recycler, space-age, or any future official mods).
func DetectBuiltinMods(factorioBinary string) []BuiltinModInfo {
	dataDir := DetectFactorioInstallDataDir(factorioBinary)
	if dataDir == "" {
		return nil
	}
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return nil
	}
	var out []BuiltinModInfo
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		infoPath := filepath.Join(dataDir, entry.Name(), "info.json")
		raw, err := os.ReadFile(infoPath)
		if err != nil {
			continue
		}
		var info struct {
			Name    string `json:"name"`
			Title   string `json:"title"`
			Version string `json:"version"`
		}
		if err := json.Unmarshal(raw, &info); err != nil {
			continue
		}
		name := strings.TrimSpace(info.Name)
		if name == "" {
			name = entry.Name()
		}
		title := strings.TrimSpace(info.Title)
		if title == "" {
			title = name
		}
		out = append(out, BuiltinModInfo{
			Name:    name,
			Title:   title,
			Version: strings.TrimSpace(info.Version),
		})
	}
	return out
}

// DetectFactorioVersion auto-detects the installed Factorio major.minor version (e.g. "2.1")
// by checking base/info.json near the Factorio binary, factorio-current.log, or `factorio --version`.
func DetectFactorioVersion(factorioBinary, factorioDataDir string) (version string, source string) {
	if dataDir := DetectFactorioInstallDataDir(factorioBinary); dataDir != "" {
		p := filepath.Join(dataDir, "base", "info.json")
		if mm, ok := readBaseInfoMajorMinor(p); ok {
			return mm, p
		}
	}

	logDirs := []string{}
	if factorioDataDir != "" {
		logDirs = append(logDirs, factorioDataDir)
	}
	logDirs = append(logDirs, candidateFactorioDataDirs()...)
	for _, d := range logDirs {
		logPath := filepath.Join(d, "factorio-current.log")
		if mm, ok := readLogMajorMinor(logPath); ok {
			return mm, logPath
		}
	}

	if factorioBinary != "" {
		if _, err := os.Stat(factorioBinary); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			out, err := exec.CommandContext(ctx, factorioBinary, "--version").CombinedOutput()
			if err == nil {
				if m := logVersionRegex.FindSubmatch(out); len(m) == 2 {
					return string(m[1]), "factorio --version"
				}
			}
		}
	}

	return "", ""
}

func readBaseInfoMajorMinor(infoPath string) (string, bool) {
	raw, err := os.ReadFile(infoPath)
	if err != nil {
		return "", false
	}
	var info struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &info); err != nil {
		return "", false
	}
	return extractMajorMinor(info.Version)
}

func readLogMajorMinor(logPath string) (string, bool) {
	f, err := os.Open(logPath)
	if err != nil {
		return "", false
	}
	defer f.Close()
	buf := make([]byte, 4096)
	n, _ := f.Read(buf)
	if n <= 0 {
		return "", false
	}
	if m := logVersionRegex.FindSubmatch(buf[:n]); len(m) == 2 {
		return string(m[1]), true
	}
	return "", false
}

func extractMajorMinor(ver string) (string, bool) {
	parts := strings.Split(strings.TrimSpace(ver), ".")
	if len(parts) < 2 {
		return "", false
	}
	return parts[0] + "." + parts[1], true
}

func readPlayerData(path string) (string, string, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", "", false
	}
	var pd struct {
		ServiceUsername string `json:"service-username"`
		ServiceToken    string `json:"service-token"`
	}
	if err := json.Unmarshal(raw, &pd); err != nil {
		return "", "", false
	}
	u := strings.TrimSpace(pd.ServiceUsername)
	t := strings.TrimSpace(pd.ServiceToken)
	if u == "" || t == "" {
		return "", "", false
	}
	return u, t, true
}

func candidateFactorioDataDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	switch runtime.GOOS {
	case "darwin":
		return []string{
			filepath.Join(home, "Library", "Application Support", "factorio"),
		}
	case "windows":
		var dirs []string
		if appData := os.Getenv("APPDATA"); appData != "" {
			dirs = append(dirs, filepath.Join(appData, "Factorio"))
		}
		if home != "" {
			dirs = append(dirs, filepath.Join(home, "AppData", "Roaming", "Factorio"))
		}
		return dirs
	default:
		return []string{
			filepath.Join(home, ".factorio"),
			filepath.Join(home, ".var", "app", "com.valvesoftware.Steam", ".factorio"),
			filepath.Join(home, ".local", "share", "factorio"),
		}
	}
}

func detectFactorioDataDir() string {
	candidates := candidateFactorioDataDirs()
	for _, dir := range candidates {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return dir
		}
	}
	if len(candidates) > 0 {
		return candidates[0]
	}
	return ""
}

var steamVDFPathRegex = regexp.MustCompile(`"path"\s+"([^"]+)"`)

func detectSteamLibraryPaths(vdfPath string) []string {
	raw, err := os.ReadFile(vdfPath)
	if err != nil {
		return nil
	}
	matches := steamVDFPathRegex.FindAllSubmatch(raw, -1)
	var out []string
	for _, m := range matches {
		if len(m) == 2 {
			p := strings.ReplaceAll(string(m[1]), `\\`, `\`)
			out = append(out, p)
		}
	}
	return out
}

func detectFactorioBinary() string {
	binName := "factorio"
	if runtime.GOOS == "windows" {
		binName = "factorio.exe"
	}
	if p, err := exec.LookPath(binName); err == nil {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	var candidates []string
	switch runtime.GOOS {
	case "darwin":
		candidates = []string{
			filepath.Join(home, "Library", "Application Support", "Steam", "steamapps", "common", "Factorio", "factorio.app", "Contents", "MacOS", "factorio"),
			"/Applications/factorio.app/Contents/MacOS/factorio",
			"/Applications/Factorio.app/Contents/MacOS/factorio",
			filepath.Join(home, "Applications", "factorio.app", "Contents", "MacOS", "factorio"),
			filepath.Join(home, "Applications", "Factorio.app", "Contents", "MacOS", "factorio"),
		}
		for _, lib := range detectSteamLibraryPaths(filepath.Join(home, "Library", "Application Support", "Steam", "steamapps", "libraryfolders.vdf")) {
			candidates = append(candidates,
				filepath.Join(lib, "steamapps", "common", "Factorio", "factorio.app", "Contents", "MacOS", "factorio"),
				filepath.Join(lib, "steamapps", "common", "Factorio", "Factorio.app", "Contents", "MacOS", "factorio"),
			)
		}
	case "windows":
		candidates = []string{
			`C:\Program Files (x86)\Steam\steamapps\common\Factorio\bin\x64\factorio.exe`,
			`C:\Program Files\Steam\steamapps\common\Factorio\bin\x64\factorio.exe`,
			`C:\Program Files\Factorio\bin\x64\factorio.exe`,
			`D:\SteamLibrary\steamapps\common\Factorio\bin\x64\factorio.exe`,
			`E:\SteamLibrary\steamapps\common\Factorio\bin\x64\factorio.exe`,
		}
		if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
			candidates = append(candidates, filepath.Join(localApp, "Programs", "Factorio", "bin", "x64", "factorio.exe"))
		}
		for _, lib := range detectSteamLibraryPaths(`C:\Program Files (x86)\Steam\steamapps\libraryfolders.vdf`) {
			candidates = append(candidates, filepath.Join(lib, "steamapps", "common", "Factorio", "bin", "x64", "factorio.exe"))
		}
	default:
		archDir := "x64_"
		if runtime.GOARCH == "arm64" {
			archDir = "arm64"
		}
		candidates = []string{
			filepath.Join(home, ".local", "share", "Steam", "steamapps", "common", "Factorio", "bin", "x64", "factorio"),
			filepath.Join(home, ".local", "share", "Steam", "steamapps", "common", "Factorio", "bin", archDir, "factorio"),
			filepath.Join(home, ".steam", "steam", "steamapps", "common", "Factorio", "bin", "x64", "factorio"),
			filepath.Join(home, ".steam", "steam", "steamapps", "common", "Factorio", "bin", archDir, "factorio"),
			filepath.Join(home, ".var", "app", "com.valvesoftware.Steam", ".local", "share", "Steam", "steamapps", "common", "Factorio", "bin", "x64", "factorio"),
			filepath.Join(home, ".var", "app", "com.valvesoftware.Steam", ".local", "share", "Steam", "steamapps", "common", "Factorio", "bin", archDir, "factorio"),
			"/usr/bin/factorio",
		}
		for _, lib := range detectSteamLibraryPaths(filepath.Join(home, ".local", "share", "Steam", "steamapps", "libraryfolders.vdf")) {
			candidates = append(candidates,
				filepath.Join(lib, "steamapps", "common", "Factorio", "bin", "x64", "factorio"),
				filepath.Join(lib, "steamapps", "common", "Factorio", "bin", archDir, "factorio"),
			)
		}
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}
