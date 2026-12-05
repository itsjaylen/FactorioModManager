package pack

import (
	"time"

	"github.com/jaylen/factorio-modpackmanager/internal/factorio"
)

// ModSource classifies where a mod in a pack originated.
type ModSource string

const (
	SourceBuiltin ModSource = "builtin"
	SourcePortal  ModSource = "portal"
	SourceLocal   ModSource = "local"
)

// ModEntry stores metadata for a single mod within a modpack.
type ModEntry struct {
	Name            string    `json:"name"`
	Title           string    `json:"title,omitempty"`
	Author          string    `json:"author,omitempty"`
	Version         string    `json:"version,omitempty"`
	FactorioVersion string    `json:"factorio_version,omitempty"`
	Enabled         bool      `json:"enabled"`
	Source          ModSource `json:"source"`
	FileName        string    `json:"file_name,omitempty"` // zip filename or unpacked dir name inside pack's mods/
	IsDir           bool      `json:"is_dir,omitempty"`    // true if unpacked mod directory
	SHA1            string    `json:"sha1,omitempty"`
	Dependencies    []string  `json:"dependencies,omitempty"`
	MissingFile     bool      `json:"missing_file,omitempty"`
	Pinned          bool      `json:"pinned,omitempty"`
}

// ModHistoryEntry records a previous version of a mod kept in the pool for rollback.
type ModHistoryEntry struct {
	Version    string    `json:"version"`
	FileName   string    `json:"file_name"`
	SHA1       string    `json:"sha1,omitempty"`
	Source     ModSource `json:"source"`
	ReplacedAt time.Time `json:"replaced_at"`
	ReplacedBy string    `json:"replaced_by,omitempty"`
}

// Manifest is stored as pack.json inside each isolated modpack folder.
type Manifest struct {
	ID              string                       `json:"id"`
	Name            string                       `json:"name"`
	Description     string                       `json:"description,omitempty"`
	Group           string                       `json:"group,omitempty"`
	Notes           string                       `json:"notes,omitempty"`
	IconFile        string                       `json:"icon_file,omitempty"`
	FactorioBinary  string                       `json:"factorio_binary,omitempty"`
	LaunchWrapper   string                       `json:"launch_wrapper,omitempty"`
	LaunchArgs      string                       `json:"launch_args,omitempty"`
	FactorioVersion string                       `json:"factorio_version"`
	IsolatedSaves   bool                         `json:"isolated_saves,omitempty"`
	LastPlayed      time.Time                    `json:"last_played,omitempty"`
	PlaytimeSeconds int64                        `json:"playtime_seconds,omitempty"`
	CreatedAt       time.Time                    `json:"created_at"`
	UpdatedAt       time.Time                    `json:"updated_at"`
	Mods            map[string]ModEntry          `json:"mods"`
	History         map[string][]ModHistoryEntry `json:"history,omitempty"`
	Presets         map[string]ModPreset         `json:"presets,omitempty"`
}

// Snapshot captures a point-in-time state of an entire modpack (manifest, mod-list.json,
// mod-settings.dat, unpacked local mods via CoW reflinks, and pool-deduplicated zip references).
type Snapshot struct {
	ID              string    `json:"id"`
	PackID          string    `json:"pack_id"`
	Label           string    `json:"label,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	RetainUntil     time.Time `json:"retain_until,omitempty"`
	FactorioVersion string    `json:"factorio_version"`
	ModCount        int       `json:"mod_count"`
	EnabledCount    int       `json:"enabled_count"`
	HasSettings     bool      `json:"has_settings"`
	CoWFiles        int       `json:"cow_files"`
	RegularFiles    int       `json:"regular_files"`
	Manifest        Manifest  `json:"manifest"`
}

// ItemProgressFunc receives item-level progress for multi-mod operations
// such as snapshotting, restoring, importing, and updating.
type ItemProgressFunc func(done, total int, item string)

// RollbackCandidate represents a retained previous version of a mod available in the pool.
type RollbackCandidate struct {
	ModName     string
	Version     string
	FileName    string
	PooledPath  string
	ReplacedAt  time.Time
	RetainUntil time.Time
	FromHistory bool
}

// PackSummary provides a lightweight overview of a modpack for listing in CLI/TUI.
type PackSummary struct {
	ID              string
	Name            string
	Description     string
	Group           string
	FactorioVersion string
	Dir             string
	ModsDir         string
	TotalMods       int
	EnabledMods     int
	LocalMods       int
	HasSettings     bool
	SettingsSize    int64
	HasIcon         bool
	IconUpdatedAt   int64
	IsolatedSaves   bool
	IsActive        bool
	FactorioBinary  string
	LastPlayed      time.Time
	PlaytimeSeconds int64
	Running         bool
	RunningPID      int
	UpdatedAt       time.Time
}

// RunningInstance describes an active Factorio process launched and tracked by FMM.
type RunningInstance struct {
	PackID    string    `json:"pack_id"`
	PID       int       `json:"pid"`
	StartedAt time.Time `json:"started_at"`
	Via       string    `json:"via"`
	LogPath   string    `json:"log_path,omitempty"`
}

// UpdateStatus reports the update check outcome for a single mod in a pack.
type UpdateStatus struct {
	ModName        string
	Source         ModSource
	CurrentVersion string
	LatestVersion  string
	HasUpdate      bool
	Pinned         bool
	Status         string // "up_to_date", "update_available", "pinned", "local", "builtin", "incompatible", "error"
	Message        string
	Changelog      string // Extracted changelog entries newer than CurrentVersion (when available)
}

// InstallResult summarizes the result of installing mods into a pack.
type InstallResult struct {
	Installed  []string
	FromPool   []string // Mods satisfied instantaneously from the local Mod Cache Pool
	Downloaded []string // Mods newly downloaded from the Factorio Mod Portal into the Pool
	Enabled    []string
	Skipped    []string
	Unresolved []string
	Conflicts  []string
	Warnings   []string
}

// ExportManifest is the portable JSON format used for sharing/importing modpacks.
type ExportManifest struct {
	FormatVersion   int              `json:"format_version"`
	ExportedAt      time.Time        `json:"exported_at"`
	Name            string           `json:"name"`
	Description     string           `json:"description,omitempty"`
	FactorioVersion string           `json:"factorio_version"`
	Mods            []ExportModEntry `json:"mods"`
}

// ExportModEntry represents a mod entry in a portable pack export.
type ExportModEntry struct {
	Name       string    `json:"name"`
	Version    string    `json:"version,omitempty"`
	Enabled    bool      `json:"enabled"`
	Source     ModSource `json:"source"`
	FileName   string    `json:"file_name,omitempty"`
	Bundled    bool      `json:"bundled,omitempty"`
	BundledDir bool      `json:"bundled_dir,omitempty"`
}

// ToFactorioModList builds a Factorio-compatible mod-list.json payload from a pack Manifest.
func (m *Manifest) ToFactorioModList() *factorio.ModList {
	ml := &factorio.ModList{
		Mods: make([]factorio.ModListEntry, 0, len(m.Mods)),
	}
	for _, entry := range m.Mods {
		ml.Mods = append(ml.Mods, factorio.ModListEntry{
			Name:    entry.Name,
			Enabled: entry.Enabled,
		})
	}
	return ml
}
