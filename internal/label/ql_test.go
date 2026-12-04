package label

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/aiju/emilinventory/internal/ql"
)

// Print jobs for each roll must match what brother_ql generates for the
// same images (cut=True, model QL-810W). The expected hashes were produced
// with brother_ql 0.9.4; set QL_COMPARE_DIR to write the images and jobs
// out for comparing again.
var brotherQLJobs = map[string]string{
	"29x90": "77709a8257d891f2e0c880e98c2ff061f9273a4723ca399db856b939d9c8702f",
	"62x29": "83bbe584046a390ae8a5b14469e75300783071bc6760d7732b5dcf59cca9ae3c",
	"62":    "347cd1be58d469a572c50dddafd3c227670e312401972b559849566efc50bf17",
	"62red": "e88fcd8189d78156bfae56f21836c6c05441344c265efe6ed62258af9429a7e8",
	"29":    "f41e929e774f36ba74caa51eb9b282534e8c7e7e7a53f18dd1898b081fba9fc0",
	"12":    "4b22f0f562975a340edc8a4a4d9201f31bcd21adf3334edf3e4da8d90dbb5e08",
}

func TestPrintJobs(t *testing.T) {
	dir := os.Getenv("QL_COMPARE_DIR")
	for _, sz := range Sizes {
		planes, err := RenderPlanes(sz, QRText("https://inv.aiju.de", 10423), 10423, "Soldering iron (Hakko FX-888D)")
		if err != nil {
			t.Fatal(err)
		}
		ThresholdPlanes(planes)
		// Round-trip through the image sent to the print helper.
		planes = SplitComposite(Composite(planes), sz.TwoColor)
		job, err := ql.Job([]ql.Page{planes}, sz.Media, sz.Across)
		if err != nil {
			t.Fatalf("%s: %v", sz.Key, err)
		}
		sum := sha256.Sum256(job)
		got := hex.EncodeToString(sum[:])
		if dir != "" {
			b, _ := PNG(Composite(planes))
			os.WriteFile(filepath.Join(dir, sz.Key+".png"), b, 0o644)
			os.WriteFile(filepath.Join(dir, sz.Key+".go.bin"), job, 0o644)
		}
		if want, ok := brotherQLJobs[sz.Key]; !ok || want != got {
			t.Errorf("%s: job differs from brother_ql (%s != %s)", sz.Key, got, want)
		}
	}
}

func TestSizeForMedia(t *testing.T) {
	for _, c := range []struct {
		mtype    byte
		w, l     int
		twoColor bool
		wantKey  string
	}{
		{ql.MediaDieCut, 29, 90, false, "29x90"},
		{ql.MediaDieCut, 62, 29, false, "62x29"},
		{ql.MediaContinuous, 62, 0, false, "62"},
		{ql.MediaContinuous, 62, 0, true, "62red"},
		{ql.MediaContinuous, 29, 0, false, "29"},
	} {
		sz, ok := SizeForMedia(c.mtype, c.w, c.l, c.twoColor)
		if !ok || sz.Key != c.wantKey {
			t.Errorf("%#x %dx%d red=%v: got %q", c.mtype, c.w, c.l, c.twoColor, sz.Key)
		}
	}
}
