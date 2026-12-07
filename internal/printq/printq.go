// Package printq is the server side of printing: the print queue between
// the web app and the print helper (internal/printagent) that runs next to
// the label printer.
package printq

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/aiju/emilinventory/internal/auth"
	"github.com/aiju/emilinventory/internal/label"
	"github.com/aiju/emilinventory/internal/printproto"
	"github.com/aiju/emilinventory/internal/store"
)

const onlineWindow = printproto.PollWait + 20*time.Second

// PrinterStatus is what the helper reports (re-exported for the API).
type PrinterStatus = printproto.PrinterStatus

type Server struct {
	Store   *store.Store
	Auth    *auth.Auth
	BaseURL string

	shutdown     chan struct{}
	shutdownOnce sync.Once

	mu       sync.Mutex
	lastSeen time.Time
	version  string
	printer  PrinterStatus
	wake     chan struct{}
}

// Shutdown ends waiting long-polls, so a server restart doesn't wait for them.
func (s *Server) Shutdown() {
	s.shutdownOnce.Do(func() { close(s.shutdownCh()) })
}

func (s *Server) shutdownCh() chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shutdown == nil {
		s.shutdown = make(chan struct{})
	}
	return s.shutdown
}

func (s *Server) Routes(mux *http.ServeMux) {
	session := func(p string, h http.HandlerFunc) { mux.Handle(p, s.Auth.RequireSession(h)) }
	session("GET /api/printer", s.handleState)
	session("POST /api/print", s.handleEnqueue)
	session("GET /api/print/{id}", s.handleJob)
	mux.Handle("POST /api/agent/poll", s.requireToken(s.handlePoll))
	mux.Handle("POST /api/agent/jobs/{id}", s.requireToken(s.handleReport))

	go func() {
		for range time.Tick(15 * time.Second) {
			if err := s.Store.ExpirePrintJobs(context.Background(), time.Minute, 2*time.Minute); err != nil {
				log.Printf("print queue: %v", err)
			}
		}
	}()
}

func (s *Server) requireToken(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := s.Auth.BearerPrincipal(r)
		if p == nil {
			writeError(w, http.StatusUnauthorized, "invalid or missing access token")
			return
		}
		if p.Token.Kind != store.TokenPrinter {
			writeError(w, http.StatusForbidden, "use a printer token (Settings → Printer), not a general access token")
			return
		}
		h(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// ---- printer state ----

// State is the printer as the web app sees it.
type State struct {
	Online   bool          `json:"online"` // the print helper is connected
	LastSeen *int64        `json:"last_seen"`
	Version  string        `json:"version,omitempty"`
	Printer  PrinterStatus `json:"printer"`
	// The roll that's loaded (if the printer told us and we know it).
	Size *label.Size `json:"size"`
	// Set if the printer reported a roll we have no layout for.
	UnknownMedia string `json:"unknown_media,omitempty"`
}

func (s *Server) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := State{Online: time.Since(s.lastSeen) < onlineWindow, Version: s.version, Printer: s.printer}
	if !s.lastSeen.IsZero() {
		ms := s.lastSeen.UnixMilli()
		st.LastSeen = &ms
	}
	if st.Printer.Known {
		if sz, ok := label.SizeForMedia(st.Printer.MediaType, st.Printer.MediaWidth, st.Printer.MediaLength, st.Printer.TwoColor); ok {
			st.Size = &sz
		} else if st.Printer.MediaWidth > 0 {
			st.UnknownMedia = strconv.Itoa(st.Printer.MediaWidth) + " mm"
			if st.Printer.MediaLength > 0 {
				st.UnknownMedia += " × " + strconv.Itoa(st.Printer.MediaLength) + " mm"
			}
		}
	}
	return st
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.State())
}

// ---- web app: queue jobs ----

