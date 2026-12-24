// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"math"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The touch layout's picture, 1024 x 600: head, plot, dock, and what stands
// between them. It is drawn from a touchui.View and nothing else; every place
// comes from touchui.LayoutOf, GripsOf and CutMark, every colour from
// design.TouchColour, every text and mark from hd_text.go and hd_icons.go.
//
// Each picture is drawn whole. Without the traces that is a small part of a
// picture's time (hd_bench_test.go), and a picture drawn whole has no stale
// pixel.

// hdTok is a colour of the touch layout, by the token that names it.
type hdTok uint8

// The colours, in hdTokNames' order. A channel's stand together, 1 to 4.
const (
	hdFg hdTok = iota
	hdDim
	hdHair
	hdHead
	hdDock
	hdDrawerBg
	hdPlotBg
	hdCtrl
	hdChosen
	hdChosenInk
	hdAction
	hdBadgeInk
	hdAccent
	hdAccentInk
	hdErrText
	hdDangerBg
	hdDangerFg
	hdStaleInk
	hdOffInk
	hdEmpty
	hdTrig
	hdTrigLine
	hdGrid
	hdGridCross
	hdAxis
	hdRulerInk
	hdMaskEdge
	hdErr
	hdBusInk
	hdCh
	hdChInk  = hdCh + 4
	hdChText = hdChInk + 4
	hdChOff  = hdChText + 4
	hdChAxis = hdChOff + 4
	hdToks   = hdChAxis + 4
)

// hdTokNames are the tokens' names.
var hdTokNames = [hdToks]string{
	hdFg: "fg", hdDim: "dim", hdHair: "lcd-line", hdHead: "head", hdDock: "dock", hdDrawerBg: "drawer", hdPlotBg: "plot", hdCtrl: "ctrl",
	hdChosen: "chosen", hdChosenInk: "chosen-ink", hdAction: "action", hdBadgeInk: "badge-ink", hdAccent: "accent", hdAccentInk: "accent-ink",
	hdErrText: "err-text", hdDangerBg: "danger-bg", hdDangerFg: "danger-fg", hdStaleInk: "stale", hdOffInk: "off", hdEmpty: "slot-empty",
	hdTrig: "trigger", hdTrigLine: "trig-level", hdGrid: "grid", hdGridCross: "grid-minor", hdAxis: "axis", hdRulerInk: "ruler",
	hdMaskEdge: "mask", hdErr: "err", hdBusInk: "bus",
	hdCh: "c1", "c2", "c3", "c4",
	hdChInk: "ink-c1", "ink-c2", "ink-c3", "ink-c4",
	hdChText: "text-c1", "text-c2", "text-c3", "text-c4",
	hdChOff: "off-c1", "off-c2", "off-c3", "off-c4",
	hdChAxis: "axis-c1", "axis-c2", "axis-c3", "axis-c4",
}

// hdPalette is one skin's colours.
type hdPalette struct {
	made bool
	skin int
	c    [hdToks]Color
	// errCtrl is err-text where it stands on ctrl, the chosen row's ground: the
	// design has it for the dock and the drawer.
	errCtrl Color
	wait    [2]Color // the run cell while it waits, and the ink on it
	halo    uint32   // how much of a trace's colour its halo has, of 15
	oldly   float64  // the least contrast of an old trace to the plot
	olds    [hdOlds][2]Color
}

// What of a skin's colours the picture holds to, whatever the skin has: a line
// of a graph, and words.
const (
	hdLineReads = 3.0
	hdWordReads = 4.5
	hdOlds      = 7 // the colours of traces that are kept for older: four channels, maths, two references
)

