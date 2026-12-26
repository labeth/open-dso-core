// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/analysis"
	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// COMPARE (REQ-DSO-218): rows MASTER, REF A, REF B, MASK and MATH with a
// live difference readout. COMPARE again stacks a master: it averages N
// captures of the trigger source with the engine's Average mode, stores the
// result as REF A, restores the acquisition, builds the mask from the live
// raw captures after it (as the MASK row does) and turns the test on with
// zeroed counters. A
// master is refused while the trigger source does not repeat from capture
// to capture (the mask build's own rule), with what to change.

// Compare rows.
const (
	cmpMaster = iota
	cmpRefA
	cmpRefB
	cmpMask
	cmpMath
	numCmpRows
)

// stackState is a master being stacked (guarded by Controller.mu).
type stackState struct {
	n, src            int
	prevMode, prevAvg int
	prevMask          int
	seq0              uint64
	frames            int // captures seen while stacking
	got               int // captures the average holds (the frame says)
	pending           bool
}

// stabCols is the repeat test's resolution: screen columns compared.
const stabCols = 400

// screenExtremes maps a channel's window onto the columns of lows and highs in divisions at
// the live scale: each column's lowest and highest sample, as the trace draws
// them. The repeat test holds each capture's column midpoints against the
// band the other's extremes cover (analysis.RepeatsBand): a probe's
// few-nanosecond ringing after an edge, caught at another depth or in the
// next column by another capture, widens the band and moves no midpoint out.
// TRLC-LINKS: REQ-DSO-218
func screenExtremes(f *sample.Frame, s *sv, ch int, lows, highs []float64) bool {
	valid := framecalc.Valid(f)
	if len(f.Codes8(ch)) < valid {
		return false
	}
	cols := len(lows)
	highs = highs[:cols]
	g := geom{valid: valid, winCols: f.WinPoints, edgeX: f.TriggerAt, sampleS: f.SampleS, tdivS: f.Snapshot.TdivS}
	left, win := windowOf(g, s)
	sig := framecalc.Channel(f, ch, valid)
	// The display coupling moves every sample alike, clamped to the codes'
	// range (dsp.CoupleDisplay): the extremes are moved, not a copy of the
	// record.
	shift, gnd := 0, s.cpl[ch] == dsp.CoupleGND
	if s.cpl[ch] == dsp.CoupleAC {
		shift = dsp.DCShift(sig)
	}
	z, up := placed(f, s, ch)
	// Column x ends where x+1 starts: one floor a column, and from a
	// non-negative left the floor is the conversion's truncation (no float
	// compare, which stalls this core's pipeline).
	pos := func(x int) float64 { return left + float64(x)*float64(win)/float64(cols) }
	trunc := left >= 0 && pos(cols) < 1<<31
	next := floorInt(pos(0))
	for x := range lows {
		start := next
		if trunc {
			next = int(pos(x + 1))
		} else {
			next = floorInt(pos(x + 1))
		}
		lo := clampInt(start, 0, valid-1)
		hi := clampInt(next-1, lo, valid-1)
		mn, mx := dsp.MinMax8(sig[lo : hi+1])
		switch {
		case gnd:
			mn, mx = sample.Mid8, sample.Mid8
		case shift != 0:
			mn, mx = uint8(min(max(int(mn)+shift, 0), 255)), uint8(min(max(int(mx)+shift, 0), 255))
		}
		lows[x], highs[x] = (float64(mn)-sample.Mid8)*z+up, (float64(mx)-sample.Mid8)*z+up
	}
	return true
}

// floorInt is int(math.Floor(v)) for the sample position of a screen
// column: math.Floor is a software routine on this ARM and this runs per
// column per frame. Out of int32 range, or NaN, it defers to math.Floor.
// TRLC-LINKS: REQ-DSO-218
func floorInt(v float64) int {
	if !(v > -1<<31 && v < 1<<31) {
		return int(math.Floor(v))
	}
	i := int(v)
	if float64(i) > v {
		i--
	}
	return i
}

