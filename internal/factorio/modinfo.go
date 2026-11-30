package factorio

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
)

// FlexibleStringSlice unmarshals either a JSON array of strings or a single JSON string.
// Many hand-crafted / non-uploaded local Factorio mods omit brackets on single dependencies.
type FlexibleStringSlice []string

func (f *FlexibleStringSlice) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*f = nil
		return nil
	}
	if trimmed[0] == '"' {
		var single string
		if err := json.Unmarshal(trimmed, &single); err != nil {
			return err
		}
		if strings.TrimSpace(single) != "" {
			*f = []string{single}
		}
		return nil
	}
	var list []string
	if err := json.Unmarshal(trimmed, &list); err != nil {
		return err
	}
	*f = list
	return nil
}

// ModInfo represents the contents of a Factorio mod's info.json.
type ModInfo struct {
	Name            string              `json:"name"`
	Version         string              `json:"version"`
	Title           string              `json:"title"`
	Author          string              `json:"author"`
	Contact         string              `json:"contact,omitempty"`
	Homepage        string              `json:"homepage,omitempty"`
	Description     string              `json:"description,omitempty"`
	FactorioVersion string              `json:"factorio_version,omitempty"`
	Dependencies    FlexibleStringSlice `json:"dependencies,omitempty"`
}

// ParsedDependencies returns all valid parsed dependencies from info.json.
func (m *ModInfo) ParsedDependencies() []Dependency {
	var deps []Dependency
	for _, raw := range m.Dependencies {
		if d, err := ParseDependency(raw); err == nil {
			deps = append(deps, d)
		}
	}
	return deps
}

// DiscoveredMod represents a mod found on disk (either a .zip archive or an unpacked directory).
type DiscoveredMod struct {
	Info     ModInfo
	Path     string // Full path to the .zip or unpacked directory
	FileName string // Base filename or folder name inside mods/
	IsDir    bool   // True for unpacked directory mods
	IsLink   bool   // True if stored via symlink
}

// ReadModInfo reads info.json from a Factorio mod .zip file or an unpacked mod directory.
func ReadModInfo(modPath string) (*ModInfo, error) {
	st, err := os.Stat(modPath)
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return readModInfoFromDir(modPath)
	}
	return readModInfoFromZip(modPath)
}

func readModInfoFromDir(dir string) (*ModInfo, error) {
	infoPath := filepath.Join(dir, "info.json")
	raw, err := os.ReadFile(infoPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", infoPath, err)
	}
	return parseInfoJSON(raw, filepath.Base(dir))
}

func readModInfoFromZip(zipPath string) (*ModInfo, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("open zip %s: %w", zipPath, err)
	}
	defer zr.Close()

	// Factorio expects info.json either at "<mod_folder>/info.json" (depth 1) or "info.json" (depth 0).
	var candidate *zip.File
	bestDepth := 999
	for _, f := range zr.File {
		clean := path.Clean(strings.ReplaceAll(f.Name, "\\", "/"))
		if path.Base(clean) != "info.json" {
			continue
		}
		depth := strings.Count(clean, "/")
		if depth <= 1 && depth < bestDepth {
			candidate = f
			bestDepth = depth
		}
	}
	if candidate == nil {
		return nil, fmt.Errorf("no info.json found in %s", zipPath)
	}
	rc, err := candidate.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	raw, err := io.ReadAll(io.LimitReader(rc, 2*1024*1024))
	if err != nil {
		return nil, err
	}
	return parseInfoJSON(raw, filepath.Base(zipPath))
}

func parseInfoJSON(raw []byte, fallbackName string) (*ModInfo, error) {
	// Strip UTF-8 BOM if present.
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	var info ModInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return nil, fmt.Errorf("parse info.json (%s): %w", fallbackName, err)
	}
	info.Name = strings.TrimSpace(info.Name)
	info.Version = strings.TrimSpace(info.Version)
	info.Title = strings.TrimSpace(info.Title)
	if info.Name == "" {
		return nil, fmt.Errorf("info.json (%s) missing required 'name' field", fallbackName)
	}
	if info.Title == "" {
		info.Title = info.Name
	}
	if info.Version == "" {
		info.Version = "0.0.0"
	}
	return &info, nil
}

// ScanResult contains discovered mods and any non-fatal warnings encountered while scanning a mods folder.
type ScanResult struct {
	Mods     []DiscoveredMod
	Warnings []string
}

