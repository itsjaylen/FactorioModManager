package factorio

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestParseVersionAndCompare(t *testing.T) {
	v1, err := ParseVersion("2.0")
	if err != nil {
		t.Fatalf("ParseVersion(2.0): %v", err)
	}
	v2, err := ParseVersion("2.0.14")
	if err != nil {
		t.Fatalf("ParseVersion(2.0.14): %v", err)
	}
	if v1.Compare(v2) >= 0 {
		t.Fatalf("expected 2.0 < 2.0.14")
	}
	if !v2.Satisfies(">=", v1) {
		t.Fatalf("expected 2.0.14 >= 2.0.0")
	}
	if !CompatibleFactorioVersion("2.0", "2.0.28") {
		t.Fatalf("expected 2.0 compatible with 2.0.28")
	}
	if CompatibleFactorioVersion("1.1", "2.0") {
		t.Fatalf("expected 1.1 incompatible with 2.0")
	}
}

func TestParseDependency(t *testing.T) {
	cases := []struct {
		raw      string
		kind     DependencyKind
		name     string
		op       string
		ver      string
		required bool
	}{
		{"base >= 2.0.0", DepRequired, "base", ">=", "2.0.0", true},
		{"? space-age >= 2.0", DepOptional, "space-age", ">=", "2.0", false},
		{"(?) aai-industry", DepHiddenOptional, "aai-industry", "", "", false},
		{"+ space-age", DepRecommended, "space-age", "", "", false},
		{"+ maraxsis >= 1.0.0", DepRecommended, "maraxsis", ">=", "1.0.0", false},
		{"(+) some-recommended", DepRecommended, "some-recommended", "", "", false},
		{"! bobplates", DepIncompatible, "bobplates", "", "", false},
		{"~ My Custom Mod >= 1.2.3", DepRequiredNoOrd, "My Custom Mod", ">=", "1.2.3", true},
	}
	for _, tc := range cases {
		d, err := ParseDependency(tc.raw)
		if err != nil {
			t.Fatalf("ParseDependency(%q) error: %v", tc.raw, err)
		}
		if d.Kind != tc.kind || d.Name != tc.name || d.Operator != tc.op || d.Version != tc.ver || d.IsRequired() != tc.required {
			t.Fatalf("ParseDependency(%q) = %+v, want kind=%s name=%q op=%q ver=%q", tc.raw, d, tc.kind, tc.name, tc.op, tc.ver)
		}
	}
}

func TestScanModsDirZipUnpackedAndCorrupt(t *testing.T) {
	dir := t.TempDir()

	// 1. Valid zip mod with UTF-8 BOM and single-string dependency (common in hand-made non-uploaded mods)
	zipPath := filepath.Join(dir, "custom-zip_0.4.0.zip")
	createTestModZip(t, zipPath, "custom-zip_0.4.0/info.json",
		"\xef\xbb\xbf"+`{"name":"custom-zip","version":"0.4.0","title":"Custom Zip","author":"Me","factorio_version":"2.0","dependencies":"base >= 2.0"}`)

	// 2. Unpacked directory mod
	unpackedDir := filepath.Join(dir, "my-wip-mod")
	if err := os.MkdirAll(unpackedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unpackedDir, "info.json"),
		[]byte(`{"name":"my-wip-mod","version":"0.1.0","title":"WIP Mod","author":"Dev","factorio_version":"2.0","dependencies":["base >= 2.0","custom-zip >= 0.3.0"]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// 3. Corrupt zip file should produce a non-fatal warning, not crash!
	if err := os.WriteFile(filepath.Join(dir, "corrupt_1.0.0.zip"), []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}

	scan, err := ScanModsDir(dir)
	if err != nil {
		t.Fatalf("ScanModsDir failed: %v", err)
	}
	if len(scan.Mods) != 2 {
		t.Fatalf("expected 2 valid mods, got %d (%+v)", len(scan.Mods), scan.Mods)
	}
	if len(scan.Warnings) != 1 {
		t.Fatalf("expected 1 warning for corrupt zip, got %d (%v)", len(scan.Warnings), scan.Warnings)
	}
}

func TestParseSaveMods(t *testing.T) {
	// Build a synthetic Factorio 2.0 level.dat0 binary header compressed with zlib inside a save .zip.
	var hdr bytes.Buffer
	writeU16 := func(v uint16) { _ = binary.Write(&hdr, binary.LittleEndian, v) }
	writeU32 := func(v uint32) { _ = binary.Write(&hdr, binary.LittleEndian, v) }
	writeStr := func(s string) {
		hdr.WriteByte(byte(len(s)))
		hdr.WriteString(s)
	}

	// Version 2.0.28.0
	writeU16(2)
	writeU16(0)
	writeU16(28)
	writeU16(0)
	hdr.WriteByte(0) // quality byte
	writeStr("")     // campaign
	writeStr("freeplay")
	writeStr("base")
	hdr.Write([]byte{1, 0, 0}) // difficulty, finished, player_won
	writeStr("")               // next_level
	hdr.Write([]byte{1, 0, 0, 0})
	writeU16(2)
	writeU16(0)
	writeU16(28)
	writeU16(0)
	hdr.WriteByte(1) // allowed_commands

	// Mods vector: 3 mods (base, flib, private-unreleased)
	hdr.WriteByte(3)
	writeStr("base")
	hdr.Write([]byte{2, 0, 28})
	writeU32(0x11223344)

	writeStr("flib")
	hdr.Write([]byte{0, 15, 0})
	writeU32(0x55667788)

	writeStr("private-unreleased")
	hdr.Write([]byte{1, 2, 3})
	writeU32(0xAABBCCDD)

	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	_, _ = zw.Write(hdr.Bytes())
	_ = zw.Close()

	savePath := filepath.Join(t.TempDir(), "my-factory.zip")
	f, err := os.Create(savePath)
	if err != nil {
		t.Fatal(err)
	}
	zipW := zip.NewWriter(f)
	entry, _ := zipW.Create("my-factory/level.dat0")
	_, _ = entry.Write(zbuf.Bytes())
	_ = zipW.Close()
	_ = f.Close()

	meta, err := ParseSaveMods(savePath)
	if err != nil {
		t.Fatalf("ParseSaveMods: %v", err)
	}
	if meta.FactorioVersion.MajorMinor() != "2.0" {
		t.Fatalf("got version %s, want 2.0.x", meta.FactorioVersion.String())
	}
	if len(meta.Mods) != 3 || meta.Mods[1].Name != "flib" || meta.Mods[1].Version != "0.15.0" || meta.Mods[2].Name != "private-unreleased" {
		t.Fatalf("unexpected parsed save mods: %+v", meta.Mods)
	}
}

func createTestModZip(t *testing.T, zipPath, infoEntry, infoJSON string) {
	t.Helper()
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	w, err := zw.Create(infoEntry)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(infoJSON)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}
