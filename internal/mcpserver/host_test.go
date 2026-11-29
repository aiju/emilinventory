package mcpserver

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheckHost(t *testing.T) {
	s := &Server{BaseURL: "https://inv.aiju.de"}
	h := s.checkHost(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	for host, want := range map[string]int{
		"inv.aiju.de":      200, // through the reverse proxy
		"INV.aiju.de.":     200,
		"inv.aiju.de:443":  200,
		"localhost:8080":   200,
		"127.0.0.1:8080":   200,
		"[::1]:8080":       200,
		"evil.example":     403, // DNS rebinding
		"inv.aiju.de.evil": 403,
	} {
		r := httptest.NewRequest("POST", "http://127.0.0.1:8080/mcp", nil)
		r.Host = host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("Host %q: got %d, want %d", host, w.Code, want)
		}
	}
}
