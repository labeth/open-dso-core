// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
)

// vstep is one V/div step of a channel's ladder at the BNC: its V/div, the
// analog range its codes are on (the coarser range a display zoom
// magnifies) and that zoom.
type vstep struct {
	vdiv, rng float64
	zoom      int
}

// defaultVdivV is Default setup's V/div at the BNC.
const defaultVdivV = 1.0

// noFrontEnd is the vertical step the panel assumes without a front end:
// 1 V/div.
var noFrontEnd = vstep{vdiv: 1, rng: 1, zoom: 1}

// ladder is channel ch's V/div ladder at the BNC: the front end's ladder
// (at the probe tip) over the probe, one step of 1 V/div without one.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) ladder(ch int) []vstep {
	if c.fe == nil {
		return []vstep{noFrontEnd}
	}
	p := c.fe.ProbeFactor(ch)
	steps := c.fe.Ladder(ch)
	out := make([]vstep, len(steps))
	for i, s := range steps {
		v := s.VoltsDiv / p
		out[i] = vstep{vdiv: v, rng: v * s.Zoom, zoom: int(s.Zoom)}
	}
	return out
}

// vpos is channel ch's place on its ladder.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) vpos(ch int) int {
	if c.fe == nil {
		return 0
	}
	return ladderPos(c.ladder(ch), c.fe.VdivV(ch))
}

// ladderPos is the step of l nearest to V/div v by their ratio, the first one
// for none. No step is v itself behind some probes: 100 mV times 3 and divided
// by it again is another number.
// TRLC-LINKS: REQ-DSO-212
func ladderPos(l []vstep, v float64) int {
	best, off := 0, math.Inf(1)
	for i, s := range l {
		if d := math.Abs(math.Log(s.vdiv / v)); d < off { // never for a v that is none
			best, off = i, d
		}
	}
	return best
}

// vstepOf is channel ch's V/div step now.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) vstepOf(ch int) vstep {
	if c.fe == nil {
		return noFrontEnd
	}
	v, r := c.fe.VdivV(ch), c.fe.RangeV(ch)
	return vstep{vdiv: v, rng: r, zoom: int(math.Round(r / v))}
}

// setVpos puts channel ch on step pos of its ladder.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) setVpos(ch, pos int) error {
	l := c.ladder(ch)
	if pos < 0 || pos >= len(l) {
		return fmt.Errorf("panel: no V/div step %d on C%d's ladder", pos, ch+1)
	}
	if !c.touchLayout() {
		return c.fe.SetVdivV(ch, l[pos].vdiv)
	}
	// The touch layout's trace stays where it stands: what is made larger does
	// not leave the screen.
	divs := c.fe.OffsetReqV(ch) / c.fe.VdivV(ch)
	if err := c.fe.SetVdivV(ch, l[pos].vdiv); err != nil {
		return err
	}
	if divs != 0 && !math.IsNaN(divs) && !math.IsInf(divs, 0) {
		c.lv.SetOffset(ch, divs*c.fe.VdivV(ch))
	}
	return nil
}

// touchLayout reports whether the scope has the touch layout.
// TRLC-LINKS: REQ-DSO-401
func (c *Controller) touchLayout() bool { return c.hd.Load() != nil }

// vposs is the channels' places on their ladders.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) vposs() (p [maxChans]int) {
	for ch := range c.nch {
		p[ch] = c.vpos(ch)
	}
	return p
}

// tipLadder is channel ch's V/div ladder at the probe tip; 1 V/div alone
// without a front end.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) tipLadder(ch int) []float64 {
	if c.fe == nil {
		return []float64{noFrontEnd.vdiv}
	}
	steps := c.fe.Ladder(ch)
	out := make([]float64, len(steps))
	for i, s := range steps {
		out[i] = s.VoltsDiv
	}
	return out
}
