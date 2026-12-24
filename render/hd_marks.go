// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math"
	"sync"
)

// The marks' soft edges. An icon, an arrow and a knob are worked out once, as
// coverages of sixteen steps as the letters have them, and drawn as a letter is:
// a slanting line is as smooth as the text beside it.

// hdMask is a mark's coverages in a box; x and y are the box's corner from the
// mark's place.
type hdMask struct {
	x, y, w, h int
	cov        string // a byte each, 0 to 15
}

// The arrows there are, by their half height.
const hdChevrons = 9

// hdMarkMasks are the marks that are worked out.
type hdMarkMasks struct {
	icons      map[string][2]hdMask // as it is, and upside down
	chevrons   [hdChevrons][4]hdMask
	disc, ring hdMask
	notch      hdMask
}

// hdMasks makes them, at the first picture.
var hdMasks = sync.OnceValue(func() *hdMarkMasks {
	m := &hdMarkMasks{icons: make(map[string][2]hdMask, len(hdIcons))}
	for name, lines := range hdIcons {
		turned := make([][]int8, len(lines))
		for i, l := range lines {
			t := append([]int8(nil), l...)
			for k := 1; k < len(t); k += 2 {
				t[k] = hdIconH - 2 - t[k]
			}
			turned[i] = t
		}
		m.icons[name] = [2]hdMask{hdLinesMask(lines), hdLinesMask(turned)}
	}
	for r := range int8(hdChevrons) {
		k := r / 2 // from the middle to the tip
		m.chevrons[r] = [4]hdMask{
			hdUp:    hdLinesMask([][]int8{{-r, k, 0, -k, r, k}}),
			hdRight: hdLinesMask([][]int8{{-k, -r, k, 0, -k, r}}),
			hdDown:  hdLinesMask([][]int8{{-r, -k, 0, k, r, -k}}),
			hdLeft:  hdLinesMask([][]int8{{k, -r, -k, 0, k, r}}),
		}
	}
	m.disc, m.ring = hdDiscMask(hdKnobR+.5), hdDiscMask(hdKnobR+1.5)
	m.notch = hdLinesMask([][]int8{{0, -2, 2, -5}})
	return m
})

// hdLinesMask is what lines cover, two pixels wide. A line lies on the corner
// right of and below its points: one that is level or upright fills whole pixels.
// TRLC-LINKS: REQ-DSO-401
func hdLinesMask(lines [][]int8) hdMask {
	x0, y0, x1, y1 := math.MaxInt8, math.MaxInt8, math.MinInt8, math.MinInt8
	for _, l := range lines {
		for i := 0; i+1 < len(l); i += 2 {
			x0, x1 = min(x0, int(l[i])), max(x1, int(l[i]))
			y0, y1 = min(y0, int(l[i+1])), max(y1, int(l[i+1]))
		}
	}
	return hdMaskOf(x0-1, y0-1, x1-x0+4, y1-y0+4, func(px, py float64) float64 {
		d := math.Inf(1)
		for _, l := range lines {
			for i := 2; i+1 < len(l); i += 2 {
				ax, ay := float64(l[i-2])+1, float64(l[i-1])+1
				bx, by := float64(l[i])+1-ax, float64(l[i+1])+1-ay
				t := 0.
				if n := bx*bx + by*by; n > 0 {
					t = min(max(((px-ax)*bx+(py-ay)*by)/n, 0), 1)
				}
				d = min(d, math.Hypot(px-ax-t*bx, py-ay-t*by))
			}
		}
		return 1.5 - d
	})
}

// hdDiscMask is a disc of radius r about the middle of a pixel.
// TRLC-LINKS: REQ-DSO-408
func hdDiscMask(r float64) hdMask {
	n := int(r) + 1
	return hdMaskOf(-n, -n, 2*n+1, 2*n+1, func(px, py float64) float64 { return r + .5 - math.Hypot(px-.5, py-.5) })
}

// hdMaskOf is a mask of w x h pixels from (x, y) on, of what share covers of each.
// TRLC-LINKS: REQ-DSO-401
func hdMaskOf(x, y, w, h int, share func(px, py float64) float64) hdMask {
	cov := make([]byte, w*h)
	for i := range cov {
		a := share(float64(x+i%w)+.5, float64(y+i/w)+.5)
		cov[i] = byte(min(max(a, 0), 1)*15 + .5)
	}
	return hdMask{x, y, w, h, string(cov)}
}

// mark draws mask m at (x, y) in colour c.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-411
func (p *hdPen) mark(x, y int, m *hdMask, c Color) {
	soft := hdSoft{}
	soft.cover(p.sf, x+m.x, y+m.y, m.w, m.h, m.cov, c, p.around)
}
