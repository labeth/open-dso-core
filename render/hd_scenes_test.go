// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"cmp"
	"math"
	"math/rand"
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/render/rendertest"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The states of the touch layout's frozen pictures, by their names, as a
// touchui.View and the record it is of: for this slice's goldens and for
// those that draw drawers, lists and analysis after it. Every figure is
// computed from the record, so that a picture cannot contradict itself.

// hdScene is one of the design's pictures.
type hdScene struct {
	name string
	view *touchui.View
	f    *sample.Frame
}

// The scenes' signal: a 12 V buck converter at 100 kHz on four channels, 500
// MSa/s, 500 us of record, 50 us of it in the plot.
const (
	hdRate = 500e6
	hdN    = 250000
	hdWin  = 25000
)

// hdBuck are the channels: volts a division, ground.
var hdBuck = [4]struct {
	vdiv, ground float64
	coupling     string
	probe, limit string
}{{5, 1, "DC", "10×", ""}, {5, -.6, "DC", "10×", ""}, {.5, -2.6, "DC", "1×", ""}, {.02, -3.15, "DC", "1×", "20M"}}

// buckVolts is what the four probes see at t seconds of a period of 10 us.
// TRLC-LINKS: REQ-DSO-401
func buckVolts(t float64) (v [4]float64) {
	const period, on = 10e-6, 3.6e-6
	ph := t - period*math.Floor(t/period)
	ring := func(dt, a float64) float64 { return a * math.Exp(-dt/250e-9) * math.Sin(2*math.Pi*4.2e6*dt) }
	x := ph / period
	v[3] = .0105*math.Sin(2*math.Pi*(x-.2)) + .0025*math.Sin(4*math.Pi*x) + ring(ph, .0022)
	if ph < on {
		v[0] = 12*(1-math.Exp(-ph/18e-9)) + ring(ph, 3.4)
		v[1] = 5 * (1 - math.Exp(-ph/90e-9))
		v[2] = .2 + .36*ph/on
		return v
	}
	v[0] = 12*math.Exp(-(ph-on)/18e-9) - ring(ph-on, 2.2)
	v[1] = 5 * math.Exp(-(ph-on)/90e-9)
	v[2] = .56 - .36*(ph-on)/(period-on)
	v[3] += ring(ph-on, .0016)
	return v
}

// frameOf is a record of n samples of volts at ground and vdiv.
// TRLC-LINKS: REQ-DSO-401
func hdFrameOf(n int, rate float64, vdiv, ground [4]float64, volts func(ch, i int) float64) *sample.Frame {
	gens := make([]func(int) float64, 4)
	for ch := range gens {
		gens[ch] = func(i int) float64 { return volts(ch, i)/vdiv[ch] + ground[ch] }
	}
	f := rendertest.Frame12(n, gens...)
	f.Seq, f.SampleS, f.CaptureS, f.Depth, f.TriggerAt = 1, 1/rate, 1/rate, n, float64(n)/2
	for ch := range f.Traces {
		f.Traces[ch].Scale = sample.Scale{
			Zero: 0x8000, PerCode: vdiv[ch] / rendertest.CodesPerDiv12, OffsetV: ground[ch] * vdiv[ch],
		}
	}
	return f
}

var hdBuckFrame = sync.OnceValue(func() *sample.Frame {
	r := rand.New(rand.NewSource(9))
	noise := [4]float64{.05, .04, .002, .0003}
	var vdiv, ground [4]float64
	for ch, k := range hdBuck {
		vdiv[ch], ground[ch] = k.vdiv, k.ground
	}
	last, at := [4]float64{}, -1
	f := hdFrameOf(hdN, hdRate, vdiv, ground, func(ch, i int) float64 {
		if i != at {
			last, at = buckVolts((float64(i)-hdN/2)/hdRate), i
		}
		return last[ch] + r.NormFloat64()*noise[ch]
	})
	f.WinPoints = hdWin
	return f
})

// hdValue is a value with an id.
// TRLC-LINKS: REQ-DSO-403
func hdValue(id string, v float64, unit string, digits int) touchui.Value {
	return touchui.Value{ID: id, V: v, Unit: unit, Digits: digits, Seq: 1}
}

// hdNone is a value there is none of.
// TRLC-LINKS: REQ-DSO-403
func hdNone(id, unit, why string) touchui.Value {
	return touchui.Value{ID: id, V: math.NaN(), Unit: unit, Digits: 4, Seq: 1, Why: why}
}

