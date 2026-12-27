// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"slices"
	"sync"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/prototrig"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// Task workspaces (ADR-TASK-WORKSPACES). With no menu open, F1..F5 switch the
// SCOPE, BUS, SPECTRUM, MEASURE and COMPARE workspaces; the active one's key
// again shows its next view. Each workspace re-lays the LCD for its job (a
// task pane above the trace) and gives Adjust and Horizontal Position a tool.
// A settings sheet or the BUS byte picker gives F1..F5 to the menu.

// Display views (the instrument's view mode, also the VIEW sheet's View row).
const (
	viewYT = iota
	viewXY
	viewFFT
	viewBode
	viewSpectrogram
	viewSound
	numViews
)

// viewName names a view mode.
// TRLC-LINKS: REQ-DSO-211
func viewName(v int) string {
	switch v {
	case viewXY:
		return "X-Y"
	case viewFFT:
		return "FFT"
	case viewBode:
		return "Bode"
	case viewSpectrogram:
		return "Waterfall"
	case viewSound:
		return "Sound"
	}
	return "Y-T"
}

// wsDef is a workspace's fixed layout.
type wsDef struct {
	tabs  []string // its own sheet tabs, first in its sheet
	view  int      // the view it starts on
	cycle string   // what its key again cycles (rail label)
}

// wsDefs are the five workspaces (REQ-DSO-211).
var wsDefs = [wsview.Count]wsDef{
	{tabs: []string{tabIDTrig, "ch1", "ch2", "ch3", "ch4", tabIDTime, "acq"}, view: viewYT, cycle: "Y-T / X-Y"},
	{tabs: []string{"bus", tabIDTrig, tabIDTime}, view: viewYT, cycle: viewsAgain},
	{tabs: []string{tabIDView, "snd", "acq", tabIDTime}, view: viewFFT, cycle: viewsAgain},
	{tabs: []string{tabIDMeas, "curs", "acq"}, view: viewYT, cycle: "statistics / all values"},
	{tabs: []string{"cmp", "ch1", "ch2", "ch3", "ch4"}, view: viewYT, cycle: "stack a master"},
}

// wsKeys name the F-key of each workspace.
var wsKeys = [wsview.Count]string{"F1", "F2", "F3", "F4", "F5"}

// Sheet sub-modes on the BUS tab's Match bytes row.
const (
	subNone  = iota
	subMatch // the match editor (keyboard)
	subPick  // pick bytes from the screen
	numSubs
)

// pickState is the byte picker: the bytes of the listed packets.
type pickState struct {
	toks  []wsview.PickTok
	start int    // the first byte F5 triggers on
	n     int    // units picked from it (0: 1)
	first int    // where it opened
	unit  int    // bytes a decoded unit takes (a MIL-1553 word 2, an ARINC 429 field 3; else 1)
	proto string // the bus's name (a decode.Result's)
}

