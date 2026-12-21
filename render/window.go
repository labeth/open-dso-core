// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"sync"
	"sync/atomic"

	"github.com/labeth/open-dso-core/hal"
)

type win565Entry struct {
	x0, y0 int
	wm     *Metrics
	sub    *Image565
}

type win565Cache struct {
	e [3]win565Entry
}

type win32Entry struct {
	x0, y0 int
	wm     *Metrics
	under  image.Rectangle
	sub    *Image32
}

type win32Cache struct {
	e [3]win32Entry
}

// A window is a rectangle of a canvas drawn on as a canvas of its own: the
// instrument frame's plot is the graticule's rectangle inside the frame's
// margins, and the waveform views draw into it from column 0 and row 0 as
// they draw a full screen. An in-memory canvas's window shares its pixels
// (its rows the page's pitch apart), so every fast path keeps working.

// windowOf is the w×h rectangle of sf at (x0, y0) as a canvas of screen wm
// (wm.W×wm.H), clipped to sf.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211
func windowOf(sf Canvas, x0, y0 int, wm *Metrics) Canvas {
	w, h := wm.W, wm.H
	switch c := sf.(type) {
	case *Image565:
		if x0 >= 0 && y0 >= 0 && x0+w <= c.w && y0+h <= c.h && h > 0 {
			prev := c.win.Load()
			if prev != nil {
				for i := range prev.e {
					if e := &prev.e[i]; e.wm == wm && e.x0 == x0 && e.y0 == y0 {
						return e.sub
					}
				}
			}
			o := y0*c.s + x0
			sub := &Image565{pix: c.pix[o : o+(h-1)*c.s+w], m: wm, w: w, h: h, s: c.s}
			next := &win565Cache{}
			next.e[0] = win565Entry{x0: x0, y0: y0, wm: wm, sub: sub}
			if prev != nil {
				next.e[1], next.e[2] = prev.e[0], prev.e[1]
			}
			c.win.Store(next)
			return sub
		}
	case *Image32:
		if x0 >= 0 && y0 >= 0 && x0+w <= c.w && y0+h <= c.h && h > 0 {
			prev := c.win.Load()
			if prev != nil {
				for i := range prev.e {
					if e := &prev.e[i]; e.wm == wm && e.x0 == x0 && e.y0 == y0 && e.under == c.under {
						return e.sub
					}
				}
			}
			o := y0*c.s + x0
			sub := &Image32{pix: c.pix[o : o+(h-1)*c.s+w], m: wm, format: c.format, opaque: c.opaque, w: w, h: h, s: c.s}
			if !c.under.Empty() {
				sub.under = c.under.Sub(image.Pt(x0, y0)).Intersect(image.Rect(0, 0, w, h))
			}
			next := &win32Cache{}
			next.e[0] = win32Entry{x0: x0, y0: y0, wm: wm, under: c.under, sub: sub}
			if prev != nil {
				next.e[1], next.e[2] = prev.e[0], prev.e[1]
			}
			c.win.Store(next)
			return sub
		}
	}
	return winCanvas{sf, x0, y0, wm}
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
	if snap := winMetricsFast.Load(); snap != nil {
		for i := range snap {
			if snap[i].t != nil && snap[i].k == k {
				return snap[i].t
			}
		}
	}
	winTables.Lock()
	defer winTables.Unlock()
	t, ok := winTables.m[k]
	if !ok {
		t = &Metrics{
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
	}
	var next [8]winMetricEntry
	if prev := winMetricsFast.Load(); prev != nil {
		next = *prev
	}
	next[winTables.next] = winMetricEntry{k: k, t: t}
	winTables.next = (winTables.next + 1) % len(next)
	winMetricsFast.Store(&next)
	return t
}

type winKey struct {
	m    *Metrics
	w, h int
}

type winMetricEntry struct {
	k winKey
	t *Metrics
}

var winMetricsFast atomic.Pointer[[8]winMetricEntry]

var winTables struct {
	sync.Mutex
	next int
	m    map[winKey]*Metrics
}
