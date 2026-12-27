// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"math"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
)

// A mask is a shape in volts and time: its codes read at the scale it was
// taken with (Mask.Taken), and a capture of another V/div, position or probe
// factor is compared with the mask read on that capture's codes.

// MaskTaken is how trace t's codes on the 8-bit view are scaled, for a mask
// made of them: its format, scale and probe factor, without its words.
// TRLC-LINKS: REQ-DSO-014, REQ-DSO-015
func MaskTaken(t *sample.Trace) sample.Trace {
	u, s := t.Format.Unit8(), t.Scale
	return sample.Trace{
		Ch: t.Ch, Format: sample.Format8, CodesPerDiv: t.CodesPerDiv8(), Probe: t.Probe,
		Scale: sample.Scale{Zero: sample.Mid8 + (s.Zero-float64(t.Format.Mid))/u, PerCode: s.PerCode * u, OffsetV: s.OffsetV},
	}
}

// railReach is how far from its rail a trace past the range may stand.
const railReach = 2

// On is mask m on the codes of trace t: m itself where both are scaled alike or
// one states no scale. A bound at the end of the codes tests nothing and stays.
// A trace past its range stands at the converter's rails, which lie inside the
// codes (measure.RailsOf): a bound out there allows what stands at them, and
// cut says that some bounds test only up to there. ladder is the channel's V/div steps behind probe (nil: none known).
// TRLC-LINKS: REQ-DSO-014, REQ-DSO-015
func (m *Mask) On(t *sample.Trace, ladder []hal.Step, probe float64) (on *Mask, cut bool) {
	own := MaskTaken(t)
	o, v, ok := hal.TakenScale(&own, own.CodesPerDiv, ladder, hal.ProbeFactor(probe))
	mo, mv, mok := hal.TakenScale(&m.Taken, m.Taken.CodesPerDiv, ladder, hal.ProbeFactor(probe))
	if !ok || !mok || !(v > 0) || math.Abs(mv-v) <= .005*v && math.Abs(mo-o) <= .5*v {
		return m, false
	}
	bot, top := measure.RailsOf(t.Format)
	low, high := float64(bot+railReach), float64(top-railReach)
	var lo, hi [256]uint8 // rounded outwards: the volts allowed are not made fewer
	var past [2][256]bool
	at := func(code int) float64 { return sample.Mid8 + ((float64(code)-sample.Mid8)*mv-mo+o)/v }
	const eps = 1e-6
	for c := range 256 {
		l, h := math.Floor(at(c)+eps), math.Ceil(at(c)-eps)
		lo[c], hi[c] = uint8(min(max(l, 0), high)), uint8(min(max(h, low), 255))
		past[0][c], past[1][c] = l < low || l > high, h < low || h > high
	}
	lo[0], hi[255], past[0][0], past[1][255] = 0, 255, false, false
	k := *m
	k.Taken, k.Lo, k.Hi = own, make([]uint8, len(m.Lo)), make([]uint8, len(m.Hi))
	for j, c := range m.Lo {
		k.Lo[j] = lo[c]
		cut = cut || past[0][c]
	}
	for j, c := range m.Hi {
		k.Hi[j] = hi[c]
		cut = cut || past[1][c]
	}
	return &k, cut
}

// maskOn keeps the mask as read last on a capture's codes.
type maskOn struct {
	of, on *Mask
	taken  sample.Scale
	probes [2]float64
	cut    bool
}

// MaskFrontEnd tells a channel's V/div steps and its setting (hal.FrontEnd).
type MaskFrontEnd interface {
	Ladder(ch int) []hal.Step
	Get(ch int) hal.Channel
}

// SetFrontEnd gives the test the front end: a step that is a display zoom runs
// a coarser range, which only the ladder tells.
// TRLC-LINKS: REQ-DSO-014
func (x *FrameMask) SetFrontEnd(fe MaskFrontEnd) {
	x.mu.Lock()
	x.fe = fe
	x.mu.Unlock()
}

// onTrace is the mask m on trace t's codes. x.mu is held.
// TRLC-LINKS: REQ-DSO-014
func (x *FrameMask) onTrace(m *Mask, t *sample.Trace) *Mask {
	var ladder []hal.Step
	probe := t.Probe
	if x.fe != nil {
		probe = x.fe.Get(m.Ch).Probe
	}
	if k := &x.on; k.on == nil || k.of != m || k.taken != t.Scale || k.probes != [2]float64{t.Probe, probe} {
		if x.fe != nil {
			ladder = x.fe.Ladder(m.Ch)
		}
		x.on = maskOn{of: m, taken: t.Scale, probes: [2]float64{t.Probe, probe}}
		x.on.on, x.on.cut = m.On(t, ladder, probe)
	}
	x.cut = x.on.cut
	return x.on.on
}

// zoomNow is channel ch's display zoom: that of the step it is set to; 0 where
// no front end tells. x.mu is held.
// TRLC-LINKS: REQ-DSO-014
func (x *FrameMask) zoomNow(ch int) float64 {
	if x.fe == nil {
		return 0
	}
	c := x.fe.Get(ch)
	for _, s := range x.fe.Ladder(ch) { // at the probe's tip, as the setting
		if c.VoltsDiv > 0 && math.Abs(s.VoltsDiv/c.VoltsDiv-1) < 1e-3 {
			return max(s.Zoom, 1)
		}
	}
	return 1
}
