// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT

package instrument

import (
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/prototrig"
)

// Mirror is the channels a scope draws upside down over records as sampled (a
// display invert; a board that inverts has it in hal.Channel.Invert). The
// trigger of the state is in what the screen shows, its levels and its slope;
// the board gets it turned back (Unmirrored).
type Mirror [4]bool

// On reports whether channel ch is drawn upside down.
// TRLC-LINKS: REQ-DSO-011
func (m Mirror) On(ch int) bool { return ch >= 0 && ch < len(m) && m[ch] }

// of reports whether src is a channel drawn upside down.
// TRLC-LINKS: REQ-DSO-011
func (m Mirror) of(src hal.Source) bool { return src.Kind == hal.Analog && m.On(src.Index) }

// Shown is volts v of channel ch as the screen shows them, and back.
// TRLC-LINKS: REQ-DSO-011
func (m Mirror) Shown(ch int, v float64) float64 {
	if m.On(ch) {
		return 0 - v // no negative zero
	}
	return v
}

// Unmirrored is s with its trigger in the volts and the direction of the
// record, whatever channels are drawn upside down.
// TRLC-LINKS: REQ-DSO-011
func (s State) Unmirrored() State {
	if s.Mirrored == (Mirror{}) {
		return s
	}
	s = s.Clone()
	s.turnTrigger(s.Mirrored)
	s.Mirrored = Mirror{}
	return s
}

// SetMirrored draws channel ch upside down, or the right way up. byHand is the
// user's own invert: the trigger goes with the trace, so it fires where it did.
// Otherwise (a setup brought back) the trigger's settings stay as they are.
// TRLC-LINKS: REQ-DSO-011
func (m *Model) SetMirrored(ch int, on, byHand bool) {
	if ch < 0 || ch >= len(Mirror{}) {
		return
	}
	m.set(func(s *State) {
		if s.Mirrored[ch] == on {
			return
		}
		s.Mirrored[ch] = on
		if byHand {
			var only Mirror
			only[ch] = true
			s.turnTrigger(only)
		}
	})
}

// turnTrigger turns what every trigger type has on the channels of m upside
// down; twice is as it was. A bus's bits, and zones, which are volts of the
// record, stay.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-013
func (s *State) turnTrigger(m Mirror) {
	// The pulse, slope and video values are one set, of the channel the running
	// type watches: a type chosen later takes that channel over.
	if st := s.Trigger.Configs[s.Trigger.Type].Stages; len(st) > 0 && m.of(st[0].Source) {
		q := &s.Qual
		q.PulseLvl = 1 - q.PulseLvl
		q.SlopeLo, q.SlopeHi = 1-q.SlopeHi, 1-q.SlopeLo
		q.VideoNeg = !q.VideoNeg
	}
	for t := range s.Trigger.Configs {
		for i := range s.Trigger.Configs[t].Stages {
			m.turnStage(&s.Trigger.Configs[t].Stages[i])
		}
	}
}

// turnStage turns stage g's settings on the channels of m upside down.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-013
func (m Mirror) turnStage(g *hal.TrigStage) {
	if g.Node != hal.NodePattern && m.of(g.Source) { // a pattern's slope is it coming true or ending
		l := &g.Levels
		switch g.Node { //nolint:exhaustive // the others have one level
		case hal.NodeWindow, hal.NodeRunt, hal.NodeSlope:
			l.Low, l.High = 0-l.High, 0-l.Low
		default:
			l.Low, l.High = 0-l.Low, 0-l.High
		}
		switch l.Slope {
		case hal.Rising:
			l.Slope = hal.Falling
		case hal.Falling:
			l.Slope = hal.Rising
		case hal.Either:
		}
		if g.Video != nil {
			g.Video.Positive = !g.Video.Positive
		}
	}
	if g.Gate != nil && m.of(g.Gate.Source) {
		g.Gate.Level, g.Gate.High = 0-g.Gate.Level, !g.Gate.High
	}
	if g.Pattern != nil {
		for i := range g.Pattern.Terms {
			if t := &g.Pattern.Terms[i]; m.of(t.Source) {
				t.Level = 0 - t.Level
				switch t.State {
				case hal.High:
					t.State = hal.Low
				case hal.Low:
					t.State = hal.High
				case hal.DontCare:
				}
			}
		}
	}
	g.Proto = m.turnLines(g.Proto)
}

// turnLines is p with the levels of its lines on the channels of m turned.
// TRLC-LINKS: REQ-DSO-013
func (m Mirror) turnLines(p hal.ProtoTrigger) hal.ProtoTrigger {
	turn := func(lines ...*prototrig.Line) {
		for _, l := range lines {
			if m.of(l.Source) {
				l.Level = 0 - l.Level
			}
		}
	}
	switch c := p.(type) {
	case prototrig.I2C:
		turn(&c.SCL, &c.SDA)
		return c
	case prototrig.SPI:
		turn(&c.Clock, &c.Data, &c.Select)
		return c
	case prototrig.UART:
		turn(&c.Line)
		return c
	case prototrig.CAN:
		turn(&c.Line)
		return c
	case prototrig.LIN:
		turn(&c.Line)
		return c
	}
	return p
}
