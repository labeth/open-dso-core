// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"runtime"
	"strings"
	"testing"
)

// uartBackToBack is 8N1 UART with no idle between the characters (the bench
// line), messages repeated after idle bits of gap, at spb samples a bit.
// TRLC-LINKS: REQ-DSO-018
func uartBackToBack(msg []int, repeats, gap, spb int) []uint8 {
	var w []uint8
	push := func(bit, k int) {
		v := uint8(40)
		if bit == 1 {
			v = 210
		}
		for range k {
			w = append(w, v)
		}
	}
	for range repeats {
		push(1, gap*spb)
		for _, b := range msg {
			push(0, spb)
			for c := range 8 {
				push((b>>c)&1, spb)
			}
			push(1, spb)
		}
	}
	push(1, gap*spb)
	return w
}

// A record that opens inside back-to-back characters has no idle to frame
// them by; the owner's serial trigger on AA at 20 us/div read A5 and three
// ER characters on a line carrying 20 55 AA 0F. The hardware's match fixes
// the framing: with its point (inside the matched character's stop bit) as
// the anchor, every character back to back with it reads as sent.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-018
func TestUARTAnchorFramesBackToBackTraffic(t *testing.T) {
	msg := []int{0x48, 0x69, 0x20, 0x55, 0xAA, 0x0F, 0xF0, 0x0A}
	const spb = 20
	w := uartBackToBack(msg, 2, 30, spb)
	aaStart := 30*spb + 4*10*spb // the first message's AA
	for _, cut := range []int{2*10*spb + 3*spb, 2*10*spb + 7*spb, 3*10*spb + 1*spb, 3*10*spb + 5*spb} {
		rec := w[30*spb+cut : aaStart+5*10*spb]         // opens inside 20 or 55, ends inside 0A..
		for _, into := range []float64{9.2, 9.5, 9.9} { // the match's point within the stop bit
			anchor := float64(aaStart-(30*spb+cut)) + into*spb
			r := UART(rec, 1/(115200.0*spb), UARTCfg{Baud: 115200, Anchor: anchor, HasAnchor: true})
			got := strings.Fields(r.Text)
			want := []string{"55", "AA", "0F", "F0"} // 20 is cut by the record's start
			if cut >= 3*10*spb {
				want = want[1:] // and 55
			}
			joined := strings.Join(got, " ")
			if !strings.Contains(joined, strings.Join(want, " ")) || strings.Contains(joined, "!") {
				t.Fatalf("cut %d bits, anchor %.1f bits into the frame: read %q, want %v in sync", cut/spb, into, joined, want)
			}
		}
	}
	// without the anchor such a record misreads (the case the anchor is for)
	misread := 0
	for cut := 2 * 10 * spb; cut < 4*10*spb; cut += spb {
		r := UART(w[30*spb+cut:aaStart+5*10*spb], 1/(115200.0*spb), UARTCfg{Baud: 115200})
		if !strings.Contains(r.Text, "AA 0F F0") || strings.Contains(r.Text, "!") {
			misread++
		}
	}
	if misread == 0 {
		t.Fatalf("without the anchor every cut read in sync: the test no longer shows the case")
	}
	// an anchor where no clean frame is leaves the decode as it was
	plain := UART(w, 1/(115200.0*spb), UARTCfg{Baud: 115200})
	off := UART(w, 1/(115200.0*spb), UARTCfg{Baud: 115200, Anchor: 5, HasAnchor: true})
	if plain.Text != off.Text {
		t.Fatalf("an anchor on idle changed the decode: %q vs %q", off.Text, plain.Text)
	}
}

// The frames before a match cost each the same, whatever the traffic before
// it: 4096 of them are read without copying the ones already read each time.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-018
func TestUARTAnchorChainIsLinear(t *testing.T) {
	const spb, frames = 8, 4200
	msg := make([]int, frames)
	for i := range msg {
		msg[i] = i * 7 & 0xff
	}
	w := uartBackToBack(msg, 1, 30, spb)
	sl := sliceChannel(w, 0, false)
	cfg := UARTCfg{Baud: 115200, Anchor: float64(30*spb+(frames-1)*10*spb) + 9.5*spb, HasAnchor: true}
	reads := 0
	frameAt := func(start int) (Span, int, bool) {
		reads++
		return Span{I0: start, I1: start + 10*spb - 1, Kind: kindData}, 0, true
	}
	var chain []Span
	runtime.GC()
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	chain = uartAnchorChain(sl, cfg, spb, 8, 0, frameAt)
	runtime.ReadMemStats(&m1)
	if len(chain) != 4096 || reads != 4096 {
		t.Fatalf("%d frames of %d reads, want 4096", len(chain), reads)
	}
	for i := 1; i < len(chain); i++ {
		if chain[i].I0-chain[i-1].I0 != 10*spb {
			t.Fatalf("frame %d at %d after one at %d", i, chain[i].I0, chain[i-1].I0)
		}
	}
	if got := m1.TotalAlloc - m0.TotalAlloc; got > 1<<20 {
		t.Fatalf("%d bytes allocated for 4096 frames", got)
	}
}
