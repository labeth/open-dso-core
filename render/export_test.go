// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"strings"
	"unsafe"
)

// The internals the external tests and benchmarks drive with the golden
// fixtures of rendertest.
var (
	DrawMeasPanel     = drawMeasPanel
	FullPlot          = fullPlot
	MathCodes         = mathCodes
	DrawSoundPane     = drawSoundPane
	DrawSoundTrace    = drawSoundTrace
	PlotOf            = plotOf
	DrawSuperresTrace = drawSuperresTrace
	SRResampleArray   = srResampleArray
	ColC1             = colC1
	ColOK             = colOK
	At565             = at565
	Pack565           = pack565
	ChanColor         = chanColor
)

// The saver box's size on the 800×480 screen.
const (
	SaverW    = 240
	SaverH    = 144
	SaverBoxH = SaverH + saverLinesH
)

// TextRun is one text a picture drew: its pen position on the page, its
// face and colour, the box of its glyphs' ink, whether a rune has no glyph.
type TextRun struct {
	X, Y    int
	S       string
	C       Color
	F       Face
	Ink     image.Rectangle
	Missing bool
}

// RecordTexts draws a picture on sf with draw and gives the frame's texts in
// the order drawn, placed on the page also when drawn through a window.
// TRLC-LINKS: REQ-DSO-321
func RecordTexts(sf *Image565, draw func()) []TextRun {
	var runs []TextRun
	uiTextSeen = func(c Canvas, x, y int, s string, col Color, f Face) {
		dx, dy := pageOffset(sf, c)
		r := TextRun{X: x + dx, Y: y + dy, S: strings.Clone(s), C: col, F: f}
		pen := r.X
		for _, ch := range s {
			g := uiFace(f).Glyph(ch)
			if g == nil {
				r.Missing = true
				continue
			}
			if g.W > 0 {
				x0, y0 := pen+int(g.X), r.Y+int(g.Y)
				r.Ink = r.Ink.Union(image.Rect(x0, y0, x0+int(g.W), y0+int(g.H)))
			}
			pen += int(g.Adv)
		}
		runs = append(runs, r)
	}
	defer func() { uiTextSeen = nil }()
	draw()
	return runs
}

// pageOffset is where canvas c, sf or a window of it, starts on sf.
// TRLC-LINKS: REQ-DSO-321
func pageOffset(sf *Image565, c Canvas) (x, y int) {
	switch w := c.(type) {
	case *Image565:
		if len(w.pix) == 0 {
			return 0, 0
		}
		o := int(uintptr(unsafe.Pointer(&w.pix[0]))-uintptr(unsafe.Pointer(&sf.pix[0]))) / 2
		return o % sf.s, o / sf.s
	case winCanvas:
		x, y = pageOffset(sf, w.c)
		return x + w.x0, y + w.y0
	}
	return 0, 0
}

// Survives is the share of a run's fully covered pixels still in its colour:
// under 1 something was drawn over it.
// TRLC-LINKS: REQ-DSO-321
func (r TextRun) Survives(sf *Image565) float64 {
	c := pack565(r.C)
	pen, n, ok := r.X, 0, 0
	for _, ch := range r.S {
		g := uiFace(r.F).Glyph(ch)
		if g == nil {
			continue
		}
		cov := g.Coverage()
		for i := range int(g.W) * int(g.H) {
			x, y := pen+int(g.X)+i%int(g.W), r.Y+int(g.Y)+i/int(g.W)
			if cov[i] == 15 && x >= 0 && y >= 0 && x < sf.w && y < sf.h {
				n++
				if sf.pix[y*sf.s+x] == c {
					ok++
				}
			}
		}
		pen += int(g.Adv)
	}
	if n == 0 {
		return 1
	}
	return float64(ok) / float64(n)
}

// ShellRegions are the frame's rows and columns for hud: the workspace's
// right end, the pane, the canvas and the graticule's rectangle.
type ShellRegions struct {
	WsW, PaneT, PaneB, CvT, CvB, FootT int
	Plot                               image.Rectangle
	Focus                              bool
}

// ShellRegionsOf is where renderShell lays hud's frame out on screen m.
// TRLC-LINKS: REQ-DSO-321
func ShellRegionsOf(m *Metrics, hud HUD) ShellRegions {
	g := shellGeoOf(m, &hud.UI)
	switch {
	case hud.UI.Layout.Focus && hud.UI.Keys == nil && shellTight(hud):
		g = shellGeo{m: m, wsW: m.W, footT: m.H, toolT: m.H, cvB: m.H, focus: true}
		g.setMargins(0, 0, 0, 0)
	case shellTight(hud):
		l, r := axisMargins(hud, m)
		g.setMargins(l, r, 1, 1)
	}
	return ShellRegions{
		WsW: g.wsW, PaneT: g.paneT, PaneB: g.paneB, CvT: g.cvT, CvB: g.cvB, FootT: g.footT,
		Plot: image.Rect(g.gx, g.gy, g.gx+g.gw, g.gy+g.gh), Focus: g.focus,
	}
}
