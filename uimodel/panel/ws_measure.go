// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// MEASURE (REQ-DSO-217): running statistics of the chosen measurements (now,
// mean, min, max, standard deviation, N) and the cursors:
// Adjust moves a cursor and its push takes the other one, as in SCOPE (with
// the cursors off it turns them on); with more readouts than rows Adjust
// scrolls them, the cursors off or as its third job. MEASURE again
// shows all values of both channels. Entering it with nothing chosen
// measures what the bottom bar shows: Vpp and Freq of each shown channel.

// setMeasParam sets a parameter's channels (bit 0 = C1, bit 1 = C2). The
// readouts hold at most maxMeasItems; a new item past that drops the oldest.
// The touch layout's table has no limit (REQ-DSO-414).
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-217
func (c *Controller) setMeasParam(p, chans int) {
	c.mu.Lock()
	var keep []measItem
	for _, it := range c.meas {
		if it.param != p {
			keep = append(keep, it)
		}
	}
	dropped := false
	for ch := range c.nch {
		if chans&(1<<ch) != 0 {
			keep = append(keep, measItem{ch: ch, param: p})
		}
	}
	if len(keep) > maxMeasItems && c.hd.Load() == nil { // the touch layout has a table for them
		keep, dropped = keep[len(keep)-maxMeasItems:], true
	}
	c.meas = keep
	if chans != 0 {
		c.showMeas = true
	}
	if dropped {
		c.toastLocked(fmt.Sprintf("%d readouts at most: the oldest was removed", maxMeasItems), 1800*time.Millisecond)
	}
	c.mu.Unlock()
	c.pushLEDs()
}

// clearMeas removes every chosen measurement.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-217
func (c *Controller) clearMeas() {
	c.mu.Lock()
	c.meas = nil
	c.mu.Unlock()
	c.pushLEDs()
}

// seedMeas is MEASURE with nothing chosen: Vpp and Freq of each shown
// channel, readouts on, and a notice saying so.
// TRLC-LINKS: REQ-DSO-217
func (c *Controller) seedMeas() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.meas) > 0 {
		return
	}
	for ch := range c.nch {
		if c.chDisp[ch] {
			c.meas = append(c.meas, measItem{ch: ch, param: mPkpk}, measItem{ch: ch, param: mFreq})
		}
	}
	if len(c.meas) == 0 {
		return
	}
	c.showMeas = true
	if c.hd.Load() == nil { // the touch layout's table shows them, and its own Add
		c.toastLocked("Measuring Vpp and Freq - the Measure key picks others", 1800*time.Millisecond)
	}
}

// statK is what the statistics depend on, compared as a value (floats by
// their bits): a change starts them again. The readouts chosen are compared
// beside it (anaState.statMeas).
type statK struct {
	cpl                    [maxChans]int
	zoom                   [maxChans]int
	vdiv, rng, probe, offV [maxChans]uint64
	inv, bwl               [maxChans]bool
	scale                  uint64 // instrument.State.ScaleGen: what a reading of a frame is outdated by (readAt)
	tdiv                   uint64
	src, trigType          int
	rising                 bool
	trigLevel              instrument.TrigLevelSaved
	acq, avgs, eres        int
	set                    bool // false: none taken yet
}

// statKey is the statistics' dependencies now.
// TRLC-LINKS: REQ-DSO-217
func statKey(s *sv) statK {
	b := math.Float64bits
	k := statK{
		cpl: s.cpl, inv: s.inv, bwl: s.bwl, scale: s.st.ScaleGen, tdiv: b(s.st.TdivS), src: s.st.TrigSource, trigType: s.st.TrigType, rising: s.st.TrigRising,
		trigLevel: s.trigSaved, acq: s.st.AcqMode, avgs: s.st.AvgCount, eres: s.st.EresLen, set: true,
	}
	for ch := range s.nch {
		k.zoom[ch], k.vdiv[ch], k.rng[ch] = s.vert[ch].zoom, b(s.vert[ch].vdiv), b(s.vert[ch].rng)
		k.probe[ch], k.offV[ch] = b(s.probe[ch]), b(s.offV[ch])
	}
	return k
}

// statPopKey is what a population of readings was taken at, to name what a
// change of it changed.
type statPopKey struct {
	vert, probe, offV  [maxChans]float64
	cpl                [maxChans]int
	bwl                [maxChans]bool
	tdiv               float64
	trigSrc, trigType  int
	rising             bool
	level              instrument.TrigLevelSaved
	acq, avgs, eresLen int
}

