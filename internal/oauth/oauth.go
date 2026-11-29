// Package oauth is a minimal OAuth 2.1 authorization server so MCP clients
// (claude.ai, the Claude apps, Claude Code) can connect with a passkey login.
//
// Supported: authorization code + PKCE (S256), refresh tokens (rotated),
// dynamic client registration (RFC 7591) and client ID metadata documents.
package oauth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/aiju/emilinventory/internal/auth"
	"github.com/aiju/emilinventory/internal/netutil"
	"github.com/aiju/emilinventory/internal/store"
)

const accessLifetime = 8 * time.Hour

type Server struct {
	Store   *store.Store
	Auth    *auth.Auth
	BaseURL string

	cimdMu    sync.Mutex
	cimdCache map[string]cimdEntry
}

type cimdEntry struct {
	client  *store.OAuthClient
	fetched time.Time
}

func (s *Server) resource() string { return strings.TrimRight(s.BaseURL, "/") + "/mcp" }

func (s *Server) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /.well-known/oauth-protected-resource", s.protectedResource)
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", s.protectedResource)
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", s.serverMetadata)
	mux.HandleFunc("GET /.well-known/openid-configuration", s.serverMetadata)
	mux.HandleFunc("OPTIONS /oauth/", cors(func(w http.ResponseWriter, r *http.Request) {}))
	mux.HandleFunc("POST /oauth/register", cors(s.register))
	mux.HandleFunc("POST /oauth/token", cors(s.token))
	mux.HandleFunc("GET /oauth/authorize", s.authorize)
	mux.HandleFunc("POST /oauth/authorize", s.authorizeDecision)
}

