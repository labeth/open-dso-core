// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/analysis"
	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/streamwire"
	"github.com/labeth/open-dso-core/uimodel"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// Display is uimodel.Display.
type Display = uimodel.Display

// Snapshot returns the display state and the UI view, read together.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func (c *Controller) Snapshot() (Display, wsview.View) {
	s := c.snapLent()
	defer s.release()
	return c.displayAndView(s)
}

// view builds the UI snapshot from one state read: laid out for the F-keys;
// under the touch layout, which has a view of its own (HD.View), its shell.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func (c *Controller) view(s *sv) wsview.View {
	if h := c.hd.Load(); h != nil {
		return h.shell(s)
	}
	return c.keysView(s, true)
}

// statusView is view for the remote's snapshot, which reads the notice, the
// F-keys and the pane's tool line: an open sheet's rows, which the remote
// has from /api/sheets, are not built.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func (c *Controller) statusView(s *sv) wsview.View {
	v := c.keysView(s, false)
	if c.hd.Load() != nil { // there are no F-keys to choose with
		v.Keys = nil
	}
	return v
}

// keysView is the view laid out for the F-keys: the rail, the F-key column
// of an open menu, the full-screen sheet (without it, sheet false leaves
// View.Sheet nil).
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func (c *Controller) keysView(s *sv, sheet bool) wsview.View {
	u := &s.ui
	if u.ws != wsview.Bus || !u.busEye {
		c.endEyeRaw() // the eye left: nothing waits for its raw record
	}
	if u.ws != wsview.Bus {
		c.endBusRaw() // BUS left: its decode wants no sampled records
	}
	v := wsview.View{WS: u.ws, Single: c.singleCaptured(s), TrigCh: s.chOf(s.st.TrigSource), TrigFreq: c.trigFreqText(s), Stale: c.readingsStale(s)}
	inSound := u.ws == wsview.Spectrum && s.viewMode == viewSound
	c.snd.setLCD(!u.open && inSound, inSound)
	c.noticeView(s, &v)
	if cf := c.confirmView(s); cf != nil { // a review before a write covers everything
		v.Layout = wsview.Layout{Sheet: true, HideTraces: true, Skin: s.skin, Typeface: s.typeface}
		v.Confirm = cf
		return v
	}
	if u.open {
		v.Layout = wsview.Layout{Sheet: true, HideTraces: true, Skin: s.skin, Typeface: s.typeface}
		if sheet {
			v.Sheet = c.sheetView(s)
		}
		title, keys := c.sheetKeys(s)
		flash := -1
		if u.sub == subNone { // the flash belongs to the row's own keys
			flash = flashIndex(s, curRow(u).id)
		}
		v.Keys = keyColumn(title, 30, keys, flash)
		return v
	}
	v.Layout = wsview.Layout{Focus: u.focus, Skin: s.skin, Typeface: s.typeface}
	listing := u.listing(s.now)
	if listing {
		v.Keys = keyColumn(wsview.Names[u.ws]+" VIEW", 12, c.viewKeys(s), -1)
	}
	if !u.wpick && !listing && s.now.Before(u.noteUntil) {
		v.RailNote = &wsview.Note{WS: u.noteWS, Head: u.noteHead, Text: u.noteText}
	}
	switch u.ws {
	case wsview.Scope:
		v.Scope = c.scopePane(s)
	case wsview.Bus:
		switch {
		case u.wpick:
			v.Picker = pickerView(s)
			v.Keys = keyColumn("PICK BYTES", 12, c.pickKeys(s), flashIndex(s, "wpick"))
			v.Bus = c.busPane(s) // the strip marks still show
		case u.busEye:
			v.Layout.HideTraces = true
			v.Eye = c.eyePane(s)
		case u.busStream:
			v.Bus = c.streamPane(s)
		case u.busVisual: // no packet list above it: the picture takes the screen
			v.Layout.HideTraces = true
			v.Visual = visualPane(s)
		default:
			v.Bus = c.busPane(s)
		}
	case wsview.Spectrum:
		if s.viewMode == viewSound {
			v.Sound = c.soundPane(s)
			break
		}
		v.Spec = c.specPane(s)
	case wsview.Measure:
		v.Meas = c.measPane(s)
	case wsview.Compare:
		v.Cmp = c.cmpPane(s)
	}
	return v
}

// singleCaptured: the record on screen is the one an armed Single took. An
// armed Single stopped by hand captured nothing: the record is older.
// TRLC-LINKS: REQ-DSO-315
func (c *Controller) singleCaptured(s *sv) bool {
	c.amu.Lock()
	defer c.amu.Unlock()
	a := &c.ana
	switch {
	case s.st.Running && s.st.Single:
		if !a.shotArmed {
			a.shotArmed, a.shotFrom = true, a.key
		}
		return false
	case s.st.Running:
		a.shotArmed = false
		return false
	}
	return a.shotArmed && a.key != a.shotFrom
}

// flashIndex is the F-key flashing on row id (-1 none).
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func flashIndex(s *sv, id string) int {
	if s.ui.flashRow == id && s.now.Before(s.ui.flashUntil) {
		return s.ui.flashI
	}
	return -1
}

// keyColumn lays F-key choices out for the LCD's text column.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func keyColumn(title string, top int, keys []fkey, flash int) *wsview.Keys {
	k := &wsview.Keys{Title: title, Top: top}
	for i := 0; i < len(keys) && i < 5; i++ {
		k.Items[i] = wsview.Key{Label: keys[i].label, Value: keys[i].value, Sel: keys[i].sel || i == flash, Dim: keys[i].dim}
	}
	return k
}

// ---- the sheet ----

// sheetView builds the open sheet.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) sheetView(s *sv) *wsview.Sheet {
	u := &s.ui
	t := sheetTabs[u.tab]
	sh := &wsview.Sheet{WSName: wsview.Names[u.ws], ThumbView: s.viewMode, FFTCh: s.fftSrc}
	order, own := tabOrder(u.ws, s.nch)
	sh.Tabs = make([]wsview.Tab, 0, len(order))
	for i, ti := range order {
		sh.Tabs = append(sh.Tabs, wsview.Tab{Name: sheetTabs[ti].name, Own: i < own, Active: ti == u.tab})
	}
	rows := tabRows(u.tab, s.shape())
	focus := clampInt(u.rowAt[u.tab], 0, len(rows)-1)
	c.amu.Lock()
	live, g := c.ana.now(s), c.ana.g
	c.amu.Unlock()
	nrows := len(rows)
	for _, r := range rows {
		if r.hdr != "" {
			nrows++
		}
	}
	sh.Rows = make([]wsview.Row, 0, nrows)
	for i, r := range rows {
		if i != focus && r.hidden(s) {
			continue
		}
		if r.hdr != "" {
			sh.Rows = append(sh.Rows, wsview.Row{Kind: wsview.Header, Header: r.hdr})
		}
		sh.Rows = append(sh.Rows, c.rowView(s, r, i == focus, i == focus && u.edit, &live))
		if r.id == "acq.depth" { // the rate beside the depth, and what the scope lacks
			sh.Rows = append(sh.Rows, acqInfoRows(s, g)...)
		}
	}
	sh.Status = tabStatus(c, s, t)
	cur := curRow(u)
	if t.id == "sys" {
		sh.Guide = guidePage(s)
	}
	sh.Side = c.sideView(s, cur)
	if u.sub == subPick {
		sh.Sub = &wsview.Sub{
			Title: fmt.Sprintf("PICK FROM SCREEN  (%d bytes decoded)", len(u.pick.toks)), Toks: u.pick.toks, Cur: u.pick.start, Count: u.pick.endOf(u.pick.count()) - u.pick.start,
			Lines: sheetPickLines(matchText(s)),
		}
	}
	sh.Hint = sheetHint(s, t)
	return sh
}

