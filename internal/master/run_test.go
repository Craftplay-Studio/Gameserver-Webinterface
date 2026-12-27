package master

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBehindProxy(t *testing.T) {
	var got string
	h := behindProxy(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = clientIP(r) }))
	for _, c := range []struct{ from, header, want string }{
		{"127.0.0.1:5", "203.0.113.7", "203.0.113.7"},
		{"127.0.0.1:5", "2001:db8::1", "2001:db8::1"},
		{"127.0.0.1:5", "unsinn", "127.0.0.1"},
		{"198.51.100.9:5", "203.0.113.7", "198.51.100.9"}, // not our web server
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.from
		r.Header.Set("X-Real-IP", c.header)
		h.ServeHTTP(httptest.NewRecorder(), r)
		if got != c.want {
			t.Errorf("%s with %q: %s, want %s", c.from, c.header, got, c.want)
		}
	}
}
