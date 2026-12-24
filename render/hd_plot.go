// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"math"
	"time"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The plot: graticule, traces, rulers, and the marks a finger can drag. Lines
// and ticks lie under the traces; only letters and what can be dragged stand
// on them, letters with a line around them in the plot's colour and no
// backing. What can be dragged stands where touchui.GripsOf has it.

// hdRulerH is how many rows at the plot's foot the time ruler's figures take,
// written on the traces or below them.
const hdRulerH = 18

// field is the part of the plot that has the eight divisions: the plot
// without the rows that are the ruler's alone.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) field() image.Rectangle {
	r := d.fr.Plot
	r.Max.Y -= d.fr.Ruler
	return r
}

// window is the part of the record that the plot shows.
// TRLC-LINKS: REQ-DSO-404
func (d *HD) window() [2]float64 {
	if d.v.State.Zoom && !d.fr.Overview.Empty() {
		return d.v.Zoomed
	}
	return d.v.Window
}

// plot draws everything in the plot. The FFT's holds a spectrum: neither
// time, nor grounds, nor traces belong there.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402, REQ-DSO-411
func (d *HD) plot(f *sample.Frame, since time.Duration) {
	d.drawn, d.looked = 0, false
	if d.v.State.Workspace == touchui.FFT {
		d.spectrum()
		return
	}
	r := d.field()
	d.maskBand(r)
	d.grid(r)
	d.guides(r)
	for i := range d.v.Lines {
		if l := &d.v.Lines[i]; l.Dashed || l.ID == touchui.GhostID { // what was stored lies under what is measured
			d.line(l, r)
		}
	}
	d.channels(f, r, since)
	for i := range d.v.Lines {
		if l := &d.v.Lines[i]; !l.Dashed && l.ID != touchui.GhostID {
			d.line(l, r)
		}
	}
	d.besidePacket(r)
	d.leftEdge(r)
	d.failure(r)
	on := d.on(d.c(hdPlotBg))
	d.levelRuler(&on, r)
	d.timeRuler(&on)
	if d.v.State.Workspace == touchui.Measure {
		d.measured(&on, r)
	} else {
		d.spans(&on, r)
	}
	d.marks(&on)
	d.dragged(&on)
	d.cutMark(&on)
	d.noMask(&on, r)
	d.firstRun(&on, r)
}

// noMask says on the plot of the Mask workspace that nothing is tested, and
// what makes a mask.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (d *HD) noMask(on *hdPen, r image.Rectangle) {
	if d.v.State.Workspace != touchui.Mask || d.v.Mask.Phase != touchui.MaskNone || d.v.FirstRun {
		return
	}
	x, y, room := (r.Min.X+r.Max.X)/2, r.Max.Y-88, r.Dx()-60
	on.mid(x, y, room, hdSans14B, d.c(hdFg), "No mask: nothing is tested")
	on.mid(x, y+22, room, hdSans12, d.c(hdDim), "Build new makes one from the trace on the screen")
}

// grid draws the graticule in r, crosses and dots: it measures and does not
// fence the signal in.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402
func (d *HD) grid(r image.Rectangle) {
	dot, cross, axis := d.c(hdGrid), d.c(hdGridCross), d.c(hdAxis)
	plot := d.fr.Plot
	col := func(div float64) int { return plot.Min.X + int((div-d.fr.From)*d.fr.DivPx+.5) }
	low := min(r.Max.Y, plot.Max.Y-hdRulerH) // the ruler's figures have their rows to themselves: a dot is a point there
	set := func(x, y int, c Color) {
		if x >= r.Min.X && x < r.Max.X && y >= r.Min.Y && y < low {
			d.sf.SetPixel(x, y, c)
		}
	}
	for i := range 51 { // a fifth of a division each
		x := col(float64(i) / 5)
		for j := -3; j <= 3; j++ {
			c := axis
			if i%5 == 0 {
				c = dot
			}
			set(x, d.fr.LevelY(float64(j)), c)
		}
		for y := -2; y <= 2; y++ {
			set(x, d.fr.LevelY(0)+y, axis)
		}
	}
	for j := -20; j <= 20; j++ {
		y := d.fr.LevelY(float64(j) / 5)
		for i := 1; i < 10; i++ {
			set(col(float64(i)), y, axis)
		}
		for x := -2; x <= 2; x++ {
			set(col(5)+x, y, axis)
		}
	}
	for i := 1; i < 10; i++ {
		for j := -3; j <= 3; j++ {
			for k := -3; k <= 3; k++ {
				set(col(float64(i))+k, d.fr.LevelY(float64(j)), cross)
				set(col(float64(i)), d.fr.LevelY(float64(j))+k, cross)
			}
		}
	}
}

// ---- traces ----

// recordLen is how many samples the record has, as the view counts them.
// TRLC-LINKS: REQ-DSO-404
func recordLen(f *sample.Frame) int {
	if f == nil {
		return 0
	}
	for i := range f.Traces {
		t := &f.Traces[i]
		if n := max(len(t.Codes16), len(t.Codes8)); n > 0 {
			return min(max(f.Len(), 1), n)
		}
	}
	return 0
}

// channels draws the channels' traces, or finds only where they are when the
// hardware draws them. The selected one lies on top, below it the others in
// their order.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-404
func (d *HD) channels(f *sample.Frame, r image.Rectangle, since time.Duration) {
	n := recordLen(f)
	if n == 0 {
		return
	}
	d.takeTraces(f)
	if d.drawn == 0 {
		return
	}
	d.forget(r)
	w := d.window()
	at, part := hdRecordIn(r, w)
	if at.Empty() {
		d.drawn = 0
		return
	}
	p := HDPlot{R: at, Traces: d.traces[:d.drawn], Seq: f.Seq, Flags: f.Flags, Ground: d.c(hdPlotBg), Persist: d.v.Persist, Since: since}
	p.SetWindow(n, part)
	d.looked = true
	if d.hardware() {
		d.tracer.look(d.sf, &p)
		return
	}
	d.tracer.Draw(d.sf, &p)
	d.offRecord(r, w)
}

// look finds the traces' columns, and draws nothing.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-405
func (t *HDTracer) look(sf Canvas, p *HDPlot) {
	w, h := min(p.R.Dx(), MaxW), p.R.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	t.resize(sf, w, h)
	for i := range p.Traces {
		t.prepare(&t.lanes[i], &p.Traces[i], p)
	}
}

