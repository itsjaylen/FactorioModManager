package portal

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jaylen/factorio-modpackmanager/internal/config"
)

const DefaultBaseURL = "https://mods.factorio.com"

// Client communicates with the Factorio Mod Portal API.
type Client struct {
	BaseURL    string
	HTTPClient *http.Client
	UserAgent  string
}

// NewClient creates a new Mod Portal HTTP client.
func NewClient() *Client {
	return &Client{
		BaseURL: DefaultBaseURL,
		HTTPClient: &http.Client{
			Timeout: 60 * time.Second,
		},
		UserAgent: "fmm/1.0 (Factorio ModPack Manager)",
	}
}

// ListMods fetches mod summaries from GET /api/mods.
func (c *Client) ListMods(ctx context.Context, opts ListOptions) (*ModListResponse, error) {
	u, err := url.Parse(strings.TrimRight(c.BaseURL, "/") + "/api/mods")
	if err != nil {
		return nil, err
	}
	q := u.Query()
	if opts.Page > 0 {
		q.Set("page", strconv.Itoa(opts.Page))
	}
	if opts.PageSize != "" {
		q.Set("page_size", opts.PageSize)
	}
	if opts.FactorioVersion != "" {
		q.Set("version", opts.FactorioVersion)
	}
	if opts.Sort != "" {
		q.Set("sort", opts.Sort)
	}
	if opts.SortOrder != "" {
		q.Set("sort_order", opts.SortOrder)
	}
	if len(opts.NameList) > 0 {
		q.Set("namelist", strings.Join(opts.NameList, ","))
	}
	u.RawQuery = q.Encode()

	var resp ModListResponse
	if err := c.getJSON(ctx, u.String(), &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// GetMod fetches short mod info (including releases) from GET /api/mods/{name}.
func (c *Client) GetMod(ctx context.Context, name string) (*ModSummary, error) {
	endpoint := fmt.Sprintf("%s/api/mods/%s", strings.TrimRight(c.BaseURL, "/"), url.PathEscape(name))
	var resp ModSummary
	if err := c.getJSON(ctx, endpoint, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// GetModFull fetches full mod info from GET /api/mods/{name}/full.
func (c *Client) GetModFull(ctx context.Context, name string) (*ModFull, error) {
	endpoint := fmt.Sprintf("%s/api/mods/%s/full", strings.TrimRight(c.BaseURL, "/"), url.PathEscape(name))
	var resp ModFull
	if err := c.getJSON(ctx, endpoint, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) getJSON(ctx context.Context, endpoint string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")

	res, err := c.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	if res.StatusCode == http.StatusNotFound {
		return ErrModNotFound
	}
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return ErrUnauthorized
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		return fmt.Errorf("portal API HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(body)))
	}

	return json.NewDecoder(res.Body).Decode(dst)
}

// ProgressFunc receives downloaded byte count and total expected bytes (-1 if unknown).
type ProgressFunc func(downloaded, total int64)

// DownloadRelease downloads a release .zip archive to destPath using Factorio credentials,
// verifying ZIP format and SHA1 checksum before moving it into place.
func (c *Client) DownloadRelease(
	ctx context.Context,
	rel Release,
	creds config.Credentials,
	destPath string,
	progress ProgressFunc,
) error {
	if creds.Username == "" || creds.Token == "" {
		return ErrAuthRequired
	}
	if rel.DownloadURL == "" {
		return fmt.Errorf("release %s has empty download_url", rel.Version)
	}

	dlURL := rel.DownloadURL
	if !strings.HasPrefix(dlURL, "http://") && !strings.HasPrefix(dlURL, "https://") {
		dlURL = strings.TrimRight(c.BaseURL, "/") + "/" + strings.TrimLeft(dlURL, "/")
	}
	u, err := url.Parse(dlURL)
	if err != nil {
		return err
	}
	q := u.Query()
	q.Set("username", creds.Username)
	q.Set("token", creds.Token)
	u.RawQuery = q.Encode()

	// Use a client with a longer timeout for large mod downloads.
	dlClient := *c.HTTPClient
	dlClient.Timeout = 10 * time.Minute

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", c.UserAgent)

	res, err := dlClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	switch res.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrUnauthorized
	case http.StatusNotFound:
		return ErrModNotFound
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("download failed with HTTP %d", res.StatusCode)
	}

	// Factorio redirects invalid credentials to an HTML login page returning 200 text/html.
	ct := strings.ToLower(res.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/html") {
		return ErrUnauthorized
	}

	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	tmpPath := destPath + ".part"
	f, err := os.Create(tmpPath)
	if err != nil {
		return err
	}
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(tmpPath)
	}

	hasher := sha1.New()
	var totalWritten int64
	var header [4]byte
	headerLen := 0
	buf := make([]byte, 32*1024)

	for {
		n, readErr := res.Body.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if headerLen < 4 {
				copied := copy(header[headerLen:], chunk)
				headerLen += copied
			}
			if _, err := f.Write(chunk); err != nil {
				cleanup()
				return err
			}
			_, _ = hasher.Write(chunk)
			totalWritten += int64(n)
			if progress != nil {
				progress(totalWritten, res.ContentLength)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			cleanup()
			return readErr
		}
	}

	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}

	// Verify ZIP local file header magic bytes (PK\x03\x04).
	if headerLen < 4 || header[0] != 'P' || header[1] != 'K' || header[2] != 0x03 || header[3] != 0x04 {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("%w: downloaded file is not a valid ZIP archive", ErrUnauthorized)
	}

	if rel.SHA1 != "" {
		got := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(got, rel.SHA1) {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("SHA1 mismatch for %s: expected %s, got %s", rel.FileName, rel.SHA1, got)
		}
	}

	return os.Rename(tmpPath, destPath)
}
