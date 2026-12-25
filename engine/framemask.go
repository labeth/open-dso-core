// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/labeth/open-dso-core/sample"
)

// FrameMask is the envelope mask test run in software on the frames a
// HAL cycle reads, for a board whose hardware has no mask comparison: the
// mask is a per-column envelope on the 8-bit view (Mask, as the page and
// the UI model build it), anchored at the frame's trigger like the
// display window. Every frame read is tested and counted whether or not
// it is shown; a frame the mask cannot be compared with (another
// timebase or window, another trigger event or coupling, an average) counts as
// skipped, never as passed or failed. The screen of a failure is copied
// into a ring, and stop-on-fail stops the run on it. Every method is safe for
// concurrent use; Test runs on the owner.
type FrameMask struct {
	mu      sync.Mutex
	mask    *Mask
	gen     uint64
	ring    []MaskFail
	t0      time.Time
	basis   MaskBasis // what the mask's frames were captured with, taken from the first compared
	basisOK bool
	why     MaskSkip     // why the last capture was not compared, "" when it was
	mapped  MaskMapState // the mask read through time, for the owner
	on      maskOn       // the mask on the last capture's codes, for the owner
	cut     bool         // that capture's range ended before part of the mask
	fe      MaskFrontEnd // nil: no display zoom is known of

	mode                      atomic.Int32
	pass, fail, skip, ordinal atomic.Uint64
	stopped                   atomic.Bool
}

// NewFrameMask is a mask test with no mask, off.
// TRLC-LINKS: REQ-DSO-014
func NewFrameMask() *FrameMask { return &FrameMask{t0: time.Now()} }

// SetMask installs a copy of m (nil clears it); its identity is the
// timebase and sample interval it carries (Mask.FrameIdent); a mask that
// does not say how its codes were taken takes the scale of the first frame it
// is compared with.
// TRLC-LINKS: REQ-DSO-014
func (x *FrameMask) SetMask(m *Mask) {
	var cp *Mask
	if m != nil {
		c := *m
		c.Lo, c.Hi = append([]uint8(nil), m.Lo...), append([]uint8(nil), m.Hi...)
		c.FrameIdent = true
		cp = &c
	}
	x.mu.Lock()
	x.mask, x.basisOK, x.mapped, x.why = cp, false, MaskMapState{}, ""
	x.on, x.cut = maskOn{}, false
	x.gen++
	x.mu.Unlock()
}

// ClearMask removes the mask with its counts and failures.
// TRLC-LINKS: REQ-DSO-014
func (x *FrameMask) ClearMask() {
	x.SetMask(nil)
	x.ClearMaskFails()
}

// MaskGen counts every install and clear.
// TRLC-LINKS: REQ-DSO-014
func (x *FrameMask) MaskGen() uint64 {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.gen
}

// SetMaskMode switches the test (MaskOff, MaskTest, MaskStopFail); turning
// it on starts the counts afresh, and leaving stop-on-fail releases its
// latch.
// TRLC-LINKS: REQ-DSO-014
func (x *FrameMask) SetMaskMode(m int) {
	if m < MaskOff || m > MaskStopFail {
		m = MaskOff
	}
	if m != MaskOff && x.mode.Load() == MaskOff {
		x.pass.Store(0)
		x.fail.Store(0)
		x.skip.Store(0)
	}
	if m != MaskStopFail {
		x.stopped.Store(false)
	}
	if m == MaskOff {
		x.mu.Lock()
		x.why = ""
		x.mu.Unlock()
	}
	x.mode.Store(int32(m))
}

// ResumeRun releases the stop-on-fail latch: the run started again.
// TRLC-LINKS: REQ-DSO-014
func (x *FrameMask) ResumeRun() { x.stopped.Store(false) }

// MaskMode is the test's mode.
// TRLC-LINKS: REQ-DSO-014
func (x *FrameMask) MaskMode() int { return int(x.mode.Load()) }

// ClearMaskFails empties the failure ring and the counts.
// TRLC-LINKS: REQ-DSO-014
func (x *FrameMask) ClearMaskFails() {
	x.mu.Lock()
	x.ring, x.why = nil, ""
	x.mu.Unlock()
	x.pass.Store(0)
	x.fail.Store(0)
	x.skip.Store(0)
	x.stopped.Store(false)
}

// MaskFails is a copy of the failure ring, the newest last.
// TRLC-LINKS: REQ-DSO-014
func (x *FrameMask) MaskFails() []MaskFail {
	x.mu.Lock()
	defer x.mu.Unlock()
	return append([]MaskFail(nil), x.ring...)
}