// hdRecordIn is where in r the record is, and the part of it there. A window
// that is no wider than the record keeps all of r, so that the tracer's room
// stays: what lies beside the record is taken away after it (offRecord).
// TRLC-LINKS: REQ-DSO-404
func hdRecordIn(r image.Rectangle, w [2]float64) (at image.Rectangle, part [2]float64) {
	wide := w[1] - w[0]
	if !(wide > 0) || w[0] >= 1 || w[1] <= 0 || math.IsInf(wide, 0) {
		return image.Rectangle{}, w
	}
	if wide <= 1+1e-9 {
		return r, w
	}
	col := func(p float64) int { return int((p-w[0])/wide*float64(r.Dx()) + .5) }
	a, b := max(col(0), 0), min(col(1), r.Dx())
	b = max(b, a+1)
	at = image.Rect(r.Min.X+a, r.Min.Y, min(r.Min.X+b, r.Max.X), r.Max.Y)
	return at, [2]float64{max(w[0], 0), min(w[1], 1)}
}

// offRecord takes the traces away where window w lies before the record or after
// it: nothing was measured there.
// TRLC-LINKS: REQ-DSO-404
func (d *HD) offRecord(r image.Rectangle, w [2]float64) {
	if w[1]-w[0] > 1+1e-9 {
		return // the record was drawn in its own columns
	}
	a, b := r.Min.X, r.Max.X
	if w[0] < 0 {
		a = d.fr.TimeX(0, w)
	}
	if w[1] > 1 {
		b = d.fr.TimeX(1, w)
	}
	for _, e := range [2]image.Rectangle{image.Rect(r.Min.X, r.Min.Y, a, r.Max.Y), image.Rect(b, r.Min.Y, r.Max.X, r.Max.Y)} {
		if e.Dx() > 1 { // the record's first sample is seldom at a column's edge
			d.rect(e, d.c(hdPlotBg))
			d.grid(e)
		}
	}
}

// takeTraces lists the traces to draw, the last on top.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-403
func (d *HD) takeTraces(f *sample.Frame) {
	d.drawn = 0
	sel := min(max(d.v.Selected, 0), 3)
	for i := range 5 {
		ch := 3 - i
		if i == 4 {
			ch = sel
		} else if ch == sel {
			continue
		}
		if !d.v.State.On[ch] || ch >= len(f.Traces) {
			continue
		}
		k, bg := &d.v.Channels[ch], d.c(hdPlotBg)
		t := HDTrace{Rec: &f.Traces[ch], Color: d.chc(hdCh, ch), Inv: k.Invert}
		t.Zoom, t.Shift = HDPlaced(&f.Traces[ch], k)
		switch k.Coupling {
		case "AC":
			t.Cpl = dsp.CoupleAC
		case "GND":
			t.Cpl = dsp.CoupleGND
		default:
			t.Cpl = dsp.CoupleDC
		}
		if d.v.Run.Stale { // old, and seen to be
			t.Color = d.pal.older(t.Color)
		} else {
			t.Halo = blend(bg, t.Color, d.pal.halo)
		}
		d.traces[d.drawn], d.order[d.drawn] = t, ch
		d.drawn++
	}
}

// HDPlaced is how a record is drawn so that its volts stand where the scale and
// the ground of now have them: how many times it is magnified, and how many
// divisions it is moved. For a record taken with the settings of now that is 1
// and 0; the finest scales are shown from a coarser range's codes; one that is
// held while a knob turns goes along. The coupled ones are drawn about the
// centre and move no way.
// TRLC-LINKS: REQ-DSO-403
func HDPlaced(t *sample.Trace, k *touchui.Channel) (zoom, shift float64) {
	probed := k.Probed
	if probed == 0 {
		probed = 1
	}
	taken := math.Abs(t.Scale.PerCode) * t.CodesPerDiv * probed // negative: inverted by the board
	if !(taken > 0) || !(k.Scale.V > 0) {
		return 1, 0
	}
	const near = .005 // what a scale's rounding makes
	zoom = taken / k.Scale.V
	if r := math.Round(zoom); r >= 1 && math.Abs(zoom-r) < near*r {
		zoom = r
	}
	if k.Coupling == "AC" || k.Coupling == "GND" {
		return zoom, 0
	}
	was := t.Scale.OffsetV * probed / k.Scale.V
	if k.Invert {
		was = -was
	}
	if shift = k.Ground - was; math.Abs(shift) < .02 || math.IsNaN(shift) || math.IsInf(shift, 0) {
		shift = 0
	}
	return zoom, shift
}

// forget takes away the old traces of the afterglow when they no longer mean
// what they did.
// TRLC-LINKS: REQ-DSO-402
func (d *HD) forget(r image.Rectangle) {
	k := hdGlowKey{plot: r, skin: d.v.Skin, sel: d.v.Selected, on: d.v.State.On, div: d.timeDiv().V, delay: d.v.Time.Delay.V, from: d.fr.From}
	if d.v.State.Zoom {
		if full := d.v.Window[1] - d.v.Window[0]; full > 0 {
			k.zoom = [2]float32{float32(d.v.Factor.V), float32(math.Round((d.v.Zoomed[0] - d.v.Window[0]) / full * 1000))}
		}
	}
	for ch := range k.channel {
		c := &d.v.Channels[ch]
		k.channel[ch] = hdGlowChannel{c.Scale.V, c.Ground, c.Coupling, c.Invert}
	}
	if k != d.glow {
		d.glow = k
		d.tracer.Clear()
	}
}

// line draws a trace that is no channel's: maths, a reference.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-403, REQ-DSO-404
func (d *HD) line(l *touchui.Line, r image.Rectangle) {
	n := len(l.Low)
	w := d.window()
	span := l.Window[1] - l.Window[0]
	if n == 0 || !(span > 0) || !(w[1] > w[0]) || len(l.High) != 0 && len(l.High) != n {
		return
	}
	ink := hdToken(d.v.Skin, l.Colour)
	if d.v.Run.Stale || l.ID == touchui.GhostID {
		ink = d.pal.older(ink)
	}
	at := func(x int) float64 { // the place in l.Low of the plot's column x
		return (w[0] + float64(x)*(w[1]-w[0])/float64(r.Dx()) - l.Window[0]) / span * float64(n)
	}
	var last [2]int
	joined := false
	for x := range r.Dx() {
		lo, hi, ok := hdLineAt(l, at(x), at(x+1))
		if !ok {
			joined = false
			continue
		}
		y0, y1 := d.fr.LevelY(hi), d.fr.LevelY(lo)
		a, b := y0, y1
		if joined { // it reaches for the column before it
			a, b = min(y0, last[1]), max(y1, last[0])
		}
		last, joined = [2]int{y0, y1}, true
		if l.Dashed && x%14 >= 9 {
			continue
		}
		a, b = min(max(a, r.Min.Y), r.Max.Y-2), min(max(b+1, r.Min.Y+1), r.Max.Y-1)
		vline(d.sf, r.Min.X+x, a, b, ink)
	}
}

