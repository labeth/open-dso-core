// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"bytes"
	"fmt"
	"math"
	"math/rand"
	"strconv"
	"testing"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// measFrame is two channels of noise about a square, record seq.
// TRLC-LINKS: REQ-DSO-021
func measFrame(rng *rand.Rand, seq uint64) *sample.Frame {
	f := &sample.Frame{}
	c1, c2 := make([]uint8, 4000), make([]uint8, 4000)
	for i := range c1 {
		c1[i] = uint8(70 + 90*(i/200%2) + rng.Intn(9))
		c2[i] = uint8(100 + 60*(i/333%2) + rng.Intn(9))
	}
	f.WinPoints, f.Traces = len(c1), []sample.Trace{{Codes8: c1, Valid: len(c1)}, {Ch: 1, Codes8: c2, Valid: len(c2)}}
	f.Seq, f.ContentID, f.SampleS = seq, seq, 1e-6
	return f
}

// The readouts' measurement, kept from picture to picture, is the one an
// uncached measurement gives after any one of its inputs changes: the
// record, V/div, offset, probe, coupling, invert, sample interval, channel.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-096
func TestChanMeasureFollowsEveryInput(t *testing.T) {
	rng := rand.New(rand.NewSource(4))
	f := measFrame(rng, 700001)
	hud := HUD{SampleS: 1e-6}
	for ch := range 2 {
		hud.Ch[ch] = Channel{VdivV: 1, Probe: 1}
	}
	ins := []struct {
		name string
		set  func(c *Channel)
	}{
		{"nothing", func(*Channel) {}},
		{"probe", func(c *Channel) { c.Probe = float64([]int{1, 10}[rng.Intn(2)]) }},
		{"coupling", func(c *Channel) { c.Cpl = rng.Intn(3) }},
		{"coupling AC", func(c *Channel) { c.Cpl = dsp.CoupleAC }},
		{"invert", func(c *Channel) { c.Inv = !c.Inv }},
	}
	record := func() { f = measFrame(rng, f.Seq+1) }
	for i := range 400 {
		ch, name := rng.Intn(2), "record"
		switch k := rng.Intn(len(ins) + 3); k {
		case len(ins): // another record; V/div and offset go with it: a record re-shown at another scale reads the same volts
			record()
			hud.Ch[ch].VdivV = []float64{0.5, 1, 2}[(i+1)%3]
			hud.Ch[ch].OffV += 0.25
		case len(ins) + 1:
			hud.SampleS *= 1.5
			name = "sample interval"
		case len(ins) + 2:
			record()
			for c := range measSlots { // the readouts' refresh is due
				measSlots[c].at = measSlots[c].at.Add(-measRefresh)
			}
		default:
			ins[k].set(&hud.Ch[ch])
			name = ins[k].name
		}
		if name == "record" { // within the refresh time a new record may keep the last figures, by design
			for c := range measSlots {
				measSlots[c].at = measSlots[c].at.Add(-measRefresh)
			}
		}
		orig := bytes.Clone(f.Codes8(ch))
		got := chanMeasure(f, hud, ch)
		g := *f
		g.Seq = 0 // uncached
		want := chanMeasure(&g, hud, ch)
		if fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", want) {
			t.Fatalf("step %d, after %s on C%d:\n got %+v\nwant %+v", i, name, ch+1, got, want)
		}
		if !bytes.Equal(orig, f.Codes8(ch)) {
			t.Fatal("the record was changed")
		}
	}
}

// The pictures of a coupled channel allocate nothing for its measurement.
// TRLC-LINKS: REQ-DSO-096, REQ-DSO-168
func TestChanMeasureCoupledAllocatesNothing(t *testing.T) {
	f := measFrame(rand.New(rand.NewSource(1)), 800001)
	hud := HUD{SampleS: 1e-6}
	hud.Ch[0] = Channel{VdivV: 1, Probe: 1, Cpl: dsp.CoupleAC}
	chanMeasure(f, hud, 0)
	if n := testing.AllocsPerRun(50, func() { chanMeasure(f, hud, 0) }); n > 0 {
		t.Errorf("%.0f allocations", n)
	}
}