// older is a trace's colour when what it shows is no longer measured: stepped
// back towards the plot, and never so far that it cannot be studied.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-409
func (p *hdPalette) older(c Color) Color {
	at := &p.olds[hdOlds-1]
	for i := range p.olds {
		if p.olds[i][0] == c {
			return p.olds[i][1]
		}
		if p.olds[i][0] == 0 {
			at = &p.olds[i]
			break
		}
	}
	made := c
	for a := uint32(6); a < 15; a++ {
		if made = blend(p.c[hdPlotBg], c, a); contrast(made, p.c[hdPlotBg]) >= p.oldly {
			break
		}
		made = c
	}
	*at = [2]Color{c, made}
	return made
}

// reads is colour c, taken towards ink until it has floor's contrast to every
// ground.
// TRLC-LINKS: REQ-DSO-409
func reads(c, ink Color, floor float64, grounds ...Color) Color {
	for a := range uint32(16) {
		made, ok := blend(c, ink, a), true
		for _, g := range grounds {
			ok = ok && contrast(made, g) >= floor
		}
		if ok {
			return made
		}
	}
	return ink
}

// take fills the palette for a skin; the last one's is kept.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-416
func (p *hdPalette) take(skin int) {
	if p.made && p.skin == skin {
		return
	}
	p.made, p.skin = true, skin
	for i := range p.c {
		p.c[i] = hdToken(skin, hdTokNames[i])
	}
	p.errCtrl = p.c[hdErrText]
	for a := uint32(1); a < 15 && contrast(p.errCtrl, p.c[hdCtrl]) < 4.6; a++ {
		p.errCtrl = blend(p.c[hdErrText], p.c[hdFg], a)
	}
	dock, drawer := p.c[hdDock], p.c[hdDrawerBg]
	p.c[hdErrText] = reads(p.c[hdErrText], p.c[hdFg], hdWordReads, dock, drawer, p.c[hdHead])
	for ch := range hdTok(4) {
		p.c[hdChText+ch] = reads(p.c[hdChText+ch], p.c[hdFg], hdWordReads, dock, drawer, p.c[hdHead], p.c[hdCtrl])
	}
	p.wait = [2]Color{p.c[hdTrig], p.c[hdBadgeInk]}
	if contrast(p.c[hdHead], RGB(255, 255, 255)) < hdLineReads { // by day the trigger's colour is as dark as what has stopped, and red
		p.wait = [2]Color{hdWaitDay, reads(p.c[hdFg], RGB(0, 0, 0), hdWordReads, hdWaitDay)}
	}
	p.olds, p.oldly, p.halo = [hdOlds][2]Color{}, hdLineReads, 4
	if design.Modes[design.Skins[min(max(skin, 0), len(design.Skins)-1)].Mode] == "High contrast" { // its traces are heavier
		p.oldly, p.halo = hdWordReads, 9
	}
	weakest := math.Inf(1)
	for ch := range hdTok(4) {
		weakest = min(weakest, contrast(p.c[hdCh+ch], p.c[hdPlotBg]))
	}
	for _, t := range [...]hdTok{hdGrid, hdGridCross, hdAxis, hdTrigLine} { // a few skins have them as strong as a dark trace
		full := p.c[t]
		for a := uint32(14); a > 4 && contrast(p.c[t], p.c[hdPlotBg]) > hdChromeShare*weakest; a-- {
			p.c[t] = blend(p.c[hdPlotBg], full, a)
		}
	}
}

// hdWaitDay is the ground of the run cell while it waits, on a light head.
var hdWaitDay = RGB(240, 176, 48)

// hdChromeShare is how strong a line that only measures may be, of the weakest
// trace's contrast to the plot.
const hdChromeShare = .9

// hdToken is the colour of a token that a view names. One there is not shows
// as ordinary text does: it is seen.
// TRLC-LINKS: REQ-DSO-322
func hdToken(skin int, name string) Color {
	c, ok := design.TouchColour(skin, name)
	if !ok {
		if c, ok = design.TouchColour(skin, "fg"); !ok {
			c, _ = design.TouchColour(0, "fg")
		}
	}
	return RGB(c.R, c.G, c.B)
}

// hdGrips is the room for a picture's grips: four grounds, two of the trigger,
// the cursors, three of the zoom, the divider, and marks.
const hdGrips = 24

