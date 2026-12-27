// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
)

// Device-side mask testing flow (docs/zonemask-plan.md §3): the MASK page
// (re-press ACQUIRE past REF) builds a golden envelope from N live locked
// frames on the TRIGGER SOURCE channel, dilates it by the selected tolerance
// preset and installs it in the engine. Zones stay web-only in v1 (drawing
// rectangles with knobs is a poor fit; the mask flow is the device-native use).

// maskTols are the Tol softkey presets: ±samples horizontal / ±codes
// vertical at an 8-bit converter's 25 codes a division (maskTolCodes
// restates them at a trace's own scale, so a preset is the same fraction of
// a division on any converter). The floor rule (plan §1.4): horizontal must
// cover trigger-point jitter, vertical ≥ ~3× the noise σ.
var maskTols = [][2]int{{3, 6}, {5, 8}, {8, 12}, {12, 20}}

// maskTolCodes is a preset's vertical tolerance tol (codes at 25 a
// division) in the codes of a trace of cpd codes a division on the 8-bit
// view.
// TRLC-LINKS: REQ-DSO-139
func maskTolCodes(tol int, cpd float64) int {
	if cpd == defaultCodesPerDiv {
		return tol
	}
	return max(int(math.Round(float64(tol)*cpd/defaultCodesPerDiv)), 1)
}

// maskBuildStart launches a build with the page's current settings. Refuses
// while one is running, without a frame source, or when the trigger-source
// channel is not DC-coupled (zone/mask test RAW capture codes; AC/GND are
// display-only transforms here — what the user sees would not be what is
// tested; same guard as the web).
// It reads the newest frame: not for a caller under the frame source's lock
// (maskBuildFrom).
// TRLC-LINKS: REQ-DSO-139
func (c *Controller) maskBuildStart() { c.maskBuildFrom(true) }

// maskBuildFrom is maskBuildStart; look says to read the newest frame first,
// so that a clipped trace is refused at once and not at the build's first
// capture. OnFrame, whose caller holds the frame source's lock, must not look.
// TRLC-LINKS: REQ-DSO-139
func (c *Controller) maskBuildFrom(look bool) {
	c.mu.Lock()
	if c.maskBuilding {
		c.mu.Unlock()
		return
	}
	if c.frameFn == nil {
		c.mu.Unlock()
		c.maskNone("")
		return
	}
	n, tol := c.maskN, maskTols[c.maskTol%len(maskTols)]
	c.maskBuilding = true
	gen := c.maskGen
	c.mu.Unlock()
	st := c.eng.Snapshot()
	ch := c.chOf(st.TrigSource)
	c.mu.Lock()
	c.maskBuildCh = ch
	c.mu.Unlock()
	if c.fe != nil && c.fe.Coupling(ch) != dsp.CoupleDC {
		c.maskNone(fmt.Sprintf("MASK: set C%d coupling to DC first", ch+1))
		return
	}
	if look && c.maskClips(ch) { // on the screen now: said at once, not after the first capture
		c.maskNone(maskClipped(ch))
		return
	}
	c.eng.SetRunning(true) // the build needs live frames
	c.maskSetMsg(fmt.Sprintf("MASK: building 0/%d", n))
	if !c.job(func() { c.maskBuildRun(gen, n, tol[0], tol[1], ch, st.TrigPosFrac) }) {
		c.maskNone("MASK: build failed - the scope has stopped")
	}
}

// maskNone ends a build that made no mask, msg why: no later build tests by
// itself for it, and the test a master had switched off while it averaged goes
// on with the mask still there.
// TRLC-LINKS: REQ-DSO-139, REQ-DSO-218
func (c *Controller) maskNone(msg string) {
	c.mu.Lock()
	back := c.maskBack
	c.maskBuilding, c.maskAutoTest, c.maskAutoMode, c.maskBack = false, false, 0, 0
	c.mu.Unlock()
	if st := c.eng.Snapshot(); back != 0 && st.MaskSet && st.MaskMode == 0 {
		c.eng.SetMaskMode(back)
	}
	if msg != "" {
		c.maskSetMsg(msg)
	}
}

// maskClips reports that ch is clipped in the newest frame, one a mask could
// be built from.
// TRLC-LINKS: REQ-DSO-139
func (c *Controller) maskClips(ch int) (clipped bool) {
	c.frameFn(func(f *sample.Frame) {
		if f != nil && c.maskTakes(f) {
			low, high := measure.TraceClips(&f.Traces[ch], min(f.Len(), len(f.Codes8(ch))))
			clipped = low || high
		}
	})
	return clipped
}

