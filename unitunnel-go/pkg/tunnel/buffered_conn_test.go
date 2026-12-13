package tunnel

import (
	"bufio"
	"io"
	"net"
	"testing"
	"time"
)

// A client FIN must reach the far end of the tunnel. bufferedConn used to hide
// CloseWrite from halfCloseWrite, so the upstream Squid tunnel was never
// half-closed and every closed browser connection leaked a CLOSE_WAIT socket
// plus an ESTABLISHED upstream connection.
func TestBufferedConnCloseWritePropagatesEOF(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	client, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()

	raw, err := ln.Accept()
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	defer raw.Close()

	wrapped := &bufferedConn{Conn: raw, reader: bufio.NewReader(raw)}
	halfCloseWrite(wrapped)

	_ = client.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 1)
	n, err := client.Read(buf)
	if n != 0 || err != io.EOF {
		t.Fatalf("read after half-close = (%d, %v), want (0, EOF): CloseWrite is not reaching the peer", n, err)
	}
}