// hdMeasured are the measurements of the part of trace ch that is on the
// screen.
// TRLC-LINKS: REQ-DSO-403
func hdMeasured(f *sample.Frame, ch int) *measure.Result {
	t := &f.Traces[ch]
	n := len(t.Codes16)
	a, b := max(n/2-hdWin, 0), min(n/2+hdWin, n)
	return measure.ComputeQ8(t.Codes16[a:b], t.Scale.PerCode*256, t.Scale.OffsetV, f.SampleS)
}

// hdStripOf is trace ch in small.
// TRLC-LINKS: REQ-DSO-404
func hdStripOf(f *sample.Frame, ch int) (s touchui.Strip) {
	w := f.Traces[ch].Codes16
	s.On, s.Ch, s.Outline = true, ch, len(w) > 100000
	for c := range s.Low {
		lo, hi := math.Inf(1), math.Inf(-1)
		for _, q := range w[c*len(w)/touchui.StripCols : (c+1)*len(w)/touchui.StripCols] {
			d := (float64(q) - 0x8000) / rendertest.CodesPerDiv12
			lo, hi = min(lo, d), max(hi, d)
		}
		s.Low[c], s.High[c] = float32(lo), float32(hi)
	}
	return s
}

var hdBuckView = sync.OnceValue(func() *touchui.View {
	f := hdBuckFrame()
	v := &touchui.View{Seq: 1}
	v.State.On = [4]bool{true, true, true, true}
	v.State.Board.NarrowPlane = true
	v.Run = touchui.Run{State: touchui.Running, Note: "Triggered"}
	v.Trigger = touchui.Trigger{Type: "Edge", Mode: "Auto", Icon: "edge.rise", Level: hdValue("trig.level", 6, "V", 3), At: .5}
	v.Time = touchui.Timebase{Div: hdValue("time.tdiv", 5e-6, "s", 3), Delay: hdValue("time.trig_pos", 0, "s", 3)}
	v.Memory.Rate, v.Memory.Depth = hdValue("memory.rate", hdRate, "S/s", 4), hdValue("memory.depth", hdN, "S", 4)
	v.Memory.Strip[0] = hdStripOf(f, 0)
	v.Window = [2]float64{.45, .55}
	for ch, k := range hdBuck {
		n := strconv.Itoa(ch + 1)
		m := hdMeasured(f, ch)
		v.Channels[ch] = touchui.Channel{
			Scale: hdValue("ch"+n+".vdiv", k.vdiv, "V", 3), Position: hdValue("ch"+n+".offset", k.ground*k.vdiv, "V", 3),
			Ground: k.ground, Coupling: k.coupling, Probe: k.probe, Limit: k.limit, Used: .5,
			Readings: [2]touchui.Value{hdValue("meas."+n+".freq", m.Freq, "Hz", 5), hdValue("meas."+n+".pkpk", m.Vpp, "V", 4)},
		}
	}
	hdKnobs(v)
	v.Undo.Done = []touchui.UndoStep{{Name: "CH1 scale", From: "2.00 V", To: "5.00 V"}}
	return v
})

// hdKnobs gives the marks of the knobs as the panel does.
// TRLC-LINKS: REQ-DSO-408
func hdKnobs(v *touchui.View) {
	v.Knobs = touchui.KnobMarks{}
	k := &v.Channels[v.Selected]
	v.Knobs.Set(k.Scale.ID, touchui.Vertical)
	v.Knobs.Set(k.Position.ID, touchui.Vertical)
	v.Knobs.Set("trig.level", touchui.Vertical)
	switch {
	case v.State.Workspace == touchui.FFT:
		v.Knobs.Set("fft.span", touchui.Horizontal)
	case v.State.Zoom:
		v.Knobs.Set("time.zoom", touchui.Horizontal)
	case v.State.Workspace == touchui.Bus && v.Time.Zoomed.ID != "":
		v.Knobs.Set("time.zoomed", touchui.Horizontal)
		v.Knobs.Set("time.near", touchui.Horizontal)
	default:
		v.Knobs.Set("time.tdiv", touchui.Horizontal)
		v.Knobs.Set("time.trig_pos", touchui.Horizontal)
	}
	if n := v.Bus.Chosen; n > 0 {
		v.Knobs.Set(v.Bus.Rows[n-1].At.ID, touchui.Adjust)
	}
	if n := v.Measure.Chosen; n > 0 {
		v.Knobs.Set(v.Measure.Rows[n-1].ID, touchui.Adjust)
	}
	for i := range v.Marks {
		if v.Marks[i].Active {
			v.Knobs.Set(v.Marks[i].Value.ID, touchui.Adjust)
		}
	}
}

// buck is the scope scene, changed by change.
// TRLC-LINKS: REQ-DSO-401
func buck(change ...func(v *touchui.View)) (*touchui.View, *sample.Frame) {
	v := *hdBuckView()
	for _, c := range change {
		c(&v)
	}
	hdKnobs(&v)
	return &v, hdBuckFrame()
}

