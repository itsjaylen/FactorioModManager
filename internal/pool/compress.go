package pool

import (
	"archive/zip"
	"compress/flate"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ProgressFunc reports item-by-item progress during pool optimization/deduplication.
type ProgressFunc func(done, total int, item string)

// OptimizationRecord tracks lossless optimization metadata for a pooled .zip archive.
// OriginalSHA1 is preserved so Mod Portal SHA1 checks still match after lossless re-packing.
type OptimizationRecord struct {
	FileName      string    `json:"file_name"`
	OriginalSHA1  string    `json:"original_sha1"`
	OptimizedSHA1 string    `json:"optimized_sha1"`
	OriginalSize  int64     `json:"original_size"`
	OptimizedSize int64     `json:"optimized_size"`
	Mode          string    `json:"mode"` // "zip", "oxipng", "no-gain"
	PNGOptimized  int       `json:"png_optimized,omitempty"`
	OptimizedAt   time.Time `json:"optimized_at"`
}

// ColdRecipe describes a cold-deduplicated inactive mod .zip whose inner files are
// stored content-addressed inside pool/blobs/.
type ColdRecipe struct {
	FileName     string          `json:"file_name"`
	ModName      string          `json:"mod_name"`
	Version      string          `json:"version"`
	OriginalSHA1 string          `json:"original_sha1"`
	OriginalSize int64           `json:"original_size"`
	DedupedAt    time.Time       `json:"deduped_at"`
	Entries      []ColdZipEntry  `json:"entries"`
}

// ColdZipEntry represents one file or directory entry inside a cold-deduplicated mod .zip.
type ColdZipEntry struct {
	Name        string    `json:"name"`
	IsDir       bool      `json:"is_dir,omitempty"`
	ModTime     time.Time `json:"mod_time"`
	BlobSHA256  string    `json:"blob_sha256,omitempty"`
	RawSize     int64     `json:"raw_size,omitempty"`
	BlobGzipped bool      `json:"blob_gzipped,omitempty"`
}

// OptimizeOptions controls lossless archive optimization and cold deduplication.
type OptimizeOptions struct {
	Mode              string // "auto", "zip", "oxipng", "off"
	Level             int    // 1-6 (default 2)
	MinSizeBytes      int64  // skip zips smaller than this (default 1 MiB)
	MinSavingsPercent int    // minimum % saved to replace zip (default 2)
	OxipngPath        string // path to oxipng binary (empty if unavailable)
	OxipngThreads     int    // optional thread limit per oxipng process (0 = auto from Workers)
	Workers           int    // concurrent worker count
	Force             bool   // re-check already-optimized archives
	DryRun            bool   // compute savings without modifying files on disk
	ColdDedup         bool   // also deduplicate inactive/retained versions into pool/blobs/
	ForceColdDedupAll bool   // cold-dedup even single inactive versions
}

// OptimizeSummary reports the results of a pool optimization + cold dedup pass.
type OptimizeSummary struct {
	EffectiveMode   string
	OxipngUsed      bool
	Scanned         int
	Optimized       int
	Skipped         int
	NoGain          int
	PNGsOptimized   int
	BytesBefore     int64
	BytesAfter      int64
	ReplacedFiles   []string
	ColdDeduped     int
	ColdSavedBytes  int64
	Warnings        []string
}

// BytesSaved returns total bytes saved across active zip optimization + cold dedup.
func (s *OptimizeSummary) BytesSaved() int64 {
	return (s.BytesBefore - s.BytesAfter) + s.ColdSavedBytes
}

func (p *Pool) optIndexPath() string {
	return filepath.Join(p.dir, "optimization.json")
}

func (p *Pool) blobsDir() string {
	return filepath.Join(p.dir, "blobs")
}

func (p *Pool) coldDir() string {
	return filepath.Join(p.dir, "cold")
}

func (p *Pool) coldRecipePath(fileName string) string {
	return filepath.Join(p.coldDir(), filepath.Base(fileName)+".json")
}

func (p *Pool) blobPath(sha256Hex string) string {
	if len(sha256Hex) < 2 {
		return filepath.Join(p.blobsDir(), sha256Hex)
	}
	return filepath.Join(p.blobsDir(), sha256Hex[:2], sha256Hex)
}

func (p *Pool) loadOptIndexLocked() map[string]OptimizationRecord {
	out := make(map[string]OptimizationRecord)
	raw, err := os.ReadFile(p.optIndexPath())
	if err != nil {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	return out
}

func (p *Pool) saveOptIndexLocked(idx map[string]OptimizationRecord) error {
	data, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := p.optIndexPath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p.optIndexPath())
}

// OptimizationRecords returns a copy of all optimization records in the pool.
func (p *Pool) OptimizationRecords() map[string]OptimizationRecord {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.loadOptIndexLocked()
}

// ResolveEffectiveMode resolves "auto" into "oxipng" (if available) or "zip".
func ResolveEffectiveMode(opts OptimizeOptions) (mode string, oxipngBin string, err error) {
	m := strings.ToLower(strings.TrimSpace(opts.Mode))
	if m == "" {
		m = "auto"
	}
	switch m {
	case "off":
		return "off", "", nil
	case "zip":
		return "zip", "", nil
	case "oxipng":
		if opts.OxipngPath == "" {
			return "", "", fmt.Errorf("compression mode is 'oxipng' but oxipng binary was not found on PATH (install oxipng or set mode to 'auto'/'zip')")
		}
		return "oxipng", opts.OxipngPath, nil
	case "auto":
		if opts.OxipngPath != "" {
			return "oxipng", opts.OxipngPath, nil
		}
		return "zip", "", nil
	default:
		return "", "", fmt.Errorf("unknown compression mode %q (expected auto, zip, oxipng, or off)", opts.Mode)
	}
}

func isAlreadyCompressedExt(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".ogg", ".mp3", ".flac", ".opus", ".jpg", ".jpeg", ".webp",
		".zip", ".gz", ".zst", ".7z", ".bz2", ".xz", ".woff2":
		return true
	default:
		return false
	}
}

