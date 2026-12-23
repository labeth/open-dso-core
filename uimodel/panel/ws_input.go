// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"time"

	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// Input routing (REQ-DSO-211, REQ-DSO-213). F1..F5 switch workspaces with
// no menu open and pick choices with one open. Adjust and its push are each
// workspace's tool (adjust.go). Horizontal Position moves the trigger
// position in every workspace and its push always centres it. V/DIV,
// vertical Position, Level and S/DIV keep their printed jobs, as do the
// pushes Variable, Zero and Zoom; the Level push sets 50 %.

// switchWS is F1..F5 with no menu open: that workspace, or its views
// when it is the active one. Entering BUS issues no bus detection.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-214
func (c *Controller) switchWS(i wsview.WS) {
	c.mu.Lock()
	focus := c.ui.focus
	c.ui.focus = false
	if focus && i == c.ui.ws { // back to the workspace it hides, and nothing more
		c.toastLocked(wsview.Names[i]+"  (Display: the plot alone again)", 1500*time.Millisecond)
		c.mu.Unlock()
		return
	}
	if i == c.ui.ws {
		c.mu.Unlock()
		c.againKey()
		return
	}
	c.enterWSLocked(i)
	c.mu.Unlock()
	if i != wsview.Bus {
		c.endEyeRaw() // the eye left with BUS
	}
	c.syncStreamView() // the stream ends with BUS, and starts again on its Stream view
	switch i {
	case wsview.Measure:
		c.seedMeas()
	case wsview.Bus, wsview.Scope, wsview.Spectrum, wsview.Compare:
		// nothing to seed; BUS detects only when asked (its Auto-detect,
		// the Adjust push, AUTO): a detection may change the time/div
	}
	s := c.snap()
	again := wsDefs[i].cycle
	if i == wsview.Compare {
		again = c.cmpAgainText(s)
	}
	c.mu.Lock()
	c.railNoteLocked(wsview.Names[i], "again: "+again)
	c.mu.Unlock()
}

// enterWSLocked makes i the workspace on its remembered view, Position on the
// trigger. SPECTRUM's zoom is along frequency, the others' along time:
// each axis keeps its own, put aside while the other shows. c.mu held.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-213
func (c *Controller) enterWSLocked(i wsview.WS) {
	u := &c.ui
	if (i == wsview.Spectrum) != (u.ws == wsview.Spectrum) {
		c.zoom, u.zoomAside = max(u.zoomAside, 1), c.zoom
		c.zoomOff, u.zoomAsideOff = u.zoomAsideOff, c.zoomOff
	}
	u.views[u.ws] = c.viewMode
	u.ws, u.adj2, u.vlist = i, false, false
	c.viewMode = u.views[i]
}

