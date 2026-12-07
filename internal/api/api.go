// Package api is the JSON API used by the web UI.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/aiju/emilinventory/internal/auth"
	"github.com/aiju/emilinventory/internal/label"
	"github.com/aiju/emilinventory/internal/lookup"
	"github.com/aiju/emilinventory/internal/store"
)

type API struct {
	Store   *store.Store
	Auth    *auth.Auth
	Lookup  *lookup.Client
	BaseURL string
}

func (a *API) Routes(mux *http.ServeMux) {
	h := func(pattern string, fn func(http.ResponseWriter, *http.Request) (any, error)) {
		mux.Handle(pattern, a.Auth.RequireSession(handler(fn)))
	}
	h("GET /api/config", a.config)
	h("GET /api/items/{id}", a.getItem)
	h("POST /api/items", a.createItem)
	h("PATCH /api/items/{id}", a.updateItem)
	h("POST /api/items/{id}/move", a.moveItem)
	h("DELETE /api/items/{id}", a.deleteItem)
	h("POST /api/items/{id}/restore", a.restoreItem)
	h("GET /api/items/{id}/children", a.children)
	h("GET /api/items/{id}/history", a.history)
	h("POST /api/items/{id}/photos", a.addPhoto)
	h("POST /api/items/{id}/photos/from-url", a.addPhotoFromURL)
	h("PUT /api/items/{id}/photos", a.reorderPhotos)
	h("DELETE /api/photos/{pid}", a.deletePhoto)
	h("GET /api/search", a.search)
	h("GET /api/top", a.topLevel)
	h("GET /api/recent", a.recent)
	h("GET /api/trash", a.trash)
	h("GET /api/containers", a.containers)
	h("GET /api/activity", a.activity)
	h("GET /api/barcode/{code}", a.barcode)

	h("GET /api/settings", a.getSettings)
	h("PUT /api/settings/label-size", a.setLabelSize)
	h("DELETE /api/settings/sessions/{id}", a.deleteSession)
	h("DELETE /api/settings/passkeys/{id}", a.deletePasskey)
	h("PATCH /api/settings/passkeys/{id}", a.renamePasskey)
	h("POST /api/settings/tokens", a.createToken)
	h("DELETE /api/settings/tokens/{id}", a.deleteToken)
	h("DELETE /api/settings/grants/{id}", a.revokeGrant)

	mux.Handle("GET /photos/{file}", a.Auth.RequireSession(http.HandlerFunc(a.servePhoto)))
	mux.Handle("GET /api/items/{id}/label.png", a.Auth.RequireSession(http.HandlerFunc(a.labelPNG)))
	mux.Handle("GET /api/items/{id}/label.pdf", a.Auth.RequireSession(http.HandlerFunc(a.labelPDF)))
}

type httpError struct {
	code int
	msg  string
}

func (e *httpError) Error() string { return e.msg }

func badRequest(format string, args ...any) error {
	return &httpError{http.StatusBadRequest, fmt.Sprintf(format, args...)}
}

func handler(fn func(http.ResponseWriter, *http.Request) (any, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v, err := fn(w, r)
		if err != nil {
			writeError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if v == nil {
			v = map[string]bool{"ok": true}
		}
		json.NewEncoder(w).Encode(v)
	})
}

func writeError(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	msg := "something went wrong"
	var he *httpError
	switch {
	case errors.As(err, &he):
		code, msg = he.code, he.msg
	case errors.Is(err, store.ErrNotFound):
		code, msg = http.StatusNotFound, "not found"
	case errors.Is(err, store.ErrConflict):
		code, msg = http.StatusConflict, err.Error()
	case store.IsInvalid(err):
		code, msg = http.StatusUnprocessableEntity, err.Error()
	default:
		log.Printf("error: %v", err)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, store.ErrNotFound
	}
	return id, nil
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		return badRequest("bad request body: %v", err)
	}
	return nil
}

