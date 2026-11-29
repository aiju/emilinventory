// Package auth handles passkey login, browser sessions and bearer tokens.
package auth

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/aiju/emilinventory/internal/store"
)

const cookieName = "inv_session"

type Auth struct {
	store   *store.Store
	wa      *webauthn.WebAuthn
	baseURL *url.URL
	secure  bool

	mu         sync.Mutex
	ceremonies map[string]ceremony
}

type ceremony struct {
	data    webauthn.SessionData
	userID  int64  // for registration
	enroll  string // enrolment token, if any
	expires time.Time
}

func New(s *store.Store, baseURL string) (*Auth, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}
	wa, err := webauthn.New(&webauthn.Config{
		RPID:          u.Hostname(),
		RPDisplayName: "emilinventory",
		RPOrigins:     []string{u.Scheme + "://" + u.Host},
	})
	if err != nil {
		return nil, err
	}
	return &Auth{store: s, wa: wa, baseURL: u, secure: u.Scheme == "https", ceremonies: map[string]ceremony{}}, nil
}

// ---- context ----

type Principal struct {
	User      *store.User
	SessionID string // browser session
	Device    string
	Token     *store.APIToken // bearer token
}

// Actor is what gets written into the history.
func (p *Principal) Actor() string {
	if p.Token != nil {
		return "mcp:" + p.Token.Name
	}
	return p.User.Name + "@" + p.Device
}

type ctxKey struct{}

func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

func FromContext(ctx context.Context) *Principal {
	p, _ := ctx.Value(ctxKey{}).(*Principal)
	return p
}

// ---- webauthn user ----

type waUser struct {
	u     *store.User
	creds []webauthn.Credential
}

func (w *waUser) WebAuthnID() []byte                         { return w.u.Handle }
func (w *waUser) WebAuthnName() string                       { return w.u.Name }
func (w *waUser) WebAuthnDisplayName() string                { return w.u.Name }
func (w *waUser) WebAuthnCredentials() []webauthn.Credential { return w.creds }

func (a *Auth) loadUser(ctx context.Context, u *store.User) (*waUser, error) {
	stored, err := a.store.Credentials(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	w := &waUser{u: u}
	for _, c := range stored {
		var cred webauthn.Credential
		if err := json.Unmarshal(c.Data, &cred); err != nil {
			return nil, err
		}
		w.creds = append(w.creds, cred)
	}
	return w, nil
}

// ---- sessions ----

func (a *Auth) setCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(store.SessionLifetime.Seconds()),
		HttpOnly: true,
		Secure:   a.secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (a *Auth) startSession(w http.ResponseWriter, r *http.Request, userID int64) error {
	t, err := a.store.CreateSession(r.Context(), userID, DeviceName(r.UserAgent()))
	if err != nil {
		return err
	}
	a.setCookie(w, t)
	return nil
}

// SessionPrincipal returns the logged-in user of a browser request, if any.
func (a *Auth) SessionPrincipal(w http.ResponseWriter, r *http.Request) *Principal {
	c, err := r.Cookie(cookieName)
	if err != nil || c.Value == "" {
		return nil
	}
	sess, refreshed, err := a.store.LookupSession(r.Context(), c.Value)
	if err != nil {
		return nil
	}
	u, err := a.store.UserByID(r.Context(), sess.UserID)
	if err != nil {
		return nil
	}
	if refreshed && w != nil {
		a.setCookie(w, c.Value)
	}
	return &Principal{User: u, SessionID: sess.ID, Device: sess.Device}
}

// RequireSession lets through requests with a valid browser session. It
// also checks Origin on unsafe methods as CSRF protection.
func (a *Auth) RequireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := a.SessionPrincipal(w, r)
		if p == nil {
			jsonError(w, http.StatusUnauthorized, "not logged in")
			return
		}
		if !a.sameOrigin(r) {
			jsonError(w, http.StatusForbidden, "cross-origin request")
			return
		}
		next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
	})
}

func (a *Auth) sameOrigin(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	if r.Header.Get("Sec-Fetch-Site") == "same-origin" {
		return true
	}
	o := r.Header.Get("Origin")
	return o == a.baseURL.Scheme+"://"+a.baseURL.Host
}

