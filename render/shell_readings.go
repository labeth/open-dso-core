// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"math"
	"sync"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// Scope's readings are written inside the plot, over the time ruler, and never
// on a trace: where one runs through that row they go to the plot's top, and
// where it runs through both, the plot gives up a row for them. They have no
// ground of their own, only a line of the plot's colour round each letter, so
// nothing of the signal is erased.

// readPlace is where the plot's readings are.
type readPlace uint8

const (
	readBottom readPlace = iota // the row over the ruler
	readTop                     // the row under the trigger's badge
	readStrip                   // rows of their own, under the plot
)

// readTopY is the top readings' first row in the plot, under the T badge.
const readTopY = 15

// readEnd is the room beside the readings at the plot's two ends: its badges.
const readEnd = 24

// readRows is how many rows the readings take: theirs, those of the chosen
// measurements, and one for the super-resolution's and the mask test's line.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-332
func readRows(hud HUD, g *shellGeo) int {
	if mask, _ := maskLine(hud); hud.SRActive || mask != "" {
		return 2 + g.chosen
	}
	return 1 + g.chosen
}

// readHold keeps the readings where they are while they can stay: a signal
// whose noise just touches the row must not make them jump.
var readHold readHolder

type readHolder struct {
	mu    sync.Mutex
	at    readPlace
	free  int  // pictures in a row that had a better place free
	still bool // a picture is drawn again (DrawnWith): it does not count
}

// place is where the readings of the plot laid out as g go; count says this is
// a new picture's first layout.
// TRLC-LINKS: REQ-DSO-332
func (h *readHolder) place(f *sample.Frame, hud HUD, g *shellGeo, count bool) readPlace {
	best := readStrip
	var ok [3]bool
	ok[readStrip] = true
	ok[readBottom], ok[readTop] = readFree(f, hud, g)
	if hud.CurOn || g.focus { // the cursors' badges have the top
		ok[readTop] = false
	}
	if hud.UI.WS != wsview.Scope { // a passing note moves no plot
		ok[readStrip] = false
		best = readBottom
	}
	for p := readStrip; ; p-- {
		if ok[p] {
			best = p
		}
		if p == 0 {
			break
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case best >= h.at || !ok[h.at]:
		h.at, h.free = best, 0
	case h.still || !count:
	default:
		if h.free++; h.free >= holdFrames {
			h.at, h.free = best, 0
		}
	}
	return h.at
}

// readFree is whether no trace runs through the readings' rows at the bottom
// and at the top of the plot laid out as g.
// TRLC-LINKS: REQ-DSO-332
func readFree(f *sample.Frame, hud HUD, g *shellGeo) (bottom, top bool) {
	bottom, top = true, true
	if f == nil || f.Len() == 0 {
		return bottom, top
	}
	last := shellPlotLast(hud, *g)
	h := shStatusH * readRows(hud, g)
	const near = 2
	for ch := range hud.numChans() {
		if hud.shown(ch) {
			g.meas[ch] = chanMeasure(f, hud, ch)
		}
		hi, lo, ok := traceReach(g.meas[ch], hud, ch, last)
		if !ok {
			continue
		}
		bottom = bottom && (lo < last-14-h-near || hi > last-14+near)
		top = top && (lo < readTopY-near || hi > readTopY+h+near)
	}
	return bottom, top
}

// traceReach is the highest and the lowest row channel ch's trace reaches on
// a plot whose last row is last; false when it draws none.
// TRLC-LINKS: REQ-DSO-332
func traceReach(m *measure.Result, hud HUD, ch, last int) (hi, lo int, ok bool) {
	c := asDrawn(hud).Ch[ch]
	if m == nil || !hud.shown(ch) || !(c.VdivV > 0) {
		return 0, 0, false
	}
	row := func(v float64) int {
		div := (v/hal.ProbeFactor(c.Probe) + c.OffV) / c.VdivV
		if math.IsNaN(div) {
			div = 0
		}
		return int(math.Round((0.5 - min(max(div, -4), 4)/8) * float64(last)))
	}
	return row(m.Vmax), row(m.Vmin), true
}

// readRow is the top row of the readings' line on the page.
// TRLC-LINKS: REQ-DSO-332
func readRow(hud HUD, g shellGeo) int {
	last := g.gy + shellPlotLast(hud, g)
	switch g.read {
	case readTop:
		return g.gy + readTopY
	case readStrip:
		return g.cvB + shStatusH*(readRows(hud, &g)-1)
	case readBottom:
	}
	return last - 14 - shStatusH // over the ruler, which is over the decoded bytes
}

// statusRow is the top row of the super-resolution's and the mask's line:
// beside the readings' and the chosen measurements', on the plot's side.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-332
func statusRow(hud HUD, g shellGeo) int {
	switch {
	case !g.inPlot:
		return g.gy + shellPlotLast(hud, g) - 14 - shStatusH
	case g.read == readTop:
		return readRow(hud, g) + shStatusH*(1+g.chosen)
	}
	return readRow(hud, g) - shStatusH*(1+g.chosen)
}

// inPlotSays: a workspace whose pane has no bar has something to say in the
// plot.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-321
func inPlotSays(hud HUD) bool {
	pn := shellPaneOf(&hud.UI)
	return shortNote(hud) != "" || shellStatusNote(hud) != "" || pn != nil && pn.Caption != "" && pn.CapCol != wsview.Text
}

// shortNote is the notice as a bar or the plot's row says it: none while it
// needs a box (a progress bar) or the head says Autoset is at work.
// TRLC-LINKS: REQ-DSO-021
func shortNote(hud HUD) string {
	if hud.UI.HasProgress || hud.AutosetBusy {
		return ""
	}
	return shellNote(hud, false)
}

// drawShellInPlot writes Scope's sub-bar inside the plot, in one row clear of
// the traces: the channels' readings left, the zoom right, and a status,
// notice or the cursors' readout between them. It reports whether a notice was
// written.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-311, REQ-DSO-321, REQ-DSO-332
func drawShellInPlot(sf Canvas, f *sample.Frame, hud HUD, g shellGeo, over *overText) bool {
	// clear of the badges at the plot's two ends
	const h, end = shStatusH - 1, readEnd
	y0 := readRow(hud, g)
	y := textY(fSansB, y0, h)
	xl := g.gx + end
	ui := &hud.UI
	if ui.WS == wsview.Scope {
		xl = drawSubReadings(sf, f, hud, xl, y, y0+h/2, over, &g.meas) + 8
		if g.chosen > 0 {
			drawChosen(sf, f, hud, g, over)
		}
	}
	xr := g.gx + g.gw - end
	var buf [96]byte
	if hud.Zoom > 1 {
		s := bstr(appendSpan(buf[:0], hud))
		if w := UIWidth(s, fSans); w+14 <= xr-xl {
			uiTextOver(sf, over, xr-w, textY(fSans, y0, h), s, cFg, fSans)
			xr -= w + 14
		}
	}
	right := func(msg string, c Color) bool { // right of the readings
		if xr-xl < 60 {
			return false
		}
		msg = fitText(msg, xr-xl, fSansB)
		uiTextOver(sf, over, xr-UIWidth(msg, fSansB), y, msg, c, fSansB)
		return true
	}
	note := shellStatusNote(hud)
	pn := shellPaneOf(ui)
	switch notice := shortNote(hud); {
	case notice != "" && g.noteT == 0 && UIWidth(notice, fSansB) <= xr-xl:
		return right(notice, cFg)
	case note != "":
		right(note, cWait)
	case ui.WS != wsview.Scope && pn != nil && pn.Caption != "" && pn.CapCol != wsview.Text: // a pane's warning
		right(shText(pn.Caption), colorOf(pn.CapCol))
	case ui.WS != wsview.Scope: // the pane reads the rest out
	case !hud.Running && ui.Single && f != nil && f.Seq > 0:
		b := appendInt(append(buf[:0], "Single captured · frame "...), int(f.Seq%1_000_000))
		right(bstr(b), cFg)
	case hud.CurOn && hud.ViewMode == 0:
		right(bstr(cursorReadout(buf[:0], f, hud, g.m)), cFg)
	}
	return false
}

// haloSides are where the plot-coloured copies of a text lie under it.
var haloSides = [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}}

