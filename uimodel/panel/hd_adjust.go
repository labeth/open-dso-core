// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"time"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// Adjust and its push reach every control of an open drawer, so that nothing
// needs a finger: the push goes to the next control, and a turn changes a
// number or a choice, switches, opens, turns the page or does what a button
// does.

// hdAtRow begins HDState.Adjust when it is the place of a control on its page,
// from 1, and not a number's row.
const hdAtRow = "#"

// hdOnce is how long after an action the same turn does not repeat it.
const hdOnce = time.Second

// hdNoButton is the name of a button that is not to be had now.
const hdNoButton = "–"

// hdTurns reports whether Adjust can do something with control ct.
// TRLC-LINKS: REQ-DSO-408
func hdTurns(ct *touchui.Control) bool {
	if ct.Off != "" {
		return false
	}
	switch ct.Kind {
	case touchui.Stepper, touchui.Switch, touchui.Action, touchui.Remove, touchui.Link, touchui.More:
		return true
	case touchui.Choice:
		return len(ct.Options) > 1
	case touchui.Gauge, touchui.Text, touchui.Heading:
	}
	return false
}

// adjusted is the place of the control that Adjust stands on in the open
// drawer, -1 none.
// TRLC-LINKS: REQ-DSO-408
func adjusted(v *touchui.View) int {
	for i := range v.Drawer.Rows {
		if ct := &v.Drawer.Rows[i]; ct.Knob == touchui.Adjust && hdTurns(ct) {
			return i
		}
	}
	return -1
}

// adjust turns what Adjust's mark stands on.
// TRLC-LINKS: REQ-DSO-408
func (h *HD) adjust(n int) {
	v := h.look()
	if i := adjusted(v); i >= 0 {
		h.turn(i, n)
		return
	}
	switch ws := v.State.Workspace; {
	case v.Drawer.ID == "" && h.sweeps(): // it ends nothing that runs
		h.nothing(v)
	case v.Drawer.ID == hdDrawUndo && n < 0:
		h.undo()
	case v.Drawer.ID == hdDrawUndo:
		h.redo(1)
	case ws == touchui.Bus, ws == touchui.Measure, ws == touchui.FFT:
		h.navigate(n)
	case v.State.Zoom:
		h.nothing(v)
	case ws == touchui.Mask:
		h.stepRow(rowByID[hdRowTol], n)
	case h.cursorsOn():
		h.stepRow(rowByID[h.cursorRow()], n)
	default:
		h.nothing(v)
	}
}

// nothing says what a turn or a push of Adjust says where it has no value, or,
// for a push, no other one than it has.
// TRLC-LINKS: REQ-DSO-408, REQ-DSO-417
func (h *HD) nothing(v *touchui.View) {
	switch {
	case adjusted(v) >= 0, v.State.Workspace == touchui.Mask:
		h.refuse("Adjust has one value here", "Open a drawer for others")
	case v.State.Zoom:
		h.refuse("Adjust turns nothing here", "Zoom has the other knobs")
	default:
		h.refuse("Adjust turns nothing here", "Open a drawer or Cursors")
	}
}

// turn turns control i of the open drawer n places, h.v being on the screen.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func (h *HD) turn(i, n int) {
	ct := &h.v.Drawer.Rows[i]
	right := n > 0
	switch ct.Kind {
	case touchui.Stepper:
		h.stepShown(rowByID[ct.Row], n)
	case touchui.Choice:
		h.turnChoice(ct, i, n)
	case touchui.Switch:
		if right != (ct.On > 0) {
			h.switched(ct)
			return
		}
		h.say(HDChange, choose(ct.Label == "", "This", ct.Label), choose(right, "Is on already", "Is off already"))
	case touchui.More:
		h.turnPage(choose(right, 1, -1))
		h.u.Adjust = hdAtRow + itoa(len(h.look().Drawer.Rows)) // the page row is the last
	case touchui.Action, touchui.Remove, touchui.Link:
		now := h.c.now()
		if since := now.Sub(h.ranAt); since >= 0 && since < hdOnce { // still the same turn
			h.ranAt = now
			return
		}
		k := 0
		if len(ct.Options) > 1 && ct.Kind != touchui.Link {
			k = choose(right, len(ct.Options)-1, 0)
		} else if !right {
			h.say(HDChange, ct.Label, hdRight(ct))
			return
		}
		h.ranAt = now
		switch {
		case ct.Kind == touchui.Link:
			h.follow(ct.Row)
		case !ct.Has(k):
			h.refuse(choose(ct.Options[k] == "", ct.Label, ct.Options[k]), "Not to be had now")
		default:
			h.act(ct.Row, k)
		}
	case touchui.Gauge, touchui.Text, touchui.Heading:
	}
}

