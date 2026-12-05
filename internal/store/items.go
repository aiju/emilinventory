package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

const (
	KindItem      = "item"
	KindContainer = "container"

	MinID = 10000
	MaxID = 99999

	// Containers get IDs from their own range so they end up with tidy
	// numbers (10012 rather than 14387). It's a convention, not a rule:
	// once the range is used up containers continue in the item range,
	// and changing a thing's kind keeps its ID.
	ContainerMinID = 10000
	ContainerMaxID = 10999
	ItemMinID      = 11000
)

type Barcode struct {
	Code   string `json:"code"`
	Format string `json:"format,omitempty"`
}

type Photo struct {
	ID     string `json:"id"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type PathEntry struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type Item struct {
	ID        int64          `json:"id"`
	Kind      string         `json:"kind"`
	ParentID  *int64         `json:"parent_id"`
	Fields    map[string]any `json:"fields"`
	Rev       int            `json:"rev"`
	CreatedAt int64          `json:"created_at"`
	UpdatedAt int64          `json:"updated_at"`
	DeletedAt *int64         `json:"deleted_at,omitempty"`

	// Filled in depending on the query.
	Path       []PathEntry `json:"path"`
	Photos     []Photo     `json:"photos"`
	Barcodes   []Barcode   `json:"barcodes,omitempty"`
	ChildCount int         `json:"child_count"`
}

func (it *Item) Name() string {
	s, _ := it.Fields["name"].(string)
	return s
}

// Quantity returns how many of the thing there are, if that's recorded.
func (it *Item) Quantity() (int, bool) {
	n, ok := it.Fields["quantity"].(float64)
	return int(n), ok
}

func (it *Item) IsContainer() bool { return it.Kind == KindContainer }

// PathString renders the location like "Garage › Shelf 2".
func (it *Item) PathString() string {
	var parts []string
	for _, p := range it.Path {
		parts = append(parts, p.Name)
	}
	return strings.Join(parts, " › ")
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

const itemCols = "id, kind, parent_id, data, rev, created_at, updated_at, deleted_at"

type scanner interface{ Scan(...any) error }

func scanItem(r scanner) (*Item, error) {
	var it Item
	var parent, deleted sql.NullInt64
	var data string
	if err := r.Scan(&it.ID, &it.Kind, &parent, &data, &it.Rev, &it.CreatedAt, &it.UpdatedAt, &deleted); err != nil {
		return nil, err
	}
	if parent.Valid {
		it.ParentID = &parent.Int64
	}
	if deleted.Valid {
		it.DeletedAt = &deleted.Int64
	}
	if err := json.Unmarshal([]byte(data), &it.Fields); err != nil {
		return nil, fmt.Errorf("item %d: bad data: %w", it.ID, err)
	}
	if it.Fields == nil {
		it.Fields = map[string]any{}
	}
	it.Path = []PathEntry{}
	it.Photos = []Photo{}
	return &it, nil
}

func getRow(ctx context.Context, q querier, id int64) (*Item, error) {
	it, err := scanItem(q.QueryRowContext(ctx, "SELECT "+itemCols+" FROM items WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return it, err
}

// Get returns an item with path, photos, barcodes and child count.
// Deleted items are returned too (check DeletedAt).
func (s *Store) Get(ctx context.Context, id int64) (*Item, error) {
	it, err := getRow(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	if err := s.fill(ctx, s.db, []*Item{it}, true); err != nil {
		return nil, err
	}
	return it, nil
}

// fill loads path, photos, child counts (and barcodes if requested).
func (s *Store) fill(ctx context.Context, q querier, items []*Item, barcodes bool) error {
	for _, it := range items {
		var err error
		if it.Path, err = pathOf(ctx, q, it.ParentID); err != nil {
			return err
		}
		if it.Photos, err = photosOf(ctx, q, it.ID); err != nil {
			return err
		}
		if barcodes {
			if it.Barcodes, err = barcodesOf(ctx, q, it.ID); err != nil {
				return err
			}
		}
		if it.IsContainer() {
			if err := q.QueryRowContext(ctx,
				"SELECT count(*) FROM items WHERE parent_id = ? AND deleted_at IS NULL", it.ID,
			).Scan(&it.ChildCount); err != nil {
				return err
			}
		}
	}
	return nil
}

// pathOf returns the ancestors of an item with the given parent, root first.
func pathOf(ctx context.Context, q querier, parent *int64) ([]PathEntry, error) {
	path := []PathEntry{}
	if parent == nil {
		return path, nil
	}
	rows, err := q.QueryContext(ctx, `
WITH RECURSIVE anc(id, parent_id, name, depth) AS (
	SELECT id, parent_id, json_extract(data, '$.name'), 0 FROM items WHERE id = ?
	UNION ALL
	SELECT i.id, i.parent_id, json_extract(i.data, '$.name'), anc.depth + 1
	FROM items i JOIN anc ON i.id = anc.parent_id
	WHERE anc.depth < 200
)
SELECT id, coalesce(name, '') FROM anc ORDER BY depth DESC`, *parent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p PathEntry
		if err := rows.Scan(&p.ID, &p.Name); err != nil {
			return nil, err
		}
		path = append(path, p)
	}
	return path, rows.Err()
}

func photosOf(ctx context.Context, q querier, id int64) ([]Photo, error) {
	rows, err := q.QueryContext(ctx, "SELECT id, width, height FROM photos WHERE item_id = ? ORDER BY position", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	photos := []Photo{}
	for rows.Next() {
		var p Photo
		if err := rows.Scan(&p.ID, &p.Width, &p.Height); err != nil {
			return nil, err
		}
		photos = append(photos, p)
	}
	return photos, rows.Err()
}

func barcodesOf(ctx context.Context, q querier, id int64) ([]Barcode, error) {
	rows, err := q.QueryContext(ctx, "SELECT code, format FROM barcodes WHERE item_id = ? ORDER BY code", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bcs := []Barcode{}
	for rows.Next() {
		var b Barcode
		if err := rows.Scan(&b.Code, &b.Format); err != nil {
			return nil, err
		}
		bcs = append(bcs, b)
	}
	return bcs, rows.Err()
}

// ---- history ----

type Change struct {
	Old any `json:"old"`
	New any `json:"new"`
}

type Changes struct {
	Fields   map[string]Change `json:"fields,omitempty"`
	Kind     *Change           `json:"kind,omitempty"`
	Parent   *Change           `json:"parent,omitempty"`
	Barcodes *Change           `json:"barcodes,omitempty"`
	// Photos are not versioned; we only record that something happened.
	Photo string `json:"photo,omitempty"`
}

func (c *Changes) empty() bool {
	return len(c.Fields) == 0 && c.Kind == nil && c.Parent == nil && c.Barcodes == nil && c.Photo == ""
}

type HistoryEntry struct {
	ID      int64   `json:"id"`
	ItemID  int64   `json:"item_id"`
	Rev     int     `json:"rev"`
	At      int64   `json:"at"`
	Actor   string  `json:"actor"`
	Op      string  `json:"op"`
	Changes Changes `json:"changes"`
}

func addHistory(ctx context.Context, tx querier, itemID int64, rev int, at int64, actor, op string, ch *Changes) error {
	b, err := json.Marshal(ch)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		"INSERT INTO history (item_id, rev, at, actor, op, changes) VALUES (?, ?, ?, ?, ?, ?)",
		itemID, rev, at, actor, op, string(b))
	return err
}

func (s *Store) History(ctx context.Context, itemID int64) ([]HistoryEntry, error) {
	return s.queryHistory(ctx, "WHERE item_id = ? ORDER BY id DESC", itemID)
}

// RecentHistory returns the latest changes across all items.
func (s *Store) RecentHistory(ctx context.Context, limit int) ([]HistoryEntry, error) {
	return s.queryHistory(ctx, "ORDER BY id DESC LIMIT ?", limit)
}

func (s *Store) queryHistory(ctx context.Context, where string, args ...any) ([]HistoryEntry, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, item_id, rev, at, actor, op, changes FROM history "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HistoryEntry{}
	for rows.Next() {
		var h HistoryEntry
		var ch string
		if err := rows.Scan(&h.ID, &h.ItemID, &h.Rev, &h.At, &h.Actor, &h.Op, &ch); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(ch), &h.Changes); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// ---- writes ----

type NewItem struct {
	Kind     string         `json:"kind"`
	ParentID *int64         `json:"parent_id"`
	Fields   map[string]any `json:"fields"`
	Barcodes []Barcode      `json:"barcodes"`
}

func validKind(k string) bool { return k == KindItem || k == KindContainer }

// normalizeFields validates a set of field values. With partial=false, every
// required field must be present.
func normalizeFields(in map[string]any, partial bool) (map[string]any, error) {
	out := map[string]any{}
	for k, v := range in {
		f, ok := FieldByKey(k)
		if !ok {
			return nil, invalidf("unknown field %q", k)
		}
		nv, err := normalizeField(f, v)
		if err != nil {
			return nil, err
		}
		out[k] = nv
		if nv == nil && f.Required {
			return nil, invalidf("%s is required", strings.ToLower(f.Label))
		}
	}
	if !partial {
		for _, f := range Fields {
			if f.Required && out[f.Key] == nil {
				return nil, invalidf("%s is required", strings.ToLower(f.Label))
			}
		}
	}
	return out, nil
}

func encodeData(fields map[string]any) (string, error) {
	clean := map[string]any{}
	for k, v := range fields {
		if v != nil {
			clean[k] = v
		}
	}
	b, err := json.Marshal(clean)
	return string(b), err
}

func normalizeBarcodes(in []Barcode) ([]Barcode, error) {
	seen := map[string]bool{}
	out := []Barcode{}
	for _, b := range in {
		code := NormalizeBarcode(b.Code)
		if code == "" {
			continue
		}
		if len(code) > 200 {
			return nil, invalidf("barcode too long")
		}
		if seen[code] {
			continue
		}
		seen[code] = true
		out = append(out, Barcode{Code: code, Format: b.Format})
	}
	slices.SortFunc(out, func(a, b Barcode) int { return strings.Compare(a.Code, b.Code) })
	return out, nil
}

func barcodeCodes(bs []Barcode) []string {
	out := []string{}
	for _, b := range bs {
		out = append(out, b.Code)
	}
	return out
}

// checkParent validates that parent can contain item id (0 for a new item).
func checkParent(ctx context.Context, q querier, id int64, parent *int64) error {
	if parent == nil {
		return nil
	}
	p, err := getRow(ctx, q, *parent)
	if errors.Is(err, ErrNotFound) {
		return invalidf("container %d does not exist", *parent)
	} else if err != nil {
		return err
	}
	if p.DeletedAt != nil {
		return invalidf("container %d is deleted", *parent)
	}
	if p.Kind != KindContainer {
		return invalidf("%d (%s) is not a container", p.ID, p.Name())
	}
	if id == 0 {
		return nil
	}
	if *parent == id {
		return invalidf("can't put something inside itself")
	}
	path, err := pathOf(ctx, q, parent)
	if err != nil {
		return err
	}
	for _, e := range path {
		if e.ID == id {
			return invalidf("can't put a container inside something it contains")
		}
	}
	return nil
}

// allocID hands out the next unused ID for a new thing of the given kind.
func allocID(ctx context.Context, tx querier, kind string) (int64, error) {
	if kind == KindContainer {
		id, err := nextFromCounter(ctx, tx, "next_container_id")
		if err != nil {
			return 0, err
		}
		if id <= ContainerMaxID {
			return id, bumpCounter(ctx, tx, "next_container_id", id+1)
		}
		// Container range used up: fall through to the item range.
	}
	id, err := nextFromCounter(ctx, tx, "next_item_id")
	if err != nil {
		return 0, err
	}
	if id > MaxID {
		return 0, fmt.Errorf("out of item IDs")
	}
	return id, bumpCounter(ctx, tx, "next_item_id", id+1)
}

func nextFromCounter(ctx context.Context, tx querier, key string) (int64, error) {
	var v string
	err := tx.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = ?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		// Missing counter (an unusual database): continue after the
		// highest ID in use in that range, so no ID is ever reused.
		lo, hi := int64(ItemMinID), int64(MaxID)
		if key == "next_container_id" {
			lo, hi = ContainerMinID, ContainerMaxID
		}
		var next int64
		if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(id), ? - 1) + 1 FROM items WHERE id BETWEEN ? AND ?", lo, lo, hi).Scan(&next); err != nil {
			return 0, err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO meta (key, value) VALUES (?, ?)", key, strconv.FormatInt(next, 10))
		return next, err
	} else if err != nil {
		return 0, err
	}
	return strconv.ParseInt(v, 10, 64)
}

func bumpCounter(ctx context.Context, tx querier, key string, next int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE meta SET value = ? WHERE key = ?", strconv.FormatInt(next, 10), key)
	return err
}

func updateFTS(ctx context.Context, tx querier, id int64, fields map[string]any, live bool) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM items_fts WHERE rowid = ?", id); err != nil {
		return err
	}
	if !live {
		return nil
	}
	name := searchText(fields["name"])
	var body []string
	for _, f := range Fields {
		if f.Searchable && f.Key != "name" {
			if t := searchText(fields[f.Key]); t != "" {
				body = append(body, t)
			}
		}
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO items_fts (rowid, name, body) VALUES (?, ?, ?)",
		id, name, strings.Join(body, "\n"))
	return err
}

func setBarcodes(ctx context.Context, tx querier, id int64, bcs []Barcode) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM barcodes WHERE item_id = ?", id); err != nil {
		return err
	}
	for _, b := range bcs {
		if _, err := tx.ExecContext(ctx, "INSERT INTO barcodes (item_id, code, format) VALUES (?, ?, ?)",
			id, b.Code, b.Format); err != nil {
			return err
		}
	}
	return nil
}

func ptrVal(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func (s *Store) Create(ctx context.Context, actor string, in NewItem) (*Item, error) {
	if in.Kind == "" {
		in.Kind = KindItem
	}
	if !validKind(in.Kind) {
		return nil, invalidf("kind must be item or container")
	}
	fields, err := normalizeFields(in.Fields, false)
	if err != nil {
		return nil, err
	}
	bcs, err := normalizeBarcodes(in.Barcodes)
	if err != nil {
		return nil, err
	}
	data, err := encodeData(fields)
	if err != nil {
		return nil, err
	}
	var id int64
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if err := checkParent(ctx, tx, 0, in.ParentID); err != nil {
			return err
		}
		if id, err = allocID(ctx, tx, in.Kind); err != nil {
			return err
		}
		now := s.nowMs()
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO items (id, kind, parent_id, data, rev, created_at, updated_at) VALUES (?, ?, ?, ?, 1, ?, ?)",
			id, in.Kind, ptrVal(in.ParentID), data, now, now); err != nil {
			return err
		}
		if err := setBarcodes(ctx, tx, id, bcs); err != nil {
			return err
		}
		if err := updateFTS(ctx, tx, id, fields, true); err != nil {
			return err
		}
		ch := &Changes{Fields: map[string]Change{}, Kind: &Change{New: in.Kind}}
		for k, v := range fields {
			if v != nil {
				ch.Fields[k] = Change{New: v}
			}
		}
		if in.ParentID != nil {
			ch.Parent = &Change{New: *in.ParentID}
		}
		if len(bcs) > 0 {
			ch.Barcodes = &Change{Old: []string{}, New: barcodeCodes(bcs)}
		}
		return addHistory(ctx, tx, id, 1, now, actor, "create", ch)
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

type Patch struct {
	// Fields present in the map are set; null or "" clears.
	Fields   map[string]any `json:"fields,omitempty"`
	Kind     *string        `json:"kind,omitempty"`
	Barcodes *[]Barcode     `json:"barcodes,omitempty"`
	// If non-zero, the update fails unless the item is at this revision.
	ExpectRev int `json:"expect_rev,omitempty"`
}

var ErrConflict = errors.New("item was changed in the meantime")

func liveRow(ctx context.Context, q querier, id int64) (*Item, error) {
	it, err := getRow(ctx, q, id)
	if err != nil {
		return nil, err
	}
	if it.DeletedAt != nil {
		return nil, invalidf("item %d is deleted", id)
	}
	return it, nil
}

// bump increments the revision of an item and records the history entry.
func (s *Store) bump(ctx context.Context, tx querier, it *Item, actor, op string, ch *Changes) error {
	now := s.nowMs()
	it.Rev++
	if _, err := tx.ExecContext(ctx, "UPDATE items SET rev = ?, updated_at = ? WHERE id = ?", it.Rev, now, it.ID); err != nil {
		return err
	}
	return addHistory(ctx, tx, it.ID, it.Rev, now, actor, op, ch)
}

func (s *Store) Update(ctx context.Context, actor string, id int64, p Patch) (*Item, error) {
	newFields, err := normalizeFields(p.Fields, true)
	if err != nil {
		return nil, err
	}
	if p.Kind != nil && !validKind(*p.Kind) {
		return nil, invalidf("kind must be item or container")
	}
	var bcs []Barcode
	if p.Barcodes != nil {
		if bcs, err = normalizeBarcodes(*p.Barcodes); err != nil {
			return nil, err
		}
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		it, err := liveRow(ctx, tx, id)
		if err != nil {
			return err
		}
		if p.ExpectRev != 0 && p.ExpectRev != it.Rev {
			return ErrConflict
		}
		ch := &Changes{Fields: map[string]Change{}}
		merged := map[string]any{}
		for k, v := range it.Fields {
			merged[k] = v
		}
		for k, nv := range newFields {
			ov := it.Fields[k]
			if !reflect.DeepEqual(ov, nv) {
				ch.Fields[k] = Change{Old: ov, New: nv}
				merged[k] = nv
			}
		}
		if p.Kind != nil && *p.Kind != it.Kind {
			if *p.Kind == KindItem {
				var n int
				if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM items WHERE parent_id = ? AND deleted_at IS NULL", id).Scan(&n); err != nil {
					return err
				}
				if n > 0 {
					return invalidf("this container still has %d things in it", n)
				}
			}
			ch.Kind = &Change{Old: it.Kind, New: *p.Kind}
		}
		if p.Barcodes != nil {
			old, err := barcodesOf(ctx, tx, id)
			if err != nil {
				return err
			}
			if !slices.Equal(barcodeCodes(old), barcodeCodes(bcs)) {
				ch.Barcodes = &Change{Old: barcodeCodes(old), New: barcodeCodes(bcs)}
			}
			if err := setBarcodes(ctx, tx, id, bcs); err != nil {
				return err
			}
		}
		if ch.empty() {
			return nil
		}
		if len(ch.Fields) > 0 {
			data, err := encodeData(merged)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE items SET data = ? WHERE id = ?", data, id); err != nil {
				return err
			}
			if err := updateFTS(ctx, tx, id, merged, true); err != nil {
				return err
			}
		}
		if ch.Kind != nil {
			if _, err := tx.ExecContext(ctx, "UPDATE items SET kind = ? WHERE id = ?", *p.Kind, id); err != nil {
				return err
			}
		}
		return s.bump(ctx, tx, it, actor, "update", ch)
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// Move puts an item into a container (or nowhere, if parent is nil).
// It returns the updated item and its previous parent.
func (s *Store) Move(ctx context.Context, actor string, id int64, parent *int64) (*Item, *int64, error) {
	var prev *int64
	err := s.tx(ctx, func(tx *sql.Tx) error {
		it, err := liveRow(ctx, tx, id)
		if err != nil {
			return err
		}
		prev = it.ParentID
		return s.moveTx(ctx, tx, it, parent, actor)
	})
	if err != nil {
		return nil, nil, err
	}
	it, err := s.Get(ctx, id)
	return it, prev, err
}

func samePtr(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (s *Store) moveTx(ctx context.Context, tx querier, it *Item, parent *int64, actor string) error {
	if samePtr(it.ParentID, parent) {
		return nil
	}
	if err := checkParent(ctx, tx, it.ID, parent); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE items SET parent_id = ? WHERE id = ?", ptrVal(parent), it.ID); err != nil {
		return err
	}
	ch := &Changes{Parent: &Change{Old: ptrVal(it.ParentID), New: ptrVal(parent)}}
	return s.bump(ctx, tx, it, actor, "move", ch)
}

type DeleteMode string

const (
	// DeleteOnly fails if the container is not empty.
	DeleteOnly DeleteMode = ""
	// DeleteMoveUp moves the contents to the deleted container's parent.
	DeleteMoveUp DeleteMode = "move_up"
	// DeleteRecursive deletes the contents too.
	DeleteRecursive DeleteMode = "recursive"
)

func childIDs(ctx context.Context, q querier, id int64) ([]int64, error) {
	rows, err := q.QueryContext(ctx, "SELECT id FROM items WHERE parent_id = ? AND deleted_at IS NULL", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var c int64
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		ids = append(ids, c)
	}
	return ids, rows.Err()
}

// Delete moves an item to the trash. IDs are never reused.
func (s *Store) Delete(ctx context.Context, actor string, id int64, mode DeleteMode) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		it, err := liveRow(ctx, tx, id)
		if err != nil {
			return err
		}
		kids, err := childIDs(ctx, tx, id)
		if err != nil {
			return err
		}
		now := s.nowMs()
		if len(kids) > 0 {
			switch mode {
			case DeleteOnly:
				return invalidf("%s still has %d things in it", it.Name(), len(kids))
			case DeleteMoveUp:
				for _, k := range kids {
					child, err := getRow(ctx, tx, k)
					if err != nil {
						return err
					}
					if err := s.moveTx(ctx, tx, child, it.ParentID, actor); err != nil {
						return err
					}
				}
			case DeleteRecursive:
				if err := s.deleteTree(ctx, tx, kids, now, actor); err != nil {
					return err
				}
			default:
				return invalidf("unknown delete mode %q", mode)
			}
		}
		return s.deleteOne(ctx, tx, it, now, actor)
	})
}

func (s *Store) deleteTree(ctx context.Context, tx querier, ids []int64, now int64, actor string) error {
	for _, id := range ids {
		kids, err := childIDs(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := s.deleteTree(ctx, tx, kids, now, actor); err != nil {
			return err
		}
		it, err := getRow(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := s.deleteOne(ctx, tx, it, now, actor); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) deleteOne(ctx context.Context, tx querier, it *Item, now int64, actor string) error {
	if _, err := tx.ExecContext(ctx, "UPDATE items SET deleted_at = ? WHERE id = ?", now, it.ID); err != nil {
		return err
	}
	if err := updateFTS(ctx, tx, it.ID, nil, false); err != nil {
		return err
	}
	return s.bump(ctx, tx, it, actor, "delete", &Changes{})
}

// Restore brings an item back from the trash, together with any contents
// that were deleted along with it. If its container is gone, it ends up
// without a location.
func (s *Store) Restore(ctx context.Context, actor string, id int64) (*Item, error) {
	err := s.tx(ctx, func(tx *sql.Tx) error {
		it, err := getRow(ctx, tx, id)
		if err != nil {
			return err
		}
		if it.DeletedAt == nil {
			return nil
		}
		ch := &Changes{}
		if it.ParentID != nil {
			p, err := getRow(ctx, tx, *it.ParentID)
			if err != nil {
				return err
			}
			if p.DeletedAt != nil {
				if _, err := tx.ExecContext(ctx, "UPDATE items SET parent_id = NULL WHERE id = ?", id); err != nil {
					return err
				}
				ch.Parent = &Change{Old: *it.ParentID, New: nil}
			}
		}
		return s.restoreTree(ctx, tx, it, *it.DeletedAt, actor, ch)
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

func (s *Store) restoreTree(ctx context.Context, tx querier, it *Item, deletedAt int64, actor string, ch *Changes) error {
	if _, err := tx.ExecContext(ctx, "UPDATE items SET deleted_at = NULL WHERE id = ?", it.ID); err != nil {
		return err
	}
	if err := updateFTS(ctx, tx, it.ID, it.Fields, true); err != nil {
		return err
	}
	if err := s.bump(ctx, tx, it, actor, "restore", ch); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+itemCols+" FROM items WHERE parent_id = ? AND deleted_at = ?", it.ID, deletedAt)
	if err != nil {
		return err
	}
	var kids []*Item
	for rows.Next() {
		k, err := scanItem(rows)
		if err != nil {
			rows.Close()
			return err
		}
		kids = append(kids, k)
	}
	rows.Close()
	for _, k := range kids {
		if err := s.restoreTree(ctx, tx, k, deletedAt, actor, &Changes{}); err != nil {
			return err
		}
	}
	return nil
}

// ---- lists ----

func (s *Store) list(ctx context.Context, where string, args ...any) ([]*Item, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+itemCols+" FROM items "+where, args...)
	if err != nil {
		return nil, err
	}
	var out []*Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []*Item{}
	}
	return out, s.fill(ctx, s.db, out, false)
}

const byName = " ORDER BY kind = 'item', lower(json_extract(data, '$.name'))"

// Children lists the contents of a container, containers first.
func (s *Store) Children(ctx context.Context, id int64) ([]*Item, error) {
	return s.list(ctx, "WHERE parent_id = ? AND deleted_at IS NULL"+byName, id)
}

// TopLevel lists things that are not inside anything.
func (s *Store) TopLevel(ctx context.Context) ([]*Item, error) {
	return s.list(ctx, "WHERE parent_id IS NULL AND deleted_at IS NULL"+byName)
}

func (s *Store) Recent(ctx context.Context, limit int) ([]*Item, error) {
	return s.list(ctx, "WHERE deleted_at IS NULL ORDER BY updated_at DESC LIMIT ?", limit)
}

func (s *Store) Trash(ctx context.Context) ([]*Item, error) {
	return s.list(ctx, "WHERE deleted_at IS NOT NULL ORDER BY deleted_at DESC LIMIT 500")
}

// Containers lists all containers, for pickers.
func (s *Store) Containers(ctx context.Context) ([]*Item, error) {
	return s.list(ctx, "WHERE kind = 'container' AND deleted_at IS NULL"+byName)
}

// FindByBarcode returns live items carrying the given barcode.
func (s *Store) FindByBarcode(ctx context.Context, code string) ([]*Item, error) {
	code = NormalizeBarcode(code)
	return s.list(ctx, "WHERE deleted_at IS NULL AND id IN (SELECT item_id FROM barcodes WHERE code = ?)"+byName, code)
}

// NameOf returns the names of the given items (deleted or not).
func (s *Store) NamesOf(ctx context.Context, ids []int64) (map[int64]string, error) {
	out := map[int64]string{}
	for _, id := range ids {
		if _, ok := out[id]; ok {
			continue
		}
		var name sql.NullString
		err := s.db.QueryRowContext(ctx, "SELECT json_extract(data, '$.name') FROM items WHERE id = ?", id).Scan(&name)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		} else if err != nil {
			return nil, err
		}
		out[id] = name.String
	}
	return out, nil
}
