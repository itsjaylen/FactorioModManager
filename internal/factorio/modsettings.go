package factorio

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// PropertyType identifies a Factorio PropertyTree node type.
type PropertyType uint8

const (
	PropNone   PropertyType = 0
	PropBool   PropertyType = 1
	PropNumber PropertyType = 2
	PropString PropertyType = 3
	PropList   PropertyType = 4
	PropDict   PropertyType = 5
	PropSigned PropertyType = 6 // Factorio 2.0+ int64
	PropUint   PropertyType = 7 // Factorio 2.0+ uint64
)

// String returns a human-readable label for a PropertyType.
func (t PropertyType) String() string {
	switch t {
	case PropNone:
		return "none"
	case PropBool:
		return "bool"
	case PropNumber:
		return "double"
	case PropString:
		return "string"
	case PropList:
		return "list"
	case PropDict:
		return "dict"
	case PropSigned:
		return "int"
	case PropUint:
		return "uint"
	default:
		return fmt.Sprintf("type(%d)", t)
	}
}

// DictEntry preserves exact key order inside a Factorio PropertyTree dictionary.
type DictEntry struct {
	Key   string
	Value *PropertyTree
}

// PropertyTree represents a node in Factorio's binary PropertyTree format.
type PropertyTree struct {
	Type    PropertyType
	AnyType bool

	BoolVal   bool
	NumberVal float64
	StringVal string
	SignedVal int64
	UintVal   uint64
	ListVal   []*PropertyTree
	DictVal   []DictEntry
}

// ModSettingsFile represents a decoded Factorio mod-settings.dat file.
type ModSettingsFile struct {
	Major     uint16
	Minor     uint16
	Patch     uint16
	Dev       uint16
	ExtraBool bool // The 1-byte boolean after the 8-byte version header (Factorio >= 0.17)
	Root      *PropertyTree
}

// SettingScope names a Factorio mod setting stage.
type SettingScope = string

const (
	ScopeStartup       SettingScope = "startup"
	ScopeRuntimeGlobal SettingScope = "runtime-global"
	ScopeRuntimeUser   SettingScope = "runtime-per-user"
)

// SettingEntry is a flattened, human-readable view of one entry in mod-settings.dat.
type SettingEntry struct {
	Scope     string       `json:"scope"`
	Name      string       `json:"name"`
	Type      PropertyType `json:"-"`
	TypeName  string       `json:"type"`
	Value     string       `json:"value"`
	RawValue  any          `json:"raw_value"`
}

// NewModSettingsFile creates an empty Factorio mod-settings.dat structure for the given version (e.g. "2.1").
func NewModSettingsFile(factorioVersion string) *ModSettingsFile {
	v, err := ParseVersion(factorioVersion)
	if err != nil {
		v = Version{Major: 2, Minor: 0, Patch: 0}
	}
	return &ModSettingsFile{
		Major:     uint16(v.Major),
		Minor:     uint16(v.Minor),
		Patch:     uint16(v.Patch),
		Dev:       0,
		ExtraBool: false,
		Root: &PropertyTree{
			Type: PropDict,
			DictVal: []DictEntry{
				{Key: ScopeStartup, Value: &PropertyTree{Type: PropDict}},
				{Key: ScopeRuntimeGlobal, Value: &PropertyTree{Type: PropDict}},
				{Key: ScopeRuntimeUser, Value: &PropertyTree{Type: PropDict}},
			},
		},
	}
}

// VersionString returns the Factorio version recorded in the mod-settings.dat header.
func (m *ModSettingsFile) VersionString() string {
	return fmt.Sprintf("%d.%d.%d", m.Major, m.Minor, m.Patch)
}

// ReadModSettings reads and decodes a Factorio mod-settings.dat binary file.
func ReadModSettings(path string) (*ModSettingsFile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseModSettings(raw)
}