// statPopOf is the population key now.
// TRLC-LINKS: REQ-DSO-312
func statPopOf(s *sv) statPopKey {
	k := statPopKey{
		probe: s.probe, offV: s.offV, cpl: s.cpl, bwl: s.bwl, tdiv: s.st.TdivS, trigSrc: s.st.TrigSource, trigType: s.st.TrigType,
		rising: s.st.TrigRising, level: s.trigSaved, acq: s.st.AcqMode, avgs: s.st.AvgCount, eresLen: s.st.EresLen,
	}
	for ch := range s.nch {
		k.vert[ch] = s.vert[ch].vdiv
	}
	return k
}

// changed names what differs from the population before: "scale changed".
// TRLC-LINKS: REQ-DSO-312
func (k statPopKey) changed(old *statPopKey) string {
	switch {
	case k.vert != old.vert:
		return "scale changed"
	case k.probe != old.probe:
		return "probe factor changed"
	case k.offV != old.offV:
		return "offset changed"
	case k.cpl != old.cpl:
		return "coupling changed"
	case k.bwl != old.bwl:
		return "bandwidth limit changed"
	case k.tdiv != old.tdiv:
		return "timebase changed"
	case k.trigSrc != old.trigSrc, k.trigType != old.trigType, k.rising != old.rising, k.level != old.level:
		return "trigger changed"
	case k.acq != old.acq, k.avgs != old.avgs, k.eresLen != old.eresLen:
		return "acquisition mode changed"
	}
	return "settings changed"
}

// statNewFor is how long the caption says why the statistics began again.
const statNewFor = 4 * time.Second

// statsResetLocked zeroes the statistics (c.amu held).
// TRLC-LINKS: REQ-DSO-217
func (c *Controller) statsResetLocked() {
	c.ana.stats, c.ana.statLast, c.ana.statOff, c.ana.statN = nil, nil, nil, 0
}

// statsReset is the MEAS sheet's Statistics row: zero the statistics, the web
// pages' too (Status.StatsZeroed).
// TRLC-LINKS: REQ-DSO-217
func (c *Controller) statsReset() {
	c.amu.Lock()
	c.statsResetLocked()
	c.amu.Unlock()
	c.mu.Lock()
	c.ui.statT = c.now()
	c.statsZeroed++
	c.toastLocked("Statistics zeroed", 900*time.Millisecond)
	c.mu.Unlock()
}

// measTabOpen reports the MEAS tab showing (its rows show live values).
// TRLC-LINKS: REQ-DSO-217
func measTabOpen(s *sv) bool { return s.ui.open && sheetTabs[s.ui.tab].id == tabIDMeas }

// momentsFor is how long the reads of the live mean and RMS are asked for, a
// picture at a time while MEASURE shows one (leaseMoments).
const momentsFor = 3 * time.Second

// showsMoments reports that the display shows a mean or an RMS: a readout
// chosen, in MEASURE or on SCOPE's picture, all values or the MEAS tab.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-010
func showsMoments(s *sv) bool {
	switch {
	case s.ui.ws == wsview.Measure && (s.ui.measAll || measTabOpen(s)):
		return true
	case s.ui.ws != wsview.Measure && !readoutsDrawn(s):
		return false
	}
	return slices.ContainsFunc(s.meas, func(it measItem) bool {
		return slices.Contains(windowParamGroups[2], it.param)
	})
}

// readoutsDrawn reports that the picture carries the readouts chosen: SCOPE's
// Y-T view with Readouts on and no sheet over it.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-332
func readoutsDrawn(s *sv) bool {
	return s.showMeas && s.ui.ws == wsview.Scope && s.viewMode == viewYT && !s.ui.open && !s.ui.focus
}

// leaseMoments keeps the live mean and RMS read while the display shows one:
// the reads take the capture loop's time. The touch screen's readings are of
// samples (HD.leaseMeasure).
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-010
func (c *Controller) leaseMoments(s *sv) {
	if !s.st.Running || !showsMoments(s) || c.hd.Load() != nil || c.Screen() != ScreenOn {
		return
	}
	if e, ok := c.eng.(interface{ LeaseMoments(time.Duration) bool }); ok {
		e.LeaseMoments(momentsFor)
	}
}

