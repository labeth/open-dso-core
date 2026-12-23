// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
)

var hdTestGround = RGB(5, 10, 16)

// hdFormat12 is the SDS800X HD's 12-bit code format.
var hdFormat12 = sample.CodeFormat{Bits: 12, Storage: sample.U16, Shift: 4, Max: 0xfff0, Mid: 0x8000}

// hdRecord is n samples of a ringing square on a sine, with spikes.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func hdRecord(n int, seed uint64) *sample.Trace {
	r := rand.New(rand.NewPCG(seed, 1))
	q := make([]uint16, n)
	held := make([]bool, n)
	for i := range q {
		x := float64(i) / float64(n)
		v := 128 + 40*math.Sin(x*40+float64(seed)) + 25*math.Copysign(1, math.Sin(x*90)) + 3*r.NormFloat64()
		if r.IntN(n/7+1) == 0 {
			v += 90
		}
		q[i] = uint16(min(max(v, 0), 255.9)*256) & 0xfff0
		held[i] = x > 0.3 && x < 0.4
	}
	return &sample.Trace{Format: hdFormat12, Codes16: q, Valid: n, CodesPerDiv: 30 * 256, Held: held}
}

// checkTraces draws traces ts by the tracer and one after another by fine.go,
// and wants the same page.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func checkTraces(t *testing.T, tr *HDTracer, p *HDPlot, what string) {
	t.Helper()
	got, want := NewImage32(&Metrics1024x600, hal.ARGB8888), NewImage32(&Metrics1024x600, hal.ARGB8888)
	slow := pixelCanvas{NewImage32(&Metrics1024x600, hal.ARGB8888)}
	got.Fill(hdTestGround)
	want.Fill(hdTestGround)
	slow.Fill(hdTestGround)
	wm := winMetrics(&Metrics1024x600, p.R.Dx(), p.R.Dy())
	for i := range p.Traces {
		x := &p.Traces[i]
		x.Held = heldColor(hal.ARGB8888, x.Color)
		drawFineTraceID(windowOf(want, p.R.Min.X, p.R.Min.Y, wm), hdRefPlot(wm, 30), traceID{}, x.Rec.Codes16[:x.Rec.Valid], x.Rec.Held, p.Span, p.From, p.Flags.Has(sample.Interp), x.Color, 0, int(x.Zoom), x.Cpl, x.Inv)
	}
	tr.Draw(got, p)
	if n := hdPixelsApart(got, want); n != 0 {
		t.Fatalf("%s: %d pixels differ from fine.go", what, n)
	}
	tr.Draw(slow, p) // the same record again, through the canvas's methods
	if n := hdPixelsApart(got, slow.Image32); n != 0 {
		t.Fatalf("%s: %d pixels differ on another canvas", what, n)
	}
}

// pixelCanvas hides an Image32 from the paths that write its memory.
type pixelCanvas struct{ *Image32 }

// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func hdPixelsApart(a, b *Image32) int {
	n := 0
	for i, v := range a.pix {
		if v != b.pix[i] {
			n++
		}
	}
	return n
}

// Four traces have the pixels of fine.go, drawn one after the other: in every
// width of the touch layout, dense and sparse, zoomed, coupled, inverted, with
// the window anywhere on the record.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402, REQ-DSO-096
func TestHDTracesMatchFine(t *testing.T) {
	recs := map[int][4]*sample.Trace{}
	for _, n := range []int{300, 1700, 20000} {
		recs[n] = [4]*sample.Trace{hdRecord(n, 1), hdRecord(n, 2), hdRecord(n, 3), hdRecord(n, 4)}
	}
	cols := [4]Color{RGB(255, 220, 0), RGB(255, 90, 200), RGB(0, 200, 240), RGB(80, 220, 80)}
	seq := uint64(0)
	for _, r := range []image.Rectangle{image.Rect(19, 50, 1019, 530), image.Rect(19, 50, 823, 530), image.Rect(10, 25, 1015, 575), image.Rect(19, 90, 823, 250)} {
		var tr HDTracer // one for all: nothing of a picture may stay for the next
		for n, rec := range recs {
			for _, w := range [][2]float64{{0, 1}, {0.2, 0.7}, {-0.3, 0.4}, {0.61803, 1.2}} {
				for look := range 6 {
					seq++
					p := HDPlot{R: r, Seq: seq, Ground: hdTestGround}
					p.SetWindow(n, w)
					dense := float64(p.Span) > 1.5*float64(r.Dx())
					p.Flags.Set(sample.Interp, look == 5)
					for ch := range rec {
						x := *rec[ch]
						if look != 1 || !dense { // held stretches: where one is drawn on fine.go's dense path
							x.Held = nil
						}
						p.Traces = append(p.Traces, HDTrace{Rec: &x, Color: cols[ch], Zoom: float64(1 + look/4), Cpl: []int{dsp.CoupleDC, dsp.CoupleDC, dsp.CoupleAC, dsp.CoupleGND, dsp.CoupleAC, dsp.CoupleDC}[look], Inv: look%2 == 1})
					}
					checkTraces(t, &tr, &p, fmt.Sprintf("%v, %d samples, window %v, look %d", r, n, w, look))
				}
			}
		}
	}
}