// maskClipped is why no mask is built of a clipped trace.
// TRLC-LINKS: REQ-DSO-139
func maskClipped(ch int) string {
	return fmt.Sprintf("MASK: build failed - C%d is clipped: raise its V/div", ch+1)
}

// maskTakes reports a frame a mask is built from: triggered, of samples in
// their order, captured with the settings of now.
// TRLC-LINKS: REQ-DSO-139
func (c *Controller) maskTakes(f *sample.Frame) bool {
	if f.TriggerAt < 0 || f.SampleS <= 0 || f.Flags.Has(sample.Envelope) || blockAvgRE.MatchString(f.Cond.Filter) {
		return false
	}
	st := c.eng.Snapshot()
	if st.Running && otherCapture(&st, f) {
		return false
	}
	return f.Content != sample.PeakPairs || f.Flags.Has(sample.Ordered) || st.AcqMode == engine.AcqPeak
}

// maskGivenUp says why a mask of n frames is not built further with got of them
// taken: "" while it is. unlocked captures were not taken, the newest came at.
// TRLC-LINKS: REQ-DSO-139
func maskGivenUp(running bool, got, n, unlocked int, at time.Time) string {
	switch {
	case !running:
		return "MASK: build failed - the scope was stopped"
	case unlocked >= maskUnlocked && got == 0, unlocked >= maskUnlocked*n:
		return "MASK: build failed - no locked frames: put the trigger level on the signal"
	case time.Since(at) >= captureGap:
		return "MASK: build failed - no captures come"
	}
	return ""
}

