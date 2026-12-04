package ql

import (
	"bytes"
	"context"
	"encoding/hex"
	"net"
	"os"
	"testing"
)

func TestSNMPEncoding(t *testing.T) {
	req := snmpGetRequest(1, "public", 0x1234, statusOID)
	// Cross-checked with pysnmp: SNMPv2c GetRequest, community public,
	// request-id 4660, OID 1.3.6.1.4.1.2435.3.3.9.1.6.1.0, value NULL.
	want := "302d02010104067075626c6963a0200202123402010002010030143012060e2b060104019303030309010601000500"
	if got := hex.EncodeToString(req); got != want {
		t.Errorf("request\n got %s\nwant %s", got, want)
	}
	if f := os.Getenv("SNMP_REQ_OUT"); f != "" {
		os.WriteFile(f, req, 0o644)
	}
	if f := os.Getenv("SNMP_RESP_IN"); f != "" {
		b, _ := os.ReadFile(f)
		id, v, err := parseSNMPResponse(b)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("parsed pysnmp response: id %d, value %x", id, v)
	}
}

// fakeSNMP answers one GET with a status block.
func fakeSNMP(t *testing.T, status []byte) string {
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		defer c.Close()
		buf := make([]byte, 1500)
		n, addr, err := c.ReadFrom(buf)
		if err != nil {
			return
		}
		// pull the request id out of the request and echo it
		_, msg, _, _ := readTLV(buf[:n])
		_, _, rest, _ := readTLV(msg)
		_, _, rest, _ = readTLV(rest)
		_, pdu, _, _ := readTLV(rest)
		_, id, _, _ := readTLV(pdu)
		vb := tlv(0x30, concat(berOID(statusOID), tlv(0x04, status)))
		resp := tlv(0x30, concat(berInt(1), tlv(0x04, []byte("public")),
			tlv(0xA2, concat(tlv(0x02, id), berInt(0), berInt(0), tlv(0x30, vb)))))
		c.WriteTo(resp, addr)
	}()
	return c.LocalAddr().String()
}

func TestSNMPStatus(t *testing.T) {
	st := statusReply(StatusReply, 0, 0, MediaDieCut, 29, 90)
	addr := fakeSNMP(t, st)
	host, port, _ := net.SplitHostPort(addr)
	// snmpGet always uses port 161; call the lower level with the test port.
	v, err := snmpGetPort(context.Background(), host, port, 1, "public", statusOID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(v, st) {
		t.Fatalf("value %x", v)
	}
	s, err := ParseStatus(v)
	if err != nil || s.MediaWidth != 29 || s.MediaLength != 90 {
		t.Fatalf("status %+v %v", s, err)
	}
}
