// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"slices"
	"time"

	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
)

// AUTO decides from several captures (autoLooks), not from one: of a bus's
// bursts one capture holds the clock's cycles, the next a run of equal bits and
// the next the gap, and noise makes either of two equal lines the larger. A
// 200 kHz SPI bus came out at 1, 2, 5, 10 or 20 us/div, at 500 mV or 1 V.
const (
	timeLooks    = 6   // the captures the time is read off
	fitLooks     = 4   // the captures the swing is read off
	alikeSwing   = 0.7 // a line of this share of the largest swing is as large
	evenSpread   = 0.1 // the cycles of a line that repeats are this alike,
	evenShare    = 0.7 // this share of them or more
	enoughCycles = 24  // so many cycles of the line shown are looked for,
	moreLooks    = 24  // in up to so many captures more
	fewCycles    = 6   // fewer in all the captures do not tell whether it repeats
	shortest     = 0.1 // the shortest pulse: this share of the pulses is no longer
	edgeBand     = 0.2 // an edge goes this share of the swing past the middle
	retime       = 2.2 // a time this many times off the one read at is read again
)

// lookTime is the time of the signal AUTO reads for one decision, once it has two
// captures: those of a slow timebase are few. It is the captures' own length and
// not the clock's time, in which a busy processor takes two where another takes
// twenty: AUTO decided from two there, and now and then otherwise.
const lookTime = 1500 * time.Millisecond

// moreFor is how long the captures past a decision's first are waited for: at one
// a second a decision would take half a minute.
const moreFor = 10 * time.Second

// autoLook is one capture as AUTO reads it.
type autoLook struct {
	m   [maxChans]*measure.Result
	two [maxChans]bool // a two-level line (twoLevel)
	// the cycles, rise to rise, and the pulses, high and low, in seconds, of the
	// edges through the middle of the swing seen before
	cycles, pulses [maxChans][]float64
}

// looks reads n captures, each a new one, and up to more after them until line
// show has shown enoughCycles: a capture between two bursts holds none, and the
// clock beside a data line has them long before it. It ends early past lookTime,
// the captures past the n past moreFor, and when no more captures come. ok is false when cancelled.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224
func (c *Controller) looks(stop chan struct{}, n, more, show int, swing *[maxChans]*measure.Result) (ls []autoLook, ok bool) {
	cycles, read := 0, 0.0 // read: seconds of the signal
	var first time.Time    // when the n were read
	for i := 0; i < n || i < n+more && cycles < enoughCycles; i++ {
		if i >= 2 && read > lookTime.Seconds() {
			break
		}
		if i == n {
			first = time.Now()
		} else if i > n && time.Since(first) > moreFor {
			break
		}
		if i > 0 {
			seq0 := c.frameSeq()
			if !c.nextFrame(stop) {
				return ls, false
			}
			if seq0 != 0 && c.frameSeq() == seq0 {
				break // no more come
			}
		}
		st := c.eng.Snapshot()
		c.frameFn(func(f *sample.Frame) {
			if f == nil || f.Codes8Len() == 0 || f.Flags.Has(sample.Envelope) {
				return
			}
			read += float64(f.Len()) * f.SampleS
			l := autoLook{m: c.measureFrame(f, &st)}
			for ch := range c.nch {
				sig := f.Codes8(ch)
				sig = sig[:min(max(f.Len(), 0), len(sig))]
				vpc, offV := c.tipScale(f, ch, &st)
				if !(vpc > 0) || !has(l.m[ch]) {
					continue
				}
				l.two[ch] = twoLevel(l.m[ch], sig, vpc, offV)
				if r := swing[ch]; has(r) && l.m[ch].Vpp < restShare*r.Vpp {
					l.m[ch] = nil // the rest between two bursts: its noise has a frequency
				} else if has(r) {
					mid := ((r.Vmax+r.Vmin)/2+offV)/vpc + sample.Mid8
					l.cycles[ch], l.pulses[ch] = pulsesOf(sig, mid, max(1, edgeBand*r.Vpp/vpc), f.SampleS)
					if ch == show {
						cycles += len(l.cycles[ch])
					}
				}
			}
			ls = append(ls, l)
		})
	}
	return ls, true
}

// nextFrame waits for a capture after the one there is, no longer than
// waitFrame does. It returns false when cancelled.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) nextFrame(stop chan struct{}) bool {
	if e, ok := c.eng.(sampleViewLeaser); ok {
		e.LeaseSampleView(sweepLease)
	}
	seq0 := c.frameSeq()
	if seq0 == 0 {
		return c.waitFrame(stop)
	}
	for waits := c.sweepPatience(freshWait); c.frameSeq() == seq0 && !waits.out(); {
		select {
		case <-stop:
			return false
		case <-time.After(5 * time.Millisecond):
		}
	}
	return true
}

