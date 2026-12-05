package store

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func mk(t *testing.T, s *Store, kind, name string, parent *int64) *Item {
	t.Helper()
	it, err := s.Create(context.Background(), "test", NewItem{Kind: kind, ParentID: parent, Fields: map[string]any{"name": name}})
	if err != nil {
		t.Fatal(err)
	}
	return it
}

func p(i int64) *int64 { return &i }

func TestIDsSequentialNeverReused(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a := mk(t, s, KindItem, "a", nil)
	if a.ID != 11000 {
		t.Fatalf("first item id = %d", a.ID)
	}
	if err := s.Delete(ctx, "test", a.ID, DeleteOnly); err != nil {
		t.Fatal(err)
	}
	b := mk(t, s, KindItem, "b", nil)
	if b.ID != 11001 {
		t.Fatalf("second item id = %d", b.ID)
	}
}

func TestContainerIDRange(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	c1 := mk(t, s, KindContainer, "Room", nil)
	i1 := mk(t, s, KindItem, "Thing", &c1.ID)
	c2 := mk(t, s, KindContainer, "Box", &c1.ID)
	if c1.ID != 10000 || c2.ID != 10001 || i1.ID != 11000 {
		t.Fatalf("ids: containers %d %d, item %d", c1.ID, c2.ID, i1.ID)
	}
	// Changing the kind keeps the ID.
	k := KindContainer
	it, err := s.Update(ctx, "t", i1.ID, Patch{Kind: &k})
	if err != nil || it.ID != 11000 {
		t.Fatalf("kind change: %v %d", err, it.ID)
	}
	// Once the container range is used up, containers continue in the item range.
	if _, err := s.db.Exec("UPDATE meta SET value = '10999' WHERE key = 'next_container_id'"); err != nil {
		t.Fatal(err)
	}
	last := mk(t, s, KindContainer, "Last", nil)
	over := mk(t, s, KindContainer, "Overflow", nil)
	next := mk(t, s, KindItem, "Next", nil)
	if last.ID != 10999 || over.ID != 11001 || next.ID != 11002 {
		t.Fatalf("overflow: %d %d %d", last.ID, over.ID, next.ID)
	}
}

func TestMissingCounterRepairs(t *testing.T) {
	s := newStore(t)
	mk(t, s, KindContainer, "a", nil)
	mk(t, s, KindItem, "b", nil)
	if _, err := s.db.Exec("DELETE FROM meta"); err != nil {
		t.Fatal(err)
	}
	c := mk(t, s, KindContainer, "c", nil)
	i := mk(t, s, KindItem, "d", nil)
	if c.ID != 10001 || i.ID != 11001 {
		t.Fatalf("after repair: container %d, item %d", c.ID, i.ID)
	}
}

func TestCreateValidation(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if _, err := s.Create(ctx, "t", NewItem{Fields: map[string]any{"name": "  "}}); !IsInvalid(err) {
		t.Fatalf("empty name: %v", err)
	}
	if _, err := s.Create(ctx, "t", NewItem{Fields: map[string]any{"name": "x", "bogus": "y"}}); !IsInvalid(err) {
		t.Fatalf("unknown field: %v", err)
	}
	item := mk(t, s, KindItem, "thing", nil)
	if _, err := s.Create(ctx, "t", NewItem{ParentID: &item.ID, Fields: map[string]any{"name": "x"}}); !IsInvalid(err) {
		t.Fatalf("parent not a container: %v", err)
	}
	it, err := s.Create(ctx, "t", NewItem{Fields: map[string]any{"name": "  lots   of\tspace ", "notes": "a\r\nb\n"}})
	if err != nil {
		t.Fatal(err)
	}
	if it.Name() != "lots of space" || it.Fields["notes"] != "a\nb" {
		t.Fatalf("normalisation: %#v", it.Fields)
	}
}

