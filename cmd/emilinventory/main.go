// Command emilinventory is a small home inventory server.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/aiju/emilinventory/internal/api"
	"github.com/aiju/emilinventory/internal/auth"
	"github.com/aiju/emilinventory/internal/lookup"
	"github.com/aiju/emilinventory/internal/mcpserver"
	"github.com/aiju/emilinventory/internal/oauth"
	"github.com/aiju/emilinventory/internal/store"
	"github.com/aiju/emilinventory/web"
)

var version = "dev"

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func usage() {
	fmt.Fprintf(os.Stderr, `usage: emilinventory [flags] [command]

commands:
  serve            run the server (default)
  enroll [name]    print a one-time link for setting up a passkey (default user: emily)
  backup DIR [N]   write a database snapshot into DIR, keeping the newest N (default 14)
  version          print the version

flags (or environment variables):
`)
	flag.PrintDefaults()
}

func main() {
	dataDir := flag.String("data", env("EMILINV_DATA", "./data"), "data directory (EMILINV_DATA)")
	listen := flag.String("listen", env("EMILINV_LISTEN", "127.0.0.1:8080"), "listen address (EMILINV_LISTEN)")
	baseURL := flag.String("base-url", env("EMILINV_BASE_URL", "http://localhost:8080"), "public URL of the app (EMILINV_BASE_URL)")
	flag.Usage = usage
	flag.Parse()
	*baseURL = strings.TrimRight(*baseURL, "/")

	cmd := flag.Arg(0)
	switch cmd {
	case "", "serve":
		if err := serve(*dataDir, *listen, *baseURL); err != nil {
			log.Fatal(err)
		}
	case "enroll":
		name := flag.Arg(1)
		if name == "" {
			name = "emily"
		}
		s, err := store.Open(*dataDir)
		if err != nil {
			log.Fatal(err)
		}
		defer s.Close()
		link, err := enrollLink(s, *baseURL, name, time.Hour)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("Open this link within an hour to set up a passkey for %q:\n\n  %s\n\n", name, link)
	case "backup":
		if flag.Arg(1) == "" {
			usage()
			os.Exit(2)
		}
		keep := 14
		if n, err := strconv.Atoi(flag.Arg(2)); err == nil && n > 0 {
			keep = n
		}
		if err := backup(*dataDir, flag.Arg(1), keep); err != nil {
			log.Fatal(err)
		}
	case "version":
		fmt.Println(version)
	default:
		usage()
		os.Exit(2)
	}
}

func backup(dataDir, dir string, keep int) error {
	s, err := store.Open(dataDir)
	if err != nil {
		return err
	}
	defer s.Close()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	dst := filepath.Join(dir, "inventory-"+time.Now().Format("20060102-150405")+".db")
	if err := s.Backup(dst); err != nil {
		return err
	}
	fmt.Println("wrote", dst)
	old, _ := filepath.Glob(filepath.Join(dir, "inventory-*.db"))
	sort.Strings(old)
	for len(old) > keep {
		os.Remove(old[0])
		old = old[1:]
	}
	return nil
}

func enrollLink(s *store.Store, baseURL, name string, ttl time.Duration) (string, error) {
	t, err := s.CreateEnrollToken(context.Background(), name, ttl)
	if err != nil {
		return "", err
	}
	return baseURL + "/enroll#" + t, nil
}

func serve(dataDir, listen, baseURL string) error {
	s, err := store.Open(dataDir)
	if err != nil {
		return err
	}
	defer s.Close()

	ctx := context.Background()
	if n, err := s.UserCount(ctx); err == nil && n == 0 {
		link, err := enrollLink(s, baseURL, "emily", 24*time.Hour)
		if err != nil {
			return err
		}
		log.Printf("no users yet; set up your passkey here (valid for 24h): %s", link)
	}

	a, err := auth.New(s, baseURL)
	if err != nil {
		return err
	}
	lk := lookup.New(s)

	mux := http.NewServeMux()
	a.Routes(mux)
	(&api.API{Store: s, Auth: a, Lookup: lk, BaseURL: baseURL}).Routes(mux)
	(&oauth.Server{Store: s, Auth: a, BaseURL: baseURL}).Routes(mux)
	mcpHandler := (&mcpserver.Server{Store: s, Auth: a, Lookup: lk, BaseURL: baseURL, Version: version}).Handler()
	for _, m := range []string{"GET", "POST", "DELETE"} {
		mux.Handle(m+" /mcp", mcpHandler)
	}
	mux.HandleFunc("GET /I/{id}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/i/"+r.PathValue("id"), http.StatusFound)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok\n")) })
	mux.Handle("GET /", spa(web.Dist()))

	srv := &http.Server{
		Addr:              listen,
		Handler:           securityHeaders(logRequests(mux)),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	go func() {
		for range time.Tick(time.Hour) {
			if err := s.PruneExpired(context.Background()); err != nil {
				log.Printf("prune: %v", err)
			}
		}
	}()

	errc := make(chan error, 1)
	go func() {
		log.Printf("emilinventory %s listening on %s (%s)", version, listen, baseURL)
		errc <- srv.ListenAndServe()
	}()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-errc:
		return err
	case <-sig:
	}
	log.Printf("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// spa serves the frontend: real files where they exist, index.html otherwise.
func spa(files fs.FS) http.Handler {
	fileServer := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p != "" && p != "index.html" {
			if st, err := fs.Stat(files, p); err == nil && !st.IsDir() {
				if strings.HasPrefix(p, "assets/") {
					// Vite puts content hashes into these file names.
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				fileServer.ServeHTTP(w, r)
				return
			}
			if strings.HasPrefix(p, "assets/") || strings.HasPrefix(p, "api/") {
				http.NotFound(w, r)
				return
			}
		}
		index, err := fs.ReadFile(files, "index.html")
		if err != nil {
			http.Error(w, "frontend not built (run npm run build in web/)", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(index)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; "+
			"style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https:; media-src 'self' blob:; "+
			"connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self' https: http://localhost:* http://127.0.0.1:*")
		h.Set("Permissions-Policy", "camera=(self)")
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(sw, r)
		if strings.HasPrefix(r.URL.Path, "/assets/") || strings.HasPrefix(r.URL.Path, "/photos/") {
			return
		}
		log.Printf("%s %s %d %s", r.Method, r.URL.Path, sw.status, time.Since(start).Round(time.Millisecond))
	})
}
