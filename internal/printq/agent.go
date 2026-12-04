package printq

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/aiju/emilinventory/internal/label"
	"github.com/aiju/emilinventory/internal/ql"
)

// Agent runs next to the printer (e.g. on a NAS at home). It only makes
// outgoing connections: it long-polls the server for print jobs and sends
// them to the printer on TCP port 9100.
type Agent struct {
	Server  string // e.g. https://inv.aiju.de
	Token   string // an access token from Settings
	Printer string // printer address, e.g. 192.168.1.50
	Version string
	HTTP    *http.Client
}

func (a *Agent) Run(ctx context.Context) error {
	if a.HTTP == nil {
		a.HTTP = &http.Client{Timeout: pollWait + 30*time.Second}
	}
	a.Server = strings.TrimRight(a.Server, "/")
	log.Printf("print helper %s: server %s, printer %s", a.Version, a.Server, a.Printer)
	backoff := time.Second
	lastProblem := ""
	for ctx.Err() == nil {
		st := a.printerStatus(ctx)
		problem := st.Error
		if st.Known && len(st.Errors) > 0 {
			problem = "printer reports: " + strings.Join(st.Errors, ", ")
		}
		if problem != lastProblem {
			if problem != "" {
				log.Printf("%s", problem)
			} else {
				log.Printf("printer ok (%d mm, type %#x)", st.MediaWidth, st.MediaType)
			}
			lastProblem = problem
		}
		job, err := a.poll(ctx, st)
		if err != nil {
			log.Printf("server: %v (retrying in %s)", err, backoff)
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
			}
			backoff = min(backoff*2, time.Minute)
			continue
		}
		backoff = time.Second
		if job == nil {
			continue
		}
		perr := a.print(ctx, job)
		msg := ""
		if perr != nil {
			msg = perr.Error()
			log.Printf("job %d failed: %v", job.ID, perr)
		} else {
			log.Printf("job %d: printed %d label(s) on %s", job.ID, len(job.Labels), job.Size)
		}
		if err := a.report(ctx, job.ID, msg); err != nil {
			log.Printf("reporting job %d: %v", job.ID, err)
		}
	}
	return ctx.Err()
}

func (a *Agent) printerStatus(ctx context.Context) PrinterStatus {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	s, err := ql.QueryStatus(ctx, a.Printer)
	if err != nil {
		return PrinterStatus{Error: fmt.Sprintf("can't reach the printer at %s: %v", a.Printer, err)}
	}
	ps := PrinterStatus{Reachable: true}
	if s != nil {
		ps.Known = true
		ps.MediaType, ps.MediaWidth, ps.MediaLength, ps.Errors = s.MediaType, s.MediaWidth, s.MediaLength, s.Errors
	}
	return ps
}

func (a *Agent) post(ctx context.Context, path string, body any) (*http.Response, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, "POST", a.Server+path, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.Token)
	return a.HTTP.Do(req)
}

func (a *Agent) poll(ctx context.Context, st PrinterStatus) (*JobForAgent, error) {
	resp, err := a.post(ctx, "/api/agent/poll", pollRequest{Version: a.Version, Printer: st})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNoContent:
		return nil, nil
	case http.StatusOK:
		var job JobForAgent
		if err := json.NewDecoder(resp.Body).Decode(&job); err != nil {
			return nil, err
		}
		return &job, nil
	case http.StatusUnauthorized:
		return nil, fmt.Errorf("the access token was rejected")
	default:
		return nil, fmt.Errorf("server: %s", resp.Status)
	}
}

func (a *Agent) print(ctx context.Context, job *JobForAgent) error {
	sz, ok := label.SizeByKey(job.Size)
	if !ok {
		return fmt.Errorf("unknown label size %q (is the helper outdated?)", job.Size)
	}
	var imgs []*image.Gray
	for _, b := range job.Labels {
		im, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			return fmt.Errorf("bad label image: %w", err)
		}
		g, ok := im.(*image.Gray)
		if !ok {
			g = image.NewGray(im.Bounds())
			draw.Draw(g, g.Bounds(), im, im.Bounds().Min, draw.Src)
		}
		imgs = append(imgs, g)
	}
	data, err := ql.Job(imgs, sz.Media, sz.Across)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(30+10*len(imgs))*time.Second)
	defer cancel()
	log.Printf("job %d: sending %d label(s) for %s to %s", job.ID, len(imgs), sz.Key, a.Printer)
	st, err := ql.Print(ctx, a.Printer, data, len(imgs), ql.Options{Logf: func(f string, args ...any) {
		log.Printf("job %d: "+f, append([]any{job.ID}, args...)...)
	}})
	if err == nil && (st == nil || st.StatusType != ql.StatusCompleted) {
		log.Printf("job %d: sent, but the printer didn't confirm printing", job.ID)
	}
	return err
}

func (a *Agent) report(ctx context.Context, id int64, msg string) error {
	resp, err := a.post(ctx, fmt.Sprintf("/api/agent/jobs/%d", id), map[string]string{"error": msg})
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("server: %s", resp.Status)
	}
	return nil
}
