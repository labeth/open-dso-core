// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// Per-frame analysis for the workspace panes. The render paths call OnFrame
// with each published frame; it runs at most once per frame (by Seq and
// Content) and only for the active workspace, so a redraw never repeats the
// heavy part (decode, FFT, eye fold, measurements, the repeat test).

// geom is where a frame's samples sit on the screen.
type geom struct {
	valid   int
	winCols int
	edgeX   float64
	sampleS float64
	tdivS   float64
	peak    bool    // a peak-detect readout: sampleS is a min/max point's span
	storedS float64 // the interval of the record's samples behind it
	bandHz  float64 // what its digital filters leave of the signal, 0: all
}

// anaState is the analysis the panes show (guarded by Controller.amu).
type anaState struct {
	key frameKey // the frame analysed last, and for what
	// a Single armed and the frame then on screen (singleCaptured)
	shotArmed bool
	shotFrom  frameKey
	need      needKey
	g         geom
	at        time.Time // when it was analysed

	// BUS
	res       decode.Result   // the frame's decode
	busKey    frameKey        // the frame res is of: the one analysed last, or one before it (keepsBus)
	busAt     time.Time       // when that was
	busG      geom            // the record the places in res and live are of
	busFor    framecalc.Focus // the view res was decoded for
	busOf     [2]int          // the samples res could be of: a roll's stretch without a gap
	resOK     bool
	live      []Packet // this frame's packets (complete and cut)
	list      PacketList
	listKey   string
	listProto int     // the protocol the rows and res are of
	recTdivS  float64 // the time per division the last decoded capture was made at
	rawKey    string  // the bus settings whose live view was too coarse: sampled frames leased (busRawFrames)
	rawNo     string  // the bus settings whose full-rate records were too coarse as well
	rawFull   string  // the bus settings whose decimated records were too coarse: the full rate
	// the lease's reason, proved again as time goes by (leaseRetry)
	rawJudged string        // the settings rawWait is of
	rawPointS float64       // the live view's points then, seconds apart
	rawAt     time.Time     // when the lease began
	rawWait   time.Duration // how long it stands unproved
	busClip   string        // the bus's lines that are clipped, "" none (clippedLines)
	busReads  string        // what BUS reads instead of the live view, "" for the live view
	featKey   string        // what featS was measured for (busFeatureKey)
	featS     float64       // the bus's shortest feature in seconds, as its last decode measured it
	featEnv   float64       // the same in a live envelope (decode.EnvelopeFeatureSamples), seconds
	hits      busHits       // the rows the match tokens hit, for the caption
	marks     busMarks      // the strip's marks of live
	cutSel    int           // the packet chosen where only the capture's cut ones are listed
	// BUS eye
	eye    *Eye
	eyeKey eyeK
	eyeRes EyeResult
	eyeWhy string
	eyeCh  int
	eyeOK  bool
	eyeFed frameKey  // the frame folded last (each is folded once)
	eyeOff int       // captures in a row off the folded bit period
	eyeAt  time.Time // when the eye last folded a full-rate capture
	// The record folded last: its sample interval, and every how many-th of
	// its samples the eye was fed. The eye's own SamplesPerUI counts those.
	eyeRecS   float64
	eyeStride int
	// specLease: SPECTRUM's FFT or spectrogram holds the spectrum lease; the
	// first frame after it is left gives it back (its decimated frames are
	// filtered: MEASURE's statistics took them for 3 s after)
	specLease bool
	// figLease: the math trace or the X-Y figure holds a lease of samples
	figLease bool

	// SPECTRUM
	specOK   bool
	specPeak bool    // no spectrum, for the record is peak detect's (peakOnly)
	specTdiv float64 // the time/div it was taken at
	spec     framecalc.Spec
	specDBV  []float64 // per bin, dBV (rms); written over by the next spectrum
	specMed  []float64 // room for the noise floor's median of them
	specCh   int
	specVPC  float64 // the volts per code specDBV was read at
	peaks    []Peak
	peaksN   int // the peak count peaks was searched for
	thd      THD
	floorDBV float64

	couple []uint8   // room for a coupled record (dsp.CoupleDisplayInto)
	eyeIn  []float64 // room for the samples the eye folds

	// MEASURE
	stats    map[measItem]*Stats
	statLast map[measItem]string // the last reading, as it is shown
	statOff  map[measItem]boundStat
	statKey  statK
	statMeas []measItem // the readouts chosen then
	statPop  statPopKey // what the population was taken at, to name a change
	statWhy  string     // what started this population ("" the first)
	statN    int
	statAt   time.Time // the last reading counted
	statFed  frameKey  // the frame counted last
	statSkip bool      // the next capture may be from before a change of settings
	statEdge uint64    // the edge-window read counted last (engine.EdgeRead)
	liveVals
	allWin [maxChans]map[int]bool // the parameters taken from edge windows (carried between reads)
	curV   [maxChans][2]float64   // each channel's volts at the time cursors A and B
	curOK  [maxChans]bool
	// curBand: at one of them the live picture is a band, with no one value
	curBand [maxChans]bool

	trig trigFreq // the trigger channel's frequency, on every screen

	// COMPARE
	stabLows, stabHighs []float64    // the last tested capture's column extremes
	stabBuf             [2][]float64 // their room, taken in turn: [1] holds the last tested capture's
	stabRes             []bool
	stabKey             stabK
	stabFed             frameKey  // the frame tested last
	stabAt              time.Time // when it was tested
	refDiff             [2]refDiffResult
}

