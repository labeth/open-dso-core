// ENGMODEL-OWNER-UNIT: FU-DSO-ANALYSIS

package analysis

import (
	"bytes"
	"testing"

	"github.com/labeth/open-dso-core/decode"
)

// An SPI packet cut anywhere by the record's start or end is never read as
// other bytes: what is read of it is its own last (or first) bytes, it is
// marked cut, and the whole packets beside it are listed whole. The strip
// showed "34 90 2A D5 07 F8 05" for the rest of 48 69 20 55 AA 0F F0 0A.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestSPICutPacketReadsNoOtherBytes(t *testing.T) {
	const h = 10
	msg := []byte{0x48, 0x69, 0x20, 0x55, 0xAA, 0x0F, 0xF0, 0x0A}
	clk, data := spiBus([][]byte{msg, msg, msg}, h, 60, 60)
	one := len(clk) / 3
	cfg := decode.SPICfg{MSB: true, Record: true}
	for at := range one + 1 {
		n := len(clk) - at
		ps := Packets(decode.SPI(clk[at:], data[at:], 1e-7, cfg), n)
		if len(ps) < 2 {
			t.Fatalf("cut at %d: %d packets", at, len(ps))
		}
		for i, p := range ps {
			if p.Complete && !bytes.Equal(p.Bytes, msg) || !p.Complete && (i > 0 && i < len(ps)-1 || !bytes.HasSuffix(msg, p.Bytes)) {
				t.Fatalf("cut at %d: packet %d reads % X (whole %v)", at, i, p.Bytes, p.Complete)
			}
		}
		n = len(clk) - at
		ps = Packets(decode.SPI(clk[:n], data[:n], 1e-7, cfg), n)
		for i, p := range ps {
			if p.Complete && !bytes.Equal(p.Bytes, msg) || !p.Complete && (i > 0 && i < len(ps)-1 || !bytes.HasPrefix(msg, p.Bytes)) {
				t.Fatalf("ended %d early: packet %d reads % X (whole %v)", at, i, p.Bytes, p.Complete)
			}
		}
	}
	// A record all inside one burst says nowhere where a byte starts.
	first := decode.SPI(clk, data, 1e-7, cfg).Spans[0].I0
	for at := first; at < first+20*h; at++ {
		r := decode.SPI(clk[at:at+60*h], data[at:at+60*h], 1e-7, cfg)
		if !r.OK || len(r.Bytes) != 0 {
			t.Fatalf("inside a burst from %d: ok %v, % X", at, r.OK, r.Bytes)
		}
	}
}
