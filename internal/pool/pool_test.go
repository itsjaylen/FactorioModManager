package pool

import (
	"archive/zip"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func createDummyZip(t *testing.T, path, name, ver string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	w, err := zw.Create(name + "_" + ver + "/info.json")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(`{"name":"` + name + `","version":"` + ver + `","title":"` + name + `","author":"Test","factorio_version":"2.1"}`))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestPoolConcurrentPutLookupIngestAndPrune(t *testing.T) {
	tmp := t.TempDir()
	p := New(filepath.Join(tmp, "pool"), "")

	srcDir := filepath.Join(tmp, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	zip1 := filepath.Join(srcDir, "alpha_1.0.0.zip")
	zip2 := filepath.Join(srcDir, "beta_2.0.0.zip")
	createDummyZip(t, zip1, "alpha", "1.0.0")
	createDummyZip(t, zip2, "beta", "2.0.0")

	// Concurrent PutFile calls on the same zip should safely deduplicate without racing.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, _, err := p.PutFile(zip1, "alpha_1.0.0.zip", ""); err != nil {
				t.Errorf("PutFile concurrent: %v", err)
			}
		}()
	}
	wg.Wait()

	// Lookup should hit and validate SHA1.
	sum, err := HashFileSHA1(zip1)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := p.Lookup("alpha_1.0.0.zip", "alpha", "1.0.0", sum); !ok {
		t.Fatalf("expected pool hit with valid SHA1")
	}
	if _, ok := p.Lookup("alpha_1.0.0.zip", "alpha", "1.0.0", "0000000000000000000000000000000000000000"); ok {
		t.Fatalf("expected pool miss on mismatched SHA1")
	}

	// IngestDir should add beta and reuse alpha.
	added, reused, _, err := p.IngestDir(srcDir, 4)
	if err != nil {
		t.Fatal(err)
	}
	if added != 1 || reused != 1 {
		t.Fatalf("expected added=1 reused=1, got added=%d reused=%d", added, reused)
	}

	// Prune keeping only alpha should remove beta.
	removed, freed, err := p.Prune(map[string]bool{"alpha_1.0.0.zip": true})
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 || freed <= 0 {
		t.Fatalf("expected 1 pruned archive with freed>0, got removed=%d freed=%d", removed, freed)
	}
}