// refDiffResult is a reference against the live trace.
type refDiffResult struct {
	ok            bool
	why           string
	max, rms, pct float64 // max and rms in volts; pct is the percent within 0.5 div
}

// stabN is how many captures the repeat verdict looks back over.
const (
	stabN   = 12
	stabMin = 6
)

// stabEvery is the least time between two repeat tests: a capture against
// one about this much older. Testing every capture cost a millisecond of
// each frame at 60 fps for a verdict read when a master starts.
const stabEvery = 60 * time.Millisecond

// frameKey names a published frame; the zero key (a hand-built frame) is
// never taken as seen.
type frameKey struct{ seq, content uint64 }

// keyOf is f's key.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-215, REQ-DSO-216, REQ-DSO-217, REQ-DSO-218
func keyOf(f *sample.Frame) frameKey { return frameKey{f.Seq, f.ContentID} }

// seen reports whether k is the key last recorded in *last, recording it.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-215, REQ-DSO-216, REQ-DSO-217, REQ-DSO-218
func seen(last *frameKey, k frameKey) bool {
	if k != (frameKey{}) && k == *last {
		return true
	}
	*last = k
	return false
}

// liveVals are MEASURE's values of the frame on screen: per channel, per
// parameter, and how each stands to the signal's own.
type liveVals struct {
	allVals  [maxChans][]float64
	allOK    [maxChans]bool
	allBound [maxChans][]measure.Bound
	clipped  [maxChans]bool // the channel's record stands at the converter's end
	gen      uint64         // the settings they were measured at (sample.Frame.ScaleGen)
}

// now are the values as the readouts show them in s: none once a running
// scope's settings are others.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
func (l liveVals) now(s *sv) liveVals {
	if !readAt(&s.st, l.gen) {
		l.allOK = [maxChans]bool{}
	}
	return l
}

// readAt reports that what was read at settings gen (Frame.ScaleGen) is a
// reading at those of st.
// TRLC-LINKS: REQ-DSO-311
func readAt(st *instrument.Stats, gen uint64) bool {
	return !st.Running || gen == 0 || st.ScaleGen == 0 || gen == st.ScaleGen
}

// has reports a value of parameter p of channel ch.
// TRLC-LINKS: REQ-DSO-217
func (l *liveVals) has(ch, p int) bool { return l.allOK[ch] && len(l.allVals[ch]) > p }

// text is parameter p of channel ch as ft writes it, with the mark of a
// value that is only a bound of the signal's own.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
func (l *liveVals) text(s *sv, ft func(int, float64, readGrid) string, ch, p int) string {
	v, b := l.allVals[ch][p], measure.Exact
	if p < len(l.allBound[ch]) {
		b = l.allBound[ch][p]
	}
	if b == measure.NoValue {
		v = math.NaN()
	}
	t := ft(p, v, readGridOf(s, ch))
	if math.IsNaN(v) || b.Mark() == "" {
		return t
	}
	return join(b.Mark(), t)
}