// measVals measures the channels in need: every parameter's value.
// TRLC-LINKS: REQ-DSO-217
func measVals(a *anaState, s *sv, f *sample.Frame, need [maxChans]bool) {
	reads := f.Reads(s.st.Running, s.st.ScaleGen)
	if reads {
		a.gen = f.ScaleGen
	}
	for ch := range s.nch {
		a.allOK[ch] = false
		if !need[ch] || !reads {
			continue
		}
		m := measureCh(f, s, ch)
		if m == nil {
			continue
		}
		vals, bounds := make([]float64, len(measParams)), make([]measure.Bound, len(measParams))
		for p := range measParams {
			vals[p] = measValue(m, p)
			b, why := m.BoundOf(measParams[p].id)
			bounds[p] = b
			if why == measure.WhyTooFast {
				vals[p] = m.LimitS(measParams[p].id)
			}
		}
		a.allVals[ch], a.allOK[ch], a.allWin[ch] = vals, true, windowParams(m)
		a.allBound[ch], a.clipped[ch] = bounds, m.ClipLow || m.ClipHigh
	}
}

// windowParamGroups are the parameters a live envelope frame takes from its
// edge windows, as the result marks them: the edge shape, the timing of a
// signal the envelope does not resolve, its mean and RMS.
var windowParamGroups = [3][]int{
	{measIndex(measRise), measIndex(measFall), measIndex("ovsh"), measIndex("prsh")},
	{measIndex(measFreq), measIndex(measPeriod), measIndex(measDuty), measIndex(measPwid), measIndex(measNwid)},
	{measIndex(measMean), measIndex("rms"), measIndex("acrms")},
}

// windowParams are the parameters m took from edge windows; nil for none.
// TRLC-LINKS: REQ-DSO-217
func windowParams(m *measure.Result) map[int]bool {
	var out map[int]bool
	for g, on := range [3]bool{m.EdgeShape, m.WindowTiming, m.WindowMean} {
		if !on {
			continue
		}
		if out == nil {
			out = map[int]bool{}
		}
		for _, p := range windowParamGroups[g] {
			out[p] = true
		}
	}
	return out
}

// measFrame is MEASURE's analysis: the cursors' trace volts, the
// measurements and their statistics.
// TRLC-LINKS: REQ-DSO-217
func (c *Controller) measFrame(a *anaState, s *sv, f *sample.Frame) {
	if f.Flags.Has(sample.Envelope) {
		a.curOK = [maxChans]bool{} // the volts there were are of a record no longer shown
		return
	}
	if s.curOn && s.curType == 0 {
		a.curV, a.curOK, a.curBand = cursorTraceVolts(f, s)
	}
	if statKey(s) == a.statKey && c.hd.Load() != nil && !slices.Equal(a.statMeas, s.meas) { // another row: the others go on
		for it := range a.stats {
			if !slices.Contains(s.meas, it) {
				delete(a.stats, it)
				delete(a.statLast, it)
			}
		}
		a.statMeas = s.meas
	}
	if k := statKey(s); k != a.statKey || !slices.Equal(a.statMeas, s.meas) {
		pop := statPopOf(s)
		a.statWhy = ""
		if a.statKey.set {
			a.statWhy = pop.changed(&a.statPop)
		}
		a.statKey, a.statPop, a.statMeas = k, pop, s.meas
		if a.statSkip = a.statWhy != "" && s.st.Running; !a.statSkip || a.statFed != keyOf(f) {
			a.statFed = frameKey{}
		} // else the frame on screen is from before the change, already counted
		c.statsResetLocked()
		c.mu.Lock()
		c.ui.statT = c.now()
		c.mu.Unlock()
	}
	var need [maxChans]bool
	for _, it := range s.meas {
		need[s.chOf(it.ch)] = true
	}
	if s.ui.measAll || measTabOpen(s) {
		copy(need[:s.nch], s.chDisp[:s.nch])
	}
	measVals(a, s, f, need)
	if seen(&a.statFed, keyOf(f)) {
		return // counted already
	}
	if f.CaptureGen > 0 && s.st.CaptureGen > 0 {
		if a.statSkip = false; staleFrame(s, f) {
			return
		}
	}
	if a.statSkip { // captured before the change took effect: its codes read at the new scale
		a.statSkip = false
		return
	}
	if a.stats == nil {
		a.stats, a.statLast, a.statOff = map[measItem]*Stats{}, map[measItem]string{}, map[measItem]boundStat{}
	}
	// An edge-window reading is counted once, on the frame it is new to.
	edgeRead := engine.EdgeRead(f)
	freshEdge := edgeRead == 0 || edgeRead != a.statEdge
	a.statEdge = edgeRead
	anyOn, touch := false, c.hd.Load() != nil
	for _, it := range s.meas {
		if !a.allOK[it.ch] {
			continue
		}
		v := a.allVals[it.ch][it.param]
		if touch && hdReduced(f) && hdOfSamples[it.param] { // of samples: not of an overview
			v = math.NaN()
		}
		a.statLast[it] = a.text(s, qtyMeas, it.ch, it.param)
		if a.allWin[it.ch][it.param] && !freshEdge {
			continue
		}
		if a.allBound[it.ch][it.param] != measure.Exact {
			if clip := a.clipped[it.ch]; clip || !math.IsNaN(v) {
				a.statOff[it] = boundStat{a.statOff[it].n + 1, choose(clip, measure.WhyClipped, measure.WhyTooFast)}
				anyOn = true
			}
			continue
		}
		st := a.stats[it]
		if st == nil {
			st = &Stats{}
			a.stats[it] = st
		}
		if !math.IsNaN(v) {
			st.Add(v)
			anyOn = true
		}
	}
	if anyOn {
		a.statN++
		a.statAt = c.now()
	}
}

