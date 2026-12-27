// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// The cursors stay on the signal, not on the screen: a time cursor keeps its
// time from the trigger through a timebase and trigger position change, a
// voltage cursor its volts through a V/div and offset change, so dt and dV
// read as before; the screen shows them where that time and level now are,
// an arrow's side beyond the screen (the row says which side).
// TRLC-LINKS: REQ-DSO-217
func TestCursorsStayOnTheSignal(t *testing.T) {
	c, eng, fe := newC(t)
	eng.set(func(st *instrument.Stats) { st.TdivS, st.TrigPosFrac = 100e-6, 0.5 })
	if res := c.SheetSet("curs.mode", nil, "Time"); !res.OK {
		t.Fatalf("cursors on: %+v", res)
	}
	for row, at := range map[string]string{"curs.a": "-100us", "curs.b": "200us"} {
		if res := c.SheetSet(row, nil, at); !res.OK {
			t.Fatalf("%s %s: %+v", row, at, res)
		}
	}
	ta, tb := cursorTimes(c.snap())
	if math.Abs(ta+100e-6) > 1e-12 || math.Abs(tb-200e-6) > 1e-12 {
		t.Fatalf("cursors at %s and %s, want -100us and +200us", si(ta, "s"), si(tb, "s"))
	}
	// a slower timebase: same times, nearer the trigger on the screen
	eng.set(func(st *instrument.Stats) { st.TdivS = 200e-6 })
	s := c.snap()
	if a, b := cursorTimes(s); a != ta || b != tb {
		t.Fatalf("at 200us/div the cursors moved on the signal: %s, %s", si(a, "s"), si(b, "s"))
	}
	if math.Abs(s.curX[0]-0.45) > 1e-9 || math.Abs(s.curX[1]-0.6) > 1e-9 {
		t.Fatalf("at 200us/div the cursors show at %v of the screen, want 0.45 and 0.6", s.curX)
	}
	// a faster one with the trigger moved: B is beyond the right edge, kept
	eng.set(func(st *instrument.Stats) { st.TdivS, st.TrigPosFrac = 10e-6, 0.2 })
	s = c.snap()
	if a, b := cursorTimes(s); a != ta || b != tb || s.curX[1] <= 1 || s.curX[0] >= 0 {
		t.Fatalf("at 10us/div: A %s at %g, B %s at %g of the screen: want both kept, A left of it, B right",
			si(a, "s"), s.curX[0], si(b, "s"), s.curX[1])
	}
	if got := rowText(c, "curs.b"); !strings.Contains(got, "right") || !strings.HasPrefix(got, "+200") {
		t.Fatalf("cursor B's row %q, want its time and that it is off the right", got)
	}
	// a knob step brings an off-screen cursor in from its edge, a hundredth
	// of the screen at the timebase now
	c.moveCursor(1, -curStep)
	if s := c.snap(); math.Abs(s.curX[1]-0.99) > 1e-9 {
		t.Fatalf("a step left from beyond the right edge: at %g of the screen, want 0.99", s.curX[1])
	}

	// volts: through a V/div and an offset change
	eng.set(func(st *instrument.Stats) { st.TdivS, st.TrigPosFrac = 100e-6, 0.5 })
	if res := c.SheetSet("curs.mode", nil, "Volts"); !res.OK {
		t.Fatalf("volts cursors: %+v", res)
	}
	s = c.snap()
	c.mu.Lock()
	c.placeCursorLocked(s, 0, 0.25)  // +2 div
	c.placeCursorLocked(s, 1, 0.625) // -1 div
	c.mu.Unlock()
	va, vb := cursorVolts(c.snap(), 0)
	fe.mu.Lock()
	fe.idx[0]--         // a finer V/div
	fe.offReqV[0] = 0.1 // and an offset
	fe.mu.Unlock()
	s = c.snap()
	if a, b := cursorVolts(s, 0); a != va || b != vb {
		t.Fatalf("after V/div and offset the volts cursors read %s, %s, were %s, %s", si(a, "V"), si(b, "V"), si(va, "V"), si(vb, "V"))
	}
	if y := cursorYOf(s, va, 0); math.Abs(s.curY[0]-y) > 1e-12 || math.Abs(y-0.25) < 1e-3 {
		t.Fatalf("cursor A shows at %g of the screen down, its level is at %g (was 0.25 at the old V/div)", s.curY[0], y)
	}
	if dv := math.Abs(vb - va); dv <= 0 {
		t.Fatalf("dV %g", dv)
	}
}

// flips is a display invert.
type flips [2]bool

// TRLC-LINKS: REQ-DSO-217
func (f *flips) IsInverted(ch int) bool { return f[ch] }