// boundStat counts the readings of a population that were bounds, not
// values: with one of them it has no mean, extremes or deviation.
type boundStat struct {
	n   int
	why string // the last one's reason
}

// needKey is what the panes analyse: when it changes, the frame on screen
// is analysed again (a stopped scope has no next frame).
type needKey struct {
	ws             wsview.WS
	measTab, eye   bool
	refs           [2]RefTag         // a reference stored, shown or cleared while stopped is compared at once
	peaks          int               // SPECTRUM's peak count: a stopped spectrum lists the new count at once
	fftSrc, fftWin int               // a stopped spectrum is of the new channel and window at once
	probe          [maxChans]float64 // a stopped record reads behind the new probe factor at once
	read           readNeed          // MEASURE's and COMPARE's: a stopped record is read anew as it is shown now
	cur            curNeed           // MEASURE's time cursors: the trace's volts where they are now
	bus            busNeed           // BUS's decoder settings: a stopped record is decoded anew at once
}

// readNeed is how the channels are shown and which of them are read.
type readNeed struct {
	cpl  [maxChans]int
	inv  [maxChans]bool
	vdiv [maxChans]float64
	on   [maxChans]bool
	all  bool // MEASURE's All values
	meas [maxMeasItems]measItem
	n    int // of meas

	src  int     // COMPARE's channel: the trigger source
	tdiv float64 // and the timebase its references are compared at
}

// curNeed is where on the record MEASURE's time cursors stand.
type curNeed struct {
	on             bool
	at             [2]float64
	tdiv, pos, pan float64
	zoom           int
}

// readNeed reads readNeed and curNeed for workspace ws (c.mu).
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-218
func (c *Controller) readNeed(ws wsview.WS, st *instrument.Stats) (r readNeed, cur curNeed) {
	for ch := range c.nch {
		r.inv[ch], r.on[ch] = c.upsideDown(ch), c.chDisp[ch]
		if c.fe != nil {
			r.cpl[ch], r.vdiv[ch] = c.fe.Coupling(ch), c.fe.VdivV(ch)
		}
	}
	if ws == wsview.Compare {
		r.src, r.tdiv = st.TrigSource, st.TdivS
		return r, cur
	}
	r.all, r.n = c.ui.measAll, copy(r.meas[:], c.meas)
	if c.curOn && c.curType == 0 {
		cur = curNeed{on: true, at: c.curT, tdiv: st.TdivSet(), pos: st.TrigPosFrac, pan: c.zoomOff, zoom: c.zoom}
	}
	return r, cur
}

// busNeed are the settings BUS's packets are decoded with.
type busNeed struct {
	proto, baud, dataBaud, chA, chB, layerAddr, layerDir int
	cpol, cpha, lsb, inv, delayAuto                      bool
	delayNs                                              float64
	layer, parity                                        string
}

