// ENGMODEL-OWNER-UNIT: FU-DSO-MEASURE

package measure

import (
	"math"
	"slices"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/sample"
)

// EdgeWindows is channel ch's samples of frame f's edge windows, for
// Result.WithEdgeDetail; none on a frame without them. The codes are the
// calibrated ones rounded: the Q8.8 values would cost each measurement a
// 65536-bin histogram (512 KB), on every display repaint - half the frame
// rate.
// TRLC-LINKS: REQ-DSO-021
func EdgeWindows(f *sample.Frame, ch int) []EdgeWindow {
	var out []EdgeWindow // nil without windows
	for _, r := range [2]sample.Role{sample.Edge, sample.EdgeOpp} {
		d := f.Detail(r)
		if d == nil {
			continue
		}
		if out == nil {
			out = make([]EdgeWindow, 0, 2) // both, one allocation
		}
		w := d.Frame
		out = append(out, EdgeWindow{Sig: w.Codes8(ch), SampleS: w.SampleS, Shape: w.Content == sample.RawFullRate})
	}
	return out
}

// Range is the stretch of frame f's record that what needs time without a gap
// reads (a period, an edge, a decode, a spectrum): a roll view's longest run of
// captured samples - its held stretches are no signal (a 1 kHz square measured
// across them read 769 Hz) - else the whole record. What a level needs is every
// sample of the record: OfFrame.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021
func Range(f *sample.Frame) (int, int) {
	held, n := f.Held(0), f.Len()
	if len(held) != n {
		return 0, n
	}
	best, bestAt, at := 0, 0, -1
	for i := 0; i <= n; i++ {
		if i < n && !held[i] {
			if at < 0 {
				at = i
			}
			continue
		}
		if at >= 0 && i-at > best {
			best, bestAt = i-at, at
		}
		at = -1
	}
	return bestAt, bestAt + best
}

// gaps reports that a sample of f's first n was captured by nothing.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021
func gaps(f *sample.Frame, n int) bool {
	held := f.Held(0)
	return len(held) == f.Len() && slices.Contains(held[:n], true)
}

// captured is s, a channel's samples of a frame with gaps, without those that no
// capture covered. pairs: they are (min, max) pairs, and a pair that the record's
// start cuts is left out.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021
func captured[T any](s []T, held []bool, pairs bool) []T {
	out := make([]T, 0, len(s))
	for at := 0; at < len(s); {
		if held[at] {
			at++
			continue
		}
		end := at
		for end < len(s) && !held[end] {
			end++
		}
		if pairs {
			at += (end - at) & 1
		}
		out = append(out, s[at:end]...)
		at = end
	}
	return out
}

// OfFrame measures one channel of frame f: part measures samples, given sig and,
// where they are all there, their precision words q (else nil). A record with
// gaps (a roll view's) is measured twice: its levels, mean and RMS are those of
// every sample captured, for a gap only leaves samples out, its times and edges
// those of the longest stretch without one (Range), for a gap breaks time. A
// slow square's mean over that stretch alone was that of its high or its low
// half. The one place for every surface.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-017, REQ-DSO-021
func OfFrame(f *sample.Frame, sig []uint8, q []uint16, part func(sig []uint8, q []uint16) *Result) *Result {
	n := min(f.Len(), len(sig))
	sig = sig[:n]
	if len(q) >= n {
		q = q[:n]
	} else {
		q = nil
	}
	if !gaps(f, n) {
		return part(sig, q)
	}
	held, pairs := f.Held(0), f.Content == sample.PeakPairs
	a, b := stretch(f, n)
	levels, qa := captured(sig, held, pairs), []uint16(nil)
	if q != nil {
		qa, q = captured(q, held, pairs), q[a:b]
	}
	if len(levels) == 0 {
		return nil // nothing was captured
	}
	return part(levels, qa).timedBy(part(sig[a:b], q), pairs)
}

// TraceOfFrame is OfFrame of trace t in its own words (ComputeTrace).
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-017
func TraceOfFrame(f *sample.Frame, t *sample.Trace, voltsPerCode, offV float64, coupling int) *Result {
	n := min(f.Len(), t.Valid, max(len(t.Codes8), len(t.Codes16)))
	part := func(t *sample.Trace, a, b int) *Result {
		return ComputeTrace(t, a, b, voltsPerCode, offV, f.SampleS, coupling, f.Cond.Guard)
	}
	if n <= 0 || !gaps(f, n) {
		return part(t, 0, n)
	}
	held, pairs, all := f.Held(0), f.Content == sample.PeakPairs, *t
	if len(t.Codes8) >= n {
		all.Codes8 = captured(t.Codes8[:n], held, pairs)
		all.Valid = len(all.Codes8)
	}
	if len(t.Codes16) >= n {
		all.Codes16 = captured(t.Codes16[:n], held, pairs)
		all.Valid = len(all.Codes16)
	}
	all.Precision = nil
	if len(t.Precision) >= n {
		all.Precision = captured(t.Precision[:n], held, pairs)
	}
	a, b := stretch(f, n)
	return part(&all, 0, all.Valid).timedBy(part(t, a, b), pairs)
}

// stretch is Range within f's first n samples, of whole pairs.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021
func stretch(f *sample.Frame, n int) (a, b int) {
	a, b = Range(f)
	a, b = min(a, n), min(b, n)
	if f.Content == sample.PeakPairs {
		a += (b - a) & 1
	}
	return a, b
}

// timedBy is r, the levels of a record with gaps, with the times and edges of t,
// its longest stretch without one. An envelope's (pairs) over- and preshoot are
// its edges'.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021
func (r *Result) timedBy(t *Result, pairs bool) *Result {
	if r == nil {
		return nil
	}
	if t == nil {
		t = &Result{}
	}
	c := *r
	swings := r.HasTiming || r.RiseS > 0 || r.FallS > 0
	c.Freq, c.Period, c.Duty, c.PosWidthS, c.NegWidthS = t.Freq, t.Period, t.Duty, t.PosWidthS, t.NegWidthS
	c.RiseS, c.RiseCoarse, c.RiseLimS = t.RiseS, t.RiseCoarse, t.RiseLimS
	c.FallS, c.FallCoarse, c.FallLimS = t.FallS, t.FallCoarse, t.FallLimS
	c.HasTiming, c.EnvTiming, c.EdgeShape, c.WindowTiming = t.HasTiming, t.EnvTiming, t.EdgeShape, t.WindowTiming
	if pairs {
		c.Overshoot, c.Preshoot, c.ShootUnknown = t.Overshoot, t.Preshoot, t.ShootUnknown
	}
	c.Gaps = !t.HasTiming && (swings || r.Gaps)
	return &c
}

// ExtremesOf are the least and the most of sig, a channel's samples of f, that
// were captured; those of all of them when none was.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021
func ExtremesOf(f *sample.Frame, sig []uint8) (lo, hi uint8) {
	if n := min(f.Len(), len(sig)); n > 0 && gaps(f, n) {
		lo, hi = math.MaxUint8, 0
		for i, h := range f.Held(0)[:n] {
			if !h {
				lo, hi = min(lo, sig[i]), max(hi, sig[i])
			}
		}
		if lo <= hi {
			return lo, hi
		}
	}
	return dsp.MinMax8(sig)
}
