// ENGMODEL-OWNER-UNIT: FU-DSO-SETTINGS

package settings

import "github.com/labeth/open-dso-core/instrument"

// Format is the number of what a saved setup's fields mean, written with every
// setup beside its schema version. A setup without one was saved by a 1.x, whose
// loader takes no schema version but its own: Version stays, so that one can
// still read the file if the user goes back to it.
const Format = 2

// document is a setup as its file has it.
type document struct {
	Format int `json:"format"`
	Settings
}

// The decoders of 1.x that read a line resting high whatever Decode.Inverted
// said, by their numbers in the file.
const (
	oldProtoCAN     = 7
	oldProtoFlexRay = 11
)

// from1x is setup s of a 1.x in the meaning its fields have now, so that the
// scope does with it what it did there:
//
//   - The trigger's place was saved without PosSet, 0 being none saved.
//   - On a channel drawn upside down the trigger's slope, polarity and levels
//     were the signal's own; they are now what the screen shows. The level as a
//     word of a board's comparator is on the input then as now.
//   - Decode.Inverted, left over from another bus, was not read for CAN and
//     FlexRay.
//   - An enhanced resolution of one sample filtered nothing: the default.
//
// A setup with PosSet or a Scope was saved by a build between that 1.x and
// Format's first, and means what one means now.
// TRLC-LINKS: REQ-DSO-089
func from1x(s Settings) Settings {
	t := &s.Trigger
	if t.PosSet || s.Scope != "" {
		return s
	}
	t.PosSet = t.PosFrac > 0 && t.PosFrac <= 1
	if s.Display.upsideDown(t.Source) {
		t.turn()
	}
	if d := &s.Decode; d.Proto == oldProtoCAN || d.Proto == oldProtoFlexRay {
		d.Inverted = false
	}
	if s.Acq.EresLen == 1 {
		s.Acq.EresLen = instrument.DefaultEresLen
	}
	return s
}

// upsideDown reports whether the setup draws channel ch upside down.
// TRLC-LINKS: REQ-DSO-089
func (d *Display) upsideDown(ch int) bool {
	switch {
	case !d.Set || ch < 0 || ch >= MaxChannels:
		return false
	case ch < len(d.Invert):
		return d.Invert[ch]
	}
	return d.InvertMore[ch-len(d.Invert)]
}

// turn turns the trigger upside down, with its channel (instrument.Model
// SetMirrored turns the scope's own so). A pattern's slope is it coming true or
// ending, whatever the channels.
// TRLC-LINKS: REQ-DSO-089
func (t *Trigger) turn() {
	if t.Type != int(instrument.TrigPattern) {
		t.Rising = !t.Rising
	}
	t.LevelV = 0 - t.LevelV // no negative zero
	if q := &t.Qualifiers; *q != (instrument.TrigQual{}) {
		q.PulseLvl = 1 - q.PulseLvl
		q.SlopeLo, q.SlopeHi = 1-q.SlopeHi, 1-q.SlopeLo
		q.VideoNeg = !q.VideoNeg
	}
}