// need reads the needKey (c.mu).
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-215, REQ-DSO-216, REQ-DSO-217, REQ-DSO-218
func (c *Controller) need() needKey {
	c.mu.Lock()
	ws := c.ui.ws
	c.mu.Unlock()
	reads := ws == wsview.Measure || ws == wsview.Compare
	var st instrument.Stats
	if reads {
		st = c.eng.Snapshot()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	k := needKey{ws: c.ui.ws, measTab: c.ui.open && sheetTabs[c.ui.tab].id == tabIDMeas, eye: c.ui.busEye, peaks: c.peakN}
	if c.ui.touch || k.ws == wsview.Spectrum {
		k.fftSrc, k.fftWin = c.fftSrc, int(c.fftWin)
	}
	if reads || k.measTab {
		k.read, k.cur = c.readNeed(k.ws, &st)
	}
	if k.ws == wsview.Bus {
		k.bus = busNeed{
			proto: c.decProto, baud: c.decBaud, dataBaud: c.decDataBaud, chA: c.decChA, chB: c.decChB, layerAddr: c.decLayerAddr, layerDir: c.decLayerDir,
			cpol: c.decCPOL, cpha: c.decCPHA, lsb: c.decLSB, inv: c.decInv, delayAuto: c.decDelayAuto, layer: c.decLayer, parity: c.decParity,
		}
		if !c.decDelayAuto { // Auto's own is measured again on every record (busListKey)
			k.bus.delayNs = c.decDelayNs
		}
	}
	if c.fe != nil {
		for ch := range c.nch {
			k.probe[ch] = c.fe.ProbeFactor(ch)
		}
	}
	for i, r := range c.refs {
		k.refs[i] = RefTag{Has: r.has, Show: r.has && r.show, Gen: r.gen}
	}
	return k
}

// decodeAhead works a frame's decode out for framecalc to keep.
var decodeAhead = func(f *sample.Frame, p framecalc.DecodeParams, at framecalc.Focus) { framecalc.DecodeAt(f, p, at) }

// OnFrame analyses a newly published frame for the active workspace. It is
// idempotent per frame (the accumulating figures take a frame once) and
// cheap when nothing needs it. It must not read frames through the frame
// source (the caller holds the fan-out lock).
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-215, REQ-DSO-216, REQ-DSO-217, REQ-DSO-218
func (c *Controller) OnFrame(f *sample.Frame) {
	f = c.view8.Of(f)
	if f == nil || f.Codes8Len() == 0 {
		return
	}
	c.noteCodesPerDiv(f)
	c.placeMidLevel(f)
	k, need := keyOf(f), c.need()
	c.amu.Lock()
	if k != (frameKey{}) && k == c.ana.key && need == c.ana.need && (need.ws != wsview.Bus || len(c.ana.res.Parts) == 0) {
		c.amu.Unlock()
		c.trigFreqOwed(f)
		return
	}
	c.amu.Unlock()
	s := c.snapLent()
	defer s.release()
	g := geom{
		valid: framecalc.Valid(f), winCols: f.WinPoints, edgeX: f.TriggerAt, sampleS: f.SampleS, tdivS: f.Snapshot.TdivS,
		peak: f.Content == sample.PeakPairs, storedS: f.StoredS(), bandHz: f.Cond.BandwidthHz,
	}
	if s.ui.ws == wsview.Bus && (f.ContentID != 0 || f.Seq != 0) { // else it is not kept
		// A long record's decode takes seconds on a slow scope: it is worked out
		// here, with no lock held, and busFrame finds it done.
		c.amu.Lock()
		at := c.busFocus(&c.ana, g, s, k)
		c.amu.Unlock()
		decodeAhead(f, decodeParamsOf(s), at)
	}
	var finish bool
	c.amu.Lock()
	a := &c.ana
	if k != (frameKey{}) && k == a.key && need == a.need && (need.ws != wsview.Bus || framecalc.Covers(a.res, a.g.valid, a.busFor, c.busFocus(a, a.g, s, k))) {
		c.amu.Unlock() // another render path (a screenshot) analysed it meanwhile
		c.trigFreqOwed(f)
		return
	}
	if was := a.need; k != (frameKey{}) && k == a.key && need.ws == wsview.Measure {
		if was.cur = need.cur; was == need { // the cursors alone moved: the record is measured already
			a.need = need
			if s.curOn && s.curType == 0 && !f.Flags.Has(sample.Envelope) {
				a.curV, a.curOK, a.curBand = cursorTraceVolts(f, s)
			}
			c.amu.Unlock()
			c.trigFreqOwed(f)
			return
		}
	}
	a.key, a.need, a.at = k, need, s.now
	a.g = g
	if g := a.g.valid; g > 0 { // the cursors' zoomed screen: its pan is a fraction of the record
		c.curRecords.Store(math.Float64bits(float64(g) / float64(max(min(f.WinPoints, g), 1))))
		c.curTdiv.Store(math.Float64bits(f.Snapshot.TdivS))
	}
	if s.ui.ws != wsview.Bus {
		c.leaveBusRaw(a)
	}
	switch s.ui.ws {
	case wsview.Bus:
		c.busFrame(a, s, f)
		if s.ui.busEye {
			c.eyeFrame(a, s, f)
		}
	case wsview.Spectrum:
		c.specFrame(a, s, f)
	case wsview.Measure:
		c.measFrame(a, s, f)
	case wsview.Compare:
		c.refDiffFrame(a, s, f)
	case wsview.Scope: // nothing beyond the trace
	}
	// An armed SPI trigger reads its data at the delay measured on the eye:
	// on Auto with none measured yet (after a restart, or a new bus) it read
	// a fast bus's data on its edges, matched nothing and never triggered
	// while BUS was not shown.
	if s.ui.ws != wsview.Bus && s.st.SerialMode != 0 && s.decDelayAuto {
		c.noteSPIEye(s, f)
	}
	// whether the trigger source repeats, for COMPARE and the web's COMPARE
	// alike (400 columns a frame: cheap enough to keep up everywhere)
	c.stabFrame(a, s, f)
	c.trigFreqFrame(a, s, f)
	if measTabOpen(s) && s.ui.ws != wsview.Measure && !f.Flags.Has(sample.Envelope) {
		measVals(a, s, f, s.chDisp) // the MEAS tab's live values
	}
	c.endSpecLease(a, s)
	c.leaseFigure(a, s)
	c.amu.Unlock()
	c.watchBus(s, f)
	c.noteTdivCap(s)
	if s.stacking {
		finish = c.stackProgress(f)
	}
	if finish {
		c.stackFinish(f)
	}
}

// leaveBusRaw forgets BUS's look at the samples as BUS is left: opened again,
// its live view is tried first.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) leaveBusRaw(a *anaState) {
	if a.rawKey+a.rawFull+a.rawNo != "" {
		a.rawKey, a.rawFull, a.rawNo = "", "", ""
		c.endBusRaw()
	}
}

