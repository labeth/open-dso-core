package engine

import (
	"math"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// wholeRollBoard rolls, and places its whole stored record.
type wholeRollBoard struct{ scaledRollBoard }

func (b wholeRollBoard) Readout() hal.Readout { return wholeReadout{b.Board.Readout()} }

// restartingStream takes no commits while it runs.
type restartingStream struct{ *scaledStream }

func (restartingStream) TakesCommits() bool { return false }

type restartingRollBoard struct{ wholeRollBoard }

func (b restartingRollBoard) Streamer() (hal.Streamer, bool) { return restartingStream{b.st}, true }

// A STOP of the roll view, and a setting changed after it, leave the view
// shown: never a record captured, or stopped on, before it rolled.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-010
func TestAStoppedRollStaysShown(t *testing.T) {
	for _, tc := range []struct {
		name             string
		restarts, before bool // the stream takes no commits; a record is stopped on before the roll
	}{
		{"captures before", false, false},
		{"captures before, restarts", true, false},
		{"stopped before", false, true},
		{"stopped before, restarts", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &scaledStream{}
			st.vdiv.Store(math.Float64bits(1))
			whole := wholeRollBoard{scaledRollBoard{halfake.New(halfake.Config{}), st}}
			var b hal.Board = whole
			if tc.restarts {
				b = restartingRollBoard{whole}
			}
			s := loopState(hal.Auto)
			s.TimeDivS = 1e-3
			inst := instrument.New(s, nil)
			c := startLoop(b, inst)
			defer c.stop()
			change := func(f func(*instrument.State)) {
				t.Helper()
				if err := inst.Change(func(s *instrument.State) error { f(s); return nil }); err != nil {
					t.Fatal(err)
				}
			}
			n := len(c.waitFor(t, 3))
			if tc.before {
				change(func(s *instrument.State) { s.Running = false })
				for end := time.Now().Add(20 * time.Second); c.waitFor(t, n)[n-1].Len() != recordSpan; n++ {
					if time.Now().After(end) {
						t.Fatal("no stopped record")
					}
					c.waitFor(t, n+1)
				}
			}
			change(func(s *instrument.State) { s.TimeDivS, s.Running = 200e-3, true })
			first := n
			for got := c.waitFor(t, n); !got[n-1].Flags.Has(sample.Roll); n++ {
				got = c.waitFor(t, n+1)
				first = n
			}
			change(func(s *instrument.State) { s.Running = false })
			for st.stops.Load() == 0 {
				time.Sleep(time.Millisecond)
			}
			time.Sleep(20 * time.Millisecond)
			change(func(s *instrument.State) { s.Channels[0].VoltsDiv = 2 })
			time.Sleep(20 * time.Millisecond)
			for i, f := range c.waitFor(t, n)[first:] {
				if !f.Flags.Has(sample.Roll) {
					t.Fatalf("frame %d after the roll began is a record of %d samples", i, f.Len())
				}
			}
		})
	}
}
