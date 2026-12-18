package tunnel

import (
	"bufio"
	"io"
	"net"
	"strconv"
	"testing"

	"unitunnel/pkg/config"
)

// A stray 407 on a normal (non-precheck) connection must fail that dial only.
// Locking the account here used to kill every new connection — WhatsApp Web
// could not reconnect — until the user reconnected by hand.
func TestLiveDial407DoesNotLockAccount(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				if _, err := br.ReadString('\n'); err != nil {
					return
				}
				for {
					line, err := br.ReadString('\n')
					if err != nil || line == "\r\n" || line == "\n" {
						break
					}
				}
				// 407 without an NTLM challenge and without Basic: the dialer
				// cannot complete the handshake.
				_, _ = io.WriteString(c, "HTTP/1.1 407 Proxy Authentication Required\r\n"+
					"Proxy-Authenticate: Negotiate\r\nContent-Length: 0\r\n\r\n")
			}(conn)
		}
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)
	d := NewDialer(&config.Config{ProxyHost: host, ProxyPort: port})

	if _, err := d.Dial("tcp", "example.com:443"); err == nil {
		t.Fatal("Dial devolvió nil con un 407 sin challenge")
	}
	if locked, reason := d.IsAuthLocked(); locked {
		t.Fatalf("un 407 en una conexión normal bloqueó la cuenta (%s): todas las conexiones nuevas quedan muertas", reason)
	}
}
