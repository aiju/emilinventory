// Package label renders QR labels for Brother QL printers (300 dpi).
package label

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"rsc.io/qr"

	"github.com/aiju/emilinventory/internal/ql"
)

const DPI = 300

// Size is a label format. Width is along the tape (the long side for
// die-cut labels), height across it.
type Size struct {
	Key      string  `json:"key"`
	Name     string  `json:"name"`
	WidthMM  float64 `json:"width_mm"`  // the label as laid out (landscape)
	HeightMM float64 `json:"height_mm"` //
	// The printable area in dots at 300 dpi (the printer can't print to the
	// edges), as laid out: PrintW along WidthMM, PrintH along HeightMM.
	PrintW int `json:"-"`
	PrintH int `json:"-"`
	// Compact labels only show the QR code and the ID.
	Compact bool `json:"compact"`
	// The roll as the printer sees it, and whether the layout's width runs
	// across the tape (otherwise it runs along it and gets rotated).
	Media  ql.Media `json:"-"`
	Across bool     `json:"-"`
	// Two-colour (black/red) tape: the ID is printed in red.
	TwoColor bool `json:"two_color"`
	// Long die-cut labels can be printed on one half only, to be cut in
	// half for small things; see Half.
	Halvable bool `json:"halvable"`
	half     bool

	PrintWidthMM  float64 `json:"print_width_mm"`
	PrintHeightMM float64 `json:"print_height_mm"`
}

// Geometry from Brother's QL raster specs (as tabulated in brother_ql).
var Sizes = withPrintMM([]Size{
	{Key: "29x90", Name: "DK-11201 · 29 × 90 mm die-cut labels", WidthMM: 90, HeightMM: 29, PrintW: 991, PrintH: 306,
		Media: ql.Media{Type: ql.MediaDieCut, Width: 29, Length: 90, Dots: 306, RightMargin: 6}, Halvable: true},
	{Key: "62x29", Name: "DK-11209 · 62 × 29 mm die-cut labels", WidthMM: 62, HeightMM: 29, PrintW: 696, PrintH: 271,
		Media: ql.Media{Type: ql.MediaDieCut, Width: 62, Length: 29, Dots: 696, RightMargin: 12}, Across: true},
	// 62 mm continuous: a large label (62 × 100 mm) with a big QR code and ID,
	// e.g. for boxes. The tape width is the label's height.
	{Key: "62", Name: "DK-22205 · 62 mm continuous", WidthMM: 100, HeightMM: 62, PrintW: 1110, PrintH: 696,
		Media: ql.Media{Type: ql.MediaContinuous, Width: 62, Dots: 696, RightMargin: 12, FeedMargin: 35}},
	{Key: "62red", Name: "DK-22251 · 62 mm continuous, black/red", WidthMM: 100, HeightMM: 62, PrintW: 1110, PrintH: 696,
		Media: ql.Media{Type: ql.MediaContinuous, Width: 62, Dots: 696, RightMargin: 12, FeedMargin: 35}, TwoColor: true},
	{Key: "29", Name: "29 mm continuous tape (DK-22210)", WidthMM: 50, HeightMM: 29, PrintW: 520, PrintH: 306,
		Media: ql.Media{Type: ql.MediaContinuous, Width: 29, Dots: 306, RightMargin: 6, FeedMargin: 35}},
	{Key: "12", Name: "12 mm continuous tape (DK-22214)", WidthMM: 30, HeightMM: 12, PrintW: 283, PrintH: 106, Compact: true,
		Media: ql.Media{Type: ql.MediaContinuous, Width: 12, Dots: 106, RightMargin: 29, FeedMargin: 35}},
})

// SizeForMedia finds the label size for the roll a printer reports.
func SizeForMedia(mediaType byte, width, length int, twoColor bool) (Size, bool) {
	for _, s := range Sizes {
		if s.Media.Type == mediaType && s.Media.Width == width && s.TwoColor == twoColor &&
			(mediaType != ql.MediaDieCut || s.Media.Length == length) {
			return s, true
		}
	}
	return Size{}, false
}

func dotsToMM(d int) float64 { return float64(d) / DPI * 25.4 }

func withPrintMM(sizes []Size) []Size {
	for i := range sizes {
		sizes[i].PrintWidthMM = dotsToMM(sizes[i].PrintW)
		sizes[i].PrintHeightMM = dotsToMM(sizes[i].PrintH)
	}
	return sizes
}

