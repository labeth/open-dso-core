// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"

	"github.com/labeth/open-dso-core/uimodel"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// What a finger on the scope's glass does that is no setting and has no key: the
// tabs, the scope's own Undo, a packet's keys, the divider. A page has them as
// one more drawer, so that a scope whose touch screen fails is still worked in
// full.

// hdDrawScreen is that drawer, which the screen itself does not have.
const hdDrawScreen = "screen"

// The rows of the page's drawer of the screen.
const (
	hdRowWorkspace = "hd.workspace"
	hdRowSteps     = "hd.steps"
	hdRowErrors    = "hd.errors"
	hdRowPacket    = "hd.packet"
	hdRowDivider   = "hd.divider"
)

// hdDividerStep is how far a press moves the divider.
const hdDividerStep = 48

// hdScreenPage is what HDSwitches may have as well: that drawer. use runs on
// the panel's goroutine.
type hdScreenPage interface {
	screenDrawer() uimodel.Drawer
	useScreen(call *uimodel.DrawerCall) error
}

// screenDrawer is the drawer now, from what is on the screen.
// TRLC-LINKS: REQ-DSO-418
func (h *HD) screenDrawer() uimodel.Drawer {
	ws := h.workspace()
	h.mu.Lock()
	errs := h.pub.ErrorsOnly
	h.mu.Unlock()
	bus, list := "", ""
	if ws != touchui.Bus {
		bus = "Only in Bus"
		if ws != touchui.Measure {
			list = "Only in Bus and Measure"
		}
	}
	rows := []uimodel.DrawerControl{
		{Row: hdRowWorkspace, Kind: uimodel.DrawerChoice, Label: "Workspace", Options: []string{"Scope", "Bus", "FFT", "Measure", "Mask"}, On: int(ws) + 1},
		{Row: hdRowSteps, Kind: uimodel.DrawerAction, Label: "Changed at the scope", Options: []string{"Undo", "Redo"}},
		{Row: hdRowErrors, Kind: uimodel.DrawerChoice, Label: "Packets listed", Options: []string{"All", "Errors only"}, On: 1 + b2ic(errs), Off: bus},
		{Row: hdRowPacket, Kind: uimodel.DrawerAction, Label: "Chosen packet", Options: []string{"Previous", "Next", "Next like this", "Trigger on it", "Trigger on any error"}, Off: bus},
		{Row: hdRowDivider, Kind: uimodel.DrawerAction, Label: "Trace and list", Options: []string{"More trace", "More list"}, Off: list},
	}
	for i := range rows {
		rows[i].Slot = i + 1
	}
	return uimodel.Drawer{ID: hdDrawScreen, Title: "The scope's screen", Colour: "text-dim", Pages: []uimodel.DrawerPage{{Controls: rows}}}
}

// useScreen does what a finger would, and says why the scope refused.
// TRLC-LINKS: REQ-DSO-418
func (h *HD) useScreen(call *uimodel.DrawerCall) error {
	d := h.screenDrawer()
	rows := d.Pages[0].Controls
	if call.Page != 1 || call.Slot < 1 || call.Slot > len(rows) || rows[call.Slot-1].Row != call.Row {
		return errMoved
	}
	ct := &rows[call.Slot-1]
	want := uimodel.DrawerOpPress
	if ct.Kind == uimodel.DrawerChoice {
		want = uimodel.DrawerOpChoose
	}
	switch {
	case call.Op != want || call.N < 1 || call.N > len(ct.Options):
		return errMoved
	case ct.Off != "":
		return errors.New(ct.Off)
	}
	h.sync()
	h.breakDrag()
	h.u.Input()
	n := call.N
	switch ct.Row {
	case hdRowWorkspace:
		if ws := touchui.Workspace(n - 1); ws != h.workspace() { //nolint:gosec // G115: one of five
			h.tab(ws)
		}
	case hdRowSteps:
		if n == 1 {
			h.undo()
		} else {
			h.redo(1)
		}
	case hdRowErrors:
		if h.u.ErrorsOnly != (n == 2) {
			h.errorsOnly()
		}
	case hdRowPacket:
		h.packetKey(n)
	case hdRowDivider:
		h.moveDivider(choose(n == 1, hdDividerStep, -hdDividerStep))
	}
	h.rebase()
	h.done()
	if x := &h.u.notice; x.kind == HDRefusal && x.live(h.c.now()) {
		return errors.New(join(x.lines[0], choose(x.lines[1] == "", "", ": "), x.lines[1]))
	}
	return nil
}

// packetKey is button n of the chosen packet on the page.
// TRLC-LINKS: REQ-DSO-413, REQ-DSO-418
func (h *HD) packetKey(n int) {
	switch n {
	case 1, 2:
		h.navigate(2*n - 3)
		return
	case 3:
		h.nextLike()
		return
	}
	row, v := choose(n == 4, hdRowTrigger, hdRowFault), h.look()
	for i := range v.Bus.Actions {
		if ct := &v.Bus.Actions[i]; ct.Row == row {
			h.busAct(ct, h.u.cache.bus.match)
			return
		}
	}
	h.refuse(choose(n == 4, "No condition for it", "No error in this packet"), "Choose another packet")
}

// moveDivider moves the divider between trace and list down by dy.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-418
func (h *HD) moveDivider(dy int) {
	st := h.look().State
	st.SplitRow = max(touchui.LayoutOf(st).List.Min.Y+dy, 1)
	h.u.Split[st.Workspace] = touchui.LayoutOf(st).List.Min.Y
}