// uiState is the workspace UI (guarded by Controller.mu).
type uiState struct {
	ws     wsview.WS
	views  [wsview.Count]int // the display view each workspace remembers
	busEye bool              // BUS shows the eye diagram
	// busStream: BUS shows the decoded stream, its third view (else, with
	// busEye false, the packets)
	busStream bool
	// busVisual: BUS shows the bus drawn as what it carries, its fourth view
	busVisual bool
	measAll   bool // MEASURE shows all values (else statistics)

	open  bool              // a settings sheet is open
	tab   int               // the sheet's tab (index into sheetTabs)
	nch   int               // the scope's channels (the tabs and rows it has)
	touch bool              // the touch layout (EnableHD)
	boot  bool              // the board offers a boot target (the SYS sheet's Next boot row)
	via   string            // the key that opened it
	rowAt [numTabs]int      // the remembered row of each tab
	wsTab [wsview.Count]int // where the sheet was left per workspace (-1: never)
	edit  bool              // Adjust-push edit mode on the row
	// editWas is the row's value when the edit began, for its Cancel
	editWas float64
	digits  digitEdit // a number edited digit by digit
	sub     int       // subNone / subMatch / subPick
	pick    pickState
	wpick   bool // the workspace picker (BUS pane) is open
	focus   bool // the plot takes the whole screen (DISPLAY switches it)
	// adj2: Adjust does the view's second job (its push toggles it: the
	// eye's sample point, a stream's transcript, the fine marker; the view
	// list's F5 BUS's next match); else its first.
	adj2 bool
	// measTop is the first of the readouts MEASURE's statistics show, as far as
	// Adjust turned it (measFirst).
	measTop int
	// vlist: the view list is open (F2 or F3 again), until vlistUnt
	vlist    bool
	vlistUnt time.Time
	curTurnT time.Time // the last cursor detent, to tell slow from quick

	flashRow   string // the F-key flash, tied to its row
	flashI     int
	flashUntil time.Time

	adj      string    // the number row set last in a sheet: SCOPE's Adjust tunes it once pushed
	adjT     time.Time // when Adjust last tuned or took it
	adjSetT  time.Time // when a sheet set it last
	adjHeld  bool      // SCOPE's Adjust push took it (adjTarget)
	zoomLast int
	// the zoom of the axis not shown: SPECTRUM's while in another workspace,
	// the time views' while in SPECTRUM (enterWSLocked); 0 none
	zoomAside    int
	zoomAsideOff float64
	guide        int // the Help page: 0 workspace, 1 sheets, 2 knobs and lamps

	noteWS    wsview.WS // the rail label beside a workspace key
	noteHead  string
	noteText  string
	noteUntil time.Time
	notice    string  // a short notice over the plot
	busy      string  // long work under way (SetBusy): shown until cleared, over any notice
	busyDone  float64 // its share done, 0 to 1; -1: no bar
	noticeUnt time.Time
	went      string // what went with the last change of the channels (sayWent)
	remote    string // the last remote change ("REMOTE  TRIG level 1.25 V")
	remoteRow string
	remoteUnt time.Time

	cmpRow       int  // COMPARE: the chosen row
	busFailed    bool // BUS: the last auto-detection found no bus
	busFound     bool // the last auto-detection filled in the bus busNote names
	busDetecting bool
	busNote      string  // what the last detection found, or why it found none
	eyeX         float64 // BUS eye: the sample point, UI from the centre
	eyeTh        float64 // the threshold, codes
	eyeThSet     bool
	specF        float64 // SPECTRUM: the marker (Hz); unset follows the largest peak
	specFSet     bool
	specRef      float64 // the delta reference (Hz)
	specRefSet   bool
	bodeIdx      int // Bode: the marked point; -1 follows the sweep
	bodeRef      int // the delta reference point; -1 none
	statT        time.Time
	masterN      int // the last master: depth, source, when
	masterSrc    int
	masterT      time.Time
	hasMaster    bool

	// confirm is the review open before a write (confirm.go); keyNow is the
	// key being handled, mute a key whose presses count for nothing until
	// it is released (its auto-repeat).
	confirm confirmState
	keyNow  string
	mute    string
}

// Notice durations.
const (
	railNoteFor   = 1600 * time.Millisecond
	noticeFor     = 1500 * time.Millisecond
	readersFor    = 4 * time.Second // what a channel switched off ended: more to read
	remoteNoteFor = 1500 * time.Millisecond
)

// now reads the controller's clock (c.mu held or not: clock is set once).
// TRLC-LINKS: REQ-DSO-211
func (c *Controller) now() time.Time {
	if c.clock != nil {
		return c.clock()
	}
	return time.Now()
}

// wallNow is the wall time for s's view: the snapshot's own time unless a
// test clock drives it. A clock read is two system calls on the device.
// TRLC-LINKS: REQ-DSO-211
func (c *Controller) wallNow(s *sv) time.Time {
	if c.clock != nil {
		return time.Now()
	}
	return s.now
}

