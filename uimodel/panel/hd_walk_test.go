// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"image"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/labeth/open-dso-core/uimodel/history"
	"github.com/labeth/open-dso-core/uimodel/touchui"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// hdFace is all of a picture that a person can see change, as text: the values
// without their capture.
// TRLC-LINKS: REQ-DSO-401
func hdFace(v *touchui.View) string {
	w := *v
	w.Seq, w.Memory.Strip, w.Lines, w.FFT.Levels, w.Mask.Low, w.Mask.High, w.Mask.Left = 0, [2]touchui.Strip{}, nil, nil, nil, nil, nil
	for i := range w.Measure.Rows {
		w.Measure.Rows[i].Bars = [touchui.HistoryBars]float32{}
	}
	return fmt.Sprintf("%+v", w)
}

// hdBench is a state to try every input in: what is open and set there.
type hdBench struct {
	name string
	u    HDState
	own  [touchui.Mask + 1]bool
	set  *hdSettings
	ws   touchui.Workspace
	run  bool
	pick int // the chosen packet, from 0
}

// bench notes the state.
// TRLC-LINKS: REQ-DSO-401
func (r *hdHand) bench(name string) hdBench {
	b := hdBench{name: name, own: r.h.own, set: r.h.settings(), ws: r.h.workspace(), run: r.c.eng.Snapshot().Running}
	hdCopyState(&b.u, &r.h.u)
	r.c.amu.Lock()
	b.pick = max(r.c.ana.list.Selected(), 0)
	r.c.amu.Unlock()
	return b
}

// back goes to state b again, with an empty list of steps; the caller draws it.
// TRLC-LINKS: REQ-DSO-401
func (r *hdHand) back(b *hdBench) {
	h, c := r.h, r.c
	c.mu.Lock()
	if c.ui.ws.Workspace() != b.ws {
		c.enterWSLocked(wsview.WSOf(b.ws))
	}
	c.curSel = 0
	c.ui.specFSet = false
	c.slotUsed = [setupSlots + 1]bool{1: true}
	c.ui.notice = ""
	c.mu.Unlock()
	c.amu.Lock()
	c.ana.list.Select(b.pick)
	c.amu.Unlock()
	hdCopyState(&h.u, &b.u)
	h.restore(h.settings(), b.set)
	if c.eng.Snapshot().Running != b.run {
		_ = c.setRun(b2ic(!b.run))
	}
	h.u.notice, h.own, h.way, h.drag = hdNotice{}, b.own, h.way[:0], hdDrag{}
	h.hist.BackTo(-1)
	for h.hist.BackTo(0) > 0 {
		h.steps++
	}
	r.clk.advance(time.Second)
	h.Tick()
}

// clearHistory empties the list, whose steps would else be run backwards.
// TRLC-LINKS: REQ-DSO-407
func (r *hdHand) clearHistory() {
	*r.h.hist = *history.New()
	r.h.steps++
}