// hdLineAt is line l between the places p and q of its columns: their
// extremes, or for a line of points the point there.
// TRLC-LINKS: REQ-DSO-403
func hdLineAt(l *touchui.Line, p, q float64) (lo, hi float64, ok bool) {
	n := len(l.Low)
	if !(p >= 0) || p >= float64(n) {
		return 0, 0, false
	}
	i := int(p)
	if len(l.High) == 0 && q-p <= 1 {
		v := float64(l.Low[i])
		if i+1 < n {
			v += (float64(l.Low[i+1]) - v) * (p - float64(i))
		}
		return v, v, !math.IsNaN(v)
	}
	high := l.High
	if len(high) == 0 {
		high = l.Low
	}
	lo, hi = math.Inf(1), math.Inf(-1)
	for k := i; k < min(max(int(math.Ceil(q)), i+1), n); k++ {
		lo, hi = min(lo, float64(l.Low[k])), max(hi, float64(high[k]))
	}
	return lo, hi, hi >= lo
}

// ---- rulers ----

// hdRulerFace is the face of the rulers' figures.
const hdRulerFace = hdNum10

// hdRung is a number of the level ruler: how many divisions from the ground,
// and its row.
type hdRung struct{ n, y int }

// rungs are the level ruler's numbers for the selected channel, a whole number
// of divisions from its ground each; none where it has no scale. What stands
// at the plot's left edge is left free.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (d *HD) rungs(r image.Rectangle, out []hdRung) []hdRung {
	if ws := d.v.State.Workspace; ws == touchui.Bus || ws == touchui.Measure { // a low plot has no room for them: the tags say where 0 is
		return out
	}
	ch := min(max(d.v.Selected, 0), 3)
	k := &d.v.Channels[ch]
	if !d.v.State.On[ch] || !(k.Scale.V > 0) || math.IsInf(k.Scale.V, 0) || k.Coupling == "GND" || !(math.Abs(k.Ground) < 1000) {
		return out
	}
	step := 1
	for _, step = range [...]int{1, 2, 5} {
		if float64(step)*float64(r.Dy())/8 >= 26 {
			break
		}
	}
	first := int(math.Ceil((-4 - k.Ground) / float64(step)))
	for i := first; i < first+hdRungs; i++ { // eight divisions have nine lines
		at := k.Ground + float64(i*step)
		if !(at <= 4) {
			break
		}
		y := d.fr.LevelY(at)
		if i == 0 || y < r.Min.Y+10 || y > min(d.fr.Plot.Max.Y-hdRulerH-8, r.Max.Y-8) || d.taken(image.Rect(r.Min.X, y-7, r.Min.X+hdRungW, y+7)) {
			continue
		}
		out = append(out, hdRung{i * step, y})
	}
	return out
}

// hdRungs is the most there are, hdRungW the room of one with its tick.
const (
	hdRungs = 9
	hdRungW = 65
)

// hdVolt is the unit of the channels.
const hdVolt = "V"

// levelRuler numbers the left edge for the selected channel, in whole steps of
// its scale from its ground. All have the unit that the largest needs; the
// uppermost says which.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-411
func (d *HD) levelRuler(on *hdPen, r image.Rectangle) {
	var room [hdRungs]hdRung
	ch := min(max(d.v.Selected, 0), 3)
	k := &d.v.Channels[ch]
	l, most := d.rungs(r, room[:0]), 0
	for _, g := range l {
		most = max(most, g.n, -g.n)
	}
	m := hdMake(float64(most)*k.Scale.V, 3)
	exp := min(max(floorDiv(m.exp, 3), -hdOne), len(hdPrefixes)-1-hdOne)
	for i, g := range l {
		v := float64(g.n) * k.Scale.V / pow10(3*exp)
		if k.Invert {
			v = -v
		}
		b := appendNum(d.buf[:0], v, 3)
		if i == len(l)-1 {
			b = append(append(append(b, ' '), hdPrefixes[exp+hdOne]...), hdVolt...)
		}
		if i == len(l)-1 { // the one with the unit is read, whatever runs behind it
			d.rect(image.Rect(r.Min.X+7, g.y-9, r.Min.X+min(11+d.width(hdRulerFace, bstr(b)), hdRungW), g.y+9), d.c(hdPlotBg))
		}
		on.text(r.Min.X+9, on.middle(hdRulerFace, g.y), hdRungW-9, hdRulerFace, d.chc(hdChAxis, ch), bstr(b))
	}
}

// hdFlagKnob is the room that Adjust's mark takes beside a flag.
const hdFlagKnob = 22

// taken reports whether a mark stands in r, drawn there or its place in reach.
// TRLC-LINKS: REQ-DSO-411
func (d *HD) taken(r image.Rectangle) bool {
	if d.posTag().Overlaps(r) {
		return true
	}
	if c := touchui.CutMark(&d.fr, d.grips); c.Overlaps(r) {
		return true
	}
	for k := range d.v.Marks {
		m := &d.v.Marks[k]
		flag := d.flagOf(m)
		if m.Value.ID != "" && d.v.Knobs.Of(m.Value.ID) == touchui.Adjust { // the knob's mark is on a side of it
			flag = image.Rect(flag.Min.X-hdFlagKnob, flag.Min.Y, flag.Max.X+hdFlagKnob, flag.Max.Y)
		}
		if flag.Overlaps(r) {
			return true
		}
	}
	return false
}

