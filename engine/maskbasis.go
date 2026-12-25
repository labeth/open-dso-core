// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"reflect"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
)

// MaskBasis is what a frame was captured with beyond its scale and its
// timebase: a mask compares with frames of the event and the coupling it was
// first compared with. The event is what the running trigger fires on - the
// armed serial trigger's bus and match, else the trigger type's stages with
// their sources, slopes and conditions, and the armed zones - and no setting
// the running trigger does not use. Its levels are left out: a level nudged
// moves the same event by less than the mask's tolerance or fails it.
type MaskBasis struct {
	Type     instrument.TrigType
	Stages   []hal.TrigStage
	Qual     instrument.TrigQual // a placed pulse, slope or video trigger's own conditions
	Serial   *SerialParams       // the armed serial trigger, which runs in place of the type
	Zones    []instrument.Zone   // the armed zone trigger's
	Coupling hal.Coupling        // the tested channel's
}

// Equal reports the same basis.
// TRLC-LINKS: REQ-DSO-014
func (b MaskBasis) Equal(o MaskBasis) bool { return reflect.DeepEqual(b, o) }

// maskBasisOf is state s's basis for a mask on channel ch.
// TRLC-LINKS: REQ-DSO-014
func maskBasisOf(s instrument.State, ch int) MaskBasis {
	b := MaskBasis{}
	s = s.Unmirrored()
	if ch >= 0 && ch < len(s.Channels) {
		b.Coupling = s.Channels[ch].Coupling
	}
	if s.SerialMode != 0 && s.Serial.Proto > 0 {
		p := s.Serial
		// how the board reads the bus is no part of the event: a clock rate
		// measured again names the same one
		p.SPIClockHz, p.I2CClockHz, p.Fine, p.SPIDelayNs = 0, 0, false, 0
		p.Threshold, p.HaveThr, p.ThresholdB, p.HaveThrB = 0, false, 0, false
		p.Bytes, p.Pattern = append([]int{}, p.Bytes...), append([]PatternElem{}, p.Pattern...)
		b.Serial = &p
		return b
	}
	if s.ZoneMode == instrument.ZoneTrigger {
		b.Zones = append([]instrument.Zone{}, s.Zones...)
		for i := range b.Zones { // volts at the input: another probe factor leaves the same zone
			if z := &b.Zones[i]; z.Ch >= 0 && z.Ch < len(s.Channels) {
				p := hal.ProbeFactor(s.Channels[z.Ch].Probe)
				z.VLo, z.VHi = float64(float32(z.VLo/p)), float64(float32(z.VHi/p))
			}
		}
	}
	b.Type = s.Trigger.Type
	placed := s.Trigger.Active().Placed
	for _, st := range s.Trigger.Clone().Spec(s.Sweep).Stages {
		st.Levels = hal.Levels{Slope: st.Levels.Slope}
		if st.Gate != nil {
			st.Gate.Level = 0
		}
		if st.Pattern != nil {
			for i := range st.Pattern.Terms {
				st.Pattern.Terms[i].Level = 0
			}
		}
		if st.Node == hal.NodeVideo {
			st.Levels.Slope = 0 // kept there for the next type (Model.OnTrigSlope)
		}
		if placed {
			st.Qual, st.Video = nil, nil // the settings of State.Qual run instead
		}
		b.Stages = append(b.Stages, st)
	}
	if placed {
		q := s.Qual
		switch s.Trigger.Type { //nolint:exhaustive // the other types are never placed
		case instrument.TrigPulse:
			b.Qual = instrument.TrigQual{PulseMinNs: q.PulseMinNs, PulseMaxNs: q.PulseMaxNs, PulseCond: q.PulseCond}
		case instrument.TrigSlope:
			b.Qual = instrument.TrigQual{SlopeMinNs: q.SlopeMinNs, SlopeMaxNs: q.SlopeMaxNs, SlopeCond: q.SlopeCond}
		case instrument.TrigVideo:
			b.Qual = instrument.TrigQual{VideoStd: q.VideoStd, VideoLine: q.VideoLine, VideoNeg: q.VideoNeg}
		}
	}
	return b
}

// maskBasis is the committed state's basis for the installed mask, worked
// out once a commit.
// TRLC-LINKS: REQ-DSO-014
func (c *HALCycle) maskBasis() MaskBasis {
	ch := c.cfg.Mask.Channel()
	if k := &c.basis; !k.have || k.gen != c.gen || k.ch != ch {
		k.have, k.gen, k.ch, k.b = true, c.gen, ch, maskBasisOf(c.cur, ch)
	}
	return c.basis.b
}

// basisMemo is maskBasis of generation gen and channel ch.
type basisMemo struct {
	have bool
	gen  uint64
	ch   int
	b    MaskBasis
}