// try runs one input in state b and checks what must hold after any: it is
// answered, a change is one step that Undo takes back and Redo does again
// exactly, the texts fit, and there is a way out.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-407, REQ-DSO-417
func (r *hdHand) try(b *hdBench, what string, input func()) {
	r.t.Helper()
	r.clearHistory()
	r.back(b)
	r.clearHistory()
	before, face := r.h.settings(), hdFace(r.draw())
	if d := hdDiff(b.set, before); len(d) > 0 {
		r.t.Fatalf("%s: the test did not come back: %v", b.name, d)
	}
	input()
	r.work()
	name := b.name + ", " + what
	after := r.h.settings()
	n := r.v.Notice
	if hdFace(r.draw()) == face {
		r.t.Errorf("%s: no answer on the screen", name)
	}
	for _, l := range []string{n.Line1, n.Line2} {
		if utf8.RuneCountInString(l) > hdNoticeChars || strings.Contains(l, "\n") {
			r.t.Errorf("%s: the notice's line %q is too long", name, l)
		}
	}
	if n.ID != "" && n.Line1 == "" {
		r.t.Errorf("%s: a notice without a first line: %q", name, n.Line2)
	}
	changed := hdChanges(before, after)
	switch steps := r.done(); {
	case len(changed) > 0 && steps != 1:
		r.t.Errorf("%s: changed %v in %d steps", name, changed, steps)
	case len(changed) == 0 && steps != 0:
		r.t.Errorf("%s: a step %q without a change", name, r.step())
	case len(changed) > 0:
		if s := r.step(); strings.HasPrefix(s, ":") || strings.HasPrefix(s, "Change:") {
			r.t.Errorf("%s: a step without a name: %q", name, s)
		}
		r.h.undo()
		if d := hdChanges(before, r.h.settings()); len(d) > 0 {
			r.t.Errorf("%s: Undo of %q left %v", name, r.step(), d)
		}
		r.h.redo(1)
		if d := hdChanges(after, r.h.settings()); len(d) > 0 {
			r.t.Errorf("%s: Redo left %v", name, d)
		}
	}
	r.h.publish()
	r.draw()
	r.wayOut(name)
}

// hdChanges is hdDiff without what nobody set: the cursors' channel, which
// follows the selected one, with their volts, which stay at their place, and the
// first measurements, which the Measure workspace begins with.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func hdChanges(a, b *hdSettings) []string {
	d := hdDiff(a, b)
	is := func(names ...string) func(d string) bool {
		return func(d string) bool {
			return slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(d, ".Panel."+n) })
		}
	}
	if slices.ContainsFunc(d, is("CursorOf")) {
		d = slices.DeleteFunc(d, is("CursorOf", "CursorV."))
	}
	if slices.ContainsFunc(d, is("Meas: [], [{0 1} {0 0}")) { // two at once: no finger does that
		d = slices.DeleteFunc(d, is("Meas: ", "ShowMeas: false, true"))
	}
	return d
}

// wayOut checks that a few presses of Menu, and a few taps, lead back to the
// plain screen.
// TRLC-LINKS: REQ-DSO-401
func (r *hdHand) wayOut(name string) {
	r.t.Helper()
	b := r.bench(name)
	plain := func() bool { return r.h.u.Drawer == "" && !r.h.u.Focus && !r.h.u.Locked }
	for i := 0; !plain(); i++ {
		if i == 6 {
			r.t.Fatalf("%s: no way out by Menu", name)
		}
		r.key(KeyMenu)
	}
	if b.u.Locked {
		return
	}
	hdCopyState(&r.h.u, &b.u)
	r.h.publish()
	r.draw()
	for i := 0; !plain(); i++ {
		id := touchui.TargetClose
		if r.h.u.Focus {
			id = touchui.TargetsHead[touchui.HeadLeave]
		}
		if i == 6 {
			r.t.Fatalf("%s: no way out by touch", name)
		}
		r.tap(id)
	}
}

