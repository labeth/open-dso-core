// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"context"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// paintBoard is coarseBoard whose C1 records are code(i), the trigger at
// value 500, on plans of step samples an index step (0: the profile's).
type paintBoard struct {
	coarseBoard
	code   func(i int) uint8
	step   int
	onRead func()
	onPlan func(r hal.Request)
	onSet  func()
}

func (b paintBoard) FrontEnd() hal.FrontEnd { return paintFrontEnd{b.coarseBoard.FrontEnd(), b} }

type paintFrontEnd struct {
	hal.FrontEnd
	b paintBoard
}

func (f paintFrontEnd) Set(ch int, c hal.Channel) (hal.Channel, error) {
	if f.b.onSet != nil {
		f.b.onSet()
	}
	return f.FrontEnd.Set(ch, c)
}

func (b paintBoard) Readout() hal.Readout { return paintReadout{b.coarseBoard.Readout(), b} }

func (b paintBoard) Planner() hal.Planner { return paintPlanner{b.coarseBoard.Planner(), b} }

type paintPlanner struct {
	hal.Planner
	b paintBoard
}

func (p paintPlanner) Plan(r hal.Request) (hal.Plan, error) {
	if p.b.onPlan != nil {
		p.b.onPlan(r)
	}
	pl, err := p.Planner.Plan(r)
	pl.IndexStep = p.b.step
	return pl, err
}

type paintReadout struct {
	hal.Readout
	b paintBoard
}

func (r paintReadout) ScreenWindow(q hal.ScreenRequest) (hal.Window, error) {
	return rawScreen{r.Readout}.ScreenWindow(q)
}

func (r paintReadout) Read(ctx context.Context, q hal.ReadRequest, dst []*sample.Frame, yield func()) error {
	if err := r.Readout.Read(ctx, q, dst, yield); err != nil {
		return err
	}
	for _, f := range dst[:len(q.Windows)] {
		for i := range f.Traces {
			if t := &f.Traces[i]; t.Ch == 0 {
				for k := range t.Codes8 {
					t.Codes8[k] = r.b.code(k)
				}
			}
		}
	}
	if r.b.onRead != nil {
		r.b.onRead()
	}
	return nil
}

// ramp climbs a code each per samples from lo at the trigger.
func ramp(lo, per float64) func(int) uint8 {
	return func(i int) uint8 { return uint8(math.Round(min(max(lo+float64(i-500)/per, 10), 240))) }
}

// step is lo before value at and hi from it.
func step(at int, lo, hi uint8) func(int) uint8 {
	return func(i int) uint8 {
		if i < at {
			return lo
		}
		return hi
	}
}

// An edge trigger is counted false only when its record shows no edge: not a
// signal too slow to pass the level within the span looked at, not one whose
// index names twice as many samples (a mode of twice the rate), and not a
// capture the settings moved under. One that is counted leaves what it was.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-016
func TestOnlyATriggerWithoutAnEdgeIsFalse(t *testing.T) {
	const level = 128 // 0 V
	falling := func(i int) uint8 { return 255 - ramp(255-(level+6), 30)(i) }
	for _, c := range []struct {
		name    string
		code    func(int) uint8
		step    int
		falling bool
		moved   bool
		want    bool // counted
	}{
		{"an edge at the index", step(498, 60, 200), 0, false, false, false},
		{"a slow climb the board fired 6 codes early on", ramp(level-6, 30), 0, false, false, false},
		{"a slow fall the board fired 6 codes early on", falling, 0, true, false, false},
		{"a slow climb, triggered as falling", ramp(level-6, 30), 0, true, false, true},
		{"flat under the level", step(0, 0, level-4), 0, false, false, true},
		{"flat under the level, an edge 200 samples on", step(700, level-4, 200), 0, false, false, true},
		{"flat under the level, a small edge 200 samples on", step(700, level-4, level+20), 0, false, false, true},
		{"flat over the level, an edge 200 samples before", step(300, 60, level+4), 0, false, false, true},
		{"20 samples off at the profile's index", step(520, 60, 200), 0, false, false, true},
		{"20 samples off, words of twice the samples", step(520, 60, 200), 4, false, false, false},
		{"flat, but the settings moved", step(0, 0, level-4), 0, false, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := edgeState(hal.NormalSweep, 0)
			if c.falling {
				s.Trigger.Configs[instrument.TrigEdge].Stages[0].Levels.Slope = hal.Falling
			}
			inst := instrument.New(s, nil)
			b := paintBoard{coarseBoard: coarseBoard{halfake.New(halfake.Config{})}, code: c.code, step: c.step}
			if c.moved {
				b.onRead = func() { inst.SetHoldoff(inst.State().Trigger.Active().HoldoffS + 1e-6) }
			}
			if c.want {
				_ = inst.Change(func(s *instrument.State) error { s.Sweep = hal.Auto; return nil }) // a false one shows only in AUTO
			}
			l := startLoop(b, inst)
			l.waitFor(t, 2)
			l.stop()
			st, last := inst.Snapshot(), inst.FalseTriggers()
			if got := st.FalseTriggers > 0; got != c.want || got != (len(last) > 0) {
				t.Fatalf("%d counted, %d kept; want any: %v", st.FalseTriggers, len(last), c.want)
			}
		})
	}
}

