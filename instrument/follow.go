// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT

package instrument

import "github.com/labeth/open-dso-core/hal"

// followShownChannel moves the trigger to a channel still shown when the
// change from prev to s switches its source channel off: a trigger on a
// channel nobody looks at fires on a signal off the screen, and a board's
// one-channel mode needs the trigger on the one channel shown. Only a
// trigger that watches one analog channel moves (edge, pulse, slope,
// video, window, interval, dropout, runt); a protocol, pattern or two-input
// trigger, the serial trigger, and a source switched off some other way
// (it was off already, or every channel is off) stay as they are. The
// level, slope and the rest of the type's settings stay; it reports
// whether the trigger moved.
// TRLC-LINKS: REQ-DSO-300
func followShownChannel(prev State, s *State) bool {
	if s.SerialMode != 0 {
		return false
	}
	switch s.Trigger.running() { //nolint:exhaustive // the rest keep their source
	case TrigEdge, TrigPulse, TrigSlope, TrigVideo, TrigWindow, TrigInterval, TrigDropout, TrigRunt:
	default:
		return false
	}
	src := s.Trigger.Source()
	n := len(s.Channels)
	if src.Kind != hal.Analog || src.Index < 0 || src.Index >= n || src.Index >= len(prev.Channels) ||
		s.Channels[src.Index].On || !prev.Channels[src.Index].On {
		return false
	}
	for i, c := range s.Channels {
		if c.On {
			return s.Trigger.SetSource(hal.Source{Kind: hal.Analog, Index: i}, n) == nil
		}
	}
	return false
}
