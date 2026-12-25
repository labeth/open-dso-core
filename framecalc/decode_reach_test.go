// ENGMODEL-OWNER-UNIT: FU-DSO-FRAMECALC

package framecalc_test

import (
	"slices"
	"testing"

	"github.com/labeth/open-dso-core/analysis"
	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
)

const (
	uartBit    = 5   // samples
	uartPacket = 750 // samples from one packet to the next
)

// numbered is a frame of n samples of a UART whose packets of ten bytes end in
// their number, more edges than one decode takes.
func numbered(n, trigger int) *sample.Frame {
	c := slices.Repeat([]uint8{168}, n)
	for k := 0; (k+1)*uartPacket <= n; k++ {
		at := k*uartPacket + 100
		for i := range 10 {
			b := 0x55
			switch i {
			case 8:
				b = k >> 8
			case 9:
				b = k & 255
			}
			for bit, w := 0, b<<1|1<<9; bit < 10; bit++ {
				if w>>bit&1 == 0 {
					for x := range uartBit {
						c[at+(i*10+bit)*uartBit+x] = 88
					}
				}
			}
		}
	}
	return &sample.Frame{SampleS: 2e-9, TriggerAt: float64(trigger), Traces: []sample.Trace{{Codes8: c, Valid: n}}}
}

// whole are the numbers of the whole packets of r, which have to be where they
// were sent.
func whole(t *testing.T, r decode.Result, n int) map[int]bool {
	t.Helper()
	got := map[int]bool{}
	for _, p := range analysis.Packets(r, n) {
		if !p.Complete {
			continue
		}
		if len(p.Bytes) != 10 || p.Bad() {
			t.Errorf("a packet at %d to %d reads % x", p.I0, p.I1, p.Bytes)
			continue
		}
		k := int(p.Bytes[8])<<8 | int(p.Bytes[9])
		if at := k*uartPacket + 100; p.I0 < at-uartBit || p.I0 > at+uartBit {
			t.Errorf("packet %d is at %d, sent at %d", k, p.I0, at)
		}
		got[k] = true
	}
	return got
}

// A record with more edges than a decode takes is decoded where the view is,
// at both ends and between, and always at the trigger and at the marks; what
// is asked for next to it is the same decode.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestADecodeIsWhereTheViewIs(t *testing.T) {
	const n, last = 2 << 20, 2<<20/uartPacket - 1
	const mid = last / 2
	f := numbered(n, mid*uartPacket+300)
	p := framecalc.DecodeParams{Proto: framecalc.ProtoUART, Baud: 100e6}
	for _, id := range []uint64{0, 77} { // not cached, cached
		f.ContentID = id
		for _, k := range []int{1, last / 4, mid, last - 1} {
			at := framecalc.Focus{I0: k*uartPacket - 200, I1: (k+1)*uartPacket + 200, Marks: [3]int{(last/8)*uartPacket + 300}}
			r := framecalc.DecodeAt(f, p, at)
			if !r.OK || len(r.Parts) == 0 {
				t.Fatalf("view at packet %d: %q, parts %v", k, r.Error, r.Parts)
			}
			got := whole(t, r, n)
			for _, want := range []int{k, mid, last / 8} {
				if !got[want] {
					t.Errorf("view at packet %d: packet %d is not among the %d decoded, of %v", k, want, len(got), r.Parts)
				}
			}
			if near := framecalc.Decode(f, p); id != 0 && !slices.Equal(near.Parts, r.Parts) {
				t.Errorf("view at packet %d: a reader without one has %v, not %v", k, near.Parts, r.Parts)
			}
		}
		// the whole record on the screen: its middle, both ways from there
		got := whole(t, framecalc.DecodeAt(f, p, framecalc.Focus{I1: n}), n)
		if !got[mid-300] || !got[mid+300] {
			t.Errorf("%d packets of the whole view, not those about its middle", len(got))
		}
	}
	short := numbered(1<<17, 1<<16)
	if r := framecalc.Decode(short, p); len(r.Parts) != 0 || len(whole(t, r, 1<<17)) != 1<<17/uartPacket {
		t.Errorf("a short record is decoded in parts %v", r.Parts)
	}
}

// Lines that only toggle read as tens of thousands of empty packets: a decode
// of them ends at a number of them, on either line order.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestADecodeOfTooManyPacketsIsShorter(t *testing.T) {
	const n, half = 1 << 20, 5
	a, b := make([]uint8, n), make([]uint8, n)
	for i := range n {
		a[i], b[i] = 88, 88
		if i/half%2 == 0 {
			a[i] = 168
		}
		if (i+half/2)/half%2 == 0 {
			b[i] = 168
		}
	}
	f := &sample.Frame{SampleS: 2e-9, TriggerAt: -1, Traces: []sample.Trace{{Codes8: a, Valid: n}, {Ch: 1, Codes8: b, Valid: n}}}
	for _, p := range []framecalc.DecodeParams{{Proto: framecalc.ProtoI2C, ChB: 1}, {Proto: framecalc.ProtoI2C, ChA: 1}, {Proto: framecalc.ProtoSPI, ChB: 1}} {
		r := framecalc.Decode(f, p)
		if ps := analysis.Packets(r, n); len(r.Parts) != 1 || len(ps) > 4200 {
			t.Errorf("protocol %d: %d packets of %v", p.Proto, len(ps), r.Parts)
		}
		if len(r.Parts) == 1 && (r.Parts[0].From > n/2 || r.Parts[0].Upto < n/2) {
			t.Errorf("protocol %d: decoded %v, not about the middle", p.Proto, r.Parts)
		}
	}
}