// rowView is one row as drawn.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) rowView(s *sv, r *row, focus, edit bool, live *liveVals) wsview.Row {
	rel := r.relevant(s)
	rv := wsview.Row{Kind: r.kind, Label: r.label, Rel: rel, Focus: focus, Edit: edit}
	switch r.kind {
	case wsview.Enum:
		cur := r.get(s)
		opts := r.options(s)
		rv.Opts = make([]wsview.Opt, 0, len(opts))
		for _, o := range opts {
			sel := o.v == cur
			rv.Opts = append(rv.Opts, wsview.Opt{Text: o.t, Sel: sel, Quiet: sel && (o.t == "Off" || !rel)})
		}
		if r.meas > 0 {
			for ch := range s.nch {
				if s.chDisp[ch] && live.has(ch, r.meas-1) {
					rv.Meas[ch] = live.text(s, fmtMeas, ch, r.meas-1)
				} else if s.chDisp[ch] {
					rv.Meas[ch] = "---"
				}
			}
		}
	case wsview.Number:
		rv.Value, rv.Gauge = r.valueText(s), r.gauge(s)
		if edit && s.ui.digits.on {
			t, i := digitsNow(s, r).text(s, r)
			rv.Value, rv.Digit = t, i+1
		}
	case wsview.Action, wsview.Slot:
		fl := flashIndex(s, r.id)
		for i, a := range r.acts(s) {
			t := a.t
			if c.undoOn(a.undo) {
				t, a.dim = labelUndo, false
			}
			rv.Acts = append(rv.Acts, wsview.Act{Text: t, Dim: a.dim || !rel, Flash: i == fl})
		}
		if r.status != nil {
			rv.Status = r.status(s)
		}
		if r.kind == wsview.Slot {
			rv.Used = s.slotUsed[r.slot]
			rv.Value = r.status(s)
			// a short row: the summary is whole in the row's help
			rv.Label, rv.Value = fmt.Sprintf("Setup %02d", r.slot), upperFirst(rv.Value)
			if parts := strings.Split(rv.Value, "  "); rv.Used && len(parts) > 1 {
				rv.Value = strings.Join(parts[:2], " · ")
			}
		}
	case wsview.Bytes:
		rv.Value = matchText(s)
		rv.Armed = s.st.SerialMode != 0
	case wsview.Header: // a header has no value
	}
	return rv
}

// pickSide explains the sheet's byte picker.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-214
func pickSide() wsview.Side {
	sd := wsview.Side{Title: "PICK FROM SCREEN"}
	for _, t := range []string{
		"Bytes decoded on screen,", "starting at the first", "complete message.", "",
		"Turn Adjust or Position:", "the first byte to match.", "",
		"F3 more bytes, F2 fewer.", "F5 or push Adjust: trigger", "on them. F1 or Menu: cancel.",
	} {
		sd.Lines = append(sd.Lines, wsview.Span{Text: t, Col: wsview.Text})
	}
	return sd
}

// sideView explains the highlighted row (or the sub-mode).
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) sideView(s *sv, r *row) wsview.Side {
	u := &s.ui
	const nc = sideCols
	dim := func(t string) wsview.Span { return wsview.Span{Text: t, Col: wsview.Dim} }
	text := func(t string) wsview.Span { return wsview.Span{Text: t, Col: wsview.Text} }
	switch u.sub {
	case subMatch:
		return wsview.Side{Title: "MATCH EDITOR", Lines: []wsview.Span{
			text("Turn Adjust: the key."), text("Position < >: the cursor."),
			text(""), text("F3 or push Adjust: type it;"), text("F2 changes the key set."), text(""),
			text("?? = any byte, A? = nibble,"), text("ERR = a framing error."), text(""), text("F5: trigger on them."), text("F1 or Menu: cancel."),
		}}
	case subPick:
		return pickSide()
	}
	rel := r.relevant(s)
	sd := wsview.Side{Label: r.label, Value: r.longText(s)}
	if r.kind == wsview.Slot {
		sd.Label = fmt.Sprintf("Setup %02d", r.slot)
		sd.Value = strings.NewReplacer("1^ ", "1 rising ", "1v ", "1 falling ", "2^ ", "2 rising ", "2v ", "2 falling ").Replace(sd.Value)
	}
	if u.edit && u.digits.on {
		t, i := digitsNow(s, r).text(s, r)
		sd.Value, sd.Digit = t, i+1
	}
	sd.Lines = make([]wsview.Span, 0, 16)
	if len(sd.Value) > 15 {
		for _, l := range wrapText(sd.Value, nc) {
			sd.Lines = append(sd.Lines, text(l))
		}
		sd.Value = ""
	}
	if !rel && r.why != "" {
		for _, l := range wrapText("Not in use: needs "+r.why, nc) {
			sd.Lines = append(sd.Lines, wsview.Span{Text: l, Col: wsview.Warn})
		}
	}
	if r.id == "acq.depth" {
		if why := s.absentWhy(featDeep); why != "" {
			for _, l := range wrapText("Deep SRAM is unavailable: "+why+".", nc) {
				sd.Lines = append(sd.Lines, wsview.Span{Text: l, Col: wsview.Warn})
			}
		}
	}
	for _, l := range wrapText(r.help, nc) {
		sd.Lines = append(sd.Lines, dim(l))
	}
	if r.kind == wsview.Number {
		for _, l := range wrapText("Range "+r.rangeText(s), nc) {
			sd.Lines = append(sd.Lines, dim(l))
		}
	}
	if r.knob != "" {
		for _, l := range wrapText(r.knob, nc) {
			sd.Lines = append(sd.Lines, text(l))
		}
	}
	return sd
}

// sheetHint is the sheet's bottom line: tab, row, pick, and the key that
// really closes it.
// TRLC-LINKS: REQ-DSO-212
func sheetHint(s *sv, t *tab) wsview.Span {
	u := &s.ui
	back := join("Menu On/Off: back to ", wsview.Names[u.ws])
	switch {
	case u.sub != subNone:
		return wsview.Span{Text: "Menu On/Off: close and discard   S/DIV: other tab (discard)", Col: wsview.Dim}
	case u.edit && u.digits.on:
		r := curRow(u)
		return wsview.Span{Text: join("EDIT: turn Adjust to change by ", digitText(s, r, digitsNow(s, r).at), ", push it for the next digit   F5: done   F1: cancel"), Col: wsview.Amber}
	case u.edit:
		return wsview.Span{Text: join("EDIT: turn Adjust to change, push it when done   F1: cancel   ", back), Col: wsview.Amber}
	}
	closer := t.key
	if t.id == "cmp" || t.id == "sys" {
		closer = keyNames[u.via]
	}
	h := join("S/DIV: tab   Adjust: row   F1-F5: pick   ", closer, choose(closer != "", " or ", ""), back,
		choose(t.id != "sys", "   Help: guide", ""))
	return wsview.Span{Text: h, Col: wsview.Dim}
}

// noiseTriggerWarn is the share of edge triggers dropped as noise from which
// the TRIG tab warns.
const noiseTriggerWarn = 0.25

