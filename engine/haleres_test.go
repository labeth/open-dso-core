package engine

import (
	"math"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// eresBoard is the whole-record fake whose planner filters nothing: ERES
// is refused, as on a board that leaves it to math on the frames.
type eresBoard struct{ wholeBoard }

func (b eresBoard) Planner() hal.Planner { return noEresPlanner{b.wholeBoard.Planner()} }

type noEresPlanner struct{ hal.Planner }

func (p noEresPlanner) Plan(r hal.Request) (hal.Plan, error) {
	if r.Mode == hal.HighRes {
		return hal.Plan{}, hal.Refuse("acquisition mode", "no ERES in the board")
	}
	return p.Planner.Plan(r)
}

// ERES on a board that filters nothing is the boxcar on the frames read,
// on 8-bit and on 16-bit codes; stopped, a new length filters the held
// record again without reading the board, and the same length shows the
// same filtered copy.
// TRLC-LINKS: REQ-DSO-012
func TestHALEresInSoftware(t *testing.T) {
	for _, fm := range []sample.CodeFormat{{}, {Bits: 12, Storage: sample.U16, Shift: 4, Min: 0x0800, Max: 0xF7F0, Mid: 0x8000}} {
		b := eresBoard{wholeBoard{Board: halfake.New(halfake.Config{Format: fm})}}
		s := loopState(hal.Single)
		s.Mode, s.EresLen = hal.HighRes, 5
		inst := instrument.New(s, nil)
		c := startLoop(b, inst)
		got := c.waitFor(t, 2)
		for _, f := range got[:2] {
			if !strings.Contains(f.Cond.Filter, "ERES 5-point boxcar") || f.Content == sample.PeakPairs {
				t.Fatalf("%v frame %v filtered %q, want the 5-point boxcar on samples", fm.Storage, f.Content, f.Cond.Filter)
			}
		}
		if inst.State().Mode != hal.HighRes {
			t.Fatal("the mode was refused")
		}
		whole := got[1]
		reads := strings.Count(strings.Join(b.Calls(), " "), "Read")
		_ = inst.Change(func(s *instrument.State) error { s.EresLen = 9; return nil })
		c.waitFor(t, 3)
		_ = inst.Change(func(s *instrument.State) error { s.Channels[0].VoltsDiv = 2; return nil })
		got = c.waitFor(t, 4)
		c.stop()
		if n := strings.Count(strings.Join(b.Calls(), " "), "Read"); n != reads {
			t.Fatalf("%d board reads while stopped", n-reads)
		}
		again, same := got[2], got[3]
		if !strings.Contains(again.Cond.Filter, "ERES 9-point") || again.ContentID == whole.ContentID {
			t.Fatalf("new length: %q content %d (was %d)", again.Cond.Filter, again.ContentID, whole.ContentID)
		}
		if same.ContentID != again.ContentID {
			t.Fatal("the same filter filtered the held record again")
		}
	}
}

// The bandwidth behind two filters is less than either leaves: a boxcar of a frame that
// the board filtered already does not say its own alone.
// TRLC-LINKS: REQ-DSO-012
func TestEresBandwidthBehindAnotherFilter(t *testing.T) {
	f := &sample.Frame{SampleS: 1e-6}
	own := boxcarBand(f, 5)
	if math.Abs(own-.443/5e-6) > 1 {
		t.Errorf("alone %g Hz", own)
	}
	f.Cond.BandwidthHz = own
	if got := boxcarBand(f, 5); math.Abs(got-own/math.Sqrt2) > 1 {
		t.Errorf("behind one of the same bandwidth %g Hz, want %g", got, own/math.Sqrt2)
	}
}

// A running picture in precision whose samples do not fit the memory is an envelope of
// the plain ones: it is said once, and again after the precision was off.
// TRLC-LINKS: REQ-DSO-012, REQ-DSO-1001
func TestPrecisionThatThePictureDoesNotHaveIsSaid(t *testing.T) {
	s := loopState(hal.Auto)
	s.Mode, s.Precision, s.Running, s.Single = hal.HighRes, true, true, false
	inst := instrument.New(s, nil)
	said := 0
	inst.OnRefused(func(error) { said++ })
	c := &HALCycle{inst: inst}
	c.mem.store = func(int) (sample.Hold, error) { return sample.Hold{}, nil }
	req := hal.Request{Channels: []int{0, 1}}
	c.plan.WinSamples = slotMin / 2
	if c.sayThinned(s, req); said != 0 {
		t.Error("said of a picture that fits")
	}
	c.plan.WinSamples++
	c.sayThinned(s, req)
	if c.sayThinned(s, req); said != 1 {
		t.Errorf("said %d times, want once", said)
	}
	off := s
	off.Mode = hal.Normal
	c.sayThinned(off, req)
	if c.sayThinned(s, req); said != 2 {
		t.Errorf("switched on again: said %d times in all, want 2", said)
	}
}

// notingBoard's acquirer has a note on the trigger in peak detect.
type notingBoard struct {
	hal.Board
	a notingAcquirer
}

type notingAcquirer struct {
	hal.Acquirer
	note *string
}

// TRLC-LINKS: REQ-DSO-012
func (b notingBoard) Acquirer() hal.Acquirer { return b.a }

// TRLC-LINKS: REQ-DSO-012
func (a notingAcquirer) PeakNote() string { return *a.note }

// What the trigger misses in peak detect is said once, when the board knows it,
// and again after another mode.
// TRLC-LINKS: REQ-DSO-012
func TestPeakTriggerNoteIsSaidOnce(t *testing.T) {
	s := loopState(hal.Auto)
	s.Mode = hal.PeakDetect
	inst := instrument.New(s, nil)
	said, note := 0, ""
	inst.OnRefused(func(error) { said++ })
	c := &HALCycle{inst: inst, b: notingBoard{a: notingAcquirer{note: &note}}, cur: s}
	for i, step := range []struct {
		note string
		mode hal.AcqMode
		want int
	}{
		{"", hal.PeakDetect, 0},
		{"glitches do not trigger", hal.PeakDetect, 1},
		{"glitches do not trigger", hal.PeakDetect, 1},
		{"", hal.PeakDetect, 1}, // a faster timebase, and back
		{"glitches do not trigger", hal.PeakDetect, 1},
		{"", hal.Normal, 1},
		{"glitches do not trigger", hal.PeakDetect, 2},
	} {
		note, c.cur.Mode = step.note, step.mode
		c.sayPeakNote()
		if said != step.want || inst.Snapshot().PeakNote != step.note {
			t.Errorf("step %d: said %d times, want %d; the note is %q", i, said, step.want, inst.Snapshot().PeakNote)
		}
	}
}
