// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"image"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// hdMaskHand is a hand at the Mask workspace with a mask of the tone, testing.
// TRLC-LINKS: REQ-DSO-403
func hdMaskHand(t *testing.T) *hdHand {
	t.Helper()
	r := newHDHand(t)
	r.key("f5")
	f := hdMaskTone()
	m := engine.MaskFromFrame(f, 0, r.pos(), .02, .3, 10)
	if m == nil {
		t.Fatal("no mask")
	}
	r.engineMask().SetMask(m)
	r.engineMask().SetMaskMode(engine.MaskTest)
	r.test(hdMaskTone(), engine.MaskBasis{})
	if r.v.Mask.Phase != touchui.MaskTesting || r.v.Extra.Word != "Passing" {
		t.Fatalf("phase %v, %q", r.v.Mask.Phase, r.v.Extra.Word)
	}
	return r
}

// hdMaskTone is toneFrame as a board delivers it, with its format.
// TRLC-LINKS: REQ-DSO-014
func hdMaskTone() *sample.Frame {
	f := toneFrame("")
	for i := range f.Traces {
		f.Traces[i].Format, f.Traces[i].CodesPerDiv = sample.Format8, 25
	}
	return f
}

// pos is the trigger's place on the screen.
// TRLC-LINKS: REQ-DSO-404
func (r *hdHand) pos() float64 {
	s := r.c.snap()
	defer s.release()
	return s.st.TrigPosFrac
}

// engineMask is the mask test of the scope.
// TRLC-LINKS: REQ-DSO-014
func (r *hdHand) engineMask() *engine.FrameMask {
	e, ok := r.c.eng.(interface{ frameMask() *engine.FrameMask })
	if !ok {
		r.t.Fatal("no mask test")
	}
	return e.frameMask()
}

// test has the mask test record f, as the acquisition does, and shows it.
// TRLC-LINKS: REQ-DSO-014
func (r *hdHand) test(f *sample.Frame, basis engine.MaskBasis) {
	r.engineMask().Test(f, r.pos(), false, basis)
	r.show(f)
}

// The band on the plot is what the engine tests: the record it was made from
// lies in it wherever the trigger is on the screen, its two outermost columns
// have none, and a record that fails leaves it where the picture says so.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-404
func TestHDMaskBandIsTheEngines(t *testing.T) {
	r := hdMaskHand(t)
	for _, pos := range []string{"50", "20", "75", "50"} {
		if pos != "50" {
			set(t, r.c, "time.trig_pos", pos)
		}
		r.test(hdMaskTone(), engine.MaskBasis{})
		v := &r.v
		if len(v.Mask.Low) != hdMaskCols || len(v.Mask.High) != hdMaskCols {
			t.Fatalf("trigger at %s %%: %d columns", pos, len(v.Mask.Low))
		}
		if k := r.engineMask().Counts(); k.Fail != 0 {
			t.Fatalf("trigger at %s %%: the mask's own signal fails: %+v", pos, k)
		}
		sig, n := r.f.Codes8(0), float64(r.f.Len())
		s := r.c.snap()
		z := float64(max(s.vert[0].zoom, 1)) / s.cpdOf(0)
		s.release()
		some := 0
		for i := range hdMaskCols {
			if v.Mask.Low[i] > v.Mask.High[i] {
				continue
			}
			some++
			at := (v.Window[0] + (float64(i)+.5)/hdMaskCols*(v.Window[1]-v.Window[0])) * n
			y := float32((float64(sig[int(at)]) - sample.Mid8) * z)
			if y < v.Mask.Low[i]-1e-4 || y > v.Mask.High[i]+1e-4 {
				t.Fatalf("trigger at %s %%, column %d: %g is outside %g to %g", pos, i, y, v.Mask.Low[i], v.Mask.High[i])
			}
		}
		if some < hdMaskCols/4 {
			t.Errorf("trigger at %s %%: a band in %d columns", pos, some)
		}
	}
}

