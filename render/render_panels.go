// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"fmt"
	"sync"
	"time"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// measFor throttles the full-record auto-measurement to readout rate. The HUD
// bottom line and the MEASURE panel both recomputed measure.Compute (a full
// min/max/sum/sum²/histogram pass over 20480 samples, per channel) at EVERY LCD
// render (~8 Hz) — 11% of the core on the device profile, for a text readout
// that only needs to refresh a few times a second. Within one frame (same Seq +
// params) both surfaces share the identical Result, keeping HUD↔panel agreement
// exact; across frames the previous Result is reused until measRefresh elapses.
// The scale/coupling params key the cache so a knob turn recomputes immediately.
// The previous Result stands only for a record like its own: a running scope's,
// with the same extremes to a few codes (measAlike). A bus line idle in one
// record and busy in the next read 399 mV under a 3.5 V trace, and kept it on
// a scope stopped within the refresh.
// Seq==0 (hand-built test frames) bypasses the cache entirely. The mutex covers
// the /api/screen.png render running on the HTTP goroutine. The record comes
// uncoupled, and samples [a, b) of it are measured: the coupling is applied
// (over the whole of it, as drawn) only where a measurement is taken.
const measRefresh = 250 * time.Millisecond

// measSlot is a channel's measurement kept, and what it was taken of.
type measSlot struct {
	seq, content uint64
	at           time.Time
	vpc, off, ss float64
	probe        float64
	cpl          int
	m            *measure.Result
	lo, hi       uint8 // the measured record's extremes, uncoupled
}

var (
	measMu     sync.Mutex
	measSlots  [MaxChans]measSlot
	measCouple []uint8 // room for a coupled record; a Result keeps none of it
	measHeld   bool    // the refresh waits: DrawnWith.Again draws
)

// DrawnWith is what a picture was drawn with besides its frame and HUD, for the
// same picture to be drawn again: its readouts' measurements, which the clock
// refreshes, and the places the panes and the readings hold, which a count of
// pictures lets go (paneHold, readHold).
type DrawnWith struct {
	meas           [MaxChans]measSlot
	kind, n, under int
	at             readPlace
	free           int
}

// Take keeps what the picture just drawn was drawn with.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-168
func (d *DrawnWith) Take() {
	measMu.Lock()
	d.meas = measSlots
	measMu.Unlock()
	paneHold.mu.Lock()
	d.kind, d.n, d.under = paneHold.kind, paneHold.n, paneHold.under
	paneHold.mu.Unlock()
	readHold.mu.Lock()
	d.at, d.free = readHold.at, readHold.free
	readHold.mu.Unlock()
}

// put makes d what the next picture is drawn with; again: that is the picture
// drawn before, and counts for nothing.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-168
func (d *DrawnWith) put(again bool) {
	measMu.Lock()
	measSlots, measHeld = d.meas, again
	measMu.Unlock()
	paneHold.mu.Lock()
	paneHold.kind, paneHold.n, paneHold.under, paneHold.still = d.kind, d.n, d.under, again
	paneHold.mu.Unlock()
	readHold.mu.Lock()
	readHold.at, readHold.free, readHold.still = d.at, d.free, again
	readHold.mu.Unlock()
}

// Again runs draw on what was taken, however long ago; what the next picture is
// drawn with is as before after it.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-168
func (d *DrawnWith) Again(draw func()) {
	var now DrawnWith
	now.Take()
	d.put(true)
	defer now.put(false)
	draw()
}

// measAlike is how many codes a record's extremes may differ from the
// measured record's for its reading to stand until the refresh.
const measAlike = 3

// alike reports extremes a and b within measAlike codes.
// TRLC-LINKS: REQ-DSO-021
func alike(a, b uint8) bool { return max(a, b)-min(a, b) <= measAlike }