// maskBuildRun accumulates the per-column envelope over n distinct locked
// frames (window()-consistent mapping, same as the engine test point) and
// installs the dilated mask, unless the mask was cleared since the build
// started (gen). It ends without one when the scope is stopped, when captures
// keep coming with none of them locked, or when none come. Runs off the panel
// goroutine; only touches the engine through thread-safe entry points.
// TRLC-LINKS: REQ-DSO-139
func (c *Controller) maskBuildRun(gen uint64, n, tolT, tolV, ch int, posFrac float64) {
	if math.IsNaN(posFrac) || posFrac < 0 || posFrac > 1 {
		posFrac = 0.5
	}
	var lo, hi []uint8
	win, got := 0, 0
	var sampleS, tdivS, cpd float64
	var peak, clipped bool
	var taken sample.Trace
	var lastSeq, set uint64 // set: the settings the frames are captured with
	c.mu.Lock()
	shown := c.ui.touch
	c.mu.Unlock()
	defer c.maskGrown.Store(nil)
	defer c.failed(func() {
		if !c.maskCleared(gen) {
			c.maskNone("MASK: build failed - " + errFault.Error())
		}
	})
	why := ""
	unlocked, newest := 0, time.Now() // the captures not taken, and when the last capture came
	for got < n && !clipped && why == "" && !c.maskCleared(gen) {
		time.Sleep(60 * time.Millisecond)
		running := c.eng.Snapshot().Running // before the look: a stopped scope's last capture is seen
		ok, fresh := false, false
		c.frameFn(func(f *sample.Frame) {
			if f == nil || f.Seq == lastSeq {
				return
			}
			fresh, lastSeq = true, f.Seq
			if !c.maskTakes(f) {
				return
			}
			sig := f.Codes8(ch)
			valid := min(f.Len(), len(sig))
			if valid == 0 {
				return
			}
			// what a clipped trace hides, its mask would pass
			if low, high := measure.TraceClips(&f.Traces[ch], valid); low || high {
				clipped = true
				return
			}
			w := f.WinPoints
			if w <= 0 || w > valid {
				w = valid
			}
			if win != w || sampleS != f.SampleS || tdivS != f.Snapshot.TdivS || peak != (f.Content == sample.PeakPairs) || set != f.CaptureGen {
				// A stopped full record can precede the first live preview.
				// Start a new envelope when acquisition geometry changes.
				if win != 0 { // the trigger was moved too, maybe
					if at := c.eng.Snapshot().TrigPosFrac; at >= 0 && at <= 1 {
						posFrac = at
					}
				}
				got, set = 0, f.CaptureGen
				sampleS, tdivS, peak = f.SampleS, f.Snapshot.TdivS, f.Content == sample.PeakPairs
				cpd, taken = traceCodesPerDiv(f, ch), engine.MaskTaken(&f.Traces[ch])
				win = w
				lo = make([]uint8, win)
				hi = make([]uint8, win)
				for j := range lo {
					lo[j] = 255
				}
			}
			foldEnvelope(lo, hi, sig[:valid], int(math.Round(f.TriggerAt-float64(win)*posFrac)))
			ok = true
		})
		if ok {
			got++
			if shown {
				c.maskGrown.Store(&maskGrowing{got: got, of: n, mask: &engine.Mask{
					Lo: slices.Clone(lo), Hi: slices.Clone(hi), WinCols: win, Ch: ch, TdivS: tdivS, SampleS: sampleS, PosFrac: posFrac, PosOK: true, Taken: taken,
				}})
			}
			if got%8 == 0 {
				c.maskSetMsg(fmt.Sprintf("MASK: building %d/%d", got, n))
			}
		}
		if fresh {
			newest = time.Now()
			if !ok {
				unlocked++
			}
		}
		why = maskGivenUp(running, got, n, unlocked, newest)
	}
	switch {
	case c.maskCleared(gen): // the mask was cleared while this one was built
		c.maskNone("")
		return
	case clipped:
		c.maskNone(maskClipped(ch))
		return
	case got < n:
		c.maskNone(why)
		return
	}
	m := engine.BuildMaskFromEnvelope(lo, hi, win, tolT, maskTolCodes(tolV, cpd), ch)
	if m == nil {
		c.maskNone("MASK: build failed")
		return
	}
	m.FrameIdent, m.TdivS, m.SampleS, m.PeakDetect = true, tdivS, sampleS, peak
	m.PosFrac, m.PosOK, m.Taken = posFrac, true, taken
	c.eng.SetMask(m)
	defer func() {
		if c.maskCleared(gen) && !c.ending() { // while it was set: that stands
			c.eng.SetMaskMode(0)
			c.eng.SetMask(nil)
			c.maskSetMsg("")
		}
	}()
	c.noteMaskSetup()
	c.mu.Lock()
	auto, mode := c.maskAutoTest, max(c.maskAutoMode, 1)
	c.maskBuilding, c.maskAutoTest, c.maskAutoMode, c.maskBack = false, false, 0, 0
	c.mu.Unlock()
	if auto { // the COMPARE MASK row, or a master, builds and starts the test in one push
		c.eng.SetMaskMode(mode)
		c.eng.ClearMaskFails()
		c.maskSetMsg("")
		return
	}
	c.maskSetMsg(fmt.Sprintf("MASK: ready (%d frames, C%d) - set Mode to Test", got, ch+1))
}

// maskGrowing is a mask while it is built: the captures' extremes so far, which
// have no tolerance yet, and how many captures of how many.
type maskGrowing struct {
	mask    *engine.Mask
	got, of int
}

// foldEnvelope widens the column extremes lo, hi by a frame's samples sig
// from left on (column j is sample left+j; those off the record stay as
// they are): the columns on the record found once, not tested each.
// TRLC-LINKS: REQ-DSO-139
func foldEnvelope(lo, hi, sig []uint8, left int) {
	j0, j1 := max(0, -left), min(len(lo), len(sig)-left)
	if j0 >= j1 {
		return
	}
	lo, hi, src := lo[j0:j1], hi[j0:j1], sig[left+j0:left+j1]
	for j, v := range src { // stores only where a column widens: few once it settles
		if v < lo[j] {
			lo[j] = v
		}
		if v > hi[j] {
			hi[j] = v
		}
	}
}

// maskUnlocked is how many captures, none of them locked, tell a build that the
// trigger is off the signal; so many a capture asked for end one that locks now
// and then.
const maskUnlocked = 64

