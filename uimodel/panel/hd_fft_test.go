// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"image"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// hdFFTHand is a hand at the FFT workspace; the package's spectrum window is
// put back when the test ends.
// TRLC-LINKS: REQ-DSO-403
func hdFFTHand(t *testing.T) *hdHand {
	t.Helper()
	t.Cleanup(func() { framecalc.SetSpectrumWindow(framecalc.Hann) })
	r := newHDHand(t)
	r.key("f3")
	r.show(toneFrame(""))
	if r.v.State.Workspace != touchui.FFT || r.v.FFT.Empty != "" || len(r.v.FFT.Peaks) < 3 {
		t.Fatalf("no spectrum: %q, %d peaks", r.v.FFT.Empty, len(r.v.FFT.Peaks))
	}
	r.later(1) // the first view finds its span
	return r
}

// mark is the picture's mark with an id.
// TRLC-LINKS: REQ-DSO-401
func (r *hdHand) mark(id string) *touchui.Mark {
	for i := range r.v.Marks {
		if r.v.Marks[i].ID == id {
			return &r.v.Marks[i]
		}
	}
	return nil
}

// The marker starts on H1, the tone that is there; its cell has the peak's
// frequency and level and says 0 dB against H1. A tap on another peak takes it
// there, and says so.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-417
func TestHDMarkerOnPeaks(t *testing.T) {
	r := hdFFTHand(t)
	m := r.mark(touchui.GripMarker)
	if m == nil || m.Text != "H1" || math.Abs(m.Value.V-1000) > 100 {
		t.Fatalf("the marker is %+v", m)
	}
	x := &r.v.Extra
	if x.Badge != "H1" || x.Values[0].Value.V != m.Value.V || x.Values[2].Label != "to H1" || x.Values[2].Value.V != 0 {
		t.Errorf("its cell %+v", x)
	}
	r.open(hdDrawFFT, 1)
	fr := touchui.LayoutOf(r.v.State)
	table := touchui.PeakTable(&fr, &r.v)
	if table.Empty() {
		t.Fatal("no table of peaks")
	}
	first := touchui.PeakFirst(&r.v.FFT)
	for i := range min(touchui.PeakRows, len(r.v.FFT.Peaks)) {
		if first != touchui.PeakFirst(&r.v.FFT) {
			break // the table went on
		}
		want := r.v.FFT.Peaks[first+i]
		at := image.Pt((table.Min.X+table.Max.X)/2, table.Min.Y+touchui.PeakHeadH+i*touchui.PeakRowH+touchui.PeakRowH/2)
		if got := hdHit(at, r.h.shown.targets); got != touchui.TargetList {
			t.Fatalf("a finger on row %d is on %q", i, got)
		}
		r.later(3e9)
		r.finger(0, at, true, true)
		r.finger(0, at, false, false)
		if m := r.mark(touchui.GripMarker); m == nil || m.Value.V != want.Frequency.V || r.v.FFT.Chosen != first+i+1 {
			t.Errorf("row %d has %s at %g; the marker is %+v", i, want.Name, want.Frequency.V, m)
		}
		if !strings.Contains(r.says(), "Hz") {
			t.Errorf("row %d: the scope says %q", i, r.says())
		}
	}
	if r.done() != 0 {
		t.Errorf("a marker is no setting: %s", r.step())
	}
}

// The marker goes with the finger, along either axis, to within a point; near a
// peak it stands on it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func TestHDMarkerIsDragged(t *testing.T) {
	for _, logs := range []int{0, 1} {
		r := hdFFTHand(t)
		r.h.setRow(rowByID[hdRowLog], logs)
		r.draw()
		if (r.v.SpecMark(touchui.SpecLog) != nil) != (logs == 1) {
			t.Fatalf("axis %d is not drawn", logs)
		}
		fr := touchui.LayoutOf(r.v.State)
		w := float64(fr.Plot.Dx())
		ax := r.v.FreqAxis()
		for _, dx := range []int{40, 170, 333} {
			from := r.mark(touchui.GripMarker).From[0]
			if from+float64(dx)/w > .99 {
				dx = -dx
			}
			r.drag(touchui.GripMarker, image.Pt(dx/2, 0), image.Pt(dx, 0))
			got, want := r.mark(touchui.GripMarker).From[0], from+float64(dx)/w
			if math.Abs(got-want)*w > hdSnapPx+1 {
				t.Errorf("axis %d: dragged by %d px it went from %g to %g", logs, dx, from, got)
			}
			m := r.mark(touchui.GripMarker)
			if p := ax.Part(m.Value.V); math.Abs(p-m.From[0]) > 1e-9 {
				t.Errorf("axis %d: %g Hz is drawn at %g, not %g", logs, m.Value.V, m.From[0], p)
			}
		}
	}
}

