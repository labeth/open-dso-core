// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/labeth/open-dso-core/uimodel"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The remote surface (/api/status, /api/panel, /api/sheets): the phone
// remote labels its buttons exactly as the LCD does and keeps its own copy
// of every settings sheet. Setting a row through it uses the row's own
// setter (the knob and F-key path) and never opens, moves or closes
// anything on the LCD; a one-line REMOTE note there confirms it. One Seq
// counts every change of the snapshot and of the sheet values, and the
// long-poll wakes on it; SheetsSeq counts the sheet values alone, so a
// remote reads /api/sheets again only when they changed. Live texts (a
// mask test's counts, the stack's status, COMPARE's trigger stability) are
// not in the snapshot: they would wake every remote on every frame. The
// MEAS rows' live values in /api/sheets count too, at most every
// liveEvery, so a remote that rereads on SheetsSeq sees them move.

// KeyStatus is uimodel.KeyStatus.
type KeyStatus = uimodel.KeyStatus

// ToolSeg is uimodel.ToolSeg.
type ToolSeg = uimodel.ToolSeg

// The controls the tool lines name.
const (
	ctlAdjust   = "Adjust"
	ctlPosition = "Position"
	ctlPush     = "push"
	jobCentre   = "centre" // the Position push, everywhere
	jobStop     = "stop"
)

// The remote's calls that are not sheet rows, as SetResult.Row names them.
const (
	rowWorkspace = "workspace"
	rowAgain     = "again"
)

// OptModel is uimodel.OptModel.
type OptModel = uimodel.OptModel

// ActModel is uimodel.ActModel.
type ActModel = uimodel.ActModel

// RowModel is uimodel.RowModel.
type RowModel = uimodel.RowModel

// TabModel is uimodel.TabModel.
type TabModel = uimodel.TabModel

// TabNote is uimodel.TabNote.
type TabNote = uimodel.TabNote

// SheetsModel is uimodel.SheetsModel.
type SheetsModel = uimodel.SheetsModel

// SheetStatus is uimodel.SheetStatus.
type SheetStatus = uimodel.SheetStatus

// PickerStatus is uimodel.PickerStatus.
type PickerStatus = uimodel.PickerStatus

// Status is uimodel.Status.
type Status = uimodel.Status

// SetResult is uimodel.SetResult.
type SetResult = uimodel.SetResult

// remoteState is the published snapshot (guarded by Controller.rmu).
type remoteState struct {
	seq          uint64
	sig          uint64
	sheetsSeq    uint64 // counts sheetSig changes and live value changes (liveEvery)
	sheetSig     uint64
	liveSig      uint64    // the MEAS rows' live texts when sheetsSeq last counted them
	liveAt       time.Time // when it did
	status       Status
	wake         chan struct{}
	sheetsActive time.Time
	pubAt        time.Time // the last publish
	waiting      int       // remotes parked in WaitPanel
}

// sheetsWindow is how long after a remote's last sheet request, or its last
// look at the counts, the sheet values are watched for the Seq.
const sheetsWindow = 60 * time.Second

// liveEvery is the least time between two counts of the MEAS rows' live
// values changing (they change with every frame a signal moves).
const liveEvery = 500 * time.Millisecond

// lampNames names the lit lamps of a word.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func lampNames(w uint16) []string {
	var out []string
	for _, l := range []struct {
		bit  uint16
		name string
	}{
		{ledCH1, "CH1"},
		{ledCH2, "CH2"},
		{ledMath, "MATH"},
		{ledRef, "REF"},
		{ledRun, "RUN"},
		{ledStop, "STOP"},
		{ledSingle, "SINGLE"},
		{ledMeasure, "MEASURE"},
		{ledCursors, "CURSORS"},
		{ledAcquire, "ACQUIRE"},
		{ledDisplay, "DISPLAY"},
		{ledUtility, "UTILITY"},
		{ledSaveRec, "SAVE/RECALL"},
	} {
		if w&l.bit != 0 {
			out = append(out, l.name)
		}
	}
	return out
}

// workspaceView names a workspace's view.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func workspaceView(s *sv, ws wsview.WS) string {
	switch ws {
	case wsview.Bus:
		return busViewName(&s.ui)
	case wsview.Measure:
		return choose(s.ui.measAll, labelAllValues, labelStats)
	case wsview.Compare:
		if s.stacking {
			return "Stacking"
		}
		return "Compare"
	case wsview.Scope, wsview.Spectrum: // their view is the one chosen (below)
	}
	v := s.ui.views[ws]
	if ws == s.ui.ws {
		v = s.viewMode
	}
	return viewName(v)
}