// pulsesOf is the time between sig's rises and that between any two edges next
// to each other, an edge going from under mid-band to over mid+band or back.
// TRLC-LINKS: REQ-DSO-137
func pulsesOf(sig []uint8, mid, band, sampleS float64) (cycles, pulses []float64) {
	state, rise, edge := 0, -1, -1
	for i, v := range sig {
		now := state
		if fv := float64(v); fv > mid+band {
			now = 1
		} else if fv < mid-band {
			now = -1
		}
		if now == state {
			continue
		}
		if state != 0 {
			if edge >= 0 {
				pulses = append(pulses, float64(i-edge)*sampleS)
			}
			edge = i
			if now > 0 {
				if rise >= 0 {
					cycles = append(cycles, float64(i-rise)*sampleS)
				}
				rise = i
			}
		}
		state = now
	}
	return cycles, pulses
}

// periodOf is the period channel ch is shown by, read off ls: the cycles' own
// where most are alike, and twice the shortest pulse of a line that does not
// repeat - a data line's bit, whichever bits the captures held; a burst clock
// gives the same either way. 0 without a cycle; steady is false for a line that
// does not repeat.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224
func periodOf(ls []autoLook, ch int) (period float64, steady bool) {
	var cycles, pulses, read []float64
	for i := range ls {
		cycles, pulses = append(cycles, ls[i].cycles[ch]...), append(pulses, ls[i].pulses[ch]...)
		if r := ls[i].m[ch]; has(r) && r.Freq > 0 {
			read = append(read, 1/r.Freq)
		}
	}
	own := 0.0 // as measured, to a fraction of a sample
	if len(read) > 0 {
		own = median(read)
	}
	if len(cycles) < fewCycles {
		return own, true
	}
	p, alike := median(cycles), 0
	for _, x := range cycles {
		if math.Abs(x-p) <= evenSpread*p {
			alike++
		}
	}
	if float64(alike) >= evenShare*float64(len(cycles)) {
		if own > 0 && math.Abs(own-p) <= evenSpread*p {
			return own, true
		}
		return p, true
	}
	slices.Sort(pulses)
	return 2 * pulses[int(shortest*float64(len(pulses)))], false
}

// autoTime reads the period of every line in m off several captures at the
// timebase of the fit, and again where the one AUTO shows calls for another, and
// puts it in m, with the widest swing seen; steady are the lines that repeat. ok is
// false when cancelled.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224
func (c *Controller) autoTime(stop chan struct{}, m, swing *[maxChans]*measure.Result) (steady [maxChans]bool, ok bool) {
	for ch := range m {
		m[ch] = widestSwing(m[ch], swing[ch])
	}
	for again := range 3 {
		ls, ok := c.looks(stop, timeLooks, moreLooks, autosetTrigSource(*m), swing)
		if !ok {
			return steady, false
		}
		for ch := range m {
			if !has(m[ch]) {
				continue
			}
			for i := range ls { // the sweep's captures can have been cut off, the fitted ones are whole
				m[ch] = widestSwing(m[ch], ls[i].m[ch])
			}
			var p float64
			if p, steady[ch] = periodOf(ls, ch); p > 0 {
				w := *m[ch]
				w.Freq, w.Period, w.HasTiming = 1/p, p, true
				m[ch] = &w
			}
		}
		f := m[autosetTrigSource(*m)]
		if again == 2 || !has(f) || !(f.Freq > 0) {
			break
		}
		at, want := c.eng.Snapshot().TdivSet(), measCycles*f.Period/divX
		if at < want*retime && want < at*retime {
			break
		}
		ss := c.setTdivNearest(want)
		if now := c.eng.Snapshot().TdivSet(); math.Abs(now-at) <= 1e-3*at {
			break // the ladder ends here
		}
		if !c.waitBandFrame(stop, ss) {
			return steady, false
		}
	}
	return steady, true
}

// fitSpan is the swing of channel ch the V/div is chosen by, the middle one of
// the looks that hold the swing seen before: a two-level line's step, whose
// noise and overshoot need only stay on the screen, and any other's extremes. r
// is the look it was read off, nil without one.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224, REQ-DSO-225
func fitSpan(ls []autoLook, ch int, seen *measure.Result, fill float64) (span float64, r *measure.Result) {
	type look struct {
		span float64
		r    *measure.Result
	}
	var all []look
	for i := range ls {
		r := ls[i].m[ch]
		if !has(r) || !holdsSwing(r, seen) {
			continue
		}
		s := refineMargin * r.Vpp
		if ls[i].two[ch] {
			s = max(refineMargin*(r.Vtop-r.Vbase), r.Vpp*fill/screenFill)
		}
		all = append(all, look{s, r})
	}
	if len(all) == 0 {
		return 0, nil
	}
	slices.SortFunc(all, func(a, b look) int {
		switch {
		case a.span < b.span:
			return -1
		case a.span > b.span:
			return 1
		}
		return 0
	})
	l := all[(len(all)-1)/2]
	return l.span, l.r
}

// screenFill is the most of the screen's eight divisions the extremes of a
// two-level line may take.
const screenFill = 7.8

// holdsSwing reports that r holds the swing seen: refineShare of its extremes
// or of its step.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224
func holdsSwing(r, seen *measure.Result) bool {
	step := func(r *measure.Result) float64 { return r.Vtop - r.Vbase }
	return r.Vpp >= refineShare*seen.Vpp || step(seen) > 0 && step(r) >= refineShare*step(seen)
}
