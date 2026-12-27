// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// Settings sheets (REQ-DSO-212): full screen, every option written out.
// S/DIV turns the tab, Adjust moves the row, F1..F5 pick the highlighted
// row's choices, Position changes the row directly. The Adjust push edits the
// row: Adjust then changes it, F1 cancels (the value it had comes back), F4
// is its factory value and F5 is done.
// Menu On/Off and the dedicated keys open and close them; the key that
// opened a tab closes it. Actions run only from their labelled F-key.

// keyTabs are the dedicated keys that open a tab.
var keyTabs = map[string]int{
	"trigmenu": tabTrig, "ch1": tabCh1, "ch2": tabCh2, "ch3": tabCh3, "ch4": tabCh4, "horizmenu": tabTime, "acquire": tabAcq,
	"display": tabView, "measure": tabMeas, "cursors": tabCurs, keyMath: tabCmp, "ref": tabCmp,
	"utility": tabBus, "saverecall": tabFile, "help": tabSys,
}

// keyRows are the keys that open their tab on a fixed row.
var keyRows = map[string]string{keyMath: "cmp.math", "ref": "cmp.store_a", "help": "sys.help"}

// keyNames are the printed names of the keys, for the hint line.
var keyNames = map[string]string{keyMath: "Math", "ref": "Ref", "help": "Help"}

// tabOrder is a workspace's sheet tab order on a scope of nch channels:
// its own tabs, then the rest; own is how many are its own.
// TRLC-LINKS: REQ-DSO-212
func tabOrder(ws wsview.WS, nch int) (order []int, own int) {
	out := make([]int, 0, numTabs)
	for _, id := range wsDefs[ws].tabs {
		if ti := tabIndex(id); tabShown(ti, nch) {
			out = append(out, ti)
		}
	}
	own = len(out)
	for i := range numTabs {
		if !tabShown(i, nch) {
			continue
		}
		mine := false
		for _, o := range out {
			mine = mine || o == i
		}
		if !mine {
			out = append(out, i)
		}
	}
	return out, own
}

// fkey is one F-key choice of a menu.
type fkey struct {
	label, value string
	sel, dim     bool
	run          func() error
	row          bool // a row's value changed: SCOPE's Adjust then tunes it
}

// leaveModesLocked ends an edit or a sub-mode (c.mu held).
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) leaveModesLocked() {
	c.ui.edit = false
	if c.ui.sub == subPick {
		c.toastLocked(pickCancelled, noticeFor)
	}
	if c.ui.sub != subNone {
		c.ui.sub = subNone
		c.kb.open = false
		if !c.ui.wpick {
			c.ui.pick = pickState{}
		}
	}
}

// closePickLocked closes the workspace byte picker unused, with a notice
// that it is cancelled (c.mu held).
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) closePickLocked() {
	if c.ui.wpick {
		c.toastLocked(pickCancelled, noticeFor)
	}
	c.ui.wpick = false
	c.ui.pick = pickState{}
}

// closeSheetLocked closes the sheet, remembering the tab for this workspace.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) closeSheetLocked() {
	if c.ui.open {
		c.ui.wsTab[c.ui.ws] = c.ui.tab
	}
	c.ui.open, c.ui.via = false, ""
	c.leaveModesLocked()
}

// openSheetLocked opens tab ti (c.mu held).
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) openSheetLocked(ti int, via string) {
	c.closePickLocked()
	c.leaveModesLocked()
	c.ui.adj2, c.ui.vlist = false, false // Adjust is back on its first job when the sheet closes
	c.ui.open, c.ui.tab, c.ui.via = true, ti, via
}

// openWsSheetLocked is Menu On/Off: this workspace's sheet where it was left
// here, the first time on the workspace's own first tab.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) openWsSheetLocked() {
	ti := c.ui.wsTab[c.ui.ws]
	if ti < 0 || ti >= numTabs {
		ti = tabIndex(wsDefs[c.ui.ws].tabs[0])
	}
	c.openSheetLocked(ti, "menu")
}