// A record of other words has the pixels of its 8-bit view with the Q8.8
// words, though no copy of it is made.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func TestHDTracesReadEveryFormat(t *testing.T) {
	base := hdRecord(9000, 5)
	base.Held = nil
	draw := func(tr *sample.Trace, cpl int) *Image32 {
		im := NewImage32(&Metrics1024x600, hal.ARGB8888)
		var d HDTracer
		d.Draw(im, &HDPlot{R: image.Rect(19, 50, 1019, 530), Span: tr.Valid, Traces: []HDTrace{{Rec: tr, Color: RGB(255, 255, 0), Cpl: cpl}}})
		return im
	}
	right := *base // the same codes, right-aligned
	right.Format = sample.CodeFormat{Bits: 12, Storage: sample.U16, Max: 4095, Mid: 2048}
	right.CodesPerDiv = 30 * 16
	right.Codes16 = make([]uint16, base.Valid)
	prec := sample.Trace{Format: sample.Format8, Codes8: make([]uint8, base.Valid), Precision: base.Codes16, PrecisionFrac: 8, Valid: base.Valid, CodesPerDiv: 30}
	for i, w := range base.Codes16 {
		right.Codes16[i] = w >> 4
	}
	for _, cpl := range []int{dsp.CoupleDC, dsp.CoupleAC} {
		want := draw(base, cpl)
		for name, tr := range map[string]*sample.Trace{"right-aligned": &right, "precision": &prec} {
			if n := hdPixelsApart(draw(tr, cpl), want); n != 0 {
				t.Errorf("%s words, coupling %d: %d pixels differ", name, cpl, n)
			}
		}
	}
	codes := sample.Trace{Format: sample.Format8, Codes8: make([]uint8, base.Valid), Valid: base.Valid, CodesPerDiv: 30}
	whole := *base
	whole.Codes16 = make([]uint16, base.Valid)
	for i, w := range base.Codes16 {
		codes.Codes8[i], whole.Codes16[i] = uint8(w>>8), w&0xff00
	}
	if n := hdPixelsApart(draw(&codes, dsp.CoupleDC), draw(&whole, dsp.CoupleDC)); n != 0 {
		t.Errorf("8-bit codes: %d pixels differ", n)
	}
}

