// Package ql talks to Brother QL label printers (QL-800/810W/820NWB) over
// the network: it turns label images into the printer's raster commands,
// sends them to TCP port 9100 and reads the printer's status replies.
//
// The command sequence and geometry follow Brother's "QL-800/810W/820NWB
// Raster Command Reference" and are checked byte for byte against the
// brother_ql Python library in the tests.
package ql

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"net"
	"strings"
	"time"
)

const (
	// Dots across the print head (90 bytes per raster line).
	headDots     = 720
	bytesPerLine = headDots / 8

	MediaContinuous byte = 0x0A
	MediaDieCut     byte = 0x0B
)

// Media describes a label roll as the printer sees it.
type Media struct {
	Type   byte // MediaContinuous or MediaDieCut
	Width  int  // tape width in mm
	Length int  // label length in mm (die-cut only)
	// Printable dots across the tape, and the offset of the printable area
	// from the right edge of the print head.
	Dots        int
	RightMargin int
	// Extra feed at start/end, in dots (continuous tape).
	FeedMargin int
}

// Page is one label: a black image and, on two-colour (black/red) tape,
// a red one of the same size. Images are black (or red) on white.
type Page struct {
	Black *image.Gray
	Red   *image.Gray
}

// Job turns labels into one print job (cut after each). If across is true
// the image width runs across the tape, otherwise along it (rotated).
func Job(pages []Page, m Media, across bool) ([]byte, error) {
	// Same sequence as brother_ql, which is known to work on these printers.
	var b bytes.Buffer
	b.Write([]byte{0x1B, 0x69, 0x61, 0x01}) // ESC i a 1: raster mode
	b.Write(make([]byte, 200))              // invalidate: clears any half-received job
	b.Write([]byte{0x1B, 0x40})             // ESC @: initialize
	b.Write([]byte{0x1B, 0x69, 0x61, 0x01}) // ESC i a 1: raster mode
	for _, pg := range pages {
		rows, err := rasterRows(pg.Black, m, across)
		if err != nil {
			return nil, err
		}
		var red [][]byte
		if pg.Red != nil {
			if pg.Red.Bounds() != pg.Black.Bounds() {
				return nil, fmt.Errorf("black and red images differ in size")
			}
			if red, err = rasterRows(pg.Red, m, across); err != nil {
				return nil, err
			}
		}
		b.Write([]byte{0x1B, 0x69, 0x53}) // ESC i S: status request
		// ESC i z: print information (media type, width, length, lines).
		b.Write([]byte{0x1B, 0x69, 0x7A, 0x80 | 0x40 | 0x08 | 0x04 | 0x02, m.Type, byte(m.Width), byte(m.Length)})
		binary.Write(&b, binary.LittleEndian, uint32(len(rows)))
		b.Write([]byte{0x00, 0x00})
		b.Write([]byte{0x1B, 0x69, 0x4D, 0x40}) // ESC i M: auto cut on
		b.Write([]byte{0x1B, 0x69, 0x41, 0x01}) // ESC i A: cut every label
		expanded := byte(0x08)                  // cut at end
		if red != nil {
			expanded |= 0x01 // two-colour printing
		}
		b.Write([]byte{0x1B, 0x69, 0x4B, expanded}) // ESC i K: expanded mode
		b.Write([]byte{0x1B, 0x69, 0x64})           // ESC i d: feed margin
		binary.Write(&b, binary.LittleEndian, uint16(m.FeedMargin))
		for i, r := range rows {
			if red == nil {
				b.Write([]byte{0x67, 0x00, bytesPerLine}) // g: one uncompressed raster line
				b.Write(r)
				continue
			}
			b.Write([]byte{0x77, 0x01, bytesPerLine}) // w 1: black line
			b.Write(r)
			b.Write([]byte{0x77, 0x02, bytesPerLine}) // w 2: red line
			b.Write(red[i])
		}
		b.WriteByte(0x1A) // print
	}
	return b.Bytes(), nil
}

