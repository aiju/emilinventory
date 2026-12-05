// Package mcpserver exposes the inventory to Claude (and other MCP clients).
package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	iauth "github.com/aiju/emilinventory/internal/auth"
	"github.com/aiju/emilinventory/internal/lookup"
	"github.com/aiju/emilinventory/internal/store"
)

type Server struct {
	Store   *store.Store
	Auth    *iauth.Auth
	Lookup  *lookup.Client
	BaseURL string
	Version string
}

const instructions = `This is a home inventory. Every thing has a 5-digit ID: containers usually 10000-10999, items 11000 and up. Things are either items or containers; containers hold items and other containers (rooms, shelves, boxes, bags...), so every thing has a location path like "Flat › Office › Shelf 2 › Blue box".

The most common question is "where is my X?": use search_items (it matches parts of words in names, descriptions and notes) and answer with the location path. If nothing matches, try shorter or alternative words before concluding it isn't recorded.

When adding things, put them in a container if the user says where they are (search for the container first). Keep names short and recognisable, and put details in description or notes. Every change is recorded in the item's history with you as the author, so don't hesitate to fix mistakes.`

func (s *Server) Handler() http.Handler {
	base := strings.TrimRight(s.BaseURL, "/")
	srv := mcp.NewServer(&mcp.Implementation{
		Name:       "emilinventory",
		Title:      "Inventory",
		Version:    s.Version,
		WebsiteURL: base,
		// Clients that show an icon for the connector would otherwise guess
		// one from the domain (and may end up with aiju.de's).
		Icons: []mcp.Icon{
			{Source: base + "/favicon.svg", MIMEType: "image/svg+xml", Sizes: []string{"any"}},
			{Source: base + "/icon-192.png", MIMEType: "image/png", Sizes: []string{"192x192"}},
			{Source: base + "/favicon-32.png", MIMEType: "image/png", Sizes: []string{"32x32"}},
		},
	}, &mcp.ServerOptions{
		Instructions: instructions,
	})
	s.addTools(srv)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{
		SessionTimeout: 30 * time.Minute,
		// The SDK's own DNS rebinding check rejects every request that
		// reaches us on 127.0.0.1 with a non-localhost Host header, i.e.
		// everything coming through a reverse proxy or Tailscale. We check
		// the Host against our configured address instead.
		DisableLocalhostProtection: true,
	})
	return s.checkHost(auth.RequireBearerToken(s.verify, &auth.RequireBearerTokenOptions{
		ResourceMetadataURL:    base + "/.well-known/oauth-protected-resource/mcp",
		AllowMissingExpiration: true,
	})(h))
}