// A page's kept windows are the ones asked for, and a window or an eye pane
// with almost no height, or none, draws without a panic.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211, REQ-DSO-215
func TestWindowsKeptAndEmpty(t *testing.T) {
	page := NewImage565(m800)
	rng := rand.New(rand.NewSource(2))
	for range 2000 {
		x, y := rng.Intn(3)*7, rng.Intn(3)*5
		wm := winMetrics(m800, 100+rng.Intn(2), 60+rng.Intn(2))
		w, h := wm.W, wm.H
		win, ok := windowOf(page, x, y, wm).(*Image565)
		if !ok || win.Metrics() != wm {
			t.Fatal("not a window of the page")
		}
		page.Fill(0)
		win.SetPixel(0, 0, colC1)
		win.SetPixel(w-1, h-1, colC1)
		if at565(page, x, y) == 0 || at565(page, x+w-1, y+h-1) == 0 {
			t.Fatalf("the window at (%d,%d) %dx%d is another", x, y, w, h)
		}
	}
	wm := winMetrics(m800, 700, 300)
	windowOf(page, 40, 60, wm)
	if n := testing.AllocsPerRun(50, func() { windowOf(page, 40, 60, wm) }); n > 0 {
		t.Errorf("a window asked for again: %.0f allocations", n)
	}

	const cols, rows = 384, 166
	e := &wsview.EyePane{Cols: cols, Rows: rows, Grid: make([]uint32, cols*rows), Max: 9, HasBox: true, Box: [4]int{10, 0, 30, rows}}
	for i := range e.Grid {
		e.Grid[i] = uint32(i % 10)
	}
	for h := -40; h < 60; h++ {
		wm := winMetrics(m800, 770, h)
		for _, sf := range []Canvas{NewImage565(m800), NewImage32(m800, hal.ARGB8888)} {
			win := windowOf(sf, 0, 480-max(h, 0), wm)
			drawShellEyePlot(win, e)
		}
	}
}

// The figures' powers of ten and decades are the library's.
// TRLC-LINKS: REQ-DSO-021
func TestFigureTables(t *testing.T) {
	for n := -20; n <= 20; n++ {
		if pow10(n) != math.Pow(10, float64(n)) {
			t.Fatalf("pow10(%d)", n)
		}
		for _, k := range []float64{1, 1 - 1e-9, 1 + 1e-9, 1 - 1e-16, 1 + 2.3e-16, 1.7, 9.99, 9.9999999, 9.9999999999} {
			x := math.Pow(10, float64(n)) * k
			if got, want := floorLog10(x), int(math.Floor(math.Log10(x))); got != want {
				t.Fatalf("floorLog10(%g) = %d, want %d", x, got, want)
			}
		}
	}
}

// A cut text is kept by its text, width and face, and never by the caller's
// buffer, which holds another text at the next picture.
// TRLC-LINKS: REQ-DSO-021
func TestFitTextKept(t *testing.T) {
	rng := rand.New(rand.NewSource(6))
	var buf [64]byte
	for i := range 5000 {
		b := append(strconv.AppendInt(buf[:0], int64(rng.Intn(400)), 10), " packets with a long note"...)
		w, f := 20+rng.Intn(90), []Face{fSans, fSansB, fMono}[rng.Intn(3)]
		got, want := fitText(bstr(b), w, f), string(b)
		if UIWidth(want, f) > w {
			want = cutTextUI(want, w, f)
		}
		if got != want {
			t.Fatalf("step %d: %q, want %q", i, got, want)
		}
	}
}

// The big reading stays in its cells and its strokes are the face's, larger.
// TRLC-LINKS: REQ-DSO-281
func TestUITextBig(t *testing.T) {
	for k := 1; k <= 5; k++ {
		sf := NewImage565(m800)
		const s = "13:12 mm"
		end := uiTextBig(sf, 40, 30, s, cFg, fSansB, k)
		if end != 40+k*UIWidth(s, fSansB) {
			t.Fatalf("scale %d: ends at %d", k, end)
		}
		lit := 0
		for y := range H {
			for x := range W {
				if at565(sf, x, y) == 0 {
					continue
				}
				lit++
				if x < 40-k || x >= end+k || y < 30 || y >= 30+k*uiFace(fSansB).Height() {
					t.Fatalf("scale %d: pixel (%d,%d) outside", k, x, y)
				}
			}
		}
		if lit < 100*k*k {
			t.Errorf("scale %d: only %d pixels", k, lit)
		}
	}
}