// The second marker stands where the marker is, the cell then has the
// difference, each is dragged by itself, and Undo takes it away.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-407
func TestHDSecondMarker(t *testing.T) {
	r := hdFFTHand(t)
	before := r.h.settings()
	r.h.setRow(rowByID[hdRowSecond], 1)
	r.draw()
	a, b := r.mark(touchui.GripMarker), r.mark(touchui.GripSecond)
	if a == nil || b == nil || a.Value.V != b.Value.V {
		t.Fatalf("markers %+v, %+v", a, b)
	}
	if x := r.v.Extra; x.Badge != "Δ" || !strings.HasSuffix(x.Title, " − R") || x.Values[0].Value.Why == "" || x.Values[1].Value.V != 0 {
		t.Errorf("both at one place: %+v", x)
	}
	r.drag(touchui.GripMarker, image.Pt(80, 0), image.Pt(200, 0))
	a, b = r.mark(touchui.GripMarker), r.mark(touchui.GripSecond)
	if x := r.v.Extra; a.Value.V == b.Value.V || math.Abs(x.Values[0].Value.V-(a.Value.V-b.Value.V)) > 1e-6 {
		t.Errorf("%g and %g: %+v", a.Value.V, b.Value.V, x)
	}
	at := a.Value.V
	r.drag(touchui.GripSecond, image.Pt(100, 0), image.Pt(300, 0))
	if a, b := r.mark(touchui.GripMarker), r.mark(touchui.GripSecond); a.Value.V != at || b.Value.V <= at || r.v.Extra.Values[0].Value.V >= 0 {
		t.Errorf("R dragged beyond the marker: %g, %g, %+v", a.Value.V, b.Value.V, r.v.Extra.Values[0])
	}
	r.tap(touchui.TargetUndo)
	if r.mark(touchui.GripSecond) != nil {
		t.Error("Undo leaves the second marker")
	}
	r.same(before, "after Undo")
}

// Each window is named with its own resolution, and a tone's level is the same
// with all of them, within what the window promises.
// TRLC-LINKS: REQ-DSO-403
func TestHDSpectrumWindows(t *testing.T) {
	r := hdFFTHand(t)
	rbw := map[string]float64{}
	var level [framecalc.NumWindows]float64
	for w := range int(framecalc.NumWindows) {
		r.h.setRow(rowByID[hdRowWindow], w)
		r.show(toneFrame(""))
		m := r.v.SpecMark(touchui.SpecWindow)
		if m == nil || m.Text != framecalc.WindowNames[w] || !(m.Value.V > 0) {
			t.Fatalf("window %d is told as %+v", w, m)
		}
		rbw[m.Text] = m.Value.V
		level[w] = r.v.FFT.Peaks[0].Level.V
		for _, p := range r.v.FFT.Peaks {
			if p.Name == "H1" && p.Frequency.V <= m.Value.V {
				t.Errorf("%s: H1 is at %g Hz, within RBW %g", m.Text, p.Frequency.V, m.Value.V)
			}
		}
	}
	if !(rbw["Rectangular"] < rbw["Hann"] && rbw["Hann"] < rbw["Flat top"]) {
		t.Errorf("resolutions %v", rbw)
	}
	for w, l := range level {
		if math.Abs(l-level[0]) > 1.5 { // Hann and Rectangular lose up to 1.4 and 3.9 dB between two bins
			t.Errorf("the largest tone is %g dBV with %s, %g with Hann", l, framecalc.WindowNames[w], level[0])
		}
	}
}

