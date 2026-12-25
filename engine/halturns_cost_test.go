package engine

import (
	"testing"
	"time"

	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// A record that costs little ends no turn: every pass reads one. A dear one
// ends it for seven times its cost, 2 s at most, whatever its rate; one read for
// the scope's own need, or a stopped one, leaves the turn the tool's.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-010
func TestATurnEndsAtADearRecord(t *testing.T) {
	need := instrument.RecordNeed{FullRate: true}
	for _, tc := range []struct {
		name    string
		content sample.Content
		own     bool // read for the scope's own need
		stopped bool
		cost    time.Duration
		pause   time.Duration // 0: the turn goes on
	}{
		{"cheap", sample.RawFullRate, false, false, turnFree, 0},
		{"dear", sample.RawFullRate, false, false, 100 * time.Millisecond, 700 * time.Millisecond},
		{"very dear", sample.RawFullRate, false, false, time.Second, turnMost},
		{"the scope's own", sample.PeakPairs, true, false, 100 * time.Millisecond, 0},
		{"decimated", sample.RawDecimated, false, false, 100 * time.Millisecond, 700 * time.Millisecond},
		{"stopped", sample.RawFullRate, false, true, 100 * time.Millisecond, 0},
	} {
		c := &HALCycle{running: !tc.stopped, turns: turns{live: true, in: true, need: need}}
		if !tc.own {
			c.need = need
		}
		f := &sample.Frame{Content: tc.content}
		c.turnTaken(f, tc.cost)
		if f.Between != tc.own {
			t.Errorf("%s: marked as one between: %v", tc.name, f.Between)
		}
		if c.turns.in != (tc.pause == 0) || c.turns.next.Sub(c.turns.took) != tc.pause {
			t.Errorf("%s: the turn goes on %v, the pause is %v, want %v", tc.name, c.turns.in, c.turns.next.Sub(c.turns.took), tc.pause)
		}
	}
}
