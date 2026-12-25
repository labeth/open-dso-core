// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
)

// The average of a board that averages no records itself is math on the
// frames it reads (the board refuses the mode and says so): the owner asks
// the board for normal records and averages each channel's samples over the
// records of one geometry, as a scope's average does: the mean of the records
// so far until N are in, then a running average in which each new record weighs
// 1/N. It holds one sum a sample, whatever N is. A change of geometry (the
// timebase, a channel's scale, a record of another length) starts it again, and so
// does every setting a capture is made with: the edge of the other slope is
// another signal. Captures without a trigger are kept out of an average of
// triggered ones, and make one of their own once no trigger has come for a while.

// average is the running average of the frames read.
type average struct {
	on     bool
	n      int        // the captures it averages
	k      int        // the captures it holds
	key    string     // the geometry it holds them at
	anchor float64    // the first capture's trigger, which the others are laid on
	sum    [][]uint32 // per trace, k times the average
	gen    uint64     // the settings the captures were made with (State.CaptureGen)
	trigAt time.Time  // the last triggered capture it holds; zero: it holds none
}

// averageSlack is how far a record's length may stray from the first one's: a
// decimated record's moves a sample or two with the trigger's phase.
const averageSlack = 8

// averageAlone is how long after a triggered capture those without a trigger make
// an average of their own: AUTO forces one after a fraction of it, and a signal
// that triggers now and then would never be averaged.
const averageAlone = time.Second

// take adds frame f, captured at now with the settings gen, triggered or not (norm:
// the sweep shows no capture without a trigger), unless it would spoil the average.
// A tool's record (tool) of another geometry than the average's is left as it is:
// the average goes on with the pictures between.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-012
func (a *average) take(f *sample.Frame, gen uint64, triggered, norm, tool bool, now time.Time) {
	if gen != a.gen || a.k > a.n { // k: fewer captures are asked for than the sums hold
		a.reset()
		a.gen = gen
	}
	if tool && a.k > 0 && geometryKey(f) != a.key {
		return
	}
	switch {
	case triggered:
		if a.trigAt.IsZero() {
			a.reset()
		}
		a.trigAt = now
	case norm || a.holds(now):
		return
	case !a.trigAt.IsZero():
		a.reset()
	}
	a.add(f)
}

// holds reports whether the average is of triggered captures, the last of them so
// lately that one without a trigger is not shown in its place.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-012
func (a *average) holds(now time.Time) bool {
	return a.on && !a.trigAt.IsZero() && now.Sub(a.trigAt) < averageAlone
}

// geometryKey is a frame's geometry for the average: its records add sample
// for sample only at one.
// TRLC-LINKS: REQ-DSO-012
func geometryKey(f *sample.Frame) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d|%g|%g|%d", f.Content, f.SampleS, f.Snapshot.TdivS, len(f.Traces))
	for i := range f.Traces {
		t := &f.Traces[i]
		fmt.Fprintf(&b, "|%d:%g:%g:%g:%v:%v", t.Ch, t.Scale.PerCode, t.Scale.OffsetV, t.Scale.Zero, t.Absent(), t.Unread)
	}
	return b.String()
}

// reset empties the average; its memory stays for the next one.
// TRLC-LINKS: REQ-DSO-012
func (a *average) reset() { a.k, a.key, a.trigAt = 0, "", time.Time{} }

// drop empties the average and lets its memory go.
// TRLC-LINKS: REQ-DSO-012, REQ-DSO-295
func (a *average) drop() {
	a.reset()
	a.sum = nil
}

// averageWords is where trace t's samples are averaged: its words of more than
// 8 bits, else Q8.8 samples made from its codes, so that the average keeps the
// fractions of a code it finds.
// TRLC-LINKS: REQ-DSO-012
func averageWords(t *sample.Trace, n int) []uint16 {
	if t.Format.Storage == sample.U16 {
		return t.Codes16[:min(n, len(t.Codes16))]
	}
	if len(t.Precision) < n {
		q := QBuffer(t.Precision, n)
		for i, c := range t.Codes8[:n] {
			q[i] = uint16(c) << 8
		}
		t.Precision = q
	}
	return t.Precision[:n]
}