// ParseModSettings decodes raw mod-settings.dat bytes.
func ParseModSettings(data []byte) (*ModSettingsFile, error) {
	if len(data) < 11 {
		return nil, fmt.Errorf("mod-settings.dat too short (%d bytes)", len(data))
	}
	r := &ptReader{b: data}
	major, _ := r.u16()
	minor, _ := r.u16()
	patch, _ := r.u16()
	dev, _ := r.u16()
	extraBool, err := r.bool()
	if err != nil {
		return nil, fmt.Errorf("read header flag: %w", err)
	}
	root, err := r.readTree()
	if err != nil {
		return nil, fmt.Errorf("decode property tree: %w", err)
	}
	if root.Type != PropDict {
		return nil, fmt.Errorf("unexpected root property tree type %s (expected dict)", root.Type)
	}
	return &ModSettingsFile{
		Major:     major,
		Minor:     minor,
		Patch:     patch,
		Dev:       dev,
		ExtraBool: extraBool,
		Root:      root,
	}, nil
}

// Encode serializes the ModSettingsFile back into Factorio's exact binary mod-settings.dat format.
func (m *ModSettingsFile) Encode() ([]byte, error) {
	if m.Root == nil {
		return nil, fmt.Errorf("nil root property tree")
	}
	var w ptWriter
	w.u16(m.Major)
	w.u16(m.Minor)
	w.u16(m.Patch)
	w.u16(m.Dev)
	w.bool(m.ExtraBool)
	if err := w.writeTree(m.Root); err != nil {
		return nil, err
	}
	return w.buf.Bytes(), nil
}

