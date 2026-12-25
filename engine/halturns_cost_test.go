package engine

import (
	"testing"
	"time"

	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// A record ends the tool's turn. After a cheap one the next is due at once, after
// a dear one in seven times its cost, 2 s at most, whatever its rate; one read for
// the scope's own need, or a stopped one, leaves the turn the tool's.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-010
func TestATurnEndsAtItsRecord(t *testing.T) {
	need := instrument.RecordNeed{FullRate: true}
	for _, tc := range []struct {
		name    string
		content sample.Content
		own     bool // read for the scope's own need
		stopped bool
		cost    time.Duration
		goesOn  bool
		pause   time.Duration // to the next turn
	}{
		{"cheap", sample.RawFullRate, false, false, turnFree, false, 0},
		{"dear", sample.RawFullRate, false, false, 100 * time.Millisecond, false, 700 * time.Millisecond},
		{"very dear", sample.RawFullRate, false, false, time.Second, false, turnMost},
		{"the scope's own", sample.PeakPairs, true, false, 100 * time.Millisecond, true, 0},
		{"decimated", sample.RawDecimated, false, false, 100 * time.Millisecond, false, 700 * time.Millisecond},
		{"stopped", sample.RawFullRate, false, true, 100 * time.Millisecond, true, 0},
	} {
		c := &HALCycle{running: !tc.stopped, turns: turns{live: true, in: true, need: need}}
		if !tc.own {
			c.need = need
		}
		f := &sample.Frame{Content: tc.content}
		c.turnTaken(f, tc.cost, false)
		if f.Between != tc.own {
			t.Errorf("%s: marked as one between: %v", tc.name, f.Between)
		}
		if c.turns.in != tc.goesOn || c.turns.next.Sub(c.turns.took) != tc.pause {
			t.Errorf("%s: the turn goes on %v, the pause is %v, want %v and %v", tc.name, c.turns.in, c.turns.next.Sub(c.turns.took), tc.goesOn, tc.pause)
		}
	}
}