// status builds the panel snapshot from one state read.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func (c *Controller) status(s *sv) Status {
	u := &s.ui
	d, v := c.display(s), c.statusView(s)
	st := Status{
		AutosetBusy: d.AutosetBusy, AutosetMsg: d.AutosetMsg, Workspace: wsview.Names[u.ws], WorkspaceID: wsview.IDs[u.ws],
		View: workspaceView(s, u.ws), AgainNext: c.againNext(s), Notice: v.Notice, Remote: d.Remote, Display: d,
	}
	for i := range st.Views {
		st.Views[i] = workspaceView(s, wsview.WS(i))
	}
	st.Lamps = c.lampWord(s) // what the lamps show (latched at the next input or sync)
	st.Screen = s.screen.String()
	st.LampsLit = lampNames(st.Lamps)
	c.mu.Lock()
	st.AutosetDone, st.AutosetChanged, st.StatsZeroed = c.autosetDone, c.autosetChanged, c.statsZeroed
	c.mu.Unlock()
	st.AutosetUndo = c.undoOn(undoAuto)
	st.Refs = c.RefTags()
	switch {
	case u.confirm.kind != confirmNone:
		st.Mode = "review" // a review before a write covers the screen (confirm.go)
	case u.open && u.sub == subMatch:
		st.Mode = "editor"
	case u.open && u.sub == subPick, u.wpick:
		st.Mode = "picker"
	case u.open:
		st.Mode = "sheet"
	case u.listing(s.now):
		st.Mode = "views" // F2 or F3 again: the F-keys choose the view
	default:
		st.Mode = rowWorkspace
	}
	switch {
	case v.Confirm != nil:
		for i, k := range v.Confirm.Keys {
			st.FKeys[i] = KeyStatus{Label: k.Label, Value: k.Value, Sel: k.Sel, Dim: k.Dim}
		}
	case v.Keys != nil:
		for i, k := range v.Keys.Items {
			st.FKeys[i] = KeyStatus{Label: k.Label, Value: k.Value, Sel: k.Sel, Dim: k.Dim}
		}
	default:
		for i := range wsview.Count {
			st.FKeys[i] = KeyStatus{Label: wsview.Tags[i], Sel: wsview.WS(i) == u.ws}
		}
	}
	if u.open {
		t := sheetTabs[u.tab]
		st.Sheet = SheetStatus{Open: true, Tab: t.id, TabName: t.name, TabTitle: t.title, Edit: u.edit}
		order, _ := tabOrder(u.ws, s.nch)
		for _, ti := range order {
			st.Sheet.Tabs = append(st.Sheet.Tabs, sheetTabs[ti].name)
		}
		rm := rowModel(s, curRow(u))
		if rm.Kind == "action" {
			rm.Text = "" // a live status (a mask test's counts, the stack's): /api/sheets has it
		}
		st.Sheet.Row = &rm
		st.Tool = sheetTool(s)
	} else {
		st.Tool, st.Again = paneTool(s, v)
		if v.Cmp != nil {
			st.Again = "F5 again: " + st.AgainNext // the key's job, not the trigger's stability
		}
		if r := adjTarget(s); r != nil && u.ws == wsview.Scope && !u.wpick {
			st.AdjustRow = r.id
		}
	}
	if v.Confirm != nil { // the review's keys are all that work
		st.Tool = []ToolSeg{{Knob: "Menu", Job: "cancel"}, {Knob: ctlPosition + " push", Job: jobCentre}}
	}
	switch {
	case u.wpick || u.open && u.sub == subPick:
		st.Picker = PickerStatus{Open: true, Mode: "pick", Cursor: u.pick.start}
		for _, t := range u.pick.toks {
			st.Picker.Tokens = append(st.Picker.Tokens, t.Text)
		}
	case u.open && u.sub == subMatch:
		m := c.MatchEditor()
		key := ""
		if m.Row < len(m.Keys) && m.Col < len(m.Keys[m.Row]) {
			key = m.Keys[m.Row][m.Col]
		}
		st.Picker = PickerStatus{Open: true, Mode: "editor", Tokens: m.Toks, Cursor: m.Cur, KeySet: m.Set, Key: key}
	}
	return st
}

// sheetTool is the tool line in a sheet: its rows, a value or its digits
// being edited, the match editor or the byte picker.
// TRLC-LINKS: REQ-DSO-212
func sheetTool(s *sv) []ToolSeg {
	u := &s.ui
	switch u.sub {
	case subMatch:
		return []ToolSeg{{Knob: ctlAdjust, Job: "key"}, {Knob: ctlPush, Job: "type"}, {Knob: ctlPosition, Job: "cursor"}, {Knob: ctlPush, Job: jobCentre}}
	case subPick:
		return pickTool
	}
	tool := []ToolSeg{{Knob: "S/DIV", Job: "tab"}, {Knob: ctlAdjust, Job: "row"}, {Knob: ctlPush, Job: "edit"}, {Knob: ctlPosition, Job: "change the row"}, {Knob: ctlPush, Job: jobCentre}}
	if u.edit {
		tool[1].Job, tool[2].Job = "change the value", "done"
	}
	if u.edit && u.digits.on {
		r := curRow(u)
		tool[1].Job, tool[2].Job, tool[3].Job = "digit "+digitText(s, r, digitsNow(s, r).at), "next digit", "digit"
	}
	return tool
}

// pickTool is the byte picker's tool line.
var pickTool = []ToolSeg{{Knob: ctlAdjust, Job: "byte"}, {Knob: ctlPush, Job: "trigger on them"}, {Knob: ctlPosition, Job: "byte"}, {Knob: ctlPush, Job: jobCentre}, {Knob: "Menu", Job: "back"}}

// paneTool is the tool line in workspace mode (SCOPE's from its Adjust tag).
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func paneTool(s *sv, v wsview.View) ([]ToolSeg, string) {
	var p *wsview.Pane
	switch {
	case v.Picker != nil:
		return pickTool, ""
	case v.Bus != nil:
		p = &v.Bus.Pane
	case v.Eye != nil:
		p = &v.Eye.Pane
	case v.Spec != nil:
		p = &v.Spec.Pane
	case v.Sound != nil:
		p = &v.Sound.Pane
	case v.Meas != nil:
		p = &v.Meas.Pane
	case v.Cmp != nil:
		p = &v.Cmp.Pane
	case v.Visual != nil:
		p = &v.Visual.Pane
	case v.Scope != nil:
		p = &v.Scope.Pane
	}
	if p != nil {
		var out []ToolSeg
		for _, sg := range p.Tool {
			out = append(out, ToolSeg{Knob: sg.Key, Job: sg.Job})
		}
		return out, p.Again
	}
	adj := "the last value set in a sheet"
	if r := adjTarget(s); r != nil {
		adj = r.label
	}
	out := []ToolSeg{{Knob: ctlAdjust, Job: adj}, {Knob: ctlPush, Job: "open its sheet row"}}
	for _, sg := range posTool(s) {
		out = append(out, ToolSeg{Knob: sg.Key, Job: sg.Job})
	}
	return out,
		"F1 again: " + viewName(choose(s.viewMode == viewYT, viewXY, viewYT))
}

// displayAndView is Snapshot from a state read already taken.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func (c *Controller) displayAndView(s *sv) (Display, wsview.View) {
	return c.display(s), c.view(s)
}

