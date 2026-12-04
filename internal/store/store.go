// Package store holds all persistent state: items, history, photos, auth.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound = errors.New("not found")
)

// InvalidError is returned for bad input; its message is safe to show to users.
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return e.Msg }

func invalidf(format string, args ...any) error {
	return &InvalidError{Msg: fmt.Sprintf(format, args...)}
}

func IsInvalid(err error) bool {
	var ie *InvalidError
	return errors.As(err, &ie)
}

type Store struct {
	db      *sql.DB
	dataDir string
	now     func() time.Time
}

// Open opens (creating if needed) the database in dataDir and runs migrations.
func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dataDir, "photos"), 0o750); err != nil {
		return nil, err
	}
	path := filepath.Join(dataDir, "inventory.db")
	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)" +
		"&_pragma=busy_timeout(10000)&_pragma=synchronous(NORMAL)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, dataDir: dataDir, now: time.Now}
	if err := s.migrate(path); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) DataDir() string { return s.dataDir }

func (s *Store) nowMs() int64 { return s.now().UnixMilli() }

func (s *Store) migrate(path string) error {
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > len(migrations) {
		return fmt.Errorf("database schema v%d is newer than this binary (v%d)", version, len(migrations))
	}
	if version == len(migrations) {
		return nil
	}
	if version > 0 {
		backup := fmt.Sprintf("%s.pre-v%d-%s", path, len(migrations), time.Now().Format("20060102-150405"))
		log.Printf("migrating database v%d -> v%d, backup at %s", version, len(migrations), backup)
		if _, err := s.db.Exec("VACUUM INTO ?", backup); err != nil {
			return fmt.Errorf("pre-migration backup: %w", err)
		}
	}
	for i := version; i < len(migrations); i++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// tx runs fn in a write transaction.
func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Migrations are append-only. Keep them additive where possible so that
// rolling back to an older binary keeps working.
var migrations = []string{
	// 1: items, history, photos, barcodes, search
	`
CREATE TABLE meta (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
-- Containers get tidy IDs from their own range (see allocID).
INSERT INTO meta (key, value) VALUES ('next_container_id', '10000'), ('next_item_id', '11000');

CREATE TABLE items (
	id         INTEGER PRIMARY KEY,
	kind       TEXT NOT NULL CHECK (kind IN ('item', 'container')),
	parent_id  INTEGER REFERENCES items(id),
	data       TEXT NOT NULL DEFAULT '{}',
	rev        INTEGER NOT NULL DEFAULT 1,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	deleted_at INTEGER
);
CREATE INDEX items_parent ON items(parent_id) WHERE deleted_at IS NULL;
CREATE INDEX items_updated ON items(updated_at);

CREATE TABLE history (
	id      INTEGER PRIMARY KEY AUTOINCREMENT,
	item_id INTEGER NOT NULL REFERENCES items(id),
	rev     INTEGER NOT NULL,
	at      INTEGER NOT NULL,
	actor   TEXT NOT NULL,
	op      TEXT NOT NULL,
	changes TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX history_item ON history(item_id, id);
CREATE INDEX history_at ON history(at);

CREATE TABLE barcodes (
	item_id INTEGER NOT NULL REFERENCES items(id),
	code    TEXT NOT NULL,
	format  TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (item_id, code)
);
CREATE INDEX barcodes_code ON barcodes(code);

CREATE TABLE photos (
	id         TEXT PRIMARY KEY,
	item_id    INTEGER NOT NULL REFERENCES items(id),
	position   INTEGER NOT NULL,
	width      INTEGER NOT NULL,
	height     INTEGER NOT NULL,
	created_at INTEGER NOT NULL
);
CREATE INDEX photos_item ON photos(item_id, position);

CREATE VIRTUAL TABLE items_fts USING fts5(name, body, tokenize = 'trigram remove_diacritics 1');

CREATE TABLE barcode_lookups (
	code       TEXT PRIMARY KEY,
	result     TEXT NOT NULL,
	fetched_at INTEGER NOT NULL
);
`,
	// 2: auth
	`
CREATE TABLE users (
	id         INTEGER PRIMARY KEY,
	name       TEXT NOT NULL UNIQUE,
	handle     BLOB NOT NULL UNIQUE,
	created_at INTEGER NOT NULL
);

CREATE TABLE credentials (
	id           BLOB PRIMARY KEY,
	user_id      INTEGER NOT NULL REFERENCES users(id),
	name         TEXT NOT NULL,
	data         TEXT NOT NULL,
	created_at   INTEGER NOT NULL,
	last_used_at INTEGER
);

CREATE TABLE sessions (
	token_hash   BLOB PRIMARY KEY,
	user_id      INTEGER NOT NULL REFERENCES users(id),
	device       TEXT NOT NULL,
	created_at   INTEGER NOT NULL,
	last_seen_at INTEGER NOT NULL,
	expires_at   INTEGER NOT NULL
);

CREATE TABLE enroll_tokens (
	token_hash BLOB PRIMARY KEY,
	user_name  TEXT NOT NULL,
	expires_at INTEGER NOT NULL
);

-- Bearer tokens for MCP: either created by hand (kind='manual') or issued via OAuth (kind='oauth').
CREATE TABLE api_tokens (
	token_hash   BLOB PRIMARY KEY,
	user_id      INTEGER NOT NULL REFERENCES users(id),
	name         TEXT NOT NULL,
	kind         TEXT NOT NULL,
	client_id    TEXT,
	grant_id     TEXT,
	created_at   INTEGER NOT NULL,
	last_used_at INTEGER,
	expires_at   INTEGER
);

CREATE TABLE oauth_clients (
	client_id     TEXT PRIMARY KEY,
	name          TEXT NOT NULL,
	redirect_uris TEXT NOT NULL,
	created_at    INTEGER NOT NULL
);

-- One grant per authorization of a client; refresh tokens rotate within a grant.
CREATE TABLE oauth_grants (
	id           TEXT PRIMARY KEY,
	user_id      INTEGER NOT NULL REFERENCES users(id),
	client_id    TEXT NOT NULL,
	client_name  TEXT NOT NULL,
	created_at   INTEGER NOT NULL,
	last_used_at INTEGER,
	revoked_at   INTEGER
);

CREATE TABLE oauth_codes (
	code_hash      BLOB PRIMARY KEY,
	grant_id       TEXT NOT NULL REFERENCES oauth_grants(id),
	redirect_uri   TEXT NOT NULL,
	code_challenge TEXT NOT NULL,
	resource       TEXT NOT NULL DEFAULT '',
	expires_at     INTEGER NOT NULL
);

CREATE TABLE oauth_refresh (
	token_hash BLOB PRIMARY KEY,
	grant_id   TEXT NOT NULL REFERENCES oauth_grants(id),
	expires_at INTEGER NOT NULL
);

CREATE TABLE settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
`,
	// 3: was a one-off migration to separate ID counters (now part of 1).
	// Kept as a no-op so databases that ran it keep their version number.
	``,
	// 4: print queue for the label printer (picked up by the print helper)
	`
CREATE TABLE print_jobs (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	labels     TEXT NOT NULL,
	status     TEXT NOT NULL DEFAULT 'queued',
	error      TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE INDEX print_jobs_status ON print_jobs(status, id);
`,
}

// Backup writes a consistent snapshot of the database to path.
func (s *Store) Backup(path string) error {
	_, err := s.db.Exec("VACUUM INTO ?", path)
	return err
}
