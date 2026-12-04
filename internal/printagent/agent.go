// Package printagent is the print helper: it runs next to the label printer
// (e.g. on a NAS at home), fetches print jobs from the server and prints
// them. It doesn't depend on the server's code, so it builds small
// (cmd/inventory-printer).
package printagent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/aiju/emilinventory/internal/label"
	"github.com/aiju/emilinventory/internal/printproto"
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

	// Cached printer state: the printer is left alone between jobs except
	// for an occasional check (see printerStatus).
	status    printproto.PrinterStatus
	checked   time.Time
	noSNMP    bool // the printer doesn't answer SNMP status requests
	silent    bool // ... nor status requests on the print port
	askedOnce bool
}

// How often to check on the printer when idle: status over SNMP is cheap
// (it's what Brother's own software polls); without it, only a bare
// connection check, and rarely.
const (
	snmpCheckEvery    = time.Minute
	printerCheckEvery = 5 * time.Minute
)

func toPrinterStatus(s *ql.Status) printproto.PrinterStatus {
	return printproto.PrinterStatus{Reachable: true, Known: true, MediaType: s.MediaType, MediaWidth: s.MediaWidth,
		MediaLength: s.MediaLength, TwoColor: s.TwoColor(), Errors: s.Errors}
}

func (a *Agent) Run(ctx context.Context) error {
	if a.HTTP == nil {
		a.HTTP = &http.Client{Timeout: printproto.PollWait + 30*time.Second}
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
			a.checked = time.Time{} // look at the printer again before the next poll
		} else {
			a.status.Reachable, a.status.Error = true, ""
			log.Printf("job %d: done (%d label(s) on %s)", job.ID, len(job.Labels), job.Size)
		}
		if err := a.report(ctx, job.ID, msg); err != nil {
			log.Printf("reporting job %d: %v", job.ID, err)
		}
	}
	return ctx.Err()
}

// printerStatus returns what we know about the printer, checking at most
// every few minutes. Some printers (like the QL-810W over the network)
// never answer status requests; those only get a bare connection check, so
// the helper doesn't pester them with unanswered requests all day.
func (a *Agent) printerStatus(ctx context.Context) printproto.PrinterStatus {
	every := printerCheckEvery
	if !a.noSNMP {
		every = snmpCheckEvery
	}
	if !a.checked.IsZero() && time.Since(a.checked) < every {
		return a.status
	}
	a.checked = time.Now()
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if !a.noSNMP {
		s, err := ql.SNMPStatus(ctx, a.Printer)
		if err == nil {
			if !a.askedOnce {
				log.Printf("printer status via SNMP: %s", s)
				a.askedOnce = true
			}
			a.status = toPrinterStatus(s)
			return a.status
		}
		log.Printf("no printer status over SNMP (%v); falling back to the print port", err)
		a.noSNMP = true
	}
	if a.silent {
		if err := ql.Ping(ctx, a.Printer); err != nil {
			a.status = printproto.PrinterStatus{Error: fmt.Sprintf("can't reach the printer at %s: %v", a.Printer, err)}
		} else {
			a.status = printproto.PrinterStatus{Reachable: true}
		}
		return a.status
	}
	s, err := ql.QueryStatus(ctx, a.Printer)
	if err != nil {
		a.status = printproto.PrinterStatus{Error: fmt.Sprintf("can't reach the printer at %s: %v", a.Printer, err)}
		return a.status
	}
	a.status = printproto.PrinterStatus{Reachable: true}
	if s == nil {
		if !a.askedOnce {
			log.Printf("the printer doesn't answer status requests; the loaded roll is taken from Settings")
		}
		a.silent = true
	} else {
		a.status = toPrinterStatus(s)
	}
	a.askedOnce = true
	return a.status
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

func (a *Agent) poll(ctx context.Context, st printproto.PrinterStatus) (*printproto.Job, error) {
	resp, err := a.post(ctx, "/api/agent/poll", printproto.PollRequest{Version: a.Version, Printer: st})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNoContent:
		return nil, nil
	case http.StatusOK:
		var job printproto.Job
		if err := json.NewDecoder(resp.Body).Decode(&job); err != nil {
			return nil, err
		}
		return &job, nil
	case http.StatusUnauthorized:
		return nil, fmt.Errorf("the token was rejected (create a printer token under Settings → Printer)")
	case http.StatusForbidden:
		var e struct {
			Error string `json:"error"`
		}
		json.NewDecoder(resp.Body).Decode(&e)
		return nil, fmt.Errorf("server refused: %s", e.Error)
	default:
		return nil, fmt.Errorf("server: %s", resp.Status)
	}
}

func (a *Agent) print(ctx context.Context, job *printproto.Job) error {
	sz, ok := label.SizeByKey(job.Size)
	if !ok {
		return fmt.Errorf("unknown label size %q (is the helper outdated?)", job.Size)
	}
	var imgs []ql.Page
	for _, b := range job.Labels {
		im, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			return fmt.Errorf("bad label image: %w", err)
		}
		imgs = append(imgs, label.SplitComposite(im, sz.TwoColor))
	}
	data, err := ql.Job(imgs, sz.Media, sz.Across)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(30+10*len(imgs))*time.Second)
	defer cancel()
	if !a.noSNMP {
		if s, err := ql.SNMPStatus(ctx, a.Printer); err == nil {
			a.status = toPrinterStatus(s)
			if len(s.Errors) > 0 {
				return fmt.Errorf("printer reports: %s", strings.Join(s.Errors, ", "))
			}
		}
	}
	log.Printf("job %d: sending %d label(s) for %s to %s", job.ID, len(imgs), sz.Key, a.Printer)
	// A printer that never answers gets the job without waiting for replies.
	st, err := ql.Print(ctx, a.Printer, data, len(imgs), ql.Options{Plain: a.silent || !a.noSNMP, Logf: func(f string, args ...any) {
		log.Printf("job %d: "+f, append([]any{job.ID}, args...)...)
	}})
	if err != nil {
		return err
	}
	if !a.noSNMP {
		// Give the printer a moment, then see whether it ran into trouble.
		select {
		case <-time.After(time.Duration(2+len(imgs)) * time.Second):
		case <-ctx.Done():
			return ctx.Err()
		}
		if s, err := ql.SNMPStatus(ctx, a.Printer); err == nil {
			a.status = toPrinterStatus(s)
			log.Printf("job %d: printer status: %s", job.ID, s)
			if len(s.Errors) > 0 {
				return fmt.Errorf("printer reports: %s", strings.Join(s.Errors, ", "))
			}
		}
		return nil
	}
	if !a.silent && (st == nil || st.StatusType != ql.StatusCompleted) {
		log.Printf("job %d: sent, but the printer didn't confirm printing", job.ID)
	}
	return nil
}

func (a *Agent) report(ctx context.Context, id int64, msg string) error {
	resp, err := a.post(ctx, fmt.Sprintf("/api/agent/jobs/%d", id), printproto.Report{Error: msg})
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("server: %s", resp.Status)
	}
	return nil
}
