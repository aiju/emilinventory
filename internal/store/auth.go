package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

// NewToken returns a random URL-safe token with the given prefix.
func NewToken(prefix string) string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return prefix + base64.RawURLEncoding.EncodeToString(b)
}

func HashToken(t string) []byte {
	h := sha256.Sum256([]byte(t))
	return h[:]
}

type User struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Handle []byte `json:"-"`
}

func (s *Store) scanUser(row *sql.Row) (*User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Name, &u.Handle)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &u, err
}

func (s *Store) EnsureUser(ctx context.Context, name string) (*User, error) {
	u, err := s.UserByName(ctx, name)
	if err == nil || !errors.Is(err, ErrNotFound) {
		return u, err
	}
	handle := make([]byte, 32)
	rand.Read(handle)
	if _, err := s.db.ExecContext(ctx, "INSERT INTO users (name, handle, created_at) VALUES (?, ?, ?)", name, handle, s.nowMs()); err != nil {
		return nil, err
	}
	return s.UserByName(ctx, name)
}

func (s *Store) UserByName(ctx context.Context, name string) (*User, error) {
	return s.scanUser(s.db.QueryRowContext(ctx, "SELECT id, name, handle FROM users WHERE name = ?", name))
}

func (s *Store) UserByID(ctx context.Context, id int64) (*User, error) {
	return s.scanUser(s.db.QueryRowContext(ctx, "SELECT id, name, handle FROM users WHERE id = ?", id))
}

func (s *Store) UserByHandle(ctx context.Context, h []byte) (*User, error) {
	return s.scanUser(s.db.QueryRowContext(ctx, "SELECT id, name, handle FROM users WHERE handle = ?", h))
}

func (s *Store) UserCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&n)
	return n, err
}

// ---- passkeys ----

type Credential struct {
	ID         []byte          `json:"-"`
	IDHex      string          `json:"id"`
	Name       string          `json:"name"`
	Data       json.RawMessage `json:"-"`
	CreatedAt  int64           `json:"created_at"`
	LastUsedAt *int64          `json:"last_used_at"`
}

func (s *Store) Credentials(ctx context.Context, userID int64) ([]Credential, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, name, data, created_at, last_used_at FROM credentials WHERE user_id = ? ORDER BY created_at", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Credential{}
	for rows.Next() {
		var c Credential
		var data string
		var last sql.NullInt64
		if err := rows.Scan(&c.ID, &c.Name, &data, &c.CreatedAt, &last); err != nil {
			return nil, err
		}
		c.Data = json.RawMessage(data)
		c.IDHex = hex.EncodeToString(c.ID)
		if last.Valid {
			c.LastUsedAt = &last.Int64
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) AddCredential(ctx context.Context, userID int64, id []byte, name string, data []byte) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO credentials (id, user_id, name, data, created_at) VALUES (?, ?, ?, ?, ?)",
		id, userID, name, string(data), s.nowMs())
	return err
}

func (s *Store) UpdateCredential(ctx context.Context, id []byte, data []byte) error {
	_, err := s.db.ExecContext(ctx, "UPDATE credentials SET data = ?, last_used_at = ? WHERE id = ?", string(data), s.nowMs(), id)
	return err
}

func (s *Store) RenameCredential(ctx context.Context, userID int64, id []byte, name string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE credentials SET name = ? WHERE id = ? AND user_id = ?", name, id, userID)
	return err
}