// TRLC-LINKS: REQ-DSO-021
func measFor(ch int, f *sample.Frame, sig []uint8, q []uint16, seq uint64, vpc, off, ss, probe float64, cpl int, running bool) *measure.Result {
	content := f.ContentID
	part := func(sig []uint8, q []uint16) *measure.Result {
		return measure.ComputeAcquisition(dsp.CoupleDisplay(sig, cpl), q, vpc, off, ss, cpl, f.Cond.Guard)
	}
	if seq == 0 || ch < 0 || ch >= MaxChans {
		return measure.OfFrame(f, sig, q, part)
	}
	measMu.Lock()
	defer measMu.Unlock()
	c := &measSlots[ch]
	// The same record re-shown at a new V/div or offset reads the same volts:
	// a knob turn on a deep stopped record must not re-measure it.
	if c.m != nil && content != 0 && c.content == content && c.probe == probe && c.ss == ss && c.cpl == cpl {
		return c.m
	}
	if c.m != nil && c.vpc == vpc && c.off == off && c.ss == ss && c.cpl == cpl {
		if seq == c.seq && content == c.content {
			return c.m
		}
		if running && (measHeld || time.Since(c.at) < measRefresh) {
			if lo, hi := measure.ExtremesOf(f, sig); alike(lo, c.lo) && alike(hi, c.hi) {
				return c.m
			}
		}
	}
	c.lo, c.hi = measure.ExtremesOf(f, sig)
	m := measure.OfFrame(f, sig, q, func(sig []uint8, q []uint16) *measure.Result {
		return measure.ComputeAcquisition(dsp.CoupleDisplayInto(&measCouple, sig, cpl), q, vpc, off, ss, cpl, f.Cond.Guard)
	})
	c.seq, c.content, c.at, c.vpc, c.off, c.ss, c.probe, c.cpl, c.m = seq, content, time.Now(), vpc, off, ss, probe, cpl, m
	return m
}

// timedSlots hold each channel's envelope timing with the measurement it was
// taken on: while measFor answers with the same measurement (the same frame,
// or the readouts' refresh not yet due) the timing is that one's too. Taken
// again for every readout of every picture it was a tenth of the core.
var timedSlots [MaxChans]struct {
	base, timed  *measure.Result
	vpc, off, ss float64
}

// timedFor is take(base), or the one taken on the same base and scale.
// TRLC-LINKS: REQ-DSO-021
func timedFor(ch int, base *measure.Result, cache bool, vpc, off, ss float64, take func(*measure.Result) *measure.Result) *measure.Result {
	if !cache || base == nil || ch < 0 || ch >= MaxChans {
		return take(base)
	}
	measMu.Lock()
	defer measMu.Unlock()
	t := &timedSlots[ch]
	if t.base != base || t.vpc != vpc || t.off != off || t.ss != ss {
		t.base, t.timed, t.vpc, t.off, t.ss = base, take(base), vpc, off, ss
	}
	return t.timed
}

// reads reports that the readouts of frame f are shown: it holds samples, taken
// at the settings of now (sample.Frame.Reads).
// TRLC-LINKS: REQ-DSO-311
func (hud *HUD) reads(f *sample.Frame) bool {
	return f != nil && f.Len() > 0 && f.Reads(hud.Running, hud.ScaleGen)
}