// haloText draws the plot-coloured line round text s, as four copies of it
// do, glyph by glyph: one whose copies fall on the bare plot is left out, as
// that colour over itself changes nothing. The readings are placed clear of
// the traces, so most are. False: nothing is drawn, s does not lie on m.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-332
func haloText(m *Image565, x, y int, s string, f Face) bool {
	r := takeRun()
	if r == nil {
		return false
	}
	defer textRuns.Put(r)
	uiTextAt(&r.tape, x, y, s, cPlot, f, false)
	p, n := pack565(cPlot), 0
	for i := range r.ops {
		x0, y0, x1, y1 := r.ops[i].box()
		if x0 < 1 || y0 < 1 || x1 >= m.w || y1 >= m.h {
			return false
		}
		other := uint16(0)
		for row := y0 - 1; row <= y1; row++ {
			for _, v := range m.pix[row*m.s+x0-1 : row*m.s+x1+1] {
				other |= v ^ p
			}
			if other != 0 {
				r.ops[n] = r.ops[i]
				n++
				break
			}
		}
	}
	if r.bad {
		return false
	}
	for _, d := range haloSides {
		for i := range r.ops[:n] {
			o := &r.ops[i]
			glyph565(m.pix, m.s, (int(o.y)+d[1])*m.s+int(o.x)+d[0], int(o.w), int(o.h), o.g.Coverage(), o.c)
		}
	}
	return true
}

// uiTextOver draws s over the plot: a line of the plot's colour round the
// letters keeps them readable on a trace, and nothing beside them is erased.
// over gets its box, a column clear on each side.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-332
func uiTextOver(sf Canvas, over *overText, x, y int, s string, c Color, f Face) int {
	if m, ok := sf.(*Image565); !ok || !haloText(m, x, y, s, f) {
		for _, d := range haloSides {
			uiTextAt(sf, x+d[0], y+d[1], s, cPlot, f, false)
		}
	}
	xr := UIText(sf, x, y, s, c, f)
	over.add(image.Rect(x-2, y, xr+2, y+shStatusH-2))
	return xr
}

