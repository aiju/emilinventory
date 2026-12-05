package store

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// FieldType controls validation and how the UI renders a field.
type FieldType string

const (
	FieldText     FieldType = "text"     // single line
	FieldLongText FieldType = "longtext" // multi line
	FieldNumber   FieldType = "number"
	FieldIcon     FieldType = "icon"  // a single emoji or character (or two)
	FieldCount    FieldType = "count" // a whole number ≥ 0
)

// Field describes one user-editable item field.
//
// To add a new field: append it here. Values are stored in the items.data
// JSON column, so no migration is needed. The UI, the API, the MCP tool
// schemas and the history all pick it up from this list.
type Field struct {
	Key        string    `json:"key"`
	Label      string    `json:"label"`
	Type       FieldType `json:"type"`
	Required   bool      `json:"required,omitempty"`
	Searchable bool      `json:"searchable,omitempty"`
	// Hint is shown as placeholder text and used in MCP tool descriptions.
	Hint string `json:"hint,omitempty"`
}

var Fields = []Field{
	{Key: "name", Label: "Name", Type: FieldText, Required: true, Searchable: true},
	{Key: "icon", Label: "Icon", Type: FieldIcon,
		Hint: "An emoji or a character, e.g. 🔧 or 台 (stored as text:🔧)"},
	{Key: "quantity", Label: "Quantity", Type: FieldCount,
		Hint: "How many there are; leave empty for a single thing"},
	{Key: "description", Label: "Description", Type: FieldLongText, Searchable: true,
		Hint: "What it is"},
	{Key: "notes", Label: "Notes", Type: FieldLongText, Searchable: true,
		Hint: "Anything else worth remembering"},
}

func FieldByKey(key string) (Field, bool) {
	for _, f := range Fields {
		if f.Key == key {
			return f, true
		}
	}
	return Field{}, false
}

// normalizeField validates a value for a field. It returns nil for "empty",
// which means the field is cleared.
func normalizeField(f Field, v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	switch f.Type {
	case FieldText, FieldLongText:
		s, ok := v.(string)
		if !ok {
			return nil, invalidf("field %q must be a string", f.Key)
		}
		if f.Type == FieldText {
			s = strings.Join(strings.Fields(s), " ")
		} else {
			s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
		}
		if s == "" {
			return nil, nil
		}
		return s, nil
	case FieldIcon:
		s, ok := v.(string)
		if !ok {
			return nil, invalidf("field %q must be a string", f.Key)
		}
		s = strings.TrimSpace(s)
		if s == "" {
			return nil, nil
		}
		return normalizeIcon(s)
	case FieldCount:
		var n float64
		switch x := v.(type) {
		case float64:
			n = x
		case int:
			n = float64(x)
		case int64:
			n = float64(x)
		case string:
			x = strings.TrimSpace(x)
			if x == "" {
				return nil, nil
			}
			i, err := strconv.Atoi(x)
			if err != nil {
				return nil, invalidf("%s must be a whole number", strings.ToLower(f.Label))
			}
			n = float64(i)
		default:
			return nil, invalidf("%s must be a whole number", strings.ToLower(f.Label))
		}
		if n != math.Trunc(n) || n < 0 || n > 1e6 {
			return nil, invalidf("%s must be a whole number from 0 to 1000000", strings.ToLower(f.Label))
		}
		return n, nil
	case FieldNumber:
		switch n := v.(type) {
		case float64:
			return n, nil
		case int:
			return float64(n), nil
		case int64:
			return float64(n), nil
		case string:
			n = strings.TrimSpace(n)
			if n == "" {
				return nil, nil
			}
			x, err := strconv.ParseFloat(n, 64)
			if err != nil {
				return nil, invalidf("field %q must be a number", f.Key)
			}
			return x, nil
		}
		return nil, invalidf("field %q must be a number", f.Key)
	}
	return nil, fmt.Errorf("unknown field type %q", f.Type)
}

// searchText returns the text that goes into the full-text index for a field value.
func searchText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

// Icons are stored as "kind:value":
//
//   - "text:🍳": one or two characters (an emoji, a kanji, a letter)
//   - other kinds (e.g. an uploaded image or an icon from a set) can be
//     added later as new prefixes
//
// Input without a prefix is taken as a text icon, so API and MCP clients
// can simply send "🍳". The web UI draws all icons in one place
// (components/IconView.svelte), so a new kind of icon means changing that
// component and this function.
var iconScheme = regexp.MustCompile(`^([a-z][a-z0-9+.-]*):`)

func normalizeIcon(s string) (any, error) {
	kind, value := "text", s
	if m := iconScheme.FindStringSubmatch(s); m != nil {
		kind, value = m[1], s[len(m[0]):]
	}
	switch kind {
	case "text":
		value = strings.TrimSpace(value)
		if value == "" {
			return nil, nil
		}
		// Emoji can be several code points (skin tones, ZWJ sequences,
		// flags), so this is a loose limit; the UI keeps it to 2 characters.
		if strings.ContainsFunc(value, unicode.IsSpace) || utf8.RuneCountInString(value) > 12 || len(value) > 48 {
			return nil, invalidf("the icon should be a single emoji or character")
		}
		return "text:" + value, nil
	default:
		return nil, invalidf("%s icons aren't supported yet", kind)
	}
}