// TRLC-LINKS: REQ-DSO-217
func (f *flips) SetInverted(ch int, on bool) { f[ch] = on }

// An inverted channel is drawn mirrored about the screen's centre, and its
// voltage cursors with it: a cursor stays on the trace and reads the volts
// shown, as the measurements beside it do, typed and placed alike, and the other
// channel's read as ever.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-021
func TestVoltCursorsFollowTheInvert(t *testing.T) {
	c, _, _ := newC(t)
	f := &flips{}
	c.SetInverter(f)
	if res := c.SheetSet("curs.mode", nil, "Volts"); !res.OK {
		t.Fatalf("volt cursors: %+v", res)
	}
	c.mu.Lock()
	c.curVCh, c.curPend, c.curV = 0, nil, [2]float64{1, -0.5}
	c.mu.Unlock()
	up := c.snap()
	f[0] = true
	s := c.snap()
	for k := range 2 {
		if math.Abs(s.curY[k]-(1-up.curY[k])) > 1e-9 || s.curV[k] != -up.curV[k] {
			t.Errorf("cursor %d at %g V shows at %g of the screen, upright at %g: want it mirrored", k, s.curV[k], s.curY[k], up.curY[k])
		}
		if v := cursorVoltAt(s, s.curY[k], 0); math.Abs(v-s.curV[k]) > 1e-9 {
			t.Errorf("the screen at cursor %d reads %g V, the cursor %g", k, v, s.curV[k])
		}
	}
	if a, b := cursorVoltAt(s, 0.25, 1), cursorVoltAt(up, 0.25, 1); a != b {
		t.Errorf("CH2, not inverted, reads %g V where it read %g", a, b)
	}
	if r := c.SheetSet("curs.a", 0.25, ""); !r.OK {
		t.Fatalf("0.25 V typed: %+v", r)
	}
	if s := c.snap(); math.Abs(s.curV[0]-0.25) > 1e-9 || s.curY[0] >= 0.5 && s.offV[0] == 0 {
		t.Errorf("0.25 V typed reads %g V, %g of the screen down", s.curV[0], s.curY[0])
	}
	if lo, hi := cursorRange(s); lo >= hi {
		t.Errorf("the cursor's range is %g to %g V", lo, hi)
	}
}

// The time cursors read the volts the measurement table beside them has, and a
// voltage cursor at 0 V lies on the trace's zero, however the channel is
// coupled, placed or inverted.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-015
func TestCursorsReadWhatTheTableReads(t *testing.T) {
	for _, tc := range []struct {
		name string
		cpl  int
		off  float64
		inv  bool
	}{
		{"DC", dsp.CoupleDC, 0.5, false},
		{"DC inverted", dsp.CoupleDC, 0.5, true},
		{"AC", dsp.CoupleAC, 0.5, false},
		{"AC at the centre", dsp.CoupleAC, 0, false},
		{"AC inverted", dsp.CoupleAC, 0.5, true},
		{"GND", dsp.CoupleGND, 0.5, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, eng, fe := newC(t)
			eng.set(func(st *instrument.Stats) { st.TdivS, st.TrigPosFrac = 500e-6, 0.5 })
			fe.SetOffset(0, tc.off)
			if err := fe.SetCoupling(0, tc.cpl); err != nil {
				t.Fatal(err)
			}
			c.SetInverter(&flips{tc.inv})
			const n = 20000
			codes := make([]uint8, n)
			for i := range codes {
				codes[i] = 100
				if i >= n/2 {
					codes[i] = 150
				}
			}
			f := &sample.Frame{
				WinPoints: n, TriggerAt: n / 2, SampleS: 5e-3 / n, Snapshot: sample.Settings{TdivS: 500e-6},
				Traces: []sample.Trace{{Codes8: codes, Valid: n}, {Ch: 1, Codes8: codes, Valid: n}},
			}
			c.mu.Lock()
			c.curOn, c.curType, c.curT, c.curPend = true, 0, [2]float64{-1e-3, 1e-3}, nil
			c.mu.Unlock()
			s := c.snap()
			m := measureCh(f, s, 0)
			low, high := m.Vmin, m.Vmax
			if tc.inv {
				low, high = high, low
			}
			v, ok, _ := cursorTraceVolts(f, s)
			step := readGridOf(s, 0).stepV
			if !ok[0] || math.Abs(v[0][0]-low) > step || math.Abs(v[0][1]-high) > step {
				t.Errorf("the cursors read %.4g and %.4g V, the table %.4g and %.4g", v[0][0], v[0][1], low, high)
			}
			zero := 0.5
			if tc.cpl == dsp.CoupleDC {
				zero -= tc.off * s.probe[0] / s.vdivTip(0) / 8
				if tc.inv {
					zero = 1 - zero
				}
			}
			if y := cursorYOf(s, 0, 0); math.Abs(y-zero) > 1e-9 {
				t.Errorf("a cursor at 0 V is drawn %.4g of the screen down, the trace's zero is at %.4g", y, zero)
			}
			if at := cursorVoltAt(s, zero, 0); math.Abs(at) > 1e-9 {
				t.Errorf("a cursor laid on the trace's zero reads %.4g V", at)
			}
		})
	}
}

