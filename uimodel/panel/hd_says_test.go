// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// Everything the renderer draws that looks like a key is one, and does what it
// says: in every workspace, plain, in Focus, zoomed, and on every page of every
// drawer, each button of the picture is tapped where the finger finds it, and
// the next picture is compared with the words on the button.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-417
func TestHDWhatIsDrawnDoesWhatItSays(t *testing.T) {
	for ws := touchui.Scope; ws <= touchui.Mask; ws++ {
		t.Run(fmt.Sprintf("workspace %d", ws), func(t *testing.T) {
			t.Parallel()
			r := newHDHand(t)
			r.paint, r.page = &render.HD{}, render.NewImage32(&render.Metrics1024x600, hal.XRGB8888)
			r.h.enter(ws)
			plain := r.bench("")
			tried := r.sayings("plain")
			r.h.focus(true)
			r.h.done()
			tried += r.sayings("Focus")
			r.back(&plain)
			r.h.setRow(rowByID[hdRowZoom], 5)
			r.h.setRow(rowByID[hdRowCursors], 1)
			r.h.setRow(rowByID[hdRowMath], 2)
			r.h.act("cmp.store_a", 0)
			tried += r.sayings("zoomed, with cursors, maths and a reference")
			r.back(&plain)
			for id, def := range hdDrawerDefs {
				for p := range max(len(def.pages), 1) {
					r.open(id, p+1)
					if r.draw().Drawer.ID == id {
						tried += r.sayings(fmt.Sprintf("%s page %d", id, p+1))
					}
					r.back(&plain)
				}
			}
			t.Logf("%d taps", tried)
		})
	}
}

// sayings taps every button of the picture.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-417
func (r *hdHand) sayings(name string) (tried int) {
	r.t.Helper()
	r.draw()
	b := r.bench(name)
	seen := map[string]bool{}
	for _, x := range slices.Clone(r.h.shown.targets) {
		if seen[x.ID] || x.Area != gesture.Button || x.ID == touchui.TargetNotice {
			continue
		}
		seen[x.ID] = true
		if r.slow("tap "+x.ID) != "" {
			continue
		}
		r.clearHistory()
		r.back(&b)
		r.clearHistory()
		r.draw()
		if _, ok := r.find(x.ID); !ok {
			r.t.Errorf("%s: %s is drawn and no finger finds it", name, x.ID)
			continue
		}
		var was touchui.View
		was.State, was.Drawer, was.Run, was.Selected, was.Factor, was.Notice = r.v.State, r.v.Drawer, r.v.Run, r.v.Selected, r.v.Factor, r.v.Notice
		was.Drawer.Rows = slices.Clone(r.v.Drawer.Rows)
		for i := range was.Drawer.Rows {
			was.Drawer.Rows[i].Options = slices.Clone(was.Drawer.Rows[i].Options)
			was.Drawer.Rows[i].Label = strings.Clone(was.Drawer.Rows[i].Label)
		}
		was.Drawer.ID, was.Drawer.Title = strings.Clone(was.Drawer.ID), strings.Clone(was.Drawer.Title)
		r.tap(x.ID)
		r.work()
		if s := hdSaidSo(x.ID, &was, r.draw()); s != "" {
			r.t.Errorf("%s: a tap on %s: %s; the notice: %s", name, x.ID, s, r.says())
		}
		tried++
	}
	r.back(&b)
	r.clearHistory()
	return tried
}