// open opens a drawer with its rows in the view's state.
// TRLC-LINKS: REQ-DSO-401
func open(id, title, colour string, page, pages int) func(v *touchui.View) {
	return func(v *touchui.View) {
		v.State.Drawer = true
		v.Drawer = touchui.Drawer{ID: id, Title: title, Colour: colour, Page: page, Pages: pages, Rows: hdRowsOf(v, id, page)}
		switch id {
		case "ch1", "readings.1":
			v.Drawer.Badge = "1"
		case "trigger":
			v.Drawer.Badge = strconv.Itoa(v.Trigger.Source + 1)
		case "trig.type", "math", "reference", "setups", "cursors":
			v.Drawer.Sub = true
		}
	}
}

// hdStill makes the drawer cover the plot and not squeeze it: View.Window is
// what is in sight.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-404
func hdStill(panned bool) func(v *touchui.View) {
	return func(v *touchui.View) {
		v.State.Fit, v.State.Panned = touchui.Still, panned
		fr := touchui.LayoutOf(v.State)
		from, to := fr.Seen()
		a, w := v.Window[0], v.Window[1]-v.Window[0]
		v.Window = [2]float64{a + from*w, a + to*w}
	}
}

// extra puts a result beside the channels.
// TRLC-LINKS: REQ-DSO-401
func extra(e touchui.Extra) func(v *touchui.View) {
	return func(v *touchui.View) { v.State.Extra, v.Extra = true, e }
}

// hdOnly switches the other channels off.
// TRLC-LINKS: REQ-DSO-401
func hdOnly(ch ...int) func(v *touchui.View) {
	return func(v *touchui.View) {
		v.State.On = [4]bool{}
		for _, c := range ch {
			v.State.On[c] = true
		}
	}
}

// notice puts up a notice.
// TRLC-LINKS: REQ-DSO-417
func hdNotice(n touchui.Notice) func(v *touchui.View) {
	return func(v *touchui.View) { v.Notice = n }
}

// hdCursors puts the cursors on, A at the trigger and B at the falling edge after it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func hdCursors(v *touchui.View) {
	at := func(t float64) float64 { return .5 + t*hdRate/hdN }
	for i, t := range [2]float64{0, 3.6e-6} {
		n := string(rune('a' + i))
		x := at(t)
		v.Marks = append(v.Marks, touchui.Mark{
			ID: "cursor." + n, Text: string(rune('A' + i)), Value: hdValue("curs."+n, t, "s", 4), Colour: "cursor", Active: i == 1,
			From: [2]float64{x, -4}, To: [2]float64{x, 4},
		})
	}
	extra(touchui.Extra{ID: "cursors", Badge: "B", Title: "B − A", Colour: "cursor", Values: [4]touchui.Labelled{
		{Value: hdValue("cursors.time", 3.6e-6, "s", 4)},
		{Label: "1/Δ", Value: hdValue("cursors.rate", 1/3.6e-6, "Hz", 4)},
		{Label: "A", Value: hdValue("cursors.a", 0, "s", 4)},
		{Label: "B", Value: hdValue("cursors.b", 3.6e-6, "s", 4)},
	}})(v)
}

// hdMaths adds CH1 − CH2.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func hdMaths(v *touchui.View) {
	l := touchui.Line{ID: "math", Badge: "M", Colour: "math", Window: v.Window, Ground: 0}
	const per = 5.0
	least, most := math.Inf(1), math.Inf(-1)
	for x := range 1000 {
		t := (float64(x) - 500) / 1000 * 50e-6
		lo, hi := math.Inf(1), math.Inf(-1)
		for k := range 8 {
			w := buckVolts(t + float64(k)/8*50e-9)
			d := w[0] - w[1]
			lo, hi = min(lo, d/per), max(hi, d/per)
		}
		l.Low, l.High = append(l.Low, float32(lo)), append(l.High, float32(hi))
		least, most = min(least, lo), max(most, hi)
	}
	v.Lines = append(v.Lines, l)
	extra(touchui.Extra{ID: "math", Badge: "M", Title: "CH1 − CH2", Colour: "math", Values: [4]touchui.Labelled{
		{Label: "Peak-peak", Value: hdValue("math.pkpk", (most-least)*per, "V", 4)}, {Label: "per div", Value: hdValue("math.scale", per, "V", 3)},
	}})(v)
}

