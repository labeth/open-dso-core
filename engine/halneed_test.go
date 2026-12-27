package engine

import (
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
)

// needless is a board that refuses every record a reader asks for: in its plan, or
// when it is configured.
type needless struct {
	*halfake.Board
	configure bool
}

func (b needless) Planner() hal.Planner   { return needlessPlanner{b.Board.Planner(), b.configure} }
func (b needless) Acquirer() hal.Acquirer { return needlessAcquirer{b.Board.Acquirer()} }

type needlessPlanner struct {
	hal.Planner
	plans bool
}

func (p needlessPlanner) Plan(r hal.Request) (hal.Plan, error) {
	if r.ScreenSamples > 0 && !p.plans {
		return hal.Plan{}, hal.Refuse(hal.ModeRefusal, "not with this trigger")
	}
	return p.Planner.Plan(r)
}

type needlessAcquirer struct{ hal.Acquirer }

func (a needlessAcquirer) Configure(p hal.Plan) error {
	if p.Request.ScreenSamples > 0 {
		return hal.Refuse("decimation", "not this one")
	}
	return a.Acquirer.Configure(p)
}

// A reader whose record the board refuses never stops the captures, and no setting
// is refused for it: the scope captures as without the reader, in every mode, and
// takes the settings changed meanwhile.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-010, REQ-DSO-1001
func TestHALRefusedReaderCostsNoCapture(t *testing.T) {
	for name, configure := range map[string]bool{"the plan": false, "the configuration": true} {
		for _, mode := range []hal.AcqMode{hal.Normal, hal.PeakDetect, hal.Average, hal.HighRes} {
			b := needless{halfake.New(halfake.Config{}), configure}
			s := loopState(hal.Auto)
			s.Mode, s.Averages, s.EresLen = mode, 4, 5
			inst := instrument.New(s, nil)
			said := make(chan string, 100)
			inst.OnRefused(func(err error) {
				select {
				case said <- err.Error():
				default:
				}
			})
			inst.Lease("spectrum", instrument.RecordNeed{Samples: 16384, Enough: true}, 10*time.Second)
			c := startLoop(b, inst)
			c.waitFor(t, 2)
			_ = inst.Change(func(s *instrument.State) error { s.TimeDivS *= 2; return nil })
			want := inst.State().TimeDivS
			c.waitFor(t, 6)
			c.stop()
			if got := inst.State(); got.TimeDivS != want || got.Mode != mode {
				t.Errorf("%s refused, mode %v: the state is %g s/div in %v", name, mode, got.TimeDivS, got.Mode)
			}
			if len(said) > 0 {
				t.Errorf("%s refused, mode %v: the user was told %q", name, mode, <-said)
			}
		}
	}
}
