// Package netutil has HTTP helpers for fetching untrusted URLs.
package netutil

import (
	"errors"
	"net"
	"net/http"
	"os"
	"syscall"
	"time"
)

// PublicOnlyTransport refuses to connect to loopback/private addresses, so
// image URLs can't be used to poke at things on the server's network.
// (If an outbound proxy is configured, that's where we connect, so the
// check is left to the proxy.)
func PublicOnlyTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	if os.Getenv("HTTPS_PROXY") != "" || os.Getenv("https_proxy") != "" {
		return t
	}
	d := &net.Dialer{
		Timeout: 5 * time.Second,
		Control: func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
				ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
				return errors.New("refusing to connect to non-public address")
			}
			return nil
		},
	}
	t.DialContext = d.DialContext
	return t
}