// guides draws the lines and ticks that lie under the traces: the ruler's
// ticks, the zeros, the trigger's level, the cursors, and the edge where the
// plot is cut.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402, REQ-DSO-403, REQ-DSO-411
func (d *HD) guides(r image.Rectangle) {
	var room [hdRungs]hdRung
	sel := min(max(d.v.Selected, 0), 3)
	for _, g := range d.rungs(r, room[:0]) {
		hline(d.sf, r.Min.X, r.Min.X+4, g.y, d.chc(hdChAxis, sel))
	}
	for ch := range hdNumbers {
		y := d.fr.LevelY(d.v.Channels[ch].Ground)
		if !d.v.State.On[ch] || y < r.Min.Y || y >= r.Max.Y {
			continue
		}
		d.rect(image.Rect(r.Min.X, y-1, r.Min.X+5, y+1).Intersect(r), d.chc(hdCh, ch))
		if ch == sel && !d.v.State.Print {
			d.rect(image.Rect(r.Min.X, y-13, r.Min.X+2, y+13).Intersect(r), d.chc(hdCh, ch))
		}
	}
	for i := range d.grips {
		g := &d.grips[i]
		if g.ID == touchui.GripLevel && g.At.Y > r.Min.Y && g.At.Y < r.Max.Y {
			d.dashes(r.Min.X, g.At.Y, d.levelX()-2, g.At.Y, d.c(hdTrigLine))
		}
		for k := range d.v.Marks {
			if m := &d.v.Marks[k]; m.ID == g.ID {
				d.cursorLine(m, g, r)
			}
		}
	}
	if !touchui.CutMark(&d.fr, d.grips).Empty() {
		x := r.Max.X - 3
		if d.fr.From > 0 {
			x = r.Min.X
		}
		for y := r.Min.Y; y < r.Max.Y; y += 8 {
			fillRect(d.sf, x, y, 3, min(4, r.Max.Y-y), d.c(hdDim))
		}
	}
}

// hdTimeScale is what the time ruler tells: the time at the plot's left edge
// and the time of a division, both from zero, the trigger, or where the
// trigger is too far away to be told, the plot's middle.
type hdTimeScale struct {
	left, step float64
	round      float64 // from one number to the next: step, but a round one
	exp        int     // the unit is 10^exp seconds
	middle     bool
}

// timeScale works out the time ruler from the time/div that is set and the
// part of the record in sight.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-404
func (d *HD) timeScale() (s hdTimeScale, ok bool) {
	full := d.v.Window[1] - d.v.Window[0]
	from, to := d.fr.Seen()
	w := d.window()
	part := d.timeDiv().V * 10 * (to - from) / full // the time of the whole record
	if !(part > 0) || math.IsInf(part, 0) || !(w[1] > w[0]) {
		return s, false
	}
	divs := float64(d.fr.Plot.Dx()) / d.fr.DivPx
	s.step = part * (w[1] - w[0]) / divs
	s.left = (w[0] - d.v.Trigger.At) * part
	if !(s.step > 1e-18) || !(math.Abs(s.left) < 1e9*s.step) { // no time that a scope can have
		return s, false
	}
	most := max(math.Abs(s.left), math.Abs(s.left+divs*s.step))
	s.exp = 3 * floorDiv(floorLog10(most*(1+1e-9)), 3)
	// the figures of the longest number against the room of a division
	n := d.fr.DivPx / float64(d.width(hdRulerFace, "0"))
	if figures := floorLog10(most) - floorLog10(s.step) + 3; float64(figures+3) > n {
		s.middle, s.left = true, -s.step*divs/2
		s.exp = 3 * floorDiv(floorLog10(-s.left*(1+1e-9)), 3)
	}
	s.exp = min(max(s.exp, -12), 0)
	// a record's window is whole samples: ten divisions are a little more or
	// less. The numbers stay round, and stand where their time is.
	s.round = s.step
	m := pow10(floorLog10(s.step*(1+1e-9)) - 1)
	if r := math.Round(s.step/m) * m; math.Abs(r/s.step-1) < .04 {
		s.round = r
	}
	return s, true
}

// timeRuler numbers the plot's lower edge: a number at every whole time/div
// from the trigger, and the unit at the right.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-404, REQ-DSO-411
func (d *HD) timeRuler(on *hdPen) {
	s, ok := d.timeScale()
	if !ok {
		return
	}
	p, ink := d.fr.Plot, d.c(hdRulerInk)
	y := on.middle(hdRulerFace, p.Max.Y-9)
	b := append(append(d.buf[:0], hdPrefixes[s.exp/3+hdOne]...), 's')
	if s.middle {
		b = append(b, " from the middle"...)
	}
	w := d.width(hdSans10, bstr(b))
	right := p.Max.X - 6
	if d.levelAt() > p.Max.Y-hdRulerH-hdLevelW/2 { // the level's tag stands there
		right = d.levelX() - 4
	}
	d.rect(image.Rect(right-w-3, p.Max.Y-hdRulerH, right+3, p.Max.Y), d.c(hdPlotBg)) // no trace runs through it
	on.right(right, y, w, hdSans10, ink, bstr(b))
	end := right - w - 8
	perPx := s.step / d.fr.DivPx
	unit, dec := pow10(s.exp), max(s.exp-floorLog10(s.round*(1+1e-9))+2, 0)
	first := math.Ceil(s.left/s.round - 1e-6)
	for i := range 12 { // ten divisions have eleven lines
		k := first + float64(i)
		x := p.Min.X + int(min(max((k*s.round-s.left)/perPx, 0), 2*MaxW)+.5)
		if x >= p.Max.X {
			return
		}
		t := bstr(appendNum(d.buf[:0], k*s.round/unit, dec))
		n := d.width(hdRulerFace, t)
		if x-n/2 < p.Min.X+44 || x+n/2 > end {
			continue
		}
		on.mid(x, y, n, hdRulerFace, ink, t)
	}
}

// ---- marks ----

// marks draws what can be dragged, the last in GripsOf's list first: of two at
// one place the first is taken and lies on top. A saved picture has no grips;
// it keeps the grounds and the trigger's lines.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-408, REQ-DSO-411
func (d *HD) marks(on *hdPen) {
	if d.v.State.Print {
		d.printed()
		return
	}
	d.grounds()
	for i := len(d.grips) - 1; i >= 0; i-- {
		g := &d.grips[i]
		switch g.ID {
		case touchui.GripLevel:
			d.levelTag(on, g)
		case touchui.GripPosition:
			d.positionTag(on)
		case touchui.GripDivider: // lies on the list too (lower)
		default:
			for k := range d.v.Marks {
				if m := &d.v.Marks[k]; m.ID == g.ID {
					d.cursor(on, m, g)
				}
			}
		}
	}
}

