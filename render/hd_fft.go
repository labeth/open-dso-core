// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"math"
	"strconv"

	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The FFT workspace: the record in a strip, a bar that says what was made of
// it, the spectrum with its two scales, the peaks' names and the markers, and
// the table of the peaks. Where a frequency and a level stand is
// touchui.FreqAxis's and Frame.SpecY's.

// spectrum draws the FFT's plot. In Focus and in a saved picture there is no
// bar: what it says stands on the plot.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-411
func (d *HD) spectrum() {
	x, r := &d.v.FFT, d.fr.SpecField()
	on := d.on(d.c(hdPlotBg))
	if x.Empty != "" {
		m := d.fr.Plot.Min.Add(d.fr.Plot.Max).Div(2)
		on.mid(m.X, m.Y, r.Dx()-40, hdSans14B, d.c(hdFg), x.Empty)
		return
	}
	ax := d.v.FreqAxis()
	if !(ax.High > ax.Low) || !(x.PerDiv.V > 0) {
		return
	}
	var room [hdFreqTicks]hdFreqTick
	ticks := d.freqTicks(ax, room[:0])
	d.specGrid(r, ticks)
	for i := range d.grips { // under the spectrum
		if m := d.specMarkOf(&d.grips[i]); m != nil {
			d.specLine(m, &d.grips[i], r)
		}
	}
	if d.v.State.Print {
		d.printedMarks(&on, r)
	}
	d.levels(r)
	d.levelScale(&on, r)
	d.freqRuler(&on, ax, ticks)
	d.peakNames(&on, ax, r)
	if x.Hint != "" {
		on.mid((r.Min.X+r.Max.X)/2, r.Min.Y+r.Dy()*3/4, r.Dx()-40, hdSans14B, d.c(hdFg), x.Hint)
	}
	for i := len(d.grips) - 1; i >= 0; i-- {
		if m := d.specMarkOf(&d.grips[i]); m != nil {
			d.specFlag(&on, m, &d.grips[i])
		}
	}
	d.dragged(&on)
	if b := d.captionBox(r); !b.Empty() {
		on.right(b.Max.X, b.Max.Y-4, b.Dx(), hdSans10, d.c(hdDim), bstr(d.appendCaption(d.buf[:0])))
	}
}

// levels draws the spectrum: a line, and below it a glow that ends soon.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-403, REQ-DSO-416
func (d *HD) levels(r image.Rectangle) {
	l, n, w := d.v.FFT.Levels, len(d.v.FFT.Levels), r.Dx()
	if n == 0 || w <= 0 {
		return
	}
	bg, ink := d.c(hdPlotBg), d.chc(hdCh, d.v.FFT.Source)
	if d.v.Run.Stale {
		ink = blend(bg, ink, 6)
	}
	const steps, high = 3, 9 // the glow's, and the height of one
	var glow [steps]Color
	for i := range glow {
		glow[i] = blend(bg, ink, uint32(5-2*i))
	}
	scale, last := float32(r.Dy())/touchui.SpecDivs, 0
	for x := range w {
		a := x * n / w
		v := l[a]
		for _, more := range l[a+1 : max((x+1)*n/w, a+1)] {
			v = max(v, more)
		}
		y := r.Min.Y + int(min(max(-v*scale, 0), float32(r.Dy()-1))+.5)
		y = min(y, r.Max.Y-1)
		if x == 0 {
			last = y
		}
		low := max(y, last)
		vline(d.sf, r.Min.X+x, min(y, last), low, ink)
		for i := range glow {
			from := low + 1 + i*high
			if from >= r.Max.Y {
				break
			}
			vline(d.sf, r.Min.X+x, from, min(from+high-1, r.Max.Y-1), glow[i])
		}
		last = y
	}
}

// ---- the scales ----

// hdFreqTick is a frequency of the ruler; named: it has a number.
type hdFreqTick struct {
	hz    float64
	x     int
	named bool
}

// hdFreqTicks is the most there are: nine a decade over six of them.
const hdFreqTicks = 64