// display is the display state of a state read.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func (c *Controller) display(s *sv) Display {
	c.mu.Lock()
	busy, amsg := c.autosetBusy, c.autosetMsg
	c.mu.Unlock()
	d := Display{
		ShowC1: s.chDisp[0], ShowC2: s.chDisp[1], ShowMeas: s.showMeas, ViewMode: s.viewMode, MathMode: s.mathMode,
		Zoom: max(s.zoom, 1), ZoomOff: s.zoomOff, Persist: s.persist, Skin: skinName(s.skin), Typeface: typefaceName(s.typeface), FFTSrc: s.fftSrc, FFTWindow: s.fftWin.Name(),
		DecProto: s.decProto, DecBaud: s.decBaud, DecDataBaud: s.decDataBaud, DecChA: s.decChA, DecChB: s.decChB, DecCPOL: s.decCPOL, DecCPHA: s.decCPHA,
		DecLSB: s.decLSB, DecParity: s.decParity, DecInverted: marksOf(s.found(), s.decProto, s.decInv), DecBits: variantOf(s.found(), s.decBits), DecLayer: s.decLayer, DecLayerAddr: s.decLayerAddr, DecLayerDir: s.decLayerDir, DecDelayNs: s.spiDelayNs(), DecFormat: s.decFormat, DecDetecting: s.ui.busDetecting, DecAuto: s.decAuto, DecNote: s.ui.busNote, DecFound: s.ui.busFound, CurOn: s.curOn, CurType: s.curType, CurSel: s.curSel, CurX: s.curX, CurY: s.curY,
		CurT: s.curT, CurV: s.curV, CurVCh: s.curVCh,
		AutosetBusy: busy, AutosetMsg: amsg,
	}
	if s.nch > 2 {
		d.ShowCh = append([]bool(nil), s.chDisp[:s.nch]...)
	}
	d.MeasItems = c.measLabelsOf(s)
	if s.remoteNotices && s.now.Before(s.ui.remoteUnt) {
		d.Remote = s.ui.remote
	}
	return d
}

// measLabels are the readouts' names made for a list of them.
type measLabels struct {
	items  []measItem
	nch    int
	labels []string
}

// measLabelsOf is Display.MeasItems: made again when the readouts change
// (the names are of the channel and parameter alone). The caller must not
// change it.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-217
func (c *Controller) measLabelsOf(s *sv) []string {
	if len(s.meas) == 0 {
		return nil
	}
	if l := c.measNames.Load(); l != nil && l.nch == s.nch && slices.Equal(l.items, s.meas) {
		return l.labels
	}
	l := &measLabels{items: slices.Clone(s.meas), nch: s.nch, labels: make([]string, len(s.meas))}
	for i, it := range s.meas {
		l.labels[i] = measItemLabels[s.chOf(it.ch)][it.param]
	}
	c.measNames.Store(l)
	return l.labels
}

// rowModel describes a row for the remote.
// TRLC-LINKS: REQ-DSO-212
func rowModel(s *sv, r *row) RowModel {
	m := RowModel{ID: r.id, Label: r.label, Available: r.relevant(s), Help: r.help, Section: r.hdr, Text: r.valueText(s)}
	if r.id == rowAcqMode && s.st.PeakNote != "" {
		m.Help += " " + peakNoteLine(s.st.PeakNote)
	}
	if !m.Available {
		m.Why = r.why
		if r.whyOf != nil {
			if w := r.whyOf(s); w != "" {
				m.Why = w
			}
		}
	}
	switch r.kind {
	case wsview.Enum:
		m.Kind, m.Value = "enum", r.get(s)
		for _, o := range r.options(s) {
			m.Options = append(m.Options, OptModel{Value: o.v, Text: o.t})
		}
	case wsview.Number:
		m.Kind, m.Value, m.Unit = "number", finiteOr(r.val(s)), r.unitFor(s)
		lo, hi := r.lim(s)
		m.Min, m.Max = new(finiteOr(lo)), new(finiteOr(hi))
		if st := r.step(s); st > 0 {
			m.Step = new(st)
		}
		if r.ladder != nil {
			m.Ladder = r.ladder(s)
		}
		if r.presets != nil {
			for _, p := range r.presets(s) {
				m.Presets = append(m.Presets, p.t)
			}
		}
	case wsview.Bytes:
		m.Kind, m.Value = "bytes", strings.Join(matchTokens(s), " ")
	case wsview.Action, wsview.Slot:
		m.Kind = "action"
		for _, a := range r.acts(s) {
			m.Actions = append(m.Actions, ActModel{ID: a.id, Text: a.t, Available: !a.dim && m.Available})
		}
	case wsview.Header: // a header has no value
	}
	return m
}

