// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"slices"
	"strings"

	"github.com/labeth/open-dso-core/analysis"
	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/settings"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// SettingsView reports the controller-owned slice of the persisted setup
// (settings.Panel surface): the decode setup, the display state, the
// workspace UI, the screen saver's times and the colour skin, so a restart or
// a recalled setup returns where it was (a setup memory leaves the screen's
// own settings out).
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-211, REQ-DSO-221, REQ-DSO-322
func (c *Controller) SettingsView() settings.ViewState {
	s := c.snap()
	ser := serialSettingsOf(s) // the engine's serial trigger, as snap read it
	c.mu.Lock()
	defer c.mu.Unlock()
	peaks := c.peakN
	if peaks == defPeaks {
		peaks = 0 // the factory count is left out: a file at it keeps its bytes
	}
	ui := settings.UI{
		Set: true, Workspace: int(c.ui.ws), BusEye: c.ui.busEye, BusStream: c.ui.busStream, BusVisual: c.ui.busVisual,
		MeasAll: c.ui.measAll, FFTSource: c.fftSrc, FFTWindow: int(c.fftWin), FFTLog: c.fftLog, Peaks: peaks, MasterDepth: c.stackN, RemoteNotices: c.remoteNotices,
		MaskFrames: c.maskN, MaskTol: c.maskTol + 1, SrCh: c.srCh + 1, SrGrid: c.srK, SrStop: c.srStopMode + 1, SrTarget: c.srStopVal,
	}
	for i := range ui.Views {
		ui.Views[i] = c.ui.views[i]
	}
	ui.Views[c.ui.ws] = c.viewMode
	if c.page.on {
		// the web page's stream is the page's: the scope's own view is the
		// one it goes back to when the page lets go
		ui.BusStream, ui.BusVisual = false, c.page.busVisual
		ui.Workspace = int(c.page.ws)
	}
	for i, it := range c.meas {
		if i < len(ui.Meas) {
			ui.Meas[i] = it.ch*32 + it.param + 1
		}
	}
	disp := settings.Display{
		MathMode: c.mathMode, ShowMeas: c.showMeas, Persist: c.persist,
		Hidden: [2]bool{!c.chDisp[0], !c.chDisp[1]},
		MathCh: pairOut(c.mathCh), XYCh: pairOut(c.xyCh),
		Set: true, CurAt: true, CurT: c.curT, CurV: c.curV, CurVCh: c.curVCh,
		CurSel: c.curSel, Zoom: c.zoom, ZoomOff: c.zoomOff,
	}
	for i := range disp.HiddenMore {
		disp.HiddenMore[i] = 2+i < c.nch && !c.chDisp[2+i] // a channel the scope lacks is not hidden
	}
	if c.curOn {
		disp.CurMode = 1 + c.curType
	}
	if i := c.inverts(); i != nil {
		for ch := range c.nch {
			if ch < 2 {
				disp.Invert[ch] = i.IsInverted(ch)
			} else {
				disp.InvertMore[ch-2] = i.IsInverted(ch)
			}
		}
	}
	return settings.ViewState{
		ViewMode: c.viewMode,
		// Math, measurements, persistence, channel visibility, invert, cursors
		// and zoom: part of a setup, so a restart and a recall keep them.
		Display: disp,
		Decode: settings.Decode{
			Proto: c.decProto, Baud: c.decBaud, DataBaud: c.decDataBaud,
			ChA: c.decChA, ChB: c.decChB,
			CPOL: c.decCPOL, CPHA: c.decCPHA, LSB: c.decLSB,
			DelayNs: c.decDelayNs, DelayAuto: c.decDelayAuto, Fine: c.decFine,
			Format:     c.decFormat,
			StreamTrig: c.decTrig, StreamValue: c.decValue,
			Parity: c.decParity, Inverted: c.decInv, FrameBits: c.decBits,
			Layer: c.decLayer, LayerAddr: c.decLayerAddr + 1, LayerDir: c.decLayerDir,
		},
		UI:     ui,
		Serial: ser,
		Screen: settings.Screen{Set: true, SaverMin: c.saverMin, OffMin: c.offMin, Skin: design.Skins[c.skin].Name, Typeface: design.Typefaces[c.typeface].Name},
		Sound:  soundSettingsOut(s.snd),
	}
}

// savedLook is the look of saved settings sc; a name that is none's, or none
// at all, is the default.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-324
func (c *Controller) savedLook(sc settings.Screen) (skin, typeface int) {
	skin, typeface = design.SkinIndex(sc.Skin), design.TypefaceIndex(sc.Typeface)
	if design.Skins[skin].Name != sc.Skin {
		skin = c.defLook.Skin
	}
	if design.Typefaces[typeface].Name != sc.Typeface {
		typeface = c.defLook.Typeface
	}
	return skin, typeface
}