func (s *Store) DeleteCredential(ctx context.Context, userID int64, id []byte) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM credentials WHERE user_id = ?", userID).Scan(&n); err != nil {
			return err
		}
		if n <= 1 {
			return invalidf("can't remove your last passkey")
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM credentials WHERE id = ? AND user_id = ?", id, userID)
		if err != nil {
			return err
		}
		if k, _ := res.RowsAffected(); k == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// ---- enrolment links ----

func (s *Store) CreateEnrollToken(ctx context.Context, userName string, ttl time.Duration) (string, error) {
	t := NewToken("")
	_, err := s.db.ExecContext(ctx, "INSERT INTO enroll_tokens (token_hash, user_name, expires_at) VALUES (?, ?, ?)",
		HashToken(t), userName, s.now().Add(ttl).UnixMilli())
	return t, err
}

// CheckEnrollToken returns the user name an enrolment token is for.
func (s *Store) CheckEnrollToken(ctx context.Context, t string) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx, "SELECT user_name FROM enroll_tokens WHERE token_hash = ? AND expires_at > ?",
		HashToken(t), s.nowMs()).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return name, err
}

func (s *Store) ConsumeEnrollToken(ctx context.Context, t string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM enroll_tokens WHERE token_hash = ? OR expires_at < ?", HashToken(t), s.nowMs())
	return err
}

// ---- browser sessions ----

const (
	SessionLifetime = 400 * 24 * time.Hour // the most browsers allow for a cookie
	sessionRefresh  = 24 * time.Hour
)

type Session struct {
	ID         string `json:"id"`
	UserID     int64  `json:"-"`
	Device     string `json:"device"`
	CreatedAt  int64  `json:"created_at"`
	LastSeenAt int64  `json:"last_seen_at"`
	ExpiresAt  int64  `json:"expires_at"`
	Current    bool   `json:"current"`
}

func (s *Store) CreateSession(ctx context.Context, userID int64, device string) (string, error) {
	t := NewToken("")
	now := s.now()
	_, err := s.db.ExecContext(ctx,
		"INSERT INTO sessions (token_hash, user_id, device, created_at, last_seen_at, expires_at) VALUES (?, ?, ?, ?, ?, ?)",
		HashToken(t), userID, device, now.UnixMilli(), now.UnixMilli(), now.Add(SessionLifetime).UnixMilli())
	return t, err
}

// LookupSession validates a session token. If refreshed is true the expiry
// was extended and the cookie should be sent again.
func (s *Store) LookupSession(ctx context.Context, t string) (sess *Session, refreshed bool, err error) {
	h := HashToken(t)
	var ss Session
	err = s.db.QueryRowContext(ctx,
		"SELECT user_id, device, created_at, last_seen_at, expires_at FROM sessions WHERE token_hash = ?", h,
	).Scan(&ss.UserID, &ss.Device, &ss.CreatedAt, &ss.LastSeenAt, &ss.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, ErrNotFound
	} else if err != nil {
		return nil, false, err
	}
	now := s.now()
	if ss.ExpiresAt < now.UnixMilli() {
		s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = ?", h)
		return nil, false, ErrNotFound
	}
	ss.ID = hex.EncodeToString(h[:8])
	if now.UnixMilli()-ss.LastSeenAt > sessionRefresh.Milliseconds() {
		ss.LastSeenAt = now.UnixMilli()
		ss.ExpiresAt = now.Add(SessionLifetime).UnixMilli()
		if _, err := s.db.ExecContext(ctx, "UPDATE sessions SET last_seen_at = ?, expires_at = ? WHERE token_hash = ?",
			ss.LastSeenAt, ss.ExpiresAt, h); err != nil {
			return nil, false, err
		}
		refreshed = true
	}
	return &ss, refreshed, nil
}

func (s *Store) Sessions(ctx context.Context, userID int64) ([]Session, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT token_hash, device, created_at, last_seen_at, expires_at FROM sessions WHERE user_id = ? AND expires_at > ? ORDER BY last_seen_at DESC",
		userID, s.nowMs())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Session{}
	for rows.Next() {
		var ss Session
		var h []byte
		if err := rows.Scan(&h, &ss.Device, &ss.CreatedAt, &ss.LastSeenAt, &ss.ExpiresAt); err != nil {
			return nil, err
		}
		ss.ID = hex.EncodeToString(h[:8])
		out = append(out, ss)
	}
	return out, rows.Err()
}

