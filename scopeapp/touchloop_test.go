// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"image"
	"slices"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/panel"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// screenFake keeps the pictures.
type screenFake struct {
	img    *render.Image32
	at     touchui.Frame
	plane  bool
	shown  int
	blanks int
	again  int // how many times Show asks for one more
	lights []bool
}

// TRLC-LINKS: REQ-DSO-402
func (s *screenFake) Begin(f *touchui.Frame) render.Canvas {
	s.at = *f
	s.img.SetUnder(image.Rectangle{})
	if f.Traces == touchui.ByFPGA {
		s.img.SetUnder(f.Plot)
	}
	return s.img
}

// TRLC-LINKS: REQ-DSO-401
func (s *screenFake) Show(*touchui.Frame) (bool, error) {
	s.shown++
	if s.again > 0 {
		s.again--
		return true, nil
	}
	return false, nil
}

// TRLC-LINKS: REQ-DSO-401
func (s *screenFake) Blank() { s.blanks++ }

// TRLC-LINKS: REQ-DSO-401
func (s *screenFake) Light(on bool) error { s.lights = append(s.lights, on); return nil }

// TRLC-LINKS: REQ-DSO-402
func (s *screenFake) Plane() bool { return s.plane }

// modelFake is a UI model.
type modelFake struct {
	screen panel.Screen
	seen   []uint64
}

// TRLC-LINKS: REQ-DSO-401
func (m *modelFake) OnFrame(f *sample.Frame) { m.seen = append(m.seen, f.Seq) }

// TRLC-LINKS: REQ-DSO-401
func (m *modelFake) Screen() panel.Screen { return m.screen }

// TRLC-LINKS: REQ-DSO-401
func (m *modelFake) HUD(int) render.HUD { return render.HUD{} }

// layoutFake is a controller with two channels on.
type layoutFake struct {
	skin    bool // of its own colours
	changes uint64
	targets []gesture.Target
}

// TRLC-LINKS: REQ-DSO-401
func (m *layoutFake) View(v *touchui.View, _ *sample.Frame) {
	v.Reset()
	v.State = touchui.State{On: [4]bool{true, true}, OwnColours: m.skin}
	v.Window = [2]float64{0, 1}
}

// TRLC-LINKS: REQ-DSO-401
func (m *layoutFake) Shown(t []gesture.Target) { m.targets = append(m.targets[:0], t...) }

// TRLC-LINKS: REQ-DSO-401
func (m *layoutFake) Changes() uint64 { return m.changes }

type frameFake struct{ f *sample.Frame }

// TRLC-LINKS: REQ-DSO-401
func (f *frameFake) WithFrame(fn func(*sample.Frame)) { fn(f.f) }

// loop is a touchLoop over fakes with a clock of its own.
type loop struct {
	g      *touchLoop
	ui     *modelFake
	hd     *layoutFake
	scr    *screenFake
	frames *frameFake
	now    time.Time
}

// TRLC-LINKS: REQ-DSO-401
func newLoop(plane bool) *loop {
	l := &loop{ui: &modelFake{}, hd: &layoutFake{}, scr: &screenFake{img: render.NewImage32(&render.Metrics1024x600, hal.ARGB8888), plane: plane}, frames: &frameFake{}, now: time.Now()}
	l.g = newTouchLoop(l.ui, l.hd, l.scr, 2, func(string, ...any) {})
	l.pass(0)
	return l
}

// pass lets d go by in the loop's own steps.
// TRLC-LINKS: REQ-DSO-401
func (l *loop) pass(d time.Duration) {
	for end := l.now.Add(d); ; l.now = l.now.Add(touchTick) {
		l.g.pass(l.frames, l.now)
		if !l.now.Before(end) {
			return
		}
	}
}

// Without an FPGA that draws, and in a skin of its own colours, software
// draws and nothing shows through.
// TRLC-LINKS: REQ-DSO-401
func TestTouchLoopSoftware(t *testing.T) {
	if l := newLoop(false); l.scr.at.Traces != touchui.BySoftware || !l.scr.img.Under().Empty() {
		t.Errorf("no plane: %+v", l.scr.at)
	}
	l := newLoop(true)
	l.hd.skin = true
	l.pass(touchStill)
	if l.scr.at.Traces != touchui.BySoftware {
		t.Errorf("a light skin: %+v", l.scr.at)
	}
}