// readDim are the channels' colours for a reading of the record before the
// trigger now armed: their traces' dimmed colour, as far lit as text needs.
var readDim [MaxChans]Color

// readingColour is the colour of a reading of channel ch: dimmed with its
// trace while the record is from before the trigger now armed.
// TRLC-LINKS: REQ-DSO-304
func readingColour(hud HUD, ch int) Color {
	if shellPending(hud) {
		return readDim[ch%len(readDim)]
	}
	return chanColor(ch)
}

// readColours are readDim in the skin shown (setSkin).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-304, REQ-DSO-322
func readColours() {
	for ch := range readDim {
		readDim[ch] = readable(chanColor(ch), 7, cPlot, cPaneBg, cHead)
	}
}

// readable is c mixed a fifteenths into the plot's ground, and as much less
// as it takes to be read on each of the grounds on.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-322
func readable(c Color, a uint32, on ...Color) Color {
	for ; a < 15; a++ {
		d, ok := blend(cPlot, c, a), true
		for _, g := range on {
			ok = ok && contrast(d, g) >= 4.5
		}
		if ok {
			return d
		}
	}
	return c
}

// readingText writes a reading: over the plot, or with over nil on a bar.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-332
func readingText(sf Canvas, over *overText, x, y int, s string, c Color, f Face) int {
	if over != nil {
		return uiTextOver(sf, over, x, y, s, c, f)
	}
	return UIText(sf, x, y, s, c, f)
}

// offScreen reports a trace that goes past the screen's top or bottom row. It
// says nothing of the converter, whose range ends elsewhere (measure.TraceClips):
// what lies past the screen is still measured.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-311
func offScreen(sf Canvas, f *sample.Frame, hud HUD, ch int) bool {
	sig, valid := f.Codes8(ch), frameValid(f)
	if len(sig) < valid || valid < 1 {
		return false
	}
	sig = sig[:valid]
	lo, hi := dsp.MinMax8(sig)
	shift := 0
	switch hud.Ch[ch].Cpl {
	case dsp.CoupleGND:
		return false
	case dsp.CoupleAC:
		shift = dsp.DCShift(sig)
	}
	cpd := codesPerDiv(f)
	c := hud.Ch[ch]
	c.Inv = false // either end
	z, edge := c.lens(cpd), float64(metricsOf(sf).DivsV)/2*cpd
	return z.of(float64(int(hi)+shift))-sample.Mid8 > edge || sample.Mid8-z.of(float64(int(lo)+shift)) > edge
}

// drawSubReadings draws Scope's readings: each channel's Vpp and frequency,
// or Off, over the plot (over) the shown ones only; it returns the first free
// column.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-311
func drawSubReadings(sf Canvas, f *sample.Frame, hud HUD, x0, y, cy int, over *overText, meas *[MaxChans]*measure.Result) int {
	var buf [48]byte
	x := x0
	// fixed cells: a reading that changes width moves nothing beside it
	vw, fw := UIWidth("888 mVpp", fSansB), UIWidth("888 MHz", fSansB)
	for ch := range hud.numChans() {
		if over != nil && !hud.shown(ch) {
			continue
		}
		if x > x0 {
			divider(sf, x, cy)
			x += 9
		}
		col := readingColour(hud, ch)
		x = readingText(sf, over, x, y, chanLongName(ch), col, fSansB) + 8
		if !hud.shown(ch) {
			readingText(sf, over, x, y, "Off", col, fSansB)
			x += vw + 8 + fw + 8
			continue
		}
		var m *measure.Result
		if f != nil && f.Len() > 0 {
			if m = meas[ch]; m == nil {
				m = chanMeasure(f, hud, ch)
			}
		}
		vpp, hz, clipped := "— Vpp", "— Hz", false
		b := buf[:0]
		if m != nil {
			if bound, _ := m.BoundOf("pkpk"); bound != measure.Exact {
				b, clipped = append(b, bound.Mark()...), true
			}
			b = appendQ(b, m.Vpp, "Vpp", 3, false)
			n := len(b)
			vpp = bstr(b[:n])
			if m.HasTiming {
				b = appendQ(b, m.Freq, "Hz", 3, false)
				hz = bstr(b[n:])
			}
		}
		readingText(sf, over, x, y, vpp, col, fSansB)
		x += vw + 8
		readingText(sf, over, x, y, hz, col, fSansB)
		x += fw + 8
		if clipped { // the trace went past the converter's range: its Vpp is at least this
			x = readingText(sf, over, x, y, measure.WhyClipped, cWarnText, fSansB) + 8
		} else if m != nil && offScreen(sf, f, hud, ch) { // the picture's edge: the readings hold
			x = readingText(sf, over, x, y, "Off screen", col, fSansB) + 8
		}
	}
	return x
}