// finiteOr keeps JSON encodable: NaN and Inf read 0.
// TRLC-LINKS: REQ-DSO-212
func finiteOr(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// sheetSig hashes every row's value and availability (not live counters),
// so the Seq follows a setting changed anywhere.
// TRLC-LINKS: REQ-DSO-212
func sheetSig(s *sv) uint64 {
	h := newSig()
	for ti := range sheetTabs {
		if !tabShown(ti, s.nch) {
			continue
		}
		for _, r := range tabRows(ti, s.shape()) {
			h.str(r.id)
			h.u64(uint64(b2ic(r.relevant(s)))) //nolint:gosec // G115: 0 or 1
			if r.kind == wsview.Enum {
				h.u64(uint64(len(r.options(s))))
			}
			hashValue(&h, s, r)
		}
	}
	return uint64(h)
}

// hashValue writes a row's value into h: its option, its number, the match
// bytes or a setup slot's summary (an action has none; its live status is
// not a setting).
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-220
func hashValue(h *sig64, s *sv, r *row) {
	switch r.kind {
	case wsview.Enum:
		h.u64(uint64(r.get(s))) //nolint:gosec // G115: a hash input: a negative index wraps the same every time
	case wsview.Number:
		h.u64(math.Float64bits(r.val(s)))
	case wsview.Bytes:
		h.str(matchText(s))
	case wsview.Slot:
		h.u64(uint64(b2ic(s.slotUsed[r.slot]))) //nolint:gosec // G115: 0 or 1
		h.str(s.slotSum[r.slot])
	case wsview.Action, wsview.Header: // no value
	}
}

// sig64 is a 64-bit FNV-1a hash (hash/fnv's New64a) kept in a word: no
// interface call, and no conversion of a string to bytes, a write.
type sig64 uint64

// newSig is the FNV-1a offset basis.
// TRLC-LINKS: REQ-DSO-211
func newSig() sig64 { return 14695981039346656037 }

// str hashes s's bytes.
// TRLC-LINKS: REQ-DSO-211
func (h *sig64) str(s string) {
	x := uint64(*h)
	for i := range len(s) {
		x = (x ^ uint64(s[i])) * 1099511628211
	}
	*h = sig64(x)
}

// u64 hashes x's eight bytes, little-endian.
// TRLC-LINKS: REQ-DSO-211
func (h *sig64) u64(v uint64) {
	x := uint64(*h)
	for i := range 8 {
		x = (x ^ (v >> (8 * i) & 0xff)) * 1099511628211
	}
	*h = sig64(x)
}

// rowKeys is every row's value as a key, in sheet order.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-220
func rowKeys(s *sv) []uint64 {
	keys := make([]uint64, 0, len(rowByID))
	for ti := range sheetTabs {
		if !tabShown(ti, s.nch) {
			continue
		}
		for _, r := range tabRows(ti, s.shape()) {
			h := newSig()
			hashValue(&h, s, r)
			keys = append(keys, uint64(h))
		}
	}
	return keys
}

// changeMark is how a remote call (or an Autoset sweep) found the settings:
// each row's value, the workspace and the notice showing.
type changeMark struct {
	keys      []uint64
	ws        wsview.WS
	noticeUnt time.Time
}

// markChanges takes the settings as they are now, for changesSince.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-220
func (c *Controller) markChanges() changeMark {
	s := c.snap()
	m := changeMark{keys: rowKeys(s)}
	c.mu.Lock()
	m.ws, m.noticeUnt = c.ui.ws, c.ui.noticeUnt
	c.mu.Unlock()
	return m
}

// changesSince lists the rows whose value is not what m found, in sheet
// order ("workspace" last when the workspace is another one), and the
// notice raised since. A timebase counts once asked for (the row reads
// the setting; the engine applies it at its next capture, after the call).
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-220
func (c *Controller) changesSince(m changeMark) ([]string, string) {
	if len(m.keys) == 0 {
		return nil, ""
	}
	s := c.snap()
	keys := rowKeys(s)
	c.mu.Lock()
	ws := c.ui.ws
	notice := ""
	if c.ui.noticeUnt != m.noticeUnt && s.now.Before(c.ui.noticeUnt) {
		notice = c.ui.notice
	}
	c.mu.Unlock()
	var out []string
	i := 0
	for ti := range sheetTabs {
		if !tabShown(ti, s.nch) {
			continue
		}
		for _, r := range tabRows(ti, s.shape()) {
			if keys[i] != m.keys[i] {
				out = append(out, r.id)
			}
			i++
		}
	}
	if ws != m.ws {
		out = append(out, rowWorkspace)
	}
	return out, notice
}

// remoteCall runs fn on the panel goroutine for a remote and adds what the
// call did to its answer: the rows it changed and the notice it raised,
// measured there (a knob turned on the scope, or another remote's call, is
// not in them), and the sheet values' count after it, so the remote knows
// which read of /api/sheets shows the change.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-220
func (c *Controller) remoteCall(row string, fn func() SetResult) SetResult {
	res := SetResult{Row: row, Error: errFault.Error()} // unless fn returns
	if !c.onPanel(func() {
		m := c.markChanges()
		res = fn()
		res.Changed, res.Notice = c.changesSince(m)
	}) {
		return SetResult{Row: row, Error: "the panel is busy"}
	}
	c.rmu.Lock()
	res.SheetsSeq = c.remote.sheetsSeq
	c.rmu.Unlock()
	return res
}

// publish recomputes the snapshot and bumps Seq when it changed. One at a time:
// the later one's snapshot is the newer.
// TRLC-LINKS: REQ-DSO-211
func (c *Controller) publish() {
	c.pubMu.Lock()
	defer c.pubMu.Unlock()
	s := c.snapLent()
	defer s.release()
	st := c.status(s)
	h := newSig()
	h.status(&st)
	sig := uint64(h)
	c.rmu.Lock()
	active := s.now.Sub(c.remote.sheetsActive) < sheetsWindow
	c.rmu.Unlock()
	var ls uint64
	if active {
		ls = c.liveSig(s)
	}
	c.rmu.Lock()
	if active {
		ss := sheetSig(s)
		switch {
		case ss != c.remote.sheetSig || c.remote.sheetsSeq == 0:
			c.remote.sheetsSeq++
			c.remote.sheetSig, c.remote.liveSig, c.remote.liveAt = ss, ls, s.now
		case ls != c.remote.liveSig && s.now.Sub(c.remote.liveAt) >= liveEvery:
			c.remote.sheetsSeq++
			c.remote.liveSig, c.remote.liveAt = ls, s.now
		}
		sig ^= (ss ^ c.remote.liveSig) * 0x9E3779B97F4A7C15
	}
	if c.remote.wake == nil {
		c.remote.wake = make(chan struct{})
	}
	if sig != c.remote.sig || c.remote.seq == 0 {
		c.remote.seq++
		c.remote.sig = sig
		close(c.remote.wake)
		c.remote.wake = make(chan struct{})
	}
	st.Seq, st.SheetsSeq = c.remote.seq, c.remote.sheetsSeq
	c.remote.status = st
	c.remote.pubAt = s.now
	c.rmu.Unlock()
}

// PanelStatus is the current panel snapshot (with its Seq). A remote that has read
// the sheets watches them by its counts: a page that polled the status alone for
// longer than sheetsWindow missed every later change of a setting on the scope.
// TRLC-LINKS: REQ-DSO-211
func (c *Controller) PanelStatus() Status {
	c.rmu.Lock()
	if !c.remote.sheetsActive.IsZero() {
		c.remote.sheetsActive = c.now()
	}
	c.rmu.Unlock()
	c.publish()
	c.rmu.Lock()
	defer c.rmu.Unlock()
	return c.remote.status
}

// WaitPanel parks until the snapshot's Seq differs from seq or the timeout
// (at most 10 s) passes, and returns the snapshot either way.
// TRLC-LINKS: REQ-DSO-211
func (c *Controller) WaitPanel(seq uint64, timeout time.Duration) Status {
	timeout = min(max(timeout, 0), 10*time.Second)
	c.publish()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	c.rmu.Lock()
	c.remote.waiting++
	c.rmu.Unlock()
	defer func() {
		c.rmu.Lock()
		c.remote.waiting--
		c.rmu.Unlock()
	}()
	for {
		c.rmu.Lock()
		c.remote.sheetsActive = c.now()
		cur, wake, st := c.remote.seq, c.remote.wake, c.remote.status
		c.rmu.Unlock()
		if cur != seq {
			return st
		}
		select {
		case <-wake:
		case <-deadline.C:
			c.publish()
			c.rmu.Lock()
			defer c.rmu.Unlock()
			return c.remote.status
		}
	}
}

// Sheets is the whole sheet model, every tab and row with its value.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) Sheets() SheetsModel {
	c.rmu.Lock()
	c.remote.sheetsActive = c.now()
	c.rmu.Unlock()
	c.publish()
	// the counts before the read: a change while it runs counts once more
	var m SheetsModel
	c.rmu.Lock()
	m.Seq, m.SheetsSeq = c.remote.seq, c.remote.sheetsSeq
	c.rmu.Unlock()
	s := c.snap()
	c.amu.Lock()
	live := c.ana.now(s)
	c.amu.Unlock()
	for ti, t := range sheetTabs {
		if !tabShown(ti, s.nch) {
			continue
		}
		tm := TabModel{ID: t.id, Name: t.name, Title: t.title, Key: t.key}
		for _, r := range tabRows(ti, s.shape()) {
			rm := rowModel(s, r)
			rm.Live = liveMeas(s, r, &live)
			tm.Rows = append(tm.Rows, rm)
		}
		if t.id == tabIDTrig {
			// whether the FPGA decides the trigger, or why it cannot yet
			for _, l := range tabStatus(c, s, t) {
				tm.Notes = append(tm.Notes, TabNote{Text: l.Text, Warn: l.Col == wsview.Warn})
			}
		}
		m.Tabs = append(m.Tabs, tm)
	}
	return m
}