// noticeView gives v the notice over the plot, the most urgent there is.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-231, REQ-DSO-304
func (c *Controller) noticeView(s *sv, v *wsview.View) {
	u := &s.ui
	switch {
	case s.st.CaptureFault: // before all else: what is shown is not live
		v.Notice = s.st.Notice
	case u.busy != "":
		v.Notice = u.busy
		v.Progress, v.HasProgress = u.busyDone, u.busyDone >= 0
	case s.now.Before(u.noticeUnt):
		v.Notice = u.notice
	case s.st.Notice != "":
		v.Notice = s.st.Notice
	case s.st.ADCFault != "": // stays while converters do not convert
		v.Notice = s.st.ADCFault
	default:
		// the LCD's captures wait while a page streams SOUND
		if v.Notice = c.snd.remoteNotice(c.wallNow(s)); v.Notice == "" {
			v.Notice = c.levelNotice(s)
		}
	}
}

// levelNotice is why NORMAL shows nothing new though a signal may be there: the
// board fires, on its converters' spread, at a level the signal only touches
// and every capture is dropped, or the level is off the screen. "": neither,
// or captures come.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-211
func (c *Controller) levelNotice(s *sv) string {
	if !s.st.Running || !s.st.Norm || s.st.ZoneMode != 0 || trigTypeIndex(&s.st) != 0 {
		return ""
	}
	if s.st.TrigRejected { // a good one may come in between: the level is no better for it
		return "Trigger level at the signal's edge: move it into the signal"
	}
	if !c.readingsStale(s) {
		return ""
	}
	src := s.chOf(s.st.TrigSource)
	hud := render.HUD{NumChans: s.nch}
	hud.Ch[src] = c.hudChannel(s, src)
	if c.fillHUDLevel(&hud, &s.st); math.Abs(hud.TrigLvlDiv) > 128/s.cpdOf(src) {
		return "Trigger level " + qty(hud.TrigLvlV, "V", 3) + " is off the screen"
	}
	return ""
}

// cursorDelta is the cursors' readout under the CURS tab: dt and 1/dt for
// time cursors, each shown channel's dV for volts cursors.
// TRLC-LINKS: REQ-DSO-212
func cursorDelta(s *sv) string {
	if s.curType == 0 {
		ta, tb := cursorTimes(s)
		dt := tb - ta
		line := "dt " + si(math.Abs(dt), "s")
		if dt != 0 {
			line += "  1/dt " + si(1/math.Abs(dt), "Hz")
		}
		return line
	}
	var parts []string
	for ch := range s.nch {
		if s.chDisp[ch] {
			va, vb := cursorVolts(s, ch)
			parts = append(parts, fmt.Sprintf("dV%d %s", ch+1, si(math.Abs(vb-va), "V")))
		}
	}
	return strings.Join(parts, "  ")
}

// tabStatus is the live status under a tab's rows.
// TRLC-LINKS: REQ-DSO-212
func tabStatus(c *Controller, s *sv, t *tab) []wsview.Span {
	dim := func(x string) wsview.Span { return wsview.Span{Text: x, Col: wsview.Dim} }
	var out []wsview.Span
	switch t.id {
	case tabIDTrig:
		var st string
		switch {
		case !s.st.Running:
			st = "Stop"
		case s.st.Single:
			st = "Armed (single)"
		case s.st.Norm:
			st = "Normal (waits for a trigger)"
		default:
			st = labelAuto
		}
		out = append(out, dim("Status: "+st))
		if s.st.SerialMode != 0 {
			out = append(out, dim("Serial trigger on "+matchText(s)+"; the bus is the BUS tab's"))
		}
		// Pulse, slope, video and zones are decided in the FPGA: until it
		// can (its image loading, the levels being learned) nothing
		// triggers, and this says why.
		hw := func(what, backend string) {
			if what == "" {
				return // an edge trigger, or a serial one: their own lines
			}
			if why, ok := strings.CutPrefix(backend, "none: "); ok {
				out = append(out, wsview.Span{Text: what + ": no hardware trigger yet - " + why, Col: wsview.Warn})
			} else if strings.HasPrefix(backend, "hardware") {
				out = append(out, dim(what+" decided in the FPGA"))
			}
		}
		hw(map[int]string{1: "Pulse width", 2: "Slope", 3: "Video line"}[trigTypeIndex(&s.st)], s.st.TriggerBackend)
		hw("Zones", s.st.ZoneBackend)
		// Edge triggers with no edge at the level, dropped: the FPGA fires
		// on the converters' noise at a small signal's rail
		if trigTypeIndex(&s.st) == 0 && s.st.NoiseTriggers > noiseTriggerWarn {
			out = append(out, wsview.Span{Text: fmt.Sprintf("%.0f%% of triggers dropped as noise: raise the gain or move the level", 100*s.st.NoiseTriggers), Col: wsview.Warn})
		}
	case "sys":
		// The firmware's name and version, read on the scope itself.
		out = append(out, dim(s.hw.Product()))
	case "curs":
		if s.curOn {
			out = append(out, wsview.Span{Text: cursorDelta(s), Col: wsview.Amber})
		} else {
			out = append(out, dim("Cursors off: pick Time or Volts above"))
		}
	case "bus":
		c.amu.Lock()
		res, ok := c.ana.res, c.ana.resOK
		rows, live, _ := busShown(s, &c.ana)
		waits := busWaits(s, &c.ana)
		deep := c.ana.g.winCols > 0 && float64(c.ana.g.valid) > 1.5*float64(c.ana.g.winCols)
		c.amu.Unlock()
		switch {
		case s.decProto == framecalc.ProtoOff:
			out = append(out, dim("Decode off. Pick a protocol here, or Auto-detect to find the bus."))
		case waits:
			out = append(out, dim(join(busName(s.decProto, s.decBaud, s.decChA, s.decChB, s.decCPOL, s.decCPHA), ": ", busAcquiring)))
		case ok:
			count, text := listedPackets(res, rows, live, deep)
			out = append(out, dim(join(busName(s.decProto, s.decBaud, s.decChA, s.decChB, s.decCPOL, s.decCPHA), ": ", count)))
			if text != "" {
				out = append(out, wsview.Span{Text: cut("Screen: "+text, 76), Col: wsview.Text})
			}
		case res.Error != "":
			out = append(out, wsview.Span{Text: cut(res.Error, 76), Col: wsview.Stop})
		}
	case "acq":
		if s.st.AcqMode == engine.AcqAverage {
			out = append(out, dim(fmt.Sprintf("Averaging %d captures", s.st.AvgCount)))
		}
		if s.srActive || s.srStatus != "" {
			out = append(out, wsview.Span{Text: cut("Super-res: "+s.srStatus, 76), Col: wsview.SR})
		}
	case "cmp":
		if s.st.MaskMode != 0 {
			col := wsview.Dim
			if s.st.MaskFail > 0 {
				col = wsview.Stop
			}
			out = append(out, wsview.Span{Text: fmt.Sprintf("Mask: pass %d  fail %d", s.st.MaskPass, s.st.MaskFail), Col: col})
		}
		if s.maskMsg != "" {
			out = append(out, dim(s.maskMsg))
		}
		out = append(out, dim("COMPARE (F5) shows each reference against the live trace."))
	case tabIDMeas:
		if s.showMeas {
			out = append(out, dim(fmt.Sprintf("%d of at most %d readouts, on SCOPE's Y-T picture", len(s.meas), maxMeasItems)))
		} else {
			out = append(out, dim("Readouts hidden (Readouts = On shows them)"))
		}
		out = append(out, dim("MEASURE (F4) keeps statistics of the chosen items."))
	case tabIDTime:
		w := 10 * s.st.TdivS
		line := "Screen " + si(w, "s") + " wide"
		if s.zoom > 1 {
			line = fmt.Sprintf("Screen %s wide (zoom %dx of %s)", si(w/float64(s.zoom), "s"), s.zoom, si(w, "s"))
		}
		c.amu.Lock()
		g := c.ana.g
		c.amu.Unlock()
		switch {
		case g.peak && g.storedS > 0 && g.storedS < g.sampleS:
			// a peak-detect readout: the record's interval, not the span
			// of a min/max point (500ns for 2ns sampling)
			line += "   sampled every " + si(g.storedS, "s") + ", shown peak-detected"
		case g.sampleS > 0:
			line += "   sample interval " + si(g.sampleS, "s")
		}
		out = append(out, dim(line))
	case "view":
		out = append(out, dim("Y-T: volts over time      X-Y: CH1 across, CH2 up"), dim("FFT: spectrum of the shown channels"),
			dim("Bode: frequency response sweep (gain and phase)"), dim("Waterfall: FFT of the source over time, newest at the top"),
			dim("SPECTRUM (F3) shows the analysis views with a peak table."))
	}
	return out
}

