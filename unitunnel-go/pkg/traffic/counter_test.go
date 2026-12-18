package traffic

import (
	"net"
	"testing"
	"time"
)

// The relay logs who closed first, so the label must follow the side that
// actually ended: "servidor" when the upstream tunnel drops, "cliente" when the
// browser closed the socket.
func TestCountingPipeReportsWhoClosedFirst(t *testing.T) {
	cases := []struct {
		name        string
		closeClient bool
		want        string
	}{
		{"el servidor cierra primero", false, "servidor"},
		{"el cliente cierra primero", true, "cliente"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clientSide, relayClient := net.Pipe()
			relayRemote, remoteSide := net.Pipe()

			type result struct {
				by  string
				err error
			}
			done := make(chan result, 1)
			go func() {
				by, err := CountingPipe(relayClient, relayRemote)
				done <- result{by, err}
			}()

			// Cierra primero el lado del caso y, un instante después, el otro:
			// CountingPipe solo termina cuando ambas direcciones ven EOF.
			first, second := clientSide, remoteSide
			if !tc.closeClient {
				first, second = remoteSide, clientSide
			}
			_ = first.Close()
			go func() {
				time.Sleep(50 * time.Millisecond)
				_ = second.Close()
			}()

			var got result
			select {
			case got = <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("CountingPipe no terminó tras cerrar ambos lados")
			}

			if got.by != tc.want {
				t.Fatalf("closedBy = %q, want %q", got.by, tc.want)
			}
			if got.err != nil {
				t.Fatalf("cierre limpio devolvió error: %v", got.err)
			}
		})
	}
}