// The pace: a new record or a change draws within touchPicture, nothing new
// within touchStill, and a plane that is not back yet at once.
// TRLC-LINKS: REQ-DSO-401
func TestTouchLoopPace(t *testing.T) {
	l := newLoop(true)
	l.pass(10 * touchStill)
	if n := l.scr.shown; n < 9 || n > 12 {
		t.Errorf("%d pictures in 2 s of nothing", n)
	}
	n := l.scr.shown
	for i := range 100 { // a record every 15 ms for 1.5 s
		l.frames.f = &sample.Frame{Seq: uint64(i + 1)}
		l.pass(0)
		l.now = l.now.Add(touchTick)
	}
	if got := l.scr.shown - n; got < 30 || got > 38 {
		t.Errorf("%d pictures in 1.5 s of records", got)
	}
	if !slices.IsSorted(l.ui.seen) {
		t.Error("records out of order")
	}
	l.pass(touchStill)
	n = l.scr.shown
	l.hd.changes++ // a finger, a key or a knob
	l.pass(touchPicture)
	if got := l.scr.shown - n; got != 1 {
		t.Errorf("%d pictures at once after a change", got)
	}
	n, l.scr.again = l.scr.shown, 1
	l.pass(touchStill + 3*touchPicture)
	if got := l.scr.shown - n; got < 2 {
		t.Errorf("%d pictures where the plane asked for one more", got)
	}
}

// Asleep the screen shows the saver, a picture every step and without its plane;
// off it is black and dark. The light follows the picture.
// TRLC-LINKS: REQ-DSO-401
func TestTouchLoopSleeps(t *testing.T) {
	l := newLoop(true)
	l.pass(touchStill)
	shown := l.scr.shown
	l.ui.screen = panel.ScreenSaver
	l.pass(render.SaverStep + touchTick)
	if got := l.scr.shown - shown; got != 2 || !l.scr.img.Under().Empty() || l.scr.at.Traces != touchui.BySoftware {
		t.Errorf("the saver: %d pictures, over a plane: %v", got, l.scr.img.Under())
	}
	l.ui.screen = panel.ScreenOff
	shown = l.scr.shown
	l.pass(2 * touchStill)
	if l.scr.shown != shown || l.scr.blanks != 1 || !slices.Equal(l.scr.lights, []bool{false}) {
		t.Fatalf("off: %d pictures, %d black, lights %v", l.scr.shown-shown, l.scr.blanks, l.scr.lights)
	}
	l.ui.screen = panel.ScreenOn
	l.pass(touchPicture)
	if l.scr.shown == shown || !slices.Equal(l.scr.lights, []bool{false, true}) || l.scr.at.Traces != touchui.ByFPGA {
		t.Errorf("awake: %d pictures, lights %v", l.scr.shown-shown, l.scr.lights)
	}
}

// One pass of the loop with a picture allocates nothing.
// TRLC-LINKS: REQ-DSO-401
func TestTouchLoopAllocatesNothing(t *testing.T) {
	for name, plane := range map[string]bool{"plane": true, "software": false} {
		l := newLoop(plane)
		f := &sample.Frame{Seq: 1, SampleS: 1e-9}
		for ch := range 2 {
			tr := sample.Trace{Ch: ch, Valid: 1000, Codes16: make([]uint16, 1000), Format: sample.CodeFormat{}}
			f.Traces = append(f.Traces, tr)
		}
		l.frames.f = f
		l.ui.seen = make([]uint64, 0, 1000)
		if n := testing.AllocsPerRun(30, func() {
			f.Seq++
			l.now = l.now.Add(touchPicture)
			l.g.pass(l.frames, l.now)
		}); n != 0 {
			t.Errorf("%s: %v allocations a picture", name, n)
		}
		if l.g.paints < 30 {
			t.Errorf("%s: %d pictures", name, l.g.paints)
		}
	}
}