// A peak-detect record's columns reach from its least to its greatest value,
// joined where they do not touch, and no pixel is missing between.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func TestHDEnvelope(t *testing.T) {
	const pairs = 5000
	tr := sample.Trace{Format: hdFormat12, Valid: 2 * pairs, CodesPerDiv: 30 * 256}
	for i := range pairs {
		c := 0x8000 + 0x5000*math.Sin(float64(i)/300)
		if i > 3000 {
			c -= 0x2000 // a step no pair spans
		}
		lo, hi := uint16(c-0x180), uint16(c+0x180)
		if i == 1234 {
			hi = 0xf000
		}
		tr.Min16, tr.Max16 = append(tr.Min16, lo), append(tr.Max16, hi)
		tr.Codes16 = append(tr.Codes16, lo, hi)
	}
	im := NewImage32(&Metrics1024x600, hal.ARGB8888)
	r := image.Rect(19, 50, 823, 530)
	col := RGB(255, 255, 0)
	var d HDTracer
	d.Draw(im, &HDPlot{R: r, Span: 2 * pairs, Flags: sample.Envelope, Traces: []HDTrace{{Rec: &tr, Color: col}}})
	rows := hdRows{z: 1, p: &d.plot, direct: true}
	prevTop, prevBot := 0, r.Dy()
	for x := range r.Dx() {
		top, bot, n := -1, -1, 0
		for y := range r.Dy() {
			if im.At(r.Min.X+x, r.Min.Y+y) == col {
				if top < 0 {
					top = y
				}
				bot = y
				n++
			}
		}
		if n == 0 || n != bot-top+1 || top > prevBot+1 || bot < prevTop-1 {
			t.Fatalf("column %d: rows %d to %d with %d pixels after %d to %d", x, top, bot, n, prevTop, prevBot)
		}
		if x == 1234*r.Dx()/pairs && top > int(rows.of(0xf000)) {
			t.Fatalf("column %d reaches row %d: the peak is lost", x, top)
		}
		prevTop, prevBot = top, bot
	}
	eight := sample.Trace{Format: sample.Format8, CodesPerDiv: 30, Min8: []uint8{100, 90}, Max8: []uint8{110, 95}}
	d.Draw(im, &HDPlot{R: r, Flags: sample.Envelope, Traces: []HDTrace{{Rec: &eight, Color: RGB(1, 2, 3), Inv: true, Cpl: dsp.CoupleAC}}})
}

// The halo lies on the free pixels above, below and left of the line, and
// changes no pixel of a line.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func TestHDHalo(t *testing.T) {
	r := image.Rect(19, 50, 823, 530)
	line, halo := RGB(250, 250, 0), RGB(60, 60, 10)
	p := HDPlot{R: r, Span: 20000, Traces: []HDTrace{{Rec: hdRecord(20000, 7), Color: line}}}
	p.Traces[0].Rec.Held = nil
	plain, with := NewImage32(&Metrics1024x600, hal.ARGB8888), NewImage32(&Metrics1024x600, hal.ARGB8888)
	var d HDTracer
	d.Draw(plain, &p)
	p.Traces[0].Halo = halo
	d.Draw(with, &p)
	in := func(x, y int) bool { return image.Pt(x, y).In(r) && plain.At(x, y) == line }
	for y := range 600 {
		for x := range 1024 {
			want := Transparent
			switch at := image.Pt(x, y); {
			case in(x, y):
				want = line
			case at.In(r) && (in(x+1, y) || in(x, y-1) || in(x, y+1)):
				want = halo
			}
			if got := with.At(x, y); got != want {
				t.Fatalf("pixel (%d,%d) is %#x, want %#x", x, y, got, want)
			}
		}
	}
}

// An old trace fades with time, step by step toward the ground, in its own
// hue and under the new trace, and is gone when its time is up; for ever, it
// stays; and a cleared or resized plot has none.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func TestHDAfterglow(t *testing.T) {
	r := image.Rect(19, 50, 823, 530)
	flat := func(w uint16) *sample.Trace {
		q := make([]uint16, 3000)
		for i := range q {
			q[i] = w
		}
		return &sample.Trace{Format: hdFormat12, Codes16: q, Valid: len(q), CodesPerDiv: 30 * 256}
	}
	old, now, col := flat(0x9000), flat(0x7000), RGB(250, 240, 0)
	ground := RGB(240, 240, 240) // a light skin: it fades up
	im := NewImage32(&Metrics1024x600, hal.ARGB8888)
	var d HDTracer
	draw := func(rec *sample.Trace, persist, since time.Duration) {
		im.Fill(ground)
		d.Draw(im, &HDPlot{R: r, Span: 3000, Ground: ground, Persist: persist, Since: since, Traces: []HDTrace{{Rec: rec, Color: col}}})
	}
	rowOf := func(w uint16) int {
		rows := hdRows{z: 1, p: &d.plot, direct: true}
		return r.Min.Y + int(rows.of(w))
	}
	draw(old, time.Second, 0)
	last := 0
	for k := range 30 {
		draw(now, time.Second, 40*time.Millisecond)
		c := im.At(100, rowOf(0x9000))
		if im.At(100, rowOf(0x7000)) != col {
			t.Fatal("the new trace is not in its own colour")
		}
		_, _, b := c.channels()
		if k < 24 && (c == ground || c == col || int(b) < last) || k >= 25 && c != ground {
			t.Fatalf("after %d ms: %#x, blue was %d", 40*(k+1), c, last)
		}
		last = int(b)
	}
	draw(old, HDForever, 0)
	for range 100 {
		draw(now, HDForever, time.Hour)
	}
	if im.At(100, rowOf(0x9000)) == ground {
		t.Fatal("a trace kept for ever is gone")
	}
	d.Clear()
	draw(now, HDForever, 0)
	if im.At(100, rowOf(0x9000)) != ground {
		t.Fatal("a cleared trace is still there")
	}
	draw(old, 0, 0)
	draw(now, time.Second, 0)
	if im.At(100, rowOf(0x9000)) != ground {
		t.Fatal("a trace drawn without persistence came back")
	}
}

