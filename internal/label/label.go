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
)

const DPI = 300

// Size is a label format. Width is along the tape (the long side for
// die-cut labels), height across it.
type Size struct {
	Key      string  `json:"key"`
	Name     string  `json:"name"`
	WidthMM  float64 `json:"width_mm"`  // the label (page) size
	HeightMM float64 `json:"height_mm"` //
	// The printer can't print to the edges; this is the printable area in
	// dots at 300 dpi (from Brother's QL raster specs), centred on the label.
	PrintW int `json:"-"`
	PrintH int `json:"-"`
	// Compact labels only show the QR code and the ID.
	Compact bool `json:"compact"`

	PrintWidthMM  float64 `json:"print_width_mm"`
	PrintHeightMM float64 `json:"print_height_mm"`
}

var Sizes = withPrintMM([]Size{
	{Key: "29x90", Name: "DK-11201 · 29 × 90 mm address labels", WidthMM: 90, HeightMM: 29, PrintW: 991, PrintH: 306},
	{Key: "62x29", Name: "62 mm continuous (DK-22205/22251), 29 mm long", WidthMM: 62, HeightMM: 29, PrintW: 696, PrintH: 307},
	{Key: "29x50", Name: "29 mm continuous (DK-22210), 50 mm long", WidthMM: 50, HeightMM: 29, PrintW: 555, PrintH: 306},
	{Key: "12x30", Name: "12 mm continuous (DK-22214), 30 mm long", WidthMM: 30, HeightMM: 12, PrintW: 319, PrintH: 106, Compact: true},
})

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
}

func face(f *opentype.Font, px float64) font.Face {
	fc, err := opentype.NewFace(f, &opentype.FaceOptions{Size: px, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	return fc
}

// Render draws a label. Text is black on white, 1 bit.
func Render(sz Size, qrText string, id int64, name string) (*image.Gray, error) {
	fontsOnce.Do(loadFonts)
	// The image covers the printable area only; the printer's own margins
	// are blank anyway.
	w, h := sz.PrintW, sz.PrintH
	img := image.NewGray(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)

	margin := mm(0.6)
	code, err := qr.Encode(qrText, qr.M)
	if err != nil {
		return nil, err
	}
	// QR code: as big as the label height allows, with a 2 module quiet zone.
	qrSide := h - 2*margin
	modules := code.Size + 4
	scale := qrSide / modules
	qrSide = scale * modules
	qx, qy := margin, (h-qrSide)/2
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				r := image.Rect(qx+(x+2)*scale, qy+(y+2)*scale, qx+(x+3)*scale, qy+(y+3)*scale)
				draw.Draw(img, r, image.Black, image.Point{}, draw.Src)
			}
		}
	}

	tx := qx + qrSide + margin/2
	tw := w - tx - margin
	idText := fmt.Sprintf("%d", id)

	// ID: as large as fits the width and ~45% of the height.
	idPx := float64(h) * 0.42
	if sz.Compact {
		idPx = float64(h) * 0.62
	}
	idFace := fitFace(boldFont, idText, idPx, tw)
	idMetrics := idFace.Metrics()
	if sz.Compact || strings.TrimSpace(name) == "" {
		base := (h + idMetrics.Ascent.Ceil() - idMetrics.Descent.Ceil()) / 2
		drawText(img, idFace, tx, base, idText)
		return img, nil
	}
	top := margin + mm(0.8)
	base := top + idMetrics.Ascent.Ceil()
	drawText(img, idFace, tx, base, idText)

	// Name: wrapped below, shrinking until it fits.
	avail := h - margin - (base + idMetrics.Descent.Ceil() + mm(1))
	for px := float64(h) * 0.16; px >= float64(h)*0.08; px *= 0.92 {
		f := face(medium, px)
		lh := f.Metrics().Height.Ceil()
		maxLines := avail / lh
		if maxLines < 1 {
			continue
		}
		lines, ok := wrap(f, name, tw, maxLines)
		if !ok && px*0.92 >= float64(h)*0.08 {
			continue
		}
		y := base + idMetrics.Descent.Ceil() + mm(1) + f.Metrics().Ascent.Ceil()
		for _, l := range lines {
			drawText(img, f, tx, y, l)
			y += lh
		}
		break
	}
	return img, nil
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

// wrap breaks text into at most maxLines lines; ok is false if it had to truncate.
func wrap(f font.Face, text string, width, maxLines int) ([]string, bool) {
	words := strings.Fields(text)
	var lines []string
	cur := ""
	for i := 0; i < len(words); i++ {
		w := words[i]
		try := w
		if cur != "" {
			try = cur + " " + w
		}
		if font.MeasureString(f, try).Ceil() <= width {
			cur = try
			continue
		}
		if cur == "" {
			// single word too long: hard-break it
			cut := len(w)
			for cut > 1 && font.MeasureString(f, w[:cut]).Ceil() > width {
				cut--
			}
			lines = append(lines, w[:cut])
			words[i] = w[cut:]
			i--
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