// sheetPickLines are the byte picker's lines in the BUS tab's sheet, now the
// match as it stands.
// TRLC-LINKS: REQ-DSO-214
func sheetPickLines(now string) []wsview.Span {
	return []wsview.Span{
		{Text: "| = idle gap (message start).  Underlined: the next bytes.", Col: wsview.Dim},
		{Text: "Turn Adjust/Position: first byte.  F3 more, F2 fewer.", Col: wsview.Dim},
		{Text: "F5 or push Adjust: trigger on them (type Serial).", Col: wsview.Dim},
		{Text: "F1: cancel.   Now: " + now, Col: wsview.Text},
	}
}

// sideCols is the characters a side-panel line holds.
const sideCols = 31

// pickLines are the byte picker's lines in the BUS workspace.
// TRLC-LINKS: REQ-DSO-214
func pickLines() []wsview.Span {
	return []wsview.Span{
		{Text: "| = idle gap (a message starts).  Underlined: the next bytes.", Col: wsview.Dim},
		{Text: "Turn Adjust or Position: the first byte.  F3 more bytes, F2 fewer.  F5 or push Adjust: trigger on them.", Col: wsview.Text},
		{Text: "F1 or Menu On/Off: cancel, the trigger as it was.", Col: wsview.Dim},
	}
}

// pickerView is the BUS workspace picker.
// TRLC-LINKS: REQ-DSO-214
func pickerView(s *sv) *wsview.Picker {
	p := s.ui.pick
	return &wsview.Picker{
		Caption: fmt.Sprintf("to trigger on  (%d decoded on screen)", len(p.toks)), Toks: p.toks, Cur: p.start, Count: p.endOf(p.count()) - p.start,
		Lines: pickLines(),
		Now:   "Now: " + matchText(s) + choose(s.st.SerialMode != 0, "  (serial trigger on)", ""),
	}
}

// ---- the panes ----

// scopePane is SCOPE's tool line, with what Adjust turns.
// TRLC-LINKS: REQ-DSO-213
func (c *Controller) scopePane(s *sv) *wsview.ScopePane {
	p := &wsview.ScopePane{}
	p.Title = wsview.Names[wsview.Scope]
	p.Again = join("F1 again: ", viewName(choose(s.viewMode == viewYT, viewXY, viewYT)))
	head := []wsview.Seg{{Key: ctlAdjust, Job: jobNone}}
	r := adjTarget(s)
	if r != nil {
		v := r.valueText(s)
		p.Hot = s.now.Sub(s.ui.adjT) < 1500*time.Millisecond
		head[0].Job = join(r.label, " ", v)
	}
	switch {
	case s.curOn:
		head = adjustSegs(s)
	case r != nil:
		head = append(head, wsview.Seg{Key: ctlPush, Job: "let go"})
	default:
		if l := lastValue(s); l != nil {
			head = append(head, wsview.Seg{Key: ctlPush, Job: join("take ", l.label)})
		}
	}
	p.Tool = toolLine(s, head...)
	return p
}

// busPane builds the BUS packet list.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) busPane(s *sv) *wsview.BusPane {
	u := &s.ui
	p := &wsview.BusPane{}
	p.Title = "BUS"
	p.Again = againText(s, wsview.Bus, "Eye diagram")
	zoomJob := choose(s.zoom > 1, "zoom off", "on packet")
	c.amu.Lock()
	a := &c.ana
	dec := busDecoding(s)
	res := a.res
	// No copies: the list's rows and a frame's packets are replaced whole,
	// never changed in place, so these stay as they are after the unlock.
	rows, live, partial := busShown(s, a)
	waits := busWaits(s, a)
	sel := busSelected(a, rows, partial)
	liveSel := -1
	if !waits {
		liveSel = selectedLive(a, partial, sel)
	}
	toks := matchTokens(s)
	hits := a.matchHits(rows, toks)
	marks, marksGen := a.packetMarks(live, liveSel, toks)
	g, reads, clip, part := a.g, a.busReads, a.busClip, a.coversShort()
	c.amu.Unlock()
	if !dec {
		busOffPane(s, p)
		return p
	}
	p.Right = busMatchText(s, toks, hits)
	name := busName(s.decProto, s.decBaud, s.decChA, s.decChB, s.decCPOL, s.decCPHA)
	name = join(name, choose(s.decAuto, " (Auto)", ""))
	if l, ok := analysis.LayerByID(s.decLayer); ok && s.decLayer != "" {
		name = join(name, " / ", l.Name)
	}
	switch {
	case waits:
		p.Caption, p.CapCol = join(name, "  -  ", busAcquiring), wsview.Text
	case !res.OK:
		p.Caption, p.CapCol, p.Error = res.Error, wsview.Stop, res.Error
		p.Hint = decodeRateHint(s.tdivs, res.Error, s.st.TdivS, s.st.SerialMode != 0, s.st.SerialMatches)
	default:
		p.Caption, p.CapCol = join(name, "  -  ", packetCount(rows)), wsview.Text
	}
	if u.busDetecting { // Auto again, on the bus decoded meanwhile
		p.Caption, p.CapCol = "AUTO: detecting the bus on CH1 and CH2...", wsview.Amber
	}
	// The trigger is the FPGA's matcher (ADR-SERIAL-HARDWARE-TRIGGER): while
	// none can take the request nothing triggers, and the caption says why.
	if why, ok := strings.CutPrefix(s.st.SerialBackend, "none: "); ok && s.st.SerialMode != 0 {
		p.Caption, p.CapCol = "No hardware trigger yet: "+why, wsview.Warn
	}
	if len(rows) == 0 {
		p.Empty = busEmpty(res, waits)
	}
	// the lines: 16 bytes each, at most 3 per packet; with a layer, its note
	// on one line a packet and the selected packet's bytes on at most two
	layered := s.decLayer != ""
	if l, ok := analysis.LayerByID(s.decLayer); ok && layered {
		p.Layer = l.Name
	}
	// A row's lines, built only for the rows on screen: a deep record holds
	// thousands of packets.
	rowLines := func(i int, dst []busListLine) []busListLine {
		q := &rows[i]
		n := len(q.Bytes)
		k := min(3, max(1, (n+15)/16))
		if layered {
			dst = append(dst, busListLine{pi: i, note: true})
			if i != sel || n == 0 {
				return dst
			}
			k = min(2, k)
		}
		for part := range k {
			more := part == k-1 && n > k*16
			to := min(n, part*16+16)
			if more {
				to = part*16 + 15
			}
			dst = append(dst, busListLine{pi: i, from: part * 16, to: to, more: more})
		}
		return dst
	}
	// rowCount is len(rowLines(i)), counted.
	rowCount := func(i int) int {
		n := len(rows[i].Bytes)
		k := min(3, max(1, (n+15)/16))
		if layered {
			if i != sel || n == 0 {
				return 1
			}
			return 1 + min(2, k)
		}
		return k
	}
	nLines, selLine := 0, -1
	for i := range rows {
		if i == sel {
			selLine = nLines
		}
		nLines += rowCount(i)
	}
	if selLine < 0 {
		selLine = nLines
	}
	top := clampInt(selLine-2, 0, max(0, nLines-8))
	// The rows from the one holding line top.
	var lineBuf [8 + 4]busListLine // the rows' lines, one packet's past the eighth
	lines := lineBuf[:0]
	first, at := 0, 0
	for first < len(rows) {
		k := rowCount(first)
		if at+k > top {
			break
		}
		at += k
		first++
	}
	for i := first; i < len(rows) && len(lines) < top-at+8; i++ {
		lines = rowLines(i, lines)
	}
	lines = lines[min(len(lines), top-at):]
	lines = lines[:min(len(lines), 8)]
	var mem busLineMem
	if len(lines) > 0 {
		n := 0
		for _, ln := range lines {
			n += ln.to - ln.from
		}
		p.Lines = make([]wsview.BusLine, 0, len(lines))
		mem = busLineMem{hex: make([]string, 0, n), bad: make([]bool, 0, n)}
	}
	for r := range lines {
		bl := busLineOf(&mem, lines[r], rows[lines[r].pi], sel, layered, toks, res.Proto)
		if bl.Num > 0 {
			bl.Start = packetStart(rowStart(rows, live, lines[r].pi, partial), g)
			if clip != "" && bl.Doubt == "" {
				bl.Doubt = measure.WhyClipped
			}
		}
		p.Lines = append(p.Lines, bl)
	}
	start := ""
	if len(rows) > 0 && sel >= 0 {
		start = packetStart(rowStart(rows, live, sel, partial), g)
	}
	c.busWords(s, p, busSaid{rows: rows, sel: sel, partial: partial, proto: res.Proto, start: start, reads: reads, clip: clip, part: part})
	p.Up, p.Dn = top > 0, top+8 < nLines
	// the strip: the selected packet boxed (found by its message), matches ticked
	p.Marks, p.MarksGen = marks, marksGen
	p.SelNum = sel + 1
	p.Tool = append(toolLine(s, wsview.Seg{Key: ctlAdjust, Job: choose(u.adj2, "next match", "packet")}, wsview.Seg{Key: ctlPush, Job: "pick bytes"}), wsview.Seg{Key: labelZoom, Job: zoomJob})
	return p
}