func TestMoveAndCycles(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	garage := mk(t, s, KindContainer, "Garage", nil)
	shelf := mk(t, s, KindContainer, "Shelf", &garage.ID)
	box := mk(t, s, KindContainer, "Box", &shelf.ID)
	drill := mk(t, s, KindItem, "Drill", &box.ID)

	if drill.PathString() != "Garage › Shelf › Box" {
		t.Fatalf("path = %q", drill.PathString())
	}
	if _, _, err := s.Move(ctx, "t", garage.ID, &box.ID); !IsInvalid(err) {
		t.Fatalf("cycle allowed: %v", err)
	}
	if _, _, err := s.Move(ctx, "t", box.ID, &box.ID); !IsInvalid(err) {
		t.Fatalf("self allowed: %v", err)
	}
	it, prev, err := s.Move(ctx, "t", drill.ID, &garage.ID)
	if err != nil {
		t.Fatal(err)
	}
	if *prev != box.ID || it.PathString() != "Garage" {
		t.Fatalf("move: prev=%v path=%q", prev, it.PathString())
	}
	// Moving to the same place is a no-op.
	it2, _, err := s.Move(ctx, "t", drill.ID, &garage.ID)
	if err != nil || it2.Rev != it.Rev {
		t.Fatalf("noop move bumped rev: %v %d %d", err, it2.Rev, it.Rev)
	}
	h, _ := s.History(ctx, drill.ID)
	if len(h) != 2 || h[0].Op != "move" || h[0].Changes.Parent.Old.(float64) != float64(box.ID) {
		t.Fatalf("history: %+v", h)
	}
}

func TestUpdateHistory(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	it := mk(t, s, KindItem, "Cable", nil)
	it, err := s.Update(ctx, "u", it.ID, Patch{Fields: map[string]any{"name": "HDMI cable", "notes": "2m"}})
	if err != nil {
		t.Fatal(err)
	}
	if it.Rev != 2 {
		t.Fatalf("rev %d", it.Rev)
	}
	// unchanged update does nothing
	it, _ = s.Update(ctx, "u", it.ID, Patch{Fields: map[string]any{"name": "HDMI cable"}})
	if it.Rev != 2 {
		t.Fatalf("noop rev %d", it.Rev)
	}
	it, _ = s.Update(ctx, "u", it.ID, Patch{Fields: map[string]any{"notes": ""}})
	if _, ok := it.Fields["notes"]; ok {
		t.Fatal("notes not cleared")
	}
	if _, err := s.Update(ctx, "u", it.ID, Patch{Fields: map[string]any{"name": "x"}, ExpectRev: 1}); err != ErrConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
	h, _ := s.History(ctx, it.ID)
	if len(h) != 3 {
		t.Fatalf("history len %d", len(h))
	}
	c := h[1].Changes.Fields["name"]
	if c.Old != "Cable" || c.New != "HDMI cable" || h[1].Actor != "u" {
		t.Fatalf("change %+v", h[1])
	}
	if h[0].Changes.Fields["notes"].Old != "2m" || h[0].Changes.Fields["notes"].New != nil {
		t.Fatalf("clear change %+v", h[0].Changes)
	}
}

func TestIconField(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	for in, want := range map[string]string{
		"🔧":       "text:🔧",
		"台所":      "text:台所",
		"👩‍🔧":     "text:👩‍🔧",
		"🇯🇵":      "text:🇯🇵",
		" 📚 ":     "text:📚",
		"text:🍳":  "text:🍳",
		"text: 🍳": "text:🍳",
	} {
		it, err := s.Create(ctx, "t", NewItem{Fields: map[string]any{"name": "x", "icon": in}})
		if err != nil {
			t.Errorf("icon %q: %v", in, err)
			continue
		}
		if it.Fields["icon"] != want {
			t.Errorf("icon %q stored as %q, want %q", in, it.Fields["icon"], want)
		}
	}
	for _, bad := range []string{"a b", "this is far too long for an icon", "photo:0123abcd", "set:tabler/box"} {
		if _, err := s.Create(ctx, "t", NewItem{Fields: map[string]any{"name": "x", "icon": bad}}); !IsInvalid(err) {
			t.Errorf("icon %q accepted: %v", bad, err)
		}
	}
	// "text:" alone clears the icon.
	it, _ := s.Create(ctx, "t", NewItem{Fields: map[string]any{"name": "x", "icon": "🔧"}})
	it, _ = s.Update(ctx, "t", it.ID, Patch{Fields: map[string]any{"icon": "text:"}})
	if _, ok := it.Fields["icon"]; ok {
		t.Errorf("icon not cleared: %v", it.Fields["icon"])
	}
}