// freqTicks are the ruler's frequencies: whole steps, on a logarithmic axis of
// more than a decade 1 to 9 of each with a number at the 1, and where there is
// room at 2 and 5.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (d *HD) freqTicks(ax touchui.FreqAxis, out []hdFreqTick) []hdFreqTick {
	p := d.fr.Plot
	put := func(hz float64, named bool) {
		if at := ax.Part(hz); len(out) < cap(out) && at > -1e-9 && at < 1+1e-9 {
			out = append(out, hdFreqTick{hz, p.Min.X + int(at*float64(p.Dx())+.5), named})
		}
	}
	if ax.Log && ax.High/ax.Low > 10 {
		decade := float64(p.Dx()) / math.Log10(ax.High/ax.Low)
		for e := floorLog10(ax.Low); e <= floorLog10(ax.High)+1; e++ {
			for k := 1; k <= 9; k++ {
				if decade < 60 && k > 1 {
					break
				}
				put(float64(k)*pow10(e), k == 1 || decade >= 230 && (k == 2 || k == 5))
			}
		}
		return out
	}
	step := d.freqStep(ax)
	first := math.Ceil(ax.Low/step - 1e-6)
	for i := range hdFreqTicks {
		hz := (first + float64(i)) * step
		if hz > ax.High+step*1e-6 {
			break
		}
		put(hz, true)
	}
	return out
}

// freqStep is the least round step that gives each number of the ruler room.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (d *HD) freqStep(ax touchui.FreqAxis) float64 {
	span, w := ax.High-ax.Low, float64(d.fr.Plot.Dx())
	digit := float64(d.width(hdRulerFace, "0"))
	for e := floorLog10(span) - 2; ; e++ {
		for _, k := range [...]float64{1, 2, 5} {
			step := k * pow10(e)
			px := step / span * w
			if ax.Log { // it is narrowest at the high end
				px = (1 - ax.Part(ax.High-step)) * w
			}
			// a number has the figures from the unit's to the step's
			unit := 3 * floorDiv(floorLog10(ax.High), 3)
			figures := max(floorLog10(ax.High)-unit+1, 1) + max(unit-e, 0) + 3
			if px >= 48 && px >= float64(figures)*digit || step >= span {
				return step
			}
		}
	}
}

// specGrid is the spectrum's graticule: dots at each division of level and at
// each frequency of the ruler.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402
func (d *HD) specGrid(r image.Rectangle, ticks []hdFreqTick) {
	dot, cross := d.c(hdGrid), d.c(hdGridCross)
	for i := 1; i < touchui.SpecDivs; i++ {
		y := d.fr.SpecY(float64(-i))
		for x := r.Min.X + 8; x < r.Max.X; x += 8 {
			d.sf.SetPixel(x, y, dot)
		}
	}
	for _, t := range ticks {
		if t.x <= r.Min.X || t.x >= r.Max.X {
			continue
		}
		c := dot
		if t.named {
			c = cross
		}
		for y := r.Min.Y + 4; y < r.Max.Y; y += 8 {
			d.sf.SetPixel(t.x, y, c)
		}
	}
}

// hdLevelUnit is the spectrum's unit and what it is relative to.
const hdLevelUnit = "dBV, 0 is 1 V rms"

// levelScale numbers the left edge in dBV.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-411
func (d *HD) levelScale(on *hdPen, r image.Rectangle) {
	x := &d.v.FFT
	for i := 1; i < touchui.SpecDivs; i++ {
		y := d.fr.SpecY(float64(-i))
		hline(d.sf, r.Min.X, r.Min.X+4, y, d.c(hdRulerInk))
		if d.specTaken(image.Rect(r.Min.X, y-7, r.Min.X+48, y+7)) {
			continue
		}
		on.text(r.Min.X+9, on.middle(hdRulerFace, y), hdRungW-9, hdRulerFace, d.c(hdRulerInk), bstr(appendNum(d.buf[:0], x.Top.V-float64(i)*x.PerDiv.V, 1)))
	}
	at := d.unitBox(r)
	on.text(at.Min.X, at.Min.Y+16, at.Dx(), hdSans10, d.c(hdDim), hdLevelUnit)
}

// unitBox is where the scale's unit stands: at the top left, right of a flag
// that is there.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-411
func (d *HD) unitBox(r image.Rectangle) image.Rectangle {
	w := d.width(hdSans10, hdLevelUnit)
	b := image.Rect(r.Min.X+9, r.Min.Y, r.Min.X+9+w, r.Min.Y+20)
	const step = 16
	for b.Max.X+step < r.Max.X && d.specTaken(image.Rect(b.Min.X-2*hdKnobR-8, b.Min.Y, b.Max.X, b.Max.Y)) { // and of its knob
		b = b.Add(image.Pt(step, 0))
	}
	return b
}