// busEmpty is why the packet list is empty: the plot waits for a capture, the
// record holds only the middle of a packet (decode.CutEdges), or there is
// none.
// TRLC-LINKS: REQ-DSO-214
func busEmpty(res decode.Result, waits bool) string {
	switch {
	case waits:
		return busAcquiring
	case res.OK && len(res.Spans) > 0:
		return "Packet cut at the edges: slower time/div"
	}
	return "No packets on screen"
}

// busMatchText is the match bytes and how many of the listed packets hold them.
// TRLC-LINKS: REQ-DSO-214
func busMatchText(s *sv, toks []string, hits int) string {
	switch {
	case len(toks) == 0:
		return "Match bytes: none yet"
	case s.st.SerialMode != 0:
		return join("TRIG ON ", matchWords(toks), ": ", itoa(hits), " ", plural(hits, "packet"))
	}
	return join("match ", matchWords(toks), ": ", itoa(hits), " ", plural(hits, "packet"))
}

// listedPackets counts the packets the list shows and gives their text, as
// the decoder formats them in the capture on screen: the sheet and the list
// say the same. The bytes and the text are the whole packets', or the cut ones'
// where there are no others: a record that begins inside a byte decodes the rest of it as
// a byte of its own ("E0" before "48 69 20..."), which is none of the bus's.
// deep: the record is longer than the screen.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-214
func listedPackets(res decode.Result, rows, live []Packet, deep bool) (count, text string) {
	ps, whole := analysis.Listed(rows)
	var words []string
	n, bytes := len(ps), 0
	texts := map[string][]string{} // a message's words where the capture holds it
	for i := range live {
		p := &live[i]
		k := string(p.Bytes)
		if texts[k] != nil {
			continue
		}
		for _, sp := range res.Spans {
			if sp.I0 >= p.I0 && sp.I1 <= p.I1 && sp.Text != "" {
				texts[k] = append(texts[k], sp.Text)
			}
		}
	}
	for i := range ps {
		p := &ps[i]
		bytes += len(p.Bytes)
		if w := texts[string(p.Bytes)]; w != nil {
			words = append(words, w...)
			continue
		}
		for _, v := range p.Bytes {
			words = append(words, hex2(v))
		}
	}
	if whole && n < len(rows) {
		return join(packetCount(rows), ", ", itoa(bytes), " ", plural(bytes, "byte"), " in the whole ", choose(n == 1, "one", "ones")), strings.Join(words, " ")
	}
	return join(itoa(n), " ", plural(n, "packet"), choose(whole || n == 0, "", " cut by the record's edges"), ", ", itoa(bytes), " ", plural(bytes, "byte"), choose(deep, " in the record", " on screen")),
		strings.Join(words, " ")
}

// rowStart is the sample listed packet i starts at in the capture on
// screen: the rows hold still while captures move on, so it is the live
// packet at the same place in the capture with the same bytes (-1 none).
// TRLC-LINKS: REQ-DSO-214
func rowStart(rows, live []Packet, i int, partial bool) int {
	if partial {
		return rows[i].I0
	}
	if !rows[i].Complete {
		if k := sameCut(live, &rows[i]); k >= 0 {
			return live[k].I0
		}
		return -1
	}
	n := 0
	for k := range i {
		n += b2ic(rows[k].Complete)
	}
	for k := range live {
		if !live[k].Complete {
			continue
		}
		if n == 0 {
			if slices.Equal(live[k].Bytes, rows[i].Bytes) {
				return live[k].I0
			}
			return -1
		}
		n--
	}
	return -1
}

// packetStart is where sample i0 lies from the trigger ("+17.4 µs"; "" with
// no trigger in the record).
// TRLC-LINKS: REQ-DSO-214
func packetStart(i0 int, g geom) string {
	if i0 < 0 || !(g.edgeX >= 0) || !(g.sampleS > 0) {
		return ""
	}
	t := (float64(i0) - g.edgeX) * g.sampleS
	if math.Abs(t) < g.sampleS { // within a sample of the trigger
		t = 0
	}
	return sgnQty(t, "s", 3)
}

// busSaid is what BUS's caption and facts are written from.
type busSaid struct {
	rows         []Packet
	sel          int
	partial      bool // the rows are cut by the record's edges
	proto, start string
	clip         string // the lines that are clipped ("CH1"), "" none
	part         string // the stretch of the record they are of, "" all of it
	reads        string // the records its pictures are read from, "" the live view
}

