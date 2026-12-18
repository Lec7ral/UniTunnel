package traffic

import (
	"io"
	"net"
	"sync/atomic"
)

var (
	totalBytesRead    uint64
	totalBytesWritten uint64
	lastPingMS        int64
)

func AddRead(n int) {
	atomic.AddUint64(&totalBytesRead, uint64(n))
}

func AddWrite(n int) {
	atomic.AddUint64(&totalBytesWritten, uint64(n))
}

func SetPing(ms int64) {
	atomic.StoreInt64(&lastPingMS, ms)
}

func GetPing() int64 {
	return atomic.LoadInt64(&lastPingMS)
}

func GetTotals() (readMB float64, writeMB float64, totalMB float64) {
	r := atomic.LoadUint64(&totalBytesRead)
	w := atomic.LoadUint64(&totalBytesWritten)
	return float64(r) / (1024 * 1024), float64(w) / (1024 * 1024), float64(r+w) / (1024 * 1024)
}

// CountingPipe forwards bidirectional traffic while measuring bytes.
//
// Semantics match the UI: bytes flowing from dst to src are a *download* and
// are reported as read_mb; bytes flowing from src to dst are an *upload* and
// are reported as write_mb. Callers pass (localConn, remoteConn).
//
// closedBy names the side whose FIN/error arrived first: "cliente" (src) or
// "servidor" (dst). It is what tells a browser reload from a proxy/server
// dropping a long-lived tunnel.
//
// The returned error is non-nil only when a direction failed (reset, broken
// pipe); a clean EOF on both sides returns nil.
func CountingPipe(src, dst net.Conn) (closedBy string, err error) {
	type end struct {
		side string
		err  error
	}
	done := make(chan end, 2)

	// Upload direction: local client -> remote server.
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := src.Read(buf)
			if n > 0 {
				AddWrite(n)
				if _, wErr := dst.Write(buf[:n]); wErr != nil {
					done <- end{"cliente", wErr}
					return
				}
			}
			if err != nil {
				if err == io.EOF {
					halfCloseWrite(dst)
					done <- end{"cliente", nil}
				} else {
					done <- end{"cliente", err}
				}
				return
			}
		}
	}()

	// Download direction: remote server -> local client.
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := dst.Read(buf)
			if n > 0 {
				AddRead(n)
				if _, wErr := src.Write(buf[:n]); wErr != nil {
					done <- end{"servidor", wErr}
					return
				}
			}
			if err != nil {
				if err == io.EOF {
					halfCloseWrite(src)
					done <- end{"servidor", nil}
				} else {
					done <- end{"servidor", err}
				}
				return
			}
		}
	}()

	first := <-done
	if first.err != nil {
		// Hard error: the other direction cannot progress either.
		_ = src.Close()
		_ = dst.Close()
		return first.side, first.err
	}
	// Clean half-close: let the remaining direction drain before closing.
	<-done
	_ = src.Close()
	_ = dst.Close()
	return first.side, nil
}

// halfCloseWrite propagates EOF without tearing down the reverse direction.
func halfCloseWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}
