package label

import (
	"os"
	"testing"
)

func TestHalf(t *testing.T) {
	sz, _ := SizeByKey("29x90")
	for _, name := range []string{"M3 screws", "HDMI to USB-C adapter (Anker, 4K)", "Book \"海幸山幸 : 日本の神話 : Level 3\"", ""} {
		p, err := RenderPlanes(sz.Half(), QRText("https://inv.aiju.de", 11042), 11042, name)
		if err != nil {
			t.Fatal(err)
		}
		if b := p.Black.Bounds(); b.Dx() != sz.PrintW || b.Dy() != sz.PrintH {
			t.Fatalf("half label is %v, want the full printable area", b)
		}
		if dir := os.Getenv("LABEL_OUT"); dir != "" {
			ThresholdPlanes(p)
			b, _ := PNG(Composite(p))
			os.WriteFile(dir+"/half-"+string(rune('a'+len(name)%26))+".png", b, 0o644)
		}
	}
	if s, _ := SizeByKey("62"); s.Half().half {
		t.Error("62 mm labels shouldn't be halvable")
	}
}