func isPNGExt(name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".png")
}

// OptimizeFile losslessly optimizes a single pooled .zip file according to opts.
// It guarantees the archive never grows and validates ZIP integrity before atomic replacement.
func (p *Pool) OptimizeFile(fileName string, opts OptimizeOptions) (replaced bool, pngs int, oldSize, newSize int64, err error) {
	return p.optimizeFileWithStatus(fileName, opts, nil)
}

func (p *Pool) optimizeFileWithStatus(fileName string, opts OptimizeOptions, onStatus func(string)) (replaced bool, pngs int, oldSize, newSize int64, err error) {
	mode, oxipngBin, err := ResolveEffectiveMode(opts)
	if err != nil || mode == "off" {
		return false, 0, 0, 0, err
	}

	base := filepath.Base(fileName)
	zipPath := p.TargetPath(base)
	st, err := os.Stat(zipPath)
	if err != nil || st.IsDir() {
		return false, 0, 0, 0, err
	}
	oldSize = st.Size()
	newSize = oldSize

	minBytes := opts.MinSizeBytes
	if minBytes <= 0 {
		minBytes = 1024 * 1024
	}
	if !opts.Force && oldSize < minBytes {
		return false, 0, oldSize, oldSize, nil
	}

	// Check if already optimized at this (or stronger) mode.
	p.mu.Lock()
	idx := p.loadOptIndexLocked()
	existingRec, hasRec := idx[base]
	p.mu.Unlock()

	if hasRec && !opts.Force && existingRec.OptimizedSize == oldSize {
		// Skip if already processed with same/stronger mode.
		if existingRec.Mode == mode || existingRec.Mode == "oxipng" || (existingRec.Mode == "no-gain" && mode == "zip") {
			return false, 0, oldSize, oldSize, nil
		}
	}

	origSHA1 := existingRec.OriginalSHA1
	if origSHA1 == "" {
		origSHA1, err = HashFileSHA1(zipPath)
		if err != nil {
			return false, 0, oldSize, oldSize, err
		}
	}

	level := opts.Level
	if level <= 0 {
		level = 2
	} else if level > 6 {
		level = 6
	}
	minPct := opts.MinSavingsPercent
	if minPct <= 0 {
		minPct = 2
	}

	oxipngThreads := opts.OxipngThreads
	if oxipngThreads <= 0 {
		oxipngThreads = opts.Workers
		if oxipngThreads <= 0 {
			oxipngThreads = 4
		}
	}

	tmpZip, pngCount, err := repackZipLossless(zipPath, p.dir, mode == "oxipng", oxipngBin, level, oxipngThreads, func(donePNG, totalPNG int) {
		if onStatus != nil {
			onStatus(fmt.Sprintf("%s [PNG %d/%d]", base, donePNG, totalPNG))
		}
	})
	if err != nil {
		return false, 0, oldSize, oldSize, err
	}
	defer os.Remove(tmpZip)

	tmpSt, err := os.Stat(tmpZip)
	if err != nil {
		return false, 0, oldSize, oldSize, err
	}
	newSize = tmpSt.Size()
	saved := oldSize - newSize
	savedPct := 0.0
	if oldSize > 0 && saved > 0 {
		savedPct = float64(saved) * 100.0 / float64(oldSize)
	}

	if saved <= 0 || savedPct < float64(minPct) {
		if !opts.DryRun {
			curSHA1 := origSHA1
			if existingRec.OptimizedSHA1 != "" {
				curSHA1 = existingRec.OptimizedSHA1
			}
			p.mu.Lock()
			idx = p.loadOptIndexLocked()
			recMode := "no-gain"
			if mode == "oxipng" {
				recMode = "oxipng"
			}
			idx[base] = OptimizationRecord{
				FileName:      base,
				OriginalSHA1:  origSHA1,
				OptimizedSHA1: curSHA1,
				OriginalSize:  maxInt64(existingRec.OriginalSize, oldSize),
				OptimizedSize: oldSize,
				Mode:          recMode,
				OptimizedAt:   time.Now().UTC(),
			}
			_ = p.saveOptIndexLocked(idx)
			p.mu.Unlock()
		}
		return false, 0, oldSize, oldSize, nil
	}

	if opts.DryRun {
		return true, pngCount, oldSize, newSize, nil
	}

	optSHA1, err := HashFileSHA1(tmpZip)
	if err != nil {
		return false, 0, oldSize, oldSize, err
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if err := os.Rename(tmpZip, zipPath); err != nil {
		return false, 0, oldSize, oldSize, err
	}
	idx = p.loadOptIndexLocked()
	origSize := oldSize
	if existingRec.OriginalSize > origSize {
		origSize = existingRec.OriginalSize
	}
	idx[base] = OptimizationRecord{
		FileName:      base,
		OriginalSHA1:  origSHA1,
		OptimizedSHA1: optSHA1,
		OriginalSize:  origSize,
		OptimizedSize: newSize,
		Mode:          mode,
		PNGOptimized:  pngCount,
		OptimizedAt:   time.Now().UTC(),
	}
	if err := p.saveOptIndexLocked(idx); err != nil {
		return true, pngCount, oldSize, newSize, err
	}
	return true, pngCount, oldSize, newSize, nil
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// repackZipLossless builds a losslessly optimized temp copy of zipPath and validates it.
func repackZipLossless(zipPath, workParent string, useOxipng bool, oxipngBin string, level, oxipngThreads int, onPNGProgress func(done, total int)) (tmpZipPath string, pngCount int, err error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", 0, fmt.Errorf("open zip %s: %w", filepath.Base(zipPath), err)
	}
	defer zr.Close()

	// If using oxipng, extract PNG files to a temp staging directory and batch-optimize them.
	var pngWorkDir string
	pngFiles := make(map[string]string) // zip entry name -> temp file path
	if useOxipng && oxipngBin != "" {
		for _, f := range zr.File {
			if !f.FileInfo().IsDir() && isPNGExt(f.Name) {
				if pngWorkDir == "" {
					pngWorkDir, err = os.MkdirTemp(workParent, ".fmm-oxipng-*")
					if err != nil {
						return "", 0, err
					}
					defer os.RemoveAll(pngWorkDir)
				}
				tmpPNG := filepath.Join(pngWorkDir, fmt.Sprintf("%06d.png", len(pngFiles)))
				if err := extractZipEntryToFile(f, tmpPNG); err != nil {
					return "", 0, err
				}
				pngFiles[f.Name] = tmpPNG
			}
		}

		if len(pngFiles) > 0 {
			paths := make([]string, 0, len(pngFiles))
			for _, p := range pngFiles {
				paths = append(paths, p)
			}
			sort.Strings(paths)
			// Run oxipng in batches to keep progress responsive and avoid OS argv limits.
			const batchSize = 64
			optFlag := fmt.Sprintf("-o%d", level)
			threadArgs := []string{}
			if oxipngThreads > 0 {
				threadArgs = []string{"-t", fmt.Sprintf("%d", oxipngThreads)}
			}
			for i := 0; i < len(paths); i += batchSize {
				end := i + batchSize
				if end > len(paths) {
					end = len(paths)
				}
				if onPNGProgress != nil {
					onPNGProgress(i, len(paths))
				}
				args := []string{optFlag, "--strip", "safe", "--quiet"}
				args = append(args, threadArgs...)
				args = append(args, paths[i:end]...)
				cmd := exec.Command(oxipngBin, args...)
				if out, runErr := cmd.CombinedOutput(); runErr != nil {
					return "", 0, fmt.Errorf("oxipng failed: %w (%s)", runErr, strings.TrimSpace(string(out)))
				}
				if onPNGProgress != nil {
					onPNGProgress(end, len(paths))
				}
			}
			pngCount = len(pngFiles)
		}
	}

	tmpFile, err := os.CreateTemp(workParent, ".fmm-opt-*.zip.tmp")
	if err != nil {
		return "", 0, err
	}
	tmpZipPath = tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmpFile.Close()
			_ = os.Remove(tmpZipPath)
		}
	}()

	zw := zip.NewWriter(tmpFile)
	zw.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, flate.BestCompression)
	})

	origEntryCount := len(zr.File)
	hasInfoJSON := false

	for _, f := range zr.File {
		if strings.HasSuffix(strings.ToLower(f.Name), "/info.json") || strings.EqualFold(f.Name, "info.json") {
			hasInfoJSON = true
		}
		if f.FileInfo().IsDir() {
			hdr := f.FileHeader
			if _, err := zw.CreateHeader(&hdr); err != nil {
				return "", 0, err
			}
			continue
		}

		// Case 1: PNG optimized by oxipng — write optimized file using Store (PNG is already zlib-compressed).
		if optPNGPath, ok := pngFiles[f.Name]; ok {
			optInfo, statErr := os.Stat(optPNGPath)
			if statErr != nil {
				return "", 0, statErr
			}
			// Safety check: only use oxipng output if it is actually smaller than the original entry's compressed size!
			if optInfo.Size() < int64(f.CompressedSize64) {
				hdr := f.FileHeader
				hdr.Method = zip.Store
				hdr.CompressedSize64 = 0
				hdr.UncompressedSize64 = 0
				hdr.CompressedSize = 0
				hdr.UncompressedSize = 0
				w, err := zw.CreateHeader(&hdr)
				if err != nil {
					return "", 0, err
				}
				src, err := os.Open(optPNGPath)
				if err != nil {
					return "", 0, err
				}
				_, copyErr := io.Copy(w, src)
				src.Close()
				if copyErr != nil {
					return "", 0, copyErr
				}
				continue
			}
			// Original compressed entry was already smaller or equal; raw-copy original.
			if err := zw.Copy(f); err != nil {
				return "", 0, err
			}
			continue
		}

		// Case 2: Already-compressed media (or PNG when not using oxipng) -> zero-cost raw copy.
		if isAlreadyCompressedExt(f.Name) || isPNGExt(f.Name) {
			if err := zw.Copy(f); err != nil {
				return "", 0, err
			}
			continue
		}

		// Case 3: Compressible text/Lua/JSON/data -> DEFLATE BestCompression (level 9).
		hdr := f.FileHeader
		hdr.Method = zip.Deflate
		hdr.CompressedSize64 = 0
		hdr.UncompressedSize64 = 0
		hdr.CompressedSize = 0
		hdr.UncompressedSize = 0
		w, err := zw.CreateHeader(&hdr)
		if err != nil {
			return "", 0, err
		}
		rc, err := f.Open()
		if err != nil {
			return "", 0, err
		}
		_, copyErr := io.Copy(w, rc)
		rc.Close()
		if copyErr != nil {
			return "", 0, copyErr
		}
	}

	if err := zw.Close(); err != nil {
		return "", 0, err
	}
	if err := tmpFile.Close(); err != nil {
		return "", 0, err
	}
	_ = os.Chmod(tmpZipPath, 0o644)

	// Validate the generated zip before returning!
	vr, err := zip.OpenReader(tmpZipPath)
	if err != nil {
		return "", 0, fmt.Errorf("validate optimized zip: %w", err)
	}
	validCount := len(vr.File)
	vr.Close()
	if validCount != origEntryCount {
		return "", 0, fmt.Errorf("optimized zip entry count mismatch (%d != %d)", validCount, origEntryCount)
	}
	if !hasInfoJSON {
		return "", 0, fmt.Errorf("skipping non-mod archive without info.json")
	}

	cleanup = false
	return tmpZipPath, pngCount, nil
}