// freqRuler numbers the lower edge. A logarithmic axis has each number with its
// own unit; the other's unit stands at the right.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-411
func (d *HD) freqRuler(on *hdPen, ax touchui.FreqAxis, ticks []hdFreqTick) {
	p, ink := d.fr.Plot, d.c(hdRulerInk)
	y := on.middle(hdRulerFace, p.Max.Y-9)
	own := ax.Log && ax.High/ax.Low > 10
	exp := min(max(3*floorDiv(floorLog10(ax.High*(1+1e-9)), 3), 0), 9)
	end, dec := p.Max.X-4, 0
	if !own {
		b := append(append(d.buf[:0], hdPrefixes[exp/3+hdOne]...), "Hz"...)
		w := d.width(hdSans10, bstr(b))
		on.right(p.Max.X-6, y, w, hdSans10, ink, bstr(b))
		end -= w + 8
		if len(ticks) > 1 {
			dec = max(exp-floorLog10((ticks[1].hz-ticks[0].hz)*(1+1e-9)), 0)
		}
	}
	free := p.Min.X
	for _, t := range ticks {
		if !t.named {
			continue
		}
		var s string
		face := hdRulerFace
		if own {
			e := min(max(3*floorDiv(floorLog10(t.hz*(1+1e-9)), 3), -3), 9)
			b := append(appendNum(d.buf[:0], t.hz/pow10(e), 0), ' ')
			s, face = bstr(append(append(b, hdPrefixes[e/3+hdOne]...), "Hz"...)), hdSans10
		} else {
			s = bstr(appendNum(d.buf[:0], t.hz/pow10(exp), dec))
		}
		w := d.width(face, s)
		at := max(t.x, p.Min.X+w/2+3)
		if at-w/2 < free || at+w/2 > end || at-t.x > 12 {
			continue
		}
		on.mid(at, y, w, face, ink, s)
		free = at + w/2 + 8
	}
}

// ---- peaks and markers ----

// specMarkOf is the mark that a grip moves, nil when it is another thing's.
// TRLC-LINKS: REQ-DSO-405
func (d *HD) specMarkOf(g *touchui.Grip) *touchui.Mark {
	for i := range d.v.Marks {
		if m := &d.v.Marks[i]; m.ID != "" && m.ID == g.ID {
			return m
		}
	}
	return nil
}

// specBox is a marker's flag: above the level that it marks.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func (d *HD) specBox(m *touchui.Mark, g *touchui.Grip) image.Rectangle {
	r := d.fr.SpecField()
	w := max(hdFlagW, d.width(hdSans10B, m.Text)+10) | 1
	x := min(max(g.At.X, r.Min.X+w/2), r.Max.X-w/2-1)
	y := max(g.At.Y-6, r.Min.Y+hdFlagL)
	return hdTagBox(x, y, hdDown, hdFlagL, w)
}

// specTaken reports whether a marker's flag stands in r.
// TRLC-LINKS: REQ-DSO-411
func (d *HD) specTaken(r image.Rectangle) bool {
	for i := range d.grips {
		if m := d.specMarkOf(&d.grips[i]); m != nil && d.specBox(m, &d.grips[i]).Overlaps(r) {
			return true
		}
	}
	return false
}

// specLine is a marker's line, from its flag down.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func (d *HD) specLine(m *touchui.Mark, g *touchui.Grip, r image.Rectangle) {
	if m.From[0] < 0 || m.From[0] > 1 {
		return
	}
	d.dashes(min(g.At.X, r.Max.X-1), d.specBox(m, g).Max.Y, min(g.At.X, r.Max.X-1), r.Max.Y, hdToken(d.v.Skin, m.Colour))
}