// keyTab is a dedicated key: open its tab, or close it when it is showing.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) keyTab(key string) {
	ti, ok := keyTabs[key]
	if !ok {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ui.open && c.ui.tab == ti && (keyRows[key] == "" || c.ui.via == key) {
		c.closeSheetLocked()
		return
	}
	c.openSheetLocked(ti, key)
	if id := keyRows[key]; id != "" {
		c.ui.rowAt[ti] = rowIndex(id, c.shape())
	}
}

// chanKey is the 1 or 2 key: it switches the channel on or off, a notice
// saying which (and where the trigger went, when the channel switched off
// was its source), and leaves any sheet as it is. The V/DIV push opens the
// channel's tab (chanMenu).
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-300
func (c *Controller) chanKey(ch int) {
	c.mu.Lock()
	on := !c.chDisp[ch]
	c.mu.Unlock()
	c.sayChan(ch, on, c.switchChan(ch, on))
}

// sayChan is the notice of a channel switched on or off and what went with
// it (switchChan's notes).
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-300
func (c *Controller) sayChan(ch int, on bool, notes []string) {
	note := fmt.Sprintf("CH%d %s", ch+1, choose(on, "on", "off"))
	t := strings.Join(append([]string{note}, notes...), ", ")
	c.toast(t, choose(len(notes) == 0, noticeFor, readersFor))
	if len(notes) > 0 {
		c.sayWent(t)
	}
}

// chanMenu is the V/DIV push: the channel's tab (coupling, probe, offset,
// the channel on or off); on that tab it closes the sheet.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) chanMenu(ch int) {
	c.mu.Lock()
	c.closePickLocked()
	c.mu.Unlock()
	c.keyTab(fmt.Sprintf("ch%d", ch+1))
}

// curRow is the sheet's highlighted row.
// TRLC-LINKS: REQ-DSO-212
func curRow(u *uiState) *row {
	rows := tabRows(u.tab, u.shape())
	return rows[clampInt(u.rowAt[u.tab], 0, len(rows)-1)]
}

// sheetKeys are the F-key choices of the open sheet (or its sub-mode).
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) sheetKeys(s *sv) (string, []fkey) {
	u := &s.ui
	switch u.sub {
	case subMatch:
		return "MATCH EDITOR", c.matchKeys()
	case subPick:
		return "PICK BYTES", c.pickKeys(s)
	}
	r := curRow(u)
	title := strings.ToUpper(r.label)
	if u.edit {
		return "EDIT " + title, c.editKeys(s, r)
	}
	return title, c.rowKeys(s, r)
}

// openEdit begins editing row r, keeping its value for Cancel.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) openEdit(s *sv, r *row) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ui.edit, c.ui.digits = true, digitEdit{}
	switch r.kind { //nolint:exhaustive // only these are edited
	case wsview.Enum:
		c.ui.editWas = float64(r.get(s))
	case wsview.Number:
		c.ui.editWas = r.val(s)
		if r.byDigits() {
			c.ui.digits = newDigits(s, r, c.ui.editWas)
		}
	}
}

// endEdit ends editing the row.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) endEdit() {
	c.mu.Lock()
	c.ui.edit = false
	c.mu.Unlock()
}

