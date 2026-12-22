// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

// A colour scheme (design.Schemes) paints some things its own way beside its
// colours, always within the same rectangles: the graticule's lines, what is
// selected.

// style is a scheme's way of painting.
type style struct {
	grid gridStyle
	sel  selStyle
}

type gridStyle uint8

const (
	gridLines   gridStyle = iota
	gridDots              // the division lines dotted
	gridCrosses           // a small cross where two of them meet
)

type selStyle uint8

const (
	selFrame selStyle = iota // filled, a line above and below
	selBar                   // filled, a bar on the left
	selBlock                 // a solid block of the accent, its text in the accent's ink
	selSoft                  // filled, the corners rounded
)

// styles are the schemes' by their index in design.Schemes.
var styles = [...]style{
	{gridLines, selFrame},   // Leaf
	{gridDots, selBar},      // Flint
	{gridCrosses, selBlock}, // Birch
	{gridLines, selBlock},   // Copper
	{gridLines, selSoft},    // Fjord
}

// sty is the style of the skin shown (setSkin).
var sty style

// styleOf is scheme n's style.
// TRLC-LINKS: REQ-DSO-322
func styleOf(n int) style { return styles[min(n, len(styles)-1)] }

// drawSel fills a picked row's rectangle, bg and edge its fill and its
// lines, bar also a mark on its left; it returns the ink of its text.
// TRLC-LINKS: REQ-DSO-322
func drawSel(sf Canvas, x, y, w, h int, bg, edge Color, bar bool) Color {
	if sty.sel == selBlock {
		fillRect(sf, x, y, w, h, cAccent)
		return cAccentInk
	}
	fillRect(sf, x, y, w, h, bg)
	switch sty.sel {
	case selFrame:
		hline(sf, x, x+w-1, y, edge)
		hline(sf, x, x+w-1, y+h-1, edge)
		if bar {
			fillRect(sf, x, y, 3, h, cAccent)
		}
	case selBar:
		fillRect(sf, x, y, 3, h, cAccent)
	case selSoft:
		roundOff(sf, x, y, w, h)
	case selBlock: // drawn above
	}
	return cPickFg
}

// roundOff rounds the corners of a filled rectangle: the ground, seen just
// outside it, shows there.
// TRLC-LINKS: REQ-DSO-322
func roundOff(sf Canvas, x, y, w, h int) {
	for i, n := range roundIn {
		for _, r := range [2]int{y + i, y + h - 1 - i} {
			hline(sf, x, x+n-1, r, sf.At(x-1, r))
			hline(sf, x+w-n, x+w-1, r, sf.At(x+w, r))
		}
	}
}

// roundIn is how far a rounded corner's first rows are set in.
var roundIn = [3]int{3, 1, 1}

// fillRound fills a rectangle on ground bg, its corners rounded: where what is
// beside it is not its ground (a line, the screen's edge).
// TRLC-LINKS: REQ-DSO-322
func fillRound(sf Canvas, x, y, w, h int, c, bg Color) {
	fillRect(sf, x, y, w, h, c)
	for i, n := range roundIn {
		for _, r := range [2]int{y + i, y + h - 1 - i} {
			hline(sf, x, x+n-1, r, bg)
			hline(sf, x+w-n, x+w-1, r, bg)
		}
	}
}

// styleGrid draws the division lines of a style that has none: the edges,
// and dots along each or a cross where two meet.
// None inside goes below row end, where the time ruler is.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func styleGrid(sf Canvas, p plotArea, end int) {
	nx, ny := p.m.DivsH, p.m.DivsV
	vline(sf, shGridX(p, 0), 0, p.last(), cGridMaj)
	vline(sf, shGridX(p, nx), 0, p.last(), cGridMaj)
	hline(sf, 0, p.w-1, p.gridY(0), cGridMaj)
	hline(sf, 0, p.w-1, p.gridY(ny), cGridMaj)
	if sty.grid == gridCrosses {
		for r := 1; r < ny; r++ {
			for c := 1; c < nx; c++ {
				x, y := shGridX(p, c), p.gridY(r)
				hline(sf, x-4, x+4, y, cGridMinor)
				vline(sf, x, y-4, y+4, cGridMinor)
			}
		}
		return
	}
	for c := 1; c < nx; c++ {
		x := shGridX(p, c)
		for i := 1; i < ny*8; i++ {
			if y := i * (p.h - 1) / (ny * 8); y <= end {
				sf.SetPixel(x, y, cGridMinor)
			}
		}
	}
	for r := 1; r < ny; r++ {
		y := p.gridY(r)
		for i := 1; i < nx*10; i++ {
			sf.SetPixel(i*p.w/(nx*10), y, cGridMinor)
		}
	}
}
