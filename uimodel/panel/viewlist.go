// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"time"

	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The view list (REQ-DSO-211): BUS and SPECTRUM have four views each, so
// F2 and F3 pressed again open a short list, beside the F-keys, where F1..F4
// show the view named and F5 does the view's own action. A view is entered
// only when it is chosen: Stream starts no stream on the way to Visual. Menu
// closes the list, and it closes by itself when it is not used for a while,
// since F1..F5 are the workspaces' keys again without it. A remote's "again"
// and the touch layout, which shows its views as buttons, step the views
// (nextView) or show one (showView).

// viewListFor is how long the view list stays open unused.
const viewListFor = 10 * time.Second

// wsHasViewList reports whether the workspace's key again opens the view
// list: with two views (SCOPE, MEASURE) it shows the other one.
// TRLC-LINKS: REQ-DSO-211
func wsHasViewList(ws wsview.WS) bool { return ws == wsview.Bus || ws == wsview.Spectrum }

// listing reports whether the view list is open at time now.
// TRLC-LINKS: REQ-DSO-211
func (u *uiState) listing(now time.Time) bool {
	return u.vlist && !u.open && !u.wpick && u.confirm.kind == confirmNone && wsHasViewList(u.ws) && now.Before(u.vlistUnt)
}

// menuUp reports whether F1..F5 belong to a menu at time now: a sheet, the
// byte picker, the view list or the review before a write.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212, REQ-DSO-306
func (u *uiState) menuUp(now time.Time) bool {
	return u.open || u.wpick || u.listing(now) || u.confirm.kind != confirmNone
}

// openViewListLocked opens the workspace's view list (c.mu held).
// TRLC-LINKS: REQ-DSO-211
func (c *Controller) openViewListLocked() {
	c.closePickLocked()
	c.ui.vlist, c.ui.vlistUnt = true, c.now().Add(viewListFor)
}

// busViews and specViews are the F-key labels of the views, in their order.
var (
	busViews  = [4]string{labelPackets, "Eye diagram", labelStream, "Visual"}
	specViews = [4]int{viewFFT, viewSpectrogram, viewBode, viewSound}
)

// viewLabel is the view list's F-key label of workspace ws's view i.
// TRLC-LINKS: REQ-DSO-211
func viewLabel(ws wsview.WS, i int) string {
	if ws == wsview.Spectrum {
		return viewName(specViews[i])
	}
	return busViews[i]
}

// viewWay is how the keys lead to workspace ws's view of that name from any
// of its views, "F2 again, then F1": told from the view list, so an
// instruction names the keys that do it.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-213
func viewWay(ws wsview.WS, name string) string {
	for i := range 4 {
		if viewLabel(ws, i) == name {
			return join(wsKeys[ws], " again, then F", itoa(i+1))
		}
	}
	return join(wsKeys[ws], " again")
}

// wsViewIndex is the workspace's view now, as its view list counts.
// TRLC-LINKS: REQ-DSO-211
func wsViewIndex(s *sv) int {
	u := &s.ui
	switch u.ws {
	case wsview.Scope:
		return choose(s.viewMode == viewXY, 1, 0)
	case wsview.Bus:
		switch {
		case u.busEye:
			return 1
		case u.busStream:
			return 2
		case u.busVisual:
			return 3
		}
	case wsview.Spectrum:
		switch s.viewMode {
		case viewSpectrogram:
			return 1
		case viewBode:
			return 2
		case viewSound:
			return 3
		}
	case wsview.Measure:
		return choose(u.measAll, 1, 0)
	case wsview.Compare:
	}
	return 0
}

// wsViewLabels are the workspaces' views in the order of its view list.
var wsViewLabels = [wsview.Count][]string{
	{"Y-T", "X-Y"},
	{"Packets", "Eye", "Stream", "Visual"},
	{"FFT", "Waterfall", "Bode", "Sound"},
	{"Stats", "All values"},
	nil,
}

// viewKeys are the view list's F-keys: the views, the one shown selected,
// then the action of the view shown.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-213
func (c *Controller) viewKeys(s *sv) []fkey {
	cur := wsViewIndex(s)
	out := make([]fkey, 0, 5)
	for i := range 4 {
		k := fkey{label: viewLabel(s.ui.ws, i), sel: i == cur, run: func() error { c.chooseView(i); return nil }}
		if s.ui.ws == wsview.Bus && i == 2 && cur != 2 {
			k.value = "starts it"
		}
		out = append(out, k)
	}
	return append(out, c.viewAction(s))
}