func extractZipEntryToFile(f *zip.File, dstPath string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := os.Create(dstPath)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, rc)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

// OptimizePool concurrently runs lossless archive optimization across pooled .zip files
// and optionally runs file-level cold deduplication on inactive/retained versions.
func (p *Pool) OptimizePool(activeFiles map[string]bool, opts OptimizeOptions, progress ProgressFunc) (*OptimizeSummary, error) {
	if err := p.EnsureDir(); err != nil {
		return nil, err
	}
	mode, _, err := ResolveEffectiveMode(opts)
	if err != nil {
		return nil, err
	}
	summary := &OptimizeSummary{
		EffectiveMode: mode,
		OxipngUsed:    mode == "oxipng",
	}

	entries, err := p.listLiveZips()
	if err != nil {
		return nil, err
	}
	summary.Scanned = len(entries)

	// Step 1: Optimize live .zip archives concurrently.
	if mode != "off" && len(entries) > 0 {
		totalWorkers := opts.Workers
		if totalWorkers <= 0 {
			totalWorkers = 4
		}
		workers := totalWorkers
		// oxipng multi-threads internally, so cap outer workers to 2 and split thread budget cleanly.
		if mode == "oxipng" && workers > 2 {
			workers = 2
		}
		if workers > len(entries) {
			workers = len(entries)
		}
		workerOpts := opts
		if mode == "oxipng" && workerOpts.OxipngThreads <= 0 {
			perWorker := totalWorkers / workers
			if perWorker < 1 {
				perWorker = 1
			}
			workerOpts.OxipngThreads = perWorker
		}

		total := len(entries)
		var completed atomic.Int64
		if progress != nil {
			progress(0, total, "scanning pool")
		}

		jobs := make(chan Entry, len(entries))
		for _, e := range entries {
			jobs <- e
		}
		close(jobs)

		var mu sync.Mutex
		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for e := range jobs {
					var onStatus func(string)
					if progress != nil {
						onStatus = func(label string) {
							progress(int(completed.Load()), total, label)
						}
					}
					replaced, pngs, oldSz, newSz, optErr := p.optimizeFileWithStatus(e.FileName, workerOpts, onStatus)
					mu.Lock()
					if optErr != nil {
						summary.Warnings = append(summary.Warnings, fmt.Sprintf("%s: %v", e.FileName, optErr))
						summary.Skipped++
					} else if replaced {
						summary.Optimized++
						summary.PNGsOptimized += pngs
						summary.BytesBefore += oldSz
						summary.BytesAfter += newSz
						summary.ReplacedFiles = append(summary.ReplacedFiles, e.FileName)
					} else if oldSz < opts.MinSizeBytes && !opts.Force {
						summary.Skipped++
					} else {
						summary.NoGain++
					}
					mu.Unlock()
					done := int(completed.Add(1))
					if progress != nil {
						progress(done, total, e.FileName)
					}
				}
			}()
		}
		wg.Wait()
		sort.Strings(summary.ReplacedFiles)
	}

	// Step 2: File-level cold deduplication for inactive/retained versions.
	if opts.ColdDedup {
		deduped, saved, warns, err := p.ColdDedupPool(activeFiles, opts, progress)
		summary.Warnings = append(summary.Warnings, warns...)
		if err != nil {
			summary.Warnings = append(summary.Warnings, fmt.Sprintf("cold dedup: %v", err))
		} else {
			summary.ColdDeduped = deduped
			summary.ColdSavedBytes = saved
		}
	}

	return summary, nil
}