// endSpecLease gives the spectrum's record back once no spectrum shows.
// TRLC-LINKS: REQ-DSO-215
func (c *Controller) endSpecLease(a *anaState, s *sv) {
	if a.specLease && (s.ui.ws != wsview.Spectrum || s.viewMode != viewFFT && s.viewMode != viewSpectrogram) {
		a.specLease = false
		if e, ok := c.eng.(spectrumViewLeaser); ok {
			e.LeaseSpectrumView(0)
		}
	}
}

// figureFor is how long the math trace or the X-Y figure asks for samples each
// time.
const figureFor = 3 * time.Second

// leaseFigure asks for samples while the display shows a math trace or an X-Y
// figure of a running scope, and gives them back with the first frame after.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-010
func (c *Controller) leaseFigure(a *anaState, s *sv) {
	want := s.st.Running && !s.autoBusy && c.Screen() == ScreenOn && s.ui.ws != wsview.Spectrum &&
		(s.viewMode == viewXY || s.viewMode == viewYT && s.mathMode != 0)
	e, ok := c.eng.(samplesLeaser)
	switch {
	case !ok:
	case want:
		e.LeaseSamplesFor("figure", figureFor)
	case a.figLease:
		e.LeaseSamplesFor("figure", 0)
	}
	a.figLease = ok && want
}

// noteTdivCap says when the loaded image stepped the timebase down to the
// slowest whose screen its record fills, with no key turned (a serial
// trigger on the packet or line image armed at 500us/div: the scope went to
// 200us/div by itself), and keeps the S/DIV knob's place there.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) noteTdivCap(s *sv) {
	most := s.st.TdivMaxS
	if !(most > 0) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.tdivIdx >= len(c.tdivs) || c.tdivs[c.tdivIdx] <= most*(1+1e-6) {
		return
	}
	for c.tdivIdx > 0 && c.tdivs[c.tdivIdx] > most*(1+1e-6) {
		c.tdivIdx--
	}
	c.toastLocked(fmt.Sprintf("%s/div at most on this trigger: its image records raw samples only, %s", si(c.tdivs[c.tdivIdx], "s"), si(max(s.st.RecordS, 10*most), "s")), 3*time.Second)
}

// decodeParams are the panel's decode settings, as the LCD's strip takes
// them from the Display (framecalc.Params).
// TRLC-LINKS: REQ-DSO-214
func decodeParamsOf(s *sv) framecalc.DecodeParams {
	return framecalc.Params(s.decProto, s.decBaud, s.decDataBaud, s.decChA, s.decChB, s.decCPOL, s.decCPHA, s.decLSB, s.decFormat, s.spiDelayNs(), s.decParity, s.decInv)
}