// rasterRows converts an image into raster lines: one line per dot along
// the tape, 720 bits across the head, 1 = black. The head's dot 0 is on the
// right, so lines are mirrored.
func rasterRows(img *image.Gray, m Media, across bool) ([][]byte, error) {
	bnd := img.Bounds()
	w, h := bnd.Dx(), bnd.Dy()
	acrossDots, nrows := w, h
	if !across {
		acrossDots, nrows = h, w
	}
	if acrossDots != m.Dots {
		return nil, fmt.Errorf("label image is %d dots across the tape, the %d mm roll needs %d", acrossDots, m.Width, m.Dots)
	}
	x0 := headDots - acrossDots - m.RightMargin
	black := func(x, y int) bool { return img.GrayAt(bnd.Min.X+x, bnd.Min.Y+y).Y < 128 }
	rows := make([][]byte, nrows)
	for r := 0; r < nrows; r++ {
		line := make([]byte, bytesPerLine)
		for c := 0; c < headDots; c++ {
			x := headDots - 1 - c - x0 // mirrored position within the printable area
			if x < 0 || x >= acrossDots {
				continue
			}
			var on bool
			if across {
				on = black(x, r)
			} else {
				// rotated 90° counter-clockwise: label column → raster row
				on = black(w-1-r, x)
			}
			if on {
				line[c/8] |= 0x80 >> (c % 8)
			}
		}
		rows[r] = line
	}
	return rows, nil
}

// Status is the printer's 32-byte status reply.
type Status struct {
	Raw         []byte // the whole status block, for diagnostics
	MediaType   byte
	MediaWidth  int // mm
	MediaLength int // mm, 0 for continuous
	StatusType  byte
	Phase       byte
	Errors      []string
}

const (
	StatusReply     = 0x00
	StatusCompleted = 0x01
	StatusError     = 0x02
	StatusPhase     = 0x06
)

var errorBits1 = []string{"no media", "end of media", "cutter jam", "", "printer in use", "printer turned off", "", ""}
var errorBits2 = []string{"wrong media", "expansion buffer full", "communication error", "communication buffer full", "cover open", "", "media cannot be fed", "system error"}

func ParseStatus(b []byte) (*Status, error) {
	if len(b) < 32 || b[0] != 0x80 || b[1] != 0x20 || b[2] != 0x42 {
		return nil, fmt.Errorf("not a printer status reply")
	}
	s := &Status{Raw: append([]byte(nil), b...), MediaWidth: int(b[10]), MediaType: b[11], MediaLength: int(b[17]), StatusType: b[18], Phase: b[19]}
	for i, e := range errorBits1 {
		if e != "" && b[8]&(1<<i) != 0 {
			s.Errors = append(s.Errors, e)
		}
	}
	for i, e := range errorBits2 {
		if e != "" && b[9]&(1<<i) != 0 {
			s.Errors = append(s.Errors, e)
		}
	}
	return s, nil
}

func dial(ctx context.Context, addr string) (net.Conn, error) {
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(addr, "9100")
	}
	d := net.Dialer{Timeout: 5 * time.Second}
	return d.DialContext(ctx, "tcp", addr)
}

// readStatus reads one 32-byte status reply, or returns nil on timeout.
func readStatus(c net.Conn, timeout time.Duration) (*Status, error) {
	c.SetReadDeadline(time.Now().Add(timeout))
	buf := make([]byte, 32)
	if _, err := io.ReadFull(c, buf); err != nil {
		// No answer (in time), or the printer closed the connection
		// without one: both just mean "no status".
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, nil
		}
		return nil, err
	}
	return ParseStatus(buf)
}

// Ping checks that the printer accepts connections, without sending anything.
func Ping(ctx context.Context, addr string) error {
	c, err := dial(ctx, addr)
	if err != nil {
		return err
	}
	return c.Close()
}