// Nothing to draw, or a plot off the canvas, draws nothing it should not.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func TestHDNothingToDraw(t *testing.T) {
	im := NewImage32(&Metrics1024x600, hal.ARGB8888)
	var d HDTracer
	d.Clear()
	empty := &sample.Trace{Format: hdFormat12, Valid: 9}
	d.Draw(im, &HDPlot{Traces: []HDTrace{{Rec: empty}}})
	d.Draw(im, &HDPlot{R: image.Rect(0, 0, 100, 100), Span: 10, Traces: []HDTrace{{}, {Rec: empty}}})
	if !bytes.Equal(im.Pix, make([]byte, len(im.Pix))) {
		t.Fatal("pixels without a trace")
	}
	d.Draw(im, &HDPlot{R: image.Rect(-50, 500, 950, 700), Span: 3000, Traces: []HDTrace{{Rec: hdRecord(3000, 1), Color: 0xffffffff, Halo: 0xff808080}}})
	d.Draw(im, &HDPlot{R: image.Rect(900, 0, 903, 1), Span: 3000, Persist: time.Second, Traces: []HDTrace{{Rec: hdRecord(3000, 1), Color: 0xffffffff, Halo: 0xff808080}}})
}

// The columns' extremes are those of a plain search, for every length and
// alignment of a column.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func TestHDMinMax(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	s := make([]uint16, 3000)
	for i := range s {
		s[i] = uint16(r.Uint32())
	}
	for n := 1; n <= 200; n++ {
		var lo, hi []int32
		for a := range 40 {
			at := a * 61
			lo, hi = append(lo, int32(at)), append(hi, int32(at+n-1))
		}
		mn, mx := make([]uint16, len(lo)), make([]uint16, len(lo))
		hdMinMax16(s, lo, hi, mn, mx)
		for i := range lo {
			a, b := s[lo[i]], s[lo[i]]
			for _, v := range s[lo[i] : hi[i]+1] {
				a, b = min(a, v), max(b, v)
			}
			if mn[i] != a || mx[i] != b {
				t.Fatalf("%d samples from %d: %#x to %#x, want %#x to %#x", n, lo[i], mn[i], mx[i], a, b)
			}
		}
	}
	defer func() {
		if recover() == nil {
			t.Fatal("a column beyond the record was read")
		}
	}()
	hdMinMax16(s[:10], []int32{5}, []int32{10}, make([]uint16, 1), make([]uint16, 1))
}

// A window in parts of the record is the same one in samples; one that means
// a whole sample is that sample, whatever the division's rounding.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func TestHDSetWindow(t *testing.T) {
	var p HDPlot
	for i := range 1000 {
		p.SetWindow(1000, [2]float64{float64(i) / 1000, float64(i+250) / 1000})
		if p.From != float64(i) || p.Span != 250 {
			t.Fatalf("window from sample %d: from %v, %d samples", i, p.From, p.Span)
		}
	}
	p.SetWindow(10, [2]float64{0.55, 0.55})
	if p.From != 5.5 || p.Span != 1 {
		t.Fatalf("an empty window: from %v, %d samples", p.From, p.Span)
	}
}
