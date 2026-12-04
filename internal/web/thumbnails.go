package web

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	defaultPortalAssetBaseURL = "https://assets-mod.factorio.com"
	maxThumbnailBytes         = 5 * 1024 * 1024 // 5 MiB safety cap per image
	negMarkerTTL              = 7 * 24 * time.Hour
)

// ThumbnailCacheStats summarizes the local Mod Portal thumbnail image cache on disk.
type ThumbnailCacheStats struct {
	Dir   string `json:"dir"`
	Count int    `json:"count"`
	Bytes int64  `json:"bytes"`
}

type thumbFlight struct {
	done        chan struct{}
	data        []byte
	contentType string
	source      string
	err         error
}

// ThumbnailCache caches Factorio Mod Portal and local mod thumbnail images on disk with
// concurrent-request deduplication, negative caching, and a soft disk-size budget.
type ThumbnailCache struct {
	dir      string
	baseURL  string
	maxBytes int64
	client   *http.Client
	apiSem   chan struct{}

	mu       sync.Mutex
	inflight map[string]*thumbFlight
}

// NewThumbnailCache constructs a disk-backed thumbnail cache rooted at dir.
func NewThumbnailCache(dir string, maxBytes int64) *ThumbnailCache {
	if maxBytes <= 0 {
		maxBytes = 150 * 1024 * 1024
	}
	return &ThumbnailCache{
		dir:      dir,
		baseURL:  defaultPortalAssetBaseURL,
		maxBytes: maxBytes,
		client: &http.Client{
			Timeout: 15 * time.Second,
		},
		apiSem:   make(chan struct{}, 4),
		inflight: make(map[string]*thumbFlight),
	}
}

// SanitizeThumbnailPath validates a Factorio Mod Portal relative thumbnail path
// (e.g. "/assets/abc123.thumb.png") to prevent SSRF or path traversal.
func SanitizeThumbnailPath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", fmt.Errorf("empty thumbnail path")
	}
	if strings.ContainsAny(p, "\\ \t\r\n?#") || strings.Contains(p, "..") {
		return "", fmt.Errorf("invalid thumbnail path")
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	cleaned := path.Clean(p)
	if !strings.HasPrefix(cleaned, "/assets/") && !strings.HasPrefix(cleaned, "/images/") {
		return "", fmt.Errorf("disallowed thumbnail prefix")
	}
	return cleaned, nil
}

func (tc *ThumbnailCache) filePathFor(cleanPath string) string {
	sum := sha256.Sum256([]byte(cleanPath))
	ext := strings.ToLower(path.Ext(cleanPath))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
	default:
		ext = ".png"
	}
	return filepath.Join(tc.dir, hex.EncodeToString(sum[:])+ext)
}

func (tc *ThumbnailCache) modKeyPrefix(modName string) string {
	sum := sha256.Sum256([]byte("mod:" + strings.ToLower(strings.TrimSpace(modName))))
	return filepath.Join(tc.dir, "m_"+hex.EncodeToString(sum[:]))
}

func contentTypeForImage(filePath string, data []byte) string {
	switch strings.ToLower(filepath.Ext(filePath)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	}
	if len(data) > 0 {
		return http.DetectContentType(data)
	}
	return "application/octet-stream"
}

func extForContentType(ct string) string {
	switch strings.ToLower(ct) {
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	default:
		return ".png"
	}
}

// GetModCached checks if a thumbnail (or fresh negative marker) for modName is already on disk.
func (tc *ThumbnailCache) GetModCached(modName string) (data []byte, contentType string, negHit bool, ok bool) {
	prefix := tc.modKeyPrefix(modName)
	for _, ext := range []string{".png", ".jpg", ".webp", ".gif"} {
		p := prefix + ext
		if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
			return b, contentTypeForImage(p, b), false, true
		}
	}
	negPath := prefix + ".none"
	if info, err := os.Stat(negPath); err == nil {
		if time.Since(info.ModTime()) < negMarkerTTL {
			return nil, "", true, true
		}
		_ = os.Remove(negPath)
	}
	return nil, "", false, false
}

// PutModCached atomically stores thumbnail bytes for modName in the disk cache.
func (tc *ThumbnailCache) PutModCached(modName string, data []byte, contentType string) {
	if len(data) == 0 || len(data) > maxThumbnailBytes {
		return
	}
	if err := os.MkdirAll(tc.dir, 0o755); err != nil {
		return
	}
	prefix := tc.modKeyPrefix(modName)
	_ = os.Remove(prefix + ".none")
	dst := prefix + extForContentType(contentType)
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err == nil {
		_ = os.Rename(tmp, dst)
		go tc.pruneIfOverBudget()
	}
}

