package label

import (
	"image"
	"log"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// The Go fonts only cover Latin, Greek and Cyrillic. Names in other
// scripts (Chinese, Japanese, Korean…) are drawn with a fallback font:
// Noto Sans CJK, or any font file named by EMILINV_LABEL_FONT_CJK. The Nix
// build sets the path at link time; it's too big to put into the binary.
var defaultCJKFont = "" // set with -ldflags -X

var cjk *opentype.Font

func loadCJK() {
	path := os.Getenv("EMILINV_LABEL_FONT_CJK")
	if path == "" {
		path = defaultCJKFont
	}
	if path == "" {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		log.Printf("labels: CJK font: %v", err)
		return
	}
	if c, err := opentype.ParseCollection(b); err == nil {
		// Noto Sans CJK comes as a collection of regional variants. The
		// Japanese one covers simplified/traditional Chinese characters too.
		for i := 0; i < c.NumFonts(); i++ {
			f, err := c.Font(i)
			if err != nil {
				continue
			}
			if cjk == nil {
				cjk = f
			}
			if n, _ := f.Name(nil, sfnt.NameIDFamily); strings.Contains(n, " JP") {
				cjk = f
				break
			}
		}
	} else if f, err := opentype.Parse(b); err == nil {
		cjk = f
	} else {
		log.Printf("labels: CJK font %s: %v", path, err)
	}
}

// HasCJKFont reports whether names in Chinese/Japanese/Korean can be drawn.
func HasCJKFont() bool {
	fontsOnce.Do(loadFonts)
	return cjk != nil
}

// nameFontFace is the face for names: Go Medium, falling back to the CJK font
// for characters it doesn't have.
func nameFontFace(px float64) font.Face {
	primary := face(medium, px)
	if cjk == nil {
		return primary
	}
	return &fallbackFace{primary: primary, fallback: face(cjk, px), primaryFont: medium}
}

// fallbackFace draws each character with the first font that has it. Its
// metrics are the primary font's, so Latin text lays out exactly as before.
type fallbackFace struct {
	primary, fallback font.Face
	primaryFont       *sfnt.Font
	buf               sfnt.Buffer
}

func (f *fallbackFace) pick(r rune) font.Face {
	if i, err := f.primaryFont.GlyphIndex(&f.buf, r); err == nil && i != 0 {
		return f.primary
	}
	return f.fallback
}

func (f *fallbackFace) Close() error {
	f.primary.Close()
	return f.fallback.Close()
}

func (f *fallbackFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	return f.pick(r).Glyph(dot, r)
}

func (f *fallbackFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	return f.pick(r).GlyphBounds(r)
}

func (f *fallbackFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	return f.pick(r).GlyphAdvance(r)
}

func (f *fallbackFace) Kern(r0, r1 rune) fixed.Int26_6 {
	a, b := f.pick(r0), f.pick(r1)
	if a != b {
		return 0
	}
	return a.Kern(r0, r1)
}

func (f *fallbackFace) Metrics() font.Metrics { return f.primary.Metrics() }

// ---- line breaking ----

// breakable reports whether a line may break before and after r without a
// space: ideographs, kana, hangul and CJK punctuation.
func breakable(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) ||
		(r >= 0x3000 && r <= 0x303F) || // CJK symbols and punctuation
		(r >= 0xFF00 && r <= 0xFFEF) // fullwidth forms
}

// segment is a piece of text that is kept together on a line.
type segment struct {
	text        string
	spaceBefore bool
}

// segments splits text into words (at spaces) and single CJK characters.
func segments(text string) []segment {
	var out []segment
	space := false
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, segment{cur.String(), space})
			cur.Reset()
			space = false
		}
	}
	for _, r := range text {
		switch {
		case unicode.IsSpace(r):
			flush()
			space = len(out) > 0
		case breakable(r):
			flush()
			out = append(out, segment{string(r), space})
			space = false
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

// hardBreak splits off the longest prefix of s (at least one character)
// that fits into width.
func hardBreak(f font.Face, s string, width int) (string, string) {
	cut := len(s)
	for {
		_, n := utf8.DecodeLastRuneInString(s[:cut])
		if cut-n <= 0 || font.MeasureString(f, s[:cut]).Ceil() <= width {
			break
		}
		cut -= n
	}
	return s[:cut], s[cut:]
}
