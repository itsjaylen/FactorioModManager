package web

import (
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
	err         error
}

// ThumbnailCache caches Factorio Mod Portal thumbnail images on local disk with
// concurrent-request deduplication and a soft disk-size cap.
type ThumbnailCache struct {
	dir      string
	baseURL  string
	maxBytes int64
	client   *http.Client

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

	data, ct, ferr := tc.fetchAndStore(ctx, cleanPath, dst)
	fl.data, fl.contentType, fl.err = data, ct, ferr
	return data, ct, false, ferr
}

func (tc *ThumbnailCache) fetchAndStore(ctx context.Context, cleanPath, dst string) ([]byte, string, error) {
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

	if err := os.MkdirAll(tc.dir, 0o755); err == nil {
		tmp := dst + ".tmp"
		if werr := os.WriteFile(tmp, data, 0o644); werr == nil {
			_ = os.Rename(tmp, dst)
			go tc.pruneIfOverBudget()
		}
	}
	return data, ct, nil
}

// Stats returns the current number of cached thumbnail files and total disk bytes.
func (tc *ThumbnailCache) Stats() ThumbnailCacheStats {
	st := ThumbnailCacheStats{Dir: tc.dir}
	entries, err := os.ReadDir(tc.dir)
	if err != nil {
		return st
	}
	for _, e := range entries {
		if e.IsDir() || strings.HasSuffix(e.Name(), ".tmp") {
			continue
		}
		if info, err := e.Info(); err == nil {
			st.Count++
			st.Bytes += info.Size()
		}
	}
	return st
}

// Clear removes all locally cached thumbnail image files.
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
		if info, ierr := e.Info(); ierr == nil {
			freed += info.Size()
		}
		if rerr := os.Remove(p); rerr == nil {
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
		if e.IsDir() || strings.HasSuffix(e.Name(), ".tmp") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		total += info.Size()
		files = append(files, item{
			path:    filepath.Join(tc.dir, e.Name()),
			size:    info.Size(),
			modTime: info.ModTime(),
		})
	}
	if total <= tc.maxBytes {
		return
	}
	// Evict oldest thumbnails first until we're down to 85% of budget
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
