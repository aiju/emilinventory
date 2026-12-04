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
	"29x90": "b620574c2bab6d1cb1d899f1836776cdce8db322999a35ab3d666c1d59e1f1d7",
	"62x29": "e2c8514d8699152fe45f09208374a443b58817f20a64330d32436029a599adb1",
	"62":    "17d52bd4b1d568aaf54b63f565e80c25a72f4404be237a2858f921d8c6f44428",
	"62red": "a3e18f3946c2be451e6d9b63a50e1da129696f7f41f25348dd696a9e571083a7",
	"29":    "348764e328344078b314a19c3670e37583f4cc8e4372244e010868468409338e",
	"12":    "bae3a67dfd436d69ae8100510149087b3376d7aa51b595f6ade10d5c5be2fc01",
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