// soundSettingsOut is SOUND's settings as the settings file keeps them.
// TRLC-LINKS: REQ-DSO-273, REQ-DSO-089
func soundSettingsOut(s SoundSettings) settings.Sound {
	return settings.Sound{
		Set: true, A4: s.A4, Ch: s.Ch, Ref: s.Ref, Range: s.Range, Slow: s.Slow, Page: s.Page, Cycles: s.Cycles,
		ABIn: s.ABIn, EnvCV: s.EnvCV, Gate: s.Gate, GateV: s.GateV, VOctAuto: s.VOctAuto, Drift: s.Drift, PreS: s.PreS, PostS: s.PostS, TrigGate: s.TrigGate,
	}
}

// soundSettingsIn is a saved SOUND block as settings (bounded on the way in).
// The drift log comes back off: it runs only while SOUND shows, and on at
// power-on it held the audio stream before anything showed SOUND.
// TRLC-LINKS: REQ-DSO-273, REQ-DSO-089, REQ-DSO-276
func soundSettingsIn(s settings.Sound) SoundSettings {
	if s.PostS == 0 && s.PreS == 0 {
		s.PreS, s.PostS = 1, 4 // a file from before takes
	}
	return cleanSoundSettings(SoundSettings{
		A4: s.A4, Ch: s.Ch, Ref: s.Ref, Range: s.Range, Slow: s.Slow, Page: s.Page, Cycles: s.Cycles,
		ABIn: s.ABIn, EnvCV: s.EnvCV, Gate: s.Gate, GateV: s.GateV, VOctAuto: s.VOctAuto,
		PreS: s.PreS, PostS: s.PostS, TrigGate: s.TrigGate,
	}, maxChans) // the scope's own count bounds them again as they are applied
}

// serialSettingsOf is the serial trigger as the settings file keeps it, from
// a snapshot (its engine stats and serial configuration).
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-089
func serialSettingsOf(s *sv) settings.Serial {
	if !s.hasSerial {
		return settings.Serial{}
	}
	p := s.serial
	return settings.Serial{
		Set: true, Armed: s.st.SerialMode != 0,
		Match: strings.Join(tokensOf(p), " "), Addr: p.Addr, RW: p.RW,
	}
}

// restoreSerial puts back a saved serial trigger: the match, the I2C address
// and direction, then arms it through the TRIG tab's own path, which needs
// the restored bus. A match that no longer parses is any byte; a trigger
// that cannot arm stays off.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-089
func (c *Controller) restoreSerial(s settings.Serial) {
	se := c.serialTrig()
	if se == nil || !s.Set {
		return
	}
	toks, err := parseMatchText(s.Match)
	if err != nil {
		c.logf("settings: serial match %q: %v - any byte", s.Match, err)
		toks = nil
	}
	p := c.serialBus(se.SerialConfig())
	if p.Bytes, p.Pattern, err = compileTokens(toks, engine.TokenMask(p)); err != nil {
		c.logf("settings: serial match %q: %v - any byte", s.Match, err)
		p.Bytes, p.Pattern = nil, nil
	}
	p.Addr, p.RW = clampInt(s.Addr, -1, 127), clampInt(s.RW, 0, 2)
	se.SetSerialParams(p)
	if st := c.eng.Snapshot(); s.Armed && st.SerialMode == 0 {
		if err := c.armSerial(); err != nil {
			c.logf("settings: serial trigger not re-armed: %v", err)
		}
	} else if !s.Armed && st.SerialMode != 0 {
		c.setTrigTypeIndex(st, 0)
	}
}