// inputs are all that can be done with the picture on the screen: every target
// tapped, held and dragged, two fingers, every knob both ways and every key.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-408
func (r *hdHand) inputs(all bool) (names []string, run map[string]func()) {
	run = map[string]func(){}
	add := func(n string, f func()) { names, run[n] = append(names, n), f }
	for _, id := range r.ids() {
		if _, ok := r.find(id); !ok || id == touchui.TargetNotice { // TestHDHowNoticesEnd has that
			continue
		}
		drawer := strings.Contains(id, ":") || strings.HasPrefix(id, "done") || id == touchui.TargetClose
		if !all && !drawer {
			continue
		}
		add("tap "+id, func() { r.tap(id) })
		if drawer {
			if strings.HasPrefix(id, "value") || strings.HasPrefix(id, "page") {
				add("slide "+id, func() { r.drag(id, image.Pt(20, 0), image.Pt(30, 20)) })
			}
			continue
		}
		add("hold "+id, func() { r.hold(id) })
		if a := r.h.shown.area(id); a != 0 && a < 3 {
			add("drag "+id, func() { r.drag(id, image.Pt(15, 15), image.Pt(60, 60)) })
			add("drag back "+id, func() { r.drag(id, image.Pt(-15, -15), image.Pt(-60, -70)) })
		}
	}
	if !all {
		return names, run
	}
	p := r.h.shown.frame.Plot
	mid := p.Min.Add(p.Max).Div(2)
	add("double tap", func() {
		r.later(time.Second)
		for range 2 {
			r.finger(0, mid, true, true)
			r.finger(0, mid, false, false)
		}
	})
	add("pan", func() { r.two(mid.Sub(image.Pt(150, 0)), mid.Add(image.Pt(50, 0)), image.Pt(60, 0), image.Pt(60, 0)) })
	add("pinch", func() { r.two(mid.Sub(image.Pt(60, 0)), mid.Add(image.Pt(60, 0)), image.Pt(-200, 0), image.Pt(200, 0)) })
	add("pinch in", func() {
		r.two(mid.Sub(image.Pt(260, 0)), mid.Add(image.Pt(260, 0)), image.Pt(240, 0), image.Pt(-240, 0))
	})
	for _, k := range slices.Sorted(slices.Values(Knobs())) {
		for _, n := range []int{1, -1, 200, -200} {
			add(fmt.Sprintf("knob %s %d", k, n), func() { r.turn(k, n) })
		}
	}
	for _, k := range hdAllKeys() {
		add("key "+k, func() { r.key(k) })
	}
	return names, run
}

// hdAllKeys are every key's name.
// TRLC-LINKS: REQ-DSO-408
func hdAllKeys() []string {
	l := Keys()
	for k := range hdOwnKeys {
		l = append(l, k)
	}
	slices.Sort(l)
	return l
}

// Every input in every state: each workspace, plain, in Focus, zoomed, with
// cursors, maths and a reference, and each page of each drawer in each
// workspace. Nothing is silent, every change is one step that comes back and
// goes again exactly, no state is a dead end, and nothing panics.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-407, REQ-DSO-408, REQ-DSO-417
func TestHDEveryInputInEveryState(t *testing.T) {
	for ws := touchui.Scope; ws <= touchui.Mask; ws++ {
		t.Run(fmt.Sprintf("workspace %d", ws), func(t *testing.T) {
			t.Parallel()
			newHDHand(t).everyInput(ws)
		})
	}
}

// hdWalkOwn is what a workspace's own drawers begin with.
var hdWalkOwn = map[touchui.Workspace]string{touchui.Bus: hdDrawBus, touchui.FFT: hdDrawFFT, touchui.Measure: hdDrawReadings, touchui.Mask: hdDrawMask}

// everyInput is the walk through one workspace. HD_WALK=all walks every page
// in every workspace.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-407, REQ-DSO-408, REQ-DSO-417
func (r *hdHand) everyInput(ws touchui.Workspace) {
	tried, slow := 0, map[string]bool{}
	walk := func(name string, all bool) {
		r.h.done()
		r.draw()
		b := r.bench(name)
		names, run := r.inputs(all)
		for _, n := range names {
			if k := r.slow(n); k != "" { // it takes seconds: once, not on each page
				if slow[k] {
					continue
				}
				slow[k] = true
			}
			r.try(&b, n, run[n])
			tried++
		}
		r.clearHistory()
		r.back(&b)
		r.clearHistory()
	}
	r.h.enter(ws)
	plain := r.bench("")
	walk("plain", true)
	r.h.focus(true)
	walk("Focus", true)
	r.back(&plain)
	n := 0
	for _, id := range slices.Sorted(maps.Keys(hdDrawerDefs)) {
		for p := range max(len(hdDrawerDefs[id].pages), (len(r.listOf(id))+hdListLen-1)/hdListLen) {
			// The pages that belong to the workspace, and a fourth of the others:
			// the four beside the scope have each page once more between them.
			n++
			if ws != touchui.Scope && !strings.HasPrefix(id, hdWalkOwn[ws]) && n%4 != int(ws)%4 && os.Getenv("HD_WALK") == "" {
				continue
			}
			r.open(id, p+1)
			walk(fmt.Sprintf("%s page %d", id, p+1), ws == touchui.Scope && p == 0)
			r.back(&plain)
		}
	}
	r.h.setRow(rowByID[hdRowZoom], 5)
	r.h.setRow(rowByID[hdRowCursors], 1)
	r.h.setRow(rowByID[hdRowMath], 2)
	r.h.act("cmp.store_a", 0)
	walk("zoomed, with cursors", true)
	r.h.setRow(rowByID[hdRowZoom], 1)
	r.h.setRow(rowByID[hdRowCursors], 2)
	walk("cursors in volts", true)
	r.t.Logf("%d inputs tried", tried)
}