// hdSaidSo is why picture now is not what the button promised in picture was.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-417
func hdSaidSo(id string, was, now *touchui.View) string {
	opens := func(d string) string {
		if was.State.Focus && strings.HasPrefix(now.Notice.Line1, "Leave Focus") {
			return ""
		}
		if was.Drawer.ID == d {
			d = "" // the key of the open one closes it
		}
		if now.Drawer.ID != d {
			return fmt.Sprintf("drawer %q, want %q", now.Drawer.ID, d)
		}
		return ""
	}
	if n := slices.Index(touchui.TargetsDock[:maxChans], id); n >= 0 {
		return hdChannelSaid(n, hdChanDrawers[n], was, now, opens)
	}
	if n := slices.Index(touchui.TargetsReadings[:], id); n >= 0 {
		return hdChannelSaid(n, hdReadDrawers[n], was, now, opens)
	}
	if n := slices.Index(touchui.TargetsHead[:touchui.HeadRun], id); n >= 0 {
		switch {
		case int(now.State.Workspace) != n:
			return fmt.Sprintf("workspace %d", now.State.Workspace)
		case int(was.State.Workspace) == n && now.Drawer.ID == was.Drawer.ID && now.Notice.Line1 == "":
			return "the workspace's own drawer stays as it was"
		}
		return ""
	}
	if verb, row, k, ok := hdPart(id); ok {
		return hdRowSaid(verb, row, k, was, now)
	}
	if _, ok := hdNth(id, "act."); ok { // the walk has them, as below
		return ""
	}
	switch id {
	case touchui.TargetRun:
		if now.Run.State == was.Run.State {
			return "still " + now.Run.Note
		}
	case touchui.TargetTrigger, touchui.TargetTime, touchui.TargetMemory:
		return opens(map[string]string{touchui.TargetTrigger: hdDrawTrigger, touchui.TargetTime: hdDrawTime, touchui.TargetMemory: hdDrawAcquire}[id])
	case touchui.TargetTools:
		return opens(hdDrawTools)
	case touchui.TargetLeave:
		if now.State.Focus {
			return "still in Focus"
		}
	case touchui.TargetClose:
		if now.Drawer.ID == was.Drawer.ID {
			return "the drawer is open"
		}
	case touchui.TargetCut:
		if now.State.Panned == was.State.Panned {
			return "the plot has not moved"
		}
	case touchui.TargetLess, touchui.TargetMore:
		if (now.Factor.V > was.Factor.V) != (id == touchui.TargetMore) {
			return fmt.Sprintf("factor %g to %g", was.Factor.V, now.Factor.V)
		}
	case touchui.TargetOff:
		if now.State.Zoom {
			return "still zoomed"
		}
	case touchui.TargetFirst:
		if now.Run.Word != "Auto setup" {
			return "no Auto setup"
		}
	case touchui.TargetUndo, touchui.TargetPicture, touchui.TargetErrors, touchui.TargetExtra:
		// the walk (TestHDEveryInputInEveryState) sees that they answer
	default:
		return "a button this test does not know"
	}
	return ""
}

// hdChannelSaid is hdSaidSo for a channel's cell or its readings.
// TRLC-LINKS: REQ-DSO-401
func hdChannelSaid(n int, drawer string, was, now *touchui.View, opens func(string) string) string {
	switch {
	case !now.State.On[n]:
		return "the channel is off"
	case now.Selected != n && !(now.State.Workspace == touchui.Mask && strings.Contains(now.Notice.Line1, "tested")):
		return fmt.Sprintf("channel %d is selected", now.Selected+1)
	case was.State.On[n] && was.Selected == n:
		return opens(drawer)
	}
	return ""
}

// hdRowSaid is hdSaidSo for a drawer's row.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-417
func hdRowSaid(verb string, n, k int, was, now *touchui.View) string {
	if n >= len(was.Drawer.Rows) {
		return "no such row"
	}
	ct := &was.Drawer.Rows[n]
	refused := now.Notice.Refusal || ct.Off != ""
	var same *touchui.Control
	for i := range now.Drawer.Rows {
		if c := &now.Drawer.Rows[i]; now.Drawer.ID == was.Drawer.ID && c.Row == ct.Row && c.Label == ct.Label && (c.Row != "" || i == n) {
			same = c
		}
	}
	named := func() string {
		said := strings.ToLower(now.Notice.Line1 + " " + now.Notice.Line2)
		for _, w := range strings.FieldsFunc(strings.ToLower(ct.Label), func(c rune) bool { return c == ' ' || c == ',' }) {
			if len(w) > 2 && w != "the" && strings.Contains(said, w) || w == strings.ToLower(ct.Label) && strings.Contains(said, w) {
				return ""
			}
		}
		if refused {
			return ""
		}
		return fmt.Sprintf("%q is changed, the notice does not say so", ct.Label)
	}
	switch {
	case ct.Kind == touchui.More:
		if now.Drawer.Page == was.Drawer.Page && was.Drawer.Pages > 1 {
			return "the same page"
		}
	case ct.Kind == touchui.Link:
		if now.Drawer.ID == was.Drawer.ID && !refused {
			return fmt.Sprintf("%q leads nowhere", ct.Label)
		}
		if t := strings.ToLower(now.Drawer.Title); !refused && !strings.Contains(t, strings.ToLower(ct.Label)) && !strings.Contains(strings.ToLower(ct.Label), t) {
			return fmt.Sprintf("%q leads to %q", ct.Label, now.Drawer.Title)
		}
	case refused || same == nil:
	case ct.Kind == touchui.Choice && verb == "pick":
		if same.On != k+1 {
			return fmt.Sprintf("%q is not %q, but %d", ct.Label, ct.Options[k], same.On)
		}
	case ct.Kind == touchui.Switch:
		if same.On == ct.On {
			return fmt.Sprintf("%q is as it was", ct.Label)
		}
		return named()
	case ct.Kind == touchui.Stepper && (verb == "less" || verb == "more"):
		if (same.Value.V > ct.Value.V) != (verb == "more") || same.Value.V == ct.Value.V {
			return fmt.Sprintf("%q from %g to %g", ct.Label, ct.Value.V, same.Value.V)
		}
		return named()
	}
	return ""
}
