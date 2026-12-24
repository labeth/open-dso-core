// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"image"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// What the keys of the front panel lead to: a drawer, which the same key closes
// again, or a workspace.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func TestHDKeysOpenWhatTheyName(t *testing.T) {
	r := newHDHand(t)
	for k, d := range map[string]string{
		"trigmenu": "trigger", "acquire": "acquire", "display": "display", "horizmenu": "time", "cursors": "cursors",
		"math": "math", "ref": "reference", "saverecall": "setups", "help": "system", "menu": "tools",
	} {
		if r.key(k); r.v.Drawer.ID != d {
			t.Errorf("%s opens %q, want %q", k, r.v.Drawer.ID, d)
		}
		if r.key(k); r.v.Drawer.ID != "" {
			t.Errorf("%s again leaves %q", k, r.v.Drawer.ID)
		}
	}
	for i, k := range softkeys {
		if r.key(k); r.v.State.Workspace != touchui.Workspace(i) {
			t.Errorf("%s opens workspace %d", k, r.v.State.Workspace)
		}
	}
	if r.done() != 0 { // Measure's first measurements are nobody's
		t.Errorf("%d steps", r.done())
	}
}

// The knobs: which value each turns in each place, and which way.
// TRLC-LINKS: REQ-DSO-408
func TestHDKnobsTurnWhatTheTableSays(t *testing.T) {
	r := newHDHand(t)
	c := r.c
	step := func(k string, n int, want string) {
		t.Helper()
		was := r.done()
		r.turn(k, n)
		if got := r.step(); r.done() != was+1 || len(got) < len(want) || got[:len(want)] != want {
			t.Errorf("%s %+d in workspace %d: %d steps, %q, want %q", k, n, r.v.State.Workspace, r.done()-was, got, want)
		}
	}
	r.key("ch2") // the pair of vertical knobs is the selected channel's, whatever its name
	scale, tdiv := r.v.Channels[1].Scale.V, c.eng.Snapshot().TdivSet()
	step("ch1vdiv", 1, "CH2 scale: ")
	step("ch1pos", 1, "CH2 position: ")
	step("tdiv", 1, "Time/div: ")
	step("horizpos", 1, "Delay: ")
	step("triglevel", 1, "Trigger level: ")
	if s := r.v.Channels[1].Scale.V; s >= scale {
		t.Errorf("clockwise takes the scale from %g to %g", scale, s)
	}
	if s := c.eng.Snapshot().TdivSet(); s >= tdiv {
		t.Errorf("clockwise takes the time/div from %g to %g", tdiv, s)
	}
	r.key(KeyTdivPush) // Zoom: the horizontal knobs are the window's
	if !r.v.State.Zoom {
		t.Fatal("no Zoom")
	}
	step("tdiv", 1, "Zoom: ")
	step("horizpos", 1, "Zoom window: ")
	n := r.done()
	if r.turn("adjust", 1); r.done() != n || r.v.Notice.Line1 != "Adjust turns nothing here" {
		t.Errorf("Adjust in Zoom: %q", r.says())
	}
	r.key(KeyTdivPush)
	r.h.setRow(rowByID[hdRowCursors], 1)
	step("adjust", 1, "Cursor A: ")
	r.key(KeyAdjustPush)
	step("adjust", 1, "Cursor B: ")
	r.h.setRow(rowByID[hdRowCursors], 0)
	r.key("f5") // Mask: the tested channel, and the tolerance
	r.h.closeAll()
	step("adjust", 1, "Mask tolerance: ")
	step("ch2pos", 1, "CH1 position: ")
	r.key("f3") // the FFT: its span
	r.h.closeAll()
	step("tdiv", 1, "FFT span: ")
	step("horizpos", 1, "FFT centre: ")
}

