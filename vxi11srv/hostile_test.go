// ENGMODEL-OWNER-UNIT: FU-DSO-VXI11SRV

package vxi11srv

import (
	"bytes"
	"testing"
)

// A read request for "as much as you have" (any size up to 0xFFFFFFFF) is
// answered with what is pending. On a 32-bit scope the size does not fit an
// int; run with GOARCH=386 to see that case on a PC.
// TRLC-LINKS: REQ-DSO-024
func TestReadRequestSizeAnyValue(t *testing.T) {
	_, port := startTest(t)
	tc := dial(t, port)
	_, lid := tc.createLink(t)
	for _, size := range []uint32{0x7FFFFFFF, 0x80000000, 0xFFFFFFFE, 0xFFFFFFFF} {
		tc.write(t, lid, "*IDN?\n")
		errc, reason, data := tc.read(t, lid, size)
		if errc != errOK || reason != reasonEND || string(data) != "Siglent,TEST,0,0\n" {
			t.Errorf("requestSize %#x: err=%d reason=%d data=%q", size, errc, reason, data)
		}
	}
}

// A fragment length that would overflow the total on a 32-bit scope is
// refused as too large, whatever came before it.
// TRLC-LINKS: REQ-DSO-024
func TestReadRecordRefusesHugeSecondFragment(t *testing.T) {
	for _, n := range []byte{0x7F, 0x00} {
		in := []byte{0, 0, 0, 4, 1, 2, 3, 4, n, 0xFF, 0xFF, 0xFF}
		if msg, err := readRecord(bytes.NewReader(in)); err == nil {
			t.Errorf("fragment length %#x...: took %d bytes, want an error", n, len(msg))
		}
	}
}