// editKeys are the F-keys while a row is edited: Cancel, a larger and a
// finer digit of a number, its factory value, Done.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) editKeys(s *sv, r *row) []fkey {
	was := s.ui.editWas
	old := ""
	if r.kind == wsview.Number {
		old = r.format(s, was)
	} else {
		for _, o := range r.options(s) {
			if o.v == int(was) {
				old = o.t
			}
		}
	}
	cancel := func() error {
		c.endEdit()
		var err error
		if r.kind == wsview.Number {
			err = r.setN(c, was) // as it stood: a width never set is 0, outside what can be typed
		} else if r.get(c.snap()) != int(was) {
			err = r.setEnum(c, c.snap(), int(was))
		}
		if err == nil {
			c.toast("Cancelled: "+r.label+" as it was", noticeFor)
		}
		return err
	}
	out := []fkey{
		{label: labelCancel, value: "back to " + old, run: cancel},
		{},
		{},
		{},
		{label: labelDone, value: r.valueText(s), run: func() error { c.endEdit(); c.setAdjTarget(r); return nil }},
	}
	if d := digitsNow(s, r); d.on {
		move := func(n int) func() error { return func() error { c.digitMove(n, false); return nil } }
		if d.at < d.top {
			out[1] = fkey{label: "Larger", value: "digit " + digitText(s, r, d.at+1), run: move(-1)}
		}
		if d.at > d.fine {
			out[2] = fkey{label: "Finer", value: "digit " + digitText(s, r, d.at-1), run: move(1)}
		}
	}
	if r.def != nil {
		out[3] = fkey{label: "Default", value: "factory value", run: func() error {
			if err := r.def(c); err != nil {
				return err
			}
			c.setAdjTarget(r)
			c.toast(r.label+": default", 900*time.Millisecond)
			return nil
		}}
	}
	return out
}

// rowKeys are a row's F-key choices: options, Down/Up and presets, actions,
// the match entry, or a slot's Save and Recall.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) rowKeys(s *sv, r *row) []fkey {
	out := make([]fkey, 0, 5) // the five F-keys
	switch r.kind {
	case wsview.Enum:
		cur := r.get(s)
		for _, o := range r.quickOpts(s) {
			out = append(out, fkey{label: o.t, sel: o.v == cur, run: func() error { return r.setEnum(c, c.snap(), o.v) }})
		}
	case wsview.Number:
		out = append(out, fkey{label: "Down", value: "one step", row: true, run: func() error { return r.stepN(c, -1) }},
			fkey{label: "Up", value: "one step", row: true, run: func() error { return r.stepN(c, 1) }})
		if r.presets != nil {
			v := r.val(s)
			for _, p := range r.presets(s) {
				if len(out) >= 5 {
					break
				}
				k := fkey{label: p.t, row: true}
				if p.run != nil {
					k.run = func() error { return p.run(c) }
				} else {
					k.sel = math.Abs(v-p.v) <= 1e-12+1e-9*math.Abs(p.v)
					k.run = func() error { return r.setNumber(c, c.snap(), p.v) }
				}
				out = append(out, k)
			}
		}
	case wsview.Action, wsview.Slot:
		for _, a := range r.acts(s) {
			if len(out) >= 5 {
				break
			}
			k := fkey{label: a.t, dim: a.dim, run: func() error { return a.run(c) }}
			switch {
			case c.undoOn(a.undo):
				k.label, k.value, k.dim = labelUndo, "as before", false
			case r.kind == wsview.Slot:
				k.value = c.slotKeyValue(a.id, r.slot, s.slotUsed[r.slot])
			}
			out = append(out, k)
		}
	case wsview.Bytes:
		out = append(out,
			fkey{label: "Edit bytes", value: "keyboard", run: func() error { c.openMatchSub(); return nil }},
			fkey{label: "From screen", value: "pick decoded", run: func() error { return c.openPickSub() }},
			fkey{label: "Any byte", value: "clear match", run: func() error { return c.chooseMatch(nil) }})
		if s.decLayer != "" { // the selected packet's transaction, as its layer names it
			out = append(out, fkey{label: "From layer", value: "selected packet", run: c.matchFromLayer})
		}
	case wsview.Header: // no keys
	}
	return out
}

