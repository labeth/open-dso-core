// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"testing"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// TRLC-LINKS: REQ-DSO-139
func TestMaskBuildRestartsFromStoppedRecordToLivePreview(t *testing.T) {
	c, e, _ := newC(t)
	var seq uint64
	c.SetFrameSource(func(fn func(*sample.Frame)) {
		seq++
		n := 100
		if seq == 1 {
			n = 1000
		}
		sig := make([]uint8, n)
		for i := range sig {
			sig[i] = 100
			if i >= n/2 {
				sig[i] = 180
			}
		}
		fn(&sample.Frame{Seq: seq, WinPoints: n, TriggerAt: float64(n / 2), SampleS: 2e-9, Snapshot: sample.Settings{TdivS: 1e-6}, Traces: []sample.Trace{{Codes8: sig, Valid: n}, {Ch: 1, Codes8: sig, Valid: n}}})
	})
	c.maskBuildRun(c.maskGen, 8, 1, 2, 0, .5)
	found := false
	for _, call := range e.calls {
		if call.what == "mask" {
			found = true
			if call.a != 100 {
				t.Fatalf("mask geometry: %+v", call)
			}
		}
	}
	if !found {
		t.Fatalf("no live mask installed: %s", c.MaskStatus())
	}
}

type maskRecordingEng struct {
	*fakeEng
	mask *engine.Mask
}

// TRLC-LINKS: REQ-DSO-139
func (e *maskRecordingEng) SetMask(m *engine.Mask) { e.mask = m }

// TRLC-LINKS: REQ-DSO-139
func TestMaskBuildAtLeftTriggerPosition(t *testing.T) {
	_, base, fe := newC(t)
	e := &maskRecordingEng{fakeEng: base}
	c := newCtl(e, fe, testTdivs, 500e-6, t.Logf)
	var seq uint64
	c.SetFrameSource(func(fn func(*sample.Frame)) {
		seq++
		fn(&sample.Frame{Seq: seq, WinPoints: 4, TriggerAt: 2, SampleS: 2e-9, Snapshot: sample.Settings{TdivS: 1e-6}, Traces: []sample.Trace{{Codes8: []uint8{40, 60, 180, 200}, Valid: 4}, {Ch: 1, Valid: 4}}})
	})
	c.maskBuildRun(c.maskGen, 8, 0, 0, 0, 0)
	if e.mask == nil || e.mask.Lo[0] != 180 || e.mask.Hi[0] != 180 || e.mask.Lo[2] != 0 || e.mask.Hi[2] != 255 {
		t.Fatalf("left-position mask used a centred window: %+v", e.mask)
	}
}

// clearingEng has the mask cleared by a key just as a build hands its own over.
type clearingEng struct {
	*fakeEng
	clear func()
}

// TRLC-LINKS: REQ-DSO-139
func (e *clearingEng) SetMask(m *engine.Mask) {
	if do := e.clear; m != nil && do != nil {
		e.clear = nil
		do()
	}
	e.fakeEng.SetMask(m)
}

// stepFrames shows the same step at every look, with the settings generation gen
// gives it.
// TRLC-LINKS: REQ-DSO-139
func stepFrames(gen func(seq uint64) uint64) func(func(*sample.Frame)) {
	var seq uint64
	return func(fn func(*sample.Frame)) {
		seq++
		sig := make([]uint8, 100)
		for i := range sig {
			sig[i] = choose[uint8](i < 50, 100, 180)
		}
		fn(&sample.Frame{Seq: seq, CaptureGen: gen(seq), WinPoints: 100, TriggerAt: 50, SampleS: 2e-9, Snapshot: sample.Settings{TdivS: 1e-6}, Traces: []sample.Trace{{Codes8: sig, Valid: 100}, {Ch: 1, Codes8: sig, Valid: 100}}})
	}
}

// Clear mask as a build ends stands: no mask, no test.
// TRLC-LINKS: REQ-DSO-139
func TestClearAsAMaskBuildEndsStands(t *testing.T) {
	_, base, fe := newC(t)
	e := &clearingEng{fakeEng: base}
	c := newCtl(e, fe, testTdivs, 500e-6, t.Logf)
	c.SetFrameSource(stepFrames(func(uint64) uint64 { return 0 }))
	c.maskAutoTest = true
	e.clear = c.clearMask
	c.maskBuildRun(c.maskGen, 8, 1, 2, 0, .5)
	if st := e.Snapshot(); st.MaskSet || st.MaskMode != 0 {
		t.Errorf("cleared, the mask is there again: %v, mode %d", st.MaskSet, st.MaskMode)
	}
}

// A trigger moved across the screen while a mask is built has the mask made for
// its new place.
// TRLC-LINKS: REQ-DSO-139
func TestMaskBuildFollowsTheTriggersPlace(t *testing.T) {
	c, e, _ := newC(t)
	c.SetFrameSource(stepFrames(func(seq uint64) uint64 {
		if seq < 4 {
			return 1
		}
		e.set(func(st *instrument.Stats) { st.TrigPosFrac, st.CaptureGen = .2, 2 })
		return 2
	}))
	e.set(func(st *instrument.Stats) { st.TrigPosFrac = .5 })
	c.maskBuildRun(c.maskGen, 8, 1, 2, 0, .5)
	if m := e.mask; m == nil || m.PosFrac != .2 || m.Hi[5] > 150 || m.Lo[40] < 150 {
		t.Errorf("the trigger is at 20 %% of the screen: %+v", m)
	}
}
