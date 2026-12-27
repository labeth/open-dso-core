// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT

package instrument

import (
	"testing"

	"github.com/labeth/open-dso-core/hal"
)

// Inverting a channel leaves the values of the pulse, slope and video triggers
// alone while another channel is triggered on; they go with their own.
// TRLC-LINKS: REQ-DSO-011
func TestInvertTurnsTheTriggeredChannelsValuesOnly(t *testing.T) {
	for _, src := range []int{0, 1} {
		m := New(State{Channels: make([]hal.Channel, 2), Qual: TrigQual{PulseLvl: .25, SlopeLo: .25, SlopeHi: .5, VideoNeg: true}}, nil)
		m.SetTrigSource(src)
		was := m.State().Qual
		m.SetMirrored(0, true, true)
		m.OnTrigType(CarryTrigger)
		if err := m.SetTrigTypeOf(TrigVideo); err != nil {
			t.Fatal(err)
		}
		want := was
		if src == 0 {
			want.PulseLvl, want.SlopeLo, want.SlopeHi, want.VideoNeg = .75, .5, .75, false
		}
		s := m.State()
		if s.Qual != want || s.Trigger.Source().Index != src {
			t.Errorf("triggered on C%d, C1 inverted: %+v, want %+v", src+1, s.Qual, want)
		}
		if b := s.Unmirrored().Qual; b != was { // the board gets what it had
			t.Errorf("triggered on C%d: the board gets %+v, had %+v", src+1, b, was)
		}
	}
}

// The slope trigger's levels are ordered, also with the upper one asked for as 0.
// TRLC-LINKS: REQ-DSO-011
func TestSlopeLevelsAreOrdered(t *testing.T) {
	m := New(State{Channels: make([]hal.Channel, 2)}, nil)
	m.SetSlopeParams(.8, 0, 100, 0, 0)
	if q := m.State().Qual; q.SlopeLo != MinLevelFrac || q.SlopeHi != .8 || q.SlopeMinNs != 100 || q.SlopeMaxNs != 0 {
		t.Errorf("levels %g and %g, times %g and %g", q.SlopeLo, q.SlopeHi, q.SlopeMinNs, q.SlopeMaxNs)
	}
}