// slow names the work that input n starts and that waits for records, "" none.
// TRLC-LINKS: REQ-DSO-407
func (r *hdHand) slow(n string) string {
	_, id, _ := strings.Cut(n, " ")
	if id == KeyAuto {
		return "sys.autoset"
	}
	if verb, i, _, ok := hdPart(id); ok && verb == "row" {
		if row := r.h.shown.rows[i].row; slices.Contains([]string{"sys.autoset", "bus.auto_detect", hdRowBuild, "cmp.stack_master"}, row) {
			return row
		}
	}
	if i, ok := hdNth(id, "act."); ok { // TestHDDetectFromThePane taps it
		if l := touchui.ListActions(&r.v); i <= len(l) && l[i-1].Row == hdRowDetect {
			return hdRowDetect
		}
	}
	return ""
}

// listOf are the choices of a list drawer, none for another.
// TRLC-LINKS: REQ-DSO-412
func (r *hdHand) listOf(id string) (l []string) {
	if row := rowByID[id]; row != nil {
		r.h.with(func(f *hdFill) { l = f.opts(row, false).labels })
	}
	return l
}

// What the drawing goroutine is given of the state is all of it: a field that
// is added must be copied too.
// TRLC-LINKS: REQ-DSO-401
func TestHDTheWholeStateIsCopied(t *testing.T) {
	var from, to HDState
	v := reflect.ValueOf(&from).Elem()
	for f, x := range v.Fields() {
		if !f.IsExported() || f.Name == "Frame" || f.Name == "History" {
			continue
		}
		switch x.Kind() { //nolint:exhaustive // default: what the state has none of
		case reflect.Bool:
			x.SetBool(true)
		case reflect.String:
			x.SetString("x")
		case reflect.Int:
			x.SetInt(3)
		case reflect.Uint8:
			x.SetUint(1)
		case reflect.Array:
			if x.Index(0).Kind() == reflect.Array {
				x.Index(0).Index(1).SetInt(2)
			} else {
				x.Index(1).SetInt(2)
			}
		case reflect.Struct:
			x.Field(0).SetBool(true)
		case reflect.Pointer:
			x.Set(reflect.New(x.Type().Elem()))
		case reflect.Func:
			x.Set(reflect.ValueOf(touchui.LayoutOf))
		default:
			t.Fatalf("a field %s of a new kind", f.Name)
		}
	}
	from.notice = hdNotice{kind: HDRefusal, act: "x"}
	hdCopyState(&to, &from)
	w := reflect.ValueOf(&to).Elem()
	for f, x := range v.Fields() {
		if !f.IsExported() || f.Name == "Frame" || f.Name == "History" {
			continue
		}
		if y := w.FieldByIndex(f.Index); y.IsZero() || x.Kind() != reflect.Func && !reflect.DeepEqual(x.Interface(), y.Interface()) {
			t.Errorf("field %s is not copied", f.Name)
		}
	}
	if to.notice != from.notice {
		t.Error("the notice is not copied")
	}
}