// Channel is the channel the installed mask tests, -1 without one.
// TRLC-LINKS: REQ-DSO-014
func (x *FrameMask) Channel() int {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.mask == nil {
		return -1
	}
	return x.mask.Ch
}

// MaskEnvelope is a copy of the installed mask, nil without one.
// TRLC-LINKS: REQ-DSO-014
func (x *FrameMask) MaskEnvelope() *Mask {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.mask == nil {
		return nil
	}
	c := *x.mask
	c.Lo, c.Hi = append([]uint8(nil), x.mask.Lo...), append([]uint8(nil), x.mask.Hi...)
	return &c
}

// MaskSkip is why a capture could not be compared with the mask.
type MaskSkip string

// The reasons, in the order they are looked at.
const (
	MaskSkipChannel  MaskSkip = "channel"    // the mask's channel is not in the capture
	MaskSkipAverage  MaskSkip = "average"    // an average is no capture
	MaskSkipRoll     MaskSkip = "roll"       // nothing stands at a trigger
	MaskSkipNoTrig   MaskSkip = "no trigger" // free-running
	MaskSkipCoupling MaskSkip = "coupling"
	MaskSkipTrigger  MaskSkip = "trigger"   // another event
	MaskSkipTimebase MaskSkip = "time/div"  // another time/div, or a window of another span
	MaskSkipWindow   MaskSkip = "no window" // the screen lies wholly off the record
)

// MaskCounts are the test's counts: frames passed, failed and skipped as
// not comparable, whether stop-on-fail stopped the run, the failures kept
// and whether a mask is installed.
type MaskCounts struct {
	Mode             int
	Pass, Fail, Skip uint64
	Stopped, Set     bool
	Ring             int
	Gen              uint64
	Why              MaskSkip // why the last capture was not compared, "" when it was
	Cut              bool     // it was, but its range ends before part of the mask
}

// Counts are the test's counts now.
// TRLC-LINKS: REQ-DSO-014
func (x *FrameMask) Counts() MaskCounts {
	x.mu.Lock()
	set, ring, gen, why, cut := x.mask != nil, len(x.ring), x.gen, x.why, x.cut
	x.mu.Unlock()
	return MaskCounts{
		Mode: x.MaskMode(), Pass: x.pass.Load(), Fail: x.fail.Load(), Skip: x.skip.Load(),
		Stopped: x.stopped.Load(), Set: set, Ring: ring, Gen: gen, Why: why, Cut: cut && why == "",
	}
}

