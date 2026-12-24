// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT

package instrument

import (
	"slices"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/prototrig"
)

// followShownChannel keeps the trigger and the channels on in step in the
// change from prev to s: only a bus trigger of two lines samples a channel
// that is off (State.Sampled), so no other trigger stays on one.
//
// A channel switched off: a trigger that watches one analog channel (edge,
// pulse, slope, video, window, interval, dropout, runt) moves from it to the
// first channel still on, its level, slope and the rest kept; a serial
// trigger of one line on it is turned off, and the trigger type under it
// runs, on a channel that is on; zones on it are no longer tested. A pattern,
// two-input or protocol trigger type keeps its sources, and with every
// channel off so does each.
//
// A trigger of one line put on a channel that is off switches it on.
// TRLC-LINKS: REQ-DSO-300
func followShownChannel(prev State, s *State) {
	wentOff := func(ch int) bool {
		return ch >= 0 && ch < len(s.Channels) && ch < len(prev.Channels) && !s.Channels[ch].On && prev.Channels[ch].On
	}
	first := slices.IndexFunc(s.Channels, func(c hal.Channel) bool { return c.On })
	if first >= 0 && s.ZoneMode != ZoneOff && slices.ContainsFunc(s.Zones, func(z Zone) bool { return wentOff(z.Ch) }) {
		s.ZoneMode = ZoneOff
	}
	if line, one := s.serialLine(); one && !s.Channels[line].On {
		was, had := prev.serialLine()
		switch {
		case !had || was != line:
			s.Channels[line].On = true
		case first >= 0:
			s.SerialMode = 0
		}
	}
	src, one := s.oneSource()
	if !one || s.Channels[src].On {
		return
	}
	was, had := prev.oneSource()
	switch {
	case prev.SerialMode == 0 && (!had || was != src):
		s.Channels[src].On = true
	case first >= 0:
		_ = s.Trigger.SetSource(hal.Source{Kind: hal.Analog, Index: first}, len(s.Channels)) // these types take any analog source
	}
}

// serialLine is the channel of the armed serial trigger's one line; one is
// false with none armed, or a bus of two lines.
// TRLC-LINKS: REQ-DSO-300, REQ-DSO-013
func (s State) serialLine() (ch int, one bool) {
	ch = s.Serial.ChA
	return ch, s.SerialMode != 0 && s.Serial.Proto > 0 && !prototrig.TwoLine(s.Serial.Proto) && ch >= 0 && ch < len(s.Channels)
}

// oneSource is the analog channel the running trigger type watches alone;
// one is false for a type of more inputs, an external source, and while the
// serial trigger decides.
// TRLC-LINKS: REQ-DSO-300
func (s State) oneSource() (ch int, one bool) {
	switch s.Trigger.running() { //nolint:exhaustive // the rest watch more than one input, or a bus
	case TrigEdge, TrigPulse, TrigSlope, TrigVideo, TrigWindow, TrigInterval, TrigDropout, TrigRunt:
	default:
		return 0, false
	}
	src := s.Trigger.Source()
	return src.Index, s.SerialMode == 0 && src.Kind == hal.Analog && src.Index >= 0 && src.Index < len(s.Channels)
}