// hdReference adds a reference of CH1, a little earlier.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func hdReference(v *touchui.View) {
	l := touchui.Line{ID: "ref1", Badge: "R1", Colour: "ref", Dashed: true, Window: v.Window, Ground: 1}
	for x := range 1000 {
		w := buckVolts((float64(x)-500)/1000*50e-6 + .7e-6)
		l.Low = append(l.Low, float32(w[0]*.8/5+1))
	}
	v.Lines = append(v.Lines, l)
	extra(touchui.Extra{ID: "ref1", Badge: "R1", Title: "Reference", Colour: "ref", Values: [4]touchui.Labelled{
		{Label: "per div", Value: hdValue("ref1.tdiv", 5e-6, "s", 3)}, {Label: "CH1", Value: hdValue("ref1.vdiv", 5, "V", 3)},
	}})(v)
}

// ---- the bus ----

// The bus record: its length, its rate, and where the trigger is before a bus
// is set up.
const (
	hdBusN, hdBusRate = 25000, 5e6
	hdBusStart        = 10099. / hdBusN
)

var hdBusFrame = sync.OnceValue(func() *sample.Frame {
	line := hdBusLines()
	f := hdFrameOf(hdBusN, hdBusRate, [4]float64{2, 2, 1, 1}, [4]float64{.8, -3, 0, 0}, func(ch, i int) float64 {
		if ch > 1 {
			return 0
		}
		c := line[ch]
		if c[min(i, len(c)-1)] > 128 {
			return 3.3
		}
		return .1
	})
	f.WinPoints = 2500
	return f
})

// bus is the Bus workspace, packet 5 chosen.
// TRLC-LINKS: REQ-DSO-401
func bus(change ...func(v *touchui.View)) (*touchui.View, *sample.Frame) {
	v, f := *hdBuckView(), hdBusFrame()
	v.State.Workspace, v.State.On = touchui.Bus, [4]bool{true, true}
	v.Run = touchui.Run{State: touchui.Stopped, Note: "Record held"}
	v.Trigger = touchui.Trigger{Type: "I²C bytes", Mode: "Normal", Icon: "bus", Source: 1, Level: hdValue("trig.level", 1.65, "V", 3), At: hdBusStart}
	v.Time = touchui.Timebase{Div: hdValue("time.tdiv", 50e-6, "s", 3), Delay: hdValue("time.trig_pos", 235e-6, "s", 3)}
	v.Memory.Rate, v.Memory.Depth = hdValue("memory.rate", hdBusRate, "S/s", 4), hdValue("memory.depth", hdBusN, "S", 4)
	v.Memory.Strip = [2]touchui.Strip{hdStripOf(f, 0), hdStripOf(f, 1)}
	c := hdBusStart + 235e-6*hdBusRate/hdBusN
	v.Window = [2]float64{c - .05, c + .05}
	for ch := range 2 {
		n := strconv.Itoa(ch + 1)
		k := &v.Channels[ch]
		k.Scale, k.Ground, k.Coupling, k.Probe = hdValue("ch"+n+".vdiv", 2, "V", 3), []float64{.8, -3}[ch], "DC", "10×"
		k.Readings = [2]touchui.Value{hdNone("meas."+n+".freq", "Hz", "not periodic"), hdValue("meas."+n+".pkpk", 3.2, "V", 4)}
	}
	hdList(5, 50e-6, false)(&v)
	for _, c := range change {
		c(&v)
	}
	hdKnobs(&v)
	return &v, f
}

// hdNoBus is the Bus workspace before a bus is set up.
// TRLC-LINKS: REQ-DSO-401
func hdNoBus(v *touchui.View) {
	v.State.Extra, v.Extra, v.Bus = false, touchui.Extra{}, touchui.BusList{Empty: "No bus is set up", Actions: []touchui.Control{{Kind: touchui.Action, Label: "Auto-detect"}}}
	const delay = 235e-6
	c := hdBusStart + delay*hdBusRate/hdBusN
	v.Window, v.Trigger.At = [2]float64{c - .05, c + .05}, hdBusStart
	v.Time.Zoomed, v.Time.Delay = touchui.Value{}, hdValue("time.trig_pos", delay, "s", 3)
	v.Run = touchui.Run{State: touchui.Running, Note: "Triggered"}
	v.Trigger.Type, v.Trigger.Icon, v.Trigger.Mode = "Edge", "edge.fall", "Auto"
}

// hdSteps are the steps of picture 06.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func hdSteps(v *touchui.View) {
	v.Undo = touchui.UndoList{
		Undone: []touchui.UndoStep{{Name: "Time/div", From: "10.0 µs", To: "5.00 µs", Age: 4}},
		Done: []touchui.UndoStep{
			{Name: "CH2 position", From: "−5.00 V", To: "−3.00 V", Age: 12},
			{Name: "Trigger level", From: "2.50 V", To: "6.00 V", Age: 48},
			{Name: "CH1 scale", From: "2.00 V", To: "5.00 V", Age: 95},
			{Name: "Mask cleared", Age: 1260},
			{Name: "Auto setup", To: "38 settings", Age: 7900},
		},
	}
}