// ColdDedupPool deduplicates inner files of inactive/retained mod .zip versions
// (never touching files in activeFiles) into content-addressed pool/blobs/.
func (p *Pool) ColdDedupPool(activeFiles map[string]bool, opts OptimizeOptions, progress ProgressFunc) (deduped int, savedBytes int64, warnings []string, err error) {
	live, err := p.listLiveZips()
	if err != nil {
		return 0, 0, nil, err
	}
	minBytes := opts.MinSizeBytes
	if minBytes <= 0 {
		minBytes = 1024 * 1024
	}

	// Count existing cold recipes per mod so a single new inactive version still deduplicates
	// against an already-cold sibling version!
	coldEntries, _ := p.listColdRecipes()
	coldByMod := make(map[string]int)
	for _, ce := range coldEntries {
		coldByMod[ce.ModName]++
	}

	inactiveByMod := make(map[string][]Entry)
	for _, e := range live {
		if activeFiles[e.FileName] {
			continue // NEVER cold-deduplicate a mod currently used by any pack!
		}
		if !opts.ForceColdDedupAll && e.Size < minBytes {
			continue
		}
		inactiveByMod[e.ModName] = append(inactiveByMod[e.ModName], e)
	}

	var candidates []Entry
	for modName, group := range inactiveByMod {
		// Smart rule: only cold-deduplicate when >=2 inactive/cold versions of the same mod
		// exist (guaranteeing cross-version asset dedup), unless ForceColdDedupAll is set.
		if len(group)+coldByMod[modName] >= 2 || opts.ForceColdDedupAll {
			candidates = append(candidates, group...)
		}
	}
	if len(candidates) == 0 {
		return 0, 0, nil, nil
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].FileName < candidates[j].FileName
	})

	if !opts.DryRun {
		if err := os.MkdirAll(p.blobsDir(), 0o755); err != nil {
			return 0, 0, nil, err
		}
		if err := os.MkdirAll(p.coldDir(), 0o755); err != nil {
			return 0, 0, nil, err
		}
	}

	total := len(candidates)
	for i, e := range candidates {
		if progress != nil {
			progress(i, total, "dedup "+e.FileName)
		}
		newBlobBytes, derr := p.coldDedupOne(e, opts.DryRun)
		if derr != nil {
			warnings = append(warnings, fmt.Sprintf("cold dedup %s: %v", e.FileName, derr))
			continue
		}
		deduped++
		if e.Size > newBlobBytes {
			savedBytes += e.Size - newBlobBytes
		}
		if progress != nil {
			progress(i+1, total, "dedup "+e.FileName)
		}
	}
	return deduped, savedBytes, warnings, nil
}

