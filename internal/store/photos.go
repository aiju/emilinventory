package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	photoMaxEdge = 2048
	thumbEdge    = 480
	maxPhotoSize = 30 << 20
	MaxPhotos    = 20
)

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// PhotoPath returns the file for a photo; thumb selects the small version.
func (s *Store) PhotoPath(id string, thumb bool) (string, error) {
	if len(id) != 32 {
		return "", ErrNotFound
	}
	if _, err := hex.DecodeString(id); err != nil {
		return "", ErrNotFound
	}
	name := id + ".jpg"
	if thumb {
		name = id + ".t.jpg"
	}
	return filepath.Join(s.dataDir, "photos", name), nil
}

func resize(img image.Image, maxEdge int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxEdge && h <= maxEdge {
		return img
	}
	if w >= h {
		h = h * maxEdge / w
		w = maxEdge
	} else {
		w = w * maxEdge / h
		h = maxEdge
	}
	dst := image.NewRGBA(image.Rect(0, 0, max(w, 1), max(h, 1)))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	return dst
}

func writeJPEG(path string, img image.Image, quality int) error {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// AddPhoto decodes an image (JPEG, PNG, GIF or WebP), stores a resized copy
// and a thumbnail, and appends it to the item's photos.
func (s *Store) AddPhoto(ctx context.Context, actor string, itemID int64, r io.Reader) (*Photo, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxPhotoSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxPhotoSize {
		return nil, invalidf("photo is too large")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, invalidf("couldn't read image: %v", err)
	}
	if _, err := liveRow(ctx, s.db, itemID); err != nil {
		return nil, err
	}
	full := resize(img, photoMaxEdge)
	p := &Photo{ID: randomHex(16), Width: full.Bounds().Dx(), Height: full.Bounds().Dy()}
	fullPath, _ := s.PhotoPath(p.ID, false)
	thumbPath, _ := s.PhotoPath(p.ID, true)
	if err := writeJPEG(fullPath, full, 85); err != nil {
		return nil, err
	}
	if err := writeJPEG(thumbPath, resize(full, thumbEdge), 80); err != nil {
		os.Remove(fullPath)
		return nil, err
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		it, err := liveRow(ctx, tx, itemID)
		if err != nil {
			return err
		}
		var n, pos int
		if err := tx.QueryRowContext(ctx, "SELECT count(*), coalesce(max(position), 0) FROM photos WHERE item_id = ?", itemID).Scan(&n, &pos); err != nil {
			return err
		}
		if n >= MaxPhotos {
			return invalidf("an item can have at most %d photos", MaxPhotos)
		}
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO photos (id, item_id, position, width, height, created_at) VALUES (?, ?, ?, ?, ?, ?)",
			p.ID, itemID, pos+1, p.Width, p.Height, s.nowMs()); err != nil {
			return err
		}
		return s.bump(ctx, tx, it, actor, "photo", &Changes{Photo: "added"})
	})
	if err != nil {
		os.Remove(fullPath)
		os.Remove(thumbPath)
		return nil, err
	}
	return p, nil
}

// DeletePhoto removes a photo for good (photos are not part of the history).
func (s *Store) DeletePhoto(ctx context.Context, actor string, photoID string) error {
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var itemID int64
		err := tx.QueryRowContext(ctx, "SELECT item_id FROM photos WHERE id = ?", photoID).Scan(&itemID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		it, err := liveRow(ctx, tx, itemID)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM photos WHERE id = ?", photoID); err != nil {
			return err
		}
		return s.bump(ctx, tx, it, actor, "photo", &Changes{Photo: "removed"})
	})
	if err != nil {
		return err
	}
	for _, thumb := range []bool{false, true} {
		p, _ := s.PhotoPath(photoID, thumb)
		os.Remove(p)
	}
	return nil
}

// ReorderPhotos sets the photo order of an item; order must list all its photos.
func (s *Store) ReorderPhotos(ctx context.Context, actor string, itemID int64, order []string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		it, err := liveRow(ctx, tx, itemID)
		if err != nil {
			return err
		}
		cur, err := photosOf(ctx, tx, itemID)
		if err != nil {
			return err
		}
		if len(cur) != len(order) {
			return invalidf("photo order must list all %d photos", len(cur))
		}
		have := map[string]bool{}
		for _, p := range cur {
			have[p.ID] = true
		}
		for i, id := range order {
			if !have[id] {
				return invalidf("photo %s does not belong to item %d", id, itemID)
			}
			if _, err := tx.ExecContext(ctx, "UPDATE photos SET position = ? WHERE id = ?", i+1, id); err != nil {
				return err
			}
		}
		return s.bump(ctx, tx, it, actor, "photo", &Changes{Photo: "reordered"})
	})
}

func (s *Store) PhotoItem(ctx context.Context, photoID string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, "SELECT item_id FROM photos WHERE id = ?", photoID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}