// ---- the other workspaces ----

// work goes to a workspace.
// TRLC-LINKS: REQ-DSO-401
func work(w touchui.Workspace) func(v *touchui.View) {
	return func(v *touchui.View) { v.State.Workspace = w }
}

// hdMask is a mask test in a phase; its band is slice 13's.
// TRLC-LINKS: REQ-DSO-401
func hdMask(p touchui.MaskPhase, tested, failed float64) func(v *touchui.View) {
	return func(v *touchui.View) {
		v.State.Workspace = touchui.Mask
		v.Mask = touchui.MaskTest{Phase: p, Tested: uint64(tested), Failed: uint64(failed)}
		e := touchui.Extra{ID: "mask", Badge: "1", Title: "Mask test", Colour: "c1", Word: "Passing", Values: [4]touchui.Labelled{
			{Label: "Failures", Value: hdValue("mask.failed", failed, "", 9)}, {Label: "Passes", Value: hdValue("mask.passed", tested-failed, "", 9)},
		}}
		switch p {
		case touchui.MaskNone:
			return
		case touchui.MaskBuilding:
			v.Run = touchui.Run{State: touchui.Busy, Word: "Building", Note: "38/64, tap: stop"}
			v.Mask.Built, v.Mask.Of = 38, 64
			e.Word = "–"
			for i, id := range [2]string{"mask.failed", "mask.passed"} {
				e.Values[i].Value = hdNone(id, "", "is being built")
			}
		case touchui.MaskPaused:
			e.Word = "Paused"
		case touchui.MaskFailed:
			v.Run = touchui.Run{State: touchui.Stopped, Note: "Record held"}
			e.Word, e.Bad = "Failed", true
		case touchui.MaskTesting:
		}
		extra(e)(v)
	}
}

// hdMasked is the mask test with its mask: the band about CH1's trace, wide
// by a tolerance both ways, over the window. A failure is a dip in the record.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func hdMasked(p touchui.MaskPhase, tested, failed float64, more ...func(*touchui.View)) (*touchui.View, *sample.Frame) {
	const cols, xTol, yTol = 1000, 3, .18
	v, f := buck(append([]func(*touchui.View){hdOnly(0), hdMask(p, tested, failed)}, more...)...)
	w := f.Traces[0].Codes16[hdN/2-hdWin/2 : hdN/2+hdWin/2]
	lo, hi := make([]float64, cols), make([]float64, cols)
	for c := range cols {
		lo[c], hi[c] = math.Inf(1), math.Inf(-1)
		for _, q := range w[c*len(w)/cols : (c+1)*len(w)/cols] {
			d := (float64(q) - 0x8000) / rendertest.CodesPerDiv12
			lo[c], hi[c] = min(lo[c], d), max(hi[c], d)
		}
	}
	m := &v.Mask
	for c := range cols {
		a, b := max(c-xTol, 0), min(c+xTol+1, cols)
		m.Low, m.High = append(m.Low, float32(slices.Min(lo[a:b])-yTol)), append(m.High, float32(slices.Max(hi[a:b])+yTol))
	}
	if p != touchui.MaskFailed {
		return v, f
	}
	const at, wide = hdN/2 + 11.3e-6*hdRate, .35e-6 * hdRate // where, and how wide
	g := *f
	g.Traces = slices.Clone(f.Traces)
	g.Traces[0].Codes16 = slices.Clone(f.Traces[0].Codes16)
	for i := int(at - 2*wide); i < int(at+2*wide); i++ {
		dip := 9 * math.Exp(-math.Pow((float64(i)-at)/wide*1.5, 2)) // volts
		g.Traces[0].Codes16[i] -= uint16(dip / hdBuck[0].vdiv * rendertest.CodesPerDiv12)
	}
	m.FailedAt = [2]float64{(at - wide) / hdN, (at + wide) / hdN}
	return v, &g
}

// hdMarker is the spectrum of CH1's pulses, 36 % of 10 µs, up to 5 MHz: a
// noise floor, the harmonics, and the marker on the first.
// TRLC-LINKS: REQ-DSO-401
func hdMarker(v *touchui.View) { hdSpectrum(v, 0, 5e6, false) }