// window is the sample span the screen shows: [left, left+win) of the frame
// (the zoom window when zoomed), as the LCD's trace mapping: at the time/div of
// now, so a stopped record's reaches past its ends at a slower one.
// TRLC-LINKS: REQ-DSO-214
func windowOf(g geom, s *sv) (left float64, win int) {
	x := g.screen(s)
	at, span, pos := x.Window()
	win = int(math.Round(span))
	if x.Stretch() < 1 {
		win = max(win, 8) // as the trace is drawn (render)
	}
	return at - float64(win)*pos, win
}

// screen is the Y-T screen of now on a record that lies as g says. The touch
// layout has a record's time zero, without a trigger, at its middle.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-404
func (g *geom) screen(s *sv) framecalc.Screen {
	x := framecalc.Screen{
		Valid: g.valid, Cols: g.winCols, Edge: g.edgeX, Pos: s.st.TrigPosFrac, Tdiv: g.tdivS, Now: s.st.TdivS,
		Zoom: s.zoom, Off: s.zoomOff,
	}
	if !(x.Pos >= 0 && x.Pos <= 1) {
		x.Pos = .5
	}
	if s.ui.touch {
		x.Edge, x.Now = g.edge(), s.st.TdivSet()
	}
	return x
}

// voltsPerCodeAt is a channel's volts per code at the probe tip at cpd
// codes a division.
// TRLC-LINKS: REQ-DSO-216, REQ-DSO-217
func voltsPerCodeAt(s *sv, ch int, cpd float64) float64 {
	ch = s.chOf(ch)
	d := s.vert[ch]
	return d.vdiv * float64(max(d.zoom, 1)) / cpd * s.probe[ch]
}

// noteCodesPerDiv keeps the codes a division each of f's traces states on
// the 8-bit view, for the volts the views and rows work out between
// frames (sv.cpd).
// TRLC-LINKS: REQ-DSO-216
func (c *Controller) noteCodesPerDiv(f *sample.Frame) {
	for ch := range min(len(f.Traces), c.nch) {
		if v := codesPerDiv8(&f.Traces[ch]); v > 0 {
			c.cpd[ch].Store(math.Float64bits(v))
		}
	}
}

// frameCodesPerDiv is the codes a division channel ch's trace in f states
// on the 8-bit view, else what the scope's last frame stated.
// TRLC-LINKS: REQ-DSO-216
func frameCodesPerDiv(f *sample.Frame, s *sv, ch int) float64 {
	if f != nil && ch < len(f.Traces) {
		if v := codesPerDiv8(&f.Traces[ch]); v > 0 {
			return v
		}
	}
	return s.cpdOf(ch)
}

// codesPerDiv is channel ch's codes a division on the 8-bit view as the
// last frame analysed stated it, defaultCodesPerDiv before one.
// TRLC-LINKS: REQ-DSO-216
func (c *Controller) codesPerDiv(ch int) float64 {
	if v := math.Float64frombits(c.cpd[c.chOf(ch)].Load()); v > 0 {
		return v
	}
	return defaultCodesPerDiv
}

// traceCodesPerDiv is the codes a division channel ch's trace in f states
// on the 8-bit view, defaultCodesPerDiv for none.
// TRLC-LINKS: REQ-DSO-216
func traceCodesPerDiv(f *sample.Frame, ch int) float64 {
	if f != nil && ch < len(f.Traces) {
		if v := codesPerDiv8(&f.Traces[ch]); v > 0 {
			return v
		}
	}
	return defaultCodesPerDiv
}

// codesPerDiv8 is trace t's codes a division on the 8-bit view; a trace
// that states no format holds 8-bit codes.
// TRLC-LINKS: REQ-DSO-216
func codesPerDiv8(t *sample.Trace) float64 {
	if t.Format.Bits == 0 {
		return t.CodesPerDiv
	}
	return t.CodesPerDiv8()
}

// measureCh measures one channel of the frame as the LCD's readouts do:
// calibrated volts at the tip, the display coupling, the invert.
// TRLC-LINKS: REQ-DSO-217
func measureCh(f *sample.Frame, s *sv, ch int) *measure.Result {
	if len(f.Codes8(ch)) < framecalc.Valid(f) {
		return nil
	}
	vpc, off := codeScale(f, s, ch)
	if !s.fe {
		off = 0
	}
	return measure.View{VoltsPerCode: vpc, OffV: off, SampleS: f.SampleS, Coupling: s.cpl[ch], Invert: s.hasInv && s.inv[ch]}.Shown(f, ch)
}