// hdGround is the mark of a zero, a channel's or that of maths or a reference:
// the row it marks and the row it stands in.
type hdGround struct {
	ch    int // hdNoCh: a line's
	line  *touchui.Line
	at, y int
}

// hdNoCh is no channel's, hdTags how many marks there may be: the channels',
// maths' and two references'.
const (
	hdNoCh = -1
	hdTags = 7
)

// zeros lists the marks of the zeros: the channels' that are on and the lines'
// with a badge.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (d *HD) zeros(l []hdGround) []hdGround {
	for ch := range hdNumbers {
		if d.v.State.On[ch] {
			l = append(l, hdGround{ch: ch, at: d.fr.LevelY(d.v.Channels[ch].Ground)})
		}
	}
	for i := range d.v.Lines {
		if n := &d.v.Lines[i]; n.Badge != "" && len(l) < cap(l) {
			l = append(l, hdGround{ch: hdNoCh, line: n, at: d.fr.LevelY(n.Ground)})
		}
	}
	return l
}

// badge is what a zero's mark says and its colours.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (d *HD) badge(g *hdGround) (word string, fill, ink Color) {
	if g.ch == hdNoCh {
		return g.line.Badge, hdToken(d.v.Skin, g.line.Colour), d.c(hdBadgeInk)
	}
	return hdNumbers[g.ch], d.chc(hdCh, g.ch), d.chc(hdChInk, g.ch)
}

// printed draws the grounds of a saved picture: plain boxes, for nobody can
// drag them. A tick at the plot's edge is at the ground itself.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) printed() {
	const h = 20
	var room [hdTags]hdGround
	p := d.fr.Plot
	l := d.zeros(room[:0])
	for i := range l {
		for k := i; k > 0 && l[k-1].at > l[k].at; k-- {
			l[k-1], l[k] = l[k], l[k-1]
		}
	}
	var rows [hdTags]int
	for i := range l {
		rows[i] = min(max(l[i].at, p.Min.Y+h/2), p.Max.Y-h/2)
	}
	touchui.Apart(rows[:len(l)], h+1, p.Min.Y+h/2, p.Max.Y-h/2)
	for i := range l {
		l[i].y = rows[i]
	}
	for i := range l {
		word, fill, ink := d.badge(&l[i])
		fillRect(d.sf, 0, l[i].y-h/2, 18, h, fill)
		d.mid(9, d.middle(hdSans10B, l[i].y), 18, hdSans10B, ink, word)
	}
}

// tagRow is the row in which touchui.GripsOf has the tag of zero g.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func (d *HD) tagRow(g *hdGround) int {
	for i := range d.grips {
		o := &d.grips[i]
		if g.ch == hdNoCh && o.ID == g.line.ID || g.ch != hdNoCh && o.ID == touchui.TargetsGround[g.ch] {
			return o.Tag
		}
	}
	return min(max(g.at, d.fr.Plot.Min.Y), d.fr.Plot.Max.Y)
}

// grounds draws the zeros' marks: tags in the gutter left of the plot, each
// with a tick at its zero (guides). Tags that would lie on each other stand
// apart, where a finger finds them.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func (d *HD) grounds() {
	var room [hdTags]hdGround
	p, f := d.fr.Plot, d.field()
	tags := d.zeros(room[:0])
	for i := range tags {
		tags[i].y = d.tagRow(&tags[i])
	}
	draw := func(t *hdGround) {
		word, c, ink := d.badge(t)
		d.tag(p.Min.X-1, t.y, hdRight, 19, 27, c)
		d.mid(8, d.middle(hdSans10B, t.y-4), 16, hdSans10B, ink, word)
		zero := 0.
		if t.ch == hdNoCh {
			zero = t.line.Ground
		} else {
			zero = d.v.Channels[t.ch].Ground
		}
		switch y := d.fr.LevelY(zero); {
		case y < f.Min.Y:
			d.triangle(8, t.y+8, 5, hdUp, ink)
		case y >= f.Max.Y:
			d.triangle(8, t.y+8, 5, hdDown, ink)
		default:
			hline(d.sf, 4, 12, t.y+5, ink)
			hline(d.sf, 4, 12, t.y+8, ink)
		}
		if t.ch == hdNoCh {
			return
		}
		switch away := d.v.Channels[t.ch].Away; { // where the trace went
		case away > 0:
			d.triangle(p.Min.X+10, t.y, 6, hdUp, c)
		case away < 0:
			d.triangle(p.Min.X+10, t.y, 6, hdDown, c)
		}
	}
	for _, order := range [3]func(ch int) bool{
		func(ch int) bool { return ch == hdNoCh },
		func(ch int) bool { return ch != hdNoCh && ch != d.v.Selected },
		func(ch int) bool { return ch == d.v.Selected },
	} {
		for i := range tags {
			if order(tags[i].ch) {
				draw(&tags[i])
			}
		}
	}
}

// The level tag's length and width.
const (
	hdLevelL = 22
	hdLevelW = 27
)

// levelX is the column the level's tag points to: at the right edge, clear of
// an open drawer's.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func (d *HD) levelX() int {
	if d.v.State.Drawer {
		return d.fr.Plot.Max.X - hdLevelL - 8
	}
	return d.fr.Plot.Max.X - hdLevelL
}

// levelAt is the row of the level's tag, 0 when there is none.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func (d *HD) levelAt() int {
	for i := range d.grips {
		if d.grips[i].ID == touchui.GripLevel {
			return min(max(d.grips[i].At.Y, d.fr.Plot.Min.Y+hdLevelW/2), d.fr.Plot.Max.Y-hdLevelW/2-1)
		}
	}
	return 0
}

// levelTag draws the tag of the trigger's level.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-405, REQ-DSO-411
func (d *HD) levelTag(on *hdPen, g *touchui.Grip) {
	f, x, y := d.field(), d.levelX(), d.levelAt()
	on.tag(x, y, hdLeft, hdLevelL, hdLevelW, d.c(hdTrig))
	d.mid(x+13, d.middle(hdSans10B, y-4), 14, hdSans10B, d.c(hdBadgeInk), "T")
	switch {
	case g.At.Y <= f.Min.Y:
		d.triangle(x+13, y+8, 5, hdUp, d.c(hdBadgeInk))
	case g.At.Y >= f.Max.Y:
		d.triangle(x+13, y+8, 5, hdDown, d.c(hdBadgeInk))
	default:
		hline(d.sf, x+9, x+17, y+5, d.c(hdBadgeInk))
		hline(d.sf, x+9, x+17, y+8, d.c(hdBadgeInk))
	}
}