func TestKindChange(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	c := mk(t, s, KindContainer, "Bag", nil)
	mk(t, s, KindItem, "Wallet", &c.ID)
	item := KindItem
	if _, err := s.Update(ctx, "t", c.ID, Patch{Kind: &item}); !IsInvalid(err) {
		t.Fatalf("non-empty container became item: %v", err)
	}
}

func TestDeleteRestore(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	room := mk(t, s, KindContainer, "Room", nil)
	box := mk(t, s, KindContainer, "Box", &room.ID)
	a := mk(t, s, KindItem, "Apple", &box.ID)

	if err := s.Delete(ctx, "t", box.ID, DeleteOnly); !IsInvalid(err) {
		t.Fatalf("deleted non-empty: %v", err)
	}
	if err := s.Delete(ctx, "t", box.ID, DeleteRecursive); err != nil {
		t.Fatal(err)
	}
	if res, _ := s.Search(ctx, "apple", SearchOpts{}); len(res) != 0 {
		t.Fatal("deleted item still searchable")
	}
	got, _ := s.Get(ctx, a.ID)
	if got.DeletedAt == nil {
		t.Fatal("child not deleted")
	}
	if _, err := s.Restore(ctx, "t", box.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Get(ctx, a.ID)
	if got.DeletedAt != nil || got.PathString() != "Room › Box" {
		t.Fatalf("child not restored: %+v", got)
	}

	// move_up
	if err := s.Delete(ctx, "t", box.ID, DeleteMoveUp); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Get(ctx, a.ID)
	if got.DeletedAt != nil || got.PathString() != "Room" {
		t.Fatalf("move_up: %+v", got)
	}
	// restoring an item whose container is gone leaves it without location
	if err := s.Delete(ctx, "t", a.ID, DeleteOnly); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, "t", room.ID, DeleteOnly); err != nil {
		t.Fatal(err)
	}
	got, err := s.Restore(ctx, "t", a.ID)
	if err != nil || got.ParentID != nil {
		t.Fatalf("restore orphan: %v %+v", err, got)
	}
}

func TestSearch(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	shelf := mk(t, s, KindContainer, "Workbench shelf", nil)
	mk(t, s, KindItem, "Soldering iron", &shelf.ID)
	s.Create(ctx, "t", NewItem{Fields: map[string]any{"name": "Solder wire", "description": "lead-free, 0.8mm"}})
	s.Create(ctx, "t", NewItem{Fields: map[string]any{"name": "Multimeter", "notes": "needs a new solder tip?"}})
	s.Create(ctx, "t", NewItem{Fields: map[string]any{"name": "Crème brûlée torch"}})
	s.Create(ctx, "t", NewItem{Fields: map[string]any{"name": "AA batteries"}, Barcodes: []Barcode{{Code: "5000394023376"}}})

	names := func(q string, opts SearchOpts) []string {
		res, err := s.Search(ctx, q, opts)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range res {
			out = append(out, r.Name())
		}
		return out
	}
	got := names("solder", SearchOpts{})
	if len(got) != 3 || got[2] != "Multimeter" {
		t.Fatalf("solder: %v", got)
	}
	if got := names("SOLD iron", SearchOpts{}); len(got) != 1 || got[0] != "Soldering iron" {
		t.Fatalf("multi-term: %v", got)
	}
	if got := names("creme", SearchOpts{}); len(got) != 1 {
		t.Fatalf("diacritics: %v", got)
	}
	if got := names("aa", SearchOpts{}); len(got) != 1 {
		t.Fatalf("short term: %v", got)
	}
	if got := names("10000", SearchOpts{}); len(got) != 1 || got[0] != "Workbench shelf" {
		t.Fatalf("id: %v", got)
	}
	if got := names("5000394023376", SearchOpts{}); len(got) != 1 || got[0] != "AA batteries" {
		t.Fatalf("barcode: %v", got)
	}
	if got := names("shelf", SearchOpts{Kind: KindItem}); len(got) != 0 {
		t.Fatalf("kind filter: %v", got)
	}
	res, _ := s.Search(ctx, "iron", SearchOpts{})
	if res[0].PathString() != "Workbench shelf" {
		t.Fatalf("search result path: %q", res[0].PathString())
	}
}