// sheetPressF is F1..F5 with a sheet open: the choice beside the key.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) sheetPressF(i int) {
	s := c.snap()
	_, keys := c.sheetKeys(s)
	if i >= len(keys) || keys[i].run == nil {
		c.noKeyHere(i)
		return
	}
	k := keys[i]
	r := curRow(&s.ui)
	leaves := s.ui.edit && (k.label == labelCancel || k.label == labelDone) // an edit is left also on a row unused since it began
	if k.label != labelUndo && !leaves && c.unusedRow(s, r) {
		return
	}
	c.mu.Lock()
	if s.ui.sub == subNone {
		c.ui.flashRow, c.ui.flashI, c.ui.flashUntil = r.id, i, c.now().Add(350*time.Millisecond)
	}
	c.mu.Unlock()
	if s.ui.sub == subNone && r.kind != wsview.Bytes && k.label != labelDone { // these open an editor, or end one
		if err := c.makeWayFor(r); err != nil {
			c.toast(err.Error(), 2000*time.Millisecond)
			return
		}
	}
	if err := k.run(); err != nil {
		c.toast(err.Error(), 2000*time.Millisecond)
		return
	}
	if k.dim && s.ui.sub == subNone && (r.kind == wsview.Action || r.kind == wsview.Slot) {
		// a choice drawn dim that had nothing to do says so, as the web's
		// refusal of it does
		c.toast(fmt.Sprintf("%s: %s is not available now", r.label, k.label), 1500*time.Millisecond)
		return
	}
	if k.row && s.ui.sub == subNone {
		c.setAdjTarget(r)
	}
}

// unusedRow answers a key or knob on row r, which the settings now leave
// unused and the sheet draws dim: it changes nothing, and says what the row
// needs, as the sheet's side does. A Source key changed the edge trigger's
// channel behind a serial trigger, unseen until the type was set back.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-212
func (c *Controller) unusedRow(s *sv, r *row) bool {
	if s.ui.sub != subNone || r.early || r.relevant(s) || r.kind == wsview.Header {
		return false
	}
	why := rowModel(s, r).Why
	c.toast(join(r.label, " is not in use: needs ", choose(why == "", "another setting", why)), 2000*time.Millisecond)
	return true
}

// noKeyHere says that F-key i has no choice beside it now: a press is never
// left unanswered.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) noKeyHere(i int) {
	c.toast(fmt.Sprintf("F%d has no choice here", i+1), 1000*time.Millisecond)
}

// setAdjTarget makes a number row SCOPE's Adjust target (the last value set).
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-213
func (c *Controller) setAdjTarget(r *row) {
	if r.kind != wsview.Number || (r.id == cursorRowID(0) || r.id == cursorRowID(1)) {
		return // the cursors are Adjust's while they are on: they are no last value
	}
	c.mu.Lock()
	c.ui.adj, c.ui.adjSetT = r.id, c.now()
	c.mu.Unlock()
}

// sheetTurnTab is S/DIV with a sheet open: the previous or next tab.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) sheetTurnTab(dir int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.leaveModesLocked()
	order, _ := tabOrder(c.ui.ws, c.nch)
	i := 0
	for k, t := range order {
		if t == c.ui.tab {
			i = k
		}
	}
	c.ui.tab, c.ui.via = order[((i+dir)%len(order)+len(order))%len(order)], ""
}

// sheetAdjust is the Adjust knob with a sheet open: the row (wrapping), the
// value while editing, or the sub-mode's cursor.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) sheetAdjust(dir, steps int) {
	c.mu.Lock()
	sub, edit := c.ui.sub, c.ui.edit
	if sub == subNone && !edit {
		c.mu.Unlock()
		c.sheetRowMove(dir * steps)
		return
	}
	c.mu.Unlock()
	switch sub {
	case subMatch:
		c.matchMoveKey(dir * min(steps, 16))
	case subPick:
		c.pickMove(dir * steps)
	default:
		if s := c.snap(); s.ui.digits.on && s.ui.edit {
			r := curRow(&s.ui)
			if c.unusedRow(s, r) {
				return
			}
			if err := c.digitTurn(s, r, dir*max(steps, 1)); err != nil {
				c.toast(err.Error(), 2000*time.Millisecond)
			}
			c.setAdjTarget(r)
			return
		}
		c.sheetValueTurn(dir, steps)
	}
}