// dragged writes the value a finger is changing beside what it moves: right of
// a ground's tag, left of the level's, below the trigger's place. It is where
// the eye is, and the finger is not over it.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-405, REQ-DSO-411
func (d *HD) dragged(on *hdPen) {
	g := &d.v.Drag
	if g.ID == "" || g.Value.ID == "" || d.v.State.Print {
		return
	}
	p := d.fr.Plot
	for i := range d.grips {
		if d.grips[i].ID != g.ID {
			continue
		}
		const w, up, out = 150, 24, 56
		l := d.look(hdNum16, hdToken(d.v.Skin, g.Colour))
		at := d.grips[i].At
		x, y := p.Min.X+out, at.Y+up
		switch {
		case g.ID == touchui.GripLevel:
			x = p.Max.X - out - w
		case g.ID == touchui.GripPosition:
			x, y = at.X+out/2, p.Min.Y+2*up
		case at.X > p.Min.X: // a cursor's flag
			x, y = at.X+out/2, at.Y-2*up
		}
		if y > p.Max.Y-hdRulerH-6 {
			y = at.Y - up/2
		}
		s := d.setting(&g.Value, w, &l)
		if g.ID == touchui.GripLevel || at.X <= p.Min.X {
			x, y = d.clear(x, at.Y, d.valueWidth(&l, s), out)
		}
		if x+d.valueWidth(&l, s) > p.Max.X-4 {
			x = at.X - out/2 - d.valueWidth(&l, s)
		}
		on.value(max(x, p.Min.X+4), y, w, &l, s)
		return
	}
}

// clear is where a value w pixels wide stands about row at beside the mark that a
// finger moves: below the row, or above it, or farther from the plot's edge, the
// first of these places that no trace runs through, else the emptiest.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-411
func (d *HD) clear(x, at, w, step int) (left, base int) {
	const down, up, tall = 24, 12, 15
	p := d.fr.Plot
	if x > (p.Min.X+p.Max.X)/2 {
		step = -step
	}
	least := math.MaxInt
	for i := range 3 {
		for _, y := range [2]int{at + down, at - up} {
			if y > p.Max.Y-hdRulerH-6 || y-tall < p.Min.Y {
				continue
			}
			if n := d.crossed(image.Rect(x+i*step-3, y-tall-1, x+i*step+w+3, y+4)); n < least {
				least, left, base = n, x+i*step, y
			}
			if least == 0 {
				return left, base
			}
		}
	}
	if least == math.MaxInt {
		return x, min(max(at+down, p.Min.Y+tall), p.Max.Y-hdRulerH-6)
	}
	return left, base
}

// crossed is in how many columns of r a trace runs.
// TRLC-LINKS: REQ-DSO-411
func (d *HD) crossed(r image.Rectangle) (n int) {
	f := d.field()
	r = r.Intersect(f)
	for i := range d.traces[:d.drawn] {
		l := &d.tracer.lanes[i]
		if !d.looked || l.y1 < l.y0 {
			continue
		}
		for x := r.Min.X; x < min(r.Max.X, f.Min.X+len(l.top)); x++ {
			if top, bot := f.Min.Y+int(l.top[x-f.Min.X]), f.Min.Y+int(l.bot[x-f.Min.X]); top < r.Max.Y && bot >= r.Min.Y {
				n++
			}
		}
	}
	return n
}

// hdNoWay is no direction.
const hdNoWay = hdLeft + 1

// dashes is a line of dashes, up or across.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) dashes(x0, y0, x1, y1 int, c Color) {
	if y0 == y1 {
		for x := x0; x < x1; x += 8 {
			hline(d.sf, x, min(x+3, x1-1), y0, c)
		}
		return
	}
	for y := y0; y < y1; y += 7 {
		vline(d.sf, x0, y, min(y+3, y1-1), c)
	}
}

// aside is on which side of the plot the record's place part lies, hdNoWay on it.
// TRLC-LINKS: REQ-DSO-404, REQ-DSO-405
func (d *HD) aside(part float64) hdDir {
	switch x := d.fr.TimeX(part, d.window()); {
	case x < d.fr.Plot.Min.X:
		return hdLeft
	case x > d.fr.Plot.Max.X:
		return hdRight
	}
	return hdNoWay
}

// posTag is where the tag of the trigger's place stands: on the plot below its
// upper edge, off it longer, at the side where the trigger is.
// TRLC-LINKS: REQ-DSO-404, REQ-DSO-405
func (d *HD) posTag() image.Rectangle {
	const l, w = 38, 23
	p := d.fr.Plot
	for i := range d.grips {
		if d.grips[i].ID != touchui.GripPosition {
			continue
		}
		switch d.aside(d.v.Trigger.At) {
		case hdLeft:
			return image.Rect(p.Min.X+2, p.Min.Y+2, p.Min.X+2+l, p.Min.Y+2+w)
		case hdRight:
			return image.Rect(p.Max.X-2-l, p.Min.Y+2, p.Max.X-2, p.Min.Y+2+w)
		case hdUp, hdDown, hdNoWay:
		}
		x := min(d.grips[i].At.X, d.fr.Head.Max.X-w/2-1) // whole at the screen's edge
		return hdTagBox(x, p.Min.Y+21, hdDown, 22, w)
	}
	return image.Rectangle{}
}

// positionTag draws the trigger's place in time, hanging from the top edge.
// Off the plot it stands at the edge and points there.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-404, REQ-DSO-405, REQ-DSO-411
func (d *HD) positionTag(on *hdPen) {
	p, r, ink := d.fr.Plot, d.posTag(), d.c(hdBadgeInk)
	if off := d.aside(d.v.Trigger.At); off != hdNoWay {
		tip, x, arrow := r.Min.X, r.Min.X+25, r.Min.X+11
		if off == hdRight {
			tip, x, arrow = r.Max.X-1, r.Max.X-26, r.Max.X-12
		}
		y := (r.Min.Y + r.Max.Y) / 2
		on.tag(tip, y, off, r.Dx(), r.Dy(), d.c(hdTrig))
		d.mid(x, d.middle(hdSans10B, y), 16, hdSans10B, ink, "T")
		d.triangle(arrow, y, 4, off, ink)
		return
	}
	x := (r.Min.X + r.Max.X) / 2
	on.tag(x, p.Min.Y+21, hdDown, 22, 23, d.c(hdTrig))
	d.mid(x, d.middle(hdSans10B, p.Min.Y+8), 16, hdSans10B, ink, "T")
}

