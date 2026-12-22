// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math"
	"sync"

	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// plotArea is the rectangle the waveform views draw in (REQ-DSO-211): the
// full screen when no UI is laid out, else left of the right column (the
// 30 px pictogram rail or a menu's F-key column) and below a workspace's
// pane. top and bot are the rows ±4 divisions map to.
type plotArea struct {
	w, y0, h int // x runs 0..w-1, y y0..y0+h-1
	top, bot int // the trace's +4 and -4 division rows
	m        *Metrics
	cpd      float64 // codes a division on the 8-bit view
	span     float64 // the codes the DivsV divisions span (sy): worked out once, sy runs per column
	fine     bool    // the frame's traces carry Q8.8 words finer than their codes (fine.go)
	dim      bool    // the record is from before the trigger now armed: traces dimmed (shellPending)
	thick    bool    // traces stroke two pixels (the instrument frame: 1.6 px in the design)
}

// plotOf is the plot area a layout leaves. With no pane the trace keeps the
// full-screen mapping (TraceTop..TraceBot, clear of the status bar); under
// a pane the eight divisions span the plot exactly, aligned with its
// graticule.
// TRLC-LINKS: REQ-DSO-211
func plotOf(m *Metrics, l wsview.Layout) plotArea {
	p := plotArea{w: m.W - max(0, min(l.MenuW, m.W-m.MinPlotW)), y0: max(0, min(l.PlotTop, m.MaxPlotTop)), m: m}
	p.setCodesPerDiv(defaultCodesPerDiv)
	p.h = m.H - p.y0
	if p.y0 == 0 {
		p.top, p.bot = m.TraceTop, m.TraceBot
	} else {
		p.top, p.bot = p.y0, m.H-1
	}
	return p
}

// PlotColumns is how many columns wide the waveform views draw on screen m
// under layout l.
// TRLC-LINKS: REQ-DSO-211
func PlotColumns(m *Metrics, l wsview.Layout) int {
	if l.Shell && !l.Touch {
		if l.Focus {
			return m.W
		}
		return ShellPlotColumns(m)
	}
	return plotOf(m, l).w
}

// chanCol is channel ch's trace colour on this plot: dimmed while the
// record is from before the trigger now armed (design-system.md: 0.44
// alpha when pending).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-304
func (p plotArea) chanCol(ch int) Color {
	if p.dim {
		return dimChans[ch%len(dimChans)]
	}
	return chanColor(ch)
}

// dimChans are the channels' colours at 0.44 over the plot.
var dimChans [MaxChans]Color

// dimColours are dimChans in the skin shown (setSkin).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func dimColours() {
	for ch := range dimChans {
		dimChans[ch] = blend(tok("plot"), chanColor(ch), 7)
	}
}

// decodeStripTop is the first row of the decode strip (drawDecode): the
// label, byte and span rows, above the bottom readout row.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-214
func (m *Metrics) decodeStripTop() int { return m.H - m.DecodeStripH }

// decodeStrip reports whether the Y-T plot shows the decode strip under the
// trace: a protocol is decoded, in every workspace, while the plot draws the
// Y-T traces (not X-Y, a spectrum, the stream's transcript or a super-res
// review).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-214
func decodeStrip(hud HUD) bool {
	return hud.DecProto != 0 && hud.ViewMode == 0 && !streamFullScreen(hud) && (hud.SRFocus != 3 || len(hud.SRMean) == 0)
}

// aboveStrip is plot p ending above the decode strip: the -4 division row
// just over it, the eight divisions shorter, so no trace, marker or cursor
// lies under the decoded bytes.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-214
func (p plotArea) aboveStrip() plotArea {
	cut := p.y0 + p.h - p.m.decodeStripTop()
	if cut <= 0 || p.h-cut < 80 {
		return p
	}
	p.h -= cut
	p.bot -= cut
	return p
}

// last is the plot's bottom row.
// TRLC-LINKS: REQ-DSO-021
func (p plotArea) last() int { return p.y0 + p.h - 1 }

// fullPlotOf is screen m's whole area (thumbnails and tests).
// TRLC-LINKS: REQ-DSO-021
func fullPlotOf(m *Metrics) plotArea {
	p := plotArea{w: m.W, y0: 0, h: m.H, top: m.TraceTop, bot: m.TraceBot, m: m}
	p.setCodesPerDiv(defaultCodesPerDiv)
	return p
}

// setCodesPerDiv sets the codes a division the plot maps.
// TRLC-LINKS: REQ-DSO-021
func (p *plotArea) setCodesPerDiv(cpd float64) {
	p.cpd, p.span = cpd, float64(p.m.DivsV)*cpd
}

// sy maps a code of the 8-bit view to a row: higher code = higher on
// screen, the view's centre (sample.Mid8) on the centre line, p.cpd codes a
// division (spec 07 §3.4, spec 10 §7.1).
// TRLC-LINKS: REQ-DSO-021
func (p plotArea) sy(v float64) int {
	y := p.bot - int(((v-sample.Mid8)/p.span+0.5)*float64(p.bot-p.top)+0.5)
	return min(max(y, p.y0), p.last())
}

// codeRows is the row of each of the 256 display codes at vertical zoom z,
// as sy maps 128+(code-128)*z: a trace looks its rows up instead of three
// floating-point steps a point, which are slow on this ARM.
// TRLC-LINKS: REQ-DSO-021
//
// The last few tables are kept: every trace of every frame asks for one, and
// the plot and zoom rarely change. An entry is never written after it is
// made, so callers share it: they must not write to it.
func (p plotArea) codeRows(z float64) *[256]int16 {
	codeRowCache.Lock()
	defer codeRowCache.Unlock()
	for _, e := range codeRowCache.e {
		if e != nil && e.p == p && e.z == z {
			return &e.rows
		}
	}
	e := &codeRowEntry{p: p, z: z}
	for v := range e.rows {
		e.rows[v] = int16(min(max(p.sy(128+(float64(v)-128)*z), math.MinInt16), math.MaxInt16))
	}
	codeRowCache.e[codeRowCache.next] = e
	codeRowCache.next = (codeRowCache.next + 1) % len(codeRowCache.e)
	return &e.rows
}

// codeRowEntry is one codeRows table and what it was made for.
type codeRowEntry struct {
	p    plotArea
	z    float64
	rows [256]int16
}

// codeRowCache holds recent codeRows tables, oldest replaced first.
var codeRowCache struct {
	sync.Mutex
	next int
	e    [4]*codeRowEntry
}

// gridY is the row of graticule line r (0..DivsV, top to bottom).
// TRLC-LINKS: REQ-DSO-021
func (p plotArea) gridY(r int) int { return p.y0 + r*(p.h-1)/p.m.DivsV }

// gridX is the column of graticule line c (0..DivsH, left to right).
// TRLC-LINKS: REQ-DSO-021
func (p plotArea) gridX(c int) int { return c * (p.w - 1) / p.m.DivsH }

// stepper counts i*num/den for i = 0, 1, 2, … (num >= 0, den > 0) by carrying
// the quotient and remainder: this ARM divides integers in software, and the
// product of a wide screen and a deep record passes its 32-bit int.
type stepper struct{ v, acc, q, rem, den int }

// steps is the stepper of i*num/den, at i = 0.
// TRLC-LINKS: REQ-DSO-021
func steps(num, den int) stepper { return stepper{q: num / den, rem: num % den, den: den} }

// next moves to the next i.
// TRLC-LINKS: REQ-DSO-021
func (s *stepper) next() {
	s.v += s.q
	if s.acc += s.rem; s.acc >= s.den {
		s.acc -= s.den
		s.v++
	}
}