// screenPoints is channel ch of f at the LCD's RefCols screen columns, in
// divisions of the analog range about the centre, sampled as a reference
// stores them (screenColumns: the record at each column's start, linear when
// the frame interpolates): a reference stored from the capture on screen is
// 0 apart from it, and the web page's difference readout, which samples the
// live record at the reference's columns, reads what the LCD reads.
// TRLC-LINKS: REQ-DSO-218, REQ-DSO-227
func screenPoints(f *sample.Frame, s *sv, ch int) []float64 {
	valid := framecalc.Valid(f)
	if len(f.Codes8(ch)) < valid {
		return nil
	}
	g := geom{valid: valid, winCols: f.WinPoints, edgeX: f.TriggerAt, sampleS: f.SampleS, tdivS: f.Snapshot.TdivS}
	left, win := windowOf(g, s)
	sig := framecalc.Channel(f, ch, valid)
	if s.cpl[ch] != dsp.CoupleDC {
		sig = dsp.CoupleDisplay(sig, s.cpl[ch])
	}
	z, up := placed(f, s, ch)
	out := make([]float64, RefCols)
	for x := range out {
		pos := min(max(left+float64(x)*float64(win)/RefCols, 0), float64(valid-1))
		i := int(pos)
		v := float64(sig[i])
		if f.Flags.Has(sample.Interp) && i+1 < valid {
			v += (float64(sig[i+1]) - v) * (pos - float64(i))
		}
		out[x] = (v-sample.Mid8)*z + up
	}
	return out
}

// stabK is what the repeat test depends on, compared as a value (floats by
// their bits): built each frame, it formats nothing.
type stabK struct {
	src, trigType, acq, zoom, serial int
	cpl                              [maxChans]int
	vdiv, offV, probe                [maxChans]uint64
	tdiv, pos, zoomOff, holdoff      uint64
	rising                           bool
	trigLevel                        instrument.TrigLevelSaved
}

// stabKey is the repeat test's dependencies now.
// TRLC-LINKS: REQ-DSO-218
func stabKey(s *sv) stabK {
	b := math.Float64bits
	k := stabK{
		src: s.chOf(s.st.TrigSource), trigType: s.st.TrigType, acq: s.st.AcqMode, zoom: s.zoom, serial: s.st.SerialMode,
		cpl:  s.cpl,
		tdiv: b(s.st.TdivS), pos: b(s.st.TrigPosFrac), zoomOff: b(s.zoomOff), holdoff: b(s.st.HoldoffS),
		rising: s.st.TrigRising, trigLevel: s.trigSaved,
	}
	for ch := range s.nch {
		k.vdiv[ch], k.offV[ch], k.probe[ch] = b(s.vert[ch].vdiv), b(s.offV[ch]), b(s.probe[ch])
	}
	return k
}

// stabFrame tests the trigger source's capture against the previous one.
// TRLC-LINKS: REQ-DSO-218
func (c *Controller) stabFrame(a *anaState, s *sv, f *sample.Frame) {
	src := s.chOf(s.st.TrigSource)
	if s.st.AcqMode == engine.AcqAverage || !s.captured[src] || f.Flags.Has(sample.Envelope) {
		a.stabLows, a.stabHighs = nil, nil
		return
	}
	if k := stabKey(s); k != a.stabKey {
		a.stabKey, a.stabLows, a.stabHighs, a.stabRes, a.stabFed = k, nil, nil, nil, frameKey{}
	}
	if staleFrame(s, f) {
		return
	}
	now := c.now()
	if d := now.Sub(a.stabAt); a.stabLows != nil && d >= 0 && d < stabEvery {
		return // tested a moment ago
	}
	if seen(&a.stabFed, keyOf(f)) {
		return // tested already
	}
	a.stabAt = now
	if a.stabBuf[0] == nil {
		for i := range a.stabBuf {
			a.stabBuf[i] = make([]float64, 2*stabCols)
		}
	}
	buf := a.stabBuf[0] // the one the last tested capture is not in
	lows, highs := buf[:stabCols:stabCols], buf[stabCols:]
	if !screenExtremes(f, s, src, lows, highs) {
		return
	}
	a.stabBuf[0], a.stabBuf[1] = a.stabBuf[1], a.stabBuf[0]
	if a.stabLows != nil {
		win := max(f.WinPoints, 1)
		slack := max(1, int(math.Round(6*float64(stabCols)/float64(win))))
		ok := analysis.RepeatsBand(a.stabLows, a.stabHighs, lows, highs, 0.25, slack)
		if len(a.stabRes) >= stabN { // the oldest out, in place
			a.stabRes = a.stabRes[:copy(a.stabRes, a.stabRes[len(a.stabRes)-stabN+1:])]
		}
		a.stabRes = append(a.stabRes, ok)
	}
	a.stabLows, a.stabHighs = lows, highs
}