// The time cursors' volts go with the record they are of: an envelope has none.
// TRLC-LINKS: REQ-DSO-217
func TestTimeCursorsHaveNoVoltsOnAnEnvelope(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	press(t, c, "f4")
	if res := c.SheetSet("curs.mode", nil, "Time"); !res.OK {
		t.Fatalf("time cursors: %+v", res)
	}
	volts := func() bool {
		c.amu.Lock()
		defer c.amu.Unlock()
		return c.ana.curOK[0]
	}
	r.show(toneFrame(""))
	if !volts() {
		t.Fatal("no volts on a sampled record")
	}
	env := toneFrame("")
	env.Flags |= sample.Envelope
	r.show(env)
	if volts() {
		t.Error("the volts of the record before stay beside an envelope")
	}
	for _, f := range c.View().Meas.Facts {
		if f.Name == "ΔV" && !strings.Contains(f.Value, "—") {
			t.Errorf("ΔV is %q", f.Value)
		}
	}
}

// MEASURE's voltage cursors stand on the trace's top and base as drawn, and read
// what the table beside them does, however the channel is coupled or inverted.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-224
func TestMeasureCursorsOnTheDrawnTrace(t *testing.T) {
	for _, cpl := range []int{dsp.CoupleDC, dsp.CoupleAC} {
		for _, inv := range []bool{false, true} {
			c, eng, fe := newC(t)
			eng.set(func(st *instrument.Stats) { st.TdivS, st.TrigPosFrac = 500e-6, 0.5 })
			fe.SetOffset(0, 0.5)
			if err := fe.SetCoupling(0, cpl); err != nil {
				t.Fatal(err)
			}
			c.SetInverter(&flips{inv})
			const n = 20000
			codes := make([]uint8, n)
			for i := range codes {
				codes[i] = uint8(110 + 50*(i/1000%2))
			}
			f := &sample.Frame{
				WinPoints: n, TriggerAt: n / 2, SampleS: 5e-3 / n, Snapshot: sample.Settings{TdivS: 500e-6},
				Traces: []sample.Trace{{Codes8: codes, Valid: n}, {Ch: 1, Codes8: codes, Valid: n}},
			}
			c.SetFrameSource(func(fn func(*sample.Frame)) { fn(f) })
			c.mu.Lock()
			c.curOn, c.curType, c.curPend = true, 1, nil
			c.mu.Unlock()
			c.measureCursors()
			s := c.snap()
			m := measureCh(f, s, 0)
			step := readGridOf(s, 0).stepV
			a, b := cursorVolts(s, 0)
			if math.Abs(a-m.Vtop) > step || math.Abs(b-m.Vbase) > step || s.curY[0] >= s.curY[1] {
				t.Errorf("coupling %d, inverted %v: the cursors read %.4g and %.4g V at %.3g and %.3g, the table %.4g and %.4g V", cpl, inv, a, b, s.curY[0], s.curY[1], m.Vtop, m.Vbase)
			}
		}
	}
}

