// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT

package instrument

import (
	"slices"

	"github.com/labeth/open-dso-core/hal"
)

// ChooseTrigType makes t the running type, with what it cannot run without
// where its settings, a scope's own defaults or as they were left, have none:
// a pattern in which no channel counts gets the channel the trigger watched,
// high; a qualifier that is the edge's own channel gets another. A board
// refuses such settings when it commits them, and the choice would be undone a
// moment after it was made. All other settings of the type stay.
// TRLC-LINKS: REQ-DSO-011
func (s *State) ChooseTrigType(t TrigType) {
	was := s.Trigger.Source()
	s.Trigger.Type = t
	st := s.Trigger.Configs[t].Stages
	if len(st) == 0 || was.Kind != hal.Analog || was.Index >= len(s.Channels) {
		return
	}
	switch t { //nolint:exhaustive // default: they run as they are
	case TrigPattern, TrigDelay:
		p := st[0].Pattern
		if p == nil || slices.ContainsFunc(p.Terms, func(x hal.PatternTerm) bool { return x.State != hal.DontCare }) {
			return
		}
		if i := slices.IndexFunc(p.Terms, func(x hal.PatternTerm) bool { return x.Source == was }); i >= 0 {
			p.Terms[i].State = hal.High
		} else {
			p.Terms = append(p.Terms, hal.PatternTerm{Source: was, State: hal.High})
		}
	case TrigQualified:
		x := &st[len(st)-1]
		if x.Gate == nil || x.Gate.Source != x.Source || len(s.Channels) < 2 {
			return
		}
		if was != x.Source {
			x.Gate.Source = was
		} else {
			x.Gate.Source.Index = (was.Index + 1) % len(s.Channels)
		}
	}
}