func cors(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, MCP-Protocol-Version")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		h(w, r)
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func oauthError(w http.ResponseWriter, code int, errCode, desc string) {
	writeJSON(w, code, map[string]string{"error": errCode, "error_description": desc})
}

func (s *Server) protectedResource(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	writeJSON(w, 200, map[string]any{
		"resource":                 s.resource(),
		"authorization_servers":    []string{s.BaseURL},
		"bearer_methods_supported": []string{"header"},
		"scopes_supported":         []string{"inventory"},
		"resource_name":            "emilinventory",
	})
}

func (s *Server) serverMetadata(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	writeJSON(w, 200, map[string]any{
		"issuer":                                         s.BaseURL,
		"authorization_endpoint":                         s.BaseURL + "/oauth/authorize",
		"token_endpoint":                                 s.BaseURL + "/oauth/token",
		"registration_endpoint":                          s.BaseURL + "/oauth/register",
		"response_types_supported":                       []string{"code"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":               []string{"S256"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"scopes_supported":                               []string{"inventory", "offline_access"},
		"client_id_metadata_document_supported":          true,
		"authorization_response_iss_parameter_supported": true,
	})
}

// ---- clients ----

func isLoopback(u *url.URL) bool {
	h := u.Hostname()
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func validRedirect(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Fragment != "" || u.Host == "" {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	return u.Scheme == "http" && isLoopback(u)
}

// redirectAllowed compares a requested redirect URI to a registered one,
// ignoring the port for loopback addresses (RFC 8252 §7.3).
func redirectAllowed(registered []string, requested string) bool {
	ru, err := url.Parse(requested)
	if err != nil {
		return false
	}
	for _, reg := range registered {
		if reg == requested {
			return true
		}
		gu, err := url.Parse(reg)
		if err != nil {
			continue
		}
		if isLoopback(gu) && isLoopback(ru) && gu.Scheme == ru.Scheme &&
			gu.Hostname() == ru.Hostname() && gu.Path == ru.Path && gu.RawQuery == ru.RawQuery {
			return true
		}
	}
	return false
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ClientName   string   `json:"client_name"`
		RedirectURIs []string `json:"redirect_uris"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		oauthError(w, 400, "invalid_client_metadata", "bad JSON")
		return
	}
	if len(req.RedirectURIs) == 0 || len(req.RedirectURIs) > 10 {
		oauthError(w, 400, "invalid_redirect_uri", "need 1-10 redirect_uris")
		return
	}
	for _, u := range req.RedirectURIs {
		if !validRedirect(u) {
			oauthError(w, 400, "invalid_redirect_uri", "redirect URIs must be https or loopback http: "+u)
			return
		}
	}
	name := strings.TrimSpace(req.ClientName)
	if name == "" {
		name = "MCP client"
	}
	if len(name) > 100 {
		name = name[:100]
	}
	c, err := s.Store.RegisterOAuthClient(r.Context(), name, req.RedirectURIs)
	if err != nil {
		oauthError(w, 500, "server_error", err.Error())
		return
	}
	writeJSON(w, 201, map[string]any{
		"client_id":                  c.ClientID,
		"client_name":                c.Name,
		"redirect_uris":              c.RedirectURIs,
		"token_endpoint_auth_method": "none",
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"client_id_issued_at":        time.Now().Unix(),
	})
}

var cimdClient = &http.Client{Timeout: 5 * time.Second, Transport: netutil.PublicOnlyTransport()}

// client resolves a client_id: either one registered here, or an https URL
// pointing at a client ID metadata document.
func (s *Server) client(ctx context.Context, id string) (*store.OAuthClient, error) {
	if !strings.HasPrefix(id, "https://") {
		return s.Store.OAuthClient(ctx, id)
	}
	s.cimdMu.Lock()
	if s.cimdCache == nil {
		s.cimdCache = map[string]cimdEntry{}
	}
	if e, ok := s.cimdCache[id]; ok && time.Since(e.fetched) < 10*time.Minute {
		s.cimdMu.Unlock()
		return e.client, nil
	}
	s.cimdMu.Unlock()

	u, err := url.Parse(id)
	if err != nil || u.Path == "" || u.Path == "/" {
		return nil, errors.New("client_id URL must have a path")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", id, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := cimdClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("client metadata: %s", resp.Status)
	}
	var doc struct {
		ClientID     string   `json:"client_id"`
		ClientName   string   `json:"client_name"`
		RedirectURIs []string `json:"redirect_uris"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 5<<10)).Decode(&doc); err != nil {
		return nil, fmt.Errorf("client metadata: %w", err)
	}
	if doc.ClientID != id {
		return nil, errors.New("client metadata client_id mismatch")
	}
	var redirects []string
	for _, r := range doc.RedirectURIs {
		ru, err := url.Parse(r)
		if err != nil || !validRedirect(r) {
			continue
		}
		// Non-loopback redirects must live on the client's own origin, or
		// be claude.ai's (which hosts the documents for its own clients).
		if !isLoopback(ru) && ru.Host != u.Host {
			continue
		}
		redirects = append(redirects, r)
	}
	c := &store.OAuthClient{ClientID: id, Name: doc.ClientName, RedirectURIs: redirects}
	s.cimdMu.Lock()
	s.cimdCache[id] = cimdEntry{client: c, fetched: time.Now()}
	s.cimdMu.Unlock()
	return c, nil
}

// displayName is what the consent page shows. For metadata documents the
// host is what's trustworthy, not the self-declared name.
func displayName(c *store.OAuthClient, redirect string) (name, host string) {
	if strings.HasPrefix(c.ClientID, "https://") {
		u, _ := url.Parse(c.ClientID)
		host = u.Host
	} else if ru, err := url.Parse(redirect); err == nil {
		host = ru.Hostname()
	}
	name = c.Name
	if name == "" {
		name = host
	}
	return name, host
}

// ---- authorize ----

type authReq struct {
	ClientID, RedirectURI, State, Challenge, Resource, Scope string
}

func parseAuthReq(v url.Values) (authReq, string) {
	a := authReq{
		ClientID:    v.Get("client_id"),
		RedirectURI: v.Get("redirect_uri"),
		State:       v.Get("state"),
		Challenge:   v.Get("code_challenge"),
		Resource:    v.Get("resource"),
		Scope:       v.Get("scope"),
	}
	switch {
	case a.ClientID == "":
		return a, "missing client_id"
	case a.RedirectURI == "":
		return a, "missing redirect_uri"
	}
	return a, ""
}

func (s *Server) redirectError(w http.ResponseWriter, r *http.Request, a authReq, code, desc string) {
	u, _ := url.Parse(a.RedirectURI)
	q := u.Query()
	q.Set("error", code)
	q.Set("error_description", desc)
	if a.State != "" {
		q.Set("state", a.State)
	}
	q.Set("iss", s.BaseURL)
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

// checkAuthReq validates the request; on failure it has already responded.
func (s *Server) checkAuthReq(w http.ResponseWriter, r *http.Request, v url.Values) (*authReq, *store.OAuthClient, bool) {
	a, problem := parseAuthReq(v)
	if problem != "" {
		page(w, 400, "Can't connect", problem, nil)
		return nil, nil, false
	}
	c, err := s.client(r.Context(), a.ClientID)
	if err != nil {
		log.Printf("oauth: client %q: %v", a.ClientID, err)
		page(w, 400, "Can't connect", "Unknown client. Try removing and re-adding the connector.", nil)
		return nil, nil, false
	}
	if !redirectAllowed(c.RedirectURIs, a.RedirectURI) {
		page(w, 400, "Can't connect", "The redirect address isn't registered for this client.", nil)
		return nil, nil, false
	}
	// From here on errors go back to the client.
	if v.Get("response_type") != "code" {
		s.redirectError(w, r, a, "unsupported_response_type", "only code is supported")
		return nil, nil, false
	}
	if a.Challenge == "" || v.Get("code_challenge_method") != "S256" {
		s.redirectError(w, r, a, "invalid_request", "PKCE with S256 is required")
		return nil, nil, false
	}
	if a.Resource != "" && strings.TrimRight(a.Resource, "/") != s.resource() && strings.TrimRight(a.Resource, "/") != s.BaseURL {
		s.redirectError(w, r, a, "invalid_target", "unknown resource")
		return nil, nil, false
	}
	return &a, c, true
}

func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	a, c, ok := s.checkAuthReq(w, r, r.URL.Query())
	if !ok {
		return
	}
	p := s.Auth.SessionPrincipal(w, r)
	if p == nil {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return
	}
	name, host := displayName(c, a.RedirectURI)
	page(w, 200, "Connect "+name+"?", "", &consent{
		Name:   name,
		Host:   host,
		User:   p.User.Name,
		Params: r.URL.Query(),
	})
}

func (s *Server) authorizeDecision(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		page(w, 400, "Can't connect", "Bad request.", nil)
		return
	}
	// CSRF: the decision must come from our own consent page.
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		page(w, 403, "Can't connect", "Cross-site request refused.", nil)
		return
	} else if site == "" {
		if o := r.Header.Get("Origin"); o != "" && o != s.BaseURL {
			page(w, 403, "Can't connect", "Cross-site request refused.", nil)
			return
		}
	}
	p := s.Auth.SessionPrincipal(w, r)
	if p == nil {
		page(w, 401, "Not logged in", "Please start again from the app you're connecting.", nil)
		return
	}
	a, c, ok := s.checkAuthReq(w, r, r.PostForm)
	if !ok {
		return
	}
	if r.PostForm.Get("decision") != "allow" {
		s.redirectError(w, r, *a, "access_denied", "the user declined")
		return
	}
	name, _ := displayName(c, a.RedirectURI)
	grant, err := s.Store.CreateOAuthGrant(r.Context(), p.User.ID, c.ClientID, name)
	if err != nil {
		page(w, 500, "Something went wrong", err.Error(), nil)
		return
	}
	code, err := s.Store.CreateOAuthCode(r.Context(), store.OAuthCode{
		GrantID: grant, RedirectURI: a.RedirectURI, CodeChallenge: a.Challenge, Resource: a.Resource,
	})
	if err != nil {
		page(w, 500, "Something went wrong", err.Error(), nil)
		return
	}
	u, _ := url.Parse(a.RedirectURI)
	q := u.Query()
	q.Set("code", code)
	if a.State != "" {
		q.Set("state", a.State)
	}
	q.Set("iss", s.BaseURL)
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

// ---- token ----

func pkceOK(verifier, challenge string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	got := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(got), []byte(challenge)) == 1
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		oauthError(w, 400, "invalid_request", "bad form")
		return
	}
	f := r.PostForm
	ctx := r.Context()
	var grantID string
	switch f.Get("grant_type") {
	case "authorization_code":
		code, err := s.Store.ConsumeOAuthCode(ctx, f.Get("code"))
		if err != nil {
			oauthError(w, 400, "invalid_grant", "unknown or expired code")
			return
		}
		g, err := s.Store.OAuthGrant(ctx, code.GrantID)
		if err != nil {
			oauthError(w, 400, "invalid_grant", "grant revoked")
			return
		}
		if f.Get("client_id") != "" && f.Get("client_id") != g.ClientID {
			oauthError(w, 400, "invalid_grant", "client mismatch")
			return
		}
		if f.Get("redirect_uri") != code.RedirectURI {
			oauthError(w, 400, "invalid_grant", "redirect_uri mismatch")
			return
		}
		if !pkceOK(f.Get("code_verifier"), code.CodeChallenge) {
			oauthError(w, 400, "invalid_grant", "PKCE verification failed")
			return
		}
		grantID = g.ID
	case "refresh_token":
		gid, err := s.Store.ConsumeOAuthRefresh(ctx, f.Get("refresh_token"))
		if err != nil {
			oauthError(w, 400, "invalid_grant", "unknown or expired refresh token")
			return
		}
		g, err := s.Store.OAuthGrant(ctx, gid)
		if err != nil {
			oauthError(w, 400, "invalid_grant", "grant revoked")
			return
		}
		if f.Get("client_id") != "" && f.Get("client_id") != g.ClientID {
			oauthError(w, 400, "invalid_grant", "client mismatch")
			return
		}
		grantID = g.ID
	default:
		oauthError(w, 400, "unsupported_grant_type", "use authorization_code or refresh_token")
		return
	}
	s.issue(w, r, grantID)
}