// stabVerdict is how many of the last captures repeated; ok is false while
// there are too few to tell.
// TRLC-LINKS: REQ-DSO-218
func stabVerdict(a *anaState) (nOK, n int, stable, ok bool) {
	n = len(a.stabRes)
	if n < stabMin {
		return 0, n, false, false
	}
	for _, r := range a.stabRes {
		if r {
			nOK++
		}
	}
	return nOK, n, float64(nOK) >= 0.75*float64(n), true
}

// refDiffFrame compares each stored reference with the live trace.
// TRLC-LINKS: REQ-DSO-218
func (c *Controller) refDiffFrame(a *anaState, s *sv, f *sample.Frame) {
	src := s.chOf(s.st.TrigSource)
	c.mu.Lock()
	refs := c.refs
	c.mu.Unlock()
	for i, r := range refs {
		d := refDiffResult{}
		switch {
		case !r.has:
		case !s.captured[src]:
			d.why = fmt.Sprintf("C%d is off", src+1)
		case r.tdiv > 0 && math.Abs(r.tdiv-s.st.TdivS) > r.tdiv*1e-6:
			d.why = "stored at " + si(r.tdiv, "s") + "/div"
		case f.Flags.Has(sample.Envelope):
			d.why = "no sampled frame"
		default:
			codes := r.cs[src]
			live := screenPoints(f, s, src)
			if len(codes) != RefCols || live == nil {
				d.why = "no trace"
				break
			}
			vdivLive := s.vert[src].rng
			offLive := drawnOffset(s, src) / hal.ProbeFactor(s.probe[src]) // as the plot draws them: none on a coupled trace
			// compared at the probe tip, each through its own probe (as the
			// web's difference): the reference's tip volts at the live probe
			probes := hal.ProbeFactor(r.probe[src]) / hal.ProbeFactor(s.probe[src])
			ref := make([]float64, RefCols)
			for x, v := range codes {
				volts := ((float64(v)-sample.Mid8)*r.vdiv[src]/r.codesPerDiv(src) - r.off[src]) * probes
				ref[x] = (volts + offLive) / vdivLive
			}
			for x := range live { // live in divisions of the analog range
				live[x] /= float64(max(s.vert[src].zoom, 1))
			}
			mx, rms, pct := anaRefDiff(live, ref, 0.5)
			vt := vdivLive * s.probe[src]
			d = refDiffResult{ok: !math.IsNaN(mx), max: mx * vt, rms: rms * vt, pct: pct}
		}
		a.refDiff[i] = d
	}
}

// ---- the master ----

var blockAvgRE = regexp.MustCompile(`\baverage (\d+)/(\d+)`)

