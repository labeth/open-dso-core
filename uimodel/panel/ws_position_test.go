// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// toolText is the scope's tool line as "Knob:job" words.
// TRLC-LINKS: REQ-DSO-213
func toolText(c *Controller) string {
	var s []string
	for _, sg := range c.PanelStatus().Tool {
		s = append(s, sg.Knob+":"+sg.Job)
	}
	return strings.Join(s, " ")
}

// Horizontal Position moves the trigger position in every workspace and view
// and its push always centres it; a view's second thing to tune is Adjust's,
// whose push switches to it and back, the tool line saying which.
// TRLC-LINKS: REQ-DSO-213
func TestPositionMovesTheTriggerInEveryWorkspace(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	uart := func() { r.show(uartFrame([]string{"AB\r\n", "Hi!\r\n", "OK\r\n"}, 460800, 100e-6, 100e-9, 20000)) }
	uart()
	for _, p := range []struct {
		name, keys, first, second string // Adjust's jobs ("" its push does something else)
	}{
		{"SCOPE", "f1", "", ""},
		{"BUS packets", "f2 adjustpush", "", ""}, // entry detects nothing: the Adjust push does
		{"BUS eye", "f2", "threshold", "sample point"},
		{"SPECTRUM FFT", "f3", "peak", "fine marker"},
		{"SPECTRUM waterfall", "f3", "peak", "fine marker"},
		{"SPECTRUM Bode", "f3", "", ""},
		{"MEASURE", "f4 adjustpush", "cursor A", "cursor B"},
		{"SCOPE with cursors", "f1", "cursor A", "cursor B"},
		{"COMPARE", "f5", "", ""},
	} {
		press(t, c, strings.Fields(p.keys)...)
		uart()
		r.eng.SetTrigPosFrac(0.5)
		if tl := toolText(c); !strings.Contains(tl, "Position:trigger position push:centre") {
			t.Fatalf("%s: tool line %q", p.name, tl)
		}
		turn(c, "horizpos", 5)
		if f := r.eng.Snapshot().TrigPosFrac; math.Abs(f-0.55) > 1e-9 {
			t.Fatalf("%s: Position turned the trigger to %g, want 0.55", p.name, f)
		}
		centre := func(when string) {
			t.Helper()
			r.eng.SetTrigPosFrac(0.55)
			press(t, c, "horizpospush")
			if f := r.eng.Snapshot().TrigPosFrac; f != 0.5 || c.View().Notice != "Trigger to centre" {
				t.Fatalf("%s%s: the push left the trigger at %g (%q)", p.name, when, f, c.View().Notice)
			}
		}
		centre("")
		if p.second == "" {
			continue
		}
		for _, now := range [][2]string{{p.first, p.second}, {p.second, p.first}, {p.first, p.second}} {
			if tl := toolText(c); !strings.HasPrefix(tl, "Adjust:"+now[0]+" push:"+now[1]) {
				t.Fatalf("%s: tool line %q, want Adjust on the %s", p.name, tl, now[0])
			}
			centre(" with Adjust on the " + now[0])
			press(t, c, "adjustpush")
			if n := c.View().Notice; !strings.HasPrefix(n, "Adjust: "+now[1]) || !strings.Contains(n, "push: "+now[0]) {
				t.Fatalf("%s: the push said %q", p.name, n)
			}
		}
		press(t, c, "adjustpush") // back on the first for the next place
	}
}