// turnChoice turns choice ct, number i of its page. The names of a list drawer
// go on over its pages; the drawer stays, as another turn may follow.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408, REQ-DSO-412
func (h *HD) turnChoice(ct *touchui.Control, i, n int) {
	switch ct.Row {
	case hdWhichRef, hdRefDrawn, hdReadChan, hdRowEdge, hdWhichSetup:
		k := clampInt(ct.On-1+n, 0, len(ct.Options)-1)
		h.choice(ct, k)
		h.u.Adjust = hdAtRow + itoa(i+1)
		return
	}
	r := rowByID[ct.Row]
	h.stepRow(r, n)
	if h.u.Drawer == ct.Row {
		h.with(func(f *hdFill) { h.u.Page = f.pageOf(r) })
	}
}

// pageOf is the page of list drawer r that has its chosen name.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func (h *hdFill) pageOf(r *row) int {
	at := 0
	for i, v := range h.opts(r, false).vals {
		if v == h.choiceOf(r) {
			at = i
		}
	}
	return at/hdListLen + 1
}

// adjustPush gives Adjust the next control of the drawer, round its end.
// TRLC-LINKS: REQ-DSO-408
func (h *HD) adjustPush() {
	v := h.look()
	rows := v.Drawer.Rows
	at, next := adjusted(v), -1
	for k := 1; k <= len(rows) && next < 0 && h.u.Pad == nil; k++ {
		if i := (at + k) % len(rows); i != at && hdTurns(&rows[i]) {
			next = i
		}
	}
	switch ws := v.State.Workspace; {
	case next >= 0:
		h.stand(next)
	case ws == touchui.Bus, ws == touchui.Measure, ws == touchui.FFT:
		h.navigate(1)
	case ws == touchui.Scope && !v.State.Zoom && h.cursorsOn():
		h.chooseCursor(1 - h.cursor())
	default:
		h.nothing(v)
	}
}

// stand puts Adjust on control i of the open drawer and says what a turn does.
// TRLC-LINKS: REQ-DSO-408, REQ-DSO-417
func (h *HD) stand(i int) {
	ct := &h.v.Drawer.Rows[i]
	if ct.Kind == touchui.Stepper {
		h.give(ct.Row, ct.Label)
		return
	}
	h.u.Adjust = hdAtRow + itoa(i+1)
	switch ct.Kind { //nolint:exhaustive // default: a choice, which has a name or is the whole drawer
	case touchui.Switch:
		h.say(HDChange, choose(ct.Label == "", "This switch", ct.Label), "Left off, right on")
	case touchui.Action, touchui.Remove:
		if n := len(ct.Options); n > 1 {
			h.say(HDChange, join("Left: ", choose(ct.Has(0), ct.Options[0], hdNoButton)), join("Right: ", choose(ct.Has(n-1), ct.Options[n-1], hdNoButton)))
			return
		}
		h.say(HDChange, choose(ct.Label == "" && len(ct.Options) > 0, "This button", ct.Label), hdRight(ct))
	case touchui.Link:
		h.say(HDChange, ct.Label, hdRight(ct))
	case touchui.More:
		h.say(HDChange, "Adjust turns", "The page")
	default:
		h.say(HDChange, "Adjust turns", choose(ct.Label == "", h.v.Drawer.Title, ct.Label))
	}
}

// hdRight says what a turn to the right does.
// TRLC-LINKS: REQ-DSO-417
func hdRight(ct *touchui.Control) string {
	if ct.Kind == touchui.Link {
		return "Turn right to open it"
	}
	return "Turn right to do it"
}

// give marks row id as the one Adjust turns.
// TRLC-LINKS: REQ-DSO-408
func (h *HD) give(id, label string) {
	h.u.Adjust = id
	if id == rowCursA || id == rowCursB {
		h.chooseCursor(b2ic(id == rowCursB))
	}
	h.say(HDChange, "Adjust turns", label)
}

// skipsAuto is the choice at place i of the protocols, or the one after it in
// the way of the turn where that is Auto: a knob that goes by does not begin a
// search.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func skipsAuto(r *row, vals []int, i, n int) int {
	if r.id != hdRowProto || vals[i] != framecalc.ProtoAuto {
		return i
	}
	return clampInt(i+choose(n < 0, -1, 1), 0, len(vals)-1)
}