// ScanModsDir concurrently scans a Factorio mods directory for both .zip archives and unpacked mod directories.
// Non-mod files (mod-list.json, mod-settings.dat, README, etc.) are ignored, and unreadable/corrupt
// mod files produce non-fatal warnings instead of aborting the scan.
func ScanModsDir(dir string) (*ScanResult, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return &ScanResult{}, nil
		}
		return nil, err
	}

	type candidate struct {
		name     string
		fullPath string
		isDir    bool
		isLink   bool
	}

	res := &ScanResult{}
	var candidates []candidate

	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		fullPath := filepath.Join(dir, name)
		lstat, err := os.Lstat(fullPath)
		if err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("skip %s: %v", name, err))
			continue
		}
		isLink := lstat.Mode()&os.ModeSymlink != 0

		stat, err := os.Stat(fullPath)
		if err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("broken entry %s: %v", name, err))
			continue
		}

		isZip := !stat.IsDir() && strings.HasSuffix(strings.ToLower(name), ".zip")
		isDir := stat.IsDir()
		if !isZip && !isDir {
			continue
		}

		// For directories, only treat as a mod if info.json exists.
		if isDir {
			if _, err := os.Stat(filepath.Join(fullPath, "info.json")); err != nil {
				continue
			}
		}

		candidates = append(candidates, candidate{
			name:     name,
			fullPath: fullPath,
			isDir:    isDir,
			isLink:   isLink,
		})
	}

	type parsedItem struct {
		mod  *DiscoveredMod
		warn string
	}
	parsed := make([]parsedItem, len(candidates))

	workers := runtime.NumCPU()
	if workers < 2 {
		workers = 2
	}
	if workers > 8 {
		workers = 8
	}
	if workers > len(candidates) {
		workers = len(candidates)
	}

	if workers > 0 {
		jobs := make(chan int, len(candidates))
		for i := range candidates {
			jobs <- i
		}
		close(jobs)

		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for idx := range jobs {
					c := candidates[idx]
					info, err := ReadModInfo(c.fullPath)
					if err != nil {
						parsed[idx] = parsedItem{warn: fmt.Sprintf("invalid mod %s: %v", c.name, err)}
						continue
					}
					parsed[idx] = parsedItem{
						mod: &DiscoveredMod{
							Info:     *info,
							Path:     c.fullPath,
							FileName: c.name,
							IsDir:    c.isDir,
							IsLink:   c.isLink,
						},
					}
				}
			}()
		}
		wg.Wait()
	}

	// If multiple versions of the same mod exist on disk, keep the highest version (matching Factorio's behavior),
	// preferring unpacked directories over zip files when versions are equal (Factorio's rule).
	byName := make(map[string]DiscoveredMod)
	for _, item := range parsed {
		if item.warn != "" {
			res.Warnings = append(res.Warnings, item.warn)
			continue
		}
		if item.mod == nil {
			continue
		}
		dm := *item.mod
		if existing, ok := byName[dm.Info.Name]; ok {
			cmp := CompareVersionStrings(dm.Info.Version, existing.Info.Version)
			if cmp > 0 || (cmp == 0 && dm.IsDir && !existing.IsDir) {
				byName[dm.Info.Name] = dm
			}
		} else {
			byName[dm.Info.Name] = dm
		}
	}

	res.Mods = make([]DiscoveredMod, 0, len(byName))
	for _, m := range byName {
		res.Mods = append(res.Mods, m)
	}
	sort.Slice(res.Mods, func(i, j int) bool {
		return strings.ToLower(res.Mods[i].Info.Name) < strings.ToLower(res.Mods[j].Info.Name)
	})
	return res, nil
}

// DetectFactorioVersionFromMods infers the dominant Factorio major.minor version (e.g. "2.1")
// from scanned mods' info.json files, prioritizing enabled mods when enabledMap is provided.
func DetectFactorioVersionFromMods(mods []DiscoveredMod, enabledMap map[string]bool) string {
	pick := func(onlyEnabled bool) string {
		counts := make(map[string]int)
		for _, dm := range mods {
			if onlyEnabled && len(enabledMap) > 0 {
				if en, ok := enabledMap[dm.Info.Name]; ok && !en {
					continue
				}
			}
			v, err := ParseVersion(dm.Info.FactorioVersion)
			if err != nil {
				continue
			}
			mm := v.MajorMinor()
			counts[mm]++
		}
		bestVer := ""
		bestCount := 0
		for ver, cnt := range counts {
			if cnt > bestCount || (cnt == bestCount && CompareVersionStrings(ver, bestVer) > 0) {
				bestVer = ver
				bestCount = cnt
			}
		}
		return bestVer
	}

	if v := pick(true); v != "" {
		return v
	}
	return pick(false)
}