func (s *Server) handleEnqueue(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs      []int64 `json:"ids"`
		WithName *bool   `json:"with_name"`
		Half     bool    `json:"half"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	st := s.State()
	if !st.Online {
		writeError(w, http.StatusServiceUnavailable, "the printer helper isn't connected")
		return
	}
	if !st.Printer.Reachable {
		writeError(w, http.StatusServiceUnavailable, "the printer helper can't reach the printer: "+st.Printer.Error)
		return
	}
	if st.UnknownMedia != "" {
		writeError(w, http.StatusConflict, "the loaded roll ("+st.UnknownMedia+") isn't supported")
		return
	}
	withName := req.WithName == nil || *req.WithName
	var labels []store.PrintLabel
	for _, id := range req.IDs {
		if _, err := s.Store.Get(r.Context(), id); err != nil {
			writeError(w, http.StatusNotFound, "no item "+strconv.FormatInt(id, 10))
			return
		}
		labels = append(labels, store.PrintLabel{ItemID: id, WithName: withName, Half: req.Half})
	}
	job, err := s.Store.EnqueuePrint(r.Context(), labels)
	if err != nil {
		code := http.StatusInternalServerError
		if store.IsInvalid(err) {
			code = http.StatusUnprocessableEntity
		}
		writeError(w, code, err.Error())
		return
	}
	s.mu.Lock()
	if s.wake != nil {
		close(s.wake)
		s.wake = nil
	}
	s.mu.Unlock()
	writeJSON(w, job)
}

func (s *Server) handleJob(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	job, err := s.Store.PrintJob(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, job)
}

// ---- agent ----

func (s *Server) wakeChan() chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.wake == nil {
		s.wake = make(chan struct{})
	}
	return s.wake
}

func (s *Server) handlePoll(w http.ResponseWriter, r *http.Request) {
	var req printproto.PollRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	s.mu.Lock()
	s.lastSeen = time.Now()
	s.version = req.Version
	s.printer = req.Printer
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), printproto.PollWait)
	defer cancel()
	for {
		wake := s.wakeChan()
		job, err := s.Store.ClaimPrintJob(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if job != nil {
			s.sendJob(w, r, job)
			return
		}
		select {
		case <-wake:
		case <-s.shutdownCh():
			w.WriteHeader(http.StatusNoContent)
			return
		case <-ctx.Done():
			s.mu.Lock()
			s.lastSeen = time.Now()
			s.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
}

func (s *Server) sendJob(w http.ResponseWriter, r *http.Request, job *store.PrintJob) {
	fail := func(msg string) {
		s.Store.FinishPrintJob(r.Context(), job.ID, msg)
		w.WriteHeader(http.StatusNoContent)
	}
	st := s.State()
	sz := st.Size
	if sz == nil {
		// The printer didn't tell us what's loaded: use the roll from Settings.
		k, _ := s.Store.Setting(r.Context(), "label_size")
		if v, ok := label.SizeByKey(k); ok {
			sz = &v
		} else {
			v, _ := label.SizeByKey(label.DefaultSize)
			sz = &v
		}
	}
	out := printproto.Job{ID: job.ID, Size: sz.Key}
	for _, l := range job.Labels {
		it, err := s.Store.Get(r.Context(), l.ItemID)
		if err != nil {
			fail("item " + strconv.FormatInt(l.ItemID, 10) + " not found")
			return
		}
		name := ""
		if l.WithName {
			name = it.Name()
		}
		lsz := *sz
		if l.Half {
			// Still sent as the full label size: the helper only needs the roll.
			lsz = lsz.Half()
		}
		planes, err := label.RenderPlanes(lsz, label.QRText(s.BaseURL, it.ID), it.ID, name)
		if err != nil {
			fail(err.Error())
			return
		}
		label.ThresholdPlanes(planes)
		b, err := label.PNG(label.Composite(planes))
		if err != nil {
			fail(err.Error())
			return
		}
		out.Labels = append(out.Labels, b)
	}
	writeJSON(w, out)
}

func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var req struct {
		Error string `json:"error"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req)
	if err := s.Store.FinishPrintJob(r.Context(), id, req.Error); err != nil {
		writeError(w, http.StatusNotFound, "no such job in progress")
		return
	}
	s.mu.Lock()
	s.lastSeen = time.Now()
	s.mu.Unlock()
	writeJSON(w, map[string]bool{"ok": true})
}