func (s *Store) DeleteSession(ctx context.Context, userID int64, id string) error {
	b, err := hex.DecodeString(id)
	if err != nil || len(b) != 8 {
		return ErrNotFound
	}
	_, err = s.db.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ? AND substr(token_hash, 1, 8) = ?", userID, b)
	return err
}

func (s *Store) DeleteSessionToken(ctx context.Context, t string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = ?", HashToken(t))
	return err
}

// ---- API tokens ----

// Kinds of API token. Manual and OAuth tokens give full access through the
// MCP server; printer tokens only let the print helper fetch print jobs.
const (
	TokenManual  = "manual"
	TokenOAuth   = "oauth"
	TokenPrinter = "printer"
)

type APIToken struct {
	ID         string  `json:"id"`
	UserID     int64   `json:"-"`
	Name       string  `json:"name"`
	Kind       string  `json:"kind"`
	ClientID   *string `json:"client_id,omitempty"`
	GrantID    *string `json:"-"`
	CreatedAt  int64   `json:"created_at"`
	LastUsedAt *int64  `json:"last_used_at"`
	ExpiresAt  *int64  `json:"expires_at"`
}

func (s *Store) CreateAPIToken(ctx context.Context, tok APIToken) (string, error) {
	t := NewToken("inv_")
	_, err := s.db.ExecContext(ctx,
		"INSERT INTO api_tokens (token_hash, user_id, name, kind, client_id, grant_id, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		HashToken(t), tok.UserID, tok.Name, tok.Kind, tok.ClientID, tok.GrantID, s.nowMs(), tok.ExpiresAt)
	return t, err
}

func (s *Store) LookupAPIToken(ctx context.Context, t string) (*APIToken, error) {
	h := HashToken(t)
	var tok APIToken
	var last, exp sql.NullInt64
	var cid, gid sql.NullString
	err := s.db.QueryRowContext(ctx,
		"SELECT user_id, name, kind, client_id, grant_id, created_at, last_used_at, expires_at FROM api_tokens WHERE token_hash = ?", h,
	).Scan(&tok.UserID, &tok.Name, &tok.Kind, &cid, &gid, &tok.CreatedAt, &last, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if exp.Valid && exp.Int64 < s.nowMs() {
		return nil, ErrNotFound
	}
	if cid.Valid {
		tok.ClientID = &cid.String
	}
	if gid.Valid {
		tok.GrantID = &gid.String
	}
	tok.ID = hex.EncodeToString(h[:8])
	now := s.nowMs()
	if !last.Valid || now-last.Int64 > time.Minute.Milliseconds() {
		s.db.ExecContext(ctx, "UPDATE api_tokens SET last_used_at = ? WHERE token_hash = ?", now, h)
		if gid.Valid {
			s.db.ExecContext(ctx, "UPDATE oauth_grants SET last_used_at = ? WHERE id = ?", now, gid.String)
		}
	}
	return &tok, nil
}

// UserAPITokens lists the tokens the user created by hand (manual and printer).
func (s *Store) UserAPITokens(ctx context.Context, userID int64) ([]APIToken, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT token_hash, name, kind, created_at, last_used_at FROM api_tokens WHERE user_id = ? AND kind IN ('manual', 'printer') ORDER BY created_at", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []APIToken{}
	for rows.Next() {
		var t APIToken
		var h []byte
		var last sql.NullInt64
		if err := rows.Scan(&h, &t.Name, &t.Kind, &t.CreatedAt, &last); err != nil {
			return nil, err
		}
		t.ID = hex.EncodeToString(h[:8])
		if last.Valid {
			t.LastUsedAt = &last.Int64
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) DeleteAPIToken(ctx context.Context, userID int64, id string) error {
	b, err := hex.DecodeString(id)
	if err != nil || len(b) != 8 {
		return ErrNotFound
	}
	_, err = s.db.ExecContext(ctx, "DELETE FROM api_tokens WHERE user_id = ? AND kind IN ('manual', 'printer') AND substr(token_hash, 1, 8) = ?", userID, b)
	return err
}

// ---- OAuth ----

type OAuthClient struct {
	ClientID     string   `json:"client_id"`
	Name         string   `json:"client_name"`
	RedirectURIs []string `json:"redirect_uris"`
}

func (s *Store) RegisterOAuthClient(ctx context.Context, name string, redirects []string) (*OAuthClient, error) {
	c := &OAuthClient{ClientID: "c_" + randomHex(16), Name: name, RedirectURIs: redirects}
	b, _ := json.Marshal(redirects)
	_, err := s.db.ExecContext(ctx, "INSERT INTO oauth_clients (client_id, name, redirect_uris, created_at) VALUES (?, ?, ?, ?)",
		c.ClientID, name, string(b), s.nowMs())
	return c, err
}

func (s *Store) OAuthClient(ctx context.Context, id string) (*OAuthClient, error) {
	var c OAuthClient
	var r string
	err := s.db.QueryRowContext(ctx, "SELECT client_id, name, redirect_uris FROM oauth_clients WHERE client_id = ?", id).Scan(&c.ClientID, &c.Name, &r)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	json.Unmarshal([]byte(r), &c.RedirectURIs)
	return &c, nil
}

type OAuthGrant struct {
	ID         string `json:"id"`
	UserID     int64  `json:"-"`
	ClientID   string `json:"client_id"`
	ClientName string `json:"client_name"`
	CreatedAt  int64  `json:"created_at"`
	LastUsedAt *int64 `json:"last_used_at"`
}

func (s *Store) CreateOAuthGrant(ctx context.Context, userID int64, clientID, clientName string) (string, error) {
	id := randomHex(16)
	_, err := s.db.ExecContext(ctx, "INSERT INTO oauth_grants (id, user_id, client_id, client_name, created_at) VALUES (?, ?, ?, ?, ?)",
		id, userID, clientID, clientName, s.nowMs())
	return id, err
}

func (s *Store) OAuthGrant(ctx context.Context, id string) (*OAuthGrant, error) {
	var g OAuthGrant
	var last sql.NullInt64
	err := s.db.QueryRowContext(ctx,
		"SELECT id, user_id, client_id, client_name, created_at, last_used_at FROM oauth_grants WHERE id = ? AND revoked_at IS NULL", id,
	).Scan(&g.ID, &g.UserID, &g.ClientID, &g.ClientName, &g.CreatedAt, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if last.Valid {
		g.LastUsedAt = &last.Int64
	}
	return &g, nil
}

func (s *Store) OAuthGrants(ctx context.Context, userID int64) ([]OAuthGrant, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT id, client_id, client_name, created_at, last_used_at FROM oauth_grants WHERE user_id = ? AND revoked_at IS NULL ORDER BY created_at", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OAuthGrant{}
	for rows.Next() {
		var g OAuthGrant
		var last sql.NullInt64
		if err := rows.Scan(&g.ID, &g.ClientID, &g.ClientName, &g.CreatedAt, &last); err != nil {
			return nil, err
		}
		if last.Valid {
			g.LastUsedAt = &last.Int64
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) RevokeOAuthGrant(ctx context.Context, userID int64, id string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE oauth_grants SET revoked_at = ? WHERE id = ? AND user_id = ?", s.nowMs(), id, userID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM api_tokens WHERE grant_id = ?", id); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM oauth_refresh WHERE grant_id = ?", id)
		return err
	})
}

type OAuthCode struct {
	GrantID       string
	RedirectURI   string
	CodeChallenge string
	Resource      string
}

func (s *Store) CreateOAuthCode(ctx context.Context, c OAuthCode) (string, error) {
	t := NewToken("")
	_, err := s.db.ExecContext(ctx,
		"INSERT INTO oauth_codes (code_hash, grant_id, redirect_uri, code_challenge, resource, expires_at) VALUES (?, ?, ?, ?, ?, ?)",
		HashToken(t), c.GrantID, c.RedirectURI, c.CodeChallenge, c.Resource, s.now().Add(5*time.Minute).UnixMilli())
	return t, err
}

// ConsumeOAuthCode returns and deletes an authorization code (single use).
func (s *Store) ConsumeOAuthCode(ctx context.Context, code string) (*OAuthCode, error) {
	var c OAuthCode
	err := s.tx(ctx, func(tx *sql.Tx) error {
		h := HashToken(code)
		err := tx.QueryRowContext(ctx,
			"SELECT grant_id, redirect_uri, code_challenge, resource FROM oauth_codes WHERE code_hash = ? AND expires_at > ?",
			h, s.nowMs()).Scan(&c.GrantID, &c.RedirectURI, &c.CodeChallenge, &c.Resource)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM oauth_codes WHERE code_hash = ? OR expires_at < ?", h, s.nowMs())
		return err
	})
	if err != nil {
		return nil, err
	}
	return &c, nil
}

const RefreshLifetime = 180 * 24 * time.Hour

func (s *Store) CreateOAuthRefresh(ctx context.Context, grantID string) (string, error) {
	t := NewToken("invr_")
	_, err := s.db.ExecContext(ctx, "INSERT INTO oauth_refresh (token_hash, grant_id, expires_at) VALUES (?, ?, ?)",
		HashToken(t), grantID, s.now().Add(RefreshLifetime).UnixMilli())
	return t, err
}

// ConsumeOAuthRefresh deletes a refresh token and returns its grant.
func (s *Store) ConsumeOAuthRefresh(ctx context.Context, t string) (string, error) {
	var grant string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		h := HashToken(t)
		err := tx.QueryRowContext(ctx, "SELECT grant_id FROM oauth_refresh WHERE token_hash = ? AND expires_at > ?", h, s.nowMs()).Scan(&grant)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM oauth_refresh WHERE token_hash = ?", h)
		return err
	})
	return grant, err
}

// PruneExpiredAccessTokens drops expired OAuth access tokens of a grant.
func (s *Store) PruneExpired(ctx context.Context) error {
	now := s.nowMs()
	for _, q := range []string{
		"DELETE FROM api_tokens WHERE expires_at IS NOT NULL AND expires_at < ?",
		"DELETE FROM oauth_refresh WHERE expires_at < ?",
		"DELETE FROM oauth_codes WHERE expires_at < ?",
		"DELETE FROM sessions WHERE expires_at < ?",
		"DELETE FROM enroll_tokens WHERE expires_at < ?",
	} {
		if _, err := s.db.ExecContext(ctx, q, now); err != nil {
			return err
		}
	}
	return nil
}

// ---- settings ----

func (s *Store) Setting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", key, value)
	return err
}

// ---- barcode lookup cache ----

func (s *Store) CachedLookup(ctx context.Context, code string, maxAge time.Duration) ([]byte, bool, error) {
	var res string
	var at int64
	err := s.db.QueryRowContext(ctx, "SELECT result, fetched_at FROM barcode_lookups WHERE code = ?", code).Scan(&res, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	} else if err != nil {
		return nil, false, err
	}
	if s.nowMs()-at > maxAge.Milliseconds() {
		return nil, false, nil
	}
	return []byte(res), true, nil
}

func (s *Store) CacheLookup(ctx context.Context, code string, result []byte) error {
	_, err := s.db.ExecContext(ctx,
		"INSERT INTO barcode_lookups (code, result, fetched_at) VALUES (?, ?, ?) ON CONFLICT (code) DO UPDATE SET result = excluded.result, fetched_at = excluded.fetched_at",
		code, string(result), s.nowMs())
	return err
}
