package middleware

import (
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestLocalConsoleRequest(t *testing.T) {
	bridge := netip.MustParseAddr("172.19.0.1")
	for _, tc := range []struct {
		name, method, host, src, header, value string
		want                                   bool
	}{
		{"loopback", "GET", "127.0.0.1:8081", "127.0.0.1:4567", "", "", true},
		{"IPv6", "GET", "[::1]:8081", "[::1]:4567", "", "", true},
		{"docker", "GET", "localhost:8081", "172.19.0.1:4567", "", "", true},
		{"other container", "GET", "localhost:8081", "172.19.0.2:4567", "", "", false},
		{"forged host", "GET", "attacker.invalid", "127.0.0.1:4567", "", "", false},
		{"remote", "GET", "localhost", "203.0.113.7:4567", "", "", false},
		{"forwarded", "GET", "localhost", "172.19.0.1:4567", "X-Forwarded-For", "127.0.0.1", false},
		{"cross site", "GET", "localhost", "127.0.0.1:4567", "Sec-Fetch-Site", "cross-site", false},
		{"foreign origin", "POST", "localhost", "127.0.0.1:4567", "Origin", "https://attacker.invalid", false},
		{"another port", "POST", "localhost:8081", "127.0.0.1:4567", "Origin", "http://localhost:3000", false},
		{"browser write", "POST", "localhost:8081", "127.0.0.1:4567", "Origin", "http://localhost:8081", true},
		{"no origin", "DELETE", "localhost", "127.0.0.1:4567", "", "", false},
		{"explicit write", "PUT", "localhost", "127.0.0.1:4567", "X-Lite-Console", "1", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, "/api/v1/keys", nil)
			r.Host, r.RemoteAddr = tc.host, tc.src
			if tc.header != "" {
				r.Header.Set(tc.header, tc.value)
			}
			if got := localConsoleRequest(r, bridge); got != tc.want {
				t.Fatalf("allowed = %v, want %v", got, tc.want)
			}
		})
	}
}