// stackStart is COMPARE again (and the sheet's Stack master): average the
// trigger source into a master, unless it does not repeat. A refusal's
// error is the notice the LCD shows, so a remote says it in the same words.
// TRLC-LINKS: REQ-DSO-218
func (c *Controller) stackStart() error {
	s := c.snap()
	src := s.chOf(s.st.TrigSource)
	if !s.chDisp[src] {
		err := fmt.Errorf("No master: the trigger source CH%d is off, and the master is stacked from it", src+1) //nolint:staticcheck // ST1005: the error is the notice the LCD shows, a capitalised sentence
		c.toast(err.Error(), 1800*time.Millisecond)
		return err
	}
	c.mu.Lock()
	stacking := c.stack != nil
	c.mu.Unlock()
	if stacking {
		return nil // already stacking (in its own Average)
	}
	// The master is tested against raw live captures, and whether the source
	// repeats is judged on raw captures: in Average neither holds. A master
	// started there would average a source that does not repeat and restore
	// Average, so its mask never comes, or fails every capture once the
	// acquisition goes back to Normal.
	if s.st.AcqMode == engine.AcqAverage {
		err := fmt.Errorf("No master: the acquisition is Average - set it to Normal, so the master can check that C%d repeats", src+1) //nolint:staticcheck // ST1005: the error is the notice the LCD shows, a capitalised sentence
		c.toast(err.Error(), 2800*time.Millisecond)
		return err
	}
	c.amu.Lock()
	nOK, n, stable, known := stabVerdict(&c.ana)
	c.amu.Unlock()
	if known && !stable {
		err := fmt.Errorf("No master: C%d differs between captures by over 0.25 div (%d/%d repeat) - set a stable trigger, or quieten its noise and glitches", src+1, nOK, n) //nolint:staticcheck // ST1005: the error is the notice the LCD shows, a capitalised sentence
		c.toast(err.Error(), 2800*time.Millisecond)
		return err
	}
	c.mu.Lock()
	if c.stack != nil {
		c.mu.Unlock()
		return nil
	}
	st := &stackState{n: c.stackN, src: src, prevMode: s.st.AcqMode, prevAvg: s.st.AvgCount, prevMask: s.st.MaskMode, seq0: s.st.Seq}
	c.stack = st
	c.mu.Unlock()
	if s.st.MaskMode != 0 {
		c.eng.SetMaskMode(0) // the averaged captures are not tested
	}
	c.eng.SetAvgCount(st.n)
	c.eng.SetAcqMode(engine.AcqAverage)
	if !s.st.Running {
		_ = c.setRun(0) // cannot fail
	}
	if c.hd.Load() != nil { // its run cell says how to stop
		c.toast(fmt.Sprintf("Averaging %d captures of CH%d", st.n, src+1), 2000*time.Millisecond)
		return nil
	}
	c.toast(fmt.Sprintf("Stacking %d captures of C%d for the master - F5 again cancels", st.n, src+1), 2000*time.Millisecond)
	return nil
}

// stackCount is how many captures the frame's average holds.
// TRLC-LINKS: REQ-DSO-218
func stackCount(f *sample.Frame, st *stackState) int {
	if m := blockAvgRE.FindStringSubmatch(f.Cond.Filter); m != nil {
		k, _ := strconv.Atoi(m[1])
		return k
	}
	return st.frames
}

// stackProgress follows a stack after each frame; it reports when the
// master is complete. A changed acquisition stops it, keeping the change.
// TRLC-LINKS: REQ-DSO-218
func (c *Controller) stackProgress(f *sample.Frame) bool {
	st := c.eng.Snapshot()
	c.mu.Lock()
	sk := c.stack
	if sk == nil || sk.pending {
		c.mu.Unlock()
		return false
	}
	if st.AcqMode != engine.AcqAverage || st.AvgCount != sk.n {
		c.mu.Unlock()
		c.stackCancel("Master stopped: the acquisition was changed", true)
		return false
	}
	if st.Running && otherCapture(&st, f) {
		c.mu.Unlock()
		return false // an average of before the master's settings
	}
	if f.Seq != sk.seq0 {
		sk.frames++
		sk.seq0 = f.Seq
	}
	sk.got = stackCount(f, sk)
	done := sk.got >= sk.n
	if done {
		sk.pending = true
	}
	c.mu.Unlock()
	return done
}

// stackStatus is the stack's progress for the pane: captures so far.
// TRLC-LINKS: REQ-DSO-218
func (c *Controller) stackStatus() (n, of, src int, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stack == nil {
		return 0, 0, 0, false
	}
	return min(c.stack.got, c.stack.n), c.stack.n, c.stack.src, true
}