// ---- cursors ----

// setCursorMode sets Off (0), Time (1) or Volts (2); SCOPE's Adjust then
// moves the active cursor.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-217
func (c *Controller) setCursorMode(v int) {
	s := c.snap()
	c.mu.Lock()
	// Turned on with both cursors off the screen (placed at another timebase
	// or V/div), they come home onto it; on, they keep their place on the signal.
	if !c.curOn && v != 0 {
		pos := s.curX
		if v == 2 {
			pos = s.curY
		}
		if offScreen(pos[0]) && offScreen(pos[1]) {
			c.curPend = &cursorHome
		}
		if c.ui.ws == wsview.Measure { // Adjust begins on a cursor, not on the readouts
			c.ui.adj2 = false
		}
	}
	c.curOn = v != 0
	if v != 0 {
		c.curType = v - 1
	}
	c.mu.Unlock()
	c.pushLEDs()
}

// offScreen reports a cursor's screen fraction outside the screen.
// TRLC-LINKS: REQ-DSO-217
func offScreen(x float64) bool { return !(x >= 0 && x <= 1) }

// cursorHome is the cursors' power-on and factory place: screen fractions
// across and down, A at 0.35, B at 0.65.
var cursorHome = [2][2]float64{{0.35, 0.65}, {0.35, 0.65}}

// cursorScreen is how the screen shows time: the screen fraction pos where
// the time at shows, and the screen's span (s) at the timebase set (a new
// one is drawn from the next capture: the cursors go there with it).
// Zoomed, the screen is centred on the trigger plus the pan, a fraction of
// the record, which is s.records screens long (0: unknown, the pan left out).
// TRLC-LINKS: REQ-DSO-217
func cursorScreen(s *sv) (pos, span, at float64) {
	pos = s.st.TrigPosFrac
	if !(pos >= 0 && pos <= 1) {
		pos = 0.5
	}
	screen := 10 * s.st.TdivSet()
	span = screen
	if s.zoom > 1 {
		span /= float64(s.zoom)
		pos, at = 0.5, s.zoomOff*s.records*screen
	}
	return pos, span, at
}

// cursorXOf is the screen fraction across where time t from the trigger
// shows (beyond 0..1 off the screen).
// TRLC-LINKS: REQ-DSO-217
func cursorXOf(s *sv, t float64) float64 {
	pos, span, at := cursorScreen(s)
	if !(span > 0) {
		return 0.5
	}
	return pos + (t-at)/span
}

// cursorTimeAt is the time from the trigger shown at screen fraction x.
// TRLC-LINKS: REQ-DSO-217
func cursorTimeAt(s *sv, x float64) float64 {
	pos, span, at := cursorScreen(s)
	return at + (x-pos)*span
}

// cursorRowID is the row of cursor sel (0 = A, 1 = B).
// TRLC-LINKS: REQ-DSO-217
func cursorRowID(sel int) string { return [2]string{rowCursA, rowCursB}[sel&1] }

// cursorYOf is the screen fraction down (0 the +4 division row, 1 the -4)
// where channel ch shows v volts; an inverted channel is drawn mirrored about
// the screen's centre, and its volts are those shown, as the measurements'.
// TRLC-LINKS: REQ-DSO-217
func cursorYOf(s *sv, v float64, ch int) float64 {
	vd := s.vdivTip(ch)
	if !(vd > 0) {
		return 0.5
	}
	ch = s.chOf(ch)
	y := (4 - (s.shown(ch, v)+drawnOffset(s, ch))/vd) / 8
	if s.hasInv && s.inv[ch] {
		return 1 - y
	}
	return y
}