// hdSpectrum fills the FFT workspace from lo to hi Hz.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func hdSpectrum(v *touchui.View, lo, hi float64, logs bool) {
	const f0, duty, h1, rbw = 99.998e3, .36, 14.62, 3000.
	v.State.Workspace = touchui.FFT
	ax := touchui.FreqAxis{Low: lo, High: hi, Log: logs}
	x := touchui.Spectrum{
		Span: hdValue("fft.span", hi-lo, "Hz", 4), Centre: hdValue("fft.centre", ax.Centre(), "Hz", 4),
		Top: hdValue("fft.top", 20, "dBV", 3), PerDiv: hdValue("fft.division", 10, "dB", 2), Chosen: 1,
	}
	level := func(n int) float64 { // of harmonic n
		return h1 + 20*math.Log10(max(math.Abs(math.Sin(math.Pi*duty*float64(n))), 1e-3)/(float64(n)*math.Sin(math.Pi*duty)))
	}
	rnd := rand.New(rand.NewSource(5))
	x.Levels = make([]float32, 804)
	for i := range x.Levels {
		a, b := ax.Hz(float64(i)/804), ax.Hz(float64(i+1)/804)
		db := -62 + 5*rnd.NormFloat64()
		for n := 1; n <= 50; n++ {
			off := max(a-f0*float64(n), f0*float64(n)-b, 0) / rbw
			db = max(db, level(n)-12*off*off)
		}
		x.Levels[i] = float32((db - x.Top.V) / 10)
	}
	for _, n := range []int{1, 2, 4, 3, 5, 7, 10, 6, 9, 13} {
		x.Peaks = append(x.Peaks, touchui.Peak{
			Name:      "H" + strconv.Itoa(n),
			Frequency: hdValue("fft.peak."+strconv.Itoa(n)+".frequency", f0*float64(n), "Hz", 5),
			Level:     hdValue("fft.peak."+strconv.Itoa(n)+".level", level(n), "dBV", 4),
		})
	}
	slices.SortStableFunc(x.Peaks, func(a, b touchui.Peak) int { return cmp.Compare(b.Level.V, a.Level.V) })
	v.FFT = x
	v.Marks = append(v.Marks, touchui.Mark{
		ID: touchui.GripMarker, Text: "H1", Value: hdValue("fft.marker", f0, "Hz", 5), Colour: "fft-cursor", Active: true,
		From: [2]float64{ax.Part(f0), (h1 - x.Top.V) / 10},
	}, touchui.Mark{Text: "Hann", Value: hdValue(touchui.SpecWindow, rbw, "Hz", 4)},
		touchui.Mark{Text: "Distortion", Value: hdValue(touchui.SpecDistortion, 66.31, "%", 3)})
	if logs {
		v.Marks = append(v.Marks, touchui.Mark{Text: "Log", Value: hdValue(touchui.SpecLog, 1, "", 1)})
	}
	extra(touchui.Extra{ID: "marker", Badge: "H1", Title: "Marker", Colour: "fft-cursor", Values: [4]touchui.Labelled{
		{Value: hdValue("fft.marker", f0, "Hz", 5)},
		{Value: hdValue("fft.marker.level", h1, "dBV", 4)},
		{Label: "to H1", Value: hdValue("fft.marker.relative", 0, "dB", 3)},
	}})(v)
}

// hdDrag is CH2's ground in the middle of a drag: it was half a division higher.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-405
func hdDrag(v *touchui.View) {
	v.Selected = 1
	k := &v.Channels[1]
	g := touchui.Line{ID: touchui.GhostID, Colour: "c2", Window: v.Window, Ground: k.Ground + .6}
	for x := range 1000 {
		w := buckVolts((float64(x) - 500) / 1000 * 50e-6)
		g.Low = append(g.Low, float32(w[1]/k.Scale.V+g.Ground))
	}
	v.Lines = []touchui.Line{g}
	v.Drag = touchui.Dragged{ID: "ground.2", Value: k.Position, Colour: "c2"}
	hdNotice(touchui.Notice{ID: "change", Line1: "CH2 position", Line2: "0 to −3.00 V"})(v)
}

// hdZoom is the zoom, ten times.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-404
func hdZoom(v *touchui.View) {
	v.State.Zoom, v.Factor = true, hdValue("time.zoom", 10, "×", 3)
	v.Zoomed, v.Time.Zoomed = [2]float64{.494, .504}, hdValue("time.zoomed", 5e-7, "s", 3)
}

// stale makes everything old.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func hdBusy(v *touchui.View) {
	v.Run, v.State.Old = touchui.Run{State: touchui.Busy, Word: "Auto setup", Note: "Tap to stop", Stale: true}, true
	for ch := range v.Channels {
		for i := range v.Channels[ch].Readings {
			v.Channels[ch].Readings[i].Stale = true
		}
	}
}