// stackFinish stores the averaged frame as REF A, restores the acquisition
// and builds the mask from the live raw captures after it, as the MASK row
// does, then starts the test. The average is the reference the eye compares
// with; it is no mask: averaging captures that jitter by a fraction of a
// sample flattens a probe's few-nanosecond ringing, and every raw capture
// would ring outside a mask drawn around it.
// TRLC-LINKS: REQ-DSO-218
func (c *Controller) stackFinish(f *sample.Frame) {
	c.mu.Lock()
	st := c.stack
	c.mu.Unlock()
	if st == nil {
		return
	}
	c.captureRefFrom(f, 0)
	same := c.chOf(c.eng.Snapshot().TrigSource) == st.src
	c.eng.SetAcqMode(st.prevMode)
	c.eng.SetAvgCount(st.prevAvg)
	c.mu.Lock()
	if c.stack != st { // cancelled meanwhile
		c.mu.Unlock()
		return
	}
	// the stack ends with its master in place: a page reading the row sees
	// "stacking" until it reads the master, never "none" between
	c.stack = nil
	c.ui.hasMaster, c.ui.masterN, c.ui.masterSrc, c.ui.masterT = true, st.n, st.src, c.now()
	c.ui.cmpRow = cmpMask
	msg := fmt.Sprintf("Master in REF A (%d captures) - building its mask from live captures", st.n)
	c.maskBack = st.prevMask
	if same {
		c.maskAutoTest, c.maskAutoMode = true, choose(st.prevMask == 2, 2, 1)
	} else {
		msg = fmt.Sprintf("Master in REF A (%d captures); no mask (the trigger source changed)", st.n)
	}
	c.toastLocked(msg, 2600*time.Millisecond)
	c.mu.Unlock()
	c.maskSetMsg("")
	if same {
		c.maskBuildStart()
	} else {
		c.maskNone("")
	}
	c.publish()
}

// LentAcq is the acquisition the user set while a master's stack averages in
// its own (settings.Panel).
// TRLC-LINKS: REQ-DSO-218, REQ-DSO-089
func (c *Controller) LentAcq() (mode, avg int, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stack == nil {
		return 0, 0, false
	}
	return c.stack.prevMode, c.stack.prevAvg, true
}

// stackCancel stops a stack: the acquisition is restored unless the user
// changed it (keepAcq), the mask test mode is put back.
// TRLC-LINKS: REQ-DSO-218
func (c *Controller) stackCancel(why string, keepAcq bool) {
	c.mu.Lock()
	st := c.stack
	c.stack = nil
	c.mu.Unlock()
	if st == nil {
		return
	}
	if !keepAcq {
		c.eng.SetAcqMode(st.prevMode)
		c.eng.SetAvgCount(st.prevAvg)
	} else if c.eng.Snapshot().AcqMode != engine.AcqAverage {
		c.eng.SetAvgCount(st.prevAvg) // their new mode stays; the stack's depth goes
	}
	if c.eng.Snapshot().MaskMode != st.prevMask {
		c.eng.SetMaskMode(st.prevMask)
	}
	if why == "" {
		why = "Master cancelled - acquisition restored"
	}
	if st.prevMask != 0 {
		why += ", mask counts restarted"
	}
	c.toast(why, 2000*time.Millisecond)
}

// ---- rows ----

// mathNext is the MATH row's order: Off, C1-C2, C2-C1, C1+C2, C1xC2.
var mathNext = map[int]int{0: 2, 2: 3, 3: 1, 1: 4, 4: 0}

// mathNames name the math functions.
var mathNames = []string{"Off", "C1+C2", "C1-C2", "C2-C1", "C1xC2"}

// maskNext is the MASK row push once a mask exists: its test off, counting,
// stopping on a fail, off again. The push never removes the mask: the
// sheet's Clear mask and the master review's F3 do.
var maskNext = map[int]int{0: 1, 1: 2, 2: 0}

// cmpAdjust is Adjust in COMPARE: the row.
// TRLC-LINKS: REQ-DSO-218, REQ-DSO-213
func (c *Controller) cmpAdjust(dir int) {
	c.mu.Lock()
	c.ui.cmpRow = clampInt(c.ui.cmpRow+dir, 0, numCmpRows-1)
	c.mu.Unlock()
}

