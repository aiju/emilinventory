package label

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSegments(t *testing.T) {
	got := segments("Muji 収納ボックス (冬服)  big")
	want := []segment{{"Muji", false}, {"収", true}, {"納", false}, {"ボ", false}, {"ッ", false}, {"ク", false},
		{"ス", false}, {"(", true}, {"冬", false}, {"服", false}, {")", false}, {"big", true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("segments:\n got %+v\nwant %+v", got, want)
	}
}

// With a CJK font configured (EMILINV_LABEL_FONT_CJK), CJK names render and
// wrap; set LABEL_OUT to look at them.
func TestCJKNames(t *testing.T) {
	if !HasCJKFont() {
		t.Skip("no CJK font configured")
	}
	sz, _ := SizeByKey("29x90")
	for i, name := range []string{"冬服の収納ボックス", "我的工具箱：螺丝刀和钳子，还有一些备用零件", "Muji 収納 box (small)"} {
		img, err := Render(sz, QRText("https://inv.aiju.de", 10423), 10423, name)
		if err != nil {
			t.Fatal(err)
		}
		Threshold(img)
		if out := os.Getenv("LABEL_OUT"); out != "" {
			b, _ := PNG(img)
			os.WriteFile(filepath.Join(out, "cjk"+string(rune('1'+i))+".png"), b, 0o644)
		}
	}
}