// hdFirst is a scope just switched on, nothing connected.
// TRLC-LINKS: REQ-DSO-401
func hdFirst(testing.TB) (*touchui.View, *sample.Frame) {
	r := rand.New(rand.NewSource(3))
	f := hdFrameOf(10000, 100e6, [4]float64{1, 1, 1, 1}, [4]float64{}, func(int, int) float64 { return r.NormFloat64() * .006 })
	v, _ := buck(hdOnly(0))
	v.Run.Note, v.FirstRun = "No trigger", true
	v.Trigger.Level = hdValue("trig.level", 0, "V", 3)
	v.Time.Div, v.Memory.Rate, v.Memory.Depth = hdValue("time.tdiv", 1e-6, "s", 3), hdValue("memory.rate", 100e6, "S/s", 4), hdValue("memory.depth", 10000, "S", 4)
	v.Window, v.Undo.Done = [2]float64{.45, .55}, nil
	v.Memory.Strip[0] = hdStripOf(f, 0)
	k := &v.Channels[0]
	k.Scale, k.Position, k.Ground = hdValue("ch1.vdiv", 1, "V", 3), hdValue("ch1.offset", 0, "V", 3), 0
	k.Readings = [2]touchui.Value{hdNone("meas.1.freq", "Hz", "no signal"), hdValue("meas.1.pkpk", hdMeasured(f, 0).Vpp, "V", 4)}
	return v, f
}

// hdClipped is CH1 too large for its scale, and a refusal.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-417
func hdClipped() (*touchui.View, *sample.Frame) {
	r := rand.New(rand.NewSource(4))
	f := hdFrameOf(hdN/10, hdRate/10, [4]float64{2, 5, .5, .02}, [4]float64{1, -.6, -2.6, -3.15}, func(ch, i int) float64 {
		return buckVolts((float64(i) - hdN/20) * 10 / hdRate)[ch] + r.NormFloat64()*.0003
	})
	v, _ := buck(hdNotice(touchui.Notice{ID: "refusal", Line1: "Level stops at 9.60 V", Line2: "The range ends there", Refusal: true}))
	k := &v.Channels[0]
	k.Clipped, k.Used, k.Scale = true, 1, hdValue("ch1.vdiv", 2, "V", 3)
	k.Readings[1] = hdNone("meas.1.pkpk", "V", "clipped")
	v.Memory.Rate, v.Memory.Depth, v.Memory.Strip[0] = hdValue("memory.rate", hdRate/10, "S/s", 4), hdValue("memory.depth", hdN/10, "S", 4), hdStripOf(f, 0)
	v.Trigger.Level = hdValue("trig.level", 6, "V", 3)
	return v, f
}

