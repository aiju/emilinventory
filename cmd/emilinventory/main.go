// Command emilinventory is a small home inventory server.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/aiju/emilinventory/internal/api"
	"github.com/aiju/emilinventory/internal/auth"
	"github.com/aiju/emilinventory/internal/label"
	"github.com/aiju/emilinventory/internal/lookup"
	"github.com/aiju/emilinventory/internal/mcpserver"
	"github.com/aiju/emilinventory/internal/oauth"
	"github.com/aiju/emilinventory/internal/printq"
	"github.com/aiju/emilinventory/internal/ql"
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
  print-agent      run the print helper next to the label printer (see print-agent -h)
  print-test       print a test label directly, with a log of every step (see print-test -h)
  printer-status   show the printer's status (over SNMP) including the raw status block
  version          print the version

flags (or environment variables):
`)
	flag.PrintDefaults()
}

func main() {
	dataDir := flag.String("data", env("EMILINV_DATA", "./data"), "data directory (EMILINV_DATA)")
	listen := flag.String("listen", env("EMILINV_LISTEN", "localhost:8080"), "listen address; \"localhost:PORT\" means both 127.0.0.1 and [::1] (EMILINV_LISTEN)")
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
	case "print-agent":
		if err := printAgent(flag.Args()[1:]); err != nil {
			log.Fatal(err)
		}
	case "printer-status":
		fs := flag.NewFlagSet("printer-status", flag.ExitOnError)
		printer := fs.String("printer", env("EMILINV_PRINTER", ""), "printer address (EMILINV_PRINTER)")
		fs.Parse(flag.Args()[1:])
		st, err := ql.SNMPStatus(context.Background(), *printer)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(st)
		for i := 0; i < len(st.Raw); i += 8 {
			fmt.Printf("%2d: % x\n", i, st.Raw[i:min(i+8, len(st.Raw))])
		}
	case "print-test":
		if err := printTest(flag.Args()[1:]); err != nil {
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

// printTest talks to the printer directly, for checking the setup.
func printTest(args []string) error {
	fs := flag.NewFlagSet("print-test", flag.ExitOnError)
	printer := fs.String("printer", env("EMILINV_PRINTER", ""), "printer address, e.g. 192.168.1.50 (EMILINV_PRINTER)")
	sizeKey := fs.String("size", "", "label roll if the printer doesn't say (29x90, 62x29, 62, 29, 12)")
	plain := fs.Bool("plain", false, "send like brother_ql: no waiting for status replies")
	fs.Parse(args)
	if *printer == "" {
		fs.Usage()
		return fmt.Errorf("-printer is required")
	}
	ctx := context.Background()

	log.Printf("asking %s for its status over SNMP…", *printer)
	st, err := ql.SNMPStatus(ctx, *printer)
	viaSNMP := err == nil
	if err != nil {
		log.Printf("no SNMP status (%v); asking on the print port…", err)
		if st, err = ql.QueryStatus(ctx, *printer); err != nil {
			return fmt.Errorf("can't reach the printer: %w", err)
		}
	}
	var sz label.Size
	if st == nil {
		log.Printf("the printer accepted the connection but didn't answer the status request")
	} else {
		log.Printf("printer: %s", st)
		if s, ok := label.SizeForMedia(st.MediaType, st.MediaWidth, st.MediaLength, st.TwoColor()); ok {
			sz = s
		}
	}
	if *sizeKey != "" {
		s, ok := label.SizeByKey(*sizeKey)
		if !ok {
			return fmt.Errorf("unknown size %q", *sizeKey)
		}
		sz = s
	}
	if sz.Key == "" {
		sz, _ = label.SizeByKey(label.DefaultSize)
		log.Printf("roll unknown, assuming %s (use -size to choose)", sz.Name)
	} else {
		log.Printf("printing on %s", sz.Name)
	}

	planes, err := label.RenderPlanes(sz, "HTTPS://EXAMPLE.ORG/TEST", 12345, "Test label "+time.Now().Format("15:04:05"))
	if err != nil {
		return err
	}
	label.ThresholdPlanes(planes)
	job, err := ql.Job([]ql.Page{planes}, sz.Media, sz.Across)
	if err != nil {
		return err
	}
	if viaSNMP && len(st.Errors) > 0 {
		return fmt.Errorf("the printer reports a problem, not printing: %s", strings.Join(st.Errors, ", "))
	}
	// With SNMP the outcome is checked there; the print port stays silent.
	res, err := ql.Print(ctx, *printer, job, 1, ql.Options{Plain: *plain || viaSNMP, Logf: log.Printf})
	if err != nil {
		return err
	}
	if viaSNMP {
		time.Sleep(3 * time.Second)
		after, err := ql.SNMPStatus(ctx, *printer)
		switch {
		case err != nil:
			log.Printf("sent; couldn't read the status afterwards: %v", err)
		case len(after.Errors) > 0:
			return fmt.Errorf("the printer reports: %s", strings.Join(after.Errors, ", "))
		default:
			log.Printf("sent; the printer reports no problems (%s)", after)
		}
		return nil
	}
	switch {
	case *plain:
		log.Printf("sent (plain mode: not waiting for the printer)")
	case res != nil && res.StatusType == ql.StatusCompleted:
		log.Printf("the printer reports: printing completed")
	default:
		log.Printf("sent, but the printer didn't confirm printing")
	}
	return nil
}

// printAgent runs the print helper: it fetches print jobs from the server
// and sends them to the label printer on the local network.
func printAgent(args []string) error {
	fs := flag.NewFlagSet("print-agent", flag.ExitOnError)
	server := fs.String("server", env("EMILINV_AGENT_SERVER", ""), "URL of the inventory, e.g. https://inv.aiju.de (EMILINV_AGENT_SERVER)")
	token := fs.String("token", env("EMILINV_AGENT_TOKEN", ""), "access token from Settings (EMILINV_AGENT_TOKEN)")
	printer := fs.String("printer", env("EMILINV_PRINTER", ""), "printer address, e.g. 192.168.1.50 (EMILINV_PRINTER)")
	fs.Parse(args)
	if *server == "" || *token == "" || *printer == "" {
		fs.Usage()
		return fmt.Errorf("-server, -token and -printer are required")
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	a := &printq.Agent{Server: *server, Token: *token, Printer: *printer, Version: version}
	if err := a.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		return err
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
	pq := &printq.Server{Store: s, Auth: a, BaseURL: baseURL}
	pq.Routes(mux)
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
		Handler:           securityHeaders(logRequests(mux)),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	srv.RegisterOnShutdown(pq.Shutdown)

	go func() {
		for range time.Tick(time.Hour) {
			if err := s.PruneExpired(context.Background()); err != nil {
				log.Printf("prune: %v", err)
			}
		}
	}()

	ln, err := listenAll(listen)
	if err != nil {
		return err
	}
	log.Printf("emilinventory %s listening on %s (%s)", version, ln.Addr(), baseURL)

	errc := make(chan error, 1)
	go func() {
		errc <- srv.Serve(ln)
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

// listenAll listens on addr. "localhost:PORT" listens on both the IPv4
// and IPv6 loopback addresses: browsers on macOS try ::1 first, and if
// another program holds [::1]:PORT they'd silently talk to that instead.
func listenAll(addr string) (net.Listener, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if host != "localhost" {
		return net.Listen("tcp", addr)
	}
	l4, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		return nil, err
	}
	l6, err := net.Listen("tcp6", net.JoinHostPort("::1", port))
	if err != nil {
		var se *os.SyscallError
		if errors.As(err, &se) && errors.Is(se.Err, syscall.EADDRINUSE) {
			l4.Close()
			return nil, fmt.Errorf("[::1]:%s is already used by another program (find it with: sudo lsof -nP -iTCP:%s): %w", port, port, err)
		}
		// No IPv6 on this machine: IPv4 alone is fine.
		return l4, nil
	}
	return &multiListener{ls: []net.Listener{l4, l6}, conns: make(chan net.Conn), errs: make(chan error, 2)}, nil
}

type multiListener struct {
	ls    []net.Listener
	conns chan net.Conn
	errs  chan error
	once  sync.Once
}

func (m *multiListener) start() {
	for _, l := range m.ls {
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					m.errs <- err
					return
				}
				m.conns <- c
			}
		}()
	}
}

func (m *multiListener) Accept() (net.Conn, error) {
	m.once.Do(m.start)
	select {
	case c := <-m.conns:
		return c, nil
	case err := <-m.errs:
		return nil, err
	}
}

func (m *multiListener) Close() error {
	var first error
	for _, l := range m.ls {
		if err := l.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (m *multiListener) Addr() net.Addr { return multiAddr{m.ls} }

type multiAddr struct{ ls []net.Listener }

func (multiAddr) Network() string { return "tcp" }
func (a multiAddr) String() string {
	var s []string
	for _, l := range a.ls {
		s = append(s, l.Addr().String())
	}
	return strings.Join(s, " + ")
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