// Wherever a menu, picker, editor or review is, the Position push centres
// the trigger and changes nothing of the menu.
// TRLC-LINKS: REQ-DSO-213, REQ-DSO-212
func TestPositionPushCentresOverMenus(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	goRow(t, c, "trig.holdoff")
	turn(c, "horizpos", 3)
	hold := r.eng.Snapshot().HoldoffS
	r.eng.SetTrigPosFrac(0.2)
	press(t, c, "horizpospush")
	if st := r.eng.Snapshot(); st.TrigPosFrac != 0.5 || st.HoldoffS != hold || hold == 0 {
		t.Fatalf("on a sheet row: trigger at %g, holdoff %g (was %g)", st.TrigPosFrac, st.HoldoffS, hold)
	}
	for _, m := range modalStates() {
		r := newViewRig(t)
		m.open(t, r)
		r.eng.SetTrigPosFrac(0.2)
		toks := r.c.MatchEditor().Toks
		tapKey(r.c, KeyHorizPosPush)
		if u := r.c.snap().ui; r.eng.Snapshot().TrigPosFrac != 0.5 || !m.up(&u) || !reflect.DeepEqual(r.c.MatchEditor().Toks, toks) {
			t.Fatalf("%s: trigger at %g, still open %v, tokens %v", m.name, r.eng.Snapshot().TrigPosFrac, m.up(&u), r.c.MatchEditor().Toks)
		}
	}
}

// A sheet row's factory value is F4 while it is edited; F1 brings back the
// value the edit began with, F5 (or the push again) keeps the new one.
// TRLC-LINKS: REQ-DSO-212
func TestEditKeysCancelDefaultDone(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	_ = c.setHoldoff(1e-3)
	goRow(t, c, "trig.holdoff")
	hold := func() float64 { return r.eng.Snapshot().HoldoffS }
	press(t, c, "adjustpush")
	turn(c, "horizpos", 0)
	pickKey(t, c, "Default")
	if hold() != 0 || !c.snap().ui.edit {
		t.Fatalf("Default: holdoff %g, still editing %v", hold(), c.snap().ui.edit)
	}
	pickKey(t, c, "Cancel")
	if math.Abs(hold()-1e-3) > 1e-9 || c.snap().ui.edit {
		t.Fatalf("Cancel: holdoff %g, editing %v", hold(), c.snap().ui.edit)
	}
	press(t, c, "adjustpush")
	pickKey(t, c, "Default")
	pickKey(t, c, "Done")
	if hold() != 0 || c.snap().ui.edit {
		t.Fatalf("Done: holdoff %g", hold())
	}
	goRow(t, c, "trig.mode")
	press(t, c, "adjustpush")
	turn(c, "adjust", 1)
	if !r.eng.Snapshot().Norm {
		t.Fatal("Adjust did not change the edited option")
	}
	pickKey(t, c, "Cancel")
	if r.eng.Snapshot().Norm || c.snap().ui.edit {
		t.Fatal("Cancel kept the option")
	}
}

// Adjust is back on its first job when the workspace or its view changes or
// a sheet opens.
// TRLC-LINKS: REQ-DSO-213
func TestAdjustJobResets(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	r.show(toneFrame(""))
	press(t, c, "f3")
	on := func(what string) {
		t.Helper()
		press(t, c, "adjustpush")
		if !c.ui.adj2 {
			t.Fatalf("%s: the push did not switch Adjust", what)
		}
	}
	off := func(what string) {
		t.Helper()
		if c.ui.adj2 {
			t.Fatalf("%s kept Adjust's second job", what)
		}
	}
	on("FFT")
	press(t, c, "f3") // the next view
	off("a view change")
	on("waterfall")
	press(t, c, "menu", "menu")
	off("a sheet")
	on("waterfall again")
	press(t, c, "f4", "f3")
	off("leaving and coming back")
}

// F2 and F3 again open the view list: the view shown is selected, F1..F4
// show the view they name and only that one (Stream starts no stream on the
// way to Visual), F5 is the view's action, Menu closes the list, and unused
// it closes by itself.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-228
func TestViewList(t *testing.T) {
	synctest.Test(t, testViewList)
}