// cmpAction is the Adjust push in COMPARE: the row's action.
// TRLC-LINKS: REQ-DSO-218
func (c *Controller) cmpAction() {
	s := c.snap()
	switch s.ui.cmpRow {
	case cmpMaster:
		if s.stacking {
			c.stackCancel("", false) // as F5 again does
			return
		}
		next := stackDepths[0]
		for i, n := range stackDepths {
			if n == s.stackN {
				next = stackDepths[(i+1)%len(stackDepths)]
			}
		}
		c.mu.Lock()
		c.stackN = next
		c.toastLocked(fmt.Sprintf("Master depth %d captures - F5 again stacks it", next), 1400*time.Millisecond)
		c.mu.Unlock()
	case cmpRefA, cmpRefB:
		i := s.ui.cmpRow - cmpRefA
		if !s.refHas[i] {
			if err := c.storeRef(i); err != nil {
				c.toast(err.Error(), 1500*time.Millisecond)
			}
			return
		}
		_ = c.showRef(i, !s.refShow[i]) // the reference is held (checked above)
		c.toast(fmt.Sprintf("REF %c %s", 'A'+i, choose(s.refShow[i], "hidden", "shown")), 900*time.Millisecond)
	case cmpMask:
		if s.st.MaskSet {
			next := maskNext[s.st.MaskMode]
			_ = c.setMaskMode(next) // cannot fail
			c.toast("Mask test: "+[]string{"off (the mask is kept)", "counting (pass/fail)", "stops on the first fail"}[next], 1400*time.Millisecond)
			return
		}
		src := s.chOf(s.st.TrigSource)
		if !s.chDisp[src] {
			c.toast(fmt.Sprintf("The trigger source CH%d is off", src+1), 1500*time.Millisecond)
			return
		}
		c.mu.Lock()
		c.maskAutoTest = true
		c.mu.Unlock()
		c.maskBuildStart()
	case cmpMath:
		next := mathNext[s.mathMode]
		_ = c.setMath(next) // cannot fail
		c.toast("Math "+mathNames[next], 900*time.Millisecond)
	}
}

// cmpActionText is what the selected row's push does, at its right end.
// TRLC-LINKS: REQ-DSO-218
func cmpActionText(s *sv, row int) string {
	switch row {
	case cmpMaster:
		if s.stacking {
			return pushCancelStack
		}
		next := stackDepths[0]
		for i, n := range stackDepths {
			if n == s.stackN {
				next = stackDepths[(i+1)%len(stackDepths)]
			}
		}
		return fmt.Sprintf("push: depth %d", next)
	case cmpRefA, cmpRefB:
		i := row - cmpRefA
		if !s.refHas[i] {
			return "push: store"
		}
		return "push: " + choose(s.refShow[i], "hide", "show")
	case cmpMask:
		if s.st.MaskSet {
			return "push: " + map[int]string{1: "stop on fail", 2: "test off", 0: "count"}[s.st.MaskMode]
		}
		return fmt.Sprintf("push: build from C%d", s.chOf(s.st.TrigSource)+1)
	}
	return "push: math " + mathNames[mathNext[s.mathMode]]
}

// labelCancelStack is what F5 again, and the push on the master's row, do
// while a master is stacked.
const (
	labelCancelStack = "cancel stack"
	pushCancelStack  = "push: " + labelCancelStack
)

// cmpAgainText is what COMPARE again does now.
// TRLC-LINKS: REQ-DSO-218
func (c *Controller) cmpAgainText(s *sv) string {
	if s.stacking {
		return labelCancelStack
	}
	c.amu.Lock()
	_, _, stable, known := stabVerdict(&c.ana)
	c.amu.Unlock()
	if known && !stable && s.st.AcqMode != engine.AcqAverage {
		return "needs a stable trigger"
	}
	if c.hd.Load() != nil {
		return "stack master" // no review there: the button stacks at once
	}
	return "review master"
}

// RepeatCaption is COMPARE's word on the trigger source: whether it repeats
// capture after capture (a master or a mask needs it), and warn when it does
// not or is off. The web's COMPARE shows the same line.
// TRLC-LINKS: REQ-DSO-218
func (c *Controller) RepeatCaption() (string, bool) {
	caption, col := c.repeatCaption(c.snap())
	return caption, col == wsview.Warn
}