func (p *Pool) coldDedupOne(e Entry, dryRun bool) (newBlobBytes int64, err error) {
	zr, err := zip.OpenReader(e.Path)
	if err != nil {
		return 0, err
	}
	defer zr.Close()

	// Preserve original portal SHA1 if previously optimized.
	p.mu.Lock()
	idx := p.loadOptIndexLocked()
	origSHA1 := idx[e.FileName].OriginalSHA1
	p.mu.Unlock()
	if origSHA1 == "" {
		origSHA1, err = HashFileSHA1(e.Path)
		if err != nil {
			return 0, err
		}
	}

	recipe := ColdRecipe{
		FileName:     e.FileName,
		ModName:      e.ModName,
		Version:      e.Version,
		OriginalSHA1: origSHA1,
		OriginalSize: e.Size,
		DedupedAt:    time.Now().UTC(),
		Entries:      make([]ColdZipEntry, 0, len(zr.File)),
	}

	seenNewBlobs := make(map[string]bool)

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			recipe.Entries = append(recipe.Entries, ColdZipEntry{
				Name:    f.Name,
				IsDir:   true,
				ModTime: f.Modified,
			})
			continue
		}

		rc, err := f.Open()
		if err != nil {
			return 0, err
		}
		rawBytes, readErr := io.ReadAll(rc)
		rc.Close()
		if readErr != nil {
			return 0, readErr
		}

		sum := sha256.Sum256(rawBytes)
		shaHex := hex.EncodeToString(sum[:])
		gzipped := !isAlreadyCompressedExt(f.Name) && !isPNGExt(f.Name) && len(rawBytes) >= 256

		bPath := p.blobPath(shaHex)
		if _, statErr := os.Stat(bPath); os.IsNotExist(statErr) && !seenNewBlobs[shaHex] {
			seenNewBlobs[shaHex] = true
			if dryRun {
				if gzipped {
					newBlobBytes += int64(len(rawBytes) / 3)
				} else {
					newBlobBytes += int64(len(rawBytes))
				}
			} else {
				written, werr := writeBlobAtomic(bPath, rawBytes, gzipped)
				if werr != nil {
					return 0, werr
				}
				newBlobBytes += written
			}
		}

		recipe.Entries = append(recipe.Entries, ColdZipEntry{
			Name:        f.Name,
			ModTime:     f.Modified,
			BlobSHA256:  shaHex,
			RawSize:     int64(len(rawBytes)),
			BlobGzipped: gzipped,
		})
	}

	if dryRun {
		return newBlobBytes, nil
	}

	// Write recipe atomically BEFORE removing the original .zip!
	data, err := json.MarshalIndent(recipe, "", "  ")
	if err != nil {
		return 0, err
	}
	data = append(data, '\n')
	recipePath := p.coldRecipePath(e.FileName)
	tmpRecipe := recipePath + ".tmp"
	if err := os.WriteFile(tmpRecipe, data, 0o644); err != nil {
		return 0, err
	}
	if err := os.Rename(tmpRecipe, recipePath); err != nil {
		_ = os.Remove(tmpRecipe)
		return 0, err
	}

	// Remove the redundant .zip now that every blob and recipe is safely persisted.
	if err := os.Remove(e.Path); err != nil && !os.IsNotExist(err) {
		return newBlobBytes, err
	}
	return newBlobBytes, nil
}