// measValue is one parameter of a measurement (NaN when it has none).
// TRLC-LINKS: REQ-DSO-217
func measValue(m *measure.Result, p int) float64 { return m.Value(measParams[p].id) }

// fmtMeas formats a parameter's value in its unit.
// TRLC-LINKS: REQ-DSO-217
func fmtMeas(p int, v float64, g readGrid) string {
	v = g.settle(p, v)
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "---"
	}
	switch measParams[p].unit {
	case "%":
		return join(g3(v), "%")
	default:
		if pre := g.prefix(p); v == 0 && pre != "" {
			return join("0", pre, measParams[p].unit)
		}
		return si(v, measParams[p].unit)
	}
}

// qtyMeas is fmtMeas for the instrument frame: "3.00 V", "50.0%", "—".
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
func qtyMeas(p int, v float64, g readGrid) string {
	v = g.settle(p, v)
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "—"
	}
	if measParams[p].unit == "%" {
		return join(fixed(v, 1), "%")
	}
	if pre := g.prefix(p); v == 0 && pre != "" {
		return join("0.00 ", choose(pre == "u", "µ", pre), measParams[p].unit)
	}
	return qty(v, measParams[p].unit, 3)
}

// readGrid is what a channel's readings resolve and the scales they are read
// at: the least volts and seconds, V/div (at the tip) and time/div.
type readGrid struct{ stepV, stepS, vdiv, tdiv float64 }

// readGridOf is channel ch's grid: a 256th of a converter code, what a Q8.8
// record resolves, and a millionth of a division of time, under what any
// interpolated crossing does.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
func readGridOf(s *sv, ch int) readGrid {
	vd := s.vdivTip(ch)
	return readGrid{stepV: vd / s.cpdOf(ch) / 256, stepS: 1e-6 * s.st.TdivS, vdiv: vd, tdiv: s.st.TdivS}
}

// settle is parameter p's v, 0 where it is less than the grid resolves.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
func (g readGrid) settle(p int, v float64) float64 {
	return uimodel.Resolved(v, g.least(p))
}

// least is the least the grid resolves of parameter p; 0 when not known.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
func (g readGrid) least(p int) float64 {
	switch measParams[p].unit {
	case "V":
		return g.stepV
	case "s":
		return g.stepS
	}
	return 1e-3 // Hz, %
}

// prefix is the SI prefix of parameter p's scale ("m" at 200 mV/div), which a
// zero reads in; "" for none.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
func (g readGrid) prefix(p int) string {
	scale := 0.0
	switch measParams[p].unit {
	case "V":
		scale = g.vdiv
	case "s":
		scale = g.tdiv
	}
	for _, st := range siSteps {
		if scale >= st.scale*0.9995 {
			return st.pre
		}
	}
	return ""
}

// median is the median of s (NaN for none), which it reorders.
// TRLC-LINKS: REQ-DSO-216
func median(s []float64) float64 {
	if len(s) == 0 {
		return math.NaN()
	}
	for _, v := range s {
		if v != v { // NaN: sorting's order (NaN first) decides
			slices.Sort(s)
			return s[len(s)/2]
		}
	}
	return nthFloat(s, len(s)/2)
}

// nthFloat returns the value sorting would put at x[k] (Hoare selection,
// reordering x; no NaN): the spectrum's noise floor is the median of its
// bins each frame, and a sort of them was most of its cost.
// TRLC-LINKS: REQ-DSO-216
func nthFloat(x []float64, k int) float64 {
	lo, hi := 0, len(x)-1
	for lo < hi {
		p := x[lo+(hi-lo)/2]
		i, j := lo, hi
		for i <= j {
			for x[i] < p {
				i++
			}
			for x[j] > p {
				j--
			}
			if i <= j {
				x[i], x[j] = x[j], x[i]
				i++
				j--
			}
		}
		switch {
		case k <= j:
			hi = j
		case k >= i:
			lo = i
		default:
			return x[k]
		}
	}
	return x[k]
}