func TestBarcodes(t *testing.T) {
	cases := map[string]string{
		"0-306-40615-2":  "9780306406157",
		"036000291452":   "0036000291452",
		" 9780306406157": "9780306406157",
		"ABC-123":        "ABC-123",
	}
	for in, want := range cases {
		if got := NormalizeBarcode(in); got != want {
			t.Errorf("NormalizeBarcode(%q) = %q, want %q", in, got, want)
		}
	}
	if !IsISBN("9780306406157") || IsISBN("5000394023376") {
		t.Error("IsISBN")
	}

	s := newStore(t)
	ctx := context.Background()
	a, _ := s.Create(ctx, "t", NewItem{Fields: map[string]any{"name": "Book 1"}, Barcodes: []Barcode{{Code: "0306406152"}}})
	s.Create(ctx, "t", NewItem{Fields: map[string]any{"name": "Book 2"}, Barcodes: []Barcode{{Code: "9780306406157"}}})
	found, _ := s.FindByBarcode(ctx, "978-0-306-40615-7")
	if len(found) != 2 {
		t.Fatalf("found %d", len(found))
	}
	bcs := []Barcode{}
	it, _ := s.Update(ctx, "t", a.ID, Patch{Barcodes: &bcs})
	if len(it.Barcodes) != 0 {
		t.Fatal("barcodes not cleared")
	}
	h, _ := s.History(ctx, a.ID)
	if h[0].Changes.Barcodes == nil {
		t.Fatal("barcode change not in history")
	}
}

func TestPhotos(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	it := mk(t, s, KindItem, "Lamp", nil)
	img := image.NewRGBA(image.Rect(0, 0, 3000, 1000))
	for x := 0; x < 3000; x++ {
		img.Set(x, 500, color.RGBA{255, 0, 0, 255})
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	ph, err := s.AddPhoto(ctx, "t", it.ID, bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if ph.Width != 2048 || ph.Height != 682 {
		t.Fatalf("size %dx%d", ph.Width, ph.Height)
	}
	ph2, _ := s.AddPhoto(ctx, "t", it.ID, bytes.NewReader(buf.Bytes()))
	if err := s.ReorderPhotos(ctx, "t", it.ID, []string{ph2.ID, ph.ID}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(ctx, it.ID)
	if len(got.Photos) != 2 || got.Photos[0].ID != ph2.ID {
		t.Fatalf("photos %+v", got.Photos)
	}
	if err := s.DeletePhoto(ctx, "t", ph.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddPhoto(ctx, "t", it.ID, bytes.NewReader([]byte("nope"))); !IsInvalid(err) {
		t.Fatalf("bad image: %v", err)
	}
}

func TestReopenKeepsData(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.Create(context.Background(), "t", NewItem{Fields: map[string]any{"name": "x"}})
	s.Close()
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if it, err := s.Get(context.Background(), 11000); err != nil || it.Name() != "x" {
		t.Fatal(err)
	}
}

func TestQuantityField(t *testing.T) {
	f, _ := FieldByKey("quantity")
	for _, c := range []struct {
		in   any
		want any
		ok   bool
	}{
		{3.0, 3.0, true}, {"12", 12.0, true}, {" ", nil, true}, {nil, nil, true}, {0.0, 0.0, true},
		{2.5, nil, false}, {-1.0, nil, false}, {"lots", nil, false}, {true, nil, false},
	} {
		got, err := normalizeField(f, c.in)
		if (err == nil) != c.ok || got != c.want {
			t.Errorf("%#v: got %#v, %v", c.in, got, err)
		}
	}
}