// WriteModSettings writes a ModSettingsFile atomically, backing up any existing file to .bak first.
func WriteModSettings(path string, ms *ModSettingsFile) error {
	data, err := ms.Encode()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// Back up existing mod-settings.dat before overwriting.
	if existing, err := os.ReadFile(path); err == nil && len(existing) > 0 {
		_ = os.WriteFile(path+".bak", existing, 0o644)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ListSettings returns all settings (or only those in scopeFilter if non-empty).
func (m *ModSettingsFile) ListSettings(scopeFilter string) []SettingEntry {
	if m == nil || m.Root == nil {
		return nil
	}
	var out []SettingEntry
	for _, scopeEntry := range m.Root.DictVal {
		if scopeFilter != "" && scopeEntry.Key != scopeFilter {
			continue
		}
		if scopeEntry.Value == nil || scopeEntry.Value.Type != PropDict {
			continue
		}
		for _, settingEntry := range scopeEntry.Value.DictVal {
			valNode := findDictKey(settingEntry.Value, "value")
			if valNode == nil {
				continue
			}
			typeName := valNode.Type.String()
			if isColorDict(valNode) {
				typeName = "color"
			}
			out = append(out, SettingEntry{
				Scope:    scopeEntry.Key,
				Name:     settingEntry.Key,
				Type:     valNode.Type,
				TypeName: typeName,
				Value:    formatPropertyValue(valNode),
				RawValue: propertyToGoValue(valNode),
			})
		}
	}
	return out
}

// GetSetting returns a single setting entry if present.
func (m *ModSettingsFile) GetSetting(scope, name string) (SettingEntry, bool) {
	for _, s := range m.ListSettings(scope) {
		if s.Name == name {
			return s, true
		}
	}
	return SettingEntry{}, false
}

// SetSetting updates an existing setting (preserving its exact PropertyTree type) or creates a new one.
// explicitType may be "", "auto", "bool", "int", "uint", "double", "string", or "color".
func (m *ModSettingsFile) SetSetting(scope, name, rawValue, explicitType string) error {
	if scope == "" {
		scope = ScopeStartup
	}
	if scope != ScopeStartup && scope != ScopeRuntimeGlobal && scope != ScopeRuntimeUser {
		return fmt.Errorf("invalid setting scope %q (must be startup, runtime-global, or runtime-per-user)", scope)
	}
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("setting name cannot be empty")
	}

	scopeNode := m.ensureDictKey(m.Root, scope)
	existingSetting := findDictKey(scopeNode, name)
	existingVal := findDictKey(existingSetting, "value")

	var newNode *PropertyTree
	var err error

	typ := strings.ToLower(strings.TrimSpace(explicitType))
	if (typ == "" || typ == "auto") && existingVal != nil {
		// Preserve exact existing Factorio type!
		newNode, err = parseValueForExistingNode(rawValue, existingVal)
	} else {
		newNode, err = parseValueWithType(rawValue, typ, m.Major >= 2)
	}
	if err != nil {
		return err
	}

	if existingSetting == nil {
		existingSetting = &PropertyTree{Type: PropDict}
		setDictKey(scopeNode, name, existingSetting)
	}
	setDictKey(existingSetting, "value", newNode)
	return nil
}

// DeleteSetting removes a setting override from the given scope so Factorio falls back to the mod's default.
func (m *ModSettingsFile) DeleteSetting(scope, name string) bool {
	scopeNode := findDictKey(m.Root, scope)
	if scopeNode == nil || scopeNode.Type != PropDict {
		return false
	}
	for i, e := range scopeNode.DictVal {
		if e.Key == name {
			scopeNode.DictVal = append(scopeNode.DictVal[:i], scopeNode.DictVal[i+1:]...)
			return true
		}
	}
	return false
}

// ExportJSON formats the decoded mod-settings.dat as readable indented JSON.
func (m *ModSettingsFile) ExportJSON() ([]byte, error) {
	payload := map[string]any{
		"factorio_version": m.VersionString(),
		"settings":         propertyToGoValue(m.Root),
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// --- PropertyTree helpers ---

func (m *ModSettingsFile) ensureDictKey(dict *PropertyTree, key string) *PropertyTree {
	if existing := findDictKey(dict, key); existing != nil && existing.Type == PropDict {
		return existing
	}
	child := &PropertyTree{Type: PropDict}
	setDictKey(dict, key, child)
	return child
}

func findDictKey(dict *PropertyTree, key string) *PropertyTree {
	if dict == nil || dict.Type != PropDict {
		return nil
	}
	for _, e := range dict.DictVal {
		if e.Key == key {
			return e.Value
		}
	}
	return nil
}

func setDictKey(dict *PropertyTree, key string, val *PropertyTree) {
	for i := range dict.DictVal {
		if dict.DictVal[i].Key == key {
			dict.DictVal[i].Value = val
			return
		}
	}
	dict.DictVal = append(dict.DictVal, DictEntry{Key: key, Value: val})
}

func isColorDict(n *PropertyTree) bool {
	if n == nil || n.Type != PropDict || len(n.DictVal) < 3 || len(n.DictVal) > 4 {
		return false
	}
	hasR, hasG, hasB := false, false, false
	for _, e := range n.DictVal {
		if e.Value == nil || e.Value.Type != PropNumber {
			return false
		}
		switch e.Key {
		case "r":
			hasR = true
		case "g":
			hasG = true
		case "b":
			hasB = true
		case "a":
		default:
			return false
		}
	}
	return hasR && hasG && hasB
}

func formatPropertyValue(n *PropertyTree) string {
	if n == nil {
		return "<nil>"
	}
	switch n.Type {
	case PropNone:
		return "none"
	case PropBool:
		return strconv.FormatBool(n.BoolVal)
	case PropNumber:
		return strconv.FormatFloat(n.NumberVal, 'g', -1, 64)
	case PropString:
		return n.StringVal
	case PropSigned:
		return strconv.FormatInt(n.SignedVal, 10)
	case PropUint:
		return strconv.FormatUint(n.UintVal, 10)
	case PropDict:
		if isColorDict(n) {
			r := findDictKey(n, "r").NumberVal
			g := findDictKey(n, "g").NumberVal
			b := findDictKey(n, "b").NumberVal
			a := 1.0
			if aNode := findDictKey(n, "a"); aNode != nil {
				a = aNode.NumberVal
			}
			return fmt.Sprintf("rgba(%.3g, %.3g, %.3g, %.3g)", r, g, b, a)
		}
		b, _ := json.Marshal(propertyToGoValue(n))
		return string(b)
	case PropList:
		b, _ := json.Marshal(propertyToGoValue(n))
		return string(b)
	default:
		return fmt.Sprintf("<unknown:%d>", n.Type)
	}
}

func propertyToGoValue(n *PropertyTree) any {
	if n == nil {
		return nil
	}
	switch n.Type {
	case PropNone:
		return nil
	case PropBool:
		return n.BoolVal
	case PropNumber:
		return n.NumberVal
	case PropString:
		return n.StringVal
	case PropSigned:
		return n.SignedVal
	case PropUint:
		return n.UintVal
	case PropList:
		arr := make([]any, 0, len(n.ListVal))
		for _, item := range n.ListVal {
			arr = append(arr, propertyToGoValue(item))
		}
		return arr
	case PropDict:
		obj := make(map[string]any, len(n.DictVal))
		for _, e := range n.DictVal {
			obj[e.Key] = propertyToGoValue(e.Value)
		}
		return obj
	default:
		return nil
	}
}

func parseValueForExistingNode(raw string, existing *PropertyTree) (*PropertyTree, error) {
	if isColorDict(existing) {
		return parseColorNode(raw, existing.AnyType)
	}
	switch existing.Type {
	case PropBool:
		b, err := strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("expected boolean (true/false), got %q", raw)
		}
		return &PropertyTree{Type: PropBool, AnyType: existing.AnyType, BoolVal: b}, nil
	case PropSigned:
		v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("expected integer, got %q", raw)
		}
		return &PropertyTree{Type: PropSigned, AnyType: existing.AnyType, SignedVal: v}, nil
	case PropUint:
		v, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("expected unsigned integer, got %q", raw)
		}
		return &PropertyTree{Type: PropUint, AnyType: existing.AnyType, UintVal: v}, nil
	case PropNumber:
		v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil {
			return nil, fmt.Errorf("expected number, got %q", raw)
		}
		return &PropertyTree{Type: PropNumber, AnyType: existing.AnyType, NumberVal: v}, nil
	case PropString:
		return &PropertyTree{Type: PropString, AnyType: existing.AnyType, StringVal: raw}, nil
	default:
		return nil, fmt.Errorf("cannot edit setting of type %s via plain text", existing.Type)
	}
}