// A picture drawn again is the same picture, at every step of the count that
// takes the readings back from their own row into the plot, and the count goes
// on as if it had not been: the proof's fresh drawing was the sixtieth picture,
// and 14001 pixels of a healthy page were wrong.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-321, REQ-DSO-332
func TestDrawnAgainIsNoPictureMore(t *testing.T) {
	ResetShellHold()
	defer ResetShellHold()
	f := measFrame(rand.New(rand.NewSource(5)), 820001)
	hud := HUD{SampleS: 1e-6, Running: true, TdivS: 1e-4}
	hud.UI.WS, hud.UI.Scope = wsview.Scope, &wsview.ScopePane{}
	page := NewImage565(&Metrics800x480)
	hud.Ch[0] = Channel{VdivV: 1, Probe: 1, Show: true}
	tall := measFrame(rand.New(rand.NewSource(5)), 820000)
	for i := range tall.Traces[0].Codes8 {
		tall.Traces[0].Codes8[i] = []uint8{30, 226}[i/200%2] // through both rows
	}
	Render(page, tall, hud)
	if readHold.at != readStrip {
		t.Fatalf("the readings are at %d", readHold.at)
	}
	var with DrawnWith
	for i := range 2 * holdFrames {
		if want := i >= holdFrames; (readHold.at != readStrip) != want {
			t.Fatalf("picture %d: the readings are at %d", i, readHold.at)
		}
		Render(page, f, hud)
		with.Take()
		fresh := NewImage565(&Metrics800x480)
		with.Again(fresh, f, hud)
		if !bytes.Equal(page.Pix, fresh.Pix) {
			t.Fatalf("picture %d drawn again is another", i)
		}
	}
}

// A screenshot drawn between two pictures of the display leaves them alone: the
// readings stay where they were, and the picture drawn again is the same.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-168
func TestScreenshotsLeaveTheDisplayAlone(t *testing.T) {
	ResetShellHold()
	defer ResetShellHold()
	f, tall := measFrame(rand.New(rand.NewSource(5)), 830001), measFrame(rand.New(rand.NewSource(5)), 830000)
	for i := range tall.Traces[0].Codes8 {
		tall.Traces[0].Codes8[i] = []uint8{30, 226}[i/200%2] // through both rows: the readings go to their own
	}
	hud := HUD{SampleS: 1e-6, Running: true, TdivS: 1e-4}
	hud.UI.WS, hud.UI.Scope = wsview.Scope, &wsview.ScopePane{}
	hud.Ch[0] = Channel{VdivV: 1, Probe: 1, Show: true}
	page, shot, fresh := NewImage565(&Metrics800x480), NewImage565(&Metrics800x480), NewImage565(&Metrics800x480)
	Render(page, f, hud)
	at := readHold.at
	RenderAside(shot, tall, hud)
	if readHold.at != at {
		t.Errorf("the display's readings are at %d after a screenshot, were at %d", readHold.at, at)
	}
	var with DrawnWith
	with.Take()
	with.Again(fresh, f, hud)
	if !bytes.Equal(page.Pix, fresh.Pix) {
		t.Error("the picture drawn again is another")
	}
}

// A picture drawn again with the measurements of the first shows the same
// readouts, though their refresh came due between the two and the record
// moved a code; the ones of now are measured afresh after it.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-168
func TestDrawnAgainKeepsThePicturesReadouts(t *testing.T) {
	f := measFrame(rand.New(rand.NewSource(3)), 810001)
	hud := HUD{SampleS: 1e-6, Running: true}
	hud.Ch[0] = Channel{VdivV: 1, Probe: 1}
	due := func() {
		for c := range measSlots {
			measSlots[c].at = measSlots[c].at.Add(-measRefresh)
		}
	}
	chanMeasure(f, hud, 0)
	next := *f
	next.Traces = append(next.Traces[:0:0], f.Traces...)
	next.Traces[0].Codes8 = bytes.Clone(f.Codes8(0))
	for i, v := range next.Traces[0].Codes8 {
		if v > 0 {
			next.Traces[0].Codes8[i] = v - 1
		}
	}
	next.Seq, next.ContentID = f.Seq+1, f.ContentID+1
	page := chanMeasure(&next, hud, 0) // within the refresh: the record's before
	var m DrawnWith
	m.Take()
	due()
	var again, now any
	m.again(func() { again = chanMeasure(&next, hud, 0) })
	if again != any(page) {
		t.Error("drawn again, the readout was measured anew")
	}
	due()
	if now = chanMeasure(&next, hud, 0); now == any(page) {
		t.Error("the readouts stay the first picture's")
	}
}
