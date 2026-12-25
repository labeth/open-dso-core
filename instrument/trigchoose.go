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

// CarryTrigger takes the trigger's source, slope, level and holdoff over from type from
// into the running one (Model.OnTrigType): the signal the user triggers on is
// the same when another type of trigger is chosen for it, and a level of 0 V
// from a type never set up would lose it. A type without one of them keeps its
// own; one with two levels never set gets them about the level. A pulse trigger
// keeps its width and condition; a share of the swing is no level to take over,
// and a slope or video trigger measured at such shares stays there. A level
// that was never set stays unset; one other than 0 V was, by the scope's
// defaults or by who sets it on the board's grid.
// TRLC-LINKS: REQ-DSO-011
func CarryTrigger(s *State, from TrigType) {
	before := s.Trigger
	before.Type = from
	src, slope, level := before.Source(), before.Slope(), before.LevelV()
	n := len(s.Channels)
	_ = s.Trigger.SetSource(src, n)
	_ = s.Trigger.SetSlope(slope, n)
	c, def := s.Trigger.Running(), DefaultTrigConfig(s.Trigger.Type, n)
	c.HoldoffS = before.Running().HoldoffS
	if !s.LevelSet && level == 0 || !before.levelKnown(from) || len(c.Stages) == 0 || len(def.Stages) == 0 {
		return
	}
	if c.Placed && s.Trigger.Type != TrigPulse { // at its shares of the swing, wherever it stands: a video's sync slice
		return
	}
	d := def.Stages[len(def.Stages)-1].Levels
	if !(d.High > d.Low) {
		_ = s.Trigger.SetPanelLevel(level, n)
		return
	}
	if l := &c.Stages[len(c.Stages)-1].Levels; l.High == d.High && l.Low == d.Low {
		l.High, l.Low = l.High+level, l.Low+level
	}
}