// maskCleared reports whether the mask was cleared since gen.
// TRLC-LINKS: REQ-DSO-139
func (c *Controller) maskCleared(gen uint64) bool {
	if c.ending() {
		return true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.maskGen != gen
}

// clearMask removes the mask: its test goes off, its counts and captured
// failures are zeroed, and a build or master stack under way, which would
// install a mask when done, is stopped. DEFAULT SETUP clears it this way.
// TRLC-LINKS: REQ-DSO-139, REQ-DSO-218
func (c *Controller) clearMask() {
	c.mu.Lock()
	stacking := c.stack != nil
	c.mu.Unlock()
	if stacking { // first: one that ends just now starts a build
		c.stackCancel("", false)
	}
	c.mu.Lock()
	c.maskGen++
	c.maskAutoTest, c.maskAutoMode, c.maskBack = false, 0, 0
	c.mu.Unlock()
	c.eng.SetMaskMode(0)
	c.eng.SetMask(nil)
	c.eng.ClearMaskFails()
	c.maskSetMsg("")
}

// ClearMask is clearMask for the web pages (their Clear mask: /api/mask with
// no envelope), run on the panel goroutine like a key.
// TRLC-LINKS: REQ-DSO-139, REQ-DSO-162
func (c *Controller) ClearMask() {
	c.onPanel(func() {
		c.clearMask()
		c.afterInput()
	})
}

// clearMaskAction is Clear mask on the COMPARE sheet and in the master
// review: clearMask, said on the LCD.
// TRLC-LINKS: REQ-DSO-139, REQ-DSO-218
func (c *Controller) clearMaskAction() error {
	c.mu.Lock()
	stacking := c.stack != nil
	c.mu.Unlock()
	c.clearMask()
	if stacking {
		c.toast("Mask cleared, and the master being stacked cancelled", 1600*time.Millisecond)
	} else {
		c.toast("Mask cleared", 1200*time.Millisecond)
	}
	return nil
}

// maskSkipText is the count of captures the mask cannot be compared with (a
// timebase, coupling or trigger other than it was built with), after the
// passes and fails wherever they show: without it a test that stopped testing
// would read as passing. "" with none.
// TRLC-LINKS: REQ-DSO-139
func maskSkipText(s *sv) string {
	if s.st.MaskSkip <= 0 {
		return ""
	}
	return "  skip " + itoa(int(s.st.MaskSkip))
}

// maskWhys are what keeps the mask test from comparing the captures, as the
// scope says it.
var maskWhys = map[engine.MaskSkip]string{
	engine.MaskSkipChannel:  "its channel is off",
	engine.MaskSkipAverage:  "Average is on",
	engine.MaskSkipRoll:     "roll view",
	engine.MaskSkipNoTrig:   "no trigger",
	engine.MaskSkipCoupling: "coupling changed",
	engine.MaskSkipTrigger:  "trigger changed",
	engine.MaskSkipTimebase: "time/div changed",
	engine.MaskSkipWindow:   "no samples under it",
}

// maskWhy is what keeps the running mask test from comparing the last
// capture, "" when it was compared or no test is on.
// TRLC-LINKS: REQ-DSO-014, REQ-DSO-139
func maskWhy(s *sv) string {
	if s.st.MaskMode == 0 || !s.st.MaskSet || s.st.MaskWhy == "" {
		return ""
	}
	if t, ok := maskWhys[engine.MaskSkip(s.st.MaskWhy)]; ok {
		return t
	}
	return s.st.MaskWhy
}

// notTesting is maskWhy after the counts, "" when the test compares.
// TRLC-LINKS: REQ-DSO-014, REQ-DSO-139
func notTesting(s *sv) string {
	if why := maskWhy(s); why != "" {
		return "  not testing: " + why
	}
	if s.st.MaskCut {
		return "  part off range"
	}
	return ""
}

// maskMoved reports a mask that fits the captures no more until it is built
// again or the setting put back.
// TRLC-LINKS: REQ-DSO-014
func maskMoved(s *sv) bool {
	switch engine.MaskSkip(s.st.MaskWhy) {
	case engine.MaskSkipCoupling, engine.MaskSkipTrigger, engine.MaskSkipTimebase:
		return maskWhy(s) != ""
	case engine.MaskSkipChannel, engine.MaskSkipAverage, engine.MaskSkipRoll, engine.MaskSkipNoTrig, engine.MaskSkipWindow:
	}
	return false
}

// maskSetMsg sets the mask build's status line.
// TRLC-LINKS: REQ-DSO-139
func (c *Controller) maskSetMsg(s string) {
	c.mu.Lock()
	c.maskMsg = s
	c.mu.Unlock()
}

// MaskStatus returns the build/status line for the LCD HUD ("" when idle).
// TRLC-LINKS: REQ-DSO-139
func (c *Controller) MaskStatus() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.maskMsg
}