// repeatCaption is RepeatCaption's text and colour.
// TRLC-LINKS: REQ-DSO-218
func (c *Controller) repeatCaption(s *sv) (string, wsview.Col) {
	src := s.chOf(s.st.TrigSource)
	c.amu.Lock()
	nOK, n, stable, known := stabVerdict(&c.ana)
	c.amu.Unlock()
	caption, capCol := join("trigger source C", itoa(src+1)), wsview.Text
	switch {
	case !s.chDisp[src]:
		caption, capCol = caption+" is off", wsview.Warn
	case s.stacking || s.st.AcqMode == engine.AcqAverage:
		caption += ": averaging"
	case !s.st.Running && !known:
		caption += ": stopped"
	case !known:
		caption += ": checking that it repeats..."
	case stable:
		caption += fmt.Sprintf(" repeats (%d/%d captures fit the last one)", nOK, n)
	default:
		caption, capCol = caption+fmt.Sprintf(" does not repeat within 0.25 div (%d/%d): trigger, noise or glitches", nOK, n), wsview.Warn
	}
	return caption, capCol
}

// repeatBrief is repeatCaption for the instrument frame's sub-bar: "CH1
// repeats · 12 of 12 captures".
// TRLC-LINKS: REQ-DSO-218
func (c *Controller) repeatBrief(s *sv) (string, wsview.Col) {
	src := s.chOf(s.st.TrigSource)
	c.amu.Lock()
	nOK, n, stable, known := stabVerdict(&c.ana)
	c.amu.Unlock()
	name := join("CH", itoa(src+1))
	switch {
	case !s.chDisp[src]:
		return join("Trigger source ", name, " is off"), wsview.Warn
	case s.stacking || s.st.AcqMode == engine.AcqAverage:
		return join(name, " · averaging"), wsview.Text
	case !s.st.Running && !known:
		return join(name, " · stopped"), wsview.Text
	case !known:
		return join(name, " · checking that it repeats"), wsview.Text
	case stable:
		return join(name, " repeats · ", itoa(nOK), " of ", itoa(n), " captures"), wsview.Text
	}
	return join(name, " does not repeat · ", itoa(nOK), " of ", itoa(n), " captures"), wsview.Warn
}

// cmpPane builds the COMPARE pane.
// TRLC-LINKS: REQ-DSO-218
func (c *Controller) cmpPane(s *sv) *wsview.CmpPane {
	p := &wsview.CmpPane{}
	p.Title = "COMPARE"
	src := s.chOf(s.st.TrigSource)
	c.amu.Lock()
	_, _, stable, known := stabVerdict(&c.ana)
	diffs := c.ana.refDiff
	c.amu.Unlock()
	p.Caption, p.CapCol = c.repeatBrief(s)
	sel := clampInt(s.ui.cmpRow, 0, numCmpRows-1)
	for i := range numCmpRows {
		r := wsview.CmpRow{Sel: i == sel, InfoCol: wsview.Text, ExtraCol: wsview.Text}
		switch i {
		case cmpMaster:
			r.Name = "MASTER"
			k, of, ssrc, stackOn := c.stackStatus()
			switch {
			case stackOn:
				r.Info, r.InfoCol = fmt.Sprintf("Averaging %d of %d · CH%d", k, of, ssrc+1), wsview.Amber
				r.Bar, r.BarN, r.BarOf = true, k, of
				r.BarNote, r.BarNoteCol = "averaging - then REF A + mask, test raw", wsview.Dim
				if !s.st.Running {
					r.BarNote, r.BarNoteCol = "stopped - Run/Stop continues", wsview.Warn
				}
			case known && !stable && s.st.AcqMode != engine.AcqAverage:
				r.Info, r.InfoCol = "needs a stable trigger", wsview.Warn
				r.Extra, r.ExtraCol = "Trig Menu: holdoff or another edge; or a BUS serial trigger", wsview.Warn
			case s.ui.hasMaster:
				r.Info = fmt.Sprintf("REF A: %d × CH%d · %.0f s ago", s.ui.masterN, s.ui.masterSrc+1, s.now.Sub(s.ui.masterT).Seconds())
				r.Extra, r.ExtraCol = "mask from the live captures after it", wsview.Dim
			default:
				r.Info, r.InfoCol = join("depth ", itoa(s.stackN), " captures of C", itoa(src+1)), wsview.Dim
				r.Extra, r.ExtraCol = "F5 again: average, store REF A, build the mask, test raw", wsview.Dim
			}
		case cmpRefA, cmpRefB:
			k := i - cmpRefA
			r.Name = [2]string{"REF A", "REF B"}[k]
			if !s.refHas[k] {
				r.Info, r.InfoCol = "empty", wsview.Dim
			} else {
				c.mu.Lock()
				ref := c.refs[k]
				c.mu.Unlock()
				r.Info = join(choose(s.refShow[k], "Shown", "Hidden"), " · ", refScale(s, &ref, src), " · ", si(ref.tdiv, "s"), "/div")
				d := diffs[k] //nolint:gosec // G602: k is 0 or 1 (REF A, REF B), diffs is [2]
				switch {
				case d.why != "":
					r.Extra = d.why
				case d.ok:
					r.Extra = join("Max |Δ| ", qty(d.max, "V", 3), " · RMS ", qty(d.rms, "V", 3), " · ", fixed(d.pct, 1), "% within 0.5 div")
				}
			}
		case cmpMask:
			r.Name = "MASK"
			maskRow(s, &r)
		case cmpMath:
			r.Name = "MATH"
			r.Info = mathNames[clampInt(s.mathMode, 0, 4)]
			if s.mathMode == 0 {
				r.InfoCol = wsview.Dim
			}
		}
		if r.Sel {
			r.Action = cmpActionText(s, i)
		}
		r.Info, r.Extra, r.BarNote = upperFirst(r.Info), upperFirst(strings.ReplaceAll(r.Extra, "  ", " · ")), upperFirst(r.BarNote)
		p.Rows[i] = r
	}
	p.Tool = toolLine(s, wsview.Seg{Key: ctlAdjust, Job: "row"}, wsview.Seg{Key: ctlPush, Job: "row action"})
	p.Again = join("F5 again: ", c.cmpAgainText(s))
	return p
}