// HD draws the touch layout. It owns what is kept from picture to picture: the
// traces' columns and afterglow (an HDTracer for the plot and one for the
// zoom's overview), the skin's colours, the room of texts. The zero value is
// ready. A steady picture allocates nothing. It belongs to one goroutine:
// RenderHD and TargetsHD are called by the one that draws.
type HD struct {
	hdPen // of the picture under way
	v     *touchui.View
	fr    touchui.Frame
	pal   hdPalette
	grips []touchui.Grip
	buf   [128]byte

	tracer, top HDTracer
	traces      [hdMaxTraces]HDTrace
	order       [4]int // which channel each trace is, the last on top
	drawn       int    // how many
	looked      bool   // the tracer's columns are those of the traces drawn
	glow        hdGlowKey
	picked      [2]int    // the lane's columns that are the chosen packet's
	last        time.Time // of the picture before
	now         func() time.Time
}

// hdGlowKey is what an old trace depends on: when it changes, what is left of
// the traces means nothing.
type hdGlowKey struct {
	plot             image.Rectangle
	skin, sel        int // sel: the traces' order, by which old ones keep their hue
	on               [4]bool
	div, delay, from float64
	zoom             [2]float32
	channel          [4]hdGlowChannel
}

type hdGlowChannel struct {
	scale, ground float64
	coupling      string
	invert        bool
}

// c is colour t of the picture's skin.
// TRLC-LINKS: REQ-DSO-322
func (d *HD) c(t hdTok) Color { return d.pal.c[t] }

// chc is channel ch's colour in one of its uses: hdCh, hdChInk, hdChText,
// hdChOff, hdChAxis.
// TRLC-LINKS: REQ-DSO-322
func (d *HD) chc(use hdTok, ch int) Color { return d.pal.c[use+hdTok(ch&3)] }

// RenderHD draws view v on sf, the traces from record f (nil: none yet). live:
// the picture follows the last one on the screen, and old traces fade by the
// time between them; without it, for a picture that is kept, they stay.
//
// Where the scope's hardware draws the traces (Frame.Traces is ByFPGA) and sf
// can show it, the plot is transparent but for what stands on it. A canvas
// without transparency gets the traces from here: its plot is never empty.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402, REQ-DSO-404, REQ-DSO-408, REQ-DSO-410, REQ-DSO-411, REQ-DSO-416, REQ-DSO-417
func (d *HD) RenderHD(sf Canvas, f *sample.Frame, v *touchui.View, live bool) {
	d.begin(sf, v)
	defer d.end()
	since := d.since(live)
	d.ground()
	d.plot(f, since)
	switch {
	case d.fr.Overview.Empty():
	case v.State.Workspace == touchui.FFT:
		d.specStrip(f)
		d.specBar()
	case v.State.Zoom:
		d.overview(f)
		d.zoomBar()
	}
	d.peakTable()
	if v.State.Focus || v.State.Print {
		d.focusHead()
	} else {
		d.head()
		d.dock()
		d.drawer()
	}
	d.lower()
	d.notice()
	d.lit()
}

// box is the button that is drawn where a finger finds touch, one of the drawer's
// targets; elsewhere the two are one.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-406
func (d *HD) box(touch image.Rectangle) image.Rectangle {
	if d.fr.Drawer.Empty() || !touch.In(d.fr.Drawer) {
		return touch
	}
	var room [touchui.MostControls]image.Rectangle
	rows := d.v.Drawer.Rows
	for i, b := range touchui.ControlRects(d.fr.Drawer, rows, room[:0]) {
		if !touch.Overlaps(b) {
			continue
		}
		for k := range rows[i].Buttons() {
			if box, at := touchui.ButtonAt(b, &rows[i], k); at == touch {
				return box
			}
		}
		if box, at := touchui.KeyAt(b, &rows[i]); at == touch {
			return box
		}
	}
	return touch.Intersect(d.fr.Drawer.Inset(touchui.DrawerIn - touchui.ButtonGap))
}

