package ql

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"time"
)

// Over the network, QL printers don't answer status requests on the raw
// print port; Brother's own software asks over SNMP instead. This OID (in
// Brother's enterprise tree, 2435) holds the same 32-byte status block
// the printer sends over USB.
var statusOID = []int{1, 3, 6, 1, 4, 1, 2435, 3, 3, 9, 1, 6, 1, 0}

// SNMPStatus reads the printer's status over SNMP (community "public").
func SNMPStatus(ctx context.Context, host string) (*Status, error) {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	var lastErr error
	for _, version := range []int{1, 0} { // SNMPv2c, then v1
		v, err := snmpGet(ctx, host, version, "public", statusOID)
		if err != nil {
			lastErr = err
			continue
		}
		return ParseStatus(v)
	}
	return nil, lastErr
}

func snmpGet(ctx context.Context, host string, version int, community string, oid []int) ([]byte, error) {
	return snmpGetPort(ctx, host, "161", version, community, oid)
}

func snmpGetPort(ctx context.Context, host, port string, version int, community string, oid []int) ([]byte, error) {
	var d net.Dialer
	c, err := d.DialContext(ctx, "udp", net.JoinHostPort(host, port))
	if err != nil {
		return nil, err
	}
	defer c.Close()
	var idb [4]byte
	rand.Read(idb[:])
	reqID := int(binary.BigEndian.Uint32(idb[:]) & 0x7fffffff)
	req := snmpGetRequest(version, community, reqID, oid)
	deadline := time.Now().Add(3 * time.Second)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	c.SetDeadline(deadline)
	for try := 0; try < 2; try++ {
		if _, err := c.Write(req); err != nil {
			return nil, err
		}
		c.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
		buf := make([]byte, 2048)
		n, err := c.Read(buf)
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return nil, err
		}
		id, value, err := parseSNMPResponse(buf[:n])
		if err != nil {
			return nil, err
		}
		if id != reqID {
			continue
		}
		return value, nil
	}
	return nil, fmt.Errorf("no SNMP reply from %s", host)
}

// ---- minimal BER ----

func berLen(n int) []byte {
	if n < 0x80 {
		return []byte{byte(n)}
	}
	var b []byte
	for ; n > 0; n >>= 8 {
		b = append([]byte{byte(n)}, b...)
	}
	return append([]byte{0x80 | byte(len(b))}, b...)
}

func tlv(tag byte, content []byte) []byte {
	return append(append([]byte{tag}, berLen(len(content))...), content...)
}

func berInt(v int) []byte {
	b := []byte{byte(v)}
	for v >>= 8; v != 0; v >>= 8 {
		b = append([]byte{byte(v)}, b...)
	}
	if b[0]&0x80 != 0 {
		b = append([]byte{0}, b...)
	}
	return tlv(0x02, b)
}

func berOID(oid []int) []byte {
	b := []byte{byte(oid[0]*40 + oid[1])}
	for _, arc := range oid[2:] {
		var enc []byte
		enc = append(enc, byte(arc&0x7f))
		for arc >>= 7; arc > 0; arc >>= 7 {
			enc = append([]byte{byte(arc&0x7f) | 0x80}, enc...)
		}
		b = append(b, enc...)
	}
	return tlv(0x06, b)
}

func snmpGetRequest(version int, community string, reqID int, oid []int) []byte {
	varbind := tlv(0x30, append(berOID(oid), 0x05, 0x00))
	pdu := tlv(0xA0, concat(berInt(reqID), berInt(0), berInt(0), tlv(0x30, varbind)))
	return tlv(0x30, concat(berInt(version), tlv(0x04, []byte(community)), pdu))
}

func concat(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// readTLV splits off one element: tag, content, rest.
func readTLV(b []byte) (byte, []byte, []byte, error) {
	if len(b) < 2 {
		return 0, nil, nil, errors.New("snmp: short message")
	}
	tag, l, i := b[0], int(b[1]), 2
	if l&0x80 != 0 {
		n := l & 0x7f
		if n == 0 || n > 3 || len(b) < 2+n {
			return 0, nil, nil, errors.New("snmp: bad length")
		}
		l = 0
		for _, x := range b[2 : 2+n] {
			l = l<<8 | int(x)
		}
		i = 2 + n
	}
	if len(b) < i+l {
		return 0, nil, nil, errors.New("snmp: truncated message")
	}
	return tag, b[i : i+l], b[i+l:], nil
}

func berIntValue(b []byte) int {
	v := 0
	for _, x := range b {
		v = v<<8 | int(x)
	}
	return v
}

// parseSNMPResponse returns the request ID and the first variable's value
// (which must be an OCTET STRING).
func parseSNMPResponse(b []byte) (int, []byte, error) {
	_, msg, _, err := readTLV(b) // Message SEQUENCE
	if err != nil {
		return 0, nil, err
	}
	_, _, rest, err := readTLV(msg) // version
	if err != nil {
		return 0, nil, err
	}
	_, _, rest, err = readTLV(rest) // community
	if err != nil {
		return 0, nil, err
	}
	tag, pdu, _, err := readTLV(rest)
	if err != nil {
		return 0, nil, err
	}
	if tag != 0xA2 {
		return 0, nil, fmt.Errorf("snmp: unexpected PDU %#x", tag)
	}
	_, id, rest, err := readTLV(pdu)
	if err != nil {
		return 0, nil, err
	}
	_, errStatus, rest, err := readTLV(rest)
	if err != nil {
		return 0, nil, err
	}
	if es := berIntValue(errStatus); es != 0 {
		return 0, nil, fmt.Errorf("snmp: error status %d", es)
	}
	_, _, rest, err = readTLV(rest) // error index
	if err != nil {
		return 0, nil, err
	}
	_, vbl, _, err := readTLV(rest)
	if err != nil {
		return 0, nil, err
	}
	_, vb, _, err := readTLV(vbl)
	if err != nil {
		return 0, nil, err
	}
	_, _, val, err := readTLV(vb) // OID
	if err != nil {
		return 0, nil, err
	}
	vtag, value, _, err := readTLV(val)
	if err != nil {
		return 0, nil, err
	}
	if vtag != 0x04 {
		return 0, nil, fmt.Errorf("snmp: value has type %#x, not a byte string (no such object?)", vtag)
	}
	return berIntValue(id), value, nil
}