// Span and centre as the drawer has them are the axis of the plot, for every
// factor and place, on both axes; the more a key says the more is shown.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-412
func TestHDSpanKeys(t *testing.T) {
	r := hdFFTHand(t)
	rnd := rand.New(rand.NewPCG(3, 1))
	r.open(hdDrawFFT, 2)
	for i := range 120 {
		if i == 60 {
			r.h.setRow(rowByID[hdRowLog], 1)
			r.draw()
		}
		wide := func() float64 { // on the logarithmic axis a higher place is more Hz
			if ax := r.v.FreqAxis(); i >= 60 {
				return math.Log(ax.High / ax.Low)
			}
			return r.v.FFT.Span.V
		}
		was := wide()
		more := rnd.IntN(2) == 0
		list := touchui.TargetsLess
		if more {
			list = touchui.TargetsMore
		}
		n := rnd.IntN(2) // span or centre
		id := list[n]
		if _, ok := r.find(id); !ok {
			continue
		}
		r.tap(id)
		rows := r.v.Drawer.Rows
		if rows[0].Value.V != r.v.FFT.Span.V || rows[1].Value.V != r.v.FFT.Centre.V {
			t.Fatalf("the drawer has span %g, centre %g; the plot %g, %g", rows[0].Value.V, rows[1].Value.V, r.v.FFT.Span.V, r.v.FFT.Centre.V)
		}
		if now := wide(); n == 0 && (more && now < was*(1-1e-9) || !more && now > was*(1+1e-9)) {
			t.Fatalf("span key more=%t: %g Hz became %g", more, was, now)
		}
		ax, sp := r.v.FreqAxis(), &r.c.ana.spec
		if ax.Low < -1e-6*sp.SpanHz || ax.High > sp.SpanHz*(1+1e-6) || !(ax.High > ax.Low) {
			t.Fatalf("the axis is %+v of %g Hz", ax, sp.SpanHz)
		}
	}
}

// Two fingers move the axis with them from the first point on, also when the
// span was narrowed about a marker at the spectrum's end.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-408
func TestHDSpectrumIsPanned(t *testing.T) {
	r := hdFFTHand(t)
	for range 5 {
		r.turn("tdiv", 1)
	}
	ax := r.v.FreqAxis()
	if ax.Low != 0 || r.c.zoom <= 1 {
		t.Fatalf("the axis is %+v", ax)
	}
	fr := touchui.LayoutOf(r.v.State)
	a, b, way := image.Pt(500, 350), image.Pt(700, 350), image.Pt(-200, 0)
	r.two(a, b, way, way)
	got := r.v.FreqAxis()
	want := (ax.High - ax.Low) * 200 / float64(fr.Plot.Dx())
	if math.Abs(got.Low-want) > want*.02 {
		t.Errorf("200 px to the left the axis begins at %g Hz, want %g", got.Low, want)
	}
}

// The levels' top stands still while a tone wanders about a ten.
// TRLC-LINKS: REQ-DSO-403
func TestHDSpectrumTopStandsStill(t *testing.T) {
	var l hdLevels32
	l.axis, l.bin, l.bins = touchui.FreqAxis{High: 100}, 1, 101
	l.place()
	db := make([]float64, 101)
	at := func(v float64) float64 {
		for i := range db {
			db[i] = -90
		}
		db[50] = v
		l.compute(db)
		return l.top
	}
	if at(-20.1) != -20 || at(-19.9) != -10 {
		t.Fatalf("the top is %g", l.top)
	}
	for i := range 20 {
		if at(-20+.3*float64(i%3-1)) != -10 {
			t.Fatalf("the top goes to %g", l.top)
		}
	}
	if at(-22.5) != -20 || at(3) != 10 {
		t.Errorf("the top stays at %g", l.top)
	}
	db[7] = math.NaN()
	db[8] = math.Inf(-1)
	l.compute(db)
	for i, v := range l.levels {
		if math.IsNaN(float64(v)) || v > 0 {
			t.Fatalf("level %d is %g", i, v)
		}
	}
	if len(l.levels) != hdSpecCols {
		t.Errorf("%d levels", len(l.levels))
	}
}

// The spectrum's numbers are not marked as old because the next record is
// drawn already; they are when no spectrum follows for a second.
// TRLC-LINKS: REQ-DSO-403
func TestHDSpectrumIsLate(t *testing.T) {
	r := hdFFTHand(t)
	next := toneFrame("")
	next.Seq, next.ContentID = r.f.Seq+1, rigContent.Add(1) // drawn, not analysed
	r.f = next
	r.clk.advance(500 * time.Millisecond)
	if m := r.draw().Extra.Values[0].Value; m.Stale || m.Seq == r.v.Seq {
		t.Errorf("one record late: %+v, drawn is %d", m, r.v.Seq)
	}
	r.clk.advance(600 * time.Millisecond)
	if m := r.draw().Extra.Values[0].Value; !m.Stale {
		t.Errorf("a second late: %+v", m)
	}
}