// liveSig hashes what /api/sheets shows that is no setting: the TRIG tab's
// status lines (whether the FPGA decides the trigger) and the MEAS rows' live
// values.
// TRLC-LINKS: REQ-DSO-217
func (c *Controller) liveSig(s *sv) uint64 {
	c.amu.Lock()
	live := c.ana.now(s)
	c.amu.Unlock()
	h := newSig()
	for ti, t := range sheetTabs {
		if !tabShown(ti, s.nch) {
			continue
		}
		if t.id == tabIDTrig {
			for _, l := range tabStatus(c, s, t) {
				h.str(l.Text)
			}
		}
		for _, r := range tabRows(ti, s.shape()) {
			for _, v := range liveMeas(s, r, &live) {
				h.str(v)
			}
		}
	}
	return uint64(h)
}

// liveMeas is a MEAS row's live values per channel as the sheet shows them,
// nil for another row or while no channel's values are in.
// TRLC-LINKS: REQ-DSO-217
func liveMeas(s *sv, r *row, live *liveVals) []string {
	if r.meas <= 0 {
		return nil
	}
	var out []string
	for ch := range s.nch {
		if s.chDisp[ch] && live.has(ch, r.meas-1) {
			if out == nil {
				out = make([]string, s.nch)
			}
			out[ch] = live.text(s, fmtMeas, ch, r.meas-1)
		}
	}
	return out
}

// onPanel runs fn on the panel goroutine and waits for it (bounded), so a
// remote change is ordered with the knobs and keys. Without the panel loop
// (no panel, tests) it runs fn here.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) onPanel(fn func()) bool {
	if !c.looping.Load() {
		c.inlineMu.Lock()
		defer c.inlineMu.Unlock()
		c.noteInput(false) // as the panel loop books it
		fn()
		return true
	}
	return c.inTurn(fn, 3*time.Second, 5*time.Second)
}

// inTurn has the panel goroutine run fn after what it was given before, and waits
// for it: up to queue to be taken up, up to begin to be begun. False: the panel is
// busy, and fn is not run later either, when whoever asked has been told so and
// may ask again. One that has begun is waited for, up to begin once more.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-212
func (c *Controller) inTurn(fn func(), queue, begin time.Duration) bool {
	done := make(chan struct{})
	var taken atomic.Bool // by the panel, or given up
	select {
	case c.inject <- func() {
		if taken.CompareAndSwap(false, true) {
			defer close(done) // after a fault too: the caller has the answer it began with
			fn()
		}
	}:
	case <-time.After(queue):
		return false
	}
	select {
	case <-done:
		return true
	case <-time.After(begin):
	}
	if taken.CompareAndSwap(false, true) {
		return false
	}
	select {
	case <-done:
		return true
	case <-time.After(begin):
		return false
	}
}

// SheetSet sets a row from the remote: value is its raw value (an option's
// value or label, a number in the row's unit, the match text) or text is
// typed entry ("1.25V", "115200", "C2 Fall", "55 AA").
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) SheetSet(id string, value any, text string) SetResult {
	return c.remoteCall(id, func() SetResult { return c.setRow(id, value, text, true) })
}

// SheetAction runs an action of a row (the first when action is empty). An
// Autoset it starts is named in the answer: the sweep's rows come with the
// snapshot when it ends (Status.AutosetDone, AutosetChanged).
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-220
func (c *Controller) SheetAction(id, action string) SetResult {
	return c.remoteCall(id, func() SetResult {
		c.mu.Lock()
		run := c.autosetRun
		c.mu.Unlock()
		res := c.runAction(id, action, true)
		c.mu.Lock()
		if c.autosetRun != run && c.autosetBusy {
			res.Autoset = c.autosetRun
		}
		c.mu.Unlock()
		return res
	})
}

// RemoteWorkspace switches to a workspace for the remote ("bus", "BUS" or
// "SPEC"), as F1..F5 do with no menu open, whatever the LCD shows: a sheet,
// its edit or the match editor open there stays exactly as it is, where an
// F-key would pick a sheet choice instead. Only the BUS pane's own byte
// picker closes when BUS is left. The workspace already shown stays as it
// is (its key again is RemoteAgain). The LCD confirms with a REMOTE line.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-220
func (c *Controller) RemoteWorkspace(name string) SetResult {
	ws := wsIndex(name)
	if ws < 0 {
		return SetResult{Row: rowWorkspace, Error: fmt.Sprintf("no workspace %q: SCOPE, BUS, SPECTRUM, MEASURE or COMPARE", name)}
	}
	return c.remoteCall(rowWorkspace, func() SetResult { return c.remoteWorkspace(wsview.WS(ws)) })
}

// wsIndex finds a workspace by its id, name or tag, any case (-1: none).
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-220
func wsIndex(name string) int {
	n := strings.TrimSpace(name)
	for i := range wsview.Count {
		if strings.EqualFold(n, wsview.IDs[i]) || strings.EqualFold(n, wsview.Names[i]) || strings.EqualFold(n, wsview.Tags[i]) {
			return i
		}
	}
	return -1
}

