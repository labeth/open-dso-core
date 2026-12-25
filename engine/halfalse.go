// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"math"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

const (
	// converterSpread is how far, in 8-bit codes, one converter's raw codes
	// sit from the calibrated ones (ConfirmTriggerEdge): the board may fire
	// that much before the record reaches the level.
	converterSpread = 12
	// slowEdgeRise is the least rise, in codes, slowEdge takes for a signal
	// and not for noise.
	slowEdgeRise = 3
	// slowEdgeMost is the longest block slowEdge averages.
	slowEdgeMost = 2048
	// falseEdgeReach is how far from the index falseTrigger looks for the
	// edge it says was meant.
	falseEdgeReach = 8192
)

// code8 is value i of t on the 8-bit view, with its fraction.
// TRLC-LINKS: REQ-DSO-011
func code8(t *sample.Trace, i int) float64 {
	if i < len(t.Precision) {
		return float64(t.Precision[i]) / 256
	}
	return float64(t.Format.Q88(t.Word(i))) / 256
}

// slowEdge reports a signal that passes the level in the trigger's direction
// about value at of t's first n, too slowly to cross it within the span the
// check looks at: a 1 kHz sine climbs a code in microseconds, and the board,
// comparing raw codes, fires converterSpread before the calibrated ones get
// there. The means of blocks before, at and after the index climb evenly
// through the level. On a flat baseline with an edge elsewhere one side does
// not move, and that is no trigger's edge.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-016
func slowEdge(t *sample.Trace, at, n int, level float64, rising bool) bool {
	const mid = 8
	if at < mid || at+mid > n {
		return false
	}
	mean := func(lo, hi int) float64 {
		sum := 0.0
		for i := lo; i < hi; i++ {
			sum += code8(t, i)
		}
		return sum / float64(hi-lo)
	}
	m := mean(at-mid, at+mid)
	if math.Abs(m-level) > converterSpread {
		return false
	}
	for b := mid; b <= slowEdgeMost && at-2*b >= 0 && at+2*b <= n; b *= 2 {
		before, after := m-mean(at-2*b, at-b), mean(at+b, at+2*b)-m // the climbs
		lo, hi := m-before, m+after
		if !rising {
			before, after, lo, hi = -before, -after, -lo, -hi
		}
		lv := level
		if !rising {
			lv = -level
		}
		rise := before + after
		if rise >= slowEdgeRise && lo < lv && hi >= lv && before >= rise/4 && after >= rise/4 {
			return true
		}
	}
	return slowSide(t, at, n, m, level, rising)
}

// slowSide is slowEdge for an index so near one end of the n values read (a
// trigger position at the screen's edge) that blocks long enough fit on one
// side alone: that side climbs evenly, by half slowEdge's least rise, on a line
// through the level near m, the mean at the index. An edge elsewhere is a step,
// not an even climb.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-016
func slowSide(t *sample.Trace, at, n int, m, level float64, rising bool) bool {
	const shortest = 32
	for b := shortest; b <= slowEdgeMost; b *= 2 {
		before, after := at-2*b >= 0, at+2*b <= n
		if before && after {
			continue // slowEdge looked
		}
		if !before && !after {
			return false
		}
		// the climb from the index to the middle of a block b long, b off
		climb := func(b int) float64 {
			lo, hi := at+b, at+2*b
			if before {
				lo, hi = at-2*b, at-b
			}
			sum := 0.0
			for i := lo; i < hi; i++ {
				sum += code8(t, i)
			}
			c := sum/float64(b) - m
			if before != !rising { // back in time, or a fall: a climb is down
				c = -c
			}
			return c
		}
		off := level - m
		if !rising {
			off = -off
		}
		c, half, quarter := climb(b), climb(b/2), climb(b/4)
		if c >= slowEdgeRise/2.0 && off > -c && off <= c &&
			half >= c/4 && half <= c*3/4 && quarter >= c/10 && quarter <= c/2 {
			return true
		}
	}
	return false
}

// falseTrigger is what explains the false trigger of frame f, checked on the
// first n values of t within span of the index at the level (a code).
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-016
func (c *HALCycle) falseTrigger(f *sample.Frame, t *sample.Trace, n, span int, level float64, st hal.TrigStage) instrument.FalseTrigger {
	rising := st.Levels.Slope != hal.Falling
	e := instrument.FalseTrigger{
		At: time.Now(), CaptureGen: c.cur.CaptureGen, Channel: st.Source.Index, Rising: rising, LevelV: st.Levels.High,
		Auto: c.cur.Sweep == hal.Auto, TdivS: c.cur.TimeDivS, SampleS: f.SampleS,
		Envelope: f.Content == sample.PeakPairs || f.Flags.Has(sample.Envelope),
		Channels: c.cur.Request().Channels, Index: f.TriggerAt, LevelCode: level,
	}
	at := int(f.TriggerAt)
	if at < 0 || at >= n {
		return e // an index past the record
	}
	e.AtCode = code8(t, at)
	e.MinCode, e.MaxCode = e.AtCode, e.AtCode
	for i := max(at-span, 0); i <= min(at+span, n-1); i++ {
		v := code8(t, i)
		e.MinCode, e.MaxCode = min(e.MinCode, v), max(e.MaxCode, v)
	}
	crosses := func(i int) bool {
		if i < 0 || i+1 >= n {
			return false
		}
		a, b := code8(t, i), code8(t, i+1)
		return rising && a < level && b >= level || !rising && a > level && b <= level
	}
	for d := range falseEdgeReach {
		if crosses(at + d) {
			e.EdgeS, e.EdgeFound = float64(d)*f.SampleS, true
			break
		}
		if crosses(at - d) {
			e.EdgeS, e.EdgeFound = -float64(d)*f.SampleS, true
			break
		}
	}
	return e
}