func actor(r *http.Request) string { return auth.FromContext(r.Context()).Actor() }

// fixNumbers turns json.Number values into float64 for the store.
func fixNumbers(m map[string]any) {
	for k, v := range m {
		if n, ok := v.(json.Number); ok {
			f, _ := n.Float64()
			m[k] = f
		}
	}
}

func (a *API) config(w http.ResponseWriter, r *http.Request) (any, error) {
	p := auth.FromContext(r.Context())
	size, err := a.labelSize(r.Context())
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"user":        p.User.Name,
		"base_url":    a.BaseURL,
		"fields":      store.Fields,
		"label_sizes": label.Sizes,
		"label_size":  size.Key,
	}, nil
}

func (a *API) getItem(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return a.Store.Get(r.Context(), id)
}

func (a *API) createItem(w http.ResponseWriter, r *http.Request) (any, error) {
	var in store.NewItem
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	fixNumbers(in.Fields)
	return a.Store.Create(r.Context(), actor(r), in)
}

func (a *API) updateItem(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var p store.Patch
	if err := decode(r, &p); err != nil {
		return nil, err
	}
	fixNumbers(p.Fields)
	return a.Store.Update(r.Context(), actor(r), id, p)
}

func (a *API) moveItem(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var req struct {
		ParentID *int64 `json:"parent_id"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	it, prev, err := a.Store.Move(r.Context(), actor(r), id, req.ParentID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"item": it, "previous_parent_id": prev}, nil
}

func (a *API) deleteItem(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return nil, a.Store.Delete(r.Context(), actor(r), id, store.DeleteMode(r.URL.Query().Get("contents")))
}

func (a *API) restoreItem(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return a.Store.Restore(r.Context(), actor(r), id)
}

func (a *API) children(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return a.Store.Children(r.Context(), id)
}

type historyView struct {
	store.HistoryEntry
	ItemName string           `json:"item_name,omitempty"`
	Names    map[int64]string `json:"names"`
}

// withNames attaches the names of items referenced by moves.
func (a *API) withNames(ctx context.Context, hs []store.HistoryEntry, itemNames bool) ([]historyView, error) {
	var ids []int64
	for _, h := range hs {
		if itemNames {
			ids = append(ids, h.ItemID)
		}
		if h.Changes.Parent != nil {
			for _, v := range []any{h.Changes.Parent.Old, h.Changes.Parent.New} {
				if f, ok := v.(float64); ok {
					ids = append(ids, int64(f))
				}
			}
		}
	}
	names, err := a.Store.NamesOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]historyView, 0, len(hs))
	for _, h := range hs {
		v := historyView{HistoryEntry: h, Names: map[int64]string{}}
		if itemNames {
			v.ItemName = names[h.ItemID]
		}
		if h.Changes.Parent != nil {
			for _, x := range []any{h.Changes.Parent.Old, h.Changes.Parent.New} {
				if f, ok := x.(float64); ok {
					v.Names[int64(f)] = names[int64(f)]
				}
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func (a *API) history(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	hs, err := a.Store.History(r.Context(), id)
	if err != nil {
		return nil, err
	}
	return a.withNames(r.Context(), hs, false)
}

func (a *API) activity(w http.ResponseWriter, r *http.Request) (any, error) {
	hs, err := a.Store.RecentHistory(r.Context(), 100)
	if err != nil {
		return nil, err
	}
	return a.withNames(r.Context(), hs, true)
}

func (a *API) addPhoto(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	r.Body = http.MaxBytesReader(w, r.Body, 40<<20)
	return a.Store.AddPhoto(r.Context(), actor(r), id, r.Body)
}

func (a *API) addPhotoFromURL(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var req struct {
		URL string `json:"url"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	resp, err := a.Lookup.FetchImage(ctx, req.URL)
	if err != nil {
		return nil, badRequest("couldn't download image: %v", err)
	}
	defer resp.Body.Close()
	return a.Store.AddPhoto(r.Context(), actor(r), id, resp.Body)
}

func (a *API) reorderPhotos(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var req struct {
		Order []string `json:"order"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	return nil, a.Store.ReorderPhotos(r.Context(), actor(r), id, req.Order)
}

func (a *API) deletePhoto(w http.ResponseWriter, r *http.Request) (any, error) {
	return nil, a.Store.DeletePhoto(r.Context(), actor(r), r.PathValue("pid"))
}

func (a *API) servePhoto(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	id, thumb := strings.CutSuffix(file, ".t.jpg")
	if !thumb {
		var ok bool
		if id, ok = strings.CutSuffix(file, ".jpg"); !ok {
			http.NotFound(w, r)
			return
		}
	}
	p, err := a.Store.PhotoPath(id, thumb)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	// Photo files never change, so they can be cached forever.
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeFile(w, r, p)
}

func (a *API) search(w http.ResponseWriter, r *http.Request) (any, error) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	return a.Store.Search(r.Context(), q.Get("q"), store.SearchOpts{Kind: q.Get("kind"), Limit: limit})
}

func (a *API) topLevel(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.Store.TopLevel(r.Context())
}

func (a *API) recent(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.Store.Recent(r.Context(), 20)
}

func (a *API) trash(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.Store.Trash(r.Context())
}

func (a *API) containers(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.Store.Containers(r.Context())
}

// barcode returns the items carrying a barcode and, if there are none,
// a suggestion from public databases.
func (a *API) barcode(w http.ResponseWriter, r *http.Request) (any, error) {
	code := store.NormalizeBarcode(r.PathValue("code"))
	items, err := a.Store.FindByBarcode(r.Context(), code)
	if err != nil {
		return nil, err
	}
	resp := map[string]any{"code": code, "items": items, "suggestion": nil}
	if len(items) == 0 || r.URL.Query().Get("lookup") == "1" {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		sug, err := a.Lookup.Lookup(ctx, code)
		if err != nil {
			log.Printf("lookup %s: %v", code, err)
		}
		resp["suggestion"] = sug
	}
	return resp, nil
}

// ---- labels ----

func (a *API) labelSize(ctx context.Context) (label.Size, error) {
	k, err := a.Store.Setting(ctx, "label_size")
	if err != nil {
		return label.Size{}, err
	}
	if sz, ok := label.SizeByKey(k); ok {
		return sz, nil
	}
	sz, _ := label.SizeByKey(label.DefaultSize)
	return sz, nil
}

func (a *API) renderLabel(w http.ResponseWriter, r *http.Request) (*label.Size, []byte, bool) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return nil, nil, false
	}
	it, err := a.Store.Get(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return nil, nil, false
	}
	sz, err := a.labelSize(r.Context())
	if err != nil {
		writeError(w, err)
		return nil, nil, false
	}
	if k := r.URL.Query().Get("size"); k != "" {
		if s, ok := label.SizeByKey(k); ok {
			sz = s
		}
	}
	if r.URL.Query().Get("half") == "1" {
		sz = sz.Half()
	}
	name := it.Name()
	if r.URL.Query().Get("name") == "0" {
		name = ""
	}
	planes, err := label.RenderPlanes(sz, label.QRText(a.BaseURL, id), id, name)
	if err != nil {
		writeError(w, err)
		return nil, nil, false
	}
	label.ThresholdPlanes(planes)
	if strings.HasSuffix(r.URL.Path, ".pdf") {
		// The system print dialog path is black only.
		img, err := label.Render(sz, label.QRText(a.BaseURL, id), id, name)
		if err != nil {
			writeError(w, err)
			return nil, nil, false
		}
		label.Threshold(img)
		return &sz, label.PDF(img, sz), true
	}
	b, err := label.PNG(label.Composite(planes))
	if err != nil {
		writeError(w, err)
		return nil, nil, false
	}
	return &sz, b, true
}

func (a *API) labelPNG(w http.ResponseWriter, r *http.Request) {
	if _, b, ok := a.renderLabel(w, r); ok {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(b)
	}
}

func (a *API) labelPDF(w http.ResponseWriter, r *http.Request) {
	if _, b, ok := a.renderLabel(w, r); ok {
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="label-%s.pdf"`, r.PathValue("id")))
		w.Header().Set("Cache-Control", "no-store")
		w.Write(b)
	}
}