// Any axis' places and frequencies are each other's, and the view's axis is
// the one that was filled in.
// TRLC-LINKS: REQ-DSO-403
func FuzzHDFreqAxis(f *testing.F) {
	f.Add(uint8(1), 0., true, 1e3, 1e6)
	f.Add(uint8(200), .4, false, 1., 5e8)
	f.Fuzz(func(t *testing.T, zoom uint8, off float64, logs bool, bin, span float64) {
		if !(bin > 1e-3) || !(span > 4*bin) || span > 1e12 || !(math.Abs(off) <= 1) {
			t.Skip()
		}
		sp := framecalc.Spec{BinHz: bin, SpanHz: span}
		ax := hdFreqAxis(&sp, int(zoom), off, logs)
		if !(ax.High > ax.Low) || ax.High > span*(1+1e-9) || ax.Low < -1e-9*span {
			t.Fatalf("axis %+v of %g", ax, span)
		}
		var v touchui.View
		v.FFT.Span.V, v.FFT.Centre.V = ax.High-ax.Low, ax.Centre()
		if ax.Log {
			v.Marks = []touchui.Mark{{Value: touchui.Value{ID: touchui.SpecLog}}}
		}
		got := v.FreqAxis()
		if tol := 1e-6 * ax.High; math.Abs(got.Low-ax.Low) > tol || math.Abs(got.High-ax.High) > tol {
			t.Fatalf("the view has %+v of %+v", got, ax)
		}
		for i := range 11 {
			p := float64(i) / 10
			if q := ax.Part(ax.Hz(p)); math.Abs(p-q) > 1e-6 {
				t.Fatalf("part %g is %g Hz is part %g", p, ax.Hz(p), q)
			}
		}
	})
}

// A record that holds too little of a signal has no tone in its spectrum: the
// plot says which time/div does, no peak is made up, and at that time/div the
// tone is there.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-417
func TestHDSpectrumSaysWhatHelps(t *testing.T) {
	r := hdFFTHand(t)
	if r.v.FFT.Hint != "" {
		t.Errorf("a good spectrum says %q", r.v.FFT.Hint)
	}
	set(t, r.c, hdRowTdiv, "200us")
	short := toneFrame("")
	for i := range short.Traces { // two periods of the square
		tr := &short.Traces[i]
		for k := range tr.Codes8 {
			tr.Codes8[k] = []uint8{60, 196}[k*4/len(tr.Codes8)%2]
		}
	}
	short.SampleS, short.Snapshot.TdivS = 2e-3/toneSamples, 200e-6
	r.h.setRow(rowByID[hdRowWindow], int(framecalc.FlatTop))
	r.show(short)
	r.open(hdDrawFFT, 1)
	x := &r.v.FFT
	if !strings.HasPrefix(x.Hint, "Time/div too short: use ") || !strings.HasSuffix(x.Hint, " or longer") {
		t.Errorf("the plot says %q, period %g, RBW %g, top %+v", x.Hint, r.h.u.cache.chans[0].period, r.c.ana.spec.RBWHz, r.c.ana.peaks)
	}
	for _, p := range x.Peaks {
		if p.Name == belowRBW || p.Frequency.V < r.c.ana.spec.RBWHz {
			t.Errorf("a peak %+v", p)
		}
	}
	if m := r.mark(touchui.GripMarker); m != nil && strings.HasPrefix(m.Text, "H") {
		t.Errorf("the marker says %q", m.Text)
	}
}

// A tap on a peak of the plot takes the marker to it; beside all of them it is
// a tap on the plot.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func TestHDATapOnAPeakTakesTheMarker(t *testing.T) {
	r := hdFFTHand(t)
	fr := touchui.LayoutOf(r.v.State)
	p := r.v.FFT.Peaks[2]
	x := fr.Plot.Min.X + int(r.v.FreqAxis().Part(p.Frequency.V)*float64(fr.Plot.Dx()))
	r.later(3 * time.Second)
	r.finger(0, image.Pt(x+3, 330), true, true)
	r.finger(0, image.Pt(x+3, 330), false, false)
	if m := r.mark(touchui.GripMarker); m == nil || m.Text != p.Name || r.done() != 0 {
		t.Errorf("a tap on %s: the marker is %+v, %d steps, %q", p.Name, m, r.done(), r.says())
	}
}

// A pinch that cannot go on says that the range ends, and why.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-417
func TestHDAPinchAtTheEndSaysSo(t *testing.T) {
	r := hdFFTHand(t)
	a, b := image.Pt(400, 350), image.Pt(500, 350)
	for range 6 {
		r.two(a, b, image.Pt(-300, 0), image.Pt(300, 0))
		r.later(time.Second)
	}
	if s := r.says(); !strings.Contains(s, "The range ends") {
		t.Errorf("at the smallest span a pinch says %q", s)
	}
}
