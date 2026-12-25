// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"

	"github.com/labeth/open-dso-core/superres"
)

// A record is stacked over the span the screen shows. What a stack holds is
// that span times the time grid's factor, so the record behind it, up to half a
// million samples, is cut to the stretch about the span, and a screen that is
// still too long is stacked as one period of its signal where it has one.

const (
	// srReach is the most samples of a record a stack is fed, and srWork the
	// samples compared a frame that bounds the search beside a long span.
	srReach = 1 << 15
	srWork  = 6e6
)

// srSpan is what of a record a stack takes, in the record's samples.
type srSpan struct {
	from, n int  // the stretch fed
	cut     bool // it is not the whole record
	lo, hi  int  // the span shown; lo < 0: the stack finds its gate itself
	period  int  // >0: the signal's period, of which one is stacked
}

// srRecord is the record a stack is seeded from.
type srRecord struct {
	sig     []uint8 // the aligned channel
	screen  int     // the samples the screen shows
	edge    float64 // the trigger's place, <0 none
	pos     float64 // where on the screen it is
	lo, hi  int     // the span picked by hand, lo < 0: none
	k, bins int     // the time grid's factor and the fine bins there is memory for
}

// place finds the span of r to stack; false: not even a period of it fits.
// TRLC-LINKS: REQ-DSO-140, REQ-DSO-141
func (r srRecord) place() (srSpan, bool) {
	v := len(r.sig)
	p := srSpan{n: v, lo: r.lo, hi: r.hi}
	if r.lo < 0 && r.screen > 0 && r.screen < v && r.edge >= 0 {
		// the edge sits at the trigger position's fraction of the screen, not
		// always its middle: the review shows the frozen view as it was
		p.lo = int(r.edge - float64(r.screen)*r.pos)
		p.hi = p.lo + r.screen
	}
	whole := v*r.k <= srSoftBinsMax
	if p.lo < 0 && r.lo < 0 && !whole { // no edge to go by: the record's middle
		n := r.screen
		if n <= 0 || n > v {
			n = v
		}
		if r.edge < 0 {
			p.lo = (v - n) / 2
		}
		p.hi = max(p.lo, 0) + n
	}
	if p.hi > p.lo && (p.lo >= 0 || p.hi > 0) {
		p.lo, p.hi = clampInt(p.lo, 0, v), clampInt(p.hi, 0, v)
	}
	if p.lo >= 0 {
		// The search is roughly quadratic in what it looks at: a period longer
		// than half of srPeriodSpanMax is not found.
		if q := superres.DetectPeriodU8(r.sig, p.lo, min(p.hi, p.lo+srPeriodSpanMax)); q >= 16 && q < p.hi-p.lo && repeats(r.sig[p.lo:p.hi], q) {
			p.period = q
		}
	}
	gate := p.hi - p.lo
	if p.period > 0 {
		gate = p.period
	}
	if p.lo >= 0 && gate*r.k > r.bins {
		return p, false
	}
	if whole || p.lo < 0 {
		return p, true
	}
	room := int(math.Min(srWork/float64(gate), srReach/2))
	if p.period == 0 {
		room = min(room, gate/4)
	}
	room = max(room, 64)
	p.cut, p.from = true, max(p.lo-room, 0)
	p.n = min(p.lo+gate+room, v) - p.from
	return p, true
}

// tooLong says what fits where a span of n samples at tdivS a division does
// not at grid factor k: a lower factor, or the slowest of the timebases tdivs.
// TRLC-LINKS: REQ-DSO-140
func (r srRecord) tooLong(n int, tdivS float64, tdivs []float64) string {
	for _, k := range []int{32, 16, 8} {
		if k < r.k && n*k <= r.bins {
			return fmt.Sprintf("x%d is too fine for this screen: x%d fits", r.k, k)
		}
	}
	k := min(r.k, 8)
	most := 0.0
	for _, t := range tdivs {
		if t > most && t*float64(n)*float64(k) <= tdivS*float64(r.bins)*(1+1e-9) {
			most = t
		}
	}
	if most == 0 || r.lo >= 0 {
		return "too long to stack: pick a shorter span"
	}
	return fmt.Sprintf("too long, and no repeating signal: x%d fits up to %s/div", k, si(most, "s"))
}

// of is where in frame fr the stretch stack st takes starts: as far from its
// trigger as in the record it was seeded from.
// TRLC-LINKS: REQ-DSO-140
func (p srSpan) of(st *superres.Stack, fr srFrame) (from int, ok bool) {
	if !p.cut {
		return 0, true
	}
	from = p.from
	if fr.edgeX >= 0 && st.RefEdgeX >= 0 {
		from = int(math.Round(fr.edgeX - st.RefEdgeX))
	}
	return from, from >= 0 && from+st.N <= fr.cols
}

// srGate is the stack's gate in the samples of the record on screen, and how
// many that has (c.mu held; a stack there is).
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) srGate() (lo, hi, n int) {
	st := c.srStack
	return st.GateLo + c.srSpan.from, st.GateHi + c.srSpan.from, max(c.srCols, st.N)
}

// repeats reports whether sig is much the same q samples on, over all of it:
// what the detector finds in the bytes of a bus is likeness, no period, and a
// picture tiled of it would show what never was.
// TRLC-LINKS: REQ-DSO-140, REQ-DSO-141
func repeats(sig []uint8, q int) bool {
	const looks, alike = 4096, .9
	m := len(sig) - q
	if m < 16 {
		return false
	}
	step := max(m/looks, 1)
	var n, sa, sb, saa, sbb, sab float64
	for i := 0; i < m; i += step {
		a, b := float64(sig[i]), float64(sig[i+q])
		n, sa, sb, saa, sbb, sab = n+1, sa+a, sb+b, saa+a*a, sbb+b*b, sab+a*b
	}
	va, vb := n*saa-sa*sa, n*sbb-sb*sb
	return va > 0 && vb > 0 && (n*sab-sa*sb) > alike*math.Sqrt(va*vb)
}