// ApplySettingsView restores the controller-owned setup, enforcing the
// domains the BUS and VIEW tabs keep: proto a decoder, a baud the decoders
// take, clock and data on opposite channels for the two-signal protocols,
// format and view in range, a workspace and its views. Hostile values
// degrade to defaults — never a panic, never an out-of-domain field. A
// recalled workspace is entered as F1..F5 enters it (its view applied). A
// screen saver time the rows do not offer is the factory time.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-211, REQ-DSO-221, REQ-DSO-222, REQ-DSO-322
func (c *Controller) ApplySettingsView(v settings.ViewState) {
	d := v.Decode
	// Auto is a detection, not a decoder to load.
	if d.Proto < framecalc.ProtoOff || d.Proto >= framecalc.NumProtos || d.Proto == framecalc.ProtoAuto {
		d.Proto = framecalc.ProtoOff
	}
	slowest := 50
	if defaultRate(d.Proto) < slowest { // Morse, DCF77
		slowest = 1
	}
	if d.Baud < slowest || d.Baud > maxDecBaud {
		d.Baud = defaultRate(d.Proto)
	}
	d.ChA, d.ChB = c.chOf(d.ChA), c.chOf(d.ChB)
	if d.ChB == d.ChA {
		d.ChB = (d.ChA + 1) % c.nch // data on another channel
	}
	d.Format = mod3(d.Format)
	view := modViews(v.ViewMode)

	restream := false
	c.mu.Lock()
	// a stream under way ends first: it reads the bus of before. BUS's Stream
	// view of the setup starts its own below, which ends this one itself.
	streaming := c.decMode == decModeStream
	c.decMode, c.ui.busStream = decModeView, false
	c.mu.Unlock()
	if u := v.UI; streaming && (!u.Set || !u.BusStream || u.Workspace != int(wsview.Bus) || !serialProto(d.Proto)) {
		c.leaveStream()
	}
	c.mu.Lock()
	c.viewMode = view
	c.mathMode = mod5(v.Display.MathMode)
	c.showMeas, c.persist = v.Display.ShowMeas, v.Display.Persist
	for ch, h := range v.Display.Hidden {
		c.chDisp[ch] = !h
	}
	for i, h := range v.Display.HiddenMore {
		if 2+i < c.nch {
			c.chDisp[2+i] = !h
		}
	}
	c.mathCh, c.xyCh = c.pairIn(v.Display.MathCh), c.pairIn(v.Display.XYCh)
	var inv []bool
	if ds := v.Display; ds.Set {
		c.applyDisplayLocked(ds)
		inv = append(append(inv, ds.Invert[:]...), ds.InvertMore[:]...)
	}
	inverter := c.inverts()
	c.decProto, c.decBaud, c.decDataBaud = d.Proto, d.Baud, 0
	if slices.Contains(decode.CANDataBauds(), d.DataBaud) {
		c.decDataBaud = d.DataBaud
	}
	c.decGen++
	c.decChA, c.decChB = d.ChA, d.ChB
	c.decCPOL, c.decCPHA, c.decLSB = d.CPOL, d.CPHA, d.LSB
	c.decParity, c.decInv, c.decBits = "", d.Inverted, clampInt(d.FrameBits, 0, 70)
	c.decLayer, c.decLayerAddr, c.decLayerDir = "", clampInt(d.LayerAddr-1, -1, 127), clampInt(d.LayerDir, 0, 2)
	if l, ok := analysis.LayerByID(d.Layer); ok && l.Bus == framecalc.ResultName(d.Proto) {
		c.decLayer = d.Layer
	}
	if d.Parity == parityEven || d.Parity == parityOdd || d.Parity == parityNone {
		c.decParity = d.Parity
	}
	c.decDelayNs, c.decDelayAuto, c.decFine = clampF(d.DelayNs, spiDelayMinNs, spiDelayMaxNs), d.DelayAuto, d.Fine
	c.auto = autoWatch{}
	c.decFormat = d.Format
	c.decTrig = mod3(d.StreamTrig)
	c.decValue = clampInt(d.StreamValue, 0, streamValueMax)
	if u := v.UI; u.Set {
		restream = c.applyUILocked(u)
	}
	if v.Sound.Set {
		snd := soundSettingsIn(v.Sound)
		c.snd.update(func(s *SoundSettings) { *s = snd })
	}
	if sc := v.Screen; sc.Set {
		c.skin, c.typeface = c.savedLook(sc)
		c.saverMin = oneOf(sc.SaverMin, saverMins, defSaverMin)
		c.offMin = oneOf(sc.OffMin, offMins, defOffMin)
	}
	c.mu.Unlock()
	if inv != nil && inverter != nil {
		for ch := range min(c.nch, len(inv)) {
			inverter.SetInverted(ch, inv[ch])
		}
	}
	c.pushShown()
	c.syncDecodeView(d.Proto != framecalc.ProtoOff)
	c.restoreSerial(v.Serial)
	if restream {
		c.syncStreamView()
	}
}

// syncDecodeView tells the engine whether the display decodes the frame, so
// it sends samples rather than peak-detect pairs while it does.
// TRLC-LINKS: REQ-DSO-018
func (c *Controller) syncDecodeView(on bool) {
	if e, ok := c.eng.(interface{ SetDecodeView(bool) }); ok {
		e.SetDecodeView(on)
	}
}

// finiteAll reports whether every value is a number (not NaN or infinite).
// TRLC-LINKS: REQ-DSO-136
func finiteAll(v ...float64) bool {
	for _, x := range v {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return false
		}
	}
	return true
}

