package pool

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jaylen/factorio-modpackmanager/internal/factorio"
	"github.com/jaylen/factorio-modpackmanager/internal/fsutil"
)

// Entry describes a single pooled mod .zip archive (live or cold-deduplicated).
type Entry struct {
	FileName string
	ModName  string
	Version  string
	Path     string
	Size     int64
	ModTime  time.Time
	Cold     bool
}

// RetentionRecord tracks an old superseded mod archive retained for rollback until RetainUntil.
type RetentionRecord struct {
	FileName    string    `json:"file_name"`
	ModName     string    `json:"mod_name"`
	Version     string    `json:"version"`
	ReplacedBy  string    `json:"replaced_by,omitempty"`
	ReplacedAt  time.Time `json:"replaced_at"`
	RetainUntil time.Time `json:"retain_until"`
}

// Stats summarizes the Mod Cache Pool disk usage, optimization savings, and retention state.
type Stats struct {
	Dir            string
	Count          int
	ColdCount      int
	RetainedCount  int
	OptimizedCount int
	TotalBytes     int64
	BlobBytes      int64
	SavedBytes     int64
}

// Pool manages a deduplicated, thread-safe local cache pool of Factorio mod .zip archives,
// supporting CoW reflinks, Windows hardlinks, and time-based version retention for rollbacks.
type Pool struct {
	dir       string
	legacyDir string
	mu        sync.Mutex
}

// New creates a Pool rooted at poolDir (optionally also checking legacyDir for hits).
func New(poolDir, legacyDir string) *Pool {
	return &Pool{
		dir:       poolDir,
		legacyDir: legacyDir,
	}
}

// Dir returns the root directory of the cache pool.
func (p *Pool) Dir() string {
	return p.dir
}

// EnsureDir creates the pool directory if it does not yet exist.
func (p *Pool) EnsureDir() error {
	return os.MkdirAll(p.dir, 0o755)
}

// TargetPath returns the canonical pooled path for a given archive filename.
func (p *Pool) TargetPath(fileName string) string {
	return filepath.Join(p.dir, filepath.Base(fileName))
}

func (p *Pool) retentionPath() string {
	return filepath.Join(p.dir, "retention.json")
}

// Lookup checks whether a mod archive is already present in the pool (live or cold-deduplicated)
// or legacy downloads dir. If expectedSHA1 is non-empty, it matches against either the file's
// current SHA1 or its recorded pre-optimization OriginalSHA1 (while verifying current integrity).
// If the archive is cold-deduplicated, it is transparently materialized back into pool/.
func (p *Pool) Lookup(fileName, modName, version, expectedSHA1 string) (string, bool) {
	candidates := p.candidateFileNames(fileName, modName, version)
	dirs := []string{p.dir}
	if p.legacyDir != "" && p.legacyDir != p.dir {
		dirs = append(dirs, p.legacyDir)
	}

	var optIdx map[string]OptimizationRecord
	if expectedSHA1 != "" {
		optIdx = p.OptimizationRecords()
	}

	for _, dir := range dirs {
		for _, name := range candidates {
			candidatePath := filepath.Join(dir, name)
			st, err := os.Stat(candidatePath)
			if err != nil || st.IsDir() {
				continue
			}
			if expectedSHA1 != "" {
				sum, err := HashFileSHA1(candidatePath)
				if err != nil {
					continue
				}
				if !strings.EqualFold(sum, expectedSHA1) {
					rec, ok := optIdx[name]
					if !ok || !strings.EqualFold(rec.OriginalSHA1, expectedSHA1) || !strings.EqualFold(sum, rec.OptimizedSHA1) {
						continue
					}
				}
			}
			return candidatePath, true
		}
	}

	// Fallback: check cold-deduplicated recipes and materialize on demand.
	for _, name := range candidates {
		recipePath := p.coldRecipePath(name)
		if _, err := os.Stat(recipePath); err != nil {
			continue
		}
		if expectedSHA1 != "" {
			if raw, rerr := os.ReadFile(recipePath); rerr == nil {
				var rec ColdRecipe
				if json.Unmarshal(raw, &rec) == nil && rec.OriginalSHA1 != "" && !strings.EqualFold(rec.OriginalSHA1, expectedSHA1) {
					continue
				}
			}
		}
		if matPath, err := p.MaterializeCold(name); err == nil {
			return matPath, true
		}
	}
	return "", false
}

