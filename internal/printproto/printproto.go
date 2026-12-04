// Package printproto has the messages between the server's print queue and
// the print helper. It has no dependencies, so the helper stays small.
package printproto

import "time"

// PollWait is how long the server holds a poll open waiting for a job.
const PollWait = 25 * time.Second

// PrinterStatus is what the helper reports about the printer.
type PrinterStatus struct {
	Reachable   bool     `json:"reachable"`
	Error       string   `json:"error,omitempty"` // why the helper couldn't reach the printer
	Known       bool     `json:"known"`           // the printer answered a status request
	MediaType   byte     `json:"media_type"`
	MediaWidth  int      `json:"media_width"`
	MediaLength int      `json:"media_length"`
	TwoColor    bool     `json:"two_color"`
	Errors      []string `json:"errors,omitempty"`
}

// PollRequest is sent by the helper to ask for work.
type PollRequest struct {
	Version string        `json:"version"`
	Printer PrinterStatus `json:"printer"`
}

// Job is a print job as sent to the helper: rendered label images (PNG,
// printable area, red in red on two-colour tape) and the roll they're for.
type Job struct {
	ID     int64    `json:"job_id"`
	Size   string   `json:"size"`
	Labels [][]byte `json:"labels"`
}

// Report is the helper's answer after printing ("" = success).
type Report struct {
	Error string `json:"error"`
}