// A drawer's marked value is Adjust's; a push moves the mark on, a tap on
// another value gives it that.
// TRLC-LINKS: REQ-DSO-408
func TestHDAdjustInADrawer(t *testing.T) {
	r := newHDHand(t)
	r.open("cursors", 1)
	r.h.setRow(rowByID[hdRowCursors], 1)
	r.later(time.Second)
	marked := func() string {
		for i := range r.v.Drawer.Rows {
			if ct := &r.v.Drawer.Rows[i]; ct.Kind == touchui.Stepper && ct.Knob == touchui.Adjust {
				return ct.Row
			}
		}
		return ""
	}
	first := marked()
	if first == "" {
		t.Fatal("no mark")
	}
	r.key(KeyAdjustPush)
	second := marked()
	if second == first || second == "" {
		t.Errorf("a push moves the mark from %s to %q", first, second)
	}
	for i := range r.v.Drawer.Rows {
		if r.v.Drawer.Rows[i].Row == first {
			r.tap(touchui.TargetsValue[i])
			break
		}
	}
	if d := r.draw().Drawer; d.ID != render.HDKeypadDrawer || !d.Sub || d.Title != "Cursor A" {
		t.Fatalf("a tap on the number opens %q %q", d.ID, d.Title)
	}
	if r.tap(touchui.TargetClose); r.draw().Drawer.ID != hdDrawCursors || marked() != first {
		t.Errorf("back in %s the mark is on %s, not on %s", r.v.Drawer.ID, marked(), first)
	}
}

// A channel's key: it switches an unlit channel on and selects it, then opens
// its settings.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func TestHDChannelKeys(t *testing.T) {
	r := newHDHand(t)
	_ = rowByID["ch4.on"].set(r.c, 0)
	r.later(time.Second)
	r.key("ch4")
	if !r.v.State.On[3] || r.v.Selected != 3 {
		t.Errorf("CH4: on %v, selected %d", r.v.State.On[3], r.v.Selected)
	}
	if r.key("ch4"); r.v.Drawer.ID != "ch4" {
		t.Errorf("again: %q", r.v.Drawer.ID)
	}
	r.key("ch1pospush") // the scope's own push is the selected channel's
	if r.done() > 1 && r.step()[:3] == "CH1" {
		t.Errorf("the push went to CH1: %q", r.step())
	}
}

// A channel switched off takes along what read it, and the notice says that,
// not only that it is off.
// TRLC-LINKS: REQ-DSO-300, REQ-DSO-417
func TestHDChannelOffSaysWhatStopped(t *testing.T) {
	r := newHDHand(t)
	set(t, r.c, "bus.protocol", "UART")
	r.c.sayReaders()
	r.later(time.Minute)
	r.h.change(hdChange{name: "CH1", row: rowByID["ch1.on"], run: func() error { return r.c.setChanShown(0, false) }})
	r.later(0)
	n := &r.v.Notice
	if n.Line1 != "CH1 off" || n.Line2 != "Trigger on CH2, decode off" {
		t.Errorf("notice %q, %q, %q", n.Line1, n.Line2, n.More)
	}
	r.c.mu.Lock()
	p := r.c.decProto
	r.c.mu.Unlock()
	if p != 0 {
		t.Errorf("it still decodes %d", p)
	}
}

// The view of the F-key interface says that the touch layout is on, and a scope
// that never enabled it has none of it.
// TRLC-LINKS: REQ-DSO-401
func TestHDOnlyWhenEnabled(t *testing.T) {
	r := newHDHand(t)
	if v := r.c.View(); !v.Layout.HD || !v.Layout.Shell {
		t.Errorf("the layout is %+v", v.Layout)
	}
	c, m, b := halRig(t, 2)
	_, _ = m, b
	if v := c.View(); v.Layout.HD {
		t.Error("HD without EnableHD")
	}
	ticks, stop := c.hdTicks()
	stop()
	if ticks != nil {
		t.Error("it ticks without EnableHD")
	}
	old := newCtl(newEng(), &fakeFE{idx: [2]int{8, 8}}, testTdivs, 500e-6, t.Logf)
	if h, err := old.EnableHD(HDOptions{}); err == nil || h != nil {
		t.Error("an engine without one state has the touch layout")
	}
}

// hdPanel is a front panel whose events the test sends.
type hdPanel struct{ ev chan hal.InputEvent }

// TRLC-LINKS: REQ-DSO-408
func (p hdPanel) Events() <-chan hal.InputEvent { return p.ev }

// TRLC-LINKS: REQ-DSO-408
func (hdPanel) SetLamps([]string) error { return nil }