func writeBlobAtomic(dstPath string, raw []byte, useGzip bool) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return 0, err
	}
	tmp := dstPath + fmt.Sprintf(".%d.tmp", time.Now().UnixNano())
	f, err := os.Create(tmp)
	if err != nil {
		return 0, err
	}
	if useGzip {
		gz, err := gzip.NewWriterLevel(f, gzip.BestCompression)
		if err != nil {
			f.Close()
			_ = os.Remove(tmp)
			return 0, err
		}
		if _, err := gz.Write(raw); err != nil {
			gz.Close()
			f.Close()
			_ = os.Remove(tmp)
			return 0, err
		}
		if err := gz.Close(); err != nil {
			f.Close()
			_ = os.Remove(tmp)
			return 0, err
		}
	} else {
		if _, err := f.Write(raw); err != nil {
			f.Close()
			_ = os.Remove(tmp)
			return 0, err
		}
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return 0, err
	}
	st, err := os.Stat(tmp)
	if err != nil {
		_ = os.Remove(tmp)
		return 0, err
	}
	if err := os.Rename(tmp, dstPath); err != nil {
		_ = os.Remove(tmp)
		return 0, err
	}
	return st.Size(), nil
}

// MaterializeCold reconstructs a cold-deduplicated mod .zip back into pool/<fileName>
// from pool/blobs/, verifying every blob's SHA-256 hash.
func (p *Pool) MaterializeCold(fileName string) (string, error) {
	base := filepath.Base(fileName)
	recipePath := p.coldRecipePath(base)
	raw, err := os.ReadFile(recipePath)
	if err != nil {
		return "", err
	}
	var recipe ColdRecipe
	if err := json.Unmarshal(raw, &recipe); err != nil {
		return "", fmt.Errorf("parse cold recipe %s: %w", base, err)
	}
	if err := p.EnsureDir(); err != nil {
		return "", err
	}

	tmpFile, err := os.CreateTemp(p.dir, ".fmm-mat-*.zip.tmp")
	if err != nil {
		return "", err
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	zw := zip.NewWriter(tmpFile)
	zw.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, flate.BestCompression)
	})

	for _, entry := range recipe.Entries {
		if entry.IsDir {
			hdr := &zip.FileHeader{
				Name:     entry.Name,
				Modified: entry.ModTime,
			}
			if _, err := zw.CreateHeader(hdr); err != nil {
				return "", err
			}
			continue
		}

		data, err := p.readBlobVerified(entry.BlobSHA256, entry.BlobGzipped)
		if err != nil {
			return "", fmt.Errorf("materialize %s (%s): %w", base, entry.Name, err)
		}

		method := zip.Deflate
		if isAlreadyCompressedExt(entry.Name) || isPNGExt(entry.Name) {
			method = zip.Store
		}
		hdr := &zip.FileHeader{
			Name:     entry.Name,
			Method:   method,
			Modified: entry.ModTime,
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return "", err
		}
		if _, err := w.Write(data); err != nil {
			return "", err
		}
	}

	if err := zw.Close(); err != nil {
		return "", err
	}
	if err := tmpFile.Close(); err != nil {
		return "", err
	}
	_ = os.Chmod(tmpPath, 0o644)

	dstPath := p.TargetPath(base)
	matSHA1, err := HashFileSHA1(tmpPath)
	if err != nil {
		return "", err
	}
	matSt, err := os.Stat(tmpPath)
	if err != nil {
		return "", err
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return "", err
	}
	cleanup = false

	// Now that the live .zip is restored, remove the superseded cold recipe and GC orphaned blobs.
	_ = os.Remove(recipePath)
	p.gcBlobsLocked()

	// Record OriginalSHA1 mapping so future Portal SHA1 checks still match seamlessly!
	if recipe.OriginalSHA1 != "" {
		idx := p.loadOptIndexLocked()
		idx[base] = OptimizationRecord{
			FileName:      base,
			OriginalSHA1:  recipe.OriginalSHA1,
			OptimizedSHA1: matSHA1,
			OriginalSize:  recipe.OriginalSize,
			OptimizedSize: matSt.Size(),
			Mode:          "zip",
			OptimizedAt:   time.Now().UTC(),
		}
		_ = p.saveOptIndexLocked(idx)
	}
	return dstPath, nil
}

