// Package lookup finds product information for barcodes in public databases.
package lookup

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/aiju/emilinventory/internal/netutil"
	"github.com/aiju/emilinventory/internal/store"
)

// Result is a suggestion for a new item, from some public database.
type Result struct {
	Source      string `json:"source"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	ImageURL    string `json:"image_url,omitempty"`

	// For books, finish() puts the name in quotes after "Book" and builds the
	// description from these,
	// so that authors can come from a different source than the rest.
	authors []string
	details []string // publisher, year, pages, …
	isBook  bool
}

func book(source, name string, authors []string, details ...string) *Result {
	return &Result{Source: source, Name: name, authors: authors, details: details, isBook: true}
}

// cleanAuthors drops empty names and catalogue clutter like life dates.
func cleanAuthors(names []string) []string {
	var out []string
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n != "" && !strings.ContainsAny(n, "0123456789") {
			out = append(out, n)
		}
	}
	return out
}

func (r *Result) merge(others []*Result) {
	if !r.isBook {
		return
	}
	for _, o := range others {
		if len(r.authors) == 0 && len(o.authors) > 0 {
			r.authors = o.authors
		}
		if r.ImageURL == "" && o.ImageURL != "" {
			r.ImageURL = o.ImageURL
		}
	}
}

func (r *Result) finish() {
	if !r.isBook {
		return
	}
	r.Name = `Book "` + r.Name + `"`
	by := ""
	if len(r.authors) > 0 {
		by = "by " + strings.Join(r.authors, ", ")
	}
	r.Description = joinNonEmpty(" · ", append([]string{by}, r.details...)...)
}

type Client struct {
	store  *store.Store
	http   *http.Client
	images *http.Client
	// Base URLs, overridable in tests.
	OpenLibrary, GoogleBooks, UPCItemDB, OpenBD, NDL string
	Facts                                            []string
}

const userAgent = "emilinventory/1.0 (home inventory)"

func New(s *store.Store) *Client {
	return &Client{
		store:       s,
		http:        &http.Client{Timeout: 8 * time.Second},
		images:      &http.Client{Timeout: 15 * time.Second, Transport: netutil.PublicOnlyTransport()},
		OpenLibrary: "https://openlibrary.org",
		GoogleBooks: "https://www.googleapis.com",
		UPCItemDB:   "https://api.upcitemdb.com",
		OpenBD:      "https://api.openbd.jp",
		NDL:         "https://ndlsearch.ndl.go.jp",
		Facts: []string{
			"https://world.openfoodfacts.org",
			"https://world.openproductsfacts.org",
			"https://world.openbeautyfacts.org",
			"https://world.openpetfoodfacts.org",
		},
	}
}

const cacheVersion = "v3:"

type cached struct {
	Result *Result `json:"result"`
}

// Lookup returns a suggestion for the given (normalised) barcode, or nil.
// Results, including misses, are cached.
func (c *Client) Lookup(ctx context.Context, code string) (*Result, error) {
	code = store.NormalizeBarcode(code)
	// The version in the key retires cached results when the sources change.
	cacheKey := cacheVersion + code
	if b, ok, err := c.store.CachedLookup(ctx, cacheKey, 30*24*time.Hour); err == nil && ok {
		var cr cached
		if json.Unmarshal(b, &cr) == nil {
			return cr.Result, nil
		}
	}
	var sources []func(context.Context, string) (*Result, error)
	switch {
	case store.IsISBN(code) && strings.HasPrefix(code, "9784"):
		// Japanese books: the publishers' own data (openBD) and the National
		// Diet Library know them much better than Open Library does.
		sources = append(sources, c.openBD, c.ndl, c.openLibrary, c.googleBooks)
	case store.IsISBN(code):
		sources = append(sources, c.openLibrary, c.googleBooks, c.ndl)
	default:
		for _, base := range c.Facts {
			sources = append(sources, c.facts(base))
		}
		sources = append(sources, c.upcItemDB)
	}
	// Query everything in parallel, take the first hit in priority order.
	type answer struct {
		r   *Result
		err error
	}
	chans := make([]chan answer, len(sources))
	for i, src := range sources {
		chans[i] = make(chan answer, 1)
		go func() {
			r, err := src(ctx, code)
			chans[i] <- answer{r, err}
		}()
	}
	var res *Result
	failed := false
	next := len(chans) // the sources after the one that answered
	for i, ch := range chans {
		a := <-ch
		if a.err != nil {
			log.Printf("barcode lookup %s: %v", code, a.err)
			failed = true
		}
		if a.r != nil && a.r.Name != "" {
			res = a.r
			next = i + 1
			break
		}
	}
	// Book databases differ in what they know: fill in authors and a cover
	// from the other answers that arrive shortly after.
	if res != nil && store.IsISBN(code) {
		var others []*Result
		wait := time.After(2 * time.Second)
	collect:
		for _, ch := range chans[next:] {
			select {
			case a := <-ch:
				if a.r != nil {
					others = append(others, a.r)
				}
			case <-wait:
				break collect
			}
		}
		res.merge(others)
	}
	if res != nil {
		res.finish()
	}
	// Don't cache misses that might be due to an outage.
	if res != nil || !failed {
		b, _ := json.Marshal(cached{Result: res})
		c.store.CacheLookup(ctx, cacheKey, b)
	}
	return res, nil
}

func (c *Client) getJSON(ctx context.Context, u string, v any) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("%s: %s", u, resp.Status)
	}
	return true, json.NewDecoder(resp.Body).Decode(v)
}

func joinNonEmpty(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

func (c *Client) openLibrary(ctx context.Context, isbn string) (*Result, error) {
	var resp map[string]struct {
		Title    string `json:"title"`
		Subtitle string `json:"subtitle"`
		Authors  []struct {
			Name string `json:"name"`
		} `json:"authors"`
		Publishers []struct {
			Name string `json:"name"`
		} `json:"publishers"`
		PublishDate string `json:"publish_date"`
		Pages       int    `json:"number_of_pages"`
		Cover       struct {
			Large  string `json:"large"`
			Medium string `json:"medium"`
		} `json:"cover"`
	}
	u := c.OpenLibrary + "/api/books?format=json&jscmd=data&bibkeys=ISBN:" + url.QueryEscape(isbn)
	if ok, err := c.getJSON(ctx, u, &resp); !ok || err != nil {
		return nil, err
	}
	b, ok := resp["ISBN:"+isbn]
	if !ok || b.Title == "" {
		return nil, nil
	}
	var authors, pubs []string
	for _, a := range b.Authors {
		authors = append(authors, a.Name)
	}
	for _, p := range b.Publishers {
		pubs = append(pubs, p.Name)
	}
	pages := ""
	if b.Pages > 0 {
		pages = fmt.Sprintf("%d pages", b.Pages)
	}
	r := book("Open Library", joinNonEmpty(": ", b.Title, b.Subtitle), cleanAuthors(authors),
		strings.Join(pubs, ", "), b.PublishDate, pages, "ISBN "+isbn)
	r.ImageURL = firstNonEmpty(b.Cover.Large, b.Cover.Medium)
	return r, nil
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

func (c *Client) googleBooks(ctx context.Context, isbn string) (*Result, error) {
	var resp struct {
		Items []struct {
			VolumeInfo struct {
				Title         string   `json:"title"`
				Subtitle      string   `json:"subtitle"`
				Authors       []string `json:"authors"`
				Publisher     string   `json:"publisher"`
				PublishedDate string   `json:"publishedDate"`
				ImageLinks    struct {
					Thumbnail string `json:"thumbnail"`
				} `json:"imageLinks"`
			} `json:"volumeInfo"`
		} `json:"items"`
	}
	if ok, err := c.getJSON(ctx, c.GoogleBooks+"/books/v1/volumes?q=isbn:"+url.QueryEscape(isbn), &resp); !ok || err != nil {
		return nil, err
	}
	if len(resp.Items) == 0 {
		return nil, nil
	}
	v := resp.Items[0].VolumeInfo
	r := book("Google Books", joinNonEmpty(": ", v.Title, v.Subtitle), cleanAuthors(v.Authors),
		v.Publisher, v.PublishedDate, "ISBN "+isbn)
	r.ImageURL = strings.Replace(v.ImageLinks.Thumbnail, "http://", "https://", 1)
	return r, nil
}

// facts queries one of the Open Food/Products/Beauty Facts databases.
func (c *Client) facts(base string) func(context.Context, string) (*Result, error) {
	return func(ctx context.Context, code string) (*Result, error) {
		var resp struct {
			Status  int `json:"status"`
			Product struct {
				Name        string `json:"product_name"`
				NameEN      string `json:"product_name_en"`
				GenericName string `json:"generic_name"`
				Brands      string `json:"brands"`
				Quantity    string `json:"quantity"`
				Image       string `json:"image_front_url"`
				Image2      string `json:"image_url"`
			} `json:"product"`
		}
		u := base + "/api/v2/product/" + url.PathEscape(code) +
			".json?fields=product_name,product_name_en,generic_name,brands,quantity,image_front_url,image_url"
		if ok, err := c.getJSON(ctx, u, &resp); !ok || err != nil {
			return nil, err
		}
		p := resp.Product
		name := firstNonEmpty(p.NameEN, p.Name)
		if resp.Status != 1 || name == "" {
			return nil, nil
		}
		brand := strings.TrimSpace(strings.Split(p.Brands, ",")[0])
		if brand != "" && !strings.Contains(strings.ToLower(name), strings.ToLower(brand)) {
			name = brand + " " + name
		}
		src := strings.TrimPrefix(base, "https://world.")
		return &Result{
			Source:      src,
			Name:        name,
			Description: joinNonEmpty(" · ", p.GenericName, p.Quantity),
			ImageURL:    firstNonEmpty(p.Image, p.Image2),
		}, nil
	}
}

func (c *Client) upcItemDB(ctx context.Context, code string) (*Result, error) {
	var resp struct {
		Items []struct {
			Title       string   `json:"title"`
			Brand       string   `json:"brand"`
			Description string   `json:"description"`
			Images      []string `json:"images"`
		} `json:"items"`
	}
	if ok, err := c.getJSON(ctx, c.UPCItemDB+"/prod/trial/lookup?upc="+url.QueryEscape(code), &resp); !ok || err != nil {
		return nil, err
	}
	if len(resp.Items) == 0 {
		return nil, nil
	}
	it := resp.Items[0]
	desc := it.Description
	if len(desc) > 400 {
		desc = desc[:400] + "…"
	}
	img := ""
	for _, i := range it.Images {
		if strings.HasPrefix(i, "https://") {
			img = i
			break
		}
	}
	return &Result{Source: "UPCitemdb", Name: it.Title, Description: desc, ImageURL: img}, nil
}

// FetchImage downloads an image (for using a lookup's picture as item photo).
func (c *Client) FetchImage(ctx context.Context, u string) (*http.Response, error) {
	pu, err := url.Parse(u)
	if err != nil || (pu.Scheme != "https" && pu.Scheme != "http") {
		return nil, fmt.Errorf("bad image url")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.images.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("image: %s", resp.Status)
	}
	return resp, nil
}

// openBD: bibliographic data from Japanese publishers (api.openbd.jp).
func (c *Client) openBD(ctx context.Context, isbn string) (*Result, error) {
	var resp []*struct {
		Summary struct {
			Title     string `json:"title"`
			Volume    string `json:"volume"`
			Series    string `json:"series"`
			Publisher string `json:"publisher"`
			Pubdate   string `json:"pubdate"`
			Cover     string `json:"cover"`
			Author    string `json:"author"`
		} `json:"summary"`
	}
	if ok, err := c.getJSON(ctx, c.OpenBD+"/v1/get?isbn="+url.QueryEscape(isbn), &resp); !ok || err != nil {
		return nil, err
	}
	if len(resp) == 0 || resp[0] == nil || resp[0].Summary.Title == "" {
		return nil, nil
	}
	sm := resp[0].Summary
	year := sm.Pubdate
	if len(year) >= 4 {
		year = year[:4]
	}
	// openBD's author field is loosely formatted ("夏目,漱石,1867-1916");
	// only use it when it looks like plain names, else the NDL's are used.
	var authors []string
	if a := strings.TrimSpace(sm.Author); a != "" && !strings.ContainsAny(a, ",0123456789") {
		authors = strings.Fields(strings.NewReplacer("／著", "", "／訳", " ", "／編", "", "／絵", "").Replace(a))
	}
	r := book("openBD", sm.Title, authors, joinNonEmpty(" ", sm.Series, sm.Volume), sm.Publisher, year, "ISBN "+isbn)
	r.ImageURL = sm.Cover
	return r, nil
}

// ndl: the National Diet Library's catalogue (ndlsearch.ndl.go.jp), which
// has practically every Japanese book.
func (c *Client) ndl(ctx context.Context, isbn string) (*Result, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", c.NDL+"/api/opensearch?cnt=5&isbn="+url.QueryEscape(isbn), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ndl: %s", resp.Status)
	}
	var feed struct {
		Items []struct {
			Title     string   `xml:"http://purl.org/dc/elements/1.1/ title"`
			Creators  []string `xml:"http://purl.org/dc/elements/1.1/ creator"`
			Publisher string   `xml:"http://purl.org/dc/elements/1.1/ publisher"`
			Date      string   `xml:"http://purl.org/dc/elements/1.1/ date"`
		} `xml:"channel>item"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&feed); err != nil {
		return nil, fmt.Errorf("ndl: %w", err)
	}
	for _, it := range feed.Items {
		if it.Title == "" {
			continue
		}
		var names []string
		for _, cr := range it.Creators {
			names = append(names, personName(cr))
		}
		return book("National Diet Library", it.Title, cleanAuthors(names), it.Publisher, it.Date, "ISBN "+isbn), nil
	}
	return nil, nil
}

// personName turns catalogue names ("松田, 緑", "Doe, Jane") into the usual
// order ("松田緑", "Jane Doe").
func personName(s string) string {
	family, given, ok := strings.Cut(s, ",")
	if !ok {
		return strings.TrimSpace(s)
	}
	family, given = strings.TrimSpace(family), strings.TrimSpace(given)
	if given == "" {
		return family
	}
	if hasCJK(family) {
		return family + given
	}
	return given + " " + family
}

func hasCJK(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
			return true
		}
	}
	return false
}