const DefaultSize = "29x90"

func SizeByKey(k string) (Size, bool) {
	for _, s := range Sizes {
		if s.Key == k {
			return s, true
		}
	}
	return Size{}, false
}

func mm(v float64) int { return int(v/25.4*DPI + 0.5) }

// QRText is what goes into the QR code. Upper case lets the QR code use
// the denser alphanumeric mode (URLs are case-insensitive up to the path,
// and the server accepts /I/ as well as /i/).
func QRText(baseURL string, id int64) string {
	return strings.ToUpper(strings.TrimRight(baseURL, "/")) + fmt.Sprintf("/I/%d", id)
}

var (
	fontsOnce        sync.Once
	boldFont, medium *opentype.Font
)

func loadFonts() {
	var err error
	if boldFont, err = opentype.Parse(gobold.TTF); err != nil {
		panic(err)
	}
	if medium, err = opentype.Parse(gomedium.TTF); err != nil {
		panic(err)
	}
	loadCJK()
}

func face(f *opentype.Font, px float64) font.Face {
	fc, err := opentype.NewFace(f, &opentype.FaceOptions{Size: px, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	return fc
}

// Planes is a rendered label: black, and (on two-colour tape) red; nil
// Red for single-colour labels.
type Planes = ql.Page

// Render draws a label in black only (red parts, if any, merged in).
func Render(sz Size, qrText string, id int64, name string) (*image.Gray, error) {
	p, err := RenderPlanes(sz, qrText, id, name)
	if err != nil {
		return nil, err
	}
	if p.Red != nil {
		for i, v := range p.Red.Pix {
			if v < p.Black.Pix[i] {
				p.Black.Pix[i] = v
			}
		}
	}
	return p.Black, nil
}

// Half returns the size for printing on one half of the label only (if the
// size allows it): the image still covers the whole printable area, so it
// prints on the same roll, but the label is laid out in one half, with
// small marks where to cut.
func (sz Size) Half() Size {
	if sz.Halvable {
		sz.half = true
	}
	return sz
}

// renderHalf lays out a label in the first half of sz.
func renderHalf(sz Size, qrText string, id int64, name string) (Planes, error) {
	physW := mm(sz.WidthMM)
	border := (physW - sz.PrintW) / 2 // the unprintable border at each end
	cut := physW/2 - border           // the middle, in printable coordinates
	hs := sz
	hs.half = false
	hs.PrintW = cut - border // the same blank border on both sides of the half
	part, err := render(hs, qrText, id, name, true)
	if err != nil {
		return Planes{}, err
	}
	p := Planes{Black: blank(sz.PrintW, sz.PrintH)}
	draw.Draw(p.Black, part.Black.Bounds(), part.Black, image.Point{}, draw.Src)
	if part.Red != nil {
		p.Red = blank(sz.PrintW, sz.PrintH)
		draw.Draw(p.Red, part.Red.Bounds(), part.Red, image.Point{}, draw.Src)
	}
	// Cut marks at the edges.
	tick := mm(1.5)
	for _, r := range []image.Rectangle{image.Rect(cut-1, 0, cut+1, tick), image.Rect(cut-1, sz.PrintH-tick, cut+1, sz.PrintH)} {
		draw.Draw(p.Black, r, image.Black, image.Point{}, draw.Src)
	}
	return p, nil
}

func blank(w, h int) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	return img
}

// RenderPlanes draws a label covering the printable area (the printer's
// own margins are blank anyway). On two-colour tape the ID is red; the QR
// code always stays black, since scanners read red on white poorly.
func RenderPlanes(sz Size, qrText string, id int64, name string) (Planes, error) {
	if sz.half {
		return renderHalf(sz, qrText, id, name)
	}
	return render(sz, qrText, id, name, false)
}

// render lays out a label in sz's printable area. Narrow labels (about as
// wide as tall) get a smaller QR code, leaving room for the text.
func render(sz Size, qrText string, id int64, name string, narrow bool) (Planes, error) {
	fontsOnce.Do(loadFonts)
	w, h := sz.PrintW, sz.PrintH
	p := Planes{Black: blank(w, h)}
	accent := p.Black
	if sz.TwoColor {
		p.Red = blank(w, h)
		accent = p.Red
	}
	img := p.Black

	margin := mm(0.6)
	code, err := qr.Encode(qrText, qr.M)
	if err != nil {
		return Planes{}, err
	}
	// QR code: as big as the label height allows, with a 2 module quiet
	// zone; on tall labels at most ~45% of the width, leaving room for text.
	qrSide := h - 2*margin
	if (h > mm(40) || narrow) && qrSide > w*45/100 {
		qrSide = w * 45 / 100
	}
	modules := code.Size + 4
	scale := qrSide / modules
	qrSide = scale * modules
	gap := max(mm(1.5), h/25)
	quiet := 2 * scale        // the QR code's blank border, on each side
	visQR := qrSide - 2*quiet // the visible part of the QR code

	// Measure the text first, then centre QR code + text as one block.
	tw := w - 2*margin - visQR - gap
	idText := fmt.Sprintf("%d", id)
	idPx := float64(h) * 0.42 // ID: as large as fits the width and ~45% of the height
	if sz.Compact {
		idPx = float64(h) * 0.62
	}
	idFace := fitFace(boldFont, idText, idPx, tw)
	idAsc, idDesc := idFace.Metrics().Ascent.Ceil(), idFace.Metrics().Descent.Ceil()
	blockW := font.MeasureString(idFace, idText).Ceil()
	blockH := idAsc + idDesc

	// Name: wrapped below the ID, shrinking until it fits.
	var nameFace font.Face
	var lines []string
	spacing := mm(1)
	if !sz.Compact && strings.TrimSpace(name) != "" {
		avail := h - 2*margin - blockH - spacing
		for px := float64(h) * 0.16; px >= float64(h)*0.08; px *= 0.92 {
			f := nameFontFace(px)
			maxLines := avail / f.Metrics().Height.Ceil()
			if maxLines < 1 {
				continue
			}
			l, ok := wrap(f, name, tw, maxLines)
			if !ok && px*0.92 >= float64(h)*0.08 {
				continue
			}
			nameFace, lines = f, l
			break
		}
	}
	if nameFace != nil {
		for _, l := range lines {
			blockW = max(blockW, font.MeasureString(nameFace, l).Ceil())
		}
		blockH += spacing + len(lines)*nameFace.Metrics().Height.Ceil() - nameFace.Metrics().Descent.Ceil() + nameFace.Metrics().Descent.Ceil()
	}

	// Centre what's visible; the quiet zone may extend into the margin
	// (the printer's unprintable border is blank paper too).
	qx := max(0, (w-(visQR+gap+blockW))/2-quiet)
	qy := (h - qrSide) / 2
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				r := image.Rect(qx+(x+2)*scale, qy+(y+2)*scale, qx+(x+3)*scale, qy+(y+3)*scale)
				draw.Draw(img, r, image.Black, image.Point{}, draw.Src)
			}
		}
	}
	tx := qx + quiet + visQR + gap
	ty := max(margin, (h-blockH)/2)
	base := ty + idAsc
	drawText(accent, idFace, tx, base, idText)
	if nameFace != nil {
		y := base + idDesc + spacing + nameFace.Metrics().Ascent.Ceil()
		for _, l := range lines {
			drawText(img, nameFace, tx, y, l)
			y += nameFace.Metrics().Height.Ceil()
		}
	}
	return p, nil
}