// againKey is the active workspace's key again: the list of its views, the
// other one of two (SCOPE, MEASURE), or COMPARE's master. The touch-first
// layout has no F-keys to choose with: there it steps the views.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-218
func (c *Controller) againKey() {
	frame := c.texts().frame
	c.mu.Lock()
	if frame && wsHasViewList(c.ui.ws) {
		c.openViewListLocked()
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	c.nextView()
}

// nextView shows the active workspace's next view (COMPARE: the review of a
// master, or cancel one stacking): a remote's "again".
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-218
func (c *Controller) nextView() {
	s := c.snap()
	if s.ui.ws != wsview.Compare {
		c.showView((wsViewIndex(s) + 1) % len(wsViewLabels[s.ui.ws]))
		return
	}
	switch {
	case s.stacking:
		c.stackCancel("", false) // stops the averaging: nothing stored is written
	case c.touchLayout() != nil:
		_ = c.stackStart() // the touch-first layout draws no review: it starts (it toasts why it cannot)
	default:
		c.openMasterReview() // what a master replaces; Start in it stacks
	}
}

// busViewName names BUS's view: Packets, Eye diagram, Stream or Visual.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-228, REQ-DSO-281
func busViewName(u *uiState) string {
	switch {
	case u.busStream:
		return labelStream
	case u.busEye:
		return "Eye diagram"
	case u.busVisual:
		return "Visual"
	}
	return labelPackets
}

// busPackets: BUS shows its packet list, the view the byte picker, the
// packet selection and the zoom onto a packet act on.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-281
func busPackets(u *uiState) bool {
	return u.ws == wsview.Bus && !u.busEye && !u.busStream && !u.busVisual
}

// visualAdjustToast: Visual draws the bus and has no packet to pick, so
// Adjust says where the packets are.
const visualAdjustToast = "Visual: no packet to pick here - BUS again for Packets"

// busViewNext names the view BUS's key again shows.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-228
func busViewNext(u *uiState) string {
	switch {
	case u.busStream:
		return "Visual"
	case u.busEye:
		return labelStream
	case u.busVisual:
		return labelPackets
	}
	return "Eye diagram"
}

// fKey is F1..F5: the picker's choice, the sheet's choice, or a workspace.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func (c *Controller) fKey(i int) {
	c.mu.Lock()
	wpick, open := c.ui.wpick, c.ui.open
	c.mu.Unlock()
	if s := c.snap(); s.ui.listing(s.now) {
		k := c.viewKeys(s)[i]
		if k.run == nil {
			c.noKeyHere(i)
			return
		}
		_ = k.run() // a view or its action: neither fails
		return
	}
	switch {
	case wpick:
		keys := c.pickKeys(c.snap())
		c.mu.Lock()
		c.ui.flashRow, c.ui.flashI, c.ui.flashUntil = "wpick", i, c.now().Add(350*time.Millisecond)
		c.mu.Unlock()
		if i >= len(keys) || keys[i].run == nil {
			c.noKeyHere(i)
			return
		}
		if err := keys[i].run(); err != nil {
			c.toast(err.Error(), 2000*time.Millisecond)
		}
	case open:
		c.sheetPressF(i)
	default:
		c.switchWS(wsview.WS(i))
	}
}

// menuKey is Menu On/Off: close the view list, the picker (a notice says it
// is cancelled) or the sheet, or open this workspace's sheet.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) menuKey() {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.ui.listing(c.now()):
		c.ui.vlist = false
	case c.ui.wpick:
		c.closePickLocked()
	case c.ui.open:
		c.closeSheetLocked()
	default:
		c.openWsSheetLocked()
	}
}

// helpKey opens the SYS tab on Help: the guide to this workspace; again
// closes it.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) helpKey() {
	c.mu.Lock()
	c.closePickLocked()
	c.mu.Unlock()
	c.keyTab("help")
	c.mu.Lock()
	if c.ui.open {
		c.ui.guide = 0
	}
	c.mu.Unlock()
}

// plotShownLocked reports whether the view is a Y-T plot, the one the focus
// view shows whole (render's shellTight). c.mu held.
// TRLC-LINKS: REQ-DSO-321
func (c *Controller) plotShownLocked() bool {
	bus := c.ui.ws == wsview.Bus
	list := c.streamList && serialProto(c.decProto) && c.decMode == decModeStream && c.stream != nil
	return c.viewMode == viewYT && !list && (!bus || !c.ui.busEye && !c.ui.busVisual)
}

// displayKey switches the focus view (the plot on the whole screen) on and
// off; while a sheet is open, or where no Y-T plot shows, it is the sheet's
// VIEW tab key, as it always is on the touch-first layout, which draws no
// focus view.
// TRLC-LINKS: REQ-DSO-321, REQ-DSO-299
func (c *Controller) displayKey() {
	c.mu.Lock()
	open := c.ui.open || !c.plotShownLocked() || c.touchLayout() != nil
	if !open {
		c.closePickLocked()
		c.ui.vlist = false
		c.ui.focus = !c.ui.focus
		if c.ui.focus {
			c.toastLocked("The plot alone  (Display again: back)", 1500*time.Millisecond)
		}
	}
	c.mu.Unlock()
	if open {
		c.keyTab(KeyDisplay)
	}
}