// autosetRefusal: what a remote's Adjust, Print and Help, which do not end
// AUTO, answer while it runs.
const autosetRefusal = "Auto or a search for the bus is running: this does nothing until it is done"

// remoteWorkspace is RemoteWorkspace on the panel goroutine.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-220
func (c *Controller) remoteWorkspace(ws wsview.WS) SetResult {
	if c.leave(softkeys[ws]) { // as that key does
		return SetResult{Row: rowWorkspace, Error: errStillBusy.Error()}
	}
	defer c.afterInput()
	c.mu.Lock()
	cur := c.ui.ws
	if ws != cur && c.ui.wpick {
		c.closePickLocked() // the BUS pane's picker belongs to BUS
	}
	c.mu.Unlock()
	if ws != cur {
		c.switchWS(ws)
		c.remoteLine(rowWorkspace, "REMOTE  workspace "+wsview.Names[ws])
	}
	return SetResult{OK: true, Row: rowWorkspace, Value: wsview.IDs[ws], Text: wsview.Names[ws]}
}

// RemoteAgain is the active workspace's key again for the remote: its next
// view (COMPARE: stack a master, or cancel the one stacking), whatever the
// LCD shows; an open sheet stays as it is. A refused master says why. want
// names the workspace the remote meant ("" the active one): while another
// is active the call is refused, so a remote that has not yet seen a
// switch on the scope does not run that workspace's again.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-220
func (c *Controller) RemoteAgain(want string) SetResult {
	ws := -1
	if strings.TrimSpace(want) != "" {
		if ws = wsIndex(want); ws < 0 {
			return SetResult{Row: rowAgain, Error: fmt.Sprintf("no workspace %q: SCOPE, BUS, SPECTRUM, MEASURE or COMPARE", want)}
		}
	}
	return c.remoteCall(rowAgain, func() SetResult {
		c.mu.Lock()
		cur := c.ui.ws
		c.mu.Unlock()
		if ws >= 0 && wsview.WS(ws) != cur {
			return SetResult{Row: rowAgain, Error: wsview.Names[ws] + " again: the scope shows " + wsview.Names[cur] + " now"}
		}
		return c.remoteAgain()
	})
}

// menuRefusal: with a menu open on the LCD, Adjust, Position and their
// pushes move that menu, so a remote's turns and pushes of them wait.
const menuRefusal = "A menu is open on the scope: Adjust and Position move it there, so they wait here until it closes"

// remoteKeys are the keys a remote presses: none of them opens, moves or
// closes a menu on the LCD (Default Setup and Auto leave a remote's LCD menus
// as they are). The menu keys and the F-keys work the LCD's menus: a remote
// opens its own.
var remoteKeys = map[string]bool{
	KeyRunStop: true, KeySingle: true, KeyAuto: true, KeyDefaultSetup: true, KeySet50: true, KeyForce: true,
	KeyPrint: true, KeyCh1: true, KeyCh2: true, KeyCh3: true, KeyCh4: true, KeyCh1PosPush: true, KeyCh2PosPush: true, KeyCh3PosPush: true, KeyCh4PosPush: true,
	KeyTrigLvlPush: true, KeyTrigAuto: true, KeyTrigNormal: true,
	KeyTdivPush: true, KeyHorizPosPush: true, KeyAdjustPush: true,
}

// RemoteKey presses a key of the panel for a remote and answers once it has
// run, with the rows it changed and the notice it raised (remoteCall). It
// ends AUTO first, as on the panel, and is refused where it would open, move or
// close a menu on the LCD: the menu keys and F-keys, the Adjust and Position
// pushes while a menu is open there (any key with nomenu), and the Adjust
// push where it opens one (SCOPE's row sheet, BUS's byte picker). Like a
// remote's actions it leaves the LCD's menus as they are.
// TRLC-LINKS: REQ-DSO-162, REQ-DSO-220
func (c *Controller) RemoteKey(name string, nomenu bool) SetResult {
	code, ok := KeyName(name)
	if !ok {
		return SetResult{Row: name, Error: fmt.Sprintf("no key %q", name)}
	}
	if !remoteKeys[code] {
		return SetResult{Row: name, Error: fmt.Sprintf("the %s key works the scope's menus: a remote opens its own", name)}
	}
	if !c.hasKey(code) {
		return SetResult{Row: name, Error: fmt.Sprintf("this scope has %d channels", c.nch)}
	}
	return c.remoteCall(name, func() SetResult {
		if code != KeyAuto && c.leave(code) && !c.AutosetBusy() { // as on the panel
			return SetResult{Row: name, Error: errStillBusy.Error()}
		}
		if why := c.remoteWaits(code != KeyAuto, nomenu || code == KeyAdjustPush || code == KeyHorizPosPush); why != "" {
			return SetResult{Row: name, Error: why}
		}
		if code == KeyAdjustPush && c.adjustOpensMenu() {
			return SetResult{Row: name, Error: "Here the Adjust push opens a menu on the scope: the phone opens it on itself instead"}
		}
		_ = c.runApart(func(*Controller) error {
			c.button(code)
			c.keyUp(code) // a remote press has no release: press and release
			return nil
		})
		return SetResult{OK: true, Row: name}
	})
}

// RemoteKnob turns a knob of the panel (dir +1 clockwise, steps detents)
// for a remote, refused and answered as RemoteKey: S/DIV, Adjust and
// Position (and any knob with nomenu) wait while a menu is open on the LCD,
// where they would turn its tab, move its row or change it.
// TRLC-LINKS: REQ-DSO-162, REQ-DSO-220
func (c *Controller) RemoteKnob(name string, dir, steps int, nomenu bool) SetResult {
	if !knobNames[name] {
		return SetResult{Row: name, Error: fmt.Sprintf("no knob %q", name)}
	}
	if !c.hasKey(name) {
		return SetResult{Row: name, Error: fmt.Sprintf("this scope has %d channels", c.nch)}
	}
	dir = choose(dir >= 0, 1, -1)
	menuKnob := name == "tdiv" || name == "adjust" || name == "horizpos"
	return c.remoteCall(name, func() SetResult {
		if why := c.remoteWaits(false, nomenu || menuKnob); why != "" {
			return SetResult{Row: name, Error: why}
		}
		if c.leaveKnob(name) { // as on the panel
			return SetResult{Row: name, Error: autosetRefusal}
		}
		if why := c.remoteWaits(true, false); why != "" {
			return SetResult{Row: name, Error: why}
		}
		c.resync()
		c.dispatch(name, dir, steps)
		return SetResult{OK: true, Row: name}
	})
}