// BearerPrincipal resolves an Authorization: Bearer token.
func (a *Auth) BearerPrincipal(r *http.Request) *Principal {
	h := r.Header.Get("Authorization")
	t, ok := strings.CutPrefix(h, "Bearer ")
	if !ok {
		return nil
	}
	tok, err := a.store.LookupAPIToken(r.Context(), strings.TrimSpace(t))
	if err != nil {
		return nil
	}
	u, err := a.store.UserByID(r.Context(), tok.UserID)
	if err != nil {
		return nil
	}
	if tok.GrantID != nil {
		if _, err := a.store.OAuthGrant(r.Context(), *tok.GrantID); err != nil {
			return nil
		}
	}
	return &Principal{User: u, Token: tok}
}

// DeviceName makes a short readable name from a user agent.
func DeviceName(ua string) string {
	os := "Unknown device"
	switch {
	case strings.Contains(ua, "iPhone"):
		os = "iPhone"
	case strings.Contains(ua, "iPad"):
		os = "iPad"
	case strings.Contains(ua, "Android"):
		os = "Android"
	case strings.Contains(ua, "Macintosh"):
		os = "Mac"
	case strings.Contains(ua, "Windows"):
		os = "Windows"
	case strings.Contains(ua, "Linux"):
		os = "Linux"
	}
	browser := ""
	switch {
	case strings.Contains(ua, "Firefox/"):
		browser = "Firefox"
	case strings.Contains(ua, "Edg/"):
		browser = "Edge"
	case strings.Contains(ua, "Chrome/") || strings.Contains(ua, "CriOS/"):
		browser = "Chrome"
	case strings.Contains(ua, "Safari/"):
		browser = "Safari"
	}
	if browser != "" {
		return os + " · " + browser
	}
	return os
}

// ---- ceremonies ----

func (a *Auth) saveCeremony(c ceremony) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	for k, v := range a.ceremonies {
		if v.expires.Before(now) {
			delete(a.ceremonies, k)
		}
	}
	id := store.NewToken("")
	c.expires = now.Add(5 * time.Minute)
	a.ceremonies[id] = c
	return id
}

func (a *Auth) takeCeremony(id string) (ceremony, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, ok := a.ceremonies[id]
	delete(a.ceremonies, id)
	if !ok || c.expires.Before(time.Now()) {
		return ceremony{}, false
	}
	return c, true
}

func jsonError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

type beginResponse struct {
	Ceremony string `json:"ceremony"`
	Options  any    `json:"options"`
}

// Routes registers the /auth endpoints.
func (a *Auth) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /auth/me", a.handleMe)
	mux.HandleFunc("POST /auth/logout", a.handleLogout)
	mux.HandleFunc("POST /auth/enroll/check", a.handleEnrollCheck)
	mux.HandleFunc("POST /auth/enroll/begin", a.handleEnrollBegin)
	mux.HandleFunc("POST /auth/register/finish", a.handleRegisterFinish)
	mux.HandleFunc("POST /auth/login/begin", a.handleLoginBegin)
	mux.HandleFunc("POST /auth/login/finish", a.handleLoginFinish)
	mux.Handle("POST /auth/passkeys/begin", a.RequireSession(http.HandlerFunc(a.handleAddPasskeyBegin)))
}

func (a *Auth) handleMe(w http.ResponseWriter, r *http.Request) {
	p := a.SessionPrincipal(w, r)
	if p == nil {
		jsonError(w, http.StatusUnauthorized, "not logged in")
		return
	}
	writeJSON(w, map[string]any{"user": p.User.Name, "device": p.Device})
}

func (a *Auth) handleLogout(w http.ResponseWriter, r *http.Request) {
	if !a.sameOrigin(r) {
		jsonError(w, http.StatusForbidden, "cross-origin request")
		return
	}
	if c, err := r.Cookie(cookieName); err == nil {
		a.store.DeleteSessionToken(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: a.secure})
	writeJSON(w, map[string]bool{"ok": true})
}

type enrollReq struct {
	Token string `json:"token"`
}

func (a *Auth) handleEnrollCheck(w http.ResponseWriter, r *http.Request) {
	var req enrollReq
	json.NewDecoder(r.Body).Decode(&req)
	name, err := a.store.CheckEnrollToken(r.Context(), req.Token)
	if err != nil {
		jsonError(w, http.StatusNotFound, "this link has expired or was already used")
		return
	}
	writeJSON(w, map[string]string{"user": name})
}