// specFlag draws a marker's flag with the name of its peak; off the axis with
// an arrow to the side where its frequency is.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-408, REQ-DSO-411
func (d *HD) specFlag(on *hdPen, m *touchui.Mark, g *touchui.Grip) {
	b, ink := d.specBox(m, g), d.c(hdAccentInk)
	x := (b.Min.X + b.Max.X) / 2
	on.tag(x, b.Max.Y-1, hdDown, hdFlagL, b.Dx(), hdToken(d.v.Skin, m.Colour))
	d.mid(x, d.middle(hdSans10B, b.Min.Y+11), b.Dx()-4, hdSans10B, ink, m.Text)
	switch {
	case m.From[0] < 0:
		d.triangle(x, b.Max.Y-8, 3, hdLeft, ink)
	case m.From[0] > 1:
		d.triangle(x, b.Max.Y-8, 3, hdRight, ink)
	}
	at := b.Max.X + hdKnobR + 4
	if at+hdKnobR+2 > d.fr.Plot.Max.X {
		at = b.Min.X - hdKnobR - 5
	}
	if m.Active {
		d.markKnob(on, m, at, b.Min.Y+hdFlagL/2)
	}
}

// peakNames writes each peak's name above it, the greatest first: one that has
// no room is in the table. The marker's flag has the name of its own.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-411
func (d *HD) peakNames(on *hdPen, ax touchui.FreqAxis, r image.Rectangle) {
	x := &d.v.FFT
	var room [16]image.Rectangle
	stand := append(room[:0], image.Rect(r.Min.X, r.Min.Y, r.Min.X+36, r.Max.Y)) // the scale's figures
	stand = append(stand, d.unitBox(r), d.captionBox(r))
next:
	for i := range x.Peaks {
		p := &x.Peaks[i]
		at := ax.Part(p.Frequency.V)
		if i == x.Chosen-1 && !d.v.State.Print || at < 0 || at > 1 || len(stand) == cap(stand) {
			continue
		}
		w := d.width(hdSans10B, p.Name)
		cx := min(max(r.Min.X+int(at*float64(r.Dx())+.5), r.Min.X+w/2+2), r.Max.X-w/2-3)
		y := max(d.fr.SpecY((p.Level.V-x.Top.V)/x.PerDiv.V)-6, r.Min.Y+14)
		b := image.Rect(cx-w/2-2, y-13, cx+w/2+3, y+3)
		if d.specTaken(b) {
			continue
		}
		for _, o := range stand {
			if o.Overlaps(b) {
				continue next
			}
		}
		stand = append(stand, b)
		on.mid(cx, y, w, hdSans10B, d.c(hdFg), p.Name)
	}
}

// ---- what was made of the record ----

// appendSpan appends the part of the axis in sight: "Span 10 MHz", with its
// centre when that is not the whole; a logarithmic axis from end to end.
// TRLC-LINKS: REQ-DSO-403
func (d *HD) appendSpan(b []byte) []byte {
	x, ax := &d.v.FFT, d.v.FreqAxis()
	if ax.Log {
		lo, hi := x.Span, x.Span
		lo.V, hi.V = ax.Low, ax.High
		b = append(appendHDTrimmed(b, &lo, 3), " to "...)
		return appendHDTrimmed(b, &hi, 4)
	}
	b = appendHDTrimmed(append(b, "Span "...), &x.Span, x.Span.Digits)
	if ax.Low > x.Span.V*1e-6 {
		b = appendHDTrimmed(append(b, ", centre "...), &x.Centre, x.Centre.Digits)
	}
	return b
}

// appendWindow appends the window and its resolution: "Hann, RBW 1.83 kHz".
// TRLC-LINKS: REQ-DSO-403
func (d *HD) appendWindow(b []byte) []byte {
	m := d.v.SpecMark(touchui.SpecWindow)
	if m == nil {
		return b
	}
	return appendHDValue(append(append(b, m.Text...), ", RBW "...), &m.Value, 3)
}

// appendCaption appends what the bar says of the spectrum.
// TRLC-LINKS: REQ-DSO-403
func (d *HD) appendCaption(b []byte) []byte {
	return d.appendWindow(append(d.appendSpan(b), ", "...))
}

// captionBox is where the bar's words stand on the plot in Focus and in a saved
// picture, which have no bar: at the top right, below a flag that is there.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-411
func (d *HD) captionBox(r image.Rectangle) image.Rectangle {
	if !d.fr.Bar.Empty() {
		return image.Rectangle{}
	}
	w := d.width(hdSans10, bstr(d.appendCaption(d.buf[:0])))
	b := image.Rect(r.Max.X-8-w, r.Min.Y+2, r.Max.X-8, r.Min.Y+20)
	if d.v.Notice.ID != "" && b.Overlaps(d.fr.Notice) {
		b = b.Add(image.Pt(0, d.fr.Notice.Max.Y+2-b.Min.Y))
	}
	for b.Max.Y < r.Min.Y+90 && d.specTaken(b) {
		b = b.Add(image.Pt(0, 18))
	}
	return b
}