// Composite turns planes into one image (red shown in red) for previews,
// PDFs and sending to the print helper. Threshold the planes first.
func Composite(p Planes) image.Image {
	pal := color.Palette{color.White, color.Black, color.RGBA{0xE0, 0x1B, 0x24, 0xFF}}
	b := p.Black.Bounds()
	out := image.NewPaletted(b, pal)
	for i := range p.Black.Pix {
		switch {
		case p.Black.Pix[i] < 128:
			out.Pix[i] = 1
		case p.Red != nil && p.Red.Pix[i] < 128:
			out.Pix[i] = 2
		}
	}
	return out
}

// SplitComposite is the inverse of Composite: it separates an image into
// black and (if any red is present, or twoColor is set) red planes.
func SplitComposite(img image.Image, twoColor bool) Planes {
	b := img.Bounds()
	p := Planes{Black: image.NewGray(b)}
	if twoColor {
		p.Red = image.NewGray(b)
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bb, _ := img.At(x, y).RGBA()
			red := r > 0x8000 && g < 0x8000 && bb < 0x8000
			dark := (r+g+bb)/3 < 0x8000
			bv, rv := uint8(255), uint8(255)
			if red && p.Red != nil {
				rv = 0
			} else if dark || red {
				bv = 0
			}
			p.Black.SetGray(x, y, color.Gray{bv})
			if p.Red != nil {
				p.Red.SetGray(x, y, color.Gray{rv})
			}
		}
	}
	return p
}

