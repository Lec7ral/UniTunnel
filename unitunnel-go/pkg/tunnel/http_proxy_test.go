package tunnel

import (
	"strings"
	"testing"
)

// WhatsApp must go to the campus Squid (browser authenticates there); all
// other hosts must use the local tunnel proxy.
func TestPACScriptRouting(t *testing.T) {
	s := NewHTTPProxyServer("127.0.0.1:8081", nil)
	s.Upstream = "10.0.0.1:8080"
	pac := s.pacScript()
	for _, want := range []string{"PROXY 10.0.0.1:8080", "PROXY 127.0.0.1:8081", ".whatsapp.com", ".whatsapp.net", "FindProxyForURL"} {
		if !strings.Contains(pac, want) {
			t.Errorf("PAC missing %q:\n%s", want, pac)
		}
	}
	// A bare "whatsapp" substring must not swallow other hosts.
	if strings.Contains(pac, "shExpMatch") {
		t.Error("PAC uses shExpMatch; a broad pattern could match unintended hosts")
	}
}