func parseValueWithType(raw, typ string, isFactorio2 bool) (*PropertyTree, error) {
	trimmed := strings.TrimSpace(raw)
	switch typ {
	case "bool":
		b, err := strconv.ParseBool(trimmed)
		if err != nil {
			return nil, fmt.Errorf("invalid bool %q", raw)
		}
		return &PropertyTree{Type: PropBool, BoolVal: b}, nil
	case "int":
		v, err := strconv.ParseInt(trimmed, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid int %q", raw)
		}
		if isFactorio2 {
			return &PropertyTree{Type: PropSigned, SignedVal: v}, nil
		}
		return &PropertyTree{Type: PropNumber, NumberVal: float64(v)}, nil
	case "uint":
		v, err := strconv.ParseUint(trimmed, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid uint %q", raw)
		}
		return &PropertyTree{Type: PropUint, UintVal: v}, nil
	case "double", "number", "float":
		v, err := strconv.ParseFloat(trimmed, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid double %q", raw)
		}
		return &PropertyTree{Type: PropNumber, NumberVal: v}, nil
	case "string":
		return &PropertyTree{Type: PropString, StringVal: raw}, nil
	case "color":
		return parseColorNode(raw, false)
	case "", "auto":
		if strings.EqualFold(trimmed, "true") || strings.EqualFold(trimmed, "false") {
			return &PropertyTree{Type: PropBool, BoolVal: strings.EqualFold(trimmed, "true")}, nil
		}
		if i, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
			if isFactorio2 {
				return &PropertyTree{Type: PropSigned, SignedVal: i}, nil
			}
			return &PropertyTree{Type: PropNumber, NumberVal: float64(i)}, nil
		}
		if f, err := strconv.ParseFloat(trimmed, 64); err == nil {
			return &PropertyTree{Type: PropNumber, NumberVal: f}, nil
		}
		return &PropertyTree{Type: PropString, StringVal: raw}, nil
	default:
		return nil, fmt.Errorf("unsupported setting type %q (use auto, bool, int, double, string, or color)", typ)
	}
}

