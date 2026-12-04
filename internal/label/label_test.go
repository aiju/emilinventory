package label

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRender(t *testing.T) {
	out := os.Getenv("LABEL_OUT")
	for _, sz := range Sizes {
		img, err := Render(sz, QRText("https://inv.aiju.de", 10423), 10423, "Soldering iron (Hakko FX-888D) with spare tips and brass sponge")
		if err != nil {
			t.Fatal(err)
		}
		Threshold(img)
		if img.Bounds().Dx() != sz.PrintW || img.Bounds().Dy() != sz.PrintH {
			t.Fatalf("%s: size %v", sz.Key, img.Bounds())
		}
		if sz.PrintWidthMM >= sz.WidthMM || sz.PrintHeightMM >= sz.HeightMM {
			t.Fatalf("%s: printable area not inside the label", sz.Key)
		}
		if out != "" {
			b, _ := PNG(img)
			os.WriteFile(filepath.Join(out, sz.Key+".png"), b, 0o644)
			os.WriteFile(filepath.Join(out, sz.Key+".pdf"), PDF(img, sz), 0o644)
		}
	}
}
