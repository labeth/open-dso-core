// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"fmt"
	"math"
	"slices"
	"testing"
)

// A line of made bits has the same edges wherever the trace's middle lies on
// the screen, and off it.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func TestBitsSliceAtAnyMiddle(t *testing.T) {
	l := &EdgeLine{N: 400, First: 1, At: []int{50, 60, 90, 130, 300}}
	at := func(s sliced) (out []int) {
		for _, e := range s.edges {
			out = append(out, e.i*e.dir)
		}
		return out
	}
	want := at(l.slice(128, true))
	if len(want) != 5 {
		t.Fatalf("edges %v", want)
	}
	for _, thr := range []float64{-40, 0, 3, 20, 235, 254, 255, 300} {
		if got := at(l.slice(thr, true)); !slices.Equal(got, want) {
			t.Errorf("middle at %g: edges %v, want %v", thr, got, want)
		}
		if thr > 0 && thr < 255 {
			if got := at(sliceChannel(l.Samples(), thr, true)); !slices.Equal(got, want) {
				t.Errorf("samples, middle at %g: edges %v, want %v", thr, got, want)
			}
		}
	}
}

// A slow edge lies where the line crosses the threshold, not where a line
// through two samples further up meets it.
// TRLC-LINKS: REQ-DSO-018
func TestSlowEdgesLieAtTheThreshold(t *testing.T) {
	var codes []uint8
	for range 6 {
		for range 60 {
			codes = append(codes, 40)
		}
		for v := 40.; v < 210; v += (212 - v) / 25 { // a pull-up's rise
			codes = append(codes, uint8(v))
		}
		for range 60 {
			codes = append(codes, 210)
		}
	}
	for _, thr := range []float64{0, 80, 120, 170} {
		s := sliceChannel(codes, thr, thr > 0)
		if len(s.edges) != 11 {
			t.Fatalf("%d edges", len(s.edges))
		}
		last := -1.
		for _, e := range s.edges {
			a, b := float64(codes[int(math.Floor(e.x))]), float64(codes[int(math.Ceil(e.x))])
			if e.x <= last || min(a, b) > s.threshold || max(a, b) < s.threshold {
				t.Errorf("threshold %g: edge at %g between codes %g and %g, the last at %g", s.threshold, e.x, a, b, last)
			}
			last = e.x
		}
	}
}

// idleAround is a burst in n samples of the level it starts at.
// TRLC-LINKS: REQ-DSO-018
func idleAround(burst []uint8, n, at int) []uint8 {
	out := slices.Repeat([]uint8{burst[0]}, n)
	copy(out[at:], burst)
	return out
}

// Auto names a bus whose one short burst is far under a thousandth of the record.
// TRLC-LINKS: REQ-DSO-018
func TestAutodetectOneShortBurst(t *testing.T) {
	want := []int{0x48, 0x69, 0x55, 0xAA, 0x0F, 0xF0}
	clk, dat := spiWave(want, 5)
	const n = 1 << 20
	r, _ := AutodetectFast(idleAround(clk, n, 700000), idleAround(dat, n, 700000), 2e-9, "hex")
	if r.Proto != protoSPI || fmt.Sprint(r.Bytes) != fmt.Sprint(want) {
		t.Errorf("read as %q % x (%s)", r.Proto, r.Bytes, r.Error)
	}
}

// Auto on bursts of a fast bus looks at them once, not at the whole record
// again at the full rate.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestAutodetectFastBurstsAreReadOnce(t *testing.T) {
	msg := make([]int, 300)
	for i := range msg {
		msg[i] = i * 37 & 0xff
	}
	clk, dat := spiWave(msg, 5)
	const n = 1 << 20
	at := n - len(clk) - 5000
	c1, c2 := idleAround(clk, n, at), idleAround(dat, n, at)
	steps, cut := 0, 0
	r, _ := AutodetectStep(c1, c2, 2e-9, "hex", func() { steps++ })
	keep := activeBlocks(c1, c2)
	autodetectStrided(compact(c1, keep), compact(c2, keep), 2e-9, "hex", func() { cut++ })
	if r.Proto != protoSPI || len(r.Bytes) < 290 {
		t.Errorf("read as %q, %d bytes", r.Proto, len(r.Bytes))
	}
	if keep == nil || steps != cut {
		t.Errorf("%d decoders ran, %d on the bursts alone", steps, cut)
	}
}

