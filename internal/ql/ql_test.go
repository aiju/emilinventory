package ql

import (
	"bytes"
	"context"
	"encoding/hex"
	"io"
	"net"
	"testing"
	"time"
)

func statusReply(statusType byte, err1, err2 byte, mtype byte, width, length int) []byte {
	b := make([]byte, 32)
	b[0], b[1], b[2] = 0x80, 0x20, 0x42
	b[8], b[9] = err1, err2
	b[10], b[11], b[17], b[18] = byte(width), mtype, byte(length), statusType
	return b
}

func TestParseStatus(t *testing.T) {
	s, err := ParseStatus(statusReply(StatusReply, 0, 0x10, MediaDieCut, 29, 90))
	if err != nil {
		t.Fatal(err)
	}
	if s.MediaType != MediaDieCut || s.MediaWidth != 29 || s.MediaLength != 90 {
		t.Fatalf("media: %+v", s)
	}
	if len(s.Errors) != 1 || s.Errors[0] != "cover open" {
		t.Fatalf("errors: %v", s.Errors)
	}
	if _, err := ParseStatus([]byte("nope")); err == nil {
		t.Fatal("accepted garbage")
	}
}

// fakePrinter accepts one connection, reads until the job ends, then sends replies.
func fakePrinter(t *testing.T, replies ...[]byte) (string, chan []byte) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan []byte, 1)
	go func() {
		defer l.Close()
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		var buf bytes.Buffer
		chunk := make([]byte, 4096)
		for {
			c.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
			n, err := c.Read(chunk)
			buf.Write(chunk[:n])
			if err != nil {
				break
			}
		}
		for _, r := range replies {
			c.Write(r)
		}
		got <- buf.Bytes()
		io.Copy(io.Discard, c)
	}()
	return l.Addr().String(), got
}

func TestPrintCompleted(t *testing.T) {
	addr, got := fakePrinter(t,
		statusReply(StatusReply, 0, 0, MediaDieCut, 29, 90),
		statusReply(StatusPhase, 0, 0, MediaDieCut, 29, 90),
		statusReply(StatusCompleted, 0, 0, MediaDieCut, 29, 90))
	s, err := Print(context.Background(), addr, []byte("JOB"), 1, Options{Logf: t.Logf})
	if err != nil || s == nil || s.StatusType != StatusCompleted {
		t.Fatalf("print: %v %+v", err, s)
	}
	if string(<-got) != "JOB" {
		t.Fatal("job not sent")
	}
}

func TestPrintError(t *testing.T) {
	addr, _ := fakePrinter(t, statusReply(StatusError, 0x01, 0, 0, 0, 0))
	if _, err := Print(context.Background(), addr, []byte("JOB"), 1, Options{Logf: t.Logf}); err == nil {
		t.Fatal("expected error")
	}
}

func TestQueryStatus(t *testing.T) {
	addr, got := fakePrinter(t, statusReply(StatusReply, 0, 0, MediaContinuous, 62, 0))
	s, err := QueryStatus(context.Background(), addr)
	if err != nil || s == nil || s.MediaWidth != 62 || s.MediaType != MediaContinuous {
		t.Fatalf("status: %v %+v", err, s)
	}
	if req := <-got; !bytes.HasSuffix(req, []byte{0x1B, 0x69, 0x53}) {
		t.Fatalf("status request not sent: %x", req[len(req)-5:])
	}
}

func TestSilentPrinter(t *testing.T) {
	// A printer that takes the request and hangs up without answering is
	// reachable, it just doesn't report status.
	addr, _ := fakePrinter(t)
	s, err := QueryStatus(context.Background(), addr)
	if err != nil || s != nil {
		t.Fatalf("silent printer: %v %+v", err, s)
	}
	if err := Ping(context.Background(), "127.0.0.1:1"); err == nil {
		t.Fatal("ping to a closed port succeeded")
	}
}

func TestTwoColorTape(t *testing.T) {
	// Status of a QL-810W with DK-22251 (62 mm black/red) loaded, read over SNMP.
	raw, _ := hex.DecodeString("8020423439300400" + "00003e0a00002300" + "0000000000000000" + "0081000000000000")
	s, err := ParseStatus(raw)
	if err != nil {
		t.Fatal(err)
	}
	if s.MediaType != MediaContinuous || s.MediaWidth != 62 || !s.TwoColor() || len(s.Errors) != 0 {
		t.Fatalf("DK-22251: %+v two-colour %v", s, s.TwoColor())
	}
	// The same printer with DK-11201 (29x90 die-cut, black only).
	raw, _ = hex.DecodeString("8020423439300400" + "00001d0b00000100" + "005a000000000000" + "0001000000000000")
	plain, err := ParseStatus(raw)
	if err != nil {
		t.Fatal(err)
	}
	if plain.MediaType != MediaDieCut || plain.MediaWidth != 29 || plain.MediaLength != 90 || plain.TwoColor() {
		t.Fatalf("DK-11201: %+v two-colour %v", plain, plain.TwoColor())
	}
}
