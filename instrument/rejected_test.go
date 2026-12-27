// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT

package instrument

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/hal"
)

// Triggers all dropped for more than a second are told, few or many; one good
// one, a changed trigger, or none coming any more ends it.
// TRLC-LINKS: REQ-DSO-011
func TestRejectedTriggersAreTold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New(State{Running: true, TimeDivS: 1e-6}, nil)
		is := func(want bool, when string) {
			t.Helper()
			if got := m.Snapshot().TrigRejected; got != want {
				t.Errorf("%s: rejected %v", when, got)
			}
		}
		is(false, "no trigger yet")
		m.NoteTrigger(true)
		is(false, "the first one dropped")
		time.Sleep(2 * time.Second)
		is(true, "one dropped, two seconds ago")
		for range 3 { // a trigger every five seconds
			time.Sleep(5 * time.Second)
			is(true, "between a few")
			m.NoteTrigger(true)
		}
		time.Sleep(11 * time.Second)
		is(false, "none come any more")
		m.NoteTrigger(true)
		is(true, "again")
		m.NoteTrigger(false)
		is(false, "a good one")
		m.NoteTrigger(true)
		time.Sleep(2 * time.Second)
		m.ClearNoiseTriggers()
		is(false, "the level moved")
	})
}

// Good triggers scattered among the dropped ones do not put the notice out:
// it stays while most are dropped, and goes when most are good.
// TRLC-LINKS: REQ-DSO-011
func TestRejectedTriggersStayTold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New(State{Running: true, TimeDivS: 50e-6}, nil)
		for i := range 500 { // ten seconds, a good one twice a second
			m.NoteTrigger(i%25 != 24)
			time.Sleep(20 * time.Millisecond)
			if got := m.Snapshot().TrigRejected; got != (i >= 51) && i != 50 {
				t.Fatalf("trigger %d: rejected %v", i, got)
			}
		}
		for i := range 25 {
			m.NoteTrigger(false)
			time.Sleep(20 * time.Millisecond)
			if got := m.Snapshot().TrigRejected; got && i == 24 {
				t.Fatal("still told after half a second of good triggers")
			}
		}
	})
}

// What is said of peak detect is of the time/div it was said at: one set since
// waits for its own word.
// TRLC-LINKS: REQ-DSO-012
func TestPeakWhyIsOfItsTimebase(t *testing.T) {
	m := New(State{Running: true, TimeDivS: 500e-6}, nil)
	why := func() string { return m.Snapshot().PeakWhy }
	m.SetPeakWhy("not here", 500e-6)
	if why() == "" {
		t.Error("nothing said at the timebase it is of")
	}
	if err := m.Change(func(s *State) error { s.TimeDivS = 200e-6; return nil }); err != nil {
		t.Fatal(err)
	}
	if w := why(); w != "" {
		t.Errorf("the reason of 500 us/div at 200: %q", w)
	}
	m.SetPeakWhy("", 200e-6)
	if w := why(); w != "" {
		t.Errorf("at 200 us/div: %q", w)
	}
}

// The trigger's note is of peak detect alone.
// TRLC-LINKS: REQ-DSO-012
func TestPeakNoteIsOfPeakDetect(t *testing.T) {
	m := New(State{Running: true, TimeDivS: 500e-6, Mode: hal.PeakDetect}, nil)
	m.SetPeakNote("short glitches do not trigger")
	if n := m.Snapshot().PeakNote; n == "" {
		t.Error("nothing said in peak detect")
	}
	if err := m.Change(func(s *State) error { s.Mode = hal.Normal; return nil }); err != nil {
		t.Fatal(err)
	}
	if n := m.Snapshot().PeakNote; n != "" {
		t.Errorf("in Normal: %q", n)
	}
}