// cursorVoltAt is the volts channel ch shows at screen fraction y down
// (cursorYOf's inverse).
// TRLC-LINKS: REQ-DSO-217
func cursorVoltAt(s *sv, y float64, ch int) float64 {
	ch = s.chOf(ch)
	if s.hasInv && s.inv[ch] {
		y = 1 - y
	}
	return s.shown(ch, (4-y*8)*s.vdivTip(ch)-drawnOffset(s, ch))
}

// shown is volts v at channel ch's tip as the screen shows them, of the other
// sign on an inverted channel, and back. The cursors are kept at the tip's: they
// stay on the trace however it comes to be inverted.
// TRLC-LINKS: REQ-DSO-217
func (s *sv) shown(ch int, v float64) float64 {
	if s.hasInv && s.inv[s.chOf(ch)] {
		return 0 - v // no negative zero
	}
	return v
}

// cursorVoltChLocked is the channel the voltage cursors are placed on: ch,
// or (ch < 0) the one they are on, the other when only that one shows. A
// change of channel keeps both where the screen shows them (c.mu held).
// TRLC-LINKS: REQ-DSO-217
func (c *Controller) cursorVoltChLocked(s *sv, ch int) int {
	if ch < 0 {
		ch = c.curVCh
		if !s.chDisp[ch] { // the next channel shown
			for k := 1; k < s.nch; k++ {
				if o := (ch + k) % s.nch; s.chDisp[o] {
					ch = o
					break
				}
			}
		}
	}
	if ch != c.curVCh {
		for k := range 2 {
			c.curV[k] = s.shown(ch, cursorVoltAt(s, cursorYOf(s, s.shown(c.curVCh, c.curV[k]), c.curVCh), ch))
		}
		c.curVCh = ch
	}
	return ch
}

// placeCursorLocked anchors cursor k at screen fraction f (across for time,
// down for volts) to the signal it shows there (c.mu held).
// TRLC-LINKS: REQ-DSO-217
func (c *Controller) placeCursorLocked(s *sv, k int, f float64) {
	if c.curType == 1 {
		ch := c.cursorVoltChLocked(s, -1)
		c.curV[k&1] = s.shown(ch, cursorVoltAt(s, f, ch))
	} else {
		c.curT[k&1] = cursorTimeAt(s, f)
	}
}

// setCursorAt puts cursor k on time v from the trigger, or on v volts, as the
// channel the voltage cursors are on shows them.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-217
func (c *Controller) setCursorAt(k int, v float64) {
	s := c.snap()
	c.mu.Lock()
	if c.curType == 1 {
		c.curV[k&1] = s.shown(c.cursorVoltChLocked(s, -1), v)
	} else {
		c.curT[k&1] = v
	}
	c.curSel = k & 1
	c.mu.Unlock()
}

// centreCursor puts cursor k at the screen centre.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) centreCursor(k int) {
	s := c.snap()
	c.mu.Lock()
	c.placeCursorLocked(s, k, 0.5)
	c.mu.Unlock()
}

// cursorAtTrigger puts cursor k on the trigger (time) or its level (volts,
// on the trigger source).
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) cursorAtTrigger(k int) {
	s := c.snap()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.curType == 1 {
		c.curV[k&1] = s.shown(c.cursorVoltChLocked(s, s.chOf(s.st.TrigSource)), s.trigV)
		return
	}
	c.curT[k&1] = 0
}

// moveCursor moves cursor k by a share d of the screen at the scale now
// (clockwise right or up); a cursor off the screen comes in from the edge it
// is beyond.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-213
func (c *Controller) moveCursor(k int, d float64) {
	s := c.snap()
	c.mu.Lock()
	if !c.curOn {
		c.toastLocked("Cursors are off: push Adjust for time cursors", 1500*time.Millisecond)
		c.mu.Unlock()
		return
	}
	c.curSel = k & 1
	if c.curType == 1 {
		c.placeCursorLocked(s, k, clampF(clampF(s.curY[k&1], 0, 1)-d, 0, 1)) // clockwise raises the cursor
	} else {
		c.placeCursorLocked(s, k, clampF(clampF(s.curX[k&1], 0, 1)+d, 0, 1))
	}
	c.mu.Unlock()
}

// cursorTimes are the time cursors' times from the trigger (seconds).
// TRLC-LINKS: REQ-DSO-217
func cursorTimes(s *sv) (ta, tb float64) {
	least := 1e-6 * s.st.TdivS
	return uimodel.Resolved(s.curT[0], least), uimodel.Resolved(s.curT[1], least)
}