func (a *Auth) beginRegistration(ctx context.Context, u *store.User, enroll string) (*beginResponse, error) {
	wu, err := a.loadUser(ctx, u)
	if err != nil {
		return nil, err
	}
	var exclude []protocol.CredentialDescriptor
	for _, c := range wu.creds {
		exclude = append(exclude, c.Descriptor())
	}
	opts, data, err := a.wa.BeginRegistration(wu,
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		webauthn.WithExclusions(exclude),
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationPreferred,
		}),
	)
	if err != nil {
		return nil, err
	}
	id := a.saveCeremony(ceremony{data: *data, userID: u.ID, enroll: enroll})
	return &beginResponse{Ceremony: id, Options: opts}, nil
}

func (a *Auth) handleEnrollBegin(w http.ResponseWriter, r *http.Request) {
	var req enrollReq
	json.NewDecoder(r.Body).Decode(&req)
	name, err := a.store.CheckEnrollToken(r.Context(), req.Token)
	if err != nil {
		jsonError(w, http.StatusNotFound, "this link has expired or was already used")
		return
	}
	u, err := a.store.EnsureUser(r.Context(), name)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	resp, err := a.beginRegistration(r.Context(), u, req.Token)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, resp)
}

func (a *Auth) handleAddPasskeyBegin(w http.ResponseWriter, r *http.Request) {
	p := FromContext(r.Context())
	resp, err := a.beginRegistration(r.Context(), p.User, "")
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, resp)
}

func (a *Auth) handleRegisterFinish(w http.ResponseWriter, r *http.Request) {
	c, ok := a.takeCeremony(r.URL.Query().Get("ceremony"))
	if !ok {
		jsonError(w, http.StatusBadRequest, "took too long, please try again")
		return
	}
	ctx := r.Context()
	// Adding a passkey to an existing account needs a session for that account;
	// enrolment needs the (still valid) enrolment token.
	if c.enroll != "" {
		if _, err := a.store.CheckEnrollToken(ctx, c.enroll); err != nil {
			jsonError(w, http.StatusBadRequest, "this link has expired or was already used")
			return
		}
	} else {
		p := a.SessionPrincipal(w, r)
		if p == nil || p.User.ID != c.userID || !a.sameOrigin(r) {
			jsonError(w, http.StatusUnauthorized, "not logged in")
			return
		}
	}
	u, err := a.store.UserByID(ctx, c.userID)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	wu, err := a.loadUser(ctx, u)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	cred, err := a.wa.FinishRegistration(wu, c.data, r)
	if err != nil {
		log.Printf("passkey registration failed: %v", describe(err))
		jsonError(w, http.StatusBadRequest, "couldn't register passkey")
		return
	}
	data, _ := json.Marshal(cred)
	name := DeviceName(r.UserAgent())
	if err := a.store.AddCredential(ctx, u.ID, cred.ID, name, data); err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if c.enroll != "" {
		a.store.ConsumeEnrollToken(ctx, c.enroll)
		if err := a.startSession(w, r, u.ID); err != nil {
			jsonError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	writeJSON(w, map[string]any{"ok": true, "user": u.Name})
}

func (a *Auth) handleLoginBegin(w http.ResponseWriter, r *http.Request) {
	opts, data, err := a.wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationPreferred))
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	id := a.saveCeremony(ceremony{data: *data})
	writeJSON(w, beginResponse{Ceremony: id, Options: opts})
}

func (a *Auth) handleLoginFinish(w http.ResponseWriter, r *http.Request) {
	c, ok := a.takeCeremony(r.URL.Query().Get("ceremony"))
	if !ok {
		jsonError(w, http.StatusBadRequest, "took too long, please try again")
		return
	}
	ctx := r.Context()
	var found *waUser
	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		u, err := a.store.UserByHandle(ctx, userHandle)
		if err != nil {
			return nil, err
		}
		found, err = a.loadUser(ctx, u)
		return found, err
	}
	_, cred, err := a.wa.FinishPasskeyLogin(handler, c.data, r)
	if err != nil || found == nil {
		log.Printf("passkey login failed: %v", describe(err))
		jsonError(w, http.StatusUnauthorized, "that passkey isn't known here")
		return
	}
	data, _ := json.Marshal(cred)
	a.store.UpdateCredential(ctx, cred.ID, data)
	if err := a.startSession(w, r, found.u.ID); err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true, "user": found.u.Name})
}

func describe(err error) string {
	var pe *protocol.Error
	if errors.As(err, &pe) {
		return fmt.Sprintf("%s: %s", pe.Details, pe.DevInfo)
	}
	return fmt.Sprint(err)
}

// CredentialIDFromHex parses a passkey id from the settings API.
func CredentialIDFromHex(s string) ([]byte, error) { return hex.DecodeString(s) }
