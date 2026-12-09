package tunnel

import (
	"bytes"
	"encoding/binary"
	"io"
	"testing"
)

type chunkedReader struct {
	data      []byte
	chunkSize int
	pos       int
}

func (c *chunkedReader) Read(p []byte) (int, error) {
	if c.pos >= len(c.data) {
		return 0, io.EOF
	}
	end := c.pos + c.chunkSize
	if end > len(c.data) {
		end = len(c.data)
	}
	n := copy(p, c.data[c.pos:end])
	c.pos += n
	return n, nil
}

func buildTestClientHello(host string, paddingExtLen int) []byte {
	var body bytes.Buffer
	// Version TLS 1.2 (2 bytes) + Random (32 bytes)
	body.Write([]byte{0x03, 0x03})
	body.Write(make([]byte, 32))
	// Session ID len (0)
	body.WriteByte(0x00)
	// Cipher Suites (len=2: TLS_AES_128_GCM_SHA256)
	body.Write([]byte{0x00, 0x02, 0x13, 0x01})
	// Compression methods (len=1: null)
	body.Write([]byte{0x01, 0x00})

	var exts bytes.Buffer
	if paddingExtLen > 0 {
		_ = binary.Write(&exts, binary.BigEndian, uint16(0x0033)) // key_share simulation
		_ = binary.Write(&exts, binary.BigEndian, uint16(paddingExtLen))
		exts.Write(make([]byte, paddingExtLen))
	}

	// SNI extension (0x0000)
	var sniPayload bytes.Buffer
	_ = binary.Write(&sniPayload, binary.BigEndian, uint16(3+len(host)))
	sniPayload.WriteByte(0x00)
	_ = binary.Write(&sniPayload, binary.BigEndian, uint16(len(host)))
	sniPayload.WriteString(host)

	_ = binary.Write(&exts, binary.BigEndian, uint16(0x0000))
	_ = binary.Write(&exts, binary.BigEndian, uint16(sniPayload.Len()))
	exts.Write(sniPayload.Bytes())

	_ = binary.Write(&body, binary.BigEndian, uint16(exts.Len()))
	body.Write(exts.Bytes())

	// Handshake header: 0x01 + 3-byte length
	hsLen := body.Len()
	var hs bytes.Buffer
	hs.WriteByte(0x01)
	hs.WriteByte(byte(hsLen >> 16))
	hs.WriteByte(byte(hsLen >> 8))
	hs.WriteByte(byte(hsLen))
	hs.Write(body.Bytes())

	// TLS Record header: 0x16 0x03 0x01 + 2-byte length
	var rec bytes.Buffer
	rec.Write([]byte{0x16, 0x03, 0x01})
	_ = binary.Write(&rec, binary.BigEndian, uint16(hs.Len()))
	rec.Write(hs.Bytes())
	return rec.Bytes()
}

func TestReadTLSClientHelloFragmented(t *testing.T) {
	pkt := buildTestClientHello("web.whatsapp.com", 1600)
	if len(pkt) <= 1460 {
		t.Fatalf("expected packet > 1460 bytes, got %d", len(pkt))
	}

	// Simulate multi-segment TCP arrival (e.g., 700 bytes per read)
	r := &chunkedReader{data: pkt, chunkSize: 700}
	got, err := ReadTLSClientHello(r)
	if err != nil {
		t.Fatalf("ReadTLSClientHello failed: %v", err)
	}
	if len(got) != len(pkt) {
		t.Fatalf("expected %d bytes, got %d", len(pkt), len(got))
	}

	sni := ExtractSNI(got)
	if sni != "web.whatsapp.com" {
		t.Fatalf("ExtractSNI() = %q, want %q", sni, "web.whatsapp.com")
	}
}

func TestReadTLSClientHelloTinyHeaderSplit(t *testing.T) {
	pkt := buildTestClientHello("w4.web.whatsapp.com", 1200)
	r := &chunkedReader{data: pkt, chunkSize: 2}
	got, err := ReadTLSClientHello(r)
	if err != nil {
		t.Fatalf("ReadTLSClientHello failed: %v", err)
	}
	if sni := ExtractSNI(got); sni != "w4.web.whatsapp.com" {
		t.Fatalf("ExtractSNI() = %q, want %q", sni, "w4.web.whatsapp.com")
	}
}

func TestReadTLSClientHelloNonTLS(t *testing.T) {
	raw := []byte("SSH-2.0-OpenSSH_9.0\r\n")
	got, err := ReadTLSClientHello(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !bytes.Equal(got, raw) {
		t.Fatalf("got %q, want %q", got, raw)
	}
}

func TestDNSMappingCache(t *testing.T) {
	RecordDNSMapping("157.240.22.60", "web.whatsapp.com.")
	if got := LookupDomainByIP("157.240.22.60"); got != "web.whatsapp.com" {
		t.Fatalf("LookupDomainByIP() = %q, want %q", got, "web.whatsapp.com")
	}
}