// The kept false triggers explain themselves: the settings, the record at the
// index and where the edge was. The last 16 stay.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-016
func TestFalseTriggerSaysWhatItWas(t *testing.T) {
	inst := instrument.New(edgeState(hal.Auto, 0), nil)
	l := startLoop(paintBoard{coarseBoard: coarseBoard{halfake.New(halfake.Config{})}, code: step(700, 124, 200)}, inst)
	l.waitFor(t, 20)
	l.stop()
	st, last := inst.Snapshot(), inst.FalseTriggers()
	if len(last) != 16 || last[15].Count != st.FalseTriggers || last[0].Count != st.FalseTriggers-15 {
		t.Fatalf("%d kept of %d: %+v", len(last), st.FalseTriggers, last)
	}
	e := last[15]
	if e.At.IsZero() || e.CaptureGen == 0 || e.Channel != 0 || !e.Rising || !e.Auto || e.TdivS != st.TdivS || e.LevelCode != 128 ||
		e.Index != 500 || e.AtCode != 124 || e.MinCode != 124 || e.MaxCode != 124 || !e.EdgeFound || math.Abs(e.EdgeS/e.SampleS-199) > 1e-6 {
		t.Errorf("%+v", e)
	}
}

// A plan names the trigger committed with it, whatever is wanted by then: a
// board that shows one channel at twice the rate while the trigger reads it
// alone would plan that for a trigger it is not about to program.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-300
func TestPlanNamesTheTriggerCommittedWithIt(t *testing.T) {
	inst := instrument.New(edgeState(hal.Auto, 0), nil)
	var planned []int
	b := paintBoard{coarseBoard: coarseBoard{halfake.New(halfake.Config{})}, code: step(498, 60, 200)}
	b.onSet = func() { inst.SetTrigSource(1) } // a controller's, between the commit's start and its plan
	b.onPlan = func(r hal.Request) {
		if r.Trigger == nil {
			return // a look ahead, not a commit
		}
		planned = append(planned, r.Trigger.Stages[0].Source.Index)
	}
	l := startLoop(b, inst)
	l.waitFor(t, 3)
	l.stop()
	if len(planned) < 2 || planned[0] != 0 || planned[len(planned)-1] != 1 {
		t.Errorf("plans named the triggers on %v, want C1's then C2's", planned)
	}
}

// An index near an end of the samples read is judged on the side that is
// there: an even climb through the level is a slow edge, a flat line or a step
// further on is not.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-016
func TestASlowEdgeAtTheEndOfTheSamples(t *testing.T) {
	const n, level = 10000, 128.0
	for _, at := range []int{300, n - 300} {
		for _, c := range []struct {
			name string
			v    func(d float64) float64 // the code d samples from the index
			want bool
		}{
			{"a slow climb", func(d float64) float64 { return level + d/1000 }, true},
			{"a slow climb the board fired early on", func(d float64) float64 { return level - 1 + d/1000 }, true},
			{"a slow fall", func(d float64) float64 { return level - d/1000 }, false},
			{"flat, a drop before it", func(d float64) float64 { return level - 1 - 60*bool01(math.Abs(d) > 1000) }, false},
			{"flat", func(float64) float64 { return level - 1 }, false},
			{"flat, a step 200 samples off", func(d float64) float64 { return level - 1 + 60*bool01(math.Abs(d) > 200) }, false},
			{"flat, a step 1000 samples off", func(d float64) float64 { return level - 1 + 60*bool01(math.Abs(d) > 1000) }, false},
			{"flat, a step 3000 samples off", func(d float64) float64 { return level - 1 + 60*bool01(math.Abs(d) > 3000) }, false},
		} {
			noise := rand.New(rand.NewPCG(1, uint64(at)))
			tr := sample.Trace{Valid: n, Precision: make([]uint16, n), PrecisionFrac: 8, Format: sample.CodeFormat{Bits: 8, Storage: sample.U8, Max: 255, Mid: 128}}
			for i := range tr.Precision {
				tr.Precision[i] = uint16((c.v(float64(i-at)) + noise.Float64() - .5) * 256)
			}
			if got := slowEdge(&tr, at, n, level, true); got != c.want {
				t.Errorf("index %d of %d, %s: %v", at, n, c.name, got)
			}
		}
	}
}

func bool01(v bool) float64 {
	if v {
		return 1
	}
	return 0
}