// busWords writes BUS's facts and what its caption says of the packets, and
// why its pictures come slower: in the frame among the facts, where there is
// room for it.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) busWords(s *sv, p *wsview.BusPane, b busSaid) {
	plain := p.CapCol == wsview.Text
	p.Facts = busFacts(s, b.rows, b.sel, b.proto)
	if b.start != "" {
		p.Facts = append(p.Facts, wsview.Fact{Name: "Start", Value: b.start, Col: wsview.Amber})
	}
	if len(b.rows) > 0 && plain && p.Error == "" { // the bus is named in the facts
		p.Caption = packetCount(b.rows)
		if b.clip != "" {
			p.Caption, p.CapCol = join(p.Caption, ", ", b.clip, " clipped"), wsview.Warn
		}
		if b.part != "" { // last: a list without the room leaves it out
			p.Caption = join(p.Caption, ", ", b.part)
		}
	}
	switch {
	case b.reads == "" || !plain:
	case len(p.Facts) > 0:
		p.Facts = slices.Insert(p.Facts, 1, wsview.Fact{Name: "Decodes", Value: b.reads})
	default:
		p.Caption = join(p.Caption, sepDot, "reading ", b.reads, " to decode")
	}
}

// busFacts are the bus's settings and the selected packet for the
// instrument frame's facts column.
// TRLC-LINKS: REQ-DSO-214
func busFacts(s *sv, rows []Packet, sel int, proto string) []wsview.Fact {
	name := protoName(s.decProto)
	if l, ok := analysis.LayerByID(s.decLayer); ok && s.decLayer != "" {
		name = join(name, " · ", l.Name)
	}
	line := join("CH", itoa(s.decChA+1))
	if busTwoLines(s.decProto) {
		line = join(line, " · CH", itoa(s.decChB+1))
	}
	out := append(make([]wsview.Fact, 0, 5), wsview.Fact{Name: name, Value: line}) // and the start (busPane)
	switch {
	case s.decProto == framecalc.ProtoUART:
		out = append(out, wsview.Fact{Name: "Baud", Value: join(itoa(s.decBaud), " · 8N1")})
	case s.decProto == framecalc.ProtoSPI:
		out = append(out, wsview.Fact{Name: "Mode", Value: strconv.Itoa(b2ic(s.decCPOL)<<1 | b2ic(s.decCPHA))})
	case s.decProto == framecalc.ProtoLIN, s.decProto == framecalc.ProtoModbus, rateProto(s.decProto):
		out = append(out, wsview.Fact{Name: "Bit rate", Value: qty(float64(s.decBaud), "bit/s", 4)})
	}
	if sel < 0 || sel >= len(rows) {
		return out
	}
	q := &rows[sel]
	out = append(out, wsview.Fact{Name: join("Packet ", itoa2(sel+1)), Value: join(itoa(len(q.Bytes)), " ", plural(len(q.Bytes), "byte"))})
	if q.HasAddr {
		out = append(out, wsview.Fact{Name: "Address", Value: analysis.AddrText(proto, *q)})
	}
	return out
}

// busOffPane fills the BUS pane while nothing decodes: detecting, or decode
// off and how to start it.
// TRLC-LINKS: REQ-DSO-214
func busOffPane(s *sv, p *wsview.BusPane) {
	u := &s.ui
	failed := u.busFailed
	switch {
	case u.busDetecting:
		p.Caption, p.CapCol = "AUTO: detecting the bus on CH1 and CH2...", wsview.Amber
		p.Msg = []wsview.Span{{Text: "DETECTING... Run/Stop ends it", Col: wsview.Text}}
	default:
		p.Caption, p.CapCol = choose(failed, "no bus found - decode is off", "decode is off"), wsview.Dim
		p.Msg = []wsview.Span{
			{Text: choose(failed, "NO BUS FOUND", "DECODE IS OFF"), Col: wsview.Text},
			{Text: choose(failed, "Push Adjust: try again", "Push Adjust: Auto-detect") + " - finds UART, I2C, SPI and more on CH1/CH2; it may change the time/div", Col: wsview.Amber},
			{Text: "Or Utility: set the protocol, baud and lines by hand on the BUS sheet", Col: wsview.Dim},
		}
		if failed {
			if u.busNote != "" { // what the search did: AUTO, BUS entry or Adjust
				p.Caption = "AUTO: " + u.busNote
			}
			p.Msg = append(p.Msg, wsview.Span{Text: "Check that the bus is connected and its channel is not on GND coupling.", Col: wsview.Dim})
		}
	}
	p.Right = "Utility: BUS sheet"
	p.Off = true
	p.Tool = append(toolLine(s, wsview.Seg{Key: ctlAdjustPush, Job: choose(failed, "try again", "detect the bus")}), wsview.Seg{Key: "S/DIV push", Job: jobZoom})
}

// packetCount is how many packets are listed, and how many of them the record
// cuts.
// TRLC-LINKS: REQ-DSO-214
func packetCount(rows []Packet) string {
	cutN := 0
	for i := range rows {
		cutN += b2ic(!rows[i].Complete)
	}
	n := join(itoa(len(rows)), " ", plural(len(rows), "packet"))
	switch cutN {
	case 0:
		return n
	case len(rows):
		return join(n, ", cut")
	}
	return join(n, ", ", itoa(cutN), " cut")
}

// busListLine is one line of the BUS packet list: packet pi's bytes from..to
// (16 a line, at most 3 a packet), more when the packet runs on, or with a
// layer its note.
type busListLine struct {
	pi, from, to int
	more, note   bool
}

// busLineMem is the room for the listed lines' bytes, in one piece.
type busLineMem struct {
	hex []string
	bad []bool
}

// busLineOf is list line ln of packet q, its bytes in mem (sel the selected packet, layered
// with a layer, toks the match, proto the decoder's name).
// TRLC-LINKS: REQ-DSO-214
func busLineOf(mem *busLineMem, ln busListLine, q Packet, sel int, layered bool, toks []string, proto string) wsview.BusLine {
	bl := wsview.BusLine{Sel: ln.pi == sel, More: ln.more, Fault: q.Err, Bad: q.Bad()}
	if ln.note {
		bl.Note, bl.NoteErr = q.Note, q.NoteErr
		if bl.Note == "" {
			bl.Note = join("(", itoa(len(q.Bytes)), " ", plural(len(q.Bytes), "byte"), ")")
		}
	}
	if ln.from == 0 && (ln.note || !layered) {
		bl.Num, bl.Bytes = ln.pi+1, len(q.Bytes)
		if q.HasAddr { // as the web's list writes it
			bl.Addr = analysis.AddrText(proto, q)
		}
		if len(toks) > 0 && tokMatch(toks, q) {
			bl.Match = cut(matchWords(toks), 24)
		}
		if !q.Complete {
			bl.Doubt = "Cut"
		}
	}
	if ln.note {
		return bl
	}
	var strBuf [16]byte
	str := strBuf[:0]
	hex0, bad0 := len(mem.hex), len(mem.bad)
	for k := ln.from; k < ln.to; k++ {
		bad := k < len(q.ByteErr) && q.ByteErr[k]
		b := q.Bytes[k]
		if bad {
			mem.hex = append(mem.hex, "ER")
			str = append(str, '.')
		} else {
			mem.hex = append(mem.hex, hex2(b))
			if b >= 32 && b < 127 {
				str = append(str, b)
			} else {
				str = append(str, '.')
			}
		}
		mem.bad = append(mem.bad, bad)
	}
	if ln.to > ln.from {
		bl.Hex, bl.Err = mem.hex[hex0:len(mem.hex):len(mem.hex)], mem.bad[bad0:len(mem.bad):len(mem.bad)]
	}
	bl.Str = intern(str)
	return bl
}

// streamPane builds BUS's Stream view: the stream's state, what stops it
// and the controls, over the transcript the plot shows (or, with no bus,
// why there is none and how to find it).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (c *Controller) streamPane(s *sv) *wsview.BusPane {
	p := c.streamPaneText(s)
	p.Stream = true
	// the frame's title says Stream
	p.Caption = upperFirst(strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(p.Caption, "STREAM"), ":")))
	return p
}