// A record that fails with "Stop on fail" is marked where it left the mask,
// the cell says Failed with the engine's counts; another record has no mark.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func TestHDMaskFailedAt(t *testing.T) {
	r := hdMaskHand(t)
	r.engineMask().SetMaskMode(engine.MaskStopFail)
	bad := hdMaskTone()
	n := bad.Len()
	from := n*6/10 + 37
	for i := from; i < from+60; i++ {
		bad.Codes8(0)[i] = 250
	}
	r.test(bad, engine.MaskBasis{})
	m, k := &r.v.Mask, r.engineMask().Counts()
	if m.Phase != touchui.MaskFailed || r.v.Extra.Word != "Failed" || !r.v.Extra.Bad {
		t.Fatalf("phase %v, %+v", m.Phase, r.v.Extra)
	}
	if uint64(r.v.Extra.Values[0].Value.V) != k.Fail || uint64(r.v.Extra.Values[1].Value.V) != k.Pass || k.Fail != 1 {
		t.Errorf("counts %+v, the engine's %+v", r.v.Extra.Values, k)
	}
	a, b := m.FailedAt[0]*float64(n), m.FailedAt[1]*float64(n)
	if math.Abs(a-float64(from)) > 2 || math.Abs(b-float64(from+60)) > 2 {
		t.Errorf("failed at samples %g to %g, not %d to %d", a, b, from, from+60)
	}
	r.show(hdMaskTone())
	if r.v.Mask.FailedAt != [2]float64{} {
		t.Errorf("another record is marked at %v", r.v.Mask.FailedAt)
	}
}

// What cannot be compared is skipped, is told, and is no failure: another
// slope, type, source or coupling. A look at the FFT changes no count.
// TRLC-LINKS: REQ-DSO-014, REQ-DSO-403
func TestHDMaskSkips(t *testing.T) {
	r := hdMaskHand(t)
	was := r.engineMask().Counts()
	for i, b := range []engine.MaskBasis{
		{Stages: []hal.TrigStage{{Levels: hal.Levels{Slope: hal.Falling}}}},
		{Type: 1},
		{Stages: []hal.TrigStage{{Source: hal.Source{Index: 1}}}},
		{Coupling: hal.AC},
	} {
		r.test(hdMaskTone(), b)
		k := r.engineMask().Counts()
		if k.Skip != uint64(i+1) || k.Fail != was.Fail || k.Pass != was.Pass {
			t.Errorf("%+v: %+v", b, k)
		}
		if x := r.v.Extra.Values[2]; x.Label != "Skipped" || x.Value.V != float64(i+1) {
			t.Errorf("the cell has %+v", x)
		}
	}
	r.key("f3")
	r.test(hdMaskTone(), engine.MaskBasis{})
	r.key("f5")
	r.test(hdMaskTone(), engine.MaskBasis{})
	if k := r.engineMask().Counts(); k.Fail != 0 || k.Pass != was.Pass+2 {
		t.Errorf("after a look at the FFT: %+v", k)
	}
}

// The build from its key: the run cell counts it, a tap there stops it and the
// mask before stays; one that goes on ends in a test; Undo of Clear brings the
// mask back.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407, REQ-DSO-417
func TestHDMaskBuildFlow(t *testing.T) {
	r := newHDHand(t)
	r.key("f5")
	if r.v.Mask.Phase != touchui.MaskNone || r.v.Extra.Word != "No mask" || r.v.Extra.Bad {
		t.Fatalf("a mask before there is one: %+v", r.v.Extra)
	}
	busy := func() bool {
		s := r.c.snap()
		defer s.release()
		return s.maskBusy
	}
	r.h.act(hdRowBuild, 0)
	r.draw()
	if r.v.Mask.Phase != touchui.MaskBuilding || r.v.Run.Word != "Building" || r.v.Extra.Word != "–" {
		t.Fatalf("while it builds: phase %v, run %+v, %+v", r.v.Mask.Phase, r.v.Run, r.v.Extra)
	}
	r.tap(touchui.TargetRun)
	for end := time.Now().Add(time.Minute); busy(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("a tap on the run cell does not stop the build")
		}
	}
	r.draw()
	if r.v.Mask.Phase != touchui.MaskNone {
		t.Fatalf("stopped: phase %v", r.v.Mask.Phase)
	}
	if r.v.Notice.Refusal {
		t.Errorf("the scope says %q", r.says())
	}
	r2 := hdMaskHand(t)
	r2.open(hdDrawMask, 1)
	before := r2.h.settings()
	r2.h.act("cmp.clear_mask", 0)
	r2.draw()
	if r2.v.Mask.Phase != touchui.MaskNone {
		t.Fatalf("Clear mask leaves %v", r2.v.Mask.Phase)
	}
	r2.tap(touchui.TargetUndo)
	r2.same(before, "after Undo of Clear mask")
	r2.show(hdMaskTone())
	if len(r2.v.Mask.Low) != hdMaskCols {
		t.Error("Undo brings no band back")
	}
}