// parseColorNode parses "#RRGGBB", "#RRGGBBAA", "r,g,b", or "r,g,b,a" (floats 0..1).
func parseColorNode(raw string, anyType bool) (*PropertyTree, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "rgba(")
	s = strings.TrimPrefix(s, "rgb(")
	s = strings.TrimSuffix(s, ")")

	var r, g, b, a float64
	a = 1.0

	if strings.HasPrefix(s, "#") {
		hexStr := strings.TrimPrefix(s, "#")
		if len(hexStr) != 6 && len(hexStr) != 8 {
			return nil, fmt.Errorf("hex color must be #RRGGBB or #RRGGBBAA")
		}
		rv, err1 := strconv.ParseUint(hexStr[0:2], 16, 8)
		gv, err2 := strconv.ParseUint(hexStr[2:4], 16, 8)
		bv, err3 := strconv.ParseUint(hexStr[4:6], 16, 8)
		if err1 != nil || err2 != nil || err3 != nil {
			return nil, fmt.Errorf("invalid hex color %q", raw)
		}
		r, g, b = float64(rv)/255.0, float64(gv)/255.0, float64(bv)/255.0
		if len(hexStr) == 8 {
			av, err4 := strconv.ParseUint(hexStr[6:8], 16, 8)
			if err4 != nil {
				return nil, fmt.Errorf("invalid hex alpha in %q", raw)
			}
			a = float64(av) / 255.0
		}
	} else {
		parts := strings.Split(s, ",")
		if len(parts) != 3 && len(parts) != 4 {
			return nil, fmt.Errorf("color must be #RRGGBB[AA] or r,g,b[,a]")
		}
		var err error
		if r, err = strconv.ParseFloat(strings.TrimSpace(parts[0]), 64); err != nil {
			return nil, fmt.Errorf("invalid red value: %w", err)
		}
		if g, err = strconv.ParseFloat(strings.TrimSpace(parts[1]), 64); err != nil {
			return nil, fmt.Errorf("invalid green value: %w", err)
		}
		if b, err = strconv.ParseFloat(strings.TrimSpace(parts[2]), 64); err != nil {
			return nil, fmt.Errorf("invalid blue value: %w", err)
		}
		if len(parts) == 4 {
			if a, err = strconv.ParseFloat(strings.TrimSpace(parts[3]), 64); err != nil {
				return nil, fmt.Errorf("invalid alpha value: %w", err)
			}
		}
	}

	return &PropertyTree{
		Type:    PropDict,
		AnyType: anyType,
		DictVal: []DictEntry{
			{Key: "r", Value: &PropertyTree{Type: PropNumber, NumberVal: r}},
			{Key: "g", Value: &PropertyTree{Type: PropNumber, NumberVal: g}},
			{Key: "b", Value: &PropertyTree{Type: PropNumber, NumberVal: b}},
			{Key: "a", Value: &PropertyTree{Type: PropNumber, NumberVal: a}},
		},
	}, nil
}

// --- Low-level binary PropertyTree reader & writer ---

type ptReader struct {
	b   []byte
	pos int
}

func (r *ptReader) rem() int { return len(r.b) - r.pos }

func (r *ptReader) u8() (uint8, error) {
	if r.rem() < 1 {
		return 0, io.ErrUnexpectedEOF
	}
	v := r.b[r.pos]
	r.pos++
	return v, nil
}

func (r *ptReader) bool() (bool, error) {
	v, err := r.u8()
	return v != 0, err
}

func (r *ptReader) u16() (uint16, error) {
	if r.rem() < 2 {
		return 0, io.ErrUnexpectedEOF
	}
	v := binary.LittleEndian.Uint16(r.b[r.pos : r.pos+2])
	r.pos += 2
	return v, nil
}

func (r *ptReader) u32() (uint32, error) {
	if r.rem() < 4 {
		return 0, io.ErrUnexpectedEOF
	}
	v := binary.LittleEndian.Uint32(r.b[r.pos : r.pos+4])
	r.pos += 4
	return v, nil
}

func (r *ptReader) u64() (uint64, error) {
	if r.rem() < 8 {
		return 0, io.ErrUnexpectedEOF
	}
	v := binary.LittleEndian.Uint64(r.b[r.pos : r.pos+8])
	r.pos += 8
	return v, nil
}

func (r *ptReader) optU32() (uint32, error) {
	b, err := r.u8()
	if err != nil {
		return 0, err
	}
	if b == 0xFF {
		return r.u32()
	}
	return uint32(b), nil
}

func (r *ptReader) ptString() (string, error) {
	isEmpty, err := r.bool()
	if err != nil {
		return "", err
	}
	if isEmpty {
		return "", nil
	}
	n, err := r.optU32()
	if err != nil {
		return "", err
	}
	if int(n) > r.rem() {
		return "", fmt.Errorf("string length %d exceeds remaining %d bytes", n, r.rem())
	}
	s := string(r.b[r.pos : r.pos+int(n)])
	r.pos += int(n)
	return s, nil
}