// chanMeasure is one channel's calibrated measurement of the frame, as the
// readouts show it (the probe-scaled V/div, the software coupling, the
// display invert); nil without the channel.
// TRLC-LINKS: REQ-DSO-021
func chanMeasure(f *sample.Frame, hud HUD, ch int) *measure.Result {
	valid := frameValid(f)
	if ch < 0 || ch >= MaxChans || len(f.Codes8(ch)) < valid {
		return nil
	}
	sig := f.Codes8(ch)[:valid]
	c := hud.Ch[ch]
	probe, cpl := hal.ProbeFactor(c.Probe), c.Cpl
	vpc, off := c.scale(codesPerDiv(f))
	if cpl != dsp.CoupleDC { // match the displayed (coupled) trace
		off = 0
	}
	q := frameQ(f, ch)
	seq := f.Seq
	if !hud.reads(f) {
		seq = 0 // for the layout alone: kept for no other picture
	}
	m := measFor(ch, f, sig, q, seq, vpc, off, hud.SampleS, probe, cpl, hud.Running)
	if f.Content == sample.PeakPairs {
		m = timedFor(ch, m, seq != 0, vpc, off, hud.SampleS, func(m *measure.Result) *measure.Result {
			return measure.OfFrame(f, sig, nil, func(sig []uint8, _ []uint16) *measure.Result {
				return m.OfEnvelope(f, ch, dsp.CoupleDisplay(sig, cpl), vpc, off, hud.SampleS, cpl)
			})
		})
	}
	if clip := frameClipped(f)[ch]; clip.any() {
		m = m.WithClip(clip.low, clip.high)
	}
	// After the timing: the invert swaps rise and fall and complements the
	// duty, which the envelope's timing would otherwise put back.
	if c.Inv {
		m = m.Inverted() // measure what the inverted trace shows
	}
	return m
}

// edgeArrow draws a small filled arrow with its tip at (x, y), pointing
// along (dx, dy): one of left, right, up, down.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-217
func edgeArrow(sf Canvas, x, y, dx, dy int, c Color) {
	for d := range 7 {
		for w := -d / 2; w <= d/2; w++ {
			sf.SetPixel(x-dx*d+w*absI(dy), y-dy*d+w*absI(dx), c)
		}
	}
}

// trigX is the trigger position's column, -1 when the screen does not show
// it (trigFrac).
// TRLC-LINKS: REQ-DSO-021
func trigX(p plotArea, f *sample.Frame, hud HUD) int {
	frac, ok := trigFrac(f, hud)
	if !ok {
		return -1
	}
	return min(int(frac*float64(p.w)), p.w-1)
}

// trigAway is the side of the screen the trigger is off: -1 left, 1 right, 0 on
// it or no record to say.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-321
func trigAway(f *sample.Frame, hud HUD) int {
	switch frac, _ := trigFrac(f, hud); {
	case frac < 0:
		return -1
	case frac > 1:
		return 1
	}
	return 0
}

// trigFrac is where across the screen the trigger shows: the trigger
// position, or zoomed, where the trace's window (traceWindow, centred on the
// trigger plus the pan) puts it; false when that is off the screen.
// TRLC-LINKS: REQ-DSO-021
func trigFrac(f *sample.Frame, hud HUD) (float64, bool) {
	frac := hud.TrigPosFrac
	if !(frac >= 0 && frac <= 1) {
		frac = 0.5
	}
	if hud.Zoom > 1 && f != nil && f.Codes8Len() > 0 {
		valid := frameValid(f)
		win, xc, posFrac := traceWindow(f, hud, valid)
		anchor := f.TriggerAt
		if anchor < 0 {
			anchor = float64(valid) / 2
		}
		frac = (anchor - (xc - float64(win)*posFrac)) / float64(win)
	}
	return frac, frac >= 0 && frac <= 1
}

// TRLC-LINKS: REQ-DSO-021
func frameQ(f *sample.Frame, ch int) []uint16 { return f.Precision(ch) }

// clipCache holds the last published frame's rail state: scanning a stopped
// 1 M-sample record on every repaint takes as long as drawing it. A published
// frame's Seq is unique; Seq 0 is never cached.
var clipCache struct {
	sync.Mutex
	seq   uint64
	valid int
	clip  [MaxChans]clipEnds
}

// clipEnds are the converter's ends a trace stands at.
type clipEnds struct{ low, high bool }

// any reports a clipped trace.
// TRLC-LINKS: REQ-DSO-021
func (c clipEnds) any() bool { return c.low || c.high }

