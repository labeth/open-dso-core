// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"strings"
	"unsafe"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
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
	ColC1, ColOK      Color // Night's
	At565             = at565
	Pack565           = pack565
	ChanColor         = chanColor
	DecodeFrame       = decodeFrame
)

// TRLC-LINKS: REQ-DSO-322
func init() {
	setSkin(0)
	ColC1, ColOK = colC1, colOK
}

// Night puts the package's colours in Night and its text in the standard
// typeface for a test that reads them before it draws, or draws below Render:
// both stay as the last drawn picture had them. No test here runs parallel.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-324
func Night() {
	useSkin(&wsview.Layout{})
	skin.RUnlock()
}

// ShellRailW is the key column's width.
const ShellRailW = shRailW

// PlainToken is a token's colour in the skin set.
// TRLC-LINKS: REQ-DSO-322
func PlainToken(name string) Color { return tok(name) }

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
	glyphs  []placedGlyph
}

type placedGlyph struct {
	x, y int
	g    *design.UIGlyph
}

// RecordTexts draws a picture on sf with draw and gives the frame's texts in
// the order drawn, placed on the page also when drawn through a window.
// TRLC-LINKS: REQ-DSO-321
func RecordTexts(sf *Image565, draw func()) []TextRun {
	var runs []TextRun
	put := func(x, y int, g *design.UIGlyph) {
		r := &runs[len(runs)-1]
		r.glyphs = append(r.glyphs, placedGlyph{x, y, g})
		if g.W > 0 {
			r.Ink = r.Ink.Union(image.Rect(x, y, x+int(g.W), y+int(g.H)))
		}
	}
	dx, dy := 0, 0
	uiTextSeen = func(c Canvas, x, y int, s string, col Color, f Face) {
		dx, dy = pageOffset(sf, c)
		runs = append(runs, TextRun{X: x + dx, Y: y + dy, S: strings.Clone(s), C: col, F: f})
		pen := x + dx
		for _, ch := range s {
			g := uiFace(f).Glyph(ch)
			if g == nil {
				runs[len(runs)-1].Missing = true
				continue
			}
			if own == nil {
				put(pen+int(g.X), y+dy+int(g.Y), g)
			}
			pen += int(g.Adv)
		}
	}
	uiGlyphSeen = func(x, y int, g *design.UIGlyph) { put(x+dx, y+dy, g) }
	defer func() { uiTextSeen, uiGlyphSeen = nil, nil }()
	draw()
	return runs
}

// Crowded reports two neighbouring glyphs of the run that run into each
// other by more than a column over what the face itself has them do, or a
// figure's decimal point nearer to a digit than the face has it.
// TRLC-LINKS: REQ-DSO-324
func (r *TextRun) Crowded() bool {
	for i := 1; i < len(r.glyphs); i++ {
		a, b := r.glyphs[i-1], r.glyphs[i]
		digit := func(g *design.UIGlyph) bool { return g.R >= '0' && g.R <= '9' }
		if near := (b.x - int(b.g.X)) - (a.x - int(a.g.X)) - int(a.g.Adv); near < 0 && (a.g.R == '.' && digit(b.g) && i > 1 && digit(r.glyphs[i-2].g) || b.g.R == '.' && digit(a.g) && i+1 < len(r.glyphs) && digit(r.glyphs[i+1].g)) {
			return true
		}
		own := max(0, int(a.g.X)+int(a.g.W)-int(a.g.Adv)-int(b.g.X)) // the face's letters may lean over the next
		if a.x+int(a.g.W) > b.x+1+own && a.g.W > 0 && b.g.W > 0 {
			return true
		}
	}
	return false
}

// Letters are the letters the run was drawn with, without its spaces.
// TRLC-LINKS: REQ-DSO-324
func (r *TextRun) Letters() string {
	var b strings.Builder
	for _, g := range r.glyphs {
		if g.g.R != ' ' {
			b.WriteRune(g.g.R)
		}
	}
	return b.String()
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
	n, ok := 0, 0
	for _, p := range r.glyphs {
		cov := p.g.Coverage()
		for i := range int(p.g.W) * int(p.g.H) {
			x, y := p.x+i%int(p.g.W), p.y+i/int(p.g.W)
			if cov[i] == 15 && x >= 0 && y >= 0 && x < sf.w && y < sf.h {
				n++
				if sf.pix[y*sf.s+x] == c {
					ok++
				}
			}
		}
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
func ShellRegionsOf(m *Metrics, f *sample.Frame, hud HUD) ShellRegions {
	g := shellLayout(m, view8(f), hud)
	return ShellRegions{
		WsW: g.wsW, PaneT: g.paneT, PaneB: g.paneB, CvT: g.cvT, CvB: g.cvB, FootT: g.footT,
		Plot: image.Rect(g.gx, g.gy, g.gx+g.gw, g.gy+g.gh), Focus: g.focus,
	}
}
