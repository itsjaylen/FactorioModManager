package portal

import (
	"errors"
	"time"

	"github.com/jaylen/factorio-modpackmanager/internal/factorio"
)

var (
	// ErrModNotFound is returned when a mod does not exist on the Factorio Mod Portal (e.g. local/unreleased mods).
	ErrModNotFound = errors.New("mod not found on Factorio Mod Portal")
	// ErrAuthRequired is returned when downloading requires Factorio credentials that are not configured.
	ErrAuthRequired = errors.New("Factorio credentials required (set FACTORIO_USERNAME/FACTORIO_TOKEN or configure player-data.json)")
	// ErrUnauthorized is returned when the Factorio Mod Portal rejects the provided credentials.
	ErrUnauthorized = errors.New("Factorio Mod Portal rejected credentials (check username and token)")
)

// ModListResponse is the response from GET /api/mods.
type ModListResponse struct {
	Pagination *Pagination  `json:"pagination,omitempty"`
	Results    []ModSummary `json:"results"`
}

// Pagination holds pagination metadata returned by /api/mods.
type Pagination struct {
	Count     int `json:"count"`
	Page      int `json:"page"`
	PageCount int `json:"page_count"`
	PageSize  int `json:"page_size"`
}

// ReleaseInfoJSON is the subset of info.json returned inside a Mod Portal release object.
type ReleaseInfoJSON struct {
	FactorioVersion string                       `json:"factorio_version"`
	Dependencies    factorio.FlexibleStringSlice `json:"dependencies,omitempty"`
}

// Release represents a downloadable version of a mod on the Mod Portal.
type Release struct {
	DownloadURL string          `json:"download_url"`
	FileName    string          `json:"file_name"`
	InfoJSON    ReleaseInfoJSON `json:"info_json"`
	ReleasedAt  string          `json:"released_at"`
	Version     string          `json:"version"`
	SHA1        string          `json:"sha1"`
}

// ModSummary represents a mod returned by /api/mods or /api/mods/{name}.
type ModSummary struct {
	Name           string    `json:"name"`
	Title          string    `json:"title"`
	Owner          string    `json:"owner"`
	Summary        string    `json:"summary"`
	DownloadsCount int       `json:"downloads_count"`
	Category       string    `json:"category"`
	Tags           []string  `json:"tags,omitempty"`
	Score          float64   `json:"score"`
	Thumbnail      string    `json:"thumbnail,omitempty"`
	LatestRelease  *Release  `json:"latest_release,omitempty"`
	Releases       []Release `json:"releases,omitempty"`
}

// License describes a mod's license on the Mod Portal.
type License struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	URL         string `json:"url,omitempty"`
}

// ModFull represents the full mod response from /api/mods/{name}/full.
type ModFull struct {
	ModSummary
	Changelog   string   `json:"changelog,omitempty"`
	CreatedAt   string   `json:"created_at,omitempty"`
	UpdatedAt   string   `json:"updated_at,omitempty"`
	Description string   `json:"description,omitempty"`
	SourceURL   string   `json:"source_url,omitempty"`
	Homepage    string   `json:"homepage,omitempty"`
	GitHubPath  string   `json:"github_path,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	License     *License `json:"license,omitempty"`
}

// BestRelease returns the newest release compatible with targetFactorioVersion (and optional dep constraint).
func BestRelease(releases []Release, targetFactorioVersion string, constraint *factorio.Dependency) *Release {
	var best *Release
	for i := range releases {
		r := &releases[i]
		if targetFactorioVersion != "" && !factorio.CompatibleFactorioVersion(r.InfoJSON.FactorioVersion, targetFactorioVersion) {
			continue
		}
		if constraint != nil && constraint.HasVersion && !constraint.MatchesVersion(r.Version) {
			continue
		}
		if best == nil || factorio.CompareVersionStrings(r.Version, best.Version) > 0 {
			best = r
		}
	}
	return best
}

// FindRelease finds an exact release version from a release list.
func FindRelease(releases []Release, version string) *Release {
	for i := range releases {
		if releases[i].Version == version {
			return &releases[i]
		}
	}
	return nil
}

// ListOptions controls querying /api/mods.
type ListOptions struct {
	Page            int
	PageSize        string // e.g., "50" or "max"
	FactorioVersion string // e.g., "2.0"
	Sort            string // "name", "updated_at", "downloads_count"
	SortOrder       string // "asc", "desc"
	NameList        []string
}

// SearchOptions controls querying the local SQLite portal cache.
type SearchOptions struct {
	Query           string
	Category        string
	Tag             string
	FactorioVersion string
	SortBy          string // "downloads", "name", "score", "updated"
	Limit           int
	Offset          int
}

// CacheStats summarizes local SQLite cache state.
type CacheStats struct {
	CatalogCount    int
	DetailCount     int
	NotFoundCount   int
	LastCatalogSync time.Time
	CatalogVersion  string
}
