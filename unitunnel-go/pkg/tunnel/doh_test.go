package tunnel

import "testing"

// A failed DoH lookup must answer SERVFAIL (not stay silent), otherwise every
// Windows resolver query waits for its 2 s timeout.
func TestServfailBuildsValidResponse(t *testing.T) {
	query := []byte{
		0x12, 0x34, // ID
		0x01, 0x00, // flags: RD
		0x00, 0x01, // QDCOUNT = 1
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, // AN/NS/AR = 0
		3, 'w', 'w', 'w',
		6, 'g', 'o', 'o', 'g', 'l', 'e',
		3, 'c', 'o', 'm',
		0,
		0x00, 0x01, 0x00, 0x01, // QTYPE=A, QCLASS=IN
	}
	extra := append([]byte(nil), query...)
	extra = append(extra, 0x00, 0x00, 0x29, 0x10, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00) // trailing OPT

	resp := servfail(extra)
	if len(resp) != len(query) {
		t.Fatalf("servfail() len = %d, want %d (header + question only)", len(resp), len(query))
	}
	if resp[0] != 0x12 || resp[1] != 0x34 {
		t.Fatalf("servfail() lost the query ID: %x%x", resp[0], resp[1])
	}
	if resp[2]&0x80 == 0 {
		t.Fatal("servfail() did not set QR=1 (response bit)")
	}
	if resp[3]&0x0f != 0x02 {
		t.Fatalf("servfail() RCODE = %d, want 2 (SERVFAIL)", resp[3]&0x0f)
	}
	if resp[4] != 0x00 || resp[5] != 0x01 {
		t.Fatalf("servfail() changed QDCOUNT: %x%x", resp[4], resp[5])
	}
	for i := 6; i < 12; i++ {
		if resp[i] != 0 {
			t.Fatalf("servfail() answer counts must be zero, byte %d = %d", i, resp[i])
		}
	}
	if servfail([]byte{0x12, 0x34}) != nil {
		t.Fatal("servfail() must return nil for a truncated query")
	}
}