// lit draws the target under the finger as pressed, lighter and with a line
// around it: the same for a key of any look, and for one that has a colour of its
// own.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-406
func (d *HD) lit() {
	id := d.v.Lit
	if id == "" || d.v.State.Print {
		return
	}
	var room [HDTargets]gesture.Target
	for _, t := range touchui.TargetsOf(&d.fr, d.v, d.grips, room[:0]) {
		if t.ID != id || t.Area != gesture.Button {
			continue
		}
		b := d.box(t.R)
		d.tint(b, d.c(hdFg), 2)
		for i := range 2 {
			d.boxed(b.Inset(i), d.c(hdAccent))
		}
		hdSeen("lit", b.Min.X, b.Min.Y, b.Dx(), b.Dy())
		return
	}
}

// begin takes a view and its frame.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func (d *HD) begin(sf Canvas, v *touchui.View) {
	d.hdPen, d.v = hdPenOn(sf, v.Typeface), v
	d.fr = touchui.LayoutOf(v.State)
	d.pal.take(v.Skin)
	if d.grips == nil {
		d.grips = make([]touchui.Grip, 0, hdGrips)
	}
	d.grips = touchui.GripsOf(&d.fr, v, d.grips[:0])
}

// end lets go of what was lent for the picture.
// TRLC-LINKS: REQ-DSO-416
func (d *HD) end() {
	d.sf, d.v = nil, nil
	for i := range d.traces {
		d.traces[i].Rec = nil
	}
}

// since is the time since the last live picture.
// TRLC-LINKS: REQ-DSO-402
func (d *HD) since(live bool) time.Duration {
	if !live {
		return 0
	}
	if d.now == nil {
		d.now = time.Now
	}
	t := d.now()
	defer func() { d.last = t }()
	if d.last.IsZero() {
		return 0
	}
	return t.Sub(d.last)
}

// hardware reports that the plane under the picture shows the traces.
// TRLC-LINKS: REQ-DSO-402
func (d *HD) hardware() bool {
	return d.fr.Traces == touchui.ByFPGA && d.sf.Format() == hal.ARGB8888
}

// rect fills r.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) rect(r image.Rectangle, c Color) {
	fillRect(d.sf, r.Min.X, r.Min.Y, r.Dx(), r.Dy(), c)
}

// ground fills every part's own ground; each pixel of the picture is written.
// What a drawer, a list and a lane hold is drawn on theirs.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402
func (d *HD) ground() {
	f, p := &d.fr, d.fr.Plot
	m := metricsOf(d.sf)
	d.rect(image.Rect(0, f.Head.Max.Y, p.Min.X, m.H), d.c(hdDock)) // the grounds' gutter
	d.rect(image.Rect(p.Min.X, f.Head.Max.Y, m.W, p.Min.Y), d.c(hdDock))
	d.rect(image.Rect(p.Max.X, p.Min.Y, m.W, p.Max.Y), d.c(hdDock))
	d.rect(image.Rect(p.Min.X, p.Max.Y, m.W, m.H), d.c(hdDock))
	d.rect(f.Head, d.c(hdHead))
	open := Transparent
	if !d.hardware() {
		open = d.c(hdPlotBg)
	}
	d.rect(p, open)
	d.rect(f.Overview, d.c(hdPlotBg))
	if !f.Drawer.Empty() {
		d.drawerGround()
	}
}

// hdDrawerEdge is how wide the edge in its owner's colour is.
const hdDrawerEdge = 4

// drawerGround is the drawer's own ground and its edge.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402
func (d *HD) drawerGround() {
	r := d.fr.Drawer
	d.rect(r, d.c(hdDrawerBg))
	edge := d.c(hdChosen)
	if d.v.Drawer.Colour != "" {
		edge = hdToken(d.v.Skin, d.v.Drawer.Colour)
	}
	d.rect(image.Rect(r.Min.X, r.Min.Y, r.Min.X+hdDrawerEdge, r.Max.Y), edge)
}