// viewAction is the view list's F5: what the shown view offers beside the
// knobs' jobs.
// TRLC-LINKS: REQ-DSO-213, REQ-DSO-214, REQ-DSO-215, REQ-DSO-216
func (c *Controller) viewAction(s *sv) fkey {
	act := func(fn func()) func() error {
		return func() error { c.closeViewList(); fn(); return nil }
	}
	switch {
	case s.ui.ws == wsview.Spectrum && (s.viewMode == viewFFT || s.viewMode == viewSpectrogram):
		return fkey{label: "Delta", value: choose(s.ui.specRefSet, "off", "from the marker"), run: act(c.specDelta)}
	case s.ui.ws == wsview.Spectrum && s.viewMode == viewSound && s.absentWhy(featSound) == "":
		return fkey{label: "Tuner", value: "to C" + itoa(c.chOf(s.snd.Ch+1)+1), run: act(c.soundChannel)}
	case s.ui.ws == wsview.Spectrum:
		return fkey{}
	case s.ui.busEye:
		return fkey{label: "Clear eye", value: "fold again", run: act(c.eyeClear)}
	case busPackets(&s.ui) && busDecoding(s):
		return fkey{label: "Adjust", value: choose(s.ui.adj2, "each packet", "matches only"), run: act(c.adjustJobToggle)}
	}
	return fkey{}
}

// closeViewList closes the view list.
// TRLC-LINKS: REQ-DSO-211
func (c *Controller) closeViewList() {
	c.mu.Lock()
	c.ui.vlist = false
	c.mu.Unlock()
}

// chooseView is F1..F4 in the view list.
// TRLC-LINKS: REQ-DSO-211
func (c *Controller) chooseView(i int) {
	c.closeViewList()
	if i != wsViewIndex(c.snap()) {
		c.showView(i)
	}
}

// showView shows the workspace's view i, as its segmented control counts
// them, and starts or ends what the view needs.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-228
func (c *Controller) showView(i int) {
	c.mu.Lock()
	u := &c.ui
	ws := u.ws
	u.adj2, u.vlist = false, false // the view's Adjust starts on its first job
	again := viewsAgain
	var name string
	switch ws {
	case wsview.Scope:
		c.viewMode = choose(i == 1, viewXY, viewYT)
		u.views[ws] = c.viewMode
		name, again = viewName(c.viewMode), viewName(choose(i == 1, viewYT, viewXY))
	case wsview.Bus:
		u.busEye, u.busStream, u.busVisual = i == 1, i == 2, i == 3
		if i != 0 {
			c.closePickLocked()
		}
		name = busViewName(u)
	case wsview.Spectrum:
		c.viewMode = specViews[clampInt(i, 0, len(specViews)-1)]
		u.views[ws] = c.viewMode
		u.bodeIdx, u.bodeRef = -1, -1
		name = viewName(c.viewMode)
	case wsview.Measure:
		u.measAll = i == 1
		name, again = choose(u.measAll, labelAllValues, labelStats), choose(u.measAll, labelStats, labelAllValues)
	case wsview.Compare: // one view
		c.mu.Unlock()
		return
	}
	left := ws == wsview.Bus && !u.busEye
	c.railNoteLocked(wsview.Names[ws]+": "+name, "again: "+again)
	c.mu.Unlock()
	if left {
		c.endEyeRaw() // the packets want the live capture now, not the eye's raw record
	}
	if ws == wsview.Bus {
		c.syncStreamView()
	}
}

// viewsAgain is what F2 and F3 again do, on the rail label and at the tool
// line's end.
const viewsAgain = "choose a view"

// againText is a workspace key's next press at the tool line's end: the
// view list, or where there is none the view named; with the list open the
// key is one of its choices, and says which.
// TRLC-LINKS: REQ-DSO-211
func againText(s *sv, ws wsview.WS, next string) string {
	if s != nil && s.ui.listing(s.now) { // nil: the drawn test scenes
		return join(wsKeys[ws], ": ", viewLabel(ws, int(wsKeys[ws][1]-'1')))
	}
	if wsHasViewList(ws) {
		next = viewsAgain
	}
	return join(wsKeys[ws], " again: ", next)
}
