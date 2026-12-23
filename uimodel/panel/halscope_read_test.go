// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
)

// Every picture reads the whole state: on a HAL scope of four channels, with
// any trigger type, that allocates nothing.
// TRLC-LINKS: REQ-DSO-416
func TestHALScopeReadAllocatesNothing(t *testing.T) {
	c, m, _ := halRig(t, 4)
	for tt := range instrument.NumTrigTypes {
		if err := m.SetTrigTypeOf(tt); err != nil {
			t.Fatal(err)
		}
		if n := LeastAllocs(c.ReadState); n != 0 {
			t.Errorf("%s: reading the state allocates %g times", tt, n)
		}
	}
}

// What is looked up once for a state is never an older state's: whatever is
// changed, by a controller or by the owner that snapped a value, the level and
// the analog ranges are those a fresh look gives.
// TRLC-LINKS: REQ-DSO-098, REQ-DSO-015
func TestHALScopeLooksUpWhatIsSet(t *testing.T) {
	_, m, b := halRig(t, 4)
	s := NewHALScope(m, b, "t")
	r := rand.New(rand.NewPCG(3, 10))
	for i := range 600 {
		ch := r.IntN(4)
		switch r.IntN(7) {
		case 0:
			m.SetTrigLevel(float64(r.IntN(40)-20) / 8)
		case 1:
			_ = m.SetTrigTypeOf(instrument.TrigType(r.IntN(int(instrument.NumTrigTypes))))
		case 2:
			m.SetTrigSource(ch)
		case 3: // the owner takes back what the board snapped: no new generation
			st, gen := m.Wanted()
			_ = st.Trigger.SetLevel(st.Trigger.LevelV()+1e-3, 4)
			m.Applied(st, gen)
		case 4:
			_ = m.Change(func(st *instrument.State) error {
				l := s.b.FrontEnd().Ladder(ch)
				st.Channels[ch].VoltsDiv = l[r.IntN(len(l))].VoltsDiv
				return nil
			})
		case 5:
			halAnalog{s}.PickProbe(ch, []float64{1, 10, 100}[r.IntN(3)])
		case 6:
			_, _ = s.b.FrontEnd().Set(ch, hal.Channel{On: true, VoltsDiv: 1, Probe: []float64{1, 10}[r.IntN(2)], Impedance: 1e6})
		}
		if got, want := s.level(), m.State().Trigger.LevelV(); got != want {
			t.Fatalf("change %d: level %g, set %g", i, got, want)
		}
		fresh := NewHALScope(m, b, "t")
		for ch := range 4 {
			if got, want := (halAnalog{s}).RangeV(ch), (halAnalog{fresh}).RangeV(ch); got != want || math.IsNaN(got) {
				t.Fatalf("change %d: CH%d range %g, want %g", i, ch+1, got, want)
			}
		}
	}
}