// ---- settings ----

func (a *API) getSettings(w http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	p := auth.FromContext(ctx)
	sessions, err := a.Store.Sessions(ctx, p.User.ID)
	if err != nil {
		return nil, err
	}
	for i := range sessions {
		sessions[i].Current = sessions[i].ID == p.SessionID
	}
	passkeys, err := a.Store.Credentials(ctx, p.User.ID)
	if err != nil {
		return nil, err
	}
	tokens, err := a.Store.UserAPITokens(ctx, p.User.ID)
	if err != nil {
		return nil, err
	}
	grants, err := a.Store.OAuthGrants(ctx, p.User.ID)
	if err != nil {
		return nil, err
	}
	size, err := a.labelSize(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"sessions":   sessions,
		"passkeys":   passkeys,
		"tokens":     tokens,
		"grants":     grants,
		"label_size": size.Key,
		"mcp_url":    strings.TrimRight(a.BaseURL, "/") + "/mcp",
	}, nil
}

func (a *API) setLabelSize(w http.ResponseWriter, r *http.Request) (any, error) {
	var req struct {
		Size string `json:"size"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	if _, ok := label.SizeByKey(req.Size); !ok {
		return nil, badRequest("unknown label size")
	}
	return nil, a.Store.SetSetting(r.Context(), "label_size", req.Size)
}

func (a *API) deleteSession(w http.ResponseWriter, r *http.Request) (any, error) {
	p := auth.FromContext(r.Context())
	return nil, a.Store.DeleteSession(r.Context(), p.User.ID, r.PathValue("id"))
}

func (a *API) deletePasskey(w http.ResponseWriter, r *http.Request) (any, error) {
	p := auth.FromContext(r.Context())
	id, err := auth.CredentialIDFromHex(r.PathValue("id"))
	if err != nil {
		return nil, store.ErrNotFound
	}
	return nil, a.Store.DeleteCredential(r.Context(), p.User.ID, id)
}

func (a *API) renamePasskey(w http.ResponseWriter, r *http.Request) (any, error) {
	p := auth.FromContext(r.Context())
	id, err := auth.CredentialIDFromHex(r.PathValue("id"))
	if err != nil {
		return nil, store.ErrNotFound
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 100 {
		return nil, badRequest("bad name")
	}
	return nil, a.Store.RenameCredential(r.Context(), p.User.ID, id, name)
}

func (a *API) createToken(w http.ResponseWriter, r *http.Request) (any, error) {
	p := auth.FromContext(r.Context())
	var req struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 100 {
		return nil, badRequest("give the token a name")
	}
	kind := store.TokenManual
	if req.Kind == store.TokenPrinter {
		kind = store.TokenPrinter
	}
	t, err := a.Store.CreateAPIToken(r.Context(), store.APIToken{UserID: p.User.ID, Name: name, Kind: kind})
	if err != nil {
		return nil, err
	}
	return map[string]string{"token": t, "kind": kind}, nil
}

func (a *API) deleteToken(w http.ResponseWriter, r *http.Request) (any, error) {
	p := auth.FromContext(r.Context())
	return nil, a.Store.DeleteAPIToken(r.Context(), p.User.ID, r.PathValue("id"))
}

func (a *API) revokeGrant(w http.ResponseWriter, r *http.Request) (any, error) {
	p := auth.FromContext(r.Context())
	return nil, a.Store.RevokeOAuthGrant(r.Context(), p.User.ID, r.PathValue("id"))
}