// cursorVolts are a channel's volts at the voltage cursors: their own on the
// channel they are placed on, the other's where the screen shows them.
// TRLC-LINKS: REQ-DSO-217
func cursorVolts(s *sv, ch int) (va, vb float64) {
	va, vb = s.curV[0], s.curV[1]
	if s.chOf(ch) != s.curVCh {
		va, vb = cursorVoltAt(s, s.curY[0], ch), cursorVoltAt(s, s.curY[1], ch)
	}
	least := readGridOf(s, ch).stepV
	return uimodel.Resolved(va, least), uimodel.Resolved(vb, least)
}

// What the pane says with the cursors off, shared by every view: not to be
// changed.
var (
	cursorsOffLines = []wsview.Span{
		{Text: "CURSORS OFF", Col: wsview.Dim},
		{Text: "Push Adjust: time cursors", Col: wsview.Dim},
		{Text: "then Adjust moves A,", Col: wsview.Dim},
		{Text: "pushed again B.", Col: wsview.Dim},
	}
	cursorsOffFacts = []wsview.Fact{{Name: "Cursors", Value: "Off"}, {Name: "Push Adjust", Value: "Time cursors"}}
)

// bandWhy is why there are no volts at a time cursor: the live picture is a band
// there.
const bandWhy = "too fast"

// cursorLines is the MEASURE pane's cursor block.
// TRLC-LINKS: REQ-DSO-217
func cursorLines(s *sv, liveV [maxChans][2]float64, liveOK, band [maxChans]bool) []wsview.Span {
	switch {
	case !s.curOn:
		return cursorsOffLines
	case s.curType == 0:
		ta, tb := cursorTimes(s)
		dt := math.Abs(tb - ta)
		out := []wsview.Span{
			{Text: "CURSORS TIME", Col: wsview.Amber},
			{Text: join("A ", sgnSI(ta, "s"), "  B ", sgnSI(tb, "s")), Col: wsview.Text},
		}
		inv := "---"
		if dt > 0 {
			inv = si(1/dt, "Hz")
		}
		out = append(out, wsview.Span{Text: join("dt ", si(dt, "s"), "  1/dt ", inv), Col: wsview.Amber})
		for ch := range s.nch {
			if !s.chDisp[ch] || !liveOK[ch] {
				continue
			}
			text := join("C", itoa(ch+1), " A ", si(liveV[ch][0], "V"), "  B ", si(liveV[ch][1], "V"))
			if band[ch] && math.IsNaN(liveV[ch][0]) && math.IsNaN(liveV[ch][1]) {
				text = join("C", itoa(ch+1), " A B --- ", bandWhy)
			}
			out = append(out, wsview.Span{Text: text, Col: wsview.ChanCol(ch)})
		}
		return out
	}
	out := []wsview.Span{{Text: "CURSORS VOLTS", Col: wsview.Amber}}
	for ch := range s.nch {
		if !s.chDisp[ch] {
			continue
		}
		va, vb := cursorVolts(s, ch)
		out = append(out, wsview.Span{Text: join("C", itoa(ch+1), " A ", si(va, "V"), "  B ", si(vb, "V")), Col: wsview.ChanCol(ch)},
			wsview.Span{Text: join("   dV ", si(math.Abs(vb-va), "V")), Col: wsview.Amber})
	}
	return out
}

// cursorFacts are the cursors for the instrument frame's facts column: their
// places, how far apart they are (a dash for the reciprocal of nothing) and
// each shown channel's volts between them.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-319, REQ-DSO-311
func cursorFacts(s *sv, liveV [maxChans][2]float64, liveOK, band [maxChans]bool) []wsview.Fact {
	if !s.curOn {
		return cursorsOffFacts
	}
	if s.curType == 0 {
		return timeCursorFacts(s, liveV, liveOK, band)
	}
	var out []wsview.Fact
	for ch := range s.nch {
		if !s.chDisp[ch] {
			continue
		}
		va, vb := cursorVolts(s, ch)
		name := join("CH", itoa(ch+1))
		out = append(out, wsview.Fact{Name: join(name, " A · B"), Value: join(qty(va, "V", 3), " · ", qty(vb, "V", 3)), Col: wsview.ChanCol(ch)},
			wsview.Fact{Name: join(name, " ΔV"), Value: qty(math.Abs(vb-va), "V", 3), Col: wsview.Amber})
	}
	return out
}