func (p *Pool) candidateFileNames(fileName, modName, version string) []string {
	var out []string
	seen := make(map[string]bool)
	add := func(s string) {
		s = filepath.Base(strings.TrimSpace(s))
		if s != "" && s != "." && s != "/" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	add(fileName)
	if modName != "" && version != "" {
		add(fmt.Sprintf("%s_%s.zip", modName, version))
	}
	return out
}

// PutFile stores a .zip archive into the pool (using CoW reflink when supported),
// deduplicating if an identical file is already pooled.
func (p *Pool) PutFile(srcPath, fileName, knownSHA1 string) (pooledPath string, sha1Hex string, reused bool, err error) {
	if err := p.EnsureDir(); err != nil {
		return "", "", false, err
	}
	if fileName == "" {
		fileName = filepath.Base(srcPath)
	}
	dstPath := p.TargetPath(fileName)

	absSrc, _ := filepath.Abs(srcPath)
	absDst, _ := filepath.Abs(dstPath)
	if absSrc != "" && absSrc == absDst {
		sum := knownSHA1
		if sum == "" {
			sum, _ = HashFileSHA1(dstPath)
		}
		return dstPath, sum, true, nil
	}

	srcHash := knownSHA1
	if srcHash == "" {
		srcHash, err = HashFileSHA1(srcPath)
		if err != nil {
			return "", "", false, err
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if st, err := os.Stat(dstPath); err == nil && !st.IsDir() {
		if existingHash, err := HashFileSHA1(dstPath); err == nil {
			if strings.EqualFold(existingHash, srcHash) {
				return dstPath, existingHash, true, nil
			}
			// Preserve an already-optimized archive if srcHash matches its OriginalSHA1.
			idx := p.loadOptIndexLocked()
			if rec, ok := idx[filepath.Base(fileName)]; ok &&
				strings.EqualFold(rec.OriginalSHA1, srcHash) &&
				strings.EqualFold(rec.OptimizedSHA1, existingHash) {
				return dstPath, existingHash, true, nil
			}
		}
	}

	tmpPath := filepath.Join(p.dir, fmt.Sprintf(".pool-%d-%s.tmp", time.Now().UnixNano(), filepath.Base(fileName)))
	if _, err := fsutil.CopyFileCoW(srcPath, tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", "", false, err
	}
	_ = os.Chmod(tmpPath, 0o644)
	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", "", false, err
	}
	return dstPath, srcHash, false, nil
}

// LinkTo places a pooled zip archive into a pack's mods/ folder according to linkMode
// ("auto", "symlink", "hardlink", "reflink", or "copy").
func LinkTo(pooledPath, dstPath, linkMode string) error {
	return fsutil.LinkFile(pooledPath, dstPath, linkMode)
}

// MarkRetained marks an old superseded mod archive to be kept in the pool until now + retainDays.
func (p *Pool) MarkRetained(fileName, modName, version, replacedBy string, retainDays int) error {
	if fileName == "" || retainDays <= 0 {
		return nil
	}
	now := time.Now().UTC()
	return p.MarkRetainedBatch([]RetentionRecord{{
		FileName:    filepath.Base(fileName),
		ModName:     modName,
		Version:     version,
		ReplacedBy:  replacedBy,
		ReplacedAt:  now,
		RetainUntil: now.Add(time.Duration(retainDays) * 24 * time.Hour),
	}})
}

// MarkRetainedBatch writes multiple retention records to retention.json in a single atomic write.
func (p *Pool) MarkRetainedBatch(entries []RetentionRecord) error {
	if len(entries) == 0 {
		return nil
	}
	if err := p.EnsureDir(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	records := p.loadRetentionLocked()
	for _, rec := range entries {
		if rec.FileName == "" {
			continue
		}
		base := filepath.Base(rec.FileName)
		rec.FileName = base
		// Preserve whichever RetainUntil is further in the future.
		if existing, ok := records[base]; ok && existing.RetainUntil.After(rec.RetainUntil) {
			rec.RetainUntil = existing.RetainUntil
		}
		records[base] = rec
	}
	return p.saveRetentionLocked(records)
}

// RetainedRecords returns all active retention records keyed by filename.
func (p *Pool) RetainedRecords() map[string]RetentionRecord {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.loadRetentionLocked()
}

func (p *Pool) loadRetentionLocked() map[string]RetentionRecord {
	out := make(map[string]RetentionRecord)
	raw, err := os.ReadFile(p.retentionPath())
	if err != nil {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	return out
}

func (p *Pool) saveRetentionLocked(records map[string]RetentionRecord) error {
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := p.retentionPath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p.retentionPath())
}

// FindVersionsForMod returns all pooled .zip archives for a given mod name sorted newest version first.
func (p *Pool) FindVersionsForMod(modName string) ([]Entry, error) {
	all, err := p.List()
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, e := range all {
		if e.ModName == modName {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return factorio.CompareVersionStrings(out[i].Version, out[j].Version) > 0
	})
	return out, nil
}

// IngestDir concurrently scans a directory for Factorio mod .zip archives and stores them into the pool.
func (p *Pool) IngestDir(srcDir string, workers int) (added int, reused int, warnings []string, err error) {
	if err := p.EnsureDir(); err != nil {
		return 0, 0, nil, err
	}
	scan, err := factorio.ScanModsDir(srcDir)
	if err != nil {
		return 0, 0, nil, err
	}
	warnings = append(warnings, scan.Warnings...)

	var zips []factorio.DiscoveredMod
	for _, dm := range scan.Mods {
		if !dm.IsDir {
			zips = append(zips, dm)
		}
	}
	if len(zips) == 0 {
		return 0, 0, warnings, nil
	}
	if workers <= 0 {
		workers = 6
	}
	if workers > len(zips) {
		workers = len(zips)
	}

	jobs := make(chan factorio.DiscoveredMod, len(zips))
	for _, z := range zips {
		jobs <- z
	}
	close(jobs)

	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for dm := range jobs {
				_, _, wasReused, putErr := p.PutFile(dm.Path, dm.FileName, "")
				mu.Lock()
				if putErr != nil {
					warnings = append(warnings, fmt.Sprintf("pool ingest %s: %v", dm.FileName, putErr))
				} else if wasReused {
					reused++
				} else {
					added++
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return added, reused, warnings, nil
}

func (p *Pool) listLiveZips() ([]Entry, error) {
	entries, err := os.ReadDir(p.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []Entry
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") || !strings.HasSuffix(strings.ToLower(e.Name()), ".zip") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		modName, ver := splitZipName(e.Name())
		out = append(out, Entry{
			FileName: e.Name(),
			ModName:  modName,
			Version:  ver,
			Path:     filepath.Join(p.dir, e.Name()),
			Size:     info.Size(),
			ModTime:  info.ModTime(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].FileName) < strings.ToLower(out[j].FileName)
	})
	return out, nil
}

// List returns all pooled archives (both live .zip files and cold-deduplicated versions) sorted alphabetically.
func (p *Pool) List() ([]Entry, error) {
	live, err := p.listLiveZips()
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(live))
	for _, e := range live {
		seen[e.FileName] = true
	}
	cold, _ := p.listColdRecipes()
	out := append([]Entry{}, live...)
	for _, ce := range cold {
		if !seen[ce.FileName] {
			out = append(out, ce)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].FileName) < strings.ToLower(out[j].FileName)
	})
	return out, nil
}

// Stats returns pool count, cold-deduplicated count, retained rollback count, disk usage, and savings.
func (p *Pool) Stats() (Stats, error) {
	live, err := p.listLiveZips()
	if err != nil {
		return Stats{Dir: p.dir}, err
	}
	cold, _ := p.listColdRecipes()
	liveSet := make(map[string]bool, len(live))
	var liveBytes int64
	for _, e := range live {
		liveSet[e.FileName] = true
		liveBytes += e.Size
	}

	coldOnly := 0
	var coldOrigBytes int64
	for _, ce := range cold {
		if !liveSet[ce.FileName] {
			coldOnly++
			coldOrigBytes += ce.Size
		}
	}
	blobBytes := p.blobStoreBytes()

	now := time.Now().UTC()
	retained := 0
	for _, rec := range p.RetainedRecords() {
		if rec.RetainUntil.After(now) {
			retained++
		}
	}

	optCount := 0
	var optSaved int64
	for _, rec := range p.OptimizationRecords() {
		if rec.OriginalSize > rec.OptimizedSize && rec.OptimizedSize > 0 {
			optCount++
			optSaved += rec.OriginalSize - rec.OptimizedSize
		}
	}
	coldSaved := int64(0)
	if coldOrigBytes > blobBytes {
		coldSaved = coldOrigBytes - blobBytes
	}

	return Stats{
		Dir:            p.dir,
		Count:          len(live),
		ColdCount:      coldOnly,
		RetainedCount:  retained,
		OptimizedCount: optCount,
		TotalBytes:     liveBytes + blobBytes,
		BlobBytes:      blobBytes,
		SavedBytes:     optSaved + coldSaved,
	}, nil
}

// Prune removes unreferenced pooled .zip files (convenience wrapper calling PruneWithRetention with force=true).
func (p *Pool) Prune(referencedFileNames map[string]bool) (removed int, freedBytes int64, err error) {
	rem, _, freed, err := p.PruneWithRetention(referencedFileNames, true)
	return rem, freed, err
}

// PruneWithRetention removes pooled .zip files not present in referencedFileNames.
// When force is false, superseded archives whose RetainUntil has not yet expired are preserved for rollback.
func (p *Pool) PruneWithRetention(referencedFileNames map[string]bool, force bool) (removed int, keptRetained int, freedBytes int64, err error) {
	list, err := p.List()
	if err != nil {
		return 0, 0, 0, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	records := p.loadRetentionLocked()
	optIdx := p.loadOptIndexLocked()
	now := time.Now().UTC()
	recordsChanged := false
	optChanged := false
	coldPruned := false

	for _, e := range list {
		if referencedFileNames[e.FileName] {
			continue
		}
		if !force {
			if rec, ok := records[e.FileName]; ok && rec.RetainUntil.After(now) {
				keptRetained++
				continue
			}
		}
		if err := os.Remove(e.Path); err == nil {
			removed++
			if e.Cold {
				coldPruned = true
			} else {
				freedBytes += e.Size
				if os.Remove(p.coldRecipePath(e.FileName)) == nil {
					coldPruned = true
				}
			}
			if _, ok := records[e.FileName]; ok {
				delete(records, e.FileName)
				recordsChanged = true
			}
			if _, ok := optIdx[e.FileName]; ok {
				delete(optIdx, e.FileName)
				optChanged = true
			}
		}
	}

	if coldPruned {
		freedBytes += p.gcBlobsLocked()
	}

	// Clean up stale retention entries whose files no longer exist (live or cold).
	for fn, rec := range records {
		if !rec.RetainUntil.After(now) {
			_, liveErr := os.Stat(p.TargetPath(fn))
			_, coldErr := os.Stat(p.coldRecipePath(fn))
			if os.IsNotExist(liveErr) && os.IsNotExist(coldErr) {
				delete(records, fn)
				recordsChanged = true
			}
		}
	}
	if recordsChanged {
		_ = p.saveRetentionLocked(records)
	}
	if optChanged {
		_ = p.saveOptIndexLocked(optIdx)
	}
	return removed, keptRetained, freedBytes, nil
}

// HashFileSHA1 computes the lowercase hex SHA1 digest of a file.
func HashFileSHA1(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha1.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func splitZipName(fileName string) (name, version string) {
	base := strings.TrimSuffix(fileName, ".zip")
	idx := strings.LastIndex(base, "_")
	if idx <= 0 || idx == len(base)-1 {
		return base, ""
	}
	return base[:idx], base[idx+1:]
}