// refScale is the V/div reference ref is drawn at on channel ch, the live
// trace's: it is drawn at its volts. Another one it was stored at is said.
// TRLC-LINKS: REQ-DSO-138, REQ-DSO-218
func refScale(s *sv, ref *refWave, ch int) string {
	stored := si(ref.vdiv[ch]*hal.ProbeFactor(ref.probe[ch]), "V") + "/div"
	if live := si(s.vdivTip(ch), "V") + "/div"; live != stored && s.chDisp[ch] {
		return live + " (stored at " + stored + ")"
	}
	return stored
}

// maskRow is the COMPARE pane's MASK row: none, building, or the test's
// mode and its counts.
// TRLC-LINKS: REQ-DSO-218
func maskRow(s *sv, r *wsview.CmpRow) {
	if !s.st.MaskSet {
		r.Info, r.InfoCol = "none", wsview.Dim
		if s.maskBusy {
			r.Info, r.InfoCol = "building...", wsview.Amber
		}
		return
	}
	r.Info = []string{"built, test off", "counting", "stops on a fail"}[clampInt(s.st.MaskMode, 0, 2)]
	switch why := maskWhy(s); {
	case s.st.MaskMode == 0:
	case why != "": // the counts are of the captures before
		r.Info, r.InfoCol = "not testing: "+why, wsview.Warn
		r.Extra = fmt.Sprintf("pass %d  fail %d", s.st.MaskPass, s.st.MaskFail) + maskSkipText(s)
		if maskMoved(s) {
			r.Extra = "build new  " + r.Extra
		}
		r.ExtraCol = wsview.Amber
	default:
		tot := s.st.MaskPass + s.st.MaskFail
		r.Extra = fmt.Sprintf("pass %d  fail %d", s.st.MaskPass, s.st.MaskFail)
		if tot > 0 {
			r.Extra += fmt.Sprintf("  (%.1f%% fail)", 100*float64(s.st.MaskFail)/float64(tot))
		}
		if skip := maskSkipText(s); skip != "" {
			r.Extra += skip
			r.ExtraCol = wsview.Amber
		}
	}
	if s.st.MaskFail > 0 {
		r.ExtraCol = wsview.Stop
	}
}