// adjustOpensMenu: the Adjust push opens a menu on the LCD in this
// workspace: BUS's the byte picker while it decodes packets.
// TRLC-LINKS: REQ-DSO-213, REQ-DSO-220
func (c *Controller) adjustOpensMenu() bool {
	s := c.snap()
	return busPackets(&s.ui) && busDecoding(s)
}

// remoteWaits is why a remote's key or knob does not run now ("" runs it):
// Autoset sweeping (when the key waits for it), or a menu open on the LCD
// (with nomenu).
// TRLC-LINKS: REQ-DSO-162, REQ-DSO-220
func (c *Controller) remoteWaits(autoset, nomenu bool) string {
	if autoset && c.AutosetBusy() {
		return autosetRefusal
	}
	c.mu.Lock()
	menu := c.ui.menuUp(c.now())
	c.mu.Unlock()
	if nomenu && menu {
		return menuRefusal
	}
	return ""
}

// remoteAgain is RemoteAgain on the panel goroutine.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-218, REQ-DSO-220
func (c *Controller) remoteAgain() SetResult {
	c.mu.Lock()
	ws := c.ui.ws
	c.mu.Unlock()
	if c.leave(softkeys[ws]) { // as that key does
		return SetResult{Row: rowAgain, Error: errStillBusy.Error()}
	}
	defer c.afterInput()
	c.mu.Lock()
	stacking := c.stack != nil
	c.mu.Unlock()
	switch {
	case ws == wsview.Compare && stacking:
		c.stackCancel("", false)
	case ws == wsview.Compare:
		if err := c.stackStart(); err != nil {
			return SetResult{Row: rowAgain, Error: err.Error()} // the LCD's notice, word for word
		}
	default:
		c.nextView()
	}
	view := workspaceView(c.snap(), ws)
	c.remoteLine(rowAgain, "REMOTE  "+wsview.Names[ws]+" "+view)
	return SetResult{OK: true, Row: rowAgain, Value: view, Text: view}
}

// againNext is what the active workspace's key again shows next. The pane's
// own again line is not drawn while a menu covers it, so the remote reads
// this one.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-220
func (c *Controller) againNext(s *sv) string {
	switch s.ui.ws {
	case wsview.Bus:
		return busViewNext(&s.ui)
	case wsview.Spectrum:
		return viewName(nextSpecView(s.viewMode))
	case wsview.Measure:
		return choose(s.ui.measAll, labelStats, labelAllValues)
	case wsview.Compare:
		// the key's job: whether the trigger is stable enough is said when it
		// is pressed (a verdict that flickers with the signal would wake every
		// remote on every frame)
		return choose(s.stacking, labelCancelStack, "stack master")
	case wsview.Scope: // its key again toggles YT and XY (below)
	}
	return viewName(choose(s.viewMode == viewYT, viewXY, viewYT))
}

// TypeText applies text to the LCD's current context: the highlighted sheet
// row, the byte picker or the match editor.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-214
func (c *Controller) TypeText(text string) SetResult {
	res := SetResult{Error: errFault.Error()} // unless typeText returns
	if !c.onPanel(func() { res = c.typeText(text) }) {
		return SetResult{Error: "the panel is busy"}
	}
	return res
}

// setRow applies a value to a row through its setter (panel goroutine).
// remote marks a phone change: the LCD shows a REMOTE note.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) setRow(id string, value any, text string, remote bool) SetResult {
	r := rowByID[id]
	if r == nil || !rowShown(id, c.shape()) {
		return SetResult{Row: id, Error: fmt.Sprintf("no row %q", id)}
	}
	if err := c.makeWay(); err != nil {
		return SetResult{Row: id, Error: err.Error()}
	}
	s := c.snap()
	err := c.applyRow(r, s, value, text)
	defer c.afterInput()
	if err != nil {
		return SetResult{Row: id, Error: err.Error()}
	}
	s = c.snap()
	m := rowModel(s, r)
	if remote {
		c.remoteNote(r, m.Text)
	}
	return SetResult{OK: true, Row: id, Value: m.Value, Text: m.Text}
}

// applyRow sets a row from a raw value or typed text.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) applyRow(r *row, s *sv, value any, text string) error {
	switch r.kind {
	case wsview.Enum:
		if text != "" {
			v, err := r.parseEnum(s, text)
			if err != nil {
				return err
			}
			return r.setEnum(c, s, v)
		}
		switch v := value.(type) {
		case float64:
			if v != math.Trunc(v) {
				return fmt.Errorf("%s: %v is not an option", r.label, v)
			}
			return r.setEnum(c, s, int(v))
		case int:
			return r.setEnum(c, s, v)
		case bool:
			return r.setEnum(c, s, b2ic(v))
		case string:
			n, err := r.parseEnum(s, v)
			if err != nil {
				return err
			}
			return r.setEnum(c, s, n)
		}
		return fmt.Errorf("%s: give a value or text", r.label)
	case wsview.Number:
		if text == "" {
			switch v := value.(type) {
			case float64:
				return r.setNumber(c, s, v)
			case int:
				return r.setNumber(c, s, float64(v))
			case string:
				text = v
			default:
				return fmt.Errorf("%s: give a value or text", r.label)
			}
		}
		if r.id == rowI2CAddr && strings.EqualFold(strings.TrimSpace(text), "any") {
			return r.setNumber(c, s, -1)
		}
		if r.id == "trig.holdoff" && strings.EqualFold(strings.TrimSpace(text), "off") {
			return r.setNumber(c, s, 0)
		}
		v, err := parseNumber(text, r.unitFor(s))
		if err != nil {
			return fmt.Errorf("%s: %w", r.label, err)
		}
		return r.setNumber(c, s, v)
	case wsview.Bytes:
		if text == "" {
			t, ok := value.(string)
			if !ok {
				return fmt.Errorf("%s: give the bytes as hex like 55 AA, or \"text\"", r.label)
			}
			text = t
		}
		toks, err := parseMatchText(text)
		if err != nil {
			return err
		}
		return c.setMatchTokens(toks)
	case wsview.Action, wsview.Slot, wsview.Header: // no value to set (below)
	}
	return fmt.Errorf("%s is an action: use /api/sheets/action", r.label)
}