func (s *Server) issue(w http.ResponseWriter, r *http.Request, grantID string) {
	ctx := r.Context()
	g, err := s.Store.OAuthGrant(ctx, grantID)
	if err != nil {
		oauthError(w, 400, "invalid_grant", "grant revoked")
		return
	}
	exp := time.Now().Add(accessLifetime).UnixMilli()
	access, err := s.Store.CreateAPIToken(ctx, store.APIToken{
		UserID: g.UserID, Name: g.ClientName, Kind: "oauth", ClientID: &g.ClientID, GrantID: &g.ID, ExpiresAt: &exp,
	})
	if err != nil {
		oauthError(w, 500, "server_error", err.Error())
		return
	}
	refresh, err := s.Store.CreateOAuthRefresh(ctx, g.ID)
	if err != nil {
		oauthError(w, 500, "server_error", err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{
		"access_token":  access,
		"token_type":    "Bearer",
		"expires_in":    int(accessLifetime.Seconds()),
		"refresh_token": refresh,
		"scope":         "inventory",
	})
}

// ---- pages ----

type consent struct {
	Name, Host, User string
	Params           url.Values
}

type pageData struct {
	Title, Message string
	Consent        *consent
}

var pageTmpl = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<style>
:root { --bg:#f6f5f2; --fg:#1b1b1a; --muted:#6c6a66; --line:#dcd9d3; --accent:#c2410c; --card:#fff; }
@media (prefers-color-scheme: dark) { :root { --bg:#141413; --fg:#ecebe8; --muted:#9b9891; --line:#2f2e2b; --accent:#f07a3a; --card:#1d1c1b; } }
* { box-sizing: border-box; }
body { margin:0; background:var(--bg); color:var(--fg); font:16px/1.45 -apple-system, BlinkMacSystemFont, "Segoe UI", system-ui, sans-serif; }
main { max-width: 26rem; margin: 12vh auto 0; padding: 0 16px; }
h1 { font-size: 1.35rem; margin: 0 0 .75rem; font-weight: 650; letter-spacing: -0.01em; }
p { color: var(--muted); margin: 0 0 1rem; }
b { color: var(--fg); font-weight: 600; }
.mark { font: 600 .8rem/1 ui-monospace, "SF Mono", Menlo, monospace; color: var(--muted); letter-spacing: .04em; margin-bottom: 2rem; }
.row { display:flex; gap:.5rem; margin-top: 1.5rem; }
button { flex:1; font: inherit; font-weight: 600; padding: .75rem 1rem; border-radius: 8px; border: 1px solid var(--line); background: var(--card); color: var(--fg); cursor: pointer; }
button.primary { background: var(--fg); color: var(--bg); border-color: var(--fg); }
</style></head>
<body><main>
<div class="mark">EMILINVENTORY</div>
<h1>{{.Title}}</h1>
{{if .Message}}<p>{{.Message}}</p>{{end}}
{{with .Consent}}
<p><b>{{.Name}}</b>{{if .Host}} ({{.Host}}){{end}} wants to read and change your inventory. Changes it makes are recorded in the history.</p>
<p>Signed in as <b>{{.User}}</b>. You can disconnect it any time in Settings.</p>
<form method="post" action="/oauth/authorize">
{{range $k, $vs := .Params}}{{range $vs}}<input type="hidden" name="{{$k}}" value="{{.}}">{{end}}{{end}}
<div class="row">
<button type="submit" name="decision" value="deny">Cancel</button>
<button type="submit" name="decision" value="allow" class="primary">Allow</button>
</div>
</form>
{{end}}
</main></body></html>`))

func page(w http.ResponseWriter, code int, title, msg string, c *consent) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	if err := pageTmpl.Execute(w, pageData{Title: title, Message: msg, Consent: c}); err != nil {
		log.Printf("oauth page: %v", err)
	}
}