func isLoopbackName(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// checkHost only lets through requests addressed to our public host name or
// a loopback name. (DNS rebinding attacks use the attacker's own domain.)
func (s *Server) checkHost(next http.Handler) http.Handler {
	u, err := url.Parse(s.BaseURL)
	if err != nil {
		panic(err)
	}
	want := u.Hostname()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(r.Host); err == nil {
			host = h
		}
		host = strings.TrimSuffix(strings.ToLower(host), ".")
		if host != strings.ToLower(want) && !isLoopbackName(host) {
			http.Error(w, fmt.Sprintf("Forbidden: this server is %s, not %q", want, r.Host), http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) verify(ctx context.Context, token string, r *http.Request) (*auth.TokenInfo, error) {
	r2 := r.Clone(ctx)
	r2.Header.Set("Authorization", "Bearer "+token)
	p := s.Auth.BearerPrincipal(r2)
	if p == nil || p.Token.Kind == store.TokenPrinter {
		return nil, auth.ErrInvalidToken // printer tokens can only fetch print jobs
	}
	ti := &auth.TokenInfo{
		UserID: fmt.Sprint(p.User.ID),
		Extra:  map[string]any{"actor": p.Actor()},
	}
	if p.Token.ExpiresAt != nil {
		ti.Expiration = time.UnixMilli(*p.Token.ExpiresAt)
	}
	return ti, nil
}

func actor(req *mcp.CallToolRequest) string {
	if req.Extra != nil && req.Extra.TokenInfo != nil {
		if a, ok := req.Extra.TokenInfo.Extra["actor"].(string); ok {
			return a
		}
	}
	return "mcp"
}

// ---- formatting ----

func where(it *store.Item) string {
	if len(it.Path) == 0 {
		return "no location"
	}
	return "in " + it.PathString()
}

func line(it *store.Item) string {
	kind := ""
	if it.IsContainer() {
		kind = fmt.Sprintf(" [container, %d inside]", it.ChildCount)
	}
	return fmt.Sprintf("%d · %s%s — %s", it.ID, nameQty(it), kind, where(it))
}

// nameQty is the name with the quantity, if there is one: "AA batteries ×12".
func nameQty(it *store.Item) string {
	if n, ok := it.Quantity(); ok {
		return fmt.Sprintf("%s ×%d", it.Name(), n)
	}
	return it.Name()
}

func lines(items []*store.Item) string {
	if len(items) == 0 {
		return "(nothing)"
	}
	var b strings.Builder
	for _, it := range items {
		b.WriteString(line(it))
		b.WriteByte('\n')
	}
	return b.String()
}

func (s *Server) detail(ctx context.Context, it *store.Item) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "ID: %d\nKind: %s\nLocation: %s\n", it.ID, it.Kind, where(it))
	if it.ParentID != nil {
		fmt.Fprintf(&b, "Container ID: %d\n", *it.ParentID)
	}
	if it.DeletedAt != nil {
		fmt.Fprintf(&b, "DELETED (in trash) since %s\n", time.UnixMilli(*it.DeletedAt).Format(time.DateTime))
	}
	for _, f := range store.Fields {
		if v, ok := it.Fields[f.Key]; ok && v != nil {
			val := fmt.Sprint(v)
			if strings.Contains(val, "\n") {
				val = "\n  " + strings.ReplaceAll(val, "\n", "\n  ")
			}
			fmt.Fprintf(&b, "%s: %s\n", f.Label, val)
		}
	}
	if len(it.Barcodes) > 0 {
		var codes []string
		for _, bc := range it.Barcodes {
			codes = append(codes, bc.Code)
		}
		fmt.Fprintf(&b, "Barcodes: %s\n", strings.Join(codes, ", "))
	}
	fmt.Fprintf(&b, "Photos: %d\n", len(it.Photos))
	fmt.Fprintf(&b, "Last changed: %s (revision %d)\n", time.UnixMilli(it.UpdatedAt).Format(time.DateTime), it.Rev)
	fmt.Fprintf(&b, "Link: %s/i/%d\n", strings.TrimRight(s.BaseURL, "/"), it.ID)
	if it.IsContainer() && it.DeletedAt == nil {
		kids, err := s.Store.Children(ctx, it.ID)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "\nContents (%d):\n", len(kids))
		for _, k := range kids {
			kind := ""
			if k.IsContainer() {
				kind = fmt.Sprintf(" [container, %d inside]", k.ChildCount)
			}
			fmt.Fprintf(&b, "  %d · %s%s\n", k.ID, nameQty(k), kind)
		}
	}
	return b.String(), nil
}

func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

// toolErr turns user-facing errors into tool errors the model can read.
func toolErr(err error) (*mcp.CallToolResult, any, error) {
	msg := err.Error()
	switch {
	case errors.Is(err, store.ErrNotFound):
		msg = "not found"
	case store.IsInvalid(err), errors.Is(err, store.ErrConflict):
	default:
		msg = "internal error: " + msg
	}
	r := text(msg)
	r.IsError = true
	return r, nil, nil
}