func (r *ptReader) readTree() (*PropertyTree, error) {
	typByte, err := r.u8()
	if err != nil {
		return nil, err
	}
	anyType, err := r.bool()
	if err != nil {
		return nil, err
	}
	node := &PropertyTree{
		Type:    PropertyType(typByte),
		AnyType: anyType,
	}

	switch node.Type {
	case PropNone:
		return node, nil
	case PropBool:
		node.BoolVal, err = r.bool()
		return node, err
	case PropNumber:
		bits, err := r.u64()
		if err != nil {
			return nil, err
		}
		node.NumberVal = math.Float64frombits(bits)
		return node, nil
	case PropString:
		node.StringVal, err = r.ptString()
		return node, err
	case PropList:
		count, err := r.u32()
		if err != nil {
			return nil, err
		}
		if count > 1_000_000 {
			return nil, fmt.Errorf("implausible list length %d", count)
		}
		node.ListVal = make([]*PropertyTree, 0, count)
		for i := uint32(0); i < count; i++ {
			if _, err := r.ptString(); err != nil { // empty key
				return nil, err
			}
			val, err := r.readTree()
			if err != nil {
				return nil, err
			}
			node.ListVal = append(node.ListVal, val)
		}
		return node, nil
	case PropDict:
		count, err := r.u32()
		if err != nil {
			return nil, err
		}
		if count > 1_000_000 {
			return nil, fmt.Errorf("implausible dict length %d", count)
		}
		node.DictVal = make([]DictEntry, 0, count)
		for i := uint32(0); i < count; i++ {
			key, err := r.ptString()
			if err != nil {
				return nil, err
			}
			val, err := r.readTree()
			if err != nil {
				return nil, err
			}
			node.DictVal = append(node.DictVal, DictEntry{Key: key, Value: val})
		}
		return node, nil
	case PropSigned:
		bits, err := r.u64()
		if err != nil {
			return nil, err
		}
		node.SignedVal = int64(bits)
		return node, nil
	case PropUint:
		bits, err := r.u64()
		if err != nil {
			return nil, err
		}
		node.UintVal = bits
		return node, nil
	default:
		return nil, fmt.Errorf("unsupported property tree type %d at offset %d", typByte, r.pos-2)
	}
}

type ptWriter struct {
	buf bytes.Buffer
}

func (w *ptWriter) u8(v uint8) { w.buf.WriteByte(v) }

func (w *ptWriter) bool(v bool) {
	if v {
		w.u8(1)
	} else {
		w.u8(0)
	}
}

func (w *ptWriter) u16(v uint16) {
	var b [2]byte
	binary.LittleEndian.PutUint16(b[:], v)
	w.buf.Write(b[:])
}

func (w *ptWriter) u32(v uint32) {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	w.buf.Write(b[:])
}

func (w *ptWriter) u64(v uint64) {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], v)
	w.buf.Write(b[:])
}

func (w *ptWriter) optU32(v uint32) {
	if v < 0xFF {
		w.u8(uint8(v))
	} else {
		w.u8(0xFF)
		w.u32(v)
	}
}

func (w *ptWriter) ptString(s string) {
	if len(s) == 0 {
		w.bool(true)
		return
	}
	w.bool(false)
	w.optU32(uint32(len(s)))
	w.buf.WriteString(s)
}

func (w *ptWriter) writeTree(node *PropertyTree) error {
	if node == nil {
		w.u8(uint8(PropNone))
		w.bool(false)
		return nil
	}
	w.u8(uint8(node.Type))
	w.bool(node.AnyType)

	switch node.Type {
	case PropNone:
		return nil
	case PropBool:
		w.bool(node.BoolVal)
		return nil
	case PropNumber:
		w.u64(math.Float64bits(node.NumberVal))
		return nil
	case PropString:
		w.ptString(node.StringVal)
		return nil
	case PropList:
		w.u32(uint32(len(node.ListVal)))
		for _, item := range node.ListVal {
			w.ptString("")
			if err := w.writeTree(item); err != nil {
				return err
			}
		}
		return nil
	case PropDict:
		w.u32(uint32(len(node.DictVal)))
		for _, e := range node.DictVal {
			w.ptString(e.Key)
			if err := w.writeTree(e.Value); err != nil {
				return err
			}
		}
		return nil
	case PropSigned:
		w.u64(uint64(node.SignedVal))
		return nil
	case PropUint:
		w.u64(node.UintVal)
		return nil
	default:
		return fmt.Errorf("unsupported property tree type %d", node.Type)
	}
}