// A paused mask test goes on as it was: a test that stops when it fails does
// not become one that goes on.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func TestHDMaskGoesOnAsItWas(t *testing.T) {
	r := hdMaskHand(t)
	for _, mode := range []int{engine.MaskStopFail, engine.MaskTest} {
		if err := r.c.setMaskMode(mode); err != nil {
			t.Fatal(err)
		}
		for _, want := range []int{0, mode} { // Pause, then Continue
			r.h.act(hdRowMask, 0)
			if got := r.c.eng.Snapshot().MaskMode; got != want {
				t.Errorf("of mode %d: %d, want %d", mode, got, want)
			}
		}
	}
}

// marked is where the picture of now differs from one without the marks of a
// failure, and how many pixels do.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (r *hdHand) marked() (at image.Rectangle, n int) {
	draw := func(v *touchui.View) *render.Image32 {
		sf := render.NewImage32(&render.Metrics1024x600, hal.XRGB8888)
		(&render.HD{}).RenderHD(sf, r.f, v, false)
		return sf
	}
	none := r.v
	none.Mask.FailedAt, none.Mask.Left = [2]float64{}, nil
	with, without := draw(&r.v), draw(&none)
	for y := range 600 {
		for x := range 1024 {
			if with.At(x, y) != without.At(x, y) {
				at, n = at.Union(image.Rect(x, y, x+1, y+1)), n+1
			}
		}
	}
	return at, n
}

// Where a record leaves the mask its band says so, at the tested channel and
// inside the plot: a record that fails from end to end paints neither the
// other channels nor the drawer, and a test that goes on marks its failures
// too. A record that passes has no mark.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-408
func TestHDMaskMarksStayAtTheChannel(t *testing.T) {
	for _, mode := range []int{engine.MaskTest, engine.MaskStopFail} {
		for _, drawer := range []string{"", hdDrawMask} {
			r := hdMaskHand(t)
			if r.h.closeAll(); drawer != "" {
				r.open(drawer, 1)
			}
			if at, n := r.marked(); n > 0 {
				t.Fatalf("mode %d: a record that passes is marked in %v", mode, at)
			}
			r.engineMask().SetMaskMode(mode)
			bad := hdMaskTone()
			for i, c := range bad.Codes8(0) {
				bad.Codes8(0)[i] = c + 40
			}
			r.test(bad, engine.MaskBasis{})
			at, n := r.marked()
			fr := touchui.LayoutOf(r.v.State)
			top, bot := fr.LevelY(float64(slices.Max(r.v.Mask.High))+1), fr.LevelY(float64(slices.Min(r.v.Mask.Low))-1)
			if n < 100 || !at.In(fr.Plot) || at.Min.Y < top || at.Max.Y > bot || n > fr.Plot.Dx()*fr.Plot.Dy()/8 {
				t.Errorf("mode %d, drawer %q: %d pixels in %v, the plot is %v, the band's rows %d to %d", mode, drawer, n, at, fr.Plot, top, bot)
			}
		}
	}
}

// On an inverted channel the mask tests the same signal and is drawn turned over with
// the trace: the record it was made from passes and lies in the band shown.
// TRLC-LINKS: REQ-DSO-014, REQ-DSO-403, REQ-DSO-404
func TestHDMaskTurnsWithTheTrace(t *testing.T) {
	r := hdMaskHand(t)
	r.draw()
	low, high := slices.Clone(r.v.Mask.Low), slices.Clone(r.v.Mask.High)
	r.inv.on[0] = true
	r.test(hdMaskTone(), engine.MaskBasis{})
	if k := r.engineMask().Counts(); k.Fail != 0 {
		t.Fatalf("inverted, the mask's own signal fails: %+v", k)
	}
	step, some := float32(1/25.), 0 // turned about 127.5, a code's step at the most
	for i := range low {
		if low[i] > high[i] {
			continue
		}
		some++
		if a, b := r.v.Mask.Low[i], r.v.Mask.High[i]; max(a+high[i], -a-high[i]) > step+1e-4 || max(b+low[i], -b-low[i]) > step+1e-4 {
			t.Fatalf("column %d: %g to %g, inverted %g to %g", i, low[i], high[i], a, b)
		}
	}
	if some == 0 {
		t.Error("no band")
	}
}