// A cursor's flag: its length and width.
const (
	hdFlagL = 30
	hdFlagW = 25
)

// flagOf is the flag of a mark that can be dragged: a time's at the plot's
// foot above the ruler, a level's left of the trigger's column.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func (d *HD) flagOf(m *touchui.Mark) image.Rectangle {
	for i := range d.grips {
		if m.ID == "" || d.grips[i].ID != m.ID {
			continue
		}
		p, at := d.fr.Plot, d.grips[i].At
		if m.Axis == touchui.LevelAxis {
			y := min(max(at.Y, p.Min.Y+hdFlagW/2), p.Max.Y-hdRulerH-hdFlagW/2-1)
			x := min(max(at.X-48, p.Min.X), p.Max.X-hdFlagL)
			return image.Rect(x, y-hdFlagW/2, x+hdFlagL, y-hdFlagW/2+hdFlagW)
		}
		x := min(max(at.X, p.Min.X+hdFlagW/2), p.Max.X-hdFlagW/2-1)
		return image.Rect(x-hdFlagW/2, at.Y-34, x-hdFlagW/2+hdFlagW, at.Y-34+hdFlagL)
	}
	return image.Rectangle{}
}

// cursorLine draws the dashed line of a mark that can be dragged, across the
// plot and up to its flag. There is none where it lies off the plot.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func (d *HD) cursorLine(m *touchui.Mark, g *touchui.Grip, r image.Rectangle) {
	c, flag := hdToken(d.v.Skin, m.Colour), d.flagOf(m)
	if m.Axis != touchui.LevelAxis {
		if d.aside(m.From[0]) == hdNoWay {
			d.dashes(min(g.At.X, r.Max.X-1), r.Min.Y+24, min(g.At.X, r.Max.X-1), flag.Min.Y-1, c)
		}
		return
	}
	if y := g.At.Y; y > r.Min.Y && y < r.Max.Y {
		d.dashes(r.Min.X, y, flag.Min.X-2, y, c)
		d.dashes(flag.Max.X+2, y, r.Max.X, y, c)
	}
}

// cursor draws the flag of a mark that can be dragged, with its letter: at the
// foot for a time, among the traces for a level.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-408, REQ-DSO-411
func (d *HD) cursor(on *hdPen, m *touchui.Mark, g *touchui.Grip) {
	c, ink, f, r := hdToken(d.v.Skin, m.Colour), d.c(hdAccentInk), d.field(), d.flagOf(m)
	x, y := r.Min.X+hdFlagW/2, r.Min.Y+hdFlagW/2
	if m.Axis == touchui.LevelAxis {
		on.tag(r.Min.X, y, hdLeft, hdFlagL, hdFlagW, c)
		d.mid(r.Min.X+14, d.middle(hdSans10B, y), 14, hdSans10B, ink, m.Text)
		switch {
		case g.At.Y <= f.Min.Y:
			d.triangle(r.Min.X+24, y, 4, hdUp, ink)
		case g.At.Y >= f.Max.Y:
			d.triangle(r.Min.X+24, y, 4, hdDown, ink)
		default:
			vline(d.sf, r.Min.X+25, y-5, y+5, ink)
		}
		d.markKnob(on, m, r.Min.X-13, y)
		return
	}
	on.tag(x, r.Min.Y, hdUp, hdFlagL, hdFlagW, c)
	d.mid(x, d.middle(hdSans10B, r.Min.Y+17), 16, hdSans10B, ink, m.Text)
	if off := d.aside(m.From[0]); off != hdNoWay {
		d.triangle(x, r.Min.Y+26, 4, off, ink)
	} else {
		hline(d.sf, x-5, x+5, r.Min.Y+26, ink)
	}
	at := x + 25
	if at > d.fr.Plot.Max.X-hdKnobR-2 || d.covers(m, at, r.Min.Y+19) && !d.covers(m, x-25, r.Min.Y+19) && x-25 > d.fr.Plot.Min.X+hdKnobR {
		at = x - 25
	}
	d.markKnob(on, m, at, r.Min.Y+19)
}

// covers reports whether a knob's mark about (x, y) would lie on the flag of
// another mark than m.
// TRLC-LINKS: REQ-DSO-408
func (d *HD) covers(m *touchui.Mark, x, y int) bool {
	at := image.Rect(x-hdKnobR-1, y-hdKnobR-1, x+hdKnobR+2, y+hdKnobR+2)
	for k := range d.v.Marks {
		if o := &d.v.Marks[k]; o.ID != m.ID && d.flagOf(o).Overlaps(at) {
			return true
		}
	}
	return false
}

// markKnob draws Adjust's mark beside the flag that it moves.
// TRLC-LINKS: REQ-DSO-408
func (d *HD) markKnob(on *hdPen, m *touchui.Mark, x, y int) {
	if d.v.Knobs.Of(m.Value.ID) == touchui.Adjust && m.Value.ID != "" {
		on.knob(x, y, hdTurnA, d.c(hdFg), d.c(hdPlotBg))
	}
}

// ---- the still plot ----

// hdHidden is what the cut mark says.
const hdHidden = "2 div hidden"

// cutMark says that a part of the ten divisions is hidden, where
// touchui.CutMark has it; guides draws the edge.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-411
func (d *HD) cutMark(on *hdPen) {
	r := touchui.CutMark(&d.fr, d.grips)
	if r.Empty() || r.Overlaps(touchui.NoticeRest(&d.fr, &d.v.Notice)) { // a long notice stands there for now
		return
	}
	way := hdRight
	if d.fr.From > 0 {
		way = hdLeft
	}
	ink, y := d.c(hdFg), (r.Min.Y+r.Max.Y)/2
	const arrow = 14 // the arrow's middle from the edge it points to
	at := r.Max.X - arrow
	left := r.Min.X + 4
	if way == hdLeft {
		at, left = r.Min.X+arrow, r.Min.X+26
	}
	ring := *on
	for _, o := range [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
		ring.chevron(at+o[0], y+o[1], 5, way, d.c(hdPlotBg))
	}
	on.chevron(at, y, 5, way, ink)
	hdSeen("cut", r.Min.X, r.Min.Y, r.Dx(), r.Dy())
	on.text(left, on.middle(hdSans10B, y), r.Dx()-30, hdSans10B, ink, hdHidden)
}