// timeCursorFacts are cursorFacts of the time cursors.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-319, REQ-DSO-311
func timeCursorFacts(s *sv, liveV [maxChans][2]float64, liveOK, band [maxChans]bool) []wsview.Fact {
	ta, tb := cursorTimes(s)
	dt := math.Abs(tb - ta)
	inv := math.NaN()
	if dt > 0 {
		inv = 1 / dt
	}
	out := []wsview.Fact{
		{Name: "A", Value: sgnQty(ta, "s", 3)},
		{Name: "B", Value: sgnQty(tb, "s", 3)},
		{Name: "Δt", Value: qty(dt, "s", 3), Col: wsview.Amber},
		{Name: "1/Δt", Value: qty(inv, "Hz", 3), Col: wsview.Amber},
	}
	dv := ""
	for ch := range s.nch {
		if !s.chDisp[ch] {
			continue
		}
		v := math.NaN()
		if liveOK[ch] {
			v = liveV[ch][1] - liveV[ch][0]
		}
		if dv != "" {
			dv = join(dv, "  ")
		}
		dv = join(dv, "CH", itoa(ch+1), " ", qty(v, "V", 3))
		if band[ch] && math.IsNaN(v) {
			dv = join(dv, " ", bandWhy)
		}
	}
	if dv != "" {
		out = append(out, wsview.Fact{Name: "ΔV", Value: dv})
	}
	return out
}

// cursorTraceVolts reads each channel's trace at the time cursors, in the volts
// the measurement table beside them has: coupled and inverted (measureCh). NaN
// where there is no value: past the record, or band: on a live picture's bucket
// that holds a swing (measure.CodeAt).
// TRLC-LINKS: REQ-DSO-217
func cursorTraceVolts(f *sample.Frame, s *sv) (v [maxChans][2]float64, ok, band [maxChans]bool) {
	if f == nil || f.Flags.Has(sample.Envelope) || f.Codes8Len() == 0 {
		return v, ok, band
	}
	g := geom{valid: framecalc.Valid(f), winCols: f.WinPoints, edgeX: f.TriggerAt, sampleS: f.SampleS, tdivS: f.Snapshot.TdivS}
	left, win := windowOf(g, s)
	for ch := range s.nch {
		if len(f.Codes8(ch)) < g.valid {
			continue
		}
		sig := framecalc.Channel(f, ch, g.valid)
		scale := tipVolts(sig, f, s, ch)
		for k := range 2 {
			code, is := measure.CodeAt(f, ch, sig, left+s.curX[k]*float64(win))
			band[ch] = band[ch] || is == measure.AtBand
			if is != measure.AtValue {
				v[ch][k] = math.NaN()
				continue
			}
			v[ch][k] = uimodel.Resolved(s.shown(ch, scale.voltsAt(code)), readGridOf(s, ch).stepV)
		}
		ok[ch] = true
	}
	return v, ok, band
}

// measPane builds the MEASURE pane.
// TRLC-LINKS: REQ-DSO-217
func (c *Controller) measPane(s *sv) *wsview.MeasPane {
	u := &s.ui
	p := &wsview.MeasPane{All: u.measAll}
	p.Title = "MEASURE"
	p.Right = "Measure key: choose"
	c.amu.Lock()
	a := &c.ana
	n, statAt, why := a.statN, a.statAt, a.statWhy
	var rowBuf [maxMeasItems]statReading
	rows := rowBuf[:0]
	for _, it := range s.meas {
		r := statReading{it: it, mean: math.NaN(), mn: math.NaN(), mx: math.NaN(), sd: math.NaN()}
		if a.statKey.set && (s.st.Running && statKey(s) != a.statKey || !readAt(&s.st, a.gen)) { // of the settings before, until a frame of these comes
			rows = append(rows, r)
			continue
		}
		r.now, r.off = a.statLast[it], a.statOff[it]
		if st := a.stats[it]; st != nil && st.N() > 0 {
			r.mean, r.mn, r.mx, r.cnt = st.Mean(), st.Min(), st.Max(), st.N()
			if st.N() > 1 {
				r.sd = st.Sdev()
			}
		}
		rows = append(rows, r)
	}
	all := a.now(s)
	liveV, liveOK, band := a.curV, a.curOK, a.curBand
	c.amu.Unlock()
	if u.measAll {
		p.Caption, p.Right = join("Live · ", bothChannels(s.nch)), ""
		for ch, on := range all.clipped {
			if on && all.allOK[ch] && s.chDisp[ch] {
				p.Caption = join(p.Caption, " · CH", itoa(ch+1), " clipped")
			}
		}
		allValueRows(s, p, &all)
	} else {
		// The span runs to the last reading counted, not to now: stopped,
		// a caption that kept counting redrew the whole LCD ten times a
		// second (a deep record's decode and measurements each time).
		span := 0.0
		if n > 0 && statAt.After(u.statT) {
			span = statAt.Sub(u.statT).Seconds()
		}
		statCaption(s, p, n, span, why)
		statRows(s, p, rows)
	}
	p.Cursor = cursorLines(s, liveV, liveOK, band)
	p.Facts = cursorFacts(s, liveV, liveOK, band)
	if s.st.MaskMode != 0 && s.st.MaskSet {
		col := wsview.Mask
		switch {
		case s.st.MaskFail > 0:
			col = wsview.Stop
		case s.st.MaskSkip > 0:
			col = wsview.Amber
		}
		p.MaskLine = wsview.Span{Text: join("MASK pass ", itoa(int(s.st.MaskPass)), " fail ", itoa(int(s.st.MaskFail)), maskSkipText(s), notTesting(s)), Col: col}
	}
	p.Tool = toolLine(s, measSegs(s)...)
	p.Again = "F4 again: All values"
	if u.measAll {
		p.Again = "F4 again: Statistics"
	}
	return p
}

