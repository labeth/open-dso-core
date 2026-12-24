// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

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
			if ws == touchui.Bus { // with packets, one of them without an answer
				set(t, r.c, "bus.protocol", "I2C")
				r.show(hdNoAnswer(4))
				tried += r.sayings("a bus")
				r.turn(KnobAdjust, 3)
				if r.draw(); len(r.v.Bus.Actions) != 3 {
					t.Errorf("packet %d has the keys %+v", r.v.Bus.Chosen, r.v.Bus.Actions)
				}
				tried += r.sayings("a packet without an answer")
				r.back(&plain)
			}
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

// hdOtherKeys finds the words for the other scopes' keys.
var hdOtherKeys = regexp.MustCompile(`\bF[1-6]\b|F-key|[Kk]ey picks|\bmenu key|SHIFT|softkey`)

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
		r.clearHistory()
		r.back(&b)
		r.clearHistory()
		r.draw()
		if _, ok := r.find(x.ID); !ok {
			r.t.Errorf("%s: %s is drawn and no finger finds it", name, x.ID)
			continue
		}
		if r.slow("tap "+x.ID) != "" {
			continue
		}
		var was touchui.View
		was.State, was.Drawer, was.Run, was.Selected, was.Factor, was.Notice = r.v.State, r.v.Drawer, r.v.Run, r.v.Selected, r.v.Factor, r.v.Notice
		was.Drawer.Rows = slices.Clone(r.v.Drawer.Rows)
		for i := range was.Drawer.Rows {
			was.Drawer.Rows[i].Options = slices.Clone(was.Drawer.Rows[i].Options)
			was.Drawer.Rows[i].Label = strings.Clone(was.Drawer.Rows[i].Label)
		}
		was.Bus, was.Measure = r.v.Bus, r.v.Measure
		was.Bus.Rows, was.Measure.Rows = slices.Clone(was.Bus.Rows), slices.Clone(was.Measure.Rows)
		was.Bus.Actions, was.Measure.Actions = slices.Clone(was.Bus.Actions), slices.Clone(was.Measure.Actions)
		was.Drawer.ID, was.Drawer.Title = strings.Clone(was.Drawer.ID), strings.Clone(was.Drawer.Title)
		r.tap(x.ID)
		r.work()
		if s := hdSaidSo(x.ID, &was, r.draw()); s != "" {
			r.t.Errorf("%s: a tap on %s: %s; the notice: %s", name, x.ID, s, r.says())
		}
		if n := &r.v.Notice; hdOtherKeys.MatchString(n.Line1 + " " + n.Line2 + " " + strings.Join(n.More[:], " ")) {
			r.t.Errorf("%s: a tap on %s speaks of a key that this scope has not: %+v", name, x.ID, *n)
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
	if n, ok := hdNth(id, "act."); ok {
		return hdListSaid(n-1, was, now)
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
	case touchui.TargetErrors:
		if now.Bus.ErrorsOnly == was.Bus.ErrorsOnly || now.Bus.Total != was.Bus.Total {
			return fmt.Sprintf("errors only %t, %d packets of %d", now.Bus.ErrorsOnly, now.Bus.Total, was.Bus.Total)
		}
	case touchui.TargetLane:
		if len(now.Bus.Rows) == 0 || now.Bus.Rows[now.Bus.Chosen-1].Part == ([2]float64{}) {
			return "no packet of the lane is chosen"
		}
	case touchui.TargetUndo, touchui.TargetPicture, touchui.TargetExtra:
		// the walk (TestHDEveryInputInEveryState) sees that they answer
	default:
		return "a button this test does not know"
	}
	return ""
}

// hdListSaid is hdSaidSo for key n of a list: the packets' or the measurements'.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413, REQ-DSO-414
func hdListSaid(n int, was, now *touchui.View) string {
	acts := touchui.ListActions(was)
	if n >= len(acts) {
		return "no such key"
	}
	switch ct := &acts[n]; {
	case ct.Off != "":
		if !strings.Contains(now.Notice.Line1+now.Notice.Line2, ct.Off) {
			return "the notice does not say " + ct.Off
		}
	case strings.HasPrefix(ct.Label, "Trigger on"):
		if l := now.Bus.Actions; n >= len(l) || l[n].On == 0 && !now.Notice.Refusal {
			return "the trigger has another condition"
		}
	case ct.Label == "Next like this":
		if now.Bus.Rows[now.Bus.Chosen-1].Num == was.Bus.Rows[was.Bus.Chosen-1].Num && now.Notice.Line1 == "" {
			return "the same packet, and no notice"
		}
	case ct.Label == "Remove":
		if len(now.Measure.Rows) != len(was.Measure.Rows)-1 {
			return fmt.Sprintf("%d rows of %d", len(now.Measure.Rows), len(was.Measure.Rows))
		}
	case ct.Label == "Reset statistics":
		if now.Measure.Captures != 0 && now.Measure.Captures >= was.Measure.Captures {
			return "the statistics go on"
		}
	case ct.Label == "Add":
		if now.Drawer.ID == was.Drawer.ID {
			return "no drawer"
		}
	case ct.Label == "Auto-detect":
		if now.Notice.Line1 == "" && now.Bus.Protocol == was.Bus.Protocol {
			return "nothing says what was found"
		}
	default:
		return "a key this test does not know: " + ct.Label
	}
	return ""
}

// hdChannelSaid is hdSaidSo for a channel's cell or its readings.
// TRLC-LINKS: REQ-DSO-401
func hdChannelSaid(n int, drawer string, was, now *touchui.View, opens func(string) string) string {
	switch {
	case !now.State.On[n]:
		return "the channel is off"
	case now.Selected != n && (now.State.Workspace != touchui.Mask || !strings.Contains(now.Notice.Line1, "tested")):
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
		end := verb == "less" && was.Drawer.Page == 1 || verb == "more" && was.Drawer.Page == was.Drawer.Pages
		if end && was.Drawer.Pages > 2 { // its arrow is grey
			if !strings.HasPrefix(now.Notice.Line1, "This is the ") {
				return "nothing says that it is the end"
			}
			return ""
		}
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
