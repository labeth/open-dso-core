// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
)

// A record is drawn and measured at the scale, the offset and the probe factor
// it was taken with, on the divisions of now: a V/div turned while stopped
// moves the picture, not its volts.

// ownScale is a record's scale where it is not the settings' of now: volts at
// the probe tip = (code - 128)*vpc - off.
type ownScale struct {
	vpc, off float64
	set      bool
}

// lens is how a channel's shown codes lie on the plot: z times about the
// centre, up codes higher.
type lens struct{ z, up float64 }

// taken is hud with the scale each channel of f was taken with, where it is
// not the one of now. Render does this once; whoever reads f's codes takes them
// through scale and lens.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-021
func (hud HUD) taken(f *sample.Frame) HUD {
	for ch := range min(hud.numChans(), MaxChans) {
		hud.Ch[ch].own = ownScale{}
		if f != nil && ch < len(f.Traces) {
			hud.Ch[ch] = hud.takenAs(ch, &f.Traces[ch], codesPerDiv(f))
		}
	}
	return hud
}

// takenAs is channel ch with the scale trace t was taken with, where it is not
// the one of now.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-021
func (hud *HUD) takenAs(ch int, t *sample.Trace, cpd float64) Channel {
	c := hud.Ch[ch]
	if c.own = (ownScale{}); !(c.VdivV > 0) {
		return c
	}
	vpc, off := c.scale(cpd)
	o, v := hal.ScaleOf(t, cpd, nil, hal.ProbeFactor(c.Probe), off, vpc)
	if o != off || v != vpc {
		c.own = ownScale{vpc: v, off: o, set: true}
	}
	return c
}

// shown is where the converter's code v is drawn: on the channel's trace, with
// its zoomed step, its invert and the scale its record was taken with. What is
// drawn over a trace in its codes (a zone, a mask, the super-res review) goes
// through it.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-021
func (c *Channel) shown(cpd, v float64) float64 {
	if c.Inv {
		v = 255 - v
	}
	return c.lens(cpd).of(v)
}

// scale is how the channel's codes read at the probe tip.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-021
func (c *Channel) scale(cpd float64) (vpc, off float64) {
	if c.own.set {
		return c.own.vpc, c.own.off
	}
	return c.VdivV * float64(max(c.Zoom, 1)) / cpd * hal.ProbeFactor(c.Probe), c.OffV * hal.ProbeFactor(c.Probe)
}

// VoltsPerCode is how many volts at the probe tip a code of channel ch is on the
// 8-bit view of f; 0 when the channel has no V/div.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-021
func (hud *HUD) VoltsPerCode(f *sample.Frame, ch int) float64 {
	if f == nil || ch < 0 || ch >= min(hud.numChans(), len(f.Traces)) {
		return 0
	}
	cpd := codesPerDiv(f)
	c := hud.takenAs(ch, &f.Traces[ch], cpd)
	vpc, _ := c.scale(cpd)
	return max(vpc, 0)
}

// lens is where the channel's codes, coupled and inverted as shown, are drawn.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-021
func (c *Channel) lens(cpd float64) lens {
	div := c.VdivV * hal.ProbeFactor(c.Probe)
	if !c.own.set || !(div > 0) {
		return lens{z: float64(max(c.Zoom, 1))}
	}
	l := lens{z: c.own.vpc * cpd / div}
	if c.Cpl == dsp.CoupleDC {
		l.up = (c.OffV*hal.ProbeFactor(c.Probe) - c.own.off) * cpd / div
	}
	if c.Inv { // inverted codes are mirrored about 127.5 (255 - code), not the centre
		l.up = l.z - float64(max(c.Zoom, 1)) - l.up
	}
	return l
}

// small is where the channel's codes, coupled but not yet inverted, lie on the
// pictures that show the converter's whole range, a step drawn zoomed too (X-Y
// and the navigator): turned over with the trace.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-021
func (c *Channel) small(cpd float64) lens {
	raw := *c
	raw.Inv = false
	l, z := raw.lens(cpd), float64(max(c.Zoom, 1))
	l = lens{z: l.z / z, up: l.up / z}
	if c.Inv { // about 127.5 (255 - code), as the trace
		l = lens{z: -l.z, up: -1 - l.up}
	}
	return l
}

// of is where code v lies.
// TRLC-LINKS: REQ-DSO-021
func (l lens) of(v float64) float64 { return sample.Mid8 + (v-sample.Mid8)*l.z + l.up }

// code is the converter's code that reads v volts at the probe tip in the
// record shown.
// TRLC-LINKS: REQ-DSO-014, REQ-DSO-015
func (c *Channel) code(cpd, v float64) float64 {
	vpc, off := c.scale(cpd)
	if !(vpc > 0) {
		return sample.Mid8
	}
	return sample.Mid8 + (v+off)/vpc
}

// zonesCut reports a zone that reaches past the range of its channel now.
// TRLC-LINKS: REQ-DSO-014
func (hud *HUD) zonesCut() bool {
	for _, z := range hud.Zones {
		if z.Ch < 0 || z.Ch >= MaxChans {
			continue
		}
		c := &hud.Ch[z.Ch]
		if a, b := c.code(defaultCodesPerDiv, z.VLo), c.code(defaultCodesPerDiv, z.VHi); min(a, b) < -.5 || max(a, b) > 255.5 {
			return true
		}
	}
	return false
}

// maskRows is the row of each code of the mask's: at its volts on the record
// shown, on its channel's trace.
// TRLC-LINKS: REQ-DSO-014, REQ-DSO-015
func (hud *HUD) maskRows(p plotArea) (rows [256]int) {
	ch := min(max(hud.MaskTaken.Ch, 0), MaxChans-1)
	c := &hud.Ch[ch]
	var ladder []hal.Step
	if hud.Ladder != nil {
		ladder = hud.Ladder(ch)
	}
	off, vpc, ok := hal.TakenScale(&hud.MaskTaken, p.cpd, ladder, hal.ProbeFactor(c.Probe))
	if now, nowOff := c.scale(p.cpd); ok && math.Abs(vpc-now) <= .005*now && math.Abs(off-nowOff) <= .5*now {
		ok = false // alike: code for code
	}
	for i := range rows {
		v := float64(i)
		if ok && i > 0 && i < 255 { // the ends test nothing
			v = c.code(p.cpd, (v-sample.Mid8)*vpc-off)
		}
		rows[i] = p.sy(c.shown(p.cpd, v))
	}
	return rows
}
