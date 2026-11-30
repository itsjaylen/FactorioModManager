package factorio

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io"
	"path"
	"strings"
)

// SaveMod represents a mod entry extracted from a Factorio save archive.
type SaveMod struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	CRC     uint32 `json:"crc,omitempty"`
}

// SaveMetadata contains the Factorio version and active mod list parsed from a save .zip.
type SaveMetadata struct {
	FactorioVersion Version   `json:"factorio_version"`
	Mods            []SaveMod `json:"mods"`
}

// ParseSaveMods extracts the Factorio version and mod list from a Factorio save .zip file.
func ParseSaveMods(saveZipPath string) (*SaveMetadata, error) {
	zr, err := zip.OpenReader(saveZipPath)
	if err != nil {
		return nil, fmt.Errorf("open save zip: %w", err)
	}
	defer zr.Close()

	// Prefer level.dat0 (current save state), fall back to level-init.dat.
	var dat0, initDat *zip.File
	for _, f := range zr.File {
		base := path.Base(strings.ReplaceAll(f.Name, "\\", "/"))
		switch base {
		case "level.dat0":
			dat0 = f
		case "level-init.dat":
			initDat = f
		}
	}

	candidates := []*zip.File{}
	if dat0 != nil {
		candidates = append(candidates, dat0)
	}
	if initDat != nil {
		candidates = append(candidates, initDat)
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("not a valid Factorio save archive: missing level.dat0 and level-init.dat")
	}

	var lastErr error
	for _, f := range candidates {
		raw, err := readPossiblyZlib(f, 8*1024*1024)
		if err != nil {
			lastErr = err
			continue
		}
		meta, err := ParseLevelDatHeader(raw)
		if err == nil && len(meta.Mods) > 0 {
			return meta, nil
		}
		lastErr = err
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("could not extract mod list from save file")
}

func readPossiblyZlib(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	raw, err := io.ReadAll(io.LimitReader(rc, limit))
	if err != nil {
		return nil, err
	}
	if len(raw) >= 2 && raw[0] == 0x78 && (raw[1] == 0x01 || raw[1] == 0x5E || raw[1] == 0x9C || raw[1] == 0xDA) {
		zr, err := zlib.NewReader(bytes.NewReader(raw))
		if err == nil {
			defer zr.Close()
			inflated, err := io.ReadAll(io.LimitReader(zr, limit))
			if err == nil && len(inflated) > 0 {
				return inflated, nil
			}
		}
	}
	return raw, nil
}

// ParseLevelDatHeader parses the Factorio map version and mod list from decompressed level.dat0 / level-init.dat bytes.
func ParseLevelDatHeader(data []byte) (*SaveMetadata, error) {
	if len(data) < 16 {
		return nil, fmt.Errorf("save header too short (%d bytes)", len(data))
	}
	major := int(binary.LittleEndian.Uint16(data[0:2]))
	minor := int(binary.LittleEndian.Uint16(data[2:4]))
	patch := int(binary.LittleEndian.Uint16(data[4:6]))
	ver := Version{Major: major, Minor: minor, Patch: patch}

	// First try structured sequential parsing (works for standard 1.1 and 2.0 headers).
	if mods, err := parseHeaderSequential(data, ver); err == nil && len(mods) > 0 {
		return &SaveMetadata{FactorioVersion: ver, Mods: mods}, nil
	}

	// Fallback: locate the serialized mod array by finding the "base" entry pattern and
	// validating all consecutive (name, major, minor, patch, crc) records.
	if mods, ok := scanModArrayFallback(data); ok && len(mods) > 0 {
		return &SaveMetadata{FactorioVersion: ver, Mods: mods}, nil
	}

	return nil, fmt.Errorf("failed to locate mod list in Factorio %s save header", ver.String())
}

type binReader struct {
	b   []byte
	pos int
}

func (r *binReader) rem() int { return len(r.b) - r.pos }

func (r *binReader) u8() (uint8, error) {
	if r.rem() < 1 {
		return 0, io.ErrUnexpectedEOF
	}
	v := r.b[r.pos]
	r.pos++
	return v, nil
}

func (r *binReader) u16() (uint16, error) {
	if r.rem() < 2 {
		return 0, io.ErrUnexpectedEOF
	}
	v := binary.LittleEndian.Uint16(r.b[r.pos : r.pos+2])
	r.pos += 2
	return v, nil
}

func (r *binReader) u32() (uint32, error) {
	if r.rem() < 4 {
		return 0, io.ErrUnexpectedEOF
	}
	v := binary.LittleEndian.Uint32(r.b[r.pos : r.pos+4])
	r.pos += 4
	return v, nil
}

func (r *binReader) optU16() (uint16, error) {
	b, err := r.u8()
	if err != nil {
		return 0, err
	}
	if b == 0xFF {
		return r.u16()
	}
	return uint16(b), nil
}

func (r *binReader) optU32() (uint32, error) {
	b, err := r.u8()
	if err != nil {
		return 0, err
	}
	if b == 0xFF {
		return r.u32()
	}
	return uint32(b), nil
}

func (r *binReader) str() (string, error) {
	n, err := r.optU32()
	if err != nil {
		return "", err
	}
	if n > 4096 || int(n) > r.rem() {
		return "", fmt.Errorf("invalid string length %d", n)
	}
	s := string(r.b[r.pos : r.pos+int(n)])
	r.pos += int(n)
	return s, nil
}

func parseHeaderSequential(data []byte, ver Version) ([]SaveMod, error) {
	r := &binReader{b: data, pos: 8} // skip 4x uint16 version + build
	if _, err := r.u8(); err != nil { // quality/branch byte
		return nil, err
	}
	// campaign, scenario, base_mod
	for i := 0; i < 3; i++ {
		if _, err := r.str(); err != nil {
			return nil, err
		}
	}
	// difficulty, finished, player_won
	for i := 0; i < 3; i++ {
		if _, err := r.u8(); err != nil {
			return nil, err
		}
	}
	// next_level
	if _, err := r.str(); err != nil {
		return nil, err
	}
	// can_continue, finished_but_continuing, saving_replay, allow_non_admin_debug_options
	for i := 0; i < 4; i++ {
		if _, err := r.u8(); err != nil {
			return nil, err
		}
	}
	// loaded_from (3x uint16) + loaded_from_build (uint16) + allowed_commands (uint8)
	for i := 0; i < 4; i++ {
		if _, err := r.u16(); err != nil {
			return nil, err
		}
	}
	if _, err := r.u8(); err != nil {
		return nil, err
	}
	// Factorio 2.0+ can have 0..2 extra bytes before mod count; try offset 0, then small adjustments.
	basePos := r.pos
	maxExtra := 0
	if ver.Major >= 2 {
		maxExtra = 4
	}
	for extra := 0; extra <= maxExtra; extra++ {
		r.pos = basePos + extra
		mods, err := readModVector(r)
		if err == nil && hasBaseMod(mods) {
			return mods, nil
		}
	}
	return nil, fmt.Errorf("mod vector not found at expected header offset")
}

func readModVector(r *binReader) ([]SaveMod, error) {
	count, err := r.optU32()
	if err != nil || count == 0 || count > 2000 {
		return nil, fmt.Errorf("implausible mod count %d", count)
	}
	mods := make([]SaveMod, 0, count)
	for i := uint32(0); i < count; i++ {
		name, err := r.str()
		if err != nil || !isValidModName(name) {
			return nil, fmt.Errorf("invalid mod name %q", name)
		}
		maj, err := r.optU16()
		if err != nil {
			return nil, err
		}
		min, err := r.optU16()
		if err != nil {
			return nil, err
		}
		pat, err := r.optU16()
		if err != nil {
			return nil, err
		}
		crc, err := r.u32()
		if err != nil {
			return nil, err
		}
		mods = append(mods, SaveMod{
			Name:    name,
			Version: fmt.Sprintf("%d.%d.%d", maj, min, pat),
			CRC:     crc,
		})
	}
	return mods, nil
}

func scanModArrayFallback(data []byte) ([]SaveMod, bool) {
	// Search the first 128KB for the byte sequence `\x04base` preceded by a plausible mod count.
	limit := len(data)
	if limit > 128*1024 {
		limit = 128 * 1024
	}
	needle := []byte{0x04, 'b', 'a', 's', 'e'}
	offset := 0
	for offset < limit {
		idx := bytes.Index(data[offset:limit], needle)
		if idx < 0 {
			break
		}
		abs := offset + idx
		// Try 1-byte count immediately before `\x04base` or 5-byte optim_uint32 (`0xFF` + uint32).
		for _, back := range []int{1, 5} {
			if abs-back < 8 {
				continue
			}
			r := &binReader{b: data, pos: abs - back}
			mods, err := readModVector(r)
			if err == nil && hasBaseMod(mods) {
				return mods, true
			}
		}
		offset = abs + 1
	}
	return nil, false
}

func hasBaseMod(mods []SaveMod) bool {
	for _, m := range mods {
		if m.Name == "base" {
			return true
		}
	}
	return false
}

func isValidModName(name string) bool {
	if len(name) == 0 || len(name) > 128 {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r > 0x7E {
			return false
		}
	}
	return true
}