// The time cursors read a stopped record's trace where they stand on it at any
// time/div set since, zoomed too, and nothing beside the record.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-008
func TestTimeCursorsOnAStoppedRecordAtAnotherTimeDiv(t *testing.T) {
	c, eng, _ := newC(t)
	eng.set(func(st *instrument.Stats) { st.Running, st.TdivS, st.TrigPosFrac = false, 200e-6, 0.3 })
	const n, cols = 24000, 20000 // 2.4 ms, a level each 100 us
	codes := make([]uint8, n)
	for i := range codes {
		codes[i] = uint8(40 + 6*(i/1000))
	}
	f := &sample.Frame{
		Seq: 1, WinPoints: cols, TriggerAt: 8000, SampleS: 2e-3 / cols, Snapshot: sample.Settings{TdivS: 200e-6},
		Traces: []sample.Trace{{Codes8: codes, Valid: n}, {Ch: 1, Codes8: codes, Valid: n}},
	}
	c.SetFrameSource(func(fn func(*sample.Frame)) { fn(f) })
	c.OnFrame(f)
	if res := c.SheetSet("curs.mode", nil, "Time"); !res.OK {
		t.Fatalf("cursors on: %+v", res)
	}
	for row, at := range map[string]string{"curs.a": "-250us", "curs.b": "350us"} {
		if res := c.SheetSet(row, nil, at); !res.OK {
			t.Fatalf("%s %s: %+v", row, at, res)
		}
	}
	var want [2]float64
	for _, x := range []struct {
		tdiv float64
		zoom int
	}{{200e-6, 1}, {500e-6, 1}, {100e-6, 1}, {50e-6, 1}, {500e-6, 2}} {
		eng.set(func(st *instrument.Stats) { st.TdivS = x.tdiv })
		c.mu.Lock()
		c.zoom, c.zoomOff = x.zoom, .02
		c.mu.Unlock()
		v, _, _ := cursorTraceVolts(f, c.snap())
		if want == ([2]float64{}) {
			if want = v[0]; want[0] == want[1] || math.IsNaN(want[0]+want[1]) {
				t.Fatalf("the cursors read %v", want)
			}
		}
		if v[0] != want {
			t.Errorf("at %g us/div, zoom %d, the cursors read %v V, at the record's own %v", x.tdiv*1e6, x.zoom, v[0], want)
		}
		// SCPI is told the same, at the same times
		if r := c.CursorReadout(0); r.Trace != want || math.Abs(r.Time[0]+250e-6) > 1e-9 || math.Abs(r.Time[1]-350e-6) > 1e-9 {
			t.Errorf("at %g us/div, zoom %d, CRVA? is told %+v, want %v V at -250 and 350 us", x.tdiv*1e6, x.zoom, r, want)
		}
	}
	c.mu.Lock()
	c.zoom, c.zoomOff = 1, 0
	c.mu.Unlock()
	if res := c.SheetSet("curs.b", nil, "2ms"); !res.OK {
		t.Fatalf("%+v", res)
	}
	if v, _, _ := cursorTraceVolts(f, c.snap()); !math.IsNaN(v[0][1]) {
		t.Errorf("2 ms after the trigger, past the record's end, reads %g V", v[0][1])
	}
}

// On a live picture's bucket that holds a swing a time cursor reads no volts and
// says why, not whichever of the two extremes it stands on; where the extremes
// are a noise apart it reads their middle.
// TRLC-LINKS: REQ-DSO-217
func TestCursorVoltsOnABand(t *testing.T) {
	c, eng, _ := newC(t)
	eng.set(func(st *instrument.Stats) { st.TdivS, st.TrigPosFrac = 2e-3, 0.5 })
	const n = 4096
	band, line := make([]uint8, n), make([]uint8, n)
	for i := range band {
		band[i], line[i] = uint8(103+50*(i%2)), uint8(140+2*(i%2))
	}
	f := &sample.Frame{
		WinPoints: n, TriggerAt: n / 2, SampleS: 20e-3 / n, Snapshot: sample.Settings{TdivS: 2e-3}, Content: sample.PeakPairs, Flags: sample.Ordered,
		Traces: []sample.Trace{{Codes8: band, Valid: n}, {Ch: 1, Codes8: line, Valid: n}},
	}
	c.mu.Lock()
	c.curOn, c.curType, c.curT, c.curPend = true, 0, [2]float64{-1e-3, 1e-3}, nil
	c.mu.Unlock()
	s := c.snap()
	v, ok, wide := cursorTraceVolts(f, s)
	if !math.IsNaN(v[0][0]) || !math.IsNaN(v[0][1]) || !wide[0] || !ok[0] {
		t.Errorf("on the band: %v, band %v", v[0], wide[0])
	}
	if want := measureCh(f, s, 1); wide[1] || math.Abs(v[1][0]-(want.Vmin+want.Vmax)/2) > readGridOf(s, 1).stepV {
		t.Errorf("on the line: %v, band %v, want the middle of %g and %g V", v[1], wide[1], want.Vmin, want.Vmax)
	}
	// SCPI is told the same
	c.SetFrameSource(func(fn func(*sample.Frame)) { fn(f) })
	if r := c.CursorReadout(0); !math.IsNaN(r.Trace[0]) || !math.IsNaN(r.Trace[1]) {
		t.Errorf("CRVA? is told %v V on the band", r.Trace)
	}
	if r := c.CursorReadout(1); r.Trace != v[1] {
		t.Errorf("CRVA? is told %v V on the line, the screen %v", r.Trace, v[1])
	}
	var b strings.Builder
	for _, l := range cursorLines(s, v, ok, wide) {
		b.WriteString(l.Text + "\n")
	}
	for _, x := range timeCursorFacts(s, v, ok, wide) {
		b.WriteString(x.Name + " " + x.Value + "\n")
	}
	if said := b.String(); strings.Count(said, bandWhy) != 2 {
		t.Errorf("the reason is not given:\n%s", said)
	}
}