// adjustTurn is the Adjust knob.
// TRLC-LINKS: REQ-DSO-213
func (c *Controller) adjustTurn(dir, steps int) {
	c.mu.Lock()
	wpick, open, ws, eye, stream, visual := c.ui.wpick, c.ui.open, c.ui.ws, c.ui.busEye, c.ui.busStream, c.ui.busVisual
	second, cursors := c.ui.adj2, c.curOn
	c.mu.Unlock()
	switch {
	case wpick:
		c.pickMove(dir * steps)
	case open:
		c.sheetAdjust(dir, steps)
	case ws == wsview.Bus && eye && second:
		c.mu.Lock()
		c.ui.eyeX = clampF(c.ui.eyeX+float64(dir*steps)/64, -0.5, 0.5)
		c.mu.Unlock()
	case ws == wsview.Bus && eye:
		c.eyeThresholdTurn(dir * steps)
	case ws == wsview.Bus && stream && second && streamOn(c.snap()):
		c.scrollStreamList(dir * steps)
	case ws == wsview.Bus && stream:
		if !c.saysAbsent(featStream) {
			c.streamStopsTurn(dir * steps)
		}
	case ws == wsview.Bus && visual:
		c.toast(visualAdjustToast, 1500*time.Millisecond)
	case ws == wsview.Bus && second:
		c.busNextMatch(dir, steps)
	case ws == wsview.Bus:
		c.busAdjust(dir * steps)
	case ws == wsview.Spectrum && second:
		c.specFine(dir, steps)
	case ws == wsview.Spectrum:
		c.specAdjust(dir, steps)
	case ws == wsview.Measure, ws == wsview.Scope && cursors && c.texts().frame:
		c.cursorTurn(dir, steps)
	case ws == wsview.Compare:
		c.cmpAdjust(dir * steps)
	default:
		c.adjustScope(dir, steps)
	}
}

// positionTurn is the Horizontal Position knob: the trigger position (zoomed:
// the window), a menu's second knob, or SOUND's cycles or take.
// TRLC-LINKS: REQ-DSO-213
func (c *Controller) positionTurn(dir, steps int) {
	s := c.snap()
	switch {
	case s.ui.wpick:
		c.pickMove(dir * steps)
	case s.ui.open:
		c.sheetPosition(dir, steps)
	case s.ui.ws == wsview.Spectrum && s.viewMode == viewSound:
		if !c.saysAbsent(featSound) {
			c.soundPosition(dir * steps)
		}
	default:
		c.trigPosTurn(dir * steps)
	}
}

// posTool is the tool line's Position and push segments.
// TRLC-LINKS: REQ-DSO-213
func posTool(s *sv) []wsview.Seg { return toolLine(s) }

// idleTool is the tool line of a pane where Adjust has nothing to turn: the
// instrument's frame says so, as it always names both knobs' jobs.
// TRLC-LINKS: REQ-DSO-213, REQ-DSO-309
func idleTool(s *sv) []wsview.Seg {
	if s.frame {
		return toolLine(s, wsview.Seg{Key: ctlAdjust, Job: jobNone})
	}
	return posTool(s)
}

// toolLine is a pane's tool line: head, then Position's segments, in one
// slice with room for two more (a Zoom segment and its push) — built every frame.
// TRLC-LINKS: REQ-DSO-213
func toolLine(s *sv, head ...wsview.Seg) []wsview.Seg {
	trig := "trigger position"
	if s.zoom > 1 && zoomDrawn(s.viewMode) {
		trig = "zoom position"
	}
	out := make([]wsview.Seg, len(head), len(head)+4)
	copy(out, head)
	return append(out, wsview.Seg{Key: ctlPosition, Job: trig}, wsview.Seg{Key: ctlPush, Job: jobCentre})
}

