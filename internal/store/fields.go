package store

import (
	"fmt"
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
	FieldIcon     FieldType = "icon" // a single emoji or character (or two)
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
		Hint: "An emoji or a character, e.g. 🔧 or 台"},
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
		return s, validateIcon(s)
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

// Icons are stored as a string:
//
//   - plain text: one or two characters (an emoji, a kanji, a letter)
//   - "scheme:value": reserved for other kinds of icon added later
//     (e.g. an uploaded image or an icon from a set). Text icons can
//     never look like this, since they are at most two characters.
//
// The web UI draws all icons in one place (components/IconView.svelte),
// so a new kind of icon means changing that component and this function.
var iconScheme = regexp.MustCompile(`^[a-z][a-z0-9+.-]*:`)

func validateIcon(s string) error {
	if m := iconScheme.FindString(s); m != "" {
		return invalidf("%s icons aren't supported yet", strings.TrimSuffix(m, ":"))
	}
	// Emoji can be several code points (skin tones, ZWJ sequences, flags),
	// so this is a loose limit; the UI keeps it to 2 characters.
	if strings.ContainsFunc(s, unicode.IsSpace) || utf8.RuneCountInString(s) > 12 || len(s) > 48 {
		return invalidf("the icon should be a single emoji or character")
	}
	return nil
}
