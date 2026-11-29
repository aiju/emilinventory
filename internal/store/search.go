package store

import (
	"context"
	"strconv"
	"strings"
	"unicode/utf8"
)

type SearchOpts struct {
	Kind  string // "", "item" or "container"
	Limit int
}

// Search finds live items matching q. Every word in q has to appear
// somewhere in a searchable field (substring match, case- and
// accent-insensitive). Name matches rank highest. An exact item ID or
// barcode is put first.
func (s *Store) Search(ctx context.Context, q string, opts SearchOpts) ([]*Item, error) {
	q = strings.TrimSpace(q)
	if opts.Limit <= 0 || opts.Limit > 200 {
		opts.Limit = 50
	}
	out := []*Item{}
	if q == "" {
		return out, nil
	}
	seen := map[int64]bool{}
	add := func(items ...*Item) {
		for _, it := range items {
			if !seen[it.ID] && (opts.Kind == "" || it.Kind == opts.Kind) {
				seen[it.ID] = true
				out = append(out, it)
			}
		}
	}

	if id, err := strconv.ParseInt(strings.TrimPrefix(q, "#"), 10, 64); err == nil && id >= MinID && id <= MaxID {
		if it, err := s.Get(ctx, id); err == nil && it.DeletedAt == nil {
			add(it)
		}
	}
	if !strings.ContainsRune(q, ' ') && len(q) >= 6 {
		items, err := s.FindByBarcode(ctx, q)
		if err != nil {
			return nil, err
		}
		add(items...)
	}

	var match []string
	var where []string
	var args []any
	for _, t := range strings.Fields(q) {
		if utf8.RuneCountInString(t) >= 3 {
			match = append(match, `"`+strings.ReplaceAll(t, `"`, `""`)+`"`)
		} else {
			where = append(where, "(f.name LIKE ? ESCAPE '\\' OR f.body LIKE ? ESCAPE '\\')")
			pat := "%" + likeEscape(t) + "%"
			args = append(args, pat, pat)
		}
	}
	query := "SELECT i.id FROM items_fts f JOIN items i ON i.id = f.rowid WHERE i.deleted_at IS NULL"
	var qargs []any
	if len(match) > 0 {
		query += " AND items_fts MATCH ?"
		qargs = append(qargs, strings.Join(match, " AND "))
	}
	for _, w := range where {
		query += " AND " + w
	}
	qargs = append(qargs, args...)
	if opts.Kind != "" {
		query += " AND i.kind = ?"
		qargs = append(qargs, opts.Kind)
	}
	if len(match) > 0 {
		query += " ORDER BY bm25(items_fts, 10.0, 1.0)"
	} else {
		query += " ORDER BY length(f.name)"
	}
	query += " LIMIT ?"
	qargs = append(qargs, opts.Limit)

	rows, err := s.db.QueryContext(ctx, query, qargs...)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		it, err := getRow(ctx, s.db, id)
		if err != nil {
			return nil, err
		}
		if err := s.fill(ctx, s.db, []*Item{it}, false); err != nil {
			return nil, err
		}
		add(it)
	}
	return out, nil
}

func likeEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}