// trigPosTurn moves the trigger position (zoomed: the zoom window).
// TRLC-LINKS: REQ-DSO-213
func (c *Controller) trigPosTurn(n int) {
	c.mu.Lock()
	z := c.zoom
	if z > 1 && zoomDrawn(c.viewMode) {
		c.zoomOff = clampF(c.zoomOff+float64(n)*0.02, -0.5, 0.5)
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	c.eng.SetTrigPosFrac(clampF(c.trigPos()+float64(n)*0.01, 0.02, 1))
}

// trigPos is the engine's trigger position (0.5 when unset).
// TRLC-LINKS: REQ-DSO-213
func (c *Controller) trigPos() float64 {
	f := c.eng.Snapshot().TrigPosFrac
	if f <= 0 {
		f = 0.5
	}
	return f
}

// adjustPush is the Adjust push (the byte picker: trigger on the
// highlighted byte).
// TRLC-LINKS: REQ-DSO-213
func (c *Controller) adjustPush() {
	c.mu.Lock()
	wpick, open, ws, eye, stream, visual := c.ui.wpick, c.ui.open, c.ui.ws, c.ui.busEye, c.ui.busStream, c.ui.busVisual
	cursors, view := c.curOn, c.viewMode
	c.mu.Unlock()
	switch {
	case wpick:
		c.pickUseKey()
	case open:
		c.sheetAdjustPush()
	case ws == wsview.Bus && eye:
		c.adjustJobToggle()
	case ws == wsview.Bus && stream && streamOn(c.snap()):
		c.adjustJobToggle() // Run/Stop stops and restarts the stream
	case ws == wsview.Bus && stream:
		c.streamAdjustPush()
	case ws == wsview.Bus:
		s := c.snap()
		dec := busDecoding(s)
		switch {
		case dec && visual:
			c.toast(visualAdjustToast, 1500*time.Millisecond)
		case dec:
			c.openPickWS()
		default:
			c.autoDecodeBus()
		}
	case ws == wsview.Spectrum && (view == viewFFT || view == viewSpectrogram):
		c.adjustJobToggle() // the view list's F5 sets the delta marker
	case ws == wsview.Spectrum:
		c.specDelta()
	case ws == wsview.Measure, ws == wsview.Scope && cursors && c.texts().frame:
		c.cursorPush()
	case ws == wsview.Compare:
		c.cmpAction()
	default:
		c.scopeAdjustPush()
	}
}

// tdivTurn is S/DIV turned n detents: the sheet's tab, the zoom factor while the view is zoomed
// (clockwise = more zoom), else the timebase (clockwise toward nS).
// TRLC-LINKS: REQ-DSO-213
func (c *Controller) tdivTurn(n int) {
	c.mu.Lock()
	open, z := c.ui.open, c.zoom
	c.mu.Unlock()
	s := c.snap()
	switch {
	case open:
		c.sheetTurnTab(n)
	case s.ui.ws == wsview.Spectrum && s.viewMode == viewSound && c.snd.takeZoom(n):
		// a SOUND take: S/DIV zooms it
	case z > 1 && zoomDrawn(s.viewMode):
		i := 0
		for k, f := range zoomFactors {
			if f == z {
				i = k
			}
		}
		_ = c.setZoom(zoomFactors[clampInt(i+n, 1, len(zoomFactors)-1)]) // an offered zoom
	default:
		_ = c.stepTdiv(-n) // at the ladder's end it stays
	}
}

// tdivPush is the S/DIV push (Zoom): zoom on/off; in BUS Packets onto the
// selected packet; in BUS Stream, a stopped stream's transcript or waveform.
// TRLC-LINKS: REQ-DSO-213, REQ-DSO-214, REQ-DSO-228
func (c *Controller) tdivPush() {
	s := c.snap()
	if !s.ui.open && !s.ui.wpick && s.ui.ws == wsview.Bus && s.ui.busStream && s.streamStopped {
		c.toggleStreamList() // a stopped stream: its transcript or its record's waveform
		return
	}
	if !s.ui.open && !s.ui.wpick && busPackets(&s.ui) {
		dec := busDecoding(s)
		if dec {
			c.busZoom()
			return
		}
	}
	if s.frame && !s.ui.open && !s.ui.wpick && s.ui.ws == wsview.Spectrum && s.viewMode == viewFFT && c.specZoom(s) {
		return
	}
	if !zoomDrawn(s.viewMode) {
		c.toast("No zoom in this view: it is on Y-T and the FFT", 1400*time.Millisecond)
		return
	}
	c.zoomToggle()
}

// zoomDrawn reports whether view mode draws the zoom window: Y-T (and the
// panes over it) and the FFT. The others show the whole record, so a zoom
// there would take S/DIV and Position from their jobs unseen.
// TRLC-LINKS: REQ-DSO-213
func zoomDrawn(mode int) bool { return mode == viewYT || mode == viewFFT }

// eyeThresholdTurn moves the eye's threshold cursor n codes (0.04 div each).
// TRLC-LINKS: REQ-DSO-215
func (c *Controller) eyeThresholdTurn(n int) {
	c.amu.Lock()
	r, ok := c.ana.eyeRes, c.ana.eyeOK
	c.amu.Unlock()
	if !ok {
		c.toast("The eye is still empty", 1000*time.Millisecond)
		return
	}
	c.mu.Lock()
	th := eyeThreshold(&c.ui, r)
	c.ui.eyeTh, c.ui.eyeThSet = clampF(th+float64(n), 28, 228), true
	c.mu.Unlock()
}

// ---- SCOPE ----

// adjHoldFor is how long SCOPE's Adjust keeps a value it took without being
// used: then a bumped knob changes nothing again.
const adjHoldFor = 10 * time.Second

// adjOfferFor is how long SCOPE's Adjust push offers the number set last in
// a sheet, unused: a holdoff set once was offered for the rest of the day.
const adjOfferFor = time.Minute

// lastValue is the number row set last in a sheet, nil when there is none, it
// is not in use now, or on the instrument's own frame its offer has run out.
// TRLC-LINKS: REQ-DSO-213
func lastValue(s *sv) *row {
	if s.frame && s.now.Sub(s.ui.adjSetT) >= adjOfferFor && s.now.Sub(s.ui.adjT) >= adjOfferFor {
		return nil
	}
	if r := rowByID[s.ui.adj]; r != nil && r.kind == wsview.Number && r.relevant(s) {
		return r
	}
	return nil
}

// adjTarget is the row SCOPE's Adjust tunes, nil for none. On the
// instrument's own frame: the active cursor with the cursors on, else the
// value set last in a sheet once a push has taken it, until it is unused for
// adjHoldFor. The touch-first layout, whose Adjust is a pair of buttons no
// sleeve can turn, tunes the last value at once, else the active cursor.
// TRLC-LINKS: REQ-DSO-213
func adjTarget(s *sv) *row {
	last := lastValue(s)
	switch {
	case !s.frame && last != nil:
		return last
	case s.curOn:
		return rowByID[cursorRowID(s.curSel)]
	case s.frame && s.ui.adjHeld && s.now.Sub(s.ui.adjT) < adjHoldFor:
		return last
	}
	return nil
}

// adjustScope is Adjust in SCOPE: tune the target row; without one it
// changes nothing and says how to give the knob a value.
// TRLC-LINKS: REQ-DSO-213
func (c *Controller) adjustScope(dir, steps int) {
	s := c.snap()
	r := adjTarget(s)
	if r == nil {
		c.toast(noAdjustText(s), 1800*time.Millisecond)
		return
	}
	if err := r.stepN(c, dir*max(steps, 1)); err != nil {
		c.toast(err.Error(), 1500*time.Millisecond)
	}
	c.mu.Lock()
	c.ui.adjT = c.now()
	c.mu.Unlock()
}

// noAdjustText says why SCOPE's Adjust turns nothing and what gives it a job.
// TRLC-LINKS: REQ-DSO-213
func noAdjustText(s *sv) string {
	if l := lastValue(s); l != nil {
		return "Adjust is free: push it to take " + l.label
	}
	if l := rowByID[s.ui.adj]; l != nil && !l.relevant(s) {
		return "Adjust: " + l.label + " is not in use now - set a value in a sheet"
	}
	return "Adjust is free: set a number in a menu, then push it here"
}

// scopeAdjustPush is the Adjust push in SCOPE with the cursors off: take the
// value set last in a sheet, or let go of it. The touch-first layout's opens
// the sheet at the row Adjust tunes (else this workspace's sheet).
// TRLC-LINKS: REQ-DSO-213
func (c *Controller) scopeAdjustPush() {
	s := c.snap()
	r := adjTarget(s)
	if s.frame {
		take := r == nil
		if take {
			r = lastValue(s)
		}
		if r == nil {
			c.toast(noAdjustText(s), 1800*time.Millisecond)
			return
		}
		c.mu.Lock()
		c.ui.adjHeld, c.ui.adjT = take, s.now
		c.mu.Unlock()
		c.toast(choose(take, "Adjust: "+r.label+" "+r.valueText(s)+"  (push: let go)", "Adjust let go of "+r.label), 1400*time.Millisecond)
		return
	}
	if r == nil {
		r = rowByID[s.ui.adj]
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if r == nil {
		c.openWsSheetLocked()
		return
	}
	ti := rowTab[r.id]
	c.openSheetLocked(ti, "adjust")
	c.ui.rowAt[ti] = rowIndex(r.id, c.shape())
}

// ---- run control ----

// runAuto is Auto: in BUS a new bus scan framed for reading (busAuto),
// elsewhere autoset; any menu closes and the workspace stays. Run from a
// remote, it leaves the LCD's menus as they are. It frames for the LCD's
// workspace, or for the one a page names (InjectAutoFor).
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-211, REQ-DSO-223, REQ-DSO-226
func (c *Controller) runAuto() {
	c.endWebCapture()
	c.mu.Lock()
	if c.apiDepth == 0 {
		c.closeSheetLocked()
		c.closePickLocked()
		c.ui.vlist = false
	}
	ws, view := c.autoTargetLocked()
	inSound := c.lcdInSoundLocked()
	c.mu.Unlock()
	if ws != wsview.Spectrum || view != viewSound {
		// AUTO frames captures: a page's audio stream gives the fabric back
		// first, or the sweep would search a stream for a signal.
		c.snd.lcdTake(inSound)
	}
	if ws == wsview.Bus {
		c.busAuto() // a new bus scan, framed for reading
		return
	}
	c.autoset()
}

// autoTargetLocked is the workspace AUTO frames for and its view: the one a
// page named for this press, else the LCD's. c.mu held.
// TRLC-LINKS: REQ-DSO-226
func (c *Controller) autoTargetLocked() (wsview.WS, int) {
	if c.autoFor == int(wsview.Count)+1 {
		return wsview.Spectrum, viewSound
	}
	if c.autoFor > 0 {
		ws := wsview.WS(c.autoFor - 1)
		if ws != c.ui.ws {
			return ws, c.ui.views[ws]
		}
	}
	return c.ui.ws, c.viewMode
}

// InjectAutoFor presses AUTO for workspace id ("bus", "SPECTRUM", ...) on
// the panel goroutine: the AUTO of the workspace a page shows, whichever the
// LCD shows. An unknown id is refused.
// TRLC-LINKS: REQ-DSO-226
func (c *Controller) InjectAutoFor(id string) bool {
	ws := wsIndex(id)
	if id == "sound" { // the web's SOUND tab: SPECTRUM's SOUND view, whatever the LCD shows
		ws = int(wsview.Count)
	}
	if ws < 0 {
		return false
	}
	select {
	case c.inject <- func() {
		c.mu.Lock()
		c.autoFor = ws + 1
		c.mu.Unlock()
		c.button(KeyAuto)
		c.mu.Lock()
		c.autoFor = 0
		c.mu.Unlock()
	}:
		return true
	default:
		return false
	}
}

// defaultSetupUI is Default Setup: factory settings, any menu closes, the
// focus view ends and SCOPE shows, as at power-on. Run from a remote, it
// leaves the LCD's menus as they are.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-211, REQ-DSO-214
func (c *Controller) defaultSetupUI() {
	c.stackCancel("", false)
	c.DefaultSetup()
	c.mu.Lock()
	old := c.ui
	c.ui = freshUI()
	c.ui.nch, c.ui.boot, c.ui.touch = c.nch, old.boot, old.touch
	if c.apiDepth > 0 {
		u := &c.ui
		u.open, u.tab, u.via, u.rowAt, u.wsTab = old.open, old.tab, old.via, old.rowAt, old.wsTab
		u.edit, u.sub, u.pick, u.wpick = old.edit, old.sub, old.pick, old.wpick
	}
	c.ui.keyNow, c.ui.mute = old.keyNow, old.mute // a held key's release is still to come
	c.ui.statT = c.now()
	c.viewMode = c.ui.views[c.ui.ws]
	c.meas, c.fftSrc, c.peakN, c.stackN = nil, 0, defPeaks, 64
	c.mu.Unlock()
	c.dropAna()
}

// freshUI is the UI at power-on: SCOPE, every workspace on its own view.
// TRLC-LINKS: REQ-DSO-211
func freshUI() uiState {
	u := uiState{zoomLast: 10, bodeIdx: -1, bodeRef: -1}
	for i := range u.views {
		u.views[i] = wsDefs[i].view
	}
	for i := range u.wsTab {
		u.wsTab[i] = -1
	}
	for i, t := range sheetTabs {
		u.rowAt[i] = t.home
	}
	return u
}