func fitFace(f *opentype.Font, text string, px float64, width int) font.Face {
	for {
		fc := face(f, px)
		if font.MeasureString(fc, text).Ceil() <= width || px < 8 {
			return fc
		}
		px *= 0.95
	}
}

// wrap breaks text into at most maxLines lines; ok is false if it had to
// truncate. Lines break at spaces and between CJK characters.
func wrap(f font.Face, text string, width, maxLines int) ([]string, bool) {
	segs := segments(text)
	fits := func(s string) bool { return font.MeasureString(f, s).Ceil() <= width }
	var lines []string
	cur := ""
	for i := 0; i < len(segs); i++ {
		sg := segs[i]
		try := sg.text
		if cur != "" {
			if sg.spaceBefore {
				try = cur + " " + sg.text
			} else {
				try = cur + sg.text
			}
		}
		if fits(try) {
			cur = try
			continue
		}
		if cur == "" {
			// a single word too long for a line: hard-break it
			head, rest := hardBreak(f, sg.text, width)
			lines = append(lines, head)
			if rest != "" {
				segs[i] = segment{text: rest}
				i--
			}
		} else {
			lines = append(lines, cur)
			cur = ""
			i--
		}
		if len(lines) == maxLines {
			return ellipsize(f, lines, width), false
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	if len(lines) > maxLines {
		return ellipsize(f, lines[:maxLines], width), false
	}
	return lines, true
}

func ellipsize(f font.Face, lines []string, width int) []string {
	last := lines[len(lines)-1]
	for len(last) > 0 && font.MeasureString(f, last+"…").Ceil() > width {
		_, n := lastRune(last)
		last = last[:len(last)-n]
	}
	lines[len(lines)-1] = strings.TrimRight(last, " ") + "…"
	return lines
}

func lastRune(s string) (rune, int) {
	r := []rune(s)
	return r[len(r)-1], len(string(r[len(r)-1]))
}

func drawText(img *image.Gray, f font.Face, x, y int, s string) {
	d := &font.Drawer{Dst: img, Src: image.NewUniform(color.Black), Face: f, Dot: fixed.P(x, y)}
	d.DrawString(s)
}

// Threshold turns antialiased text into pure black and white, which is
// what a thermal printer will do anyway; this way the preview is honest.
func Threshold(img *image.Gray) {
	for i, v := range img.Pix {
		if v < 140 {
			img.Pix[i] = 0
		} else {
			img.Pix[i] = 255
		}
	}
}

// ThresholdPlanes thresholds both planes.
func ThresholdPlanes(p Planes) {
	Threshold(p.Black)
	if p.Red != nil {
		Threshold(p.Red)
	}
}

func PNG(img image.Image) ([]byte, error) {
	var b bytes.Buffer
	err := png.Encode(&b, img)
	return b.Bytes(), err
}

// PDF wraps the label image into a one-page PDF of the exact label size.
func PDF(img *image.Gray, sz Size) []byte {
	var raw bytes.Buffer
	zw := zlib.NewWriter(&raw)
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		zw.Write(img.Pix[(y-b.Min.Y)*img.Stride : (y-b.Min.Y)*img.Stride+b.Dx()])
	}
	zw.Close()

	// The page is the whole label; the image sits centred in the printable area.
	pt := func(mm float64) float64 { return mm / 25.4 * 72 }
	wpt, hpt := pt(sz.WidthMM), pt(sz.HeightMM)
	iw, ih := pt(sz.PrintWidthMM), pt(sz.PrintHeightMM)
	content := fmt.Sprintf("q %.3f 0 0 %.3f %.3f %.3f cm /Im0 Do Q", iw, ih, (wpt-iw)/2, (hpt-ih)/2)

	var out bytes.Buffer
	var offsets []int
	obj := func(s string) {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", len(offsets), s)
	}
	out.WriteString("%PDF-1.4\n")
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj("<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.3f %.3f] /Resources << /XObject << /Im0 4 0 R >> >> /Contents 5 0 R >>", wpt, hpt))
	obj(fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 8 /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream",
		b.Dx(), b.Dy(), raw.Len(), raw.String()))
	obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content))
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return out.Bytes()
}