// testViewList is TestViewList in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-228
func testViewList(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	st := &countStream{}
	c.SetDecodeStream(st)
	r.show(uartFrame([]string{"Hi!\r\n"}, 460800, 100e-6, 100e-9, 20000))
	_ = c.setDecProto(framecalc.ProtoUART)
	tapKey(c, KeyF2)
	for i, want := range busViews {
		tapKey(c, KeyF2)
		s := mustState(t, c, "BUS", "views")
		for k := range 4 {
			if s.FKeys[k].Label != busViews[k] || s.FKeys[k].Sel != (k == wsViewIndex(c.snap())) {
				t.Fatalf("list %+v on view %s", s.FKeys, s.View)
			}
		}
		if v := c.View(); v.Rail || v.Keys == nil || v.RailNote != nil {
			t.Fatal("the list is not shown in place of the rail")
		}
		tapKey(c, softkeys[i])
		if s := mustState(t, c, "BUS", "workspace"); s.View != want {
			t.Fatalf("F%d showed %s, want %s", i+1, s.View, want)
		}
		if want != "Visual" && (st.starts > 0) != (want == "Stream") {
			t.Fatalf("on %s the stream was started %d times", want, st.starts)
		}
	}
	tapKey(c, KeyF2)
	tapKey(c, KeyF1)
	n := st.starts
	tapKey(c, KeyF2)
	tapKey(c, KeyF4) // Packets to Visual: past Stream
	if st.starts != n {
		t.Fatal("going to Visual started a stream")
	}
	tapKey(c, KeyF2)
	tapKey(c, KeyMenu)
	mustState(t, c, "BUS", "workspace")
	tapKey(c, KeyF2)
	r.clk.advance(viewListFor)
	mustState(t, c, "BUS", "workspace")
	tapKey(c, KeyF3)
	mustState(t, c, "SPECTRUM", "workspace")
	r.show(toneFrame(""))
	tapKey(c, KeyF3)
	if k := c.PanelStatus().FKeys[4]; k.Label != "Delta" {
		t.Fatalf("FFT's F5 %+v", k)
	}
	tapKey(c, KeyF5)
	if !c.snap().ui.specRefSet {
		t.Fatalf("Delta set no reference (%q)", c.View().Notice)
	}
}

// countStream counts the streams started.
type countStream struct {
	fakeStream
	starts int
}

// TRLC-LINKS: REQ-DSO-228
func (s *countStream) Start(engine.SerialParams, engine.StreamTrigger, int, string) error {
	s.starts++
	return nil
}

// The byte picker: the Adjust push triggers on the highlighted byte (the
// match set, the hardware serial trigger armed, a notice); F1 and Menu
// On/Off leave it with a notice and the trigger as it was; the tool line
// says so.
// TRLC-LINKS: REQ-DSO-214
func TestPickerAdjustPushTriggers(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	uart := func() { r.show(uartFrame([]string{"Hi!\r\n", "OK\r\n"}, 460800, 100e-6, 100e-9, 20000)) }
	uart()
	press(t, c, "f2", "adjustpush")
	uart()
	turn(c, "adjust", 1) // the second packet: "OK\r\n"
	press(t, c, "adjustpush")
	if st := c.PanelStatus(); st.Mode != "picker" {
		t.Fatalf("Adjust push: mode %s", st.Mode)
	}
	if tl := toolText(c); tl != "Adjust:byte push:trigger on them Position:byte push:centre Menu:back" {
		t.Fatalf("picker tool line %q", tl)
	}
	press(t, c, "adjustpush")
	if p := r.eng.SerialConfig(); !reflect.DeepEqual(p.Bytes, []int{0x4F}) || r.eng.stats.SerialMode == 0 {
		t.Fatalf("Adjust push picked %+v mode %d", p, r.eng.stats.SerialMode)
	}
	if st := c.PanelStatus(); st.Mode != "workspace" || c.View().Notice != "TRIG ON 4F" {
		t.Fatalf("after the push: %s notice %q", st.Mode, c.View().Notice)
	}
	for _, key := range []string{"f1", "menu"} {
		press(t, c, "adjustpush")
		turn(c, "adjust", 1)
		press(t, c, key)
		st := c.PanelStatus()
		if st.Mode != "workspace" || !strings.HasPrefix(c.View().Notice, "Pick cancelled") {
			t.Fatalf("%s: mode %s notice %q", key, st.Mode, c.View().Notice)
		}
		if p := r.eng.SerialConfig(); !reflect.DeepEqual(p.Bytes, []int{0x4F}) {
			t.Fatalf("%s changed the match: %+v", key, p)
		}
		if st.FKeys[0].Label != wsview.Tags[0] {
			t.Fatalf("%s: the F-keys are not the workspaces': %+v", key, st.FKeys)
		}
	}
	// the sheet's From screen: the Adjust push triggers too; Menu backs out
	press(t, c, "utility")
	goRow(t, c, "bus.match")
	pickKey(t, c, "From screen")
	press(t, c, "adjustpush")
	if p := r.eng.SerialConfig(); !reflect.DeepEqual(p.Bytes, []int{0x48}) || c.View().Notice != "TRIG ON 48" {
		t.Fatalf("sheet pick %+v notice %q", p, c.View().Notice)
	}
	pickKey(t, c, "From screen")
	press(t, c, "menu")
	if st := c.PanelStatus(); st.Mode != "workspace" || !strings.HasPrefix(c.View().Notice, "Pick cancelled") {
		t.Fatalf("sheet picker Menu: %s %q", st.Mode, c.View().Notice)
	}
}