// statReading is one readout and its statistics, NaN for what there is none of.
type statReading struct {
	it               measItem
	now              string
	mean, mn, mx, sd float64
	cnt              int
	off              boundStat
}

// statRows writes the readouts' rows, as many as there is room for from the one
// Adjust scrolled to, and which they are of all.
// TRLC-LINKS: REQ-DSO-217
func statRows(s *sv, p *wsview.MeasPane, rows []statReading) {
	p.Empty = len(rows) == 0
	if n := len(rows); n > wsview.MeasRows {
		top := measFirst(s, n)
		p.More = join(itoa(top+1), "–", itoa(top+wsview.MeasRows), " of ", itoa(n))
		rows = rows[top : top+wsview.MeasRows]
	}
	p.Stats = make([]wsview.StatRow, 0, len(rows))
	for _, r := range rows {
		g := readGridOf(s, r.it.ch)
		if r.off.n > 0 { // a bound among them: none of these is known
			r.mean, r.mn, r.mx, r.sd = math.NaN(), math.NaN(), math.NaN(), math.NaN()
		}
		q := wsview.StatRow{
			Name: join("CH", itoa(r.it.ch+1), " ", measParams[r.it.param].short),
			Col:  wsview.ChanCol(r.it.ch), Now: r.now, Mean: qtyMeas(r.it.param, r.mean, g),
			Min: qtyMeas(r.it.param, r.mn, g), Max: qtyMeas(r.it.param, r.mx, g), Sdev: qtyMeas(r.it.param, r.sd, g), N: itoa(r.cnt + r.off.n),
		}
		if q.Now == "" {
			q.Now = qtyMeas(r.it.param, math.NaN(), g)
		}
		if r.off.n > 0 {
			q.Mean = r.off.why
		}
		if q.Min != q.Max || r.mx-r.mn >= g.least(r.it.param) { // they differ: a spread too small for a reading is still one
			q.Sdev = qtyMeas(r.it.param, r.sd, readGrid{})
		}
		p.Stats = append(p.Stats, q)
	}
}

// statCaption is the statistics' caption: the readings counted and the span
// they were taken in, or for a while why they began again.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-312
func statCaption(s *sv, p *wsview.MeasPane, n int, span float64, why string) {
	p.Right = ""
	p.Caption = join("N ", itoa(n), " · ", fixed(span, 1), " s")
	switch {
	case why != "" && (n < 2 || s.now.Sub(s.ui.statT) < statNewFor):
		p.Caption, p.CapCol = join("New population · ", why), wsview.Amber
	case n == 0:
		p.Caption = "Waiting for a reading"
	}
}

// allValueRows fills MEASURE's all-values table from each channel's values
// (all), in the web's order
// and columns.
// TRLC-LINKS: REQ-DSO-217
func allValueRows(s *sv, p *wsview.MeasPane, all *liveVals) {
	if s.nch > 2 {
		p.AllChans = s.nch
	}
	for row, id := range measAllOrder {
		i := measIndex(id)
		if i < 0 || row >= len(p.AllRows) {
			continue
		}
		p.AllRows[row][0] = measParams[i].short
		for ch := range s.nch {
			p.AllRows[row][1+ch] = qtyMeas(i, math.NaN(), readGrid{})
			if s.chDisp[ch] && all.has(ch, i) {
				p.AllRows[row][1+ch] = all.text(s, qtyMeas, ch, i)
			}
		}
	}
	p.AllN, p.AllSplit = min(len(measAllOrder), len(p.AllRows)), measAllSplit
}