// A UART beside a free clock of short pulses is a UART.
// TRLC-LINKS: REQ-DSO-018
func TestAutodetectUARTBesidePulseClock(t *testing.T) {
	want := []int{0x48, 0x69, 0x55, 0xAA, 0x41, 0x42, 0x43, 0x44}
	u := uartWave(want, 40)
	for _, duty := range []float64{.2, .8} {
		for _, per := range []int{35, 85} {
			ck := make([]uint8, len(u))
			for i := range ck {
				ck[i] = 40
				if float64(i%per) < duty*float64(per) {
					ck[i] = 210
				}
			}
			if share, n := phaseLock(new(clockScore(ck)), new(sliceChannel(u, 0, false))); n < 12 || share >= .6 {
				t.Errorf("duty %g, period %d: locked %.2f of %d edges", duty, per, share, n)
			}
			if r := Autodetect(u, ck, 1/(40*115200.0), "hex"); r.Proto != protoUART || r.Src != "C1" || fmt.Sprint(r.Bytes) != fmt.Sprint(want) {
				t.Errorf("duty %g, period %d: %s %s %v (%s)", duty, per, r.Proto, r.Src, r.Bytes, r.Error)
			}
		}
	}
}

// The wrong bytes a record opens with are gaps with the serial trigger's
// match as without it.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-018
func TestUARTAnchorKeepsTheOpeningGap(t *testing.T) {
	msg := []int{0x48, 0x69, 0x20, 0x55, 0xAA, 0x0F, 0xF0, 0x0A}
	const spb = 20
	w := uartBackToBack(msg, 2, 30, spb)
	second := (30+80+30)*spb + 4*10*spb // the second message's AA
	marked := 0
	for cut := 31 * spb; cut < (30+78)*spb; cut += 7 {
		rec, ct := w[cut:], 1/(115200.0*spb)
		plain := UART(rec, ct, UARTCfg{Baud: 115200})
		got := UART(rec, ct, UARTCfg{Baud: 115200, Anchor: float64(second-cut) + 9.5*spb, HasAnchor: true})
		if got.Text != plain.Text {
			t.Fatalf("opened %d samples in: %q, without the trigger %q", cut, got.Text, plain.Text)
		}
		if len(plain.Spans) > 0 && plain.Spans[0].Kind == "gap" {
			marked++
		}
	}
	if marked == 0 {
		t.Error("no record opened with a gap")
	}
}

// The frame after one that ends exactly the closing distance before the
// window's end keeps its start.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func TestStreamKeepsTheNextFramesStart(t *testing.T) {
	line := make([]uint8, 400)
	fill := func(a, b int, v uint8) {
		for i := a; i <= b; i++ {
			line[i] = v
		}
	}
	fill(5, 6, 200)
	fill(7, 69, 100)
	fill(70, 71, 200)
	fill(72, 130, 100)
	read := func(a, _ []uint8) Result { // a run of 200 is a start, of 100 data up to the next
		r := Result{OK: true}
		for i := 0; i < len(a); {
			j := i
			for j+1 < len(a) && a[j+1] == a[i] {
				j++
			}
			switch a[i] {
			case 200:
				r.Spans = append(r.Spans, Span{I0: i, I1: j, Kind: kindSOF})
			case 100:
				r.Spans = append(r.Spans, Span{I0: i, I1: j + 1, Kind: kindData, Text: "D"})
			}
			i = j + 1
		}
		return r
	}
	for first := 80; first < 100; first++ {
		d := NewStreamDecoder(read, 20, 50)
		fs := append(d.Push(line[:first], nil), d.Push(line[first:], nil)...)
		starts := []uint64{}
		for _, f := range fs {
			if f.Spans[0].Kind == kindSOF {
				starts = append(starts, f.I0)
			}
		}
		if !slices.Equal(starts, []uint64{5, 70}) {
			t.Errorf("a push of %d samples: frames start at %v", first, starts)
		}
	}
}
