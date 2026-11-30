package portal

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jaylen/factorio-modpackmanager/internal/config"
)

func buildValidZipBytes(t *testing.T, modName, version string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(modName + "_" + version + "/info.json")
	if err != nil {
		t.Fatal(err)
	}
	info := `{"name":"` + modName + `","version":"` + version + `","title":"` + modName + `","author":"Test","factorio_version":"2.0","dependencies":["base >= 2.0"]}`
	_, _ = w.Write([]byte(info))
	_ = zw.Close()
	sum := sha1.Sum(buf.Bytes())
	return buf.Bytes(), hex.EncodeToString(sum[:])
}

func TestPortalCacheSearchNegativeCacheAndDownload(t *testing.T) {
	zipBytes, zipSHA1 := buildValidZipBytes(t, "flib", "0.15.0")
	var notFoundHits atomic.Int32
	var flibHits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/mods":
			resp := ModListResponse{
				Results: []ModSummary{
					{
						Name: "flib", Title: "Factorio Library", Owner: "raiguard",
						Summary: "Common library", DownloadsCount: 500000, Category: "internal",
						LatestRelease: &Release{
							Version: "0.15.0", FileName: "flib_0.15.0.zip", DownloadURL: "/download/flib/1",
							SHA1: zipSHA1, InfoJSON: ReleaseInfoJSON{FactorioVersion: "2.0"},
						},
					},
					{
						Name: "rate-calculator", Title: "Rate Calculator", Owner: "raiguard",
						Summary: "Calculate production rates", DownloadsCount: 250000, Category: "helper-mods",
						LatestRelease: &Release{
							Version: "3.3.0", FileName: "rate-calculator_3.3.0.zip", DownloadURL: "/download/rate-calculator/1",
							InfoJSON: ReleaseInfoJSON{FactorioVersion: "2.0"},
						},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(resp)
		case "/api/mods/flib":
			flibHits.Add(1)
			resp := ModSummary{
				Name: "flib", Title: "Factorio Library", Owner: "raiguard",
				Releases: []Release{
					{
						Version: "0.15.0", FileName: "flib_0.15.0.zip", DownloadURL: "/download/flib/1",
						SHA1: zipSHA1, InfoJSON: ReleaseInfoJSON{FactorioVersion: "2.0"},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(resp)
		case "/api/mods/my-unreleased-mod":
			notFoundHits.Add(1)
			w.WriteHeader(http.StatusNotFound)
		case "/download/flib/1":
			if r.URL.Query().Get("username") != "engineer" || r.URL.Query().Get("token") != "secret-token" {
				w.Header().Set("Content-Type", "text/html")
				_, _ = w.Write([]byte("<html>login required</html>"))
				return
			}
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(zipBytes)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cache, err := OpenCache(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()

	client := NewClient()
	client.BaseURL = srv.URL
	svc := NewService(client, cache, time.Hour)

	ctx := context.Background()
	count, fetched, err := svc.SyncCatalog(ctx, "2.0", true)
	if err != nil || !fetched || count != 2 {
		t.Fatalf("SyncCatalog = (%d, %v, %v), want (2, true, nil)", count, fetched, err)
	}

	// Local SQLite search
	results, total, err := svc.Search(ctx, SearchOptions{Query: "rate", FactorioVersion: "2.0"})
	if err != nil || total != 1 || results[0].Name != "rate-calculator" {
		t.Fatalf("Search(rate) = (%+v, %d, %v)", results, total, err)
	}

	// Read-through caching: second call should NOT hit HTTP server
	if _, err := svc.GetMod(ctx, "flib", false); err != nil {
		t.Fatalf("GetMod(flib): %v", err)
	}
	if _, err := svc.GetMod(ctx, "flib", false); err != nil {
		t.Fatalf("GetMod(flib) cached: %v", err)
	}
	if flibHits.Load() != 1 {
		t.Fatalf("expected 1 HTTP hit for cached mod, got %d", flibHits.Load())
	}

	// Negative caching for non-uploaded mods: second lookup stays cached without re-hitting API
	if _, err := svc.GetMod(ctx, "my-unreleased-mod", false); !errors.Is(err, ErrModNotFound) {
		t.Fatalf("expected ErrModNotFound, got %v", err)
	}
	if _, err := svc.GetMod(ctx, "my-unreleased-mod", false); !errors.Is(err, ErrModNotFound) {
		t.Fatalf("expected cached ErrModNotFound, got %v", err)
	}
	if notFoundHits.Load() != 1 {
		t.Fatalf("expected 1 HTTP hit for negative-cached non-uploaded mod, got %d", notFoundHits.Load())
	}

	// Download auth check (HTML login redirect should return ErrUnauthorized)
	dest := filepath.Join(t.TempDir(), "flib_0.15.0.zip")
	rel := Release{Version: "0.15.0", FileName: "flib_0.15.0.zip", DownloadURL: "/download/flib/1", SHA1: zipSHA1}
	err = client.DownloadRelease(ctx, rel, config.Credentials{Username: "bad", Token: "bad"}, dest, nil)
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on bad creds, got %v", err)
	}

	// Download valid creds + SHA1 check
	err = client.DownloadRelease(ctx, rel, config.Credentials{Username: "engineer", Token: "secret-token"}, dest, nil)
	if err != nil {
		t.Fatalf("expected valid download, got %v", err)
	}
}