// PutModNegative records that modName has no thumbnail so we don't repeatedly query the API.
func (tc *ThumbnailCache) PutModNegative(modName string) {
	if err := os.MkdirAll(tc.dir, 0o755); err != nil {
		return
	}
	_ = os.WriteFile(tc.modKeyPrefix(modName)+".none", nil, 0o644)
}

// DoModSingleflight deduplicates concurrent thumbnail resolution work for the same modName.
func (tc *ThumbnailCache) DoModSingleflight(
	ctx context.Context,
	modName string,
	fn func(context.Context) ([]byte, string, string, error),
) ([]byte, string, string, error) {
	key := "mod:" + strings.ToLower(strings.TrimSpace(modName))
	tc.mu.Lock()
	if fl, ok := tc.inflight[key]; ok {
		tc.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, "", "", ctx.Err()
		case <-fl.done:
			return fl.data, fl.contentType, fl.source, fl.err
		}
	}
	fl := &thumbFlight{done: make(chan struct{})}
	tc.inflight[key] = fl
	tc.mu.Unlock()

	defer func() {
		tc.mu.Lock()
		delete(tc.inflight, key)
		tc.mu.Unlock()
		close(fl.done)
	}()

	data, ct, src, err := fn(ctx)
	fl.data, fl.contentType, fl.source, fl.err = data, ct, src, err
	return data, ct, src, err
}

// AcquireAPISlot limits concurrent upstream Mod Portal lookups when browsing Discover Portal.
func (tc *ThumbnailCache) AcquireAPISlot(ctx context.Context) (func(), error) {
	select {
	case tc.apiSem <- struct{}{}:
		return func() { <-tc.apiSem }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// ExtractLocalModThumbnail reads thumbnail.png directly from an installed Factorio mod's
// .zip archive or unpacked directory (0 API calls, works offline & for local mods!).
func ExtractLocalModThumbnail(modPath string, isDir bool) ([]byte, string, bool) {
	if modPath == "" {
		return nil, "", false
	}
	if isDir {
		p := filepath.Join(modPath, "thumbnail.png")
		if b, err := os.ReadFile(p); err == nil && len(b) > 0 && len(b) <= maxThumbnailBytes {
			return b, http.DetectContentType(b), true
		}
		return nil, "", false
	}
	zr, err := zip.OpenReader(modPath)
	if err != nil {
		return nil, "", false
	}
	defer zr.Close()

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		clean := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(f.Name, "\\", "/")), "/")
		parts := strings.Split(clean, "/")
		// Match top-level "thumbnail.png" or "<mod_ver>/thumbnail.png"
		if (len(parts) == 1 && strings.EqualFold(parts[0], "thumbnail.png")) ||
			(len(parts) == 2 && strings.EqualFold(parts[1], "thumbnail.png")) {
			rc, oerr := f.Open()
			if oerr != nil {
				return nil, "", false
			}
			b, rerr := io.ReadAll(io.LimitReader(rc, maxThumbnailBytes+1))
			_ = rc.Close()
			if rerr == nil && len(b) > 0 && len(b) <= maxThumbnailBytes {
				return b, http.DetectContentType(b), true
			}
			return nil, "", false
		}
	}
	return nil, "", false
}

