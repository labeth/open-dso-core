// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math/bits"
	"time"
)

// hdGlow is a plot's afterglow: a byte a pixel, the trace that drew it in the
// upper three bits, how fresh it is in the lower five (0: nothing). A byte,
// not a colour: the whole plot fits the processor's second cache, a trace
// keeps its hue as it fades, and it fades to a light ground as well.
type hdGlow struct {
	on     bool
	w      int
	pix    []byte
	lit    []uint64 // the pixels that hold anything, words masks a row
	words  int
	used   []bool // the rows that do
	y0, y1 int    // the first and last of them; y0 > y1: none
	debt   int64  // time not yet taken off the levels, times hdFresh
	age    [256]uint8
	aged   int // the steps age holds, plus one
	shade  [256]Color
	of     hdShades
}

// hdShades is what the shades were made from.
type hdShades struct {
	ground Color
	trace  [hdMaxTraces]Color
	n      int
}

// The weight of the freshest and the oldest shade over the ground, of 256: a
// step below the trace itself, and just told from the ground.
const hdGlowMax, hdGlowMin = 176, 40

// clear forgets every pixel.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (g *hdGlow) clear() {
	for y := g.y0; y <= g.y1 && y < len(g.used); y++ {
		if g.used[y] {
			clear(g.lit[y*g.words : (y+1)*g.words])
			g.used[y] = false
		}
	}
	g.y0, g.y1, g.debt = len(g.used), -1, 0
}

// start takes the time since the last picture off the levels and looks up
// the shades for plot p's first n traces.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (g *hdGlow) start(p *HDPlot, n int) {
	g.on = p.Persist > 0
	w, h := min(p.R.Dx(), MaxW), p.R.Dy()
	if !g.on || len(g.pix) != w*h || g.w != w {
		if g.on {
			g.w, g.words, g.pix, g.used = w, (w+63)/64, make([]byte, w*h), make([]bool, h)
			g.lit = make([]uint64, g.words*h)
		}
		g.clear()
		if !g.on {
			g.y0 = h
			return
		}
	}
	steps := 0
	if p.Persist != HDForever {
		since := int64(min(max(p.Since, 0), p.Persist, time.Hour))
		g.debt += since * hdFresh
		steps = int(min(g.debt/int64(p.Persist), hdFresh))
		g.debt %= int64(p.Persist)
	}
	if g.aged != steps+1 {
		g.aged = steps + 1
		for b := range g.age {
			if l := b & hdFresh; l > steps {
				g.age[b] = uint8(b - steps)
			} else {
				g.age[b] = 0
			}
		}
	}
	of := hdShades{ground: p.Ground, n: n}
	for i := range n {
		of.trace[i] = p.Traces[i].Color
	}
	if of != g.of {
		g.of = of
		g.shades()
	}
}

// shades makes the colour of every byte.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (g *hdGlow) shades() {
	gr, gg, gb := g.of.ground.channels()
	for b := range g.shade {
		r, gn, bl := g.of.trace[b>>5].channels()
		a := hdGlowMin + (hdGlowMax-hdGlowMin)*uint32(b&hdFresh)/hdFresh
		mix := func(d, s uint8) uint8 { return uint8((uint32(d)*(256-a) + uint32(s)*a + 128) >> 8) } //nolint:gosec // between two bytes
		g.shade[b] = RGB(mix(gr, r), mix(gg, gn), mix(gb, bl))
	}
}

// fade ages the pixels of row y, but those just drawn (fresh), and draws what
// is left of them where the row is free.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (g *hdGlow) fade(page *hdPage, y int, fresh, cover []uint64) {
	if !g.used[y] {
		return
	}
	row := g.pix[y*g.w : (y+1)*g.w]
	lit := g.lit[y*g.words:][:g.words]
	fresh, cover = fresh[:len(lit)], cover[:len(lit)]
	left := uint64(0)
	for k, held := range lit {
		for m := held &^ fresh[k]; m != 0; m &= m - 1 {
			bit := m & -m
			x := 64*k + bits.TrailingZeros64(m)
			b := g.age[row[x]]
			row[x] = b
			if b == 0 {
				held &^= bit
			} else if cover[k]&bit == 0 {
				page.set(x, g.shade[b])
			}
		}
		lit[k] = held
		left |= held
	}
	g.used[y] = left != 0
}

// put notes the fresh pixels m of mask word k in row y, drawn by trace i.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (g *hdGlow) put(y, k int, m uint64, i int) {
	if !g.used[y] {
		g.used[y] = true
		g.y0, g.y1 = min(g.y0, y), max(g.y1, y)
	}
	g.lit[y*g.words+k] |= m
	hdRuns(g.pix[y*g.w+64*k:(y+1)*g.w], m, uint8(i<<5|hdFresh)) //nolint:gosec // three and five bits
}