// shift is how far frame f lies behind the first capture, in whole samples and
// the fraction of one more: laid on whole samples, each record would be up to
// half a sample off, and a sharp edge come out blurred. An envelope's pairs, and
// records without a trigger, are laid as they come.
// TRLC-LINKS: REQ-DSO-012
func (a *average) shift(f *sample.Frame) (whole int, frac float64) {
	if f.TriggerAt < 0 || a.anchor < 0 || f.Content == sample.PeakPairs || f.Flags.Has(sample.Envelope) {
		return 0, 0
	}
	at := math.Floor(f.TriggerAt - a.anchor)
	if frac = f.TriggerAt - a.anchor - at; frac < 1e-6 {
		frac = 0
	}
	return int(at), frac
}

// add takes frame f into the average and writes the average into f, naming it
// in f's conditioning.
// TRLC-LINKS: REQ-DSO-012
func (a *average) add(f *sample.Frame) {
	n := f.Len()
	if n == 0 {
		return
	}
	held := 0
	for i := range a.sum {
		held = max(held, len(a.sum[i]))
	}
	key := geometryKey(f)
	whole, frac := a.shift(f)
	if d := n - held; key != a.key || d < -averageSlack || d > averageSlack || max(whole, -whole) > max(averageSlack, n/8) || a.anchor < 0 && f.TriggerAt >= 0 {
		a.k, a.key, a.anchor, held = 0, key, f.TriggerAt, n
		whole, frac = 0, 0
		if len(a.sum) != len(f.Traces) {
			a.sum = make([][]uint32, len(f.Traces))
		}
	}
	first, full := a.k == 0, a.k >= a.n
	a.k = min(a.k+1, a.n)
	byN, byK := NewRecip(uint32(a.n)), NewRecip(uint32(a.k)) //nolint:gosec // G115: at most MaxAverages
	n = min(n, held)
	for i := range f.Traces {
		t := &f.Traces[i]
		if t.Absent() {
			a.sum[i] = a.sum[i][:0]
			continue
		}
		w := averageWords(t, f.Len())
		if first {
			if cap(a.sum[i]) < n {
				a.sum[i] = make([]uint32, n)
			}
			a.sum[i] = a.sum[i][:n]
			clear(a.sum[i])
		}
		m := min(n, len(w), len(a.sum[i]))
		sum, last := a.sum[i][:m], len(w)-1
		for j := range sum { // all of them before any is written: the shift reads ahead or behind
			at := min(max(j+whole, 0), last)
			x := uint32(w[at])
			if frac > 0 {
				x = uint32(float64(x)*(1-frac) + float64(w[min(at+1, last)])*frac + .5)
			}
			if full {
				x -= byN.Div(sum[j])
			}
			sum[j] += x
		}
		half := uint32(a.k) / 2 //nolint:gosec // G115: at most MaxAverages
		for j, v := range sum {
			w[j] = uint16(byK.Div(v + half)) //nolint:gosec // G115: a mean of 16-bit words
		}
		if t.Format.Storage == sample.U16 {
			t.Precision = nil // the words now hold the average
		} else {
			dsp.RoundQ8(t.Codes8[:m], w[:m])
			t.Precision = w[:m]
		}
	}
	f.SetLen(n)
	if f.Depth > 0 {
		f.Depth = n // the average is of the samples read, not of the board's record behind them
	}
	if f.TriggerAt >= 0 && f.Content != sample.PeakPairs && !f.Flags.Has(sample.Envelope) {
		f.TriggerAt = a.anchor
	}
	f.Cond.Filter = fmt.Sprintf("average %d/%d", a.k, a.n)
	if bw := f.Cond.BandwidthHz; bw > 0 && f.SampleS > 0 && f.Content != sample.PeakPairs {
		// laying the captures between samples is a filter too, -3 dB at .319 of
		// the rate: nothing at the converters' own, but beside a decimated
		// record's it counts
		f.Cond.BandwidthHz = 1 / math.Hypot(1/bw, f.SampleS/.319)
	}
}

// averaged is the request r with the average the board refused taken over:
// a normal record when r asks for an average the board does not run.
// TRLC-LINKS: REQ-DSO-012
func (c *HALCycle) averaged(r hal.Request, n int) (hal.Request, bool) {
	if r.Mode != hal.Average {
		return r, false
	}
	if _, err := c.b.Planner().Plan(r); err == nil {
		return r, false // the board averages itself
	}
	r.Mode = hal.Normal
	c.avg.n = max(n, 1)
	return r, true
}