// hdSceneList are all the design's pictures, in their order.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402, REQ-DSO-404, REQ-DSO-405, REQ-DSO-410, REQ-DSO-417
func hdSceneList(tb testing.TB) (l []hdScene) {
	tb.Helper()
	add := func(name string) func(*touchui.View, *sample.Frame) {
		return func(v *touchui.View, f *sample.Frame) { l = append(l, hdScene{name, v, f}) }
	}
	ch1 := func(page int) func(*touchui.View) { return open("ch1", "Channel 1", "c1", page, 2) }
	trig := func(page int) func(*touchui.View) { return open("trigger", "Trigger", "trigger", page, 2) }
	pulse := func(v *touchui.View) {
		v.Trigger.Type, v.Trigger.Mode, v.Trigger.Icon = "Pulse width", "Normal", "pulse.rise"
	}
	tools := func(id, title string) func(*touchui.View) { return open(id, title, "chosen", 1, 1) }

	add("01_scope")(buck())
	add("02_drag")(buck(hdDrag))
	add("03_channel")(buck(ch1(1)))
	add("04_keypad")(buck(hdPad(hdScalePad, "2.5")))
	add("05_readings")(buck(open("readings.1", "Readings", "c1", 1, 4)))
	add("06_undo")(buck(hdSteps, tools("undo", "Undo")))
	add("07_trigger")(buck(trig(1)))
	add("08_trigger_type")(buck(open("trig.type", "Trigger type", "trigger", 1, 1)))
	add("09_pulse")(buck(pulse, trig(1)))
	add("10_pulse2")(buck(pulse, trig(2)))
	add("11_time")(buck(tools("time", "Time and delay")))
	add("12_delay")(buck(hdPad(hdDelayPad, "230")))
	add("13_acquire")(buck(open("acquire", "Acquire", "chosen", 1, 3)))
	add("14_tools")(buck(open("tools", "Tools", "chosen", 1, 2)))
	add("15_math")(buck(hdOnly(0, 1), hdMaths, open("math", "Math", "math", 1, 1)))
	add("16_reference")(buck(hdOnly(0, 1), hdReference, open("reference", "Reference", "ref", 1, 1)))
	add("17_bus")(bus())
	add("18_bus_error")(bus(hdList(6, 20e-6, false), hdNotice(touchui.Notice{ID: "offer", Line1: "Trigger is set", Line2: "Tap to run and wait", Act: "run"})))
	add("19_bus_i2c")(bus(open("bus", "Bus", "bus", 1, 4)))
	add("20_bus_spi")(bus(hdNoPacket("SPI"), open("bus", "Bus", "bus", 1, 4)))
	add("21_bus_uart")(bus(hdNoPacket("UART"), open("bus", "Bus", "bus", 1, 4)))
	add("22_bus_none")(bus(hdNoBus, open("bus", "Bus", "bus", 1, 4)))
	add("23_measure")(buck(work(touchui.Measure), hdTable))
	add("24_fft")(buck(hdMarker, open("fft", "FFT", "chosen", 1, 3)))
	add("24_fft_log")(buck(func(v *touchui.View) { hdSpectrum(v, 2e3, 20e6, true) }))
	add("24_fft_span")(buck(func(v *touchui.View) { hdSpectrum(v, 60e3, 560e3, false) }))
	add("25_mask_none")(buck(hdOnly(0), hdMask(touchui.MaskNone, 0, 0), open("mask", "Mask", "chosen", 1, 2)))
	add("26_mask_run")(hdMasked(touchui.MaskTesting, 12804, 0, open("mask", "Mask", "chosen", 1, 2)))
	add("27_mask_fail")(hdMasked(touchui.MaskFailed, 12806, 1, open("mask", "Mask", "chosen", 1, 2)))
	add("28_zoom")(buck(hdZoom))
	add("29_cursors")(buck(hdCursors, tools("cursors", "Cursors")))
	add("30_cursors_closed")(buck(hdCursors))
	add("31_focus")(buck(func(v *touchui.View) { v.State.Focus = true }))
	add("32_print")(buck(func(v *touchui.View) { v.State.Print, v.Clock = true, "2026-12-22 14:32" }))
	add("31_focus_fft")(buck(hdMarker, func(v *touchui.View) { v.State.Focus = true }))
	add("32_print_fft")(buck(hdMarker, func(v *touchui.View) { v.State.Print, v.Clock = true, "2026-12-22 14:32" }))
	add("33_first")(hdFirst(tb))
	add("34_busy")(buck(hdBusy))
	add("35_error")(hdClipped())
	add("36_channel2")(buck(ch1(2)))
	add("37_measure_add")(buck(work(touchui.Measure), hdTable, open("readings.1", "Readings", "c1", 1, 4)))
	add("38_setups")(buck(open("setups", "Setups", "chosen", 1, 3)))
	add("39_saved")(buck(hdNotice(touchui.Notice{ID: "saved", Line1: "Picture saved", Line2: "USB stick, SDS00012.png"})))
	add("40_mask_build")(hdMasked(touchui.MaskBuilding, 0, 0, open("mask", "Mask", "chosen", 2, 2)))
	add("41_errors_only")(bus(hdList(6, 20e-6, true)))
	add("42_cursors_rest")(buck(hdCursors, func(v *touchui.View) { v.Marks[1].Active = false }, tools("cursors", "Cursors")))
	add("keypad_refused")(buck(hdPad(hdScalePad, "230V")))
	add("trigger_2")(buck(trig(2)))
	add("bus_long")(bus(hdLongList))
	add("fallback_still")(buck(ch1(1), hdStill(false)))
	add("fallback_still_panned")(buck(ch1(1), hdStill(true)))
	add("fallback_squeezed")(buck(ch1(1), func(v *touchui.View) { v.State.Board = touchui.Board{FastTraces: true} }))
	add("focus_notice")(buck(func(v *touchui.View) { v.State.Focus = true }, hdNotice(touchui.Notice{ID: "refusal", Line1: "Level stops at 9.60 V", Line2: "The range ends there", Refusal: true})))
	add("waiting")(buck(func(v *touchui.View) {
		v.Channels[3].Coupling, v.Channels[3].Ground = "AC", 0 // the panel draws an AC channel about the centre
		v.Run, v.State.Old = touchui.Run{State: touchui.Waiting, Note: "For 2.4 s", Stale: true}, true
		v.Trigger.Mode = "Normal"
	}))
	return l
}

// hdSkinNo is a skin's index.
// TRLC-LINKS: REQ-DSO-322
func hdSkinNo(tb testing.TB, name string) int {
	tb.Helper()
	for i := range design.Skins {
		if design.Skins[i].Name == name {
			return i
		}
	}
	tb.Fatalf("no skin %q", name)
	return 0
}