// Test compares frame f, captured with basis, with the mask, its trigger
// posFrac across the screen, counts the verdict, keeps a failure and reports
// whether the run stops on it (stop-on-fail). With the test off it only
// notes what a new mask is comparable with. OWNER.
// TRLC-LINKS: REQ-DSO-014
func (x *FrameMask) Test(f *sample.Frame, posFrac float64, averaged bool, basis MaskBasis) (fail, stop bool) {
	mode := int(x.mode.Load())
	if f == nil {
		return false, false
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	m := x.mask
	if m == nil || m.WinCols <= 0 {
		return false, false
	}
	var tr *sample.Trace
	for i := range f.Traces {
		if f.Traces[i].Ch == m.Ch && !f.Traces[i].Unread {
			tr = &f.Traces[i]
		}
	}
	valid := f.Len()
	fits := tr != nil && !averaged && f.TriggerAt >= 0 && valid > 0 && !f.Flags.Has(sample.Roll)
	if fits && !x.basisOK {
		x.basis, x.basisOK = basis, true
		if m.Taken.Scale.PerCode == 0 {
			m.Taken = MaskTaken(tr)
		}
		if !m.PosOK {
			m.PosFrac, m.PosOK = posFrac, true
		}
	}
	if mode == MaskOff {
		return false, false
	}
	// another coupling: other volts; another trigger event: other times stand
	// at its columns
	x.why = ""
	if !fits {
		return x.skipped(unfit(f, tr, averaged))
	}
	if why := x.moved(basis); why != "" {
		return x.skipped(why)
	}
	w, lo, hi, end, ok := x.window(x.onTrace(m, tr), f, valid, posFrac)
	if !ok {
		return x.skipped(MaskSkipTimebase)
	}
	seq := x.ordinal.Add(1)
	left := int(math.Round(f.TriggerAt - float64(w)*posFrac))
	failCol, failCode, failSample, tested := -1, 0, 0, 0
	for j := end; j < w-end; j++ {
		s := left + j
		if s < 0 || s >= valid || lo[j] > hi[j] {
			continue // off the record, or no mask column covers its time
		}
		tested++
		if v := tr.Format.Code8(tr.Word(s)); v < lo[j] || v > hi[j] {
			failCol, failCode, failSample = j, int(v), s
			break
		}
	}
	switch {
	case failCol < 0 && tested == 0: // a window wholly off the record would pass on nothing
		return x.skipped(MaskSkipWindow)
	case failCol < 0:
		x.pass.Add(1)
		return false, false
	}
	x.fail.Add(1)
	from, to := failStretch(left, w, valid, failSample)
	mf := MaskFail{
		Valid: to - from, Seq: seq, EdgeX: f.TriggerAt - float64(from), SampleS: f.SampleS, WinCols: w,
		AtNs: int64(time.Since(x.t0)), FailCol: failCol, FailCode: failCode, FailSample: failSample - from, First: from, Ch: tr.Ch,
	}
	for i := range f.Traces {
		if ch := f.Traces[i].Ch; ch == 0 || ch == 1 {
			mf.Taken[ch], mf.Zoom[ch] = MaskTaken(&f.Traces[i]), x.zoomNow(ch)
		}
		switch f.Traces[i].Ch {
		case 0:
			mf.C1 = view8Copy(&f.Traces[i], from, to)
		case 1:
			mf.C2 = view8Copy(&f.Traces[i], from, to)
		}
	}
	if len(x.ring) == MaskRingCap { // the oldest goes, and its codes with it
		copy(x.ring, x.ring[1:])
		x.ring[MaskRingCap-1] = mf
	} else {
		x.ring = append(x.ring, mf)
	}
	if mode == MaskStopFail {
		x.stopped.Store(true)
		return true, true
	}
	return true, false
}

// maskFailMost is the most samples of a channel a failure keeps: the ring of
// two channels' then stays within a megabyte.
const maskFailMost = 1 << 16

// failStretch is the part [from, to) of a frame of valid samples a failure at
// sample at keeps: the screen, w samples from left on, with half of one on
// either side, and of a longer one the part about the failure.
// TRLC-LINKS: REQ-DSO-014
func failStretch(left, w, valid, at int) (from, to int) {
	from, to = max(left-w/2, 0), min(left+w+w/2, valid)
	if to-from > maskFailMost {
		from = min(max(at-maskFailMost/2, from), to-maskFailMost)
		to = from + maskFailMost
	}
	return from, to
}

// view8Copy is a copy of samples [from, to) of tr on the 8-bit view, as many
// as it has.
// TRLC-LINKS: REQ-DSO-014
func view8Copy(tr *sample.Trace, from, to int) []uint8 {
	to = min(to, tr.Valid, max(len(tr.Codes8), len(tr.Codes16)))
	out := make([]uint8, max(to-from, 0))
	for i := range out {
		out[i] = tr.Format.Code8(tr.Word(from + i))
	}
	return out
}

// skipped counts a capture that was not compared, and keeps why. x.mu is held.
// TRLC-LINKS: REQ-DSO-014
func (x *FrameMask) skipped(why MaskSkip) (fail, stop bool) {
	x.why = why
	x.skip.Add(1)
	return false, false
}

// unfit is why frame f, with tr the mask's trace, cannot stand at a mask.
// TRLC-LINKS: REQ-DSO-014
func unfit(f *sample.Frame, tr *sample.Trace, averaged bool) MaskSkip {
	switch {
	case tr == nil:
		return MaskSkipChannel
	case averaged:
		return MaskSkipAverage
	case f.Flags.Has(sample.Roll):
		return MaskSkipRoll
	case f.TriggerAt < 0:
		return MaskSkipNoTrig
	}
	return MaskSkipWindow
}

// moved is what has changed since the mask's first capture that moves the
// picture under it, "" for nothing. x.mu is held.
// TRLC-LINKS: REQ-DSO-014
func (x *FrameMask) moved(basis MaskBasis) MaskSkip {
	switch {
	case basis.Coupling != x.basis.Coupling:
		return MaskSkipCoupling
	case !basis.Equal(x.basis):
		return MaskSkipTrigger
	}
	return ""
}

// maskEnd is how many columns at either end of a screen are not tested: a
// frame is placed on the mask to a column and a half (the trigger's place and
// the window's are rounded), and what stood just off the screen while the
// mask was built is in none of its columns.
const maskEnd = 2

// window is the frame's screen window in its own samples and the mask's
// bounds for each of them: the mask's columns when the frame samples the
// screen as the mask was built, its trigger in the same place, else the mask
// read through trigger-relative time. The samples at the screen's ends that
// reach past what the mask saw are not tested: end of them either side, or lo
// over hi in a mask read through time. ok is false for a frame of another
// timebase or span. x.mu is held.
// TRLC-LINKS: REQ-DSO-014
func (x *FrameMask) window(m *Mask, f *sample.Frame, valid int, posFrac float64) (w int, lo, hi []uint8, end int, ok bool) {
	w = f.WinPoints
	if w <= 0 || w > valid {
		w = valid
	}
	if m.TdivS > 0 && m.TdivS != f.Snapshot.TdivS && f.Snapshot.TdivS > 0 {
		return w, nil, nil, 0, false
	}
	peak := f.Content == sample.PeakPairs
	if w == m.WinCols && math.Abs(posFrac-m.PosFrac) < 1e-9 && (m.SampleS == 0 || m.SampleS == f.SampleS) && m.PeakDetect == peak {
		return w, m.Lo, m.Hi, maskEnd, true
	}
	cols := min(m.WinCols, len(m.Lo), len(m.Hi))
	if cols <= 0 || !(f.SampleS > 0) || !(m.SampleS > 0) {
		return w, nil, nil, 0, false
	}
	span := float64(m.WinCols) * m.SampleS
	if math.Abs(float64(w)*f.SampleS-span) > 0.01*span+0.5*math.Max(f.SampleS, m.SampleS) {
		return w, nil, nil, 0, false
	}
	key := MaskMapKey{Mask: m, W: w, SampleS: f.SampleS, Peak: peak, PosFrac: posFrac}
	if x.mapped.Key == key {
		return w, x.mapped.Lo, x.mapped.Hi, 0, true
	}
	ratio, reach := f.SampleS/m.SampleS, 1.0
	if peak {
		reach = 2
	}
	lo, hi = make([]uint8, w), make([]uint8, w)
	for i := range w {
		jc := (float64(i)-float64(w)*posFrac)*ratio + float64(m.WinCols)*m.PosFrac
		a, b := int(math.Floor(jc-reach*ratio-0.5)), int(math.Ceil(jc+reach*ratio+0.5))
		l, h := uint8(255), uint8(0)
		if a < 0 || b >= cols {
			// The sample reads past the mask's first or last column, where the
			// mask saw no signal: an edge standing at the screen's end is in
			// this frame and in no column. Not tested.
			lo[i], hi[i] = l, h
			continue
		}
		for j := a; j <= b; j++ {
			l, h = min(l, m.Lo[j]), max(h, m.Hi[j])
		}
		lo[i], hi[i] = l, h
	}
	x.mapped = MaskMapState{Key: key, Lo: lo, Hi: hi}
	return w, lo, hi, 0, true
}

// MaskFromFrame builds a mask around channel ch of frame f, its trigger
// posFrac across a screen of divsH divisions: each screen column's sample
// on the 8-bit view, widened by xDivs divisions either way in time and
// yDivs divisions either way in level (a pass/fail mask made from the
// current waveform). Nil when f has no samples of the channel (one that was
// off stands in the frame as a flat line) or no trigger.
// TRLC-LINKS: REQ-DSO-014
func MaskFromFrame(f *sample.Frame, ch int, posFrac, xDivs, yDivs float64, divsH int) *Mask {
	if f == nil || f.TriggerAt < 0 || divsH <= 0 {
		return nil
	}
	var tr *sample.Trace
	for i := range f.Traces {
		if f.Traces[i].Ch == ch && !f.Traces[i].Unread {
			tr = &f.Traces[i]
		}
	}
	valid := f.Len()
	w := f.WinPoints
	if w <= 0 || w > valid {
		w = valid
	}
	if tr == nil || w <= 0 {
		return nil
	}
	lo, hi := make([]uint8, w), make([]uint8, w)
	left := int(math.Round(f.TriggerAt - float64(w)*posFrac))
	for j := range w {
		lo[j], hi[j] = 255, 0 // a column off the record stays untested
		if s := left + j; s >= 0 && s < valid {
			v := tr.Format.Code8(tr.Word(s))
			lo[j], hi[j] = v, v
		}
	}
	cols := int(math.Round(xDivs * float64(w) / float64(divsH)))
	codes := int(math.Round(yDivs * tr.CodesPerDiv8()))
	m := BuildMaskFromEnvelope(lo, hi, w, cols, codes, ch)
	if m != nil {
		m.TdivS, m.SampleS, m.FrameIdent = f.Snapshot.TdivS, f.SampleS, true
		m.PeakDetect = f.Content == sample.PeakPairs
		m.PosFrac, m.PosOK, m.Taken = posFrac, true, MaskTaken(tr)
	}
	return m
}