func fieldsHelp() string {
	var parts []string
	for _, f := range store.Fields {
		p := f.Key + " (" + string(f.Type)
		if f.Required {
			p += ", required"
		}
		p += ")"
		if f.Hint != "" {
			p += ": " + f.Hint
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, "; ")
}

// ---- tools ----

type searchIn struct {
	Query string `json:"query" jsonschema:"words to look for; each word must appear (substring match, case-insensitive). Also accepts an item ID or a barcode."`
	Kind  string `json:"kind,omitempty" jsonschema:"restrict to 'item' or 'container'"`
	Limit int    `json:"limit,omitempty" jsonschema:"max results (default 30)"`
}

type idIn struct {
	ID int64 `json:"id" jsonschema:"the 5-digit item ID"`
}

type getIn struct {
	ID            int64 `json:"id" jsonschema:"the 5-digit item ID"`
	IncludePhotos bool  `json:"include_photos,omitempty" jsonschema:"also return the item's photos (as small thumbnails)"`
}

type createIn struct {
	Kind     string         `json:"kind,omitempty" jsonschema:"'item' (default) or 'container'"`
	ParentID *int64         `json:"parent_id,omitempty" jsonschema:"ID of the container to put it in; omit for no location"`
	Fields   map[string]any `json:"fields"`
	Barcodes []string       `json:"barcodes,omitempty" jsonschema:"product barcodes (EAN/UPC/ISBN) printed on the item"`
}

type updateIn struct {
	ID       int64          `json:"id" jsonschema:"the 5-digit item ID"`
	Fields   map[string]any `json:"fields,omitempty"`
	Kind     string         `json:"kind,omitempty" jsonschema:"change to 'item' or 'container' (only empty containers can become items)"`
	Barcodes *[]string      `json:"barcodes,omitempty" jsonschema:"replaces the full list of barcodes"`
}

type moveIn struct {
	IDs      []int64 `json:"ids" jsonschema:"IDs of the things to move"`
	ParentID *int64  `json:"parent_id" jsonschema:"ID of the destination container, or null to remove from any container"`
}

type deleteIn struct {
	ID       int64  `json:"id" jsonschema:"the 5-digit item ID"`
	Contents string `json:"contents,omitempty" jsonschema:"for non-empty containers: 'move_up' moves the contents into the parent container, 'recursive' deletes them too"`
}

type photoIn struct {
	ID  int64  `json:"id" jsonschema:"the 5-digit item ID"`
	URL string `json:"url" jsonschema:"https URL of a JPEG/PNG/WebP image"`
}

type barcodeIn struct {
	Code string `json:"code" jsonschema:"the barcode digits (EAN-13, UPC, ISBN...)"`
}

type activityIn struct {
	Limit int `json:"limit,omitempty" jsonschema:"number of changes (default 30)"`
}

func ptr[T any](v T) *T { return &v }

func (s *Server) addTools(srv *mcp.Server) {
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	mcp.AddTool(srv, &mcp.Tool{Name: "search_items", Annotations: ro,
		Description: "Find things by name, description or notes and show where they are."},
		func(ctx context.Context, req *mcp.CallToolRequest, in searchIn) (*mcp.CallToolResult, any, error) {
			if in.Limit == 0 {
				in.Limit = 30
			}
			res, err := s.Store.Search(ctx, in.Query, store.SearchOpts{Kind: in.Kind, Limit: in.Limit})
			if err != nil {
				return toolErr(err)
			}
			return text(fmt.Sprintf("%d result(s):\n%s", len(res), lines(res))), nil, nil
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "get_item", Annotations: ro,
		Description: "Show everything about one thing: fields, location, barcodes and (for containers) contents."},
		func(ctx context.Context, req *mcp.CallToolRequest, in getIn) (*mcp.CallToolResult, any, error) {
			it, err := s.Store.Get(ctx, in.ID)
			if err != nil {
				return toolErr(err)
			}
			d, err := s.detail(ctx, it)
			if err != nil {
				return toolErr(err)
			}
			res := text(d)
			if in.IncludePhotos {
				for _, p := range it.Photos {
					path, err := s.Store.PhotoPath(p.ID, true)
					if err != nil {
						continue
					}
					b, err := os.ReadFile(path)
					if err != nil {
						continue
					}
					res.Content = append(res.Content, &mcp.ImageContent{MIMEType: "image/jpeg", Data: b})
				}
			}
			return res, nil, nil
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "list_top_level", Annotations: ro,
		Description: "List the things that aren't inside anything (usually rooms or places, plus items without a location)."},
		func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
			res, err := s.Store.TopLevel(ctx)
			if err != nil {
				return toolErr(err)
			}
			return text(lines(res)), nil, nil
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "create_item",
		Description: "Add a new item or container. Fields: " + fieldsHelp() + ". Returns the new ID."},
		func(ctx context.Context, req *mcp.CallToolRequest, in createIn) (*mcp.CallToolResult, any, error) {
			var bcs []store.Barcode
			for _, c := range in.Barcodes {
				bcs = append(bcs, store.Barcode{Code: c})
			}
			it, err := s.Store.Create(ctx, actor(req), store.NewItem{Kind: in.Kind, ParentID: in.ParentID, Fields: in.Fields, Barcodes: bcs})
			if err != nil {
				return toolErr(err)
			}
			return text("Created " + line(it)), nil, nil
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "update_item",
		Description: "Change fields, kind or barcodes of a thing. Only the given fields change; set a field to \"\" to clear it. Fields: " + fieldsHelp() + ". To change the location use move_items."},
		func(ctx context.Context, req *mcp.CallToolRequest, in updateIn) (*mcp.CallToolResult, any, error) {
			p := store.Patch{Fields: in.Fields}
			if in.Kind != "" {
				p.Kind = &in.Kind
			}
			if in.Barcodes != nil {
				bcs := []store.Barcode{}
				for _, c := range *in.Barcodes {
					bcs = append(bcs, store.Barcode{Code: c})
				}
				p.Barcodes = &bcs
			}
			it, err := s.Store.Update(ctx, actor(req), in.ID, p)
			if err != nil {
				return toolErr(err)
			}
			d, _ := s.detail(ctx, it)
			return text("Updated.\n" + d), nil, nil
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "move_items",
		Description: "Put one or more things into a container (or take them out of any container with parent_id null)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in moveIn) (*mcp.CallToolResult, any, error) {
			var b strings.Builder
			failed := false
			for _, id := range in.IDs {
				it, _, err := s.Store.Move(ctx, actor(req), id, in.ParentID)
				if err != nil {
					failed = true
					msg := err.Error()
					if errors.Is(err, store.ErrNotFound) {
						msg = "not found"
					}
					fmt.Fprintf(&b, "%d: FAILED: %s\n", id, msg)
					continue
				}
				fmt.Fprintf(&b, "%s\n", line(it))
			}
			r := text(b.String())
			r.IsError = failed && len(in.IDs) == 1
			return r, nil, nil
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "delete_item", Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(true)},
		Description: "Move a thing to the trash (it can be restored, and its ID is never reused)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in deleteIn) (*mcp.CallToolResult, any, error) {
			if err := s.Store.Delete(ctx, actor(req), in.ID, store.DeleteMode(in.Contents)); err != nil {
				return toolErr(err)
			}
			return text(fmt.Sprintf("Moved %d to the trash.", in.ID)), nil, nil
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "restore_item",
		Description: "Bring a thing back from the trash (with whatever was deleted along with it)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in idIn) (*mcp.CallToolResult, any, error) {
			it, err := s.Store.Restore(ctx, actor(req), in.ID)
			if err != nil {
				return toolErr(err)
			}
			return text("Restored " + line(it)), nil, nil
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "item_history", Annotations: ro,
		Description: "Show the full change history of a thing: who changed what, and where it was moved from/to."},
		func(ctx context.Context, req *mcp.CallToolRequest, in idIn) (*mcp.CallToolResult, any, error) {
			hs, err := s.Store.History(ctx, in.ID)
			if err != nil {
				return toolErr(err)
			}
			return text(s.formatHistory(ctx, hs, false)), nil, nil
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "recent_activity", Annotations: ro,
		Description: "Show the most recent changes across the whole inventory."},
		func(ctx context.Context, req *mcp.CallToolRequest, in activityIn) (*mcp.CallToolResult, any, error) {
			if in.Limit <= 0 || in.Limit > 200 {
				in.Limit = 30
			}
			hs, err := s.Store.RecentHistory(ctx, in.Limit)
			if err != nil {
				return toolErr(err)
			}
			return text(s.formatHistory(ctx, hs, true)), nil, nil
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "add_photo_from_url",
		Description: "Download an image and add it as a photo of a thing."},
		func(ctx context.Context, req *mcp.CallToolRequest, in photoIn) (*mcp.CallToolResult, any, error) {
			resp, err := s.Lookup.FetchImage(ctx, in.URL)
			if err != nil {
				return toolErr(&store.InvalidError{Msg: "couldn't download image: " + err.Error()})
			}
			defer resp.Body.Close()
			if _, err := s.Store.AddPhoto(ctx, actor(req), in.ID, resp.Body); err != nil {
				return toolErr(err)
			}
			return text("Photo added."), nil, nil
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "lookup_barcode", Annotations: ro,
		Description: "Find things carrying a product barcode; if there are none, look the barcode up in public product/book databases."},
		func(ctx context.Context, req *mcp.CallToolRequest, in barcodeIn) (*mcp.CallToolResult, any, error) {
			code := store.NormalizeBarcode(in.Code)
			items, err := s.Store.FindByBarcode(ctx, code)
			if err != nil {
				return toolErr(err)
			}
			var b strings.Builder
			fmt.Fprintf(&b, "Barcode %s\nIn inventory:\n%s", code, lines(items))
			if len(items) == 0 {
				sug, _ := s.Lookup.Lookup(ctx, code)
				if sug == nil {
					b.WriteString("\nNot found in public databases either.")
				} else {
					fmt.Fprintf(&b, "\nPublic database (%s):\nName: %s\nDescription: %s\nImage: %s\n", sug.Source, sug.Name, sug.Description, sug.ImageURL)
				}
			}
			return text(b.String()), nil, nil
		})
}