// runAction runs one of a row's actions (panel goroutine).
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) runAction(id, action string, remote bool) SetResult {
	r := rowByID[id]
	if r == nil || !rowShown(id, c.shape()) {
		return SetResult{Row: id, Error: fmt.Sprintf("no row %q", id)}
	}
	if err := c.makeWayFor(r); err != nil {
		return SetResult{Row: id, Error: err.Error()}
	}
	if r.kind == wsview.Number && r.presets != nil {
		return c.runPreset(r, action, remote)
	}
	if r.kind != wsview.Action && r.kind != wsview.Slot {
		return SetResult{Row: id, Error: r.label + " is a setting, not an action: use /api/sheets/set"}
	}
	s := c.snap()
	acts := r.acts(s)
	if remote && action == "" && len(acts) > 0 && acts[0].id == actReplace {
		return SetResult{Row: id, Error: r.label + ` holds a waveform: name the action "replace"`}
	}
	var a *act
	for i := range acts {
		if action == "" || strings.EqualFold(acts[i].id, action) || strings.EqualFold(acts[i].t, action) {
			a = &acts[i]
			break
		}
	}
	if a == nil {
		var ids []string
		for _, x := range acts {
			ids = append(ids, x.id)
		}
		return SetResult{Row: id, Error: fmt.Sprintf("%s has no action %q (%s)", r.label, action, strings.Join(ids, ", "))}
	}
	if a.dim {
		return SetResult{Row: id, Error: fmt.Sprintf("%s: %s is not available now", r.label, a.t)}
	}
	err := c.runApart(a.run)
	defer c.afterInput()
	if err != nil {
		return SetResult{Row: id, Error: err.Error()}
	}
	if remote {
		c.remoteNote(r, a.t)
	}
	m := rowModel(c.snap(), r)
	return SetResult{OK: true, Row: id, Text: m.Text}
}

// runPreset applies one of a number row's labelled values (panel
// goroutine), as its F-key on the sheet does: by label, the first when
// label is empty.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-220
func (c *Controller) runPreset(r *row, label string, remote bool) SetResult {
	s := c.snap()
	ps := r.presets(s)
	var p *preset
	for i := range ps {
		if label == "" || strings.EqualFold(ps[i].t, strings.TrimSpace(label)) {
			p = &ps[i]
			break
		}
	}
	if p == nil {
		var names []string
		for _, x := range ps {
			names = append(names, x.t)
		}
		return SetResult{Row: r.id, Error: fmt.Sprintf("%s has no preset %q (%s)", r.label, label, strings.Join(names, ", "))}
	}
	defer c.afterInput()
	var err error
	if p.run != nil {
		err = p.run(c)
	} else {
		err = r.setNumber(c, s, p.v)
	}
	if err != nil {
		return SetResult{Row: r.id, Error: err.Error()}
	}
	m := rowModel(c.snap(), r)
	if remote {
		c.remoteNote(r, m.Text)
	}
	return SetResult{OK: true, Row: r.id, Value: m.Value, Text: m.Text}
}

// remoteNote shows "REMOTE  TRIG level 1.25 V" on the LCD for a moment; a
// repeat on the same row within it only updates the text.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) remoteNote(r *row, text string) {
	c.remoteLine(r.id, "REMOTE  "+sheetTabs[rowTab[r.id]].name+" "+strings.ToLower(r.label)+" "+text)
}

// remoteLine shows a REMOTE line on the LCD for a moment; key names what
// it is about, so a repeat replaces it in place.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-220
func (c *Controller) remoteLine(key, line string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ui.remote, c.ui.remoteRow, c.ui.remoteUnt = line, key, c.now().Add(remoteNoteFor)
}

// typeText applies text to the LCD's current context (panel goroutine).
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-214
func (c *Controller) typeText(text string) SetResult {
	if err := c.makeWay(); err != nil {
		return SetResult{Error: err.Error()}
	}
	s := c.snap()
	u := &s.ui
	defer c.afterInput()
	switch {
	case u.wpick || u.open && u.sub == subPick:
		toks, err := parseMatchText(text)
		if err != nil {
			return SetResult{Error: err.Error()}
		}
		if len(toks) == 0 {
			return SetResult{Error: "no bytes: type hex like 55 AA, or \"text\""}
		}
		if err := c.setMatchTokens(toks); err != nil {
			return SetResult{Error: err.Error()}
		}
		c.pickCancel()
		if err := c.armSerial(); err != nil {
			return SetResult{Row: "bus.match", Error: err.Error()}
		}
		return SetResult{OK: true, Row: "bus.match", Value: strings.Join(toks, " "), Text: strings.Join(toks, " ")}
	case u.open && u.sub == subMatch:
		toks, err := parseMatchText(text)
		if err != nil {
			return SetResult{Error: err.Error()}
		}
		c.mu.Lock()
		c.kb.toks, c.kb.cur, c.kb.typing = toks, len(toks), false
		c.mu.Unlock()
		if err := c.matchOK(); err != nil {
			return SetResult{Error: err.Error()}
		}
		return SetResult{OK: true, Row: "bus.match", Value: strings.Join(toks, " "), Text: matchText(c.snap())}
	case u.open:
		r := curRow(u)
		if err := c.applyRow(r, s, nil, text); err != nil {
			return SetResult{Row: r.id, Error: err.Error()}
		}
		c.setAdjTarget(r)
		m := rowModel(c.snap(), r)
		return SetResult{OK: true, Row: r.id, Value: m.Value, Text: m.Text}
	}
	return SetResult{Error: "nothing to type into: open a sheet row, the byte picker or the match editor"}
}

// afterInput latches the lamps and publishes the snapshot after a change.
// TRLC-LINKS: REQ-DSO-211
func (c *Controller) afterInput() {
	c.mu.Lock()
	c.setupSameAt = time.Time{} // the input may have changed a saved setting
	c.mu.Unlock()
	c.sayReaders()
	c.pushLEDs()
	c.publish()
}

// measItemLabels names each readout as Display.MeasItems does ("1:pkpk"),
// made once: the display state is read every LCD frame.
var measItemLabels = func() (l [maxChans][]string) {
	for ch := range l {
		for _, p := range measParams {
			l[ch] = append(l[ch], string(rune('1'+ch))+":"+p.id)
		}
	}
	return l
}()
