package factorio

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModSettingsBinaryRoundTripAllTypes(t *testing.T) {
	ms := NewModSettingsFile("2.1.7")
	// Add every Factorio 2.0/2.1 PropertyTree setting type, including a >255-byte string to exercise optim_uint32!
	longStr := strings.Repeat("factorio-factory-must-grow-", 15) // > 255 bytes

	if err := ms.SetSetting(ScopeStartup, "my-bool-setting", "true", "bool"); err != nil {
		t.Fatal(err)
	}
	if err := ms.SetSetting(ScopeStartup, "my-int-setting", "-42", "int"); err != nil {
		t.Fatal(err)
	}
	if err := ms.SetSetting(ScopeStartup, "my-uint-setting", "9001", "uint"); err != nil {
		t.Fatal(err)
	}
	if err := ms.SetSetting(ScopeStartup, "my-double-setting", "3.14159", "double"); err != nil {
		t.Fatal(err)
	}
	if err := ms.SetSetting(ScopeRuntimeGlobal, "my-string-setting", longStr, "string"); err != nil {
		t.Fatal(err)
	}
	if err := ms.SetSetting(ScopeRuntimeUser, "my-empty-string", "", "string"); err != nil {
		t.Fatal(err)
	}
	if err := ms.SetSetting(ScopeRuntimeUser, "my-color-setting", "#ff8000cc", "color"); err != nil {
		t.Fatal(err)
	}

	raw1, err := ms.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}

	decoded, err := ParseModSettings(raw1)
	if err != nil {
		t.Fatalf("ParseModSettings: %v", err)
	}
	if decoded.VersionString() != "2.1.7" {
		t.Fatalf("version = %q, want 2.1.7", decoded.VersionString())
	}

	// Byte-for-byte identical round-trip!
	raw2, err := decoded.Encode()
	if err != nil {
		t.Fatalf("re-Encode: %v", err)
	}
	if !bytes.Equal(raw1, raw2) {
		t.Fatalf("round-trip binary mismatch (%d vs %d bytes)", len(raw1), len(raw2))
	}

	// Verify preserving existing types on auto edit.
	if err := decoded.SetSetting(ScopeStartup, "my-int-setting", "1234", "auto"); err != nil {
		t.Fatalf("SetSetting(int auto): %v", err)
	}
	got, ok := decoded.GetSetting(ScopeStartup, "my-int-setting")
	if !ok || got.Type != PropSigned || got.Value != "1234" {
		t.Fatalf("expected PropSigned 1234, got %+v (ok=%v)", got, ok)
	}

	// Verify WriteModSettings creates .bak on overwrite!
	p := filepath.Join(t.TempDir(), "mod-settings.dat")
	if err := WriteModSettings(p, ms); err != nil {
		t.Fatal(err)
	}
	if err := WriteModSettings(p, decoded); err != nil {
		t.Fatal(err)
	}
	bakBytes, err := os.ReadFile(p + ".bak")
	if err != nil || !bytes.Equal(bakBytes, raw1) {
		t.Fatalf("expected .bak to match original bytes (err=%v)", err)
	}

	// Verify DeleteSetting
	if !decoded.DeleteSetting(ScopeStartup, "my-bool-setting") {
		t.Fatalf("expected DeleteSetting to succeed")
	}
	if _, ok := decoded.GetSetting(ScopeStartup, "my-bool-setting"); ok {
		t.Fatalf("expected deleted setting to be absent")
	}
}
