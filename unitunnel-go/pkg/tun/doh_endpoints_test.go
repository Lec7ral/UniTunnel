package tun

import (
	"testing"

	"unitunnel/pkg/config"
)

// Squid rejects CONNECT to numeric IPs (numeric_IPs ACL), so a DoH endpoint
// must always be a hostname. These cases lock that in.
func TestDoHEndpointsNeverUseBareIPs(t *testing.T) {
	cases := []struct {
		name string
		dns  string
		want []string
	}{
		{
			name: "defaults are hostnames",
			dns:  "",
			want: []string{"https://dns.google/dns-query", "https://cloudflare-dns.com/dns-query"},
		},
		{
			name: "well-known resolver IPs are translated",
			dns:  "1.1.1.1,8.8.8.8",
			want: []string{"https://cloudflare-dns.com/dns-query", "https://dns.google/dns-query"},
		},
		{
			name: "hostnames pass through",
			dns:  "dns.google",
			want: []string{"https://dns.google/dns-query"},
		},
		{
			name: "absolute URLs pass through",
			dns:  "https://dns.quad9.net/dns-query",
			want: []string{"https://dns.quad9.net/dns-query"},
		},
		{
			name: "unknown IP is dropped and defaults are kept",
			dns:  "203.0.113.5",
			want: []string{"https://dns.google/dns-query", "https://cloudflare-dns.com/dns-query"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var logged []string
			cfg := &config.Config{TunDNS: tc.dns}
			got := dohEndpoints(cfg, func(msg string) { logged = append(logged, msg) })

			if len(got) != len(tc.want) {
				t.Fatalf("dohEndpoints(%q) = %v, want %v", tc.dns, got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("dohEndpoints(%q) = %v, want %v", tc.dns, got, tc.want)
				}
			}
			if tc.dns == "203.0.113.5" && len(logged) == 0 {
				t.Fatal("expected a log line when dropping a numeric resolver")
			}
		})
	}
}