// hairline is the thin line between two cells of the head or the dock.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) hairline(x int, cell image.Rectangle) {
	vline(d.sf, x, cell.Min.Y+8, cell.Max.Y-9, d.c(hdHair))
}

// inkOf is the colour of a value's figures: one of a record that is no longer
// drawn looks old.
// TRLC-LINKS: REQ-DSO-403
func (d *HD) inkOf(v *touchui.Value) Color {
	if v.Stale {
		return d.c(hdStaleInk)
	}
	return d.c(hdFg)
}

// hdSigned reports whether a value can have a sign: volts, levels and a time
// between cursors or a frequency between markers do, but not the sizes and
// scales among them.
// TRLC-LINKS: REQ-DSO-410
func hdSigned(v *touchui.Value) bool {
	switch v.Unit {
	case "V", "dB", "dBV", "V²":
	case "s":
		return strings.HasPrefix(v.ID, "cursors.")
	case "Hz":
		return v.ID == "fft.difference"
	default:
		return false
	}
	switch hdMeasure(v.ID) {
	case "pkpk", hdAmpl, "rms", "acrms":
		return false
	}
	return !strings.HasSuffix(v.ID, ".vdiv") && !strings.HasSuffix(v.ID, ".scale") && !strings.HasSuffix(v.ID, ".pkpk")
}

// hdMeasure is the measurement of a reading's id, "pkpk" of "meas.1.pkpk".
// TRLC-LINKS: REQ-DSO-403
func hdMeasure(id string) string {
	if _, ok := hdChannelOf(id); !ok {
		return ""
	}
	id, _, _ = strings.Cut(id[len("meas.1."):], ".") // a statistic's id goes on
	return id
}

// Names that a measurement has in the view, and on the screen too.
const (
	hdAmpl = "ampl"
	hdFall = "fall"
)

// hdReadingDigits is how many figures a reading has at the most in head and
// dock, in every typeface; the lists have more.
const hdReadingDigits = 4

// digits is how many figures of a value of v's kind room holds, whatever its
// sign, its point and its prefix are: the value of the moment does not decide.
// TRLC-LINKS: REQ-DSO-410
func (d *HD) digits(v *touchui.Value, room int, l *hdValueLook) int {
	return d.digitsOf(v, room, l, hdReadingDigits)
}

// digitsOf is digits with most figures at the most.
// TRLC-LINKS: REQ-DSO-410, REQ-DSO-414
func (d *HD) digitsOf(v *touchui.Value, room int, l *hdValueLook, most int) int {
	unit := 0
	if v.Unit != "" {
		pre := 0
		if !hdPlain(v.Unit) {
			for i, p := range hdPrefixes {
				if v.Unit != "V" || i <= hdOne+1 { // no probe makes megavolts
					pre = max(pre, d.width(l.unit, p))
				}
			}
		}
		unit = hdUnitGap + pre + d.width(l.unit, v.Unit)
	}
	n := (room-unit)/d.width(l.num, "0") - 1 // the point
	if hdSigned(v) {
		n--
	}
	if v.Unit == "" { // a count is told whole
		most = hdMaxDigits
	}
	return min(max(n, 1), max(v.Digits, 1), most)
}

// reading makes the text of v for a place of room pixels; it is good until the
// next text is made.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-410
func (d *HD) reading(v *touchui.Value, room int, l *hdValueLook) string {
	return bstr(d.appendFit(d.buf[:0], d.v, v, d.digits(v, room, l), room, l))
}

// setting makes the text of a value that somebody set: with all its figures if
// this one has the room. It changes with a turn of a knob and not with every
// record, and one that is rounded is another setting.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-410
func (d *HD) setting(v *touchui.Value, room int, l *hdValueLook) string {
	return bstr(d.appendFit(d.buf[:0], d.v, v, v.Digits, room, l))
}