// BUS's Visual view draws the bus and has no packet list: Adjust neither
// moves a hidden selection nor opens the byte picker, Position has no
// "next match", and back on Packets both work again.
// TRLC-LINKS: REQ-DSO-213, REQ-DSO-281
func TestVisualHasNoPacketKnobs(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	uart := func() { r.show(uartFrame([]string{"Hi!\r\n", "OK\r\n"}, 460800, 100e-6, 100e-9, 20000)) }
	uart()
	press(t, c, "f2")
	uart()
	press(t, c, "f2", "f2", "f2")
	if st := mustState(t, c, "BUS", "workspace"); st.View != "Visual" {
		t.Fatalf("view %s, want Visual", st.View)
	}
	// what the tool line says the knobs do here: Position's jobs, no sheet row
	if st := c.PanelStatus(); st.Again != "F2 again: "+viewsAgain || strings.Contains(fmt.Sprint(st.Tool), "sheet") {
		t.Fatalf("Visual's tool line %v, again %q", st.Tool, st.Again)
	}
	c.amu.Lock()
	sel := c.ana.list.Selected()
	c.amu.Unlock()
	turn(c, "adjust", 1)
	c.amu.Lock()
	moved := c.ana.list.Selected() != sel
	c.amu.Unlock()
	if moved || !strings.Contains(c.View().Notice, "no packet to pick") {
		t.Fatalf("Adjust in Visual: selection moved %v, notice %q", moved, c.View().Notice)
	}
	press(t, c, "adjustpush")
	if st := c.PanelStatus(); st.Mode != "workspace" || st.View != "Visual" {
		t.Fatalf("Adjust push in Visual: mode %s view %s", st.Mode, st.View)
	}
	press(t, c, "horizpospush")
	if tl := toolText(c); strings.Contains(tl, "next match") || c.ui.adj2 {
		t.Fatalf("Position in Visual: %q (second job %v)", tl, c.ui.adj2)
	}
	press(t, c, "f2")
	uart()
	press(t, c, "adjustpush")
	if st := c.PanelStatus(); st.View != "Packets" || st.Mode != "picker" {
		t.Fatalf("back on Packets: view %s mode %s", st.View, st.Mode)
	}
}

// A stream asked for from the web page or the phone while the LCD shows
// Visual puts BUS on Stream alone, and its end on Packets: BUS shows one
// view.
// TRLC-LINKS: REQ-DSO-228, REQ-DSO-281
func TestStreamFromVisualShowsOneView(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	r.show(uartFrame([]string{"Hi!\r\n"}, 460800, 100e-6, 100e-9, 20000))
	press(t, c, "f2", "f2", "f2", "f2")
	if st := mustState(t, c, "BUS", "workspace"); st.View != "Visual" {
		t.Fatalf("view %s, want Visual", st.View)
	}
	c.showBusView(true)
	if st := mustState(t, c, "BUS", "workspace"); st.View != "Stream" || c.ui.busVisual {
		t.Fatalf("stream asked for: view %s, Visual still set %v", st.View, c.ui.busVisual)
	}
	c.showBusView(false)
	if st := mustState(t, c, "BUS", "workspace"); st.View != "Packets" {
		t.Fatalf("stream ended: view %s", st.View)
	}
}