func (s *Server) formatHistory(ctx context.Context, hs []store.HistoryEntry, withItem bool) string {
	if len(hs) == 0 {
		return "(no history)"
	}
	var ids []int64
	for _, h := range hs {
		ids = append(ids, h.ItemID)
		if h.Changes.Parent != nil {
			for _, v := range []any{h.Changes.Parent.Old, h.Changes.Parent.New} {
				if f, ok := v.(float64); ok {
					ids = append(ids, int64(f))
				}
			}
		}
	}
	names, _ := s.Store.NamesOf(ctx, ids)
	place := func(v any) string {
		if f, ok := v.(float64); ok {
			return fmt.Sprintf("%s (%d)", names[int64(f)], int64(f))
		}
		return "nowhere"
	}
	var b strings.Builder
	for _, h := range hs {
		fmt.Fprintf(&b, "%s by %s: ", time.UnixMilli(h.At).Format(time.DateTime), h.Actor)
		if withItem {
			fmt.Fprintf(&b, "[%d %s] ", h.ItemID, names[h.ItemID])
		}
		b.WriteString(h.Op)
		c := h.Changes
		for k, ch := range c.Fields {
			fmt.Fprintf(&b, "; %s: %q → %q", k, orEmpty(ch.Old), orEmpty(ch.New))
		}
		if c.Kind != nil && h.Op != "create" {
			fmt.Fprintf(&b, "; kind: %v → %v", c.Kind.Old, c.Kind.New)
		}
		if c.Parent != nil {
			fmt.Fprintf(&b, "; location: %s → %s", place(c.Parent.Old), place(c.Parent.New))
		}
		if c.Barcodes != nil {
			fmt.Fprintf(&b, "; barcodes: %v → %v", c.Barcodes.Old, c.Barcodes.New)
		}
		if c.Photo != "" {
			fmt.Fprintf(&b, "; photo %s", c.Photo)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func orEmpty(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}