// GetOrFetch returns the cached thumbnail bytes from disk if present, otherwise downloads
// it once from Factorio's Mod Portal asset CDN and saves it atomically to disk.
func (tc *ThumbnailCache) GetOrFetch(ctx context.Context, rawPath string) ([]byte, string, bool, error) {
	cleanPath, err := SanitizeThumbnailPath(rawPath)
	if err != nil {
		return nil, "", false, err
	}
	dst := tc.filePathFor(cleanPath)

	// Fast path: disk cache hit
	if data, rerr := os.ReadFile(dst); rerr == nil && len(data) > 0 {
		return data, contentTypeForImage(dst, data), true, nil
	}

	// Deduplicate concurrent fetches for the same thumbnail
	tc.mu.Lock()
	if fl, ok := tc.inflight[cleanPath]; ok {
		tc.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, "", false, ctx.Err()
		case <-fl.done:
			return fl.data, fl.contentType, false, fl.err
		}
	}
	fl := &thumbFlight{done: make(chan struct{})}
	tc.inflight[cleanPath] = fl
	tc.mu.Unlock()

	defer func() {
		tc.mu.Lock()
		delete(tc.inflight, cleanPath)
		tc.mu.Unlock()
		close(fl.done)
	}()

	data, ct, ferr := tc.fetchFromCDN(ctx, cleanPath)
	if ferr == nil {
		if err := os.MkdirAll(tc.dir, 0o755); err == nil {
			tmp := dst + ".tmp"
			if werr := os.WriteFile(tmp, data, 0o644); werr == nil {
				_ = os.Rename(tmp, dst)
				go tc.pruneIfOverBudget()
			}
		}
	}
	fl.data, fl.contentType, fl.err = data, ct, ferr
	return data, ct, false, ferr
}

// FetchFromCDN downloads a validated image directly from Factorio's asset CDN without touching disk.
func (tc *ThumbnailCache) FetchFromCDN(ctx context.Context, rawPath string) ([]byte, string, error) {
	cleanPath, err := SanitizeThumbnailPath(rawPath)
	if err != nil {
		return nil, "", err
	}
	return tc.fetchFromCDN(ctx, cleanPath)
}

func (tc *ThumbnailCache) fetchFromCDN(ctx context.Context, cleanPath string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(tc.baseURL, "/")+cleanPath, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "fmm/web-thumbnail-cache")
	resp, err := tc.client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("upstream status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxThumbnailBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) == 0 {
		return nil, "", fmt.Errorf("empty thumbnail response")
	}
	if len(data) > maxThumbnailBytes {
		return nil, "", fmt.Errorf("thumbnail exceeds %d bytes", maxThumbnailBytes)
	}

	ct := resp.Header.Get("Content-Type")
	if idx := strings.Index(ct, ";"); idx > 0 {
		ct = strings.TrimSpace(ct[:idx])
	}
	if !strings.HasPrefix(strings.ToLower(ct), "image/") {
		detected := http.DetectContentType(data)
		if !strings.HasPrefix(detected, "image/") {
			return nil, "", fmt.Errorf("non-image response (%s)", detected)
		}
		ct = detected
	}
	return data, ct, nil
}

// Stats returns the current number of cached thumbnail image files and total disk bytes.
func (tc *ThumbnailCache) Stats() ThumbnailCacheStats {
	st := ThumbnailCacheStats{Dir: tc.dir}
	entries, err := os.ReadDir(tc.dir)
	if err != nil {
		return st
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasSuffix(name, ".tmp") || strings.HasSuffix(name, ".none") {
			continue
		}
		if info, err := e.Info(); err == nil {
			st.Count++
			st.Bytes += info.Size()
		}
	}
	return st
}

// Clear removes all locally cached thumbnail image files and negative markers.
func (tc *ThumbnailCache) Clear() (int, int64, error) {
	entries, err := os.ReadDir(tc.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, 0, nil
		}
		return 0, 0, err
	}
	removed := 0
	var freed int64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		p := filepath.Join(tc.dir, e.Name())
		isImg := !strings.HasSuffix(e.Name(), ".none") && !strings.HasSuffix(e.Name(), ".tmp")
		if info, ierr := e.Info(); ierr == nil && isImg {
			freed += info.Size()
		}
		if rerr := os.Remove(p); rerr == nil && isImg {
			removed++
		}
	}
	return removed, freed, nil
}

func (tc *ThumbnailCache) pruneIfOverBudget() {
	if tc.maxBytes <= 0 {
		return
	}
	entries, err := os.ReadDir(tc.dir)
	if err != nil {
		return
	}
	type item struct {
		path    string
		size    int64
		modTime time.Time
	}
	var files []item
	var total int64
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasSuffix(name, ".tmp") || strings.HasSuffix(name, ".none") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		total += info.Size()
		files = append(files, item{
			path:    filepath.Join(tc.dir, name),
			size:    info.Size(),
			modTime: info.ModTime(),
		})
	}
	if total <= tc.maxBytes {
		return
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].modTime.Before(files[j].modTime)
	})
	target := (tc.maxBytes * 85) / 100
	for _, f := range files {
		if total <= target {
			break
		}
		if os.Remove(f.path) == nil {
			total -= f.size
		}
	}
}