// sheetPosition is Position < > with a sheet open: change the row directly
// (the sub-mode: its other cursor).
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) sheetPosition(dir, steps int) {
	c.mu.Lock()
	sub := c.ui.sub
	c.mu.Unlock()
	switch sub {
	case subMatch:
		c.matchMoveCursor(dir * steps)
	case subPick:
		c.pickMove(dir * steps)
	default:
		if s := c.snap(); s.ui.edit && s.ui.digits.on { // along the digits: clockwise finer
			c.digitMove(dir*steps, false)
			return
		}
		c.sheetValueTurn(dir, steps)
	}
}

// sheetRowMove moves the row cursor n rows on, round the ends, over the rows
// that are not drawn.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) sheetRowMove(n int) {
	s := c.snap()
	rows := tabRows(s.ui.tab, s.shape())
	at := clampInt(s.ui.rowAt[s.ui.tab], 0, len(rows)-1)
	shown, k := make([]int, 0, len(rows)), 0
	for i, r := range rows {
		if i == at {
			k = len(shown)
		}
		if i == at || !r.hidden(s) {
			shown = append(shown, i)
		}
	}
	m := len(shown)
	c.mu.Lock()
	c.ui.rowAt[s.ui.tab] = shown[((k+n)%m+m)%m]
	c.mu.Unlock()
}

// sheetValueTurn steps the highlighted row: as many options on or back as
// the knob clicked, or the value by its steps.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) sheetValueTurn(dir, steps int) {
	s := c.snap()
	r := curRow(&s.ui)
	if c.unusedRow(s, r) {
		return
	}
	var err error
	switch r.kind { //nolint:exhaustive // default: every other row runs from its F-keys
	case wsview.Enum:
		o := r.options(s)
		i := r.optIndex(s)
		j := clampInt(max(i, 0)+dir*max(steps, 1), 0, len(o)-1)
		if i < 0 && dir < 0 {
			j = 0
		}
		if len(o) > 0 {
			j = pastUnfit(j, dir, len(o), func(k int) bool { return o[k].t == noPeakHere })
		}
		if j != i {
			err = r.setEnum(c, s, o[j].v)
		}
	case wsview.Number:
		err = r.stepN(c, dir*max(steps, 1))
		c.setAdjTarget(r)
	case wsview.Bytes:
		c.toast("Match bytes: F1 edit, F2 from screen", 1200*time.Millisecond)
	default:
		c.toast("Press an F-key to run this", 1200*time.Millisecond)
	}
	if err != nil {
		c.toast(err.Error(), 2000*time.Millisecond)
	}
}

// sheetAdjustPush is the Adjust push with a sheet open: edit / done; the
// match editor on Match bytes; picking bytes, trigger on the highlighted
// one; actions only explain (they run from F-keys).
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) sheetAdjustPush() {
	c.mu.Lock()
	sub := c.ui.sub
	c.mu.Unlock()
	switch sub {
	case subMatch:
		c.matchTypeKey()
		return
	case subPick:
		c.pickUseKey()
		return
	}
	s := c.snap()
	r := curRow(&s.ui)
	if c.unusedRow(s, r) {
		c.endEdit() // of a row unused since it began
		return
	}
	switch r.kind { //nolint:exhaustive // default: a value row toggles editing
	case wsview.Action, wsview.Slot:
		c.toast("Nothing to edit: run it with the F-key beside its name", 1500*time.Millisecond)
	case wsview.Bytes:
		c.openMatchSub()
	default:
		switch {
		case s.ui.edit && s.ui.digits.on:
			c.digitMove(1, true)
			return
		case s.ui.edit:
			c.endEdit()
			return
		}
		c.openEdit(s, r)
	}
}

// slotKeyValue is the small line under a setup slot's Save or Recall key:
// what it does to a slot that is used or not.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) slotKeyValue(id string, slot int, used bool) string {
	switch id {
	case "save":
		return choose(used, "overwrite", "store here")
	case "recall":
		if !used {
			return "empty"
		}
		if w := c.slotWorkspace(slot); w >= 0 {
			return "into " + wsview.Names[w]
		}
		return "restore"
	}
	return ""
}