// printedMarks draws the markers of a saved picture: a line up to the level,
// and the marker's letter where it stands on no peak, which has its name.
// Nobody can drag them: they have no flag.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (d *HD) printedMarks(on *hdPen, r image.Rectangle) {
	for i := range d.v.Marks {
		m := &d.v.Marks[i]
		if m.ID == "" || !(m.From[0] >= 0 && m.From[0] <= 1) {
			continue
		}
		x, y := r.Min.X+int(m.From[0]*float64(r.Dx()-1)+.5), d.fr.SpecY(m.From[1])
		d.dashes(x, y, x, r.Max.Y, hdToken(d.v.Skin, m.Colour))
		if len(m.Text) == 1 {
			on.mid(min(max(x, r.Min.X+10), r.Max.X-10), max(y-6, r.Min.Y+14), 18, hdSans10B, hdToken(d.v.Skin, m.Colour), m.Text)
		}
	}
}

// specBar draws the bar between the record and its spectrum: how much of the
// record the strip shows, the span with the mark of its knob, and the window.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-408
func (d *HD) specBar() {
	r, x := d.fr.Bar, &d.v.FFT
	base := d.middle(hdSans10, (r.Min.Y+r.Max.Y)/2)
	left, right := d.fr.Plot.Min.X+4, r.Max.X-6
	if x.Empty != "" {
		d.specTime(left, base, right-left)
		return
	}
	b := d.appendWindow(d.buf[:0])
	w := d.width(hdSans10, bstr(b))
	d.right(right, base, w, hdSans10, d.c(hdDim), bstr(b))
	right -= w + 12
	left = d.specTime(left, base, right-left) + 12
	b = d.appendSpan(d.buf[:0])
	w = min(d.width(hdSans10B, bstr(b)), right-left)
	at := min(max((r.Min.X+r.Max.X-w)/2, left), right-w)
	knob := 2*hdKnobReach + 6
	if at-knob >= left && d.knobOf(x.Span.ID, at-hdKnobReach-6, (r.Min.Y+r.Max.Y)/2, d.c(hdDock)) {
		b = d.appendSpan(d.buf[:0])
	}
	d.text(at, base, right-at, hdSans10B, d.c(hdFg), bstr(b))
}

// specTime says how much of the record's time the strip shows, from column x
// on, in room pixels, and returns the column after it.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-404
func (d *HD) specTime(x, y, room int) int {
	w := d.v.Window[1] - d.v.Window[0]
	from, to := d.fr.Seen()
	shown := d.v.Time.Div
	shown.V *= 10 * (to - from)
	if !(w > 0) || !(shown.V > 0) {
		return x
	}
	b := appendHDTrimmed(append(d.buf[:0], "Time "...), &shown, 3)
	if all := shown; w < .995 {
		all.V = shown.V / w
		b = appendHDTrimmed(append(b, " of "...), &all, 3)
	}
	if d.width(hdSans10, bstr(b)) > room/2 {
		return x
	}
	return d.text(x, y, room, hdSans10, d.c(hdDim), bstr(b))
}

// specStrip draws the source's trace in the strip above the bar.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402, REQ-DSO-404
func (d *HD) specStrip(f *sample.Frame) {
	r, src := d.fr.Overview, min(max(d.v.FFT.Source, 0), 3)
	n := recordLen(f)
	if n == 0 || !d.v.State.On[src] {
		return
	}
	d.takeTraces(f)
	defer func() { d.drawn = 0 }() // they are not the plot's
	at, part := hdRecordIn(r, d.v.Window)
	if at.Empty() {
		return
	}
	for i := range d.drawn {
		if d.order[i] != src {
			continue
		}
		d.traces[i].Halo = 0
		d.centre(&d.traces[i], src)
		p := HDPlot{R: at, Traces: d.traces[i : i+1], Seq: f.Seq, Flags: f.Flags, Ground: d.c(hdPlotBg)}
		p.SetWindow(n, part)
		d.top.Draw(d.sf, &p)
	}
}