// The controls named under a stream's state.
const (
	streamStopLine   = "Run/Stop: stop - the record goes on screen"
	streamAdjustLine = "Adjust: what stops it (by hand, the Stream value, an error); pushed: scroll the transcript"
)

// streamPaneText is the Stream view's texts.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (c *Controller) streamPaneText(s *sv) *wsview.BusPane {
	u := &s.ui
	p := &wsview.BusPane{Off: true}
	p.Title, p.Again = "BUS", againText(s, wsview.Bus, busViewNext(u))
	stops := streamStopText(s.decTrig, s.decValue)
	switch {
	case u.busDetecting:
		p.Caption, p.CapCol = "STREAM: detecting the bus on CH1 and CH2...", wsview.Amber
		p.Msg = []wsview.Span{
			{Text: "DETECTING... Run/Stop ends it", Col: wsview.Text},
			{Text: "The stream starts on the bus found.", Col: wsview.Dim},
		}
		p.Tool = idleTool(s)
		return p
	case !s.hasStream:
		p.Caption, p.CapCol = "STREAM: unavailable", wsview.Dim
		p.Msg = []wsview.Span{
			{Text: "BUS STREAM IS UNAVAILABLE", Col: wsview.Text},
			{Text: upperFirst(s.absentWhy(featStream)) + ".", Col: wsview.Dim},
			{Text: "Packets decodes the bus in every capture: press " + viewWay(wsview.Bus, labelPackets) + ".", Col: wsview.Dim},
		}
		p.Tool = idleTool(s)
		return p
	case !busDecoding(s):
		p.Caption, p.CapCol = "STREAM: no bus decoded", wsview.Dim
		p.Msg = []wsview.Span{
			{Text: choose(u.busFailed, "NO BUS FOUND", "NO BUS DECODED"), Col: wsview.Text},
			{Text: "Push Adjust: detect the bus on CH1/CH2 - the stream then starts on it", Col: wsview.Amber},
			{Text: "Utility or Menu On/Off: set the protocol, baud and lines by hand on the BUS sheet", Col: wsview.Dim},
			{Text: "A stream decodes the bus into a transcript (Stream mode on the BUS sheet says how)", Col: wsview.Dim},
		}
		if u.busFailed {
			p.Msg[3] = wsview.Span{Text: "Check that the bus is connected and its channel is not on GND coupling.", Col: wsview.Dim}
		}
		p.Right = "Utility: BUS sheet"
		p.Tool = toolLine(s, wsview.Seg{Key: ctlAdjustPush, Job: "detect the bus"})
		return p
	case !serialProto(s.decProto):
		p.Caption, p.CapCol = "STREAM: "+protoName(s.decProto), wsview.Dim
		p.Msg = []wsview.Span{
			{Text: "NO HARDWARE STREAM", Col: wsview.Text},
			{Text: "This scope has no hardware decoder to stream " + protoName(s.decProto) + ".", Col: wsview.Dim},
		}
		p.Tool = idleTool(s)
		return p
	}
	name := busName(s.decProto, s.decBaud, s.decChA, s.decChB, s.decCPOL, s.decCPHA)
	p.Caption, p.CapCol = "STREAM  "+name, wsview.Text
	p.Right = "stops " + stops
	v, _ := c.StreamStatus()
	head, col := "STARTING", wsview.Amber
	push, again := jobStop, streamStopLine
	switch v.State {
	case streamwire.Streaming:
		head, col = "STREAMING", wsview.Text
	case streamwire.Triggered:
		head, col = "STOPPED ON THE TRIGGER", wsview.Amber
	case streamwire.Stopped:
		head, col = "STOPPED", wsview.Amber
	case streamwire.Failed:
		head, col = "NOT STREAMING", wsview.Stop
	case streamwire.Idle, streamwire.Starting: // STARTING (above)
	}
	if s.streamStopped && !v.Waits {
		push, again = "stream again", "Run/Stop: stream again"
	}
	p.Msg = []wsview.Span{
		{Text: head, Col: wsview.Text},
		{Text: fmt.Sprintf("%d units  %s/s  errors %s  lost %d", v.Units, si(math.Round(v.UnitsPerSecond), ""), v.ErrorsText(), v.Lost), Col: col},
		{Text: "Mode: " + streamModeText(s), Col: wsview.Dim},
	}
	switch {
	case v.Err != "":
		p.Msg = append(p.Msg, wsview.Span{Text: cut(v.Err, 120), Col: wsview.Stop})
	case v.Note != "" && (v.State == streamwire.Starting || v.State == streamwire.Streaming):
		p.Msg = append(p.Msg, wsview.Span{Text: cut(v.Note, 120), Col: wsview.Amber})
	}
	p.Msg = append(p.Msg, wsview.Span{Text: again, Col: wsview.Dim},
		wsview.Span{Text: streamAdjustLine, Col: wsview.Dim})
	p.Tool = append(toolLine(s, adjustSegs(s)...), wsview.Seg{Key: "Run/Stop", Job: push})
	if s.streamStopped {
		zoom := "list"
		if s.streamList {
			zoom = "wave"
		}
		p.Tool = append(p.Tool, wsview.Seg{Key: labelZoom, Job: zoom})
	}
	return p
}

// upperFirst is s with a capital first letter.
// TRLC-LINKS: REQ-DSO-212
func upperFirst(s string) string {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return s
	}
	var buf [internMax]byte
	b := append(buf[:0], s...)
	b[0] -= 'a' - 'A'
	return intern(b)
}

// plural is "1 packet" / "2 packets".
// TRLC-LINKS: REQ-DSO-214
func plural(n int, w string) string {
	if n == 1 {
		return w
	}
	return w + "s"
}

// eyeBoundsNote says what bounds the eye's edge times: the interval of the
// samples folded, every stride-th of a record's at recS.
// TRLC-LINKS: REQ-DSO-215
func eyeBoundsNote(recS float64, stride int) string {
	if stride <= 1 {
		return "< >: bounds - the edges fall between samples (dt " + si(recS, "s") + ")"
	}
	return join("< >: bounds - the edges fall between the samples folded (1 in ", itoa(stride), ", dt ", si(recS*float64(stride), "s"), ")")
}