// QueryStatus asks the printer for its status. It returns nil (and no
// error) if the printer accepts the connection but doesn't answer.
func QueryStatus(ctx context.Context, addr string) (*Status, error) {
	c, err := dial(ctx, addr)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	cmd := append(make([]byte, 400), 0x1B, 0x40, 0x1B, 0x69, 0x53) // invalidate, init, ESC i S
	if _, err := c.Write(cmd); err != nil {
		return nil, err
	}
	return readStatus(c, 3*time.Second)
}

// TwoColor reports whether the loaded tape can print black and red
// (e.g. DK-22251).
//
// TODO: confirm which status byte says so, from the raw status of a
// QL-810W with DK-22251 and with DK-11201 loaded (printer-status).
func (s *Status) TwoColor() bool {
	return false
}

// String describes a status reply for logs.
func (s *Status) String() string {
	kinds := map[byte]string{StatusReply: "status", StatusCompleted: "printing completed", StatusError: "error",
		0x05: "notification", StatusPhase: "phase change"}
	k := kinds[s.StatusType]
	if k == "" {
		k = fmt.Sprintf("type %#x", s.StatusType)
	}
	media := "no media"
	switch s.MediaType {
	case MediaDieCut:
		media = fmt.Sprintf("%d×%d mm die-cut", s.MediaWidth, s.MediaLength)
	case MediaContinuous:
		media = fmt.Sprintf("%d mm continuous", s.MediaWidth)
	}
	out := k + ", " + media
	if len(s.Errors) > 0 {
		out += ", errors: " + strings.Join(s.Errors, ", ")
	}
	return out
}

// Options for Print.
type Options struct {
	// Plain sends the job and closes the connection without waiting for
	// status replies, exactly like brother_ql's network backend.
	Plain bool
	// Logf, if set, gets a line for every step (for diagnosing printers).
	Logf func(format string, args ...any)
}

// Print sends a job. Unless opts.Plain, it then waits for the printer to
// report completion or an error. If the printer doesn't send status replies
// (or not in time), the result is nil: sent, outcome unknown.
func Print(ctx context.Context, addr string, job []byte, labels int, opts Options) (*Status, error) {
	logf := opts.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	c, err := dial(ctx, addr)
	if err != nil {
		return nil, err
	}
	logf("connected to %s", c.RemoteAddr())
	defer func() {
		// Read whatever is left before closing: closing a socket with
		// unread data sends a reset, and printers may drop the job on that.
		c.SetReadDeadline(time.Now().Add(time.Second))
		n, _ := io.Copy(io.Discard, c)
		if n > 0 {
			logf("discarded %d more bytes from the printer", n)
		}
		c.Close()
	}()
	c.SetWriteDeadline(time.Now().Add(30 * time.Second))
	n, err := c.Write(job)
	if err != nil {
		return nil, fmt.Errorf("sending to printer (%d of %d bytes sent): %w", n, len(job), err)
	}
	logf("sent %d bytes", n)
	// Tell the printer the job is complete (TCP half-close), while still
	// being able to read its replies.
	if tc, ok := c.(*net.TCPConn); ok {
		if err := tc.CloseWrite(); err == nil {
			logf("signalled end of job")
		}
	}
	if opts.Plain {
		return nil, nil
	}
	var last *Status
	done := 0
	deadline := time.Now().Add(time.Duration(10+5*labels) * time.Second)
	for time.Now().Before(deadline) {
		s, err := readStatus(c, time.Until(deadline))
		if err != nil {
			logf("reading from printer: %v", err)
			return last, nil
		}
		if s == nil {
			logf("no (more) replies from the printer")
			return last, nil
		}
		logf("printer: %s", s)
		last = s
		if len(s.Errors) > 0 || s.StatusType == StatusError {
			return s, fmt.Errorf("printer: %s", strings.Join(s.Errors, ", "))
		}
		if s.StatusType == StatusCompleted {
			if done++; done >= labels {
				return s, nil
			}
		}
	}
	return last, nil
}