// centre places a trace of channel ch in the middle of the strip and as large as
// it has room for: the strip shows what the record holds, and no level.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-404
func (d *HD) centre(t *HDTrace, ch int) {
	const high, most = 6.5, 8 // divisions of the eight that it fills, and times at the most
	for i := range d.v.Memory.Strip {
		s := &d.v.Memory.Strip[i]
		if !s.On || s.Ch != ch {
			continue
		}
		lo, hi := math.Inf(1), math.Inf(-1)
		for k := range s.Low {
			lo, hi = min(lo, float64(s.Low[k])), max(hi, float64(s.High[k]))
		}
		if !(hi >= lo) || math.IsInf(hi-lo, 0) {
			return
		}
		z := min(high/max(hi-lo, high/most), most)
		t.Zoom, t.Shift = t.Zoom*z, (t.Shift-(lo+hi)/2)*z
		return
	}
}

// ---- the table ----

// appendTenth appends a level with its one decimal, which all of a column have;
// zero has no sign.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-410
func appendTenth(b []byte, v float64) []byte {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return append(b, hdNoValue...)
	}
	v = math.Round(v*10) / 10
	if v < 0 {
		b, v = append(b, "−"...), -v
	}
	return strconv.AppendFloat(b, v+0, 'f', 1, 64)
}

// peakTable draws the peaks in the drawer's first rows: names, frequencies and
// levels, the marker's chosen, and below them the distortion.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-410
func (d *HD) peakTable() {
	r := touchui.PeakTable(&d.fr, d.v)
	if r.Empty() {
		return
	}
	x := &d.v.FFT
	const name, hz = 46, 86 // the columns of names and of frequencies
	left, right := r.Min.X+6, r.Max.X-10
	y := r.Min.Y + 17
	if len(x.Peaks) == 0 {
		word := "No tone found"
		if x.Empty != "" {
			word = "No spectrum"
		}
		d.text(left, y, right-left, hdSans10, d.c(hdDim), word)
		return
	}
	d.right(left+name+hz-4, y, hz, hdSans10, d.c(hdDim), "Frequency")
	d.right(right, y, right-left-name-hz, hdSans10, d.c(hdDim), "dBV")
	first := touchui.PeakFirst(x)
	for i := range min(touchui.PeakRows, len(x.Peaks)) {
		p, top := &x.Peaks[first+i], r.Min.Y+touchui.PeakHeadH+i*touchui.PeakRowH
		mid := top + touchui.PeakRowH/2
		if first+i == x.Chosen-1 {
			fillRect(d.sf, r.Min.X, top, r.Dx(), touchui.PeakRowH, d.c(hdCtrl))
			fillRect(d.sf, r.Min.X, top, 4, touchui.PeakRowH, d.c(hdFg))
		}
		d.text(left, d.middle(hdSans10B, mid), name-2, hdSans10B, d.c(hdFg), p.Name)
		l := d.look(hdNum12, d.inkOf(&p.Frequency))
		base := d.middle(hdNum12, mid)
		d.valueRight(left+name+hz-4, base, hz, &l, d.reading(&p.Frequency, hz, &l))
		d.right(right, base, right-left-name-hz, hdNum12, l.ink, bstr(appendTenth(d.buf[:0], p.Level.V)))
	}
	if all, body := len(x.Peaks), touchui.PeakRows*touchui.PeakRowH; all > touchui.PeakRows { // there are more
		long := body * touchui.PeakRows / all
		at := r.Min.Y + touchui.PeakHeadH + (body-long)*first/(all-touchui.PeakRows)
		fillRect(d.sf, r.Max.X-hdListBar, at, hdListBar, long, d.c(hdDim))
		hdSeen("scroll", r.Max.X-hdListBar, at, hdListBar, long)
	}
	if m := d.v.SpecMark(touchui.SpecDistortion); m != nil {
		y := r.Min.Y + touchui.PeakHeadH + touchui.PeakRows*touchui.PeakRowH + 17
		d.text(left, y, 100, hdSans10, d.c(hdDim), m.Text)
		l := d.look(hdNum12, d.inkOf(&m.Value))
		d.valueRight(right, y, 80, &l, d.reading(&m.Value, 80, &l))
	}
}
