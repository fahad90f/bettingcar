package httpx

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestClientIP(t *testing.T) {
	loopback := []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")}
	edge := append([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, loopback...)

	tests := []struct {
		name      string
		remote    string
		forwarded []string // X-Forwarded-For header lines
		trusted   []netip.Prefix
		want      string
	}{
		{"direct client", "203.0.113.7:51000", nil, loopback, "203.0.113.7"},
		{"direct client sending the header is not believed", "203.0.113.7:51000", []string{"198.51.100.1"}, loopback, "203.0.113.7"},
		{"no proxies trusted at all", "127.0.0.1:51000", []string{"198.51.100.1"}, nil, "127.0.0.1"},

		{"web server proxying a browser", "127.0.0.1:51000", []string{"203.0.113.7"}, loopback, "203.0.113.7"},
		{"web server over IPv6 loopback", "[::1]:51000", []string{"203.0.113.7"}, loopback, "203.0.113.7"},
		{"server-side render with no header", "127.0.0.1:51000", nil, loopback, "127.0.0.1"},
		{"IPv6 client", "127.0.0.1:51000", []string{"2001:db8::7"}, loopback, "2001:db8::7"},

		// The client put an address of its choice first; the proxy appended the real one.
		{"spoofed entry before the real one", "127.0.0.1:51000", []string{"198.51.100.99, 203.0.113.7"}, loopback, "203.0.113.7"},
		{"spoofed entry in an earlier header line", "127.0.0.1:51000", []string{"198.51.100.99", "203.0.113.7"}, loopback, "203.0.113.7"},
		{"edge proxy in front of the web server", "127.0.0.1:51000", []string{"198.51.100.99, 203.0.113.7, 10.1.2.3"}, edge, "203.0.113.7"},
		{"every hop is ours", "127.0.0.1:51000", []string{"10.1.2.3, 10.4.5.6"}, edge, "10.1.2.3"},

		{"malformed entry falls back to the peer", "127.0.0.1:51000", []string{"not-an-address"}, loopback, "127.0.0.1"},
		{"malformed entry stops the walk", "127.0.0.1:51000", []string{"203.0.113.7, garbage, 10.1.2.3"}, edge, "10.1.2.3"},
		{"empty header", "127.0.0.1:51000", []string{""}, loopback, "127.0.0.1"},
		{"entry with a port", "127.0.0.1:51000", []string{"203.0.113.7:4711"}, loopback, "203.0.113.7"},
		{"bracketed IPv6 entry with a port", "127.0.0.1:51000", []string{"[2001:db8::7]:4711"}, loopback, "2001:db8::7"},
		{"spaces around entries", "127.0.0.1:51000", []string{"  203.0.113.7  "}, loopback, "203.0.113.7"},

		// An IPv4 peer seen through a dual-stack socket must still match an IPv4 prefix.
		{"IPv4-mapped peer", "[::ffff:127.0.0.1]:51000", []string{"203.0.113.7"}, loopback, "203.0.113.7"},
		{"IPv4-mapped forwarded entry", "127.0.0.1:51000", []string{"::ffff:203.0.113.7"}, loopback, "203.0.113.7"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = tt.remote
			for _, line := range tt.forwarded {
				r.Header.Add("X-Forwarded-For", line)
			}
			if got := ClientIP(r, tt.trusted).String(); got != tt.want {
				t.Errorf("ClientIP = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestClientIPWithUnparsablePeer(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "@" // a unix socket peer
	r.Header.Set("X-Forwarded-For", "203.0.113.7")
	if got := ClientIP(r, []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")}); got.IsValid() {
		t.Errorf("ClientIP = %s, want the zero address when the peer is unknown", got)
	}
}

func TestClientIPFromOutsideARouter(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	if got := ClientIPFrom(r.Context()); got.IsValid() {
		t.Errorf("ClientIPFrom without a router = %s, want the zero address", got)
	}

	// Middleware used on its own still sees the peer address, with no proxy trusted.
	var seen string
	h := RequestID(func(_ http.ResponseWriter, req *http.Request) error {
		seen = ClientIPFrom(req.Context()).String()
		return nil
	})
	r.RemoteAddr = "203.0.113.7:1234"
	r.Header.Set("X-Forwarded-For", "198.51.100.1")
	if err := h(httptest.NewRecorder(), r); err != nil || seen != "203.0.113.7" {
		t.Errorf("address seen by a handler = %q, %v", seen, err)
	}
}
