// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
)

// A record's codes read in volts at the scale, the offset and the probe factor
// it was taken with, whatever was set since: every reader of codes goes through
// codeScale (tipVolts as the channel is coupled), and every place on the screen
// through placed and drawnOffset.

// codeScale is how frame f's codes of channel ch read at the probe tip: volts =
// (code - 128)*vpc - off. A frame that states no scale reads at the settings of
// now.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-216, REQ-DSO-217
func codeScale(f *sample.Frame, s *sv, ch int) (vpc, off float64) {
	ch = s.chOf(ch)
	vpc, off = voltsPerCodeAt(s, ch, frameCodesPerDiv(f, s, ch)), s.offV[ch]*s.probe[ch]
	if !s.fe || s.ctl == nil {
		return vpc, off
	}
	return s.ctl.takenScale(f, ch, s.probe[ch], vpc, off)
}

// takenScale is channel ch's scale and offset at the tip of frame f, where vpc
// and off are those of the settings of now, behind probe.
// TRLC-LINKS: REQ-DSO-015
func (c *Controller) takenScale(f *sample.Frame, ch int, probe, vpc, off float64) (ownVpc, ownOff float64) {
	if f == nil || ch >= len(f.Traces) || c.fe == nil {
		return vpc, off
	}
	t := &f.Traces[ch]
	o, v := hal.ScaleOf(t, codesPerDiv8(t), nil, probe, off, vpc)
	if o != off || v != vpc { // of another setting, or of a step drawn zoomed: the ladder tells
		o, v = hal.ScaleOf(t, codesPerDiv8(t), c.fe.Ladder(ch), probe, off, vpc)
	}
	return v, o
}

// placed is where frame f's codes of channel ch are drawn on the divisions of
// now, before the invert: divisions = (code - 128)*z + shift.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-403
func placed(f *sample.Frame, s *sv, ch int) (z, shift float64) {
	ch = s.chOf(ch)
	cpd := frameCodesPerDiv(f, s, ch)
	z = float64(max(s.vert[ch].zoom, 1)) / cpd
	live, now := voltsPerCodeAt(s, ch, cpd), s.offV[ch]*s.probe[ch]
	vpc, off := codeScale(f, s, ch)
	if vpc == live && off == now || !(live > 0) {
		return z, 0
	}
	if s.cpl[ch] == dsp.CoupleDC {
		shift = (now - off) * z / live
	}
	return z * vpc / live, shift
}

// tipScale is how a channel's codes read in volts at the probe tip as it is
// coupled: a value, not a function, for the drawing path allocates nothing.
type tipScale struct {
	vpc, off float64
	shift    int
}

// volts is what code reads.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-217, REQ-DSO-403
func (t tipScale) volts(code uint8) float64 {
	if t.vpc == 0 { // grounded: 0, never a -0
		return 0
	}
	return (float64(min(max(int(code)+t.shift, 0), 255))-sample.Mid8)*t.vpc - t.off
}

// tipVolts is how the codes of sig, channel ch's record in frame f, read in
// volts at the probe tip as the channel is coupled: AC about the record's mean
// and GND 0 V, both whatever the position. The invert is the caller's.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-217, REQ-DSO-403
func tipVolts(sig []uint8, f *sample.Frame, s *sv, ch int) tipScale {
	vpc, off := codeScale(f, s, ch)
	switch cpl := s.cpl[ch]; {
	case cpl == dsp.CoupleGND:
		return tipScale{}
	case cpl == dsp.CoupleAC:
		return tipScale{vpc: vpc, shift: dsp.DCShift(sig)}
	case !s.fe:
		off = 0
	}
	return tipScale{vpc: vpc, off: off}
}

// drawnOffset is how far above the centre channel ch's zero is drawn, in volts
// at the tip, before the invert: a coupled trace lies about the centre whatever
// the position.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-217
func drawnOffset(s *sv, ch int) float64 {
	ch = s.chOf(ch)
	if s.cpl[ch] != dsp.CoupleDC {
		return 0
	}
	return s.offV[ch] * s.probe[ch]
}