// Run gives the touch layout its events, and its ticks: a key opens its drawer,
// and a finger that stays on the plot opens Tools without another event.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func TestHDRunFeedsIt(t *testing.T) {
	r := newHDHand(t)
	at := r.target("plot")
	stop, ended, p := make(chan struct{}), make(chan struct{}), hdPanel{make(chan hal.InputEvent)}
	go func() {
		defer close(ended)
		r.c.Run(stop, p)
	}()
	until := func(drawer string) {
		t.Helper()
		for end := time.Now().Add(time.Minute); r.draw().Drawer.ID != drawer; time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("the drawer is %q, want %q", r.v.Drawer.ID, drawer)
			}
		}
	}
	p.ev <- key(KeyDisplay)
	until("display")
	p.ev <- key(KeyDisplay)
	until("")
	p.ev <- hal.InputEvent{Source: hal.FromTouch, Kind: hal.TouchEvent, TouchX: at.X, TouchY: at.Y, Down: true}
	p.ev <- hal.InputEvent{Kind: hal.Overload} // the finger's landing is dealt with
	r.clk.advance(time.Second)
	until("tools")
	close(stop)
	<-ended
}

// Fingers, knobs and keys on the panel's goroutine while pictures are drawn and
// records come on another: neither waits for ever, and with -race neither
// touches what is the other's.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-408
func TestHDDrawsWhileHandsAreOn(t *testing.T) {
	r := newHDHand(t)
	stop, ended, sent, p := make(chan struct{}), make(chan struct{}), make(chan struct{}), hdPanel{make(chan hal.InputEvent)}
	go func() {
		defer close(ended)
		r.c.Run(stop, p)
	}()
	go func() {
		defer close(sent)
		rnd := rand.New(rand.NewPCG(3, 5))
		knobs, keys := slices.Sorted(slices.Values(Knobs())), []string{"f1", "f2", "f3", "f4", "f5", "ch2", "trigmenu", "cursors", "undo"}
		for i := range 3000 {
			r.clk.advance(15 * time.Millisecond)
			switch {
			case i%10 == 0:
				p.ev <- knob(knobs[rnd.IntN(len(knobs))], rnd.IntN(5)-2)
			case i%41 == 0:
				p.ev <- key(keys[rnd.IntN(len(keys))])
			default:
				ev := hal.InputEvent{Source: hal.FromTouch, Kind: hal.TouchEvent, TouchX: 100 + i%700, TouchY: 90 + rnd.IntN(400), Contact: rnd.IntN(2), Down: rnd.IntN(5) > 0}
				if rnd.IntN(4) > 0 {
					ev.Gesture = hal.TouchMove
				}
				p.ev <- ev
			}
		}
	}()
	for {
		select {
		case <-sent:
			close(stop)
			<-ended
			return
		default:
			r.c.OnFrame(r.f)
			r.draw()
			r.h.PrintView(&touchui.View{}, r.f)
		}
	}
}

// What costs nothing: fingers at rest, a finger that moves without a new value,
// ticks, publishing and drawing.
// TRLC-LINKS: REQ-DSO-416
func TestHDInputAllocatesNothing(t *testing.T) {
	r := newHDHand(t)
	plot := r.target("plot")
	r.later(time.Second)
	r.finger(0, plot, true, true)
	n := 0
	for name, fn := range map[string]func(){
		"Tick":    r.h.Tick,
		"publish": r.h.publish,
		"View":    func() { r.h.View(&r.v, r.f) },
		"a finger that moves on the plot": func() {
			n++
			r.clk.advance(20 * time.Millisecond)
			r.report(0, plot.Add(image.Pt(n%50, n%30)), true, false)
		},
	} {
		if a := LeastAllocs(fn); a > 0 {
			t.Errorf("%s allocates %g times", name, a)
		}
	}
	r.finger(0, plot, false, false)
	at := r.take("ground.1", image.Pt(0, -20))
	r.finger(0, at.Add(image.Pt(0, -20)), true, false)
	if a := LeastAllocs(func() {
		r.clk.advance(20 * time.Millisecond)
		r.report(0, at.Add(image.Pt(0, -20)), true, false)
	}); a > 0 {
		t.Errorf("a grip that is held still allocates %g times", a)
	}
}

// Opening Measure is no change of a setting: Undo has nothing to take back. And
// a push of Adjust says what a turn of it says.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407, REQ-DSO-408, REQ-DSO-417
func TestHDWhatNobodySetIsNoStep(t *testing.T) {
	r := newHDHand(t)
	r.turn("adjust", 1)
	turn := r.says()
	r.later(time.Second)
	r.key("adjust")
	if push := r.says(); turn != push || !strings.HasPrefix(push, "Adjust turns nothing here") {
		t.Errorf("a turn says %q, a push %q", turn, push)
	}
	r.key("f4")
	if r.done() != 0 || len(r.c.meas) == 0 {
		t.Errorf("Measure opened: %d steps, %q, %d measurements", r.done(), r.step(), len(r.c.meas))
	}
}