// toast shows a short notice over the plot for d (c.mu held).
// TRLC-LINKS: REQ-DSO-211
func (c *Controller) toastLocked(msg string, d time.Duration) {
	c.ui.notice, c.ui.noticeUnt = msg, c.now().Add(d)
}

// toast shows a short notice over the plot for d.
// TRLC-LINKS: REQ-DSO-211
func (c *Controller) toast(msg string, d time.Duration) {
	c.mu.Lock()
	c.toastLocked(msg, d)
	c.mu.Unlock()
}

// Notice shows a notice of the application's over the plot, long enough to be
// read after a start.
// TRLC-LINKS: REQ-DSO-211
func (c *Controller) Notice(msg string) { c.toast(msg, 4*noticeFor) }

// SetBusy shows text over the plot with a progress bar at done (0 to 1)
// until it is cleared with text "": long work the application runs, such
// as a calibration, which the user should not disturb. A done below 0
// shows the text without a bar (the work's result); text may hold several
// lines.
// TRLC-LINKS: REQ-DSO-211
func (c *Controller) SetBusy(text string, done float64) {
	if done >= 0 {
		done = min(done, 1)
	} else {
		done = -1
	}
	c.mu.Lock()
	c.ui.busy, c.ui.busyDone = text, done
	c.mu.Unlock()
}

// railNote labels the active workspace's key for railNoteFor (c.mu held).
// TRLC-LINKS: REQ-DSO-211
func (c *Controller) railNoteLocked(head, text string) {
	c.ui.noteWS, c.ui.noteHead, c.ui.noteText = c.ui.ws, wsKeys[c.ui.ws]+" "+head, text
	c.ui.noteUntil = c.now().Add(railNoteFor)
}

// snap reads everything the rows and panes show.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func (c *Controller) snap() *sv {
	s := new(sv)
	c.snapInto(s)
	return s
}

// svPool keeps the state reads of the calls made every frame and tick
// (HUD, OnFrame, the lamps, publish): five kilobytes each. What they build
// from one holds values and strings, never the sv or a pointer into it.
var svPool = sync.Pool{New: func() any { return new(sv) }}

// snapLent is snap in a lent sv, given back with release when the caller has
// built what it needs.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func (c *Controller) snapLent() *sv {
	s, _ := svPool.Get().(*sv)
	c.snapInto(s)
	return s
}

// release gives a lent sv back, cleared: the next read starts from the zero
// value, as a new one does.
// TRLC-LINKS: REQ-DSO-211
func (s *sv) release() {
	*s = sv{}
	svPool.Put(s)
}

