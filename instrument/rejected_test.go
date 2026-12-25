// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT

package instrument

import (
	"testing"
	"testing/synctest"
	"time"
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