// eyePane builds the BUS eye's pane and grid.
// TRLC-LINKS: REQ-DSO-215
func (c *Controller) eyePane(s *sv) *wsview.EyePane {
	u := &s.ui
	p := &wsview.EyePane{}
	p.Title, p.Again = "BUS", againText(s, wsview.Bus, labelStream)
	zoomed := s.zoom > 1
	c.amu.Lock()
	a := &c.ana
	dec := busDecoding(s)
	r, ok, why, ch := a.eyeRes, a.eyeOK, a.eyeWhy, a.eyeCh
	at, recS, stride := a.eyeAt, a.eyeRecS, max(a.eyeStride, 1)
	th := eyeThreshold(u, r)
	var cur EyeBox
	if ok && a.eye != nil {
		cur = a.eye.Opening(1+u.eyeX, th) // the opening at the cursors
	}
	c.amu.Unlock()
	name := "no bus decoded"
	if dec {
		c.leaseEyeRaw() // between captures too: a deep raw record outlasts a lease renewed per capture
		name = busName(s.decProto, s.decBaud, s.decChA, s.decChB, s.decCPOL, s.decCPHA)
	}
	// the frame's title says Eye diagram
	p.Caption = upperFirst(name)
	if zoomed {
		p.Caption = join(p.Caption, "  (zoom ", itoa(s.zoom), "x window)")
	}
	p.TimeLabel = "TIME"
	if zoomed {
		p.TimeLabel = "TIME (ZOOM)"
	}
	p.Ch = ch
	zoomJob := "finer samples"
	if zoomed {
		zoomJob = "zoom off"
	}
	p.Tool = append(toolLine(s, adjustSegs(s)...), wsview.Seg{Key: labelZoom, Job: zoomJob})
	if !ok {
		p.Why = why
		if p.Why == "" {
			p.Why = "Folding the bit stream..."
		}
		return p
	}
	p.SampleS = recS
	p.Right = join(fixed(r.UIs, 0), " UI folded from ", itoa(r.Records), " ", plural(r.Records, "capture"))
	vpc := dispVoltsPerCode(s, ch)
	mark := func(bound bool, sign string) string {
		if bound {
			return sign
		}
		return ""
	}
	fig := func(v float64, text string) string {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return "---"
		}
		return text
	}
	// The web's eye card shows the same figures: the bit rate to five
	// figures, the UI with its samples in the record (the eye is fed a share
	// of them), RJ/DJ and the period jitter.
	tb := mark(r.TIEBound, "<")
	p.Figures = [3][4][2]string{
		{
			{"BIT RATE", fig(r.BitRate, si5(r.BitRate, "bit/s"))},
			{"UI", fig(r.UI, join(si(r.UI, "s"), " ", fixed(r.SamplesPerUI*float64(stride), 1), " samples"))},
			{"CROSSING", fig(r.Crossing, join(fixed(r.Crossing*100, 1), " %"))},
			{"FOLDED", join(fixed(r.UIs, 0), " UI")},
		},
		{
			{"EYE HEIGHT", fig(r.EyeHeight, si(r.EyeHeight*vpc, "V"))},
			{"EYE WIDTH", fig(r.EyeWidth, join(mark(r.WidthBound, ">"), fixed(r.EyeWidth, 2), " UI"))},
			{"RISE", fig(r.Rise, join(mark(r.RiseBound, "<"), si(r.Rise, "s")))},
			{"FALL", fig(r.Fall, join(mark(r.FallBound, "<"), si(r.Fall, "s")))},
		},
		{
			{"TIE RMS", fig(r.TIERms, join(tb, si(r.TIERms, "s")))},
			{"TIE PK-PK", fig(r.TIEPkPk, join(tb, si(r.TIEPkPk, "s")))},
			{"RJ / DJ", fig(r.RJ, join(tb, si(r.RJ, "s"), " / ", si(r.DJ, "s")))},
			{"PER / C2C", fig(r.PeriodJ, join(tb, si(r.PeriodJ, "s"), " / ", si(r.C2CJ, "s")))},
		},
	}
	ov, oh := "---", "---"
	if !math.IsNaN(cur.Height()) {
		ov = si(cur.Height()*vpc, "V")
	}
	if !math.IsNaN(cur.Width()) {
		oh = join(mark(r.WidthBound, ">"), fixed(cur.Width(), 2), " UI")
	}
	z := float64(max(s.vert[ch].zoom, 1))
	thV := ((th-128)/z)*voltsPerCode(s, ch) - s.offV[ch]*s.probe[ch]
	p.Cursor = join("SAMPLE PT ", signed(u.eyeX, 2), " UI: opening ", ov, "     THRESHOLD ", si(thV, "V"), ": opening ", oh)
	switch {
	case s.st.Running && !at.IsZero() && c.now().Sub(at) > eyeHeldAfter:
		// The eye holds what it folded: no other frame feeds it.
		p.Warn = fmt.Sprintf("Held: no full-rate capture for %.0f s", c.now().Sub(at).Seconds())
		if fix := c.eyeRawFix(s); fix != "" {
			p.Warn += " - " + fix
		}
	case r.SampleLimited:
		fix := "S/DIV clockwise or Zoom"
		if zoomed {
			fix = "S/DIV clockwise (more zoom)"
		}
		p.Warn = fmt.Sprintf("Sample-limited: %.1f samples per UI - %s: sharper eye", r.SamplesPerUI, fix)
	case r.TIEBound:
		p.Note = eyeBoundsNote(recS, stride)
	case r.LastErr != "":
		p.Note = "Last capture not folded: " + eyeWhyText(r.LastErr, ch)
	}
	p.Grid, p.Cols, p.Rows, p.Max = r.Grid, r.Cols, r.Rows, r.GridMax
	if o := r.Open; o.HOK && o.VOK && o.Right > o.Left && o.Hi > o.Lo {
		p.HasBox, p.Box = true, [4]int{eyeColOf(r, o.Left), eyeRowOf(r, o.Hi), eyeColOf(r, o.Right), eyeRowOf(r, o.Lo)}
	}
	p.SampleCol = eyeColOf(r, 1+u.eyeX)
	p.ThreshRow = eyeRowOf(r, th)
	return p
}

// decodeRateHint is what to do about a decode refused for too few samples a
// bit ("2.0 samples/bit; need >= 3"): the slowest timebase that gives enough,
// and, with the serial trigger armed and firing, that the trigger works: at
// a slow timebase the live view holds a decimated envelope too coarse to
// decode while the FPGA's trigger, on the full-rate samples, still fires.
// "" for any other error.
// TRLC-LINKS: REQ-DSO-214
func decodeRateHint(tdivs []float64, err string, tdiv float64, serial bool, matches int64) string {
	best := decodeTdiv(tdivs, err, tdiv)
	if best < 0 {
		return ""
	}
	h := fmt.Sprintf("Too few samples a bit to decode at %s/div: %s/div or faster decodes it.", si(tdiv, "s"), si(best, "s"))
	if best == 0 {
		h = fmt.Sprintf("Too few samples a bit to decode at %s/div: use a faster time/div.", si(tdiv, "s"))
	}
	if serial && matches > 0 {
		h += " The trigger fires (the FPGA reads every sample)."
	}
	return h
}

// decodeTdiv is the slowest of tdivs that gives a decode refused at tdiv for too
// few samples a bit enough of them; 0: none does, -1: err is another one.
// TRLC-LINKS: REQ-DSO-214
func decodeTdiv(tdivs []float64, err string, tdiv float64) float64 {
	before, _, ok := strings.Cut(err, "samples/bit")
	if !ok || !(tdiv > 0) {
		return -1
	}
	var have, need float64
	from := strings.LastIndex(strings.TrimRight(before, " "), " ") + 1 // the figure before "samples/bit"
	if _, e := fmt.Sscanf(err[from:], "%g samples/bit; need >= %g", &have, &need); e != nil || !(have > 0) || !(need > have) {
		return -1
	}
	want, best := tdiv*have/need, 0.0
	for _, t := range tdivs {
		if t <= want*(1+1e-9) && t > best {
			best = t
		}
	}
	return best
}

// visualPane is BUS's Visual view: the picture, its tool line (Adjust only
// finds a bus: there is no packet to pick) and the view BUS again shows.
// TRLC-LINKS: REQ-DSO-213, REQ-DSO-281
func visualPane(s *sv) *wsview.VisualPane {
	p := &wsview.VisualPane{}
	p.Title, p.Again = "BUS", againText(s, wsview.Bus, busViewNext(&s.ui))
	p.Tool = idleTool(s)
	if !busDecoding(s) {
		p.Tool = toolLine(s, wsview.Seg{Key: ctlAdjustPush, Job: "detect the bus"})
	}
	return p
}
