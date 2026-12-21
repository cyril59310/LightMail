package api

import (
	"net/http/httptest"
	"net/netip"
	"testing"

	"lightmail/internal/config"
)

func TestClientIP(t *testing.T) {
	s := &Server{Cfg: &config.Config{TrustedProxies: []netip.Prefix{
		netip.MustParsePrefix("127.0.0.0/8"),
		netip.MustParsePrefix("172.18.0.0/16"),
	}}}
	cases := []struct {
		name, remote string
		xff          []string
		realIP       string
		want         string
	}{
		{"direct client, headers ignored", "203.0.113.9:4000", []string{"1.1.1.1"}, "2.2.2.2", "203.0.113.9"},
		{"untrusted LAN peer cannot pick its address", "192.168.1.20:4000", []string{"8.8.8.8"}, "8.8.4.4", "192.168.1.20"},
		{"proxy appends the client", "172.18.0.3:4000", []string{"203.0.113.9"}, "", "203.0.113.9"},
		{"client-written entries on the left are ignored", "172.18.0.3:4000", []string{"6.6.6.6, 203.0.113.9"}, "", "203.0.113.9"},
		{"chain of trusted proxies", "127.0.0.1:4000", []string{"203.0.113.9, 172.18.0.1"}, "", "203.0.113.9"},
		{"several headers are one list", "172.18.0.3:4000", []string{"6.6.6.6", "203.0.113.9"}, "", "203.0.113.9"},
		{"X-Real-IP is never read", "172.18.0.3:4000", nil, "6.6.6.6", "172.18.0.3"},
		{"only trusted hops: leftmost trusted", "127.0.0.1:4000", []string{"172.18.0.1"}, "6.6.6.6", "172.18.0.1"},
		{"garbage stops the walk", "172.18.0.3:4000", []string{"6.6.6.6, nonsense, 172.18.0.2"}, "6.6.6.6", "172.18.0.2"},
		{"entry with a port", "172.18.0.3:4000", []string{"203.0.113.9:5555"}, "", "203.0.113.9"},
		{"IPv6 with a port", "172.18.0.3:4000", []string{"[2001:db8::1]:443"}, "", "2001:db8::1"},
		{"IPv4-mapped peer", "[::ffff:172.18.0.3]:4000", []string{"203.0.113.9"}, "", "203.0.113.9"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		for _, v := range c.xff {
			r.Header.Add("X-Forwarded-For", v)
		}
		if c.realIP != "" {
			r.Header.Set("X-Real-IP", c.realIP)
		}
		if got := s.clientIP(r); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}
