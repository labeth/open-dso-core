// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"sync"

	"github.com/labeth/open-dso-core/hal"
)

// A window is a rectangle of a canvas drawn on as a canvas of its own: the
// instrument frame's plot is the graticule's rectangle inside the frame's
// margins, and the waveform views draw into it from column 0 and row 0 as
// they draw a full screen. An in-memory canvas's window shares its pixels
// (its rows the page's pitch apart), so every fast path keeps working.

// windowOf is the w×h rectangle of sf at (x0, y0) as a canvas of screen wm
// (wm.W×wm.H), clipped to sf. A window without rows or columns draws nothing.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211
func windowOf(sf Canvas, x0, y0 int, wm *Metrics) Canvas {
	w, h := wm.W, wm.H
	if w <= 0 || h <= 0 {
		return winCanvas{sf, x0, y0, wm}
	}
	switch c := sf.(type) {
	case *Image565:
		if x0 >= 0 && y0 >= 0 && x0+w <= c.w && y0+h <= c.h {
			// The page keeps its last two (the plot's, the eye's): a window
			// is its place and its table, and never changes.
			for i := range c.wins {
				if pw := c.wins[i].Load(); pw != nil && pw.x0 == x0 && pw.y0 == y0 && pw.im.m == wm {
					return &pw.im
				}
			}
			o := y0*c.s + x0
			pw := &pageWin{x0: x0, y0: y0}
			pw.im.pix, pw.im.m, pw.im.w, pw.im.h, pw.im.s = c.pix[o:o+(h-1)*c.s+w], wm, w, h, c.s
			c.wins[1].Store(c.wins[0].Load())
			c.wins[0].Store(pw)
			return &pw.im
		}
	case *Image32:
		if x0 >= 0 && y0 >= 0 && x0+w <= c.w && y0+h <= c.h {
			o := y0*c.s + x0
			win := &Image32{pix: c.pix[o : o+(h-1)*c.s+w], m: wm, format: c.format, opaque: c.opaque, w: w, h: h, s: c.s}
			if !c.under.Empty() {
				win.under = c.under.Sub(image.Pt(x0, y0)).Intersect(image.Rect(0, 0, w, h))
			}
			return win
		}
	}
	return winCanvas{sf, x0, y0, wm}
}

// pageWin is a window kept by its page, im its canvas.
type pageWin struct {
	x0, y0 int
	im     Image565
}

// winCanvas draws onto a rectangle of another canvas through its methods.
type winCanvas struct {
	c      Canvas
	x0, y0 int
	m      *Metrics
}

// TRLC-LINKS: REQ-DSO-021
func (o winCanvas) Format() hal.PixelFormat { return o.c.Format() }

// TRLC-LINKS: REQ-DSO-021
func (o winCanvas) Metrics() *Metrics { return o.m }

// TRLC-LINKS: REQ-DSO-021
func (o winCanvas) SetPixel(x, y int, c Color) {
	if uint(x) < uint(o.m.W) && uint(y) < uint(o.m.H) {
		o.c.SetPixel(x+o.x0, y+o.y0, c)
	}
}

// TRLC-LINKS: REQ-DSO-021
func (o winCanvas) Fill(c Color) { fillRect(o.c, o.x0, o.y0, o.m.W, o.m.H, c) }

// TRLC-LINKS: REQ-DSO-021
func (o winCanvas) At(x, y int) Color {
	if uint(x) >= uint(o.m.W) || uint(y) >= uint(o.m.H) {
		return Transparent
	}
	return o.c.At(x+o.x0, y+o.y0)
}

// winMetrics is the table of a w×h window of screen m: the graticule's
// divisions and the decode strip as m's, ±4 divisions on its edges. The
// tables are kept, one a size, so a plot's identity (codeRows' cache key)
// holds from frame to frame.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211
func winMetrics(m *Metrics, w, h int) *Metrics {
	k := winKey{m, w, h}
	winTables.Lock()
	defer winTables.Unlock()
	if t, ok := winTables.m[k]; ok {
		return t
	}
	t := &Metrics{
		W: w, H: h, TraceTop: 0, TraceBot: h - 1,
		MinPlotW: w, MaxPlotTop: 0,
		DecodeStripH: m.DecodeStripH,
		SoftkeyY:     m.SoftkeyY,
		ChanLabelDX:  m.ChanLabelDX, ReadoutDX: m.ReadoutDX,
		StatusSlotX: w,
		SaverW:      m.SaverW, SaverH: m.SaverH,
		DivsH: m.DivsH, DivsV: m.DivsV,
		window: true,
	}
	if winTables.m == nil {
		winTables.m = map[winKey]*Metrics{}
	}
	winTables.m[k] = t
	return t
}

type winKey struct {
	m    *Metrics
	w, h int
}

var winTables struct {
	sync.Mutex
	m map[winKey]*Metrics
}