func (p *Pool) readBlobVerified(shaHex string, gzipped bool) ([]byte, error) {
	f, err := os.Open(p.blobPath(shaHex))
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var r io.Reader = f
	if gzipped {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		r = gz
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), shaHex) {
		return nil, fmt.Errorf("blob checksum mismatch for %s", shaHex)
	}
	return data, nil
}

func (p *Pool) listColdRecipes() ([]Entry, error) {
	entries, err := os.ReadDir(p.coldDir())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []Entry
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(p.coldDir(), e.Name()))
		if err != nil {
			continue
		}
		var rec ColdRecipe
		if err := json.Unmarshal(raw, &rec); err != nil || rec.FileName == "" {
			continue
		}
		modName, ver := rec.ModName, rec.Version
		if modName == "" {
			modName, ver = splitZipName(rec.FileName)
		}
		out = append(out, Entry{
			FileName: rec.FileName,
			ModName:  modName,
			Version:  ver,
			Path:     filepath.Join(p.coldDir(), e.Name()),
			Size:     rec.OriginalSize,
			ModTime:  rec.DedupedAt,
			Cold:     true,
		})
	}
	return out, nil
}

func (p *Pool) blobStoreBytes() int64 {
	var total int64
	_ = filepath.WalkDir(p.blobsDir(), func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, ierr := d.Info(); ierr == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

// gcBlobsLocked deletes any blob files in pool/blobs/ not referenced by any remaining cold recipe.
func (p *Pool) gcBlobsLocked() (freedBytes int64) {
	referenced := make(map[string]bool)
	entries, err := os.ReadDir(p.coldDir())
	if err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			raw, rerr := os.ReadFile(filepath.Join(p.coldDir(), e.Name()))
			if rerr != nil {
				continue
			}
			var rec ColdRecipe
			if json.Unmarshal(raw, &rec) == nil {
				for _, ze := range rec.Entries {
					if ze.BlobSHA256 != "" {
						referenced[ze.BlobSHA256] = true
					}
				}
			}
		}
	}

	_ = filepath.WalkDir(p.blobsDir(), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		name := d.Name()
		if strings.HasSuffix(name, ".tmp") {
			return nil
		}
		if !referenced[name] {
			if info, ierr := d.Info(); ierr == nil {
				if os.Remove(path) == nil {
					freedBytes += info.Size()
				}
			}
		}
		return nil
	})
	return freedBytes
}