// frameClipped reports the rails each channel's codes stand at.
// TRLC-LINKS: REQ-DSO-021
func frameClipped(f *sample.Frame) [MaxChans]clipEnds {
	valid := frameValid(f) // clamp to len(C1) — f.Valid can exceed the slice
	clipCache.Lock()
	defer clipCache.Unlock()
	if f.Seq != 0 && clipCache.seq == f.Seq && clipCache.valid == valid {
		return clipCache.clip
	}
	var clip [MaxChans]clipEnds
	for ch := range min(len(f.Traces), MaxChans) {
		if c := f.Codes8(ch); len(c) >= valid {
			clip[ch].low, clip[ch].high = measure.TraceClips(&f.Traces[ch], valid)
		}
	}
	clipCache.seq, clipCache.valid, clipCache.clip = f.Seq, valid, clip
	return clip
}

// RedrawStatusSlot clears the slot (as wide as its widest text) and draws it
// again, so the LCD loop can turn the spinner without re-rendering a deep
// frame — which would steal the CPU from the very readout being shown.
// TRLC-LINKS: REQ-DSO-168
func RedrawStatusSlot(sf Canvas, hud HUD) {
	useSkinOf(&hud)
	defer skin.RUnlock()
	redrawShellSlot(sf, hud)
}

// colorOf maps a wsview colour to the palette.
// TRLC-LINKS: REQ-DSO-211
func colorOf(c wsview.Col) Color {
	switch c {
	case wsview.Dim:
		return colDim
	case wsview.Amber:
		return colTrig
	case wsview.Stop:
		return colStale
	case wsview.Run:
		return colOK
	case wsview.Warn:
		return colWarn
	case wsview.C1:
		return colC1
	case wsview.C2:
		return colC2
	case wsview.C3:
		return chanColor(2)
	case wsview.C4:
		return chanColor(3)
	case wsview.Math:
		return colMath
	case wsview.SR:
		return colSR
	case wsview.Mask:
		return colMask
	case wsview.Screen:
		return colBG
	case wsview.Cursor:
		return colCursor
	case wsview.Text:
	}
	return colInfo
}

// inkOf is colorOf in the instrument frame, where amber is the trigger's
// only: what the model marks with it is plain text there.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-334
func inkOf(c wsview.Col) Color {
	if c == wsview.Amber {
		return cFg
	}
	return colorOf(c)
}

// trigTag names a trigger that is no plain edge for the readout: the serial
// match, the pulse or slope condition, the video line, a zone trigger ("" for
// an edge). Without it the readout said "T C1 ^ 1.37V" on the owner's serial
// trigger on AA, as for any edge.
// TRLC-LINKS: REQ-DSO-021
func trigTag(hud HUD) string {
	cond := func(c int, minNs, maxNs float64) string {
		switch c {
		case 1:
			return "<" + fmtTdiv(minNs*1e-9)
		case 2:
			return ">" + fmtTdiv(maxNs*1e-9)
		case 3:
			return fmtTdiv(minNs*1e-9) + "-" + fmtTdiv(maxNs*1e-9)
		}
		return "any"
	}
	src := fmt.Sprintf(" C%d", hud.TrigSrc+1)
	q := hud.TrigQual
	switch {
	case hud.SerialArmed:
		m := hud.SerialMatch
		if len(m) > 11 {
			m = m[:10] + ".."
		}
		if m == "" {
			m = "any"
		}
		return "SER " + m
	case hud.ZoneTrig:
		return "ZONE" + src
	case hud.TrigType == 1:
		return "PULSE " + cond(q.PulseCond, q.PulseMinNs, q.PulseMaxNs) + src
	case hud.TrigType == 2:
		return "SLOPE " + cond(q.SlopeCond, q.SlopeMinNs, q.SlopeMaxNs) + src
	case hud.TrigType == 3 && q.VideoLine <= 0:
		return "VIDEO any line" + src
	case hud.TrigType == 3:
		return fmt.Sprintf("VIDEO L%d%s", q.VideoLine, src)
	}
	return ""
}