// ---- the first run ----

// firstRun says what to do when there is no signal yet.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-411
func (d *HD) firstRun(on *hdPen, f image.Rectangle) {
	if !d.v.FirstRun {
		return
	}
	r := touchui.FirstKey(&d.fr)
	x, room := (r.Min.X+r.Max.X)/2, f.Dx()-160
	on.mid(x, r.Min.Y-50, room, hdSans14B, d.c(hdFg), "No signal yet")
	ch := 0
	for ch < 3 && !d.v.State.On[ch] {
		ch++
	}
	b := append(append(append(d.buf[:0], "Connect a probe to channel "...), hdNumbers[ch]...), ", then"...)
	on.mid(x, r.Min.Y-20, room, hdSans12, d.c(hdDim), bstr(b))
	d.cutBox(r.Min.X, r.Min.Y, r.Dx(), r.Dy(), 0, d.c(hdChosen))
	d.mid(x, d.middle(hdSans14B, (r.Min.Y+r.Max.Y)/2), r.Dx()-10, hdSans14B, d.c(hdChosenInk), "Auto setup")
	on.mid(x, r.Max.Y+27, room, hdSans10, d.c(hdDim), "This goes away with the first signal.")
}

// ---- the zoom's bar ----

// zoomBar draws the bar between overview and plot: the time/div of the zoomed
// plot with the mark of its knob, that of the overview, and the keys.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-404, REQ-DSO-408
func (d *HD) zoomBar() {
	r := d.fr.Bar
	base := (r.Min.Y+r.Max.Y)/2 + 7
	less, factor, more, off := touchui.BarKeys(&d.fr)
	x := d.fr.Plot.Min.X + 6
	if d.knobOf(d.v.Factor.ID, x+14, base-6, d.c(hdDock)) {
		x += 36
	}
	x = d.perDiv(x, base, 130, hdNum14, &d.v.Time.Zoomed) + 28
	b := append(d.buf[:0], "Overview "...)
	b = append(appendHDValue(b, &d.v.Time.Div, d.v.Time.Div.Digits), "/div"...)
	if dl := &d.v.Time.Delay; dl.ID != "" { // the head has the zoom's words in its place
		at := len(b)
		b = append(b, ", delay "...)
		if dl.V > 0 {
			b = append(b, '+')
		}
		if b = appendHDValue(b, dl, dl.Digits); d.width(hdSans10, bstr(b)) > less.Min.X-x-8 {
			b = b[:at]
		}
	}
	if room := less.Min.X - x - 8; d.width(hdSans10, bstr(b)) <= room { // the head says it too
		d.text(x, base-1, room, hdSans10, d.c(hdDim), bstr(b))
	}
	mid := func(r image.Rectangle) int { return (r.Min.X + r.Max.X) / 2 }
	y := (r.Min.Y + r.Max.Y) / 2
	fillRect(d.sf, mid(less)-8, y-1, 16, 3, d.c(hdFg))
	fillRect(d.sf, mid(more)-8, y-1, 16, 3, d.c(hdFg))
	fillRect(d.sf, mid(more)-1, y-8, 3, 16, d.c(hdFg))
	l := d.look(hdNum16, d.c(hdFg))
	s := d.setting(&d.v.Factor, factor.Dx(), &l)
	d.value(mid(factor)-d.valueWidth(&l, s)/2, base+1, factor.Dx(), &l, s)
	d.boxed(off.Inset(4), d.c(hdHair))
	d.mid(mid(off), base-1, off.Dx()-10, hdSans10, d.c(hdFg), "Off")
}

// boxed draws a thin line around r.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) boxed(r image.Rectangle, c Color) {
	hline(d.sf, r.Min.X, r.Max.X-1, r.Min.Y, c)
	hline(d.sf, r.Min.X, r.Max.X-1, r.Max.Y-1, c)
	vline(d.sf, r.Min.X, r.Min.Y, r.Max.Y-1, c)
	vline(d.sf, r.Max.X-1, r.Min.Y, r.Max.Y-1, c)
}

// ---- the zoom's overview ----

// overview draws the whole window above the zoomed plot, with the part that
// is zoomed framed and its two grips.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-404, REQ-DSO-405
func (d *HD) overview(f *sample.Frame) {
	r := d.fr.Overview
	col := func(part float64) int { // as touchui.GripsOf has it
		full := d.v.Window[1] - d.v.Window[0]
		if !(full > 0) {
			return r.Min.X
		}
		return min(max(r.Min.X+int((part-d.v.Window[0])/full*float64(r.Dx())+.5), r.Min.X), r.Max.X)
	}
	a, b := col(d.v.Zoomed[0]), col(d.v.Zoomed[1])
	d.rect(image.Rect(a, r.Min.Y, b, r.Max.Y), blend(d.c(hdPlotBg), d.c(hdAccent), 3))
	if n := recordLen(f); n > 0 && d.drawn > 0 {
		if at, part := hdRecordIn(r, d.v.Window); !at.Empty() {
			for i := range d.traces[:d.drawn] {
				d.traces[i].Halo = 0
			}
			p := HDPlot{R: at, Traces: d.traces[:d.drawn], Seq: f.Seq, Flags: f.Flags, Ground: d.c(hdPlotBg)}
			p.SetWindow(n, part)
			d.top.Draw(d.sf, &p)
		}
	}
	ac, ink := d.c(hdAccent), d.c(hdAccentInk)
	fillRect(d.sf, min(max(a-1, r.Min.X), r.Max.X-2), r.Min.Y, 2, r.Dy(), ac)
	fillRect(d.sf, min(max(b-1, r.Min.X), r.Max.X-2), r.Min.Y, 2, r.Dy(), ac)
	const l, w = 24, 35
	for i := range d.grips {
		g := &d.grips[i]
		switch g.ID {
		case touchui.GripZoomFrom:
			tip := max(a, r.Min.X+l)
			d.tag(tip, g.At.Y, hdRight, l, w, ac)
			d.gripBars(tip-15, g.At.Y, false, ink)
		case touchui.GripZoomTo:
			tip := min(b, r.Max.X-l)
			d.tag(tip, g.At.Y, hdLeft, l, w, ac)
			d.gripBars(tip+14, g.At.Y, false, ink)
		}
	}
	hdSeen("zoom.window", a, r.Min.Y, b-a, r.Dy())
}