// snapInto is snap into s, a zero sv.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func (c *Controller) snapInto(s *sv) {
	s.ctl, s.now, s.st, s.hw, s.tdivs, s.nch = c, c.now(), c.eng.Snapshot(), c.hw, c.tdivs, c.nch
	s.eitherEdge = c.eitherEdge
	for ch := range s.nch {
		s.cpd[ch] = math.Float64frombits(c.cpd[ch].Load())
	}
	s.memDepth = s.st.MemDepth
	if md, ok := c.eng.(interface{ MemDepth() int }); ok {
		s.memDepth = md.MemDepth()
	}
	src := s.chOf(s.st.TrigSource)
	g := c.lv.TrigLevelGrid(src)
	s.trigLo, s.trigHi = g.Min, g.Max
	s.trigV = c.lv.TrigLevelOrIn(s.st, 0, src)
	s.trigSaved = c.lv.SaveTrigLevelIn(s.st)
	if c.fe != nil {
		s.fe = true
		for ch := range s.nch {
			s.vert[ch] = c.vstepOf(ch)
			s.offRange[ch] = c.fe.OffsetRangeV(ch)
		}
		c.snapChannels(s)
	} else {
		for ch := range s.nch {
			s.probe[ch], s.vert[ch], s.offRange[ch] = 1, noFrontEnd, 40
		}
	}
	s.trigGrid = math.Abs(c.lv.TrigStepsV(1)) * s.probe[src]
	if s.trigStep = levelStep(s.vdivTip(src), s.trigGrid); s.trigStep == 0 {
		s.trigStep = s.trigGrid
	}
	if i := c.inverts(); i != nil {
		s.hasInv = true
		for ch := range c.nch {
			s.inv[ch] = i.IsInverted(ch)
		}
	}
	if se := c.serialTrig(); se != nil {
		s.hasSerial, s.serial = true, se.SerialConfig()
	}
	q := s.st.TrigQual
	cs, shower := c.fe.(channelShower)
	var on [maxChans]bool
	if shower {
		for ch := range s.nch {
			on[ch] = cs.ChannelOn(ch)
		}
	}
	c.mu.Lock()
	c.sayFaultLocked()
	if shower { // the instrument state's: a page or SCPI may have switched one
		c.chDisp = on
	}
	if q.PulseLvl <= 0 { // an engine that does not publish its qualifiers: the shadows
		q = engine.TrigQual{
			PulseLvl: c.pulseLvl, PulseMinNs: c.pulseMin, PulseMaxNs: c.pulseMax, PulseCond: c.pulseCond,
			SlopeLo: c.slopeLo, SlopeHi: c.slopeHi, SlopeMinNs: c.slopeMin, SlopeMaxNs: c.slopeMax, SlopeCond: c.slopeCond,
			VideoStd: c.videoStd, VideoLine: c.videoLine, VideoNeg: c.videoNeg,
		}
	}
	s.pulse = [4]float64{q.PulseLvl, q.PulseMinNs, q.PulseMaxNs, float64(q.PulseCond)}
	s.slope = [5]float64{q.SlopeLo, q.SlopeHi, q.SlopeMinNs, q.SlopeMaxNs, float64(q.SlopeCond)}
	s.video = [3]int{q.VideoStd, q.VideoLine, b2ic(q.VideoNeg)}
	s.chDisp, s.showMeas, s.persist = c.chDisp, c.showMeas, c.persist
	s.captured = s.chDisp
	if s.st.SerialMode != 0 && prototrig.TwoLine(s.serial.Proto) {
		s.captured[c.chOf(s.serial.ChA)], s.captured[c.chOf(s.serial.ChB)] = true, true
	}
	s.viewMode, s.mathMode, s.zoom, s.zoomOff = c.viewMode, c.mathMode, c.zoom, c.zoomOff
	s.mathCh, s.xyCh = c.mathCh, c.xyCh
	s.decProto, s.decBaud, s.decChA, s.decChB = c.decProto, c.decBaud, c.decChA, c.decChB
	s.decCPOL, s.decCPHA, s.decLSB, s.decFormat = c.decCPOL, c.decCPHA, c.decLSB, c.decFormat
	s.decParity, s.decInv, s.decBits = c.decParity, c.decInv, c.decBits
	s.decDataBaud, s.busFound = c.decDataBaud, c.busFound
	s.decLayer, s.decLayerAddr, s.decLayerDir = c.decLayer, c.decLayerAddr, c.decLayerDir
	s.decDelayNs, s.decDelayAuto, s.decFine, s.spiEye = c.decDelayNs, c.decDelayAuto, c.decFine, c.spiEyeLocked()
	s.decAuto, s.modeGuess = c.auto.filled, c.auto.guess
	s.autoUndo = c.undo.key == undoAuto && s.now.Before(c.undo.until)
	s.decMode, s.decTrig, s.decValue, s.streamList = c.decMode, c.decTrig, c.decValue, c.streamList
	s.hasStream = c.stream != nil
	_, s.hasSound = c.eng.(soundEngine)
	s.records = math.Float64frombits(c.curRecords.Load()) /
		framecalc.Screen{Tdiv: math.Float64frombits(c.curTdiv.Load()), Now: s.st.TdivSet()}.Stretch()
	if c.curPend != nil { // anchor fractions to the signal on the scales now
		for k := range 2 {
			c.curT[k], c.curV[k] = cursorTimeAt(s, c.curPend[0][k]), s.shown(c.curVCh, cursorVoltAt(s, c.curPend[1][k], c.curVCh))
		}
		c.curPend = nil
	}
	s.curOn, s.curType, s.curSel, s.curT, s.curV, s.curVCh = c.curOn, c.curType, c.curSel, c.curT, c.curV, c.curVCh
	for k := range 2 {
		s.curV[k] = s.shown(s.curVCh, s.curV[k])
		s.curX[k], s.curY[k] = cursorXOf(s, s.curT[k]), cursorYOf(s, s.curV[k], s.curVCh)
	}
	for i, r := range c.refs {
		s.refHas[i], s.refShow[i] = r.has, r.show
		s.refC2[i], s.refTdiv[i] = r.cs[1] != nil, r.tdiv
	}
	s.srActive, s.srFocus, s.srCh, s.srK = c.srActive, c.srFocus, c.srCh, c.srK
	s.srSeeding = c.srSeeding
	s.srStopMode, s.srStopVal, s.srStatus = c.srStopMode, c.srStopVal, c.srStatus
	s.srManLo, s.srManHi, s.srFPGABusy = c.srManLo, c.srManHi, c.srFPGABusy
	if c.srStack != nil {
		s.srGateLo, s.srGateHi, s.srN = c.srGate()
	}
	s.maskN, s.maskTol, s.maskBusy, s.maskMsg = c.maskN, c.maskTol, c.maskBuilding, c.maskMsg
	s.meas = slices.Clip(c.meas)
	s.fftWin, s.fftLog = c.fftWin, c.fftLog
	s.fftSrc, s.peakN, s.stackN, s.stacking = c.fftSrc, c.peakN, c.stackN, c.stack != nil
	s.slotUsed, s.slotSum = c.slotUsed, c.slotSum
	s.remoteNotices, s.hasHardcopy = c.remoteNotices, c.hardcopy != nil
	s.boot, s.bootNext = c.bootTarget != nil, c.bootNextLocked()
	s.autoBusy = c.autosetBusy
	s.skin, s.typeface = c.skin, c.typeface
	s.saverMin, s.offMin, s.screen = c.saverMin, c.offMin, c.screenLocked(s.now)
	s.ui = c.ui
	s.snd, s.sndRow = c.snd.Settings(), c.snd.rowInfo()
	stream, begins := c.stream, c.streamBegins != 0
	c.mu.Unlock()
	if stream != nil && serialProto(s.decProto) && s.decMode == decModeStream {
		s.streamStopped = !stream.Active() && !begins
		s.streamMode = stream.Snapshot().Mode
	}
}

// snapChannels reads the front end's channel settings into s (snap): probe,
// coupling, offset and bandwidth limit.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func (c *Controller) snapChannels(s *sv) {
	b, hasBWL := c.fe.(interface{ BWL(ch int) bool })
	if cs, ok := c.fe.(interface {
		ChannelState(ch int) (offV float64, cpl int, probe float64, bwl bool)
	}); ok {
		// a channel's settings under one lock, not one a value
		for ch := range s.nch {
			off, cpl, p, bwl := cs.ChannelState(ch)
			s.probe[ch], s.cpl[ch], s.offV[ch] = hal.ProbeFactor(p), cpl, off
			if hasBWL {
				s.hasBWL, s.bwl[ch] = true, bwl
			}
		}
	} else {
		for ch := range s.nch {
			s.probe[ch] = c.fe.ProbeFactor(ch)
			s.cpl[ch] = c.fe.Coupling(ch)
			s.offV[ch] = c.fe.OffsetReqV(ch)
		}
		if hasBWL {
			s.hasBWL = true
			for ch := range s.nch {
				s.bwl[ch] = b.BWL(ch)
			}
		}
	}
}
