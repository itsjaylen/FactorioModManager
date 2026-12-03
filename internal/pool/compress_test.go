package pool

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildTestModZip(t *testing.T, dst string, method uint16, files map[string][]byte) string {
	t.Helper()
	f, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, data := range files {
		hdr := &zip.FileHeader{
			Name:   name,
			Method: method,
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	sum, err := HashFileSHA1(dst)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

func readZipEntries(t *testing.T, zipPath string) map[string][]byte {
	t.Helper()
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("open zip %s: %v", zipPath, err)
	}
	defer zr.Close()
	out := make(map[string][]byte, len(zr.File))
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = b
	}
	return out
}

func TestLosslessZipOptimizationPreservesOriginalSHA1LookupAndSkipsRework(t *testing.T) {
	tmp := t.TempDir()
	p := New(filepath.Join(tmp, "pool"), "")
	if err := p.EnsureDir(); err != nil {
		t.Fatal(err)
	}

	luaBody := []byte(strings.Repeat("local belt_speed = 45 -- Factorio prototype helper\n", 1500))
	infoJSON := []byte(`{"name":"mega-lua","version":"1.0.0","title":"Mega Lua","author":"Test","factorio_version":"2.1"}`)

	zipPath := p.TargetPath("mega-lua_1.0.0.zip")
	origSHA1 := buildTestModZip(t, zipPath, zip.Store, map[string][]byte{
		"mega-lua_1.0.0/info.json": infoJSON,
		"mega-lua_1.0.0/data.lua":  luaBody,
	})
	beforeSt, _ := os.Stat(zipPath)

	opts := OptimizeOptions{
		Mode:              "zip",
		Level:             2,
		MinSizeBytes:      1024, // small threshold for test
		MinSavingsPercent: 2,
		Workers:           2,
	}
	summary, err := p.OptimizePool(map[string]bool{"mega-lua_1.0.0.zip": true}, opts, nil)
	if err != nil {
		t.Fatalf("OptimizePool: %v", err)
	}
	if summary.Optimized != 1 || summary.BytesAfter >= beforeSt.Size() {
		t.Fatalf("expected zip to shrink, got summary=%+v (before=%d)", summary, beforeSt.Size())
	}

	// Verify byte-for-byte lossless inner file integrity.
	gotEntries := readZipEntries(t, zipPath)
	if !bytes.Equal(gotEntries["mega-lua_1.0.0/data.lua"], luaBody) {
		t.Fatalf("data.lua bytes differed after lossless optimization!")
	}
	if !bytes.Equal(gotEntries["mega-lua_1.0.0/info.json"], infoJSON) {
		t.Fatalf("info.json bytes differed after lossless optimization!")
	}

	// Critical: Lookup with the ORIGINAL Portal SHA-1 MUST still return a hit!
	foundPath, ok := p.Lookup("mega-lua_1.0.0.zip", "mega-lua", "1.0.0", origSHA1)
	if !ok || foundPath != zipPath {
		t.Fatalf("Lookup with original SHA1 failed after optimization: ok=%v path=%q", ok, foundPath)
	}

	// Second run should smartly skip the already-optimized file.
	summary2, err := p.OptimizePool(map[string]bool{"mega-lua_1.0.0.zip": true}, opts, nil)
	if err != nil {
		t.Fatalf("second OptimizePool: %v", err)
	}
	if summary2.Optimized != 0 {
		t.Fatalf("expected 0 re-optimized on second pass, got %d", summary2.Optimized)
	}
}

func TestColdDedupSharesAssetsMaterializesOnDemandAndGCsBlobs(t *testing.T) {
	tmp := t.TempDir()
	p := New(filepath.Join(tmp, "pool"), "")
	if err := p.EnsureDir(); err != nil {
		t.Fatal(err)
	}

	// Shared 256 KiB random PNG payload (incompressible) shared across 3 versions of a mod!
	sharedPNG := make([]byte, 256*1024)
	if _, err := rand.Read(sharedPNG); err != nil {
		t.Fatal(err)
	}

	v1SHA1 := buildTestModZip(t, p.TargetPath("gfxmod_1.0.0.zip"), zip.Store, map[string][]byte{
		"gfxmod_1.0.0/info.json":          []byte(`{"name":"gfxmod","version":"1.0.0","factorio_version":"2.1"}`),
		"gfxmod_1.0.0/control.lua":        []byte("-- version 1.0.0\n"),
		"gfxmod_1.0.0/graphics/sheet.png": sharedPNG,
	})
	_ = buildTestModZip(t, p.TargetPath("gfxmod_1.0.1.zip"), zip.Store, map[string][]byte{
		"gfxmod_1.0.1/info.json":          []byte(`{"name":"gfxmod","version":"1.0.1","factorio_version":"2.1"}`),
		"gfxmod_1.0.1/control.lua":        []byte("-- version 1.0.1\n"),
		"gfxmod_1.0.1/graphics/sheet.png": sharedPNG,
	})
	_ = buildTestModZip(t, p.TargetPath("gfxmod_1.0.2.zip"), zip.Store, map[string][]byte{
		"gfxmod_1.0.2/info.json":          []byte(`{"name":"gfxmod","version":"1.0.2","factorio_version":"2.1"}`),
		"gfxmod_1.0.2/control.lua":        []byte("-- version 1.0.2\n"),
		"gfxmod_1.0.2/graphics/sheet.png": sharedPNG,
	})

	// 1.0.2 is active in a pack; 1.0.0 and 1.0.1 are inactive/retained versions.
	active := map[string]bool{"gfxmod_1.0.2.zip": true}
	opts := OptimizeOptions{
		Mode:         "off",
		MinSizeBytes: 64 * 1024,
		ColdDedup:    true,
	}
	summary, err := p.OptimizePool(active, opts, nil)
	if err != nil {
		t.Fatalf("OptimizePool cold dedup: %v", err)
	}
	if summary.ColdDeduped != 2 {
		t.Fatalf("expected 2 inactive versions cold-deduped, got %d (warns=%v)", summary.ColdDeduped, summary.Warnings)
	}
	if summary.ColdSavedBytes < 200*1024 {
		t.Fatalf("expected >= 200 KiB saved by deduplicating shared PNG, got %d", summary.ColdSavedBytes)
	}

	// Active version MUST remain a live .zip untouched.
	if _, err := os.Stat(p.TargetPath("gfxmod_1.0.2.zip")); err != nil {
		t.Fatalf("active zip should never be cold-deduped: %v", err)
	}
	// Inactive zips should be replaced by cold recipes.
	if _, err := os.Stat(p.TargetPath("gfxmod_1.0.0.zip")); !os.IsNotExist(err) {
		t.Fatalf("expected inactive gfxmod_1.0.0.zip to be cold-deduped")
	}

	// Stats should report 1 live zip + 2 cold recipes + blob bytes ~256 KiB (not 512 KiB!).
	st, err := p.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if st.Count != 1 || st.ColdCount != 2 {
		t.Fatalf("unexpected stats: %+v", st)
	}
	if st.BlobBytes > 300*1024 {
		t.Fatalf("expected deduplicated blob store ~256 KiB, got %d bytes", st.BlobBytes)
	}

	// Transparent materialization on Lookup (as used by RollbackMod / RestoreSnapshot)!
	matPath, ok := p.Lookup("gfxmod_1.0.0.zip", "gfxmod", "1.0.0", v1SHA1)
	if !ok {
		t.Fatalf("expected Lookup to transparently materialize cold gfxmod_1.0.0.zip")
	}
	gotEntries := readZipEntries(t, matPath)
	if !bytes.Equal(gotEntries["gfxmod_1.0.0/graphics/sheet.png"], sharedPNG) {
		t.Fatalf("materialized PNG bytes did not match original!")
	}
	if string(gotEntries["gfxmod_1.0.0/control.lua"]) != "-- version 1.0.0\n" {
		t.Fatalf("materialized control.lua mismatch: %q", string(gotEntries["gfxmod_1.0.0/control.lua"]))
	}

	// Prune everything except active 1.0.2 -> removes cold recipes + GCs all orphaned blobs!
	removed, _, err := p.Prune(active)
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if removed == 0 {
		t.Fatalf("expected Prune to remove unreferenced archives/cold recipes")
	}
	stAfter, _ := p.Stats()
	if stAfter.ColdCount != 0 || stAfter.BlobBytes != 0 {
		t.Fatalf("expected all cold recipes and orphaned blobs GC'd after prune, got %+v", stAfter)
	}
}
