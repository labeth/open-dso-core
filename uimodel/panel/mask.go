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
// TRLC-LINKS: REQ-DSO-139
func (c *Controller) maskBuildStart() {
	c.mu.Lock()
	if c.maskBuilding || c.frameFn == nil {
		c.mu.Unlock()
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
		c.maskSetMsg(fmt.Sprintf("MASK: set C%d coupling to DC first", ch+1))
		c.mu.Lock()
		c.maskBuilding = false
		c.mu.Unlock()
		return
	}
	clipped := false // on the screen now: said at once, not after the first capture
	c.frameFn(func(f *sample.Frame) {
		if f != nil && c.maskTakes(f) {
			low, high := measure.TraceClips(&f.Traces[ch], min(f.Len(), len(f.Codes8(ch))))
			clipped = low || high
		}
	})
	if clipped {
		c.maskSetMsg(maskClipped(ch))
		c.mu.Lock()
		c.maskBuilding = false
		c.mu.Unlock()
		return
	}
	c.eng.SetRunning(true) // the build needs live frames
	c.maskSetMsg(fmt.Sprintf("MASK: building 0/%d", n))
	if !c.job(func() { c.maskBuildRun(gen, n, tol[0], tol[1], ch, st.TrigPosFrac) }) {
		c.maskSetMsg("MASK: build failed - the scope has stopped")
		c.mu.Lock()
		c.maskBuilding = false
		c.mu.Unlock()
	}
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

// maskBuildRun accumulates the per-column envelope over n distinct locked
// frames (window()-consistent mapping, same as the engine test point) and
// installs the dilated mask, unless the mask was cleared since the build
// started (gen). Runs off the panel goroutine; only touches the engine
// through thread-safe entry points.
// TRLC-LINKS: REQ-DSO-139
func (c *Controller) maskBuildRun(gen uint64, n, tolT, tolV, ch int, posFrac float64) {
	if math.IsNaN(posFrac) || posFrac < 0 || posFrac > 1 {
		posFrac = 0.5
	}
	var lo, hi []uint8
	win, got := 0, 0
	var sampleS, tdivS, cpd float64
	var peak, clipped bool
	var lastSeq, set uint64 // set: the settings the frames are captured with
	c.mu.Lock()
	shown := c.ui.touch
	c.mu.Unlock()
	defer c.maskGrown.Store(nil)
	start := time.Now()
	for tries := 0; got < n && !clipped && tries < n*20 && !c.maskCleared(gen); tries++ {
		// no locked frame at all: the trigger is off the signal; say so now,
		// not after n*20 tries (2.5 min at 128 frames)
		if got == 0 && time.Since(start) > maskNoLockWait {
			break
		}
		time.Sleep(60 * time.Millisecond)
		ok := false
		c.frameFn(func(f *sample.Frame) {
			if f == nil || f.Seq == lastSeq || !c.maskTakes(f) {
				return
			}
			lastSeq = f.Seq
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
				got, set = 0, f.CaptureGen
				sampleS, tdivS, peak = f.SampleS, f.Snapshot.TdivS, f.Content == sample.PeakPairs
				cpd = traceCodesPerDiv(f, ch)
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
					Lo: slices.Clone(lo), Hi: slices.Clone(hi), WinCols: win, Ch: ch, TdivS: tdivS, SampleS: sampleS, PosFrac: posFrac, PosOK: true,
				}})
			}
			if got%8 == 0 {
				c.maskSetMsg(fmt.Sprintf("MASK: building %d/%d", got, n))
			}
		}
	}
	c.mu.Lock()
	c.maskBuilding = false
	cleared := c.maskGen != gen || c.ending()
	c.mu.Unlock()
	if cleared { // the mask was cleared while this one was built
		return
	}
	if clipped {
		c.maskSetMsg(maskClipped(ch))
		return
	}
	if got < 8 || win == 0 {
		c.maskSetMsg("MASK: build failed - no locked frames: put the trigger level on the signal")
		return
	}
	m := engine.BuildMaskFromEnvelope(lo, hi, win, tolT, maskTolCodes(tolV, cpd), ch)
	if m == nil {
		c.maskSetMsg("MASK: build failed")
		return
	}
	m.FrameIdent, m.TdivS, m.SampleS, m.PeakDetect = true, tdivS, sampleS, peak
	m.PosFrac, m.PosOK = posFrac, true
	c.eng.SetMask(m)
	c.noteMaskSetup()
	c.mu.Lock()
	auto, mode := c.maskAutoTest, max(c.maskAutoMode, 1)
	c.maskAutoTest, c.maskAutoMode = false, 0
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

// maskNoLockWait is how long a build waits for its first locked frame.
var maskNoLockWait = 5 * time.Second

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
	c.maskGen++
	c.maskAutoTest = false
	stacking := c.stack != nil
	c.mu.Unlock()
	if stacking {
		c.stackCancel("", false)
	}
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
// V/div, offset, timebase or trigger other than it was built with), after the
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
	engine.MaskSkipScale:    "V/div or probe changed",
	engine.MaskSkipPosition: "position changed",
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
	return ""
}

// maskMoved reports a mask that fits the captures no more until it is built
// again or the setting put back.
// TRLC-LINKS: REQ-DSO-014
func maskMoved(s *sv) bool {
	switch engine.MaskSkip(s.st.MaskWhy) {
	case engine.MaskSkipScale, engine.MaskSkipPosition, engine.MaskSkipCoupling, engine.MaskSkipTrigger, engine.MaskSkipTimebase:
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