// applyDisplayLocked restores the cursors and the zoom of a saved display
// (ApplySettingsView, under c.mu).
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-211
func (c *Controller) applyDisplayLocked(ds settings.Display) {
	c.curOn, c.curType = ds.CurMode == 1 || ds.CurMode == 2, max(0, min(ds.CurMode-1, 1))
	// the cursors' signal times and levels; with none saved the cursors go to
	// their power-on places
	if ds.CurAt && finiteAll(ds.CurT[0], ds.CurT[1], ds.CurV[0], ds.CurV[1]) {
		c.curT, c.curV, c.curVCh, c.curPend = ds.CurT, ds.CurV, clampInt(ds.CurVCh, 0, max(c.nch-1, 0)), nil
	} else {
		c.curPend, c.curVCh = &cursorHome, 0
	}
	c.curSel = ds.CurSel & 1
	c.zoom, c.zoomOff = 1, 0
	c.ui.zoomAside, c.ui.zoomAsideOff = 0, 0
	for _, z := range []int{2, 5, 10, 20, 50} {
		if ds.Zoom == z {
			c.zoom, c.zoomOff = z, clampF(ds.ZoomOff, -0.5, 0.5) // the pan's own range (setZoomOff)
		}
	}
}

// applyUILocked restores a saved workspace UI (ApplySettingsView, under
// c.mu). It reports a Stream view to start again.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-211, REQ-DSO-222
func (c *Controller) applyUILocked(u settings.UI) (restream bool) {
	ws := wsview.WS(clampInt(u.Workspace, 0, wsview.Count-1))
	for i := range c.ui.views {
		c.ui.views[i] = modViews(u.Views[i])
	}
	c.ui.ws, c.ui.measAll = ws, u.MeasAll
	// BUS shows one view; the Stream view starts its stream again once the bus
	// is known (syncStreamView below, or detection's end)
	c.ui.busStream = u.BusStream
	c.ui.busEye = u.BusEye && !c.ui.busStream
	c.ui.busVisual = u.BusVisual && !c.ui.busStream && !c.ui.busEye
	restream = c.ui.busStream
	c.viewMode = c.ui.views[ws]
	if c.apiDepth == 0 { // a remote's recall leaves the LCD's menus as they are
		c.closeSheetLocked()
		c.closePickLocked()
	}
	c.meas = nil
	for _, m := range u.Meas {
		if m <= 0 {
			continue
		}
		ch, p := (m-1)/32, (m-1)%32
		if ch < c.nch && p < len(measParams) {
			c.meas = append(c.meas, measItem{ch: ch, param: p})
		}
	}
	c.fftSrc = c.chOf(u.FFTSource)
	c.fftWin = framecalc.Hann
	if u.FFTWindow > 0 && u.FFTWindow < int(framecalc.NumWindows) {
		c.fftWin = framecalc.Window(u.FFTWindow)
	}
	c.fftLog = u.FFTLog
	c.peakN = defPeaks
	if u.Peaks >= 1 && u.Peaks <= maxPeaks {
		c.peakN = u.Peaks
	}
	c.stackN = 64
	for _, n := range stackDepths {
		if n == u.MasterDepth {
			c.stackN = n
		}
	}
	c.remoteNotices = u.RemoteNotices
	for _, n := range []int{16, 32, 64, 128} { // the rows' own values; any other leaves the row
		if u.MaskFrames == n {
			c.maskN = n
		}
	}
	if u.MaskTol > 0 {
		c.maskTol = clampInt(u.MaskTol-1, 0, len(maskTols)-1)
	}
	if u.SrCh > 0 {
		c.srCh = c.chOf(u.SrCh - 1)
	}
	for _, k := range []int{8, 16, 32, 64} {
		if u.SrGrid == k {
			c.srK = k
		}
	}
	if u.SrStop > 0 {
		c.srStopMode = clampInt(u.SrStop-1, 0, srStopFPGAMatch)
		lo, hi := srTargetLimits(c.srStopMode)
		c.srStopVal = []float64{4, 500, 60, 20, 20}[c.srStopMode]
		if u.SrTarget >= lo && u.SrTarget <= hi {
			c.srStopVal = u.SrTarget
		}
	}
	return restream
}

// pairOut is a channel pair as the settings file keeps it: each channel
// plus one, zero for C1 and C2.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-089
func pairOut(p [2]int) [2]int {
	if p == [2]int{0, 1} {
		return [2]int{}
	}
	return [2]int{p[0] + 1, p[1] + 1}
}

// pairIn is a saved channel pair: C1 and C2 for zero, or for a pair this
// scope cannot take (a channel it lacks, or one channel twice).
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-072
func (c *Controller) pairIn(p [2]int) [2]int {
	a, b := p[0]-1, p[1]-1
	if p == [2]int{} || a < 0 || b < 0 || a >= c.nch || b >= c.nch || a == b {
		return [2]int{0, 1}
	}
	return [2]int{a, b}
}
