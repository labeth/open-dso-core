// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"fmt"
	"image"
	"math"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// hdHand is a hand at the touch layout of a HAL scope of four channels: it
// touches the picture that is on the screen, with a clock of its own.
type hdHand struct {
	paint *render.HD // the real renderer: the targets are of what it draws
	page  *render.Image32

	painted hdPainted
	t       *testing.T
	c       *Controller
	m       *instrument.Model
	h       *HD
	clk     *testClock
	fmu     sync.Mutex // f: the work in the background reads it from its goroutine
	f       *sample.Frame
	v       touchui.View
	inv     *hdInverter
}

// hdPainted is what the places of the traces in a picture depend on. While it is
// the same, the picture is not drawn again: tests take many thousands of them.
type hdPainted struct {
	f              *sample.Frame
	seq            uint64
	state          touchui.State
	window, zoomed [2]float64
	selected       int
	at             [maxChans][2]float64
}

// hdInverter turns channels upside down.
type hdInverter struct{ on [maxChans]bool }

// TRLC-LINKS: REQ-DSO-401
func (i *hdInverter) IsInverted(ch int) bool { return i.on[ch] }

// TRLC-LINKS: REQ-DSO-401
func (i *hdInverter) SetInverted(ch int, on bool) { i.on[ch] = on }

// hdSlots is a setup memory whose setup 1 has another time/div.
type hdSlots struct {
	c     *Controller
	saves int
	fail  bool
}

// TRLC-LINKS: REQ-DSO-417
func (s *hdSlots) SaveSetup(int) error {
	if s.fail {
		return errors.New("no room")
	}
	s.saves++
	return nil
}

// TRLC-LINKS: REQ-DSO-407
func (s *hdSlots) RecallSetup(n int) error {
	if n != 1 {
		return errors.New("empty")
	}
	_ = s.c.setTdivIdx(1)
	return s.c.setOffsetTip(0, 1)
}

// newHDHand is a scope with a tone on two channels, switched on.
// TRLC-LINKS: REQ-DSO-401
func newHDHand(t *testing.T) *hdHand {
	t.Helper()
	_, m, b := halRig(t, 4)
	mask := engine.NewFrameMask()
	s := NewHALScope(m, b, "open-dso test scope").WithMask(mask)
	c := New(s.Engine(), s.Analog(), s.Levels(), s.Hardware(), s.Tdivs(), 1e-3, t.Logf)
	r := &hdHand{t: t, c: c, m: m, clk: withClock(c), inv: &hdInverter{}}
	c.detectSync = true
	c.SetFrameSource(func(fn func(*sample.Frame)) {
		r.fmu.Lock()
		f := r.f
		r.fmu.Unlock()
		fn(f)
	})
	c.SetInverter(r.inv)
	c.SetDecodeStream(&fakeStream{})
	c.SetSetupMemory(&hdSlots{c: c})
	c.mu.Lock()
	c.slotUsed[1] = true
	c.mu.Unlock()
	h, err := c.EnableHD(HDOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r.h = h
	r.show(toneFrame(""))
	return r
}

// show gives the scope a copy of record f, for one that is published does not
// change, and draws it.
// TRLC-LINKS: REQ-DSO-401
func (r *hdHand) show(f *sample.Frame) {
	f.Seq++
	if f.ContentID == 0 {
		f.ContentID = rigContent.Add(1)
	}
	shown := *f
	r.fmu.Lock()
	r.f = &shown
	r.fmu.Unlock()
	r.c.OnFrame(&shown)
	r.draw()
}

// draw makes the next picture.
// TRLC-LINKS: REQ-DSO-401
func (r *hdHand) draw() *touchui.View {
	r.h.View(&r.v, r.f)
	if r.paint == nil {
		r.paint, r.page = &render.HD{}, render.NewImage32(&render.Metrics1024x600, hal.XRGB8888)
	}
	now := hdPainted{f: r.f, seq: r.f.Seq, state: r.v.State, window: r.v.Window, zoomed: r.v.Zoomed, selected: r.v.Selected}
	for ch := range r.v.Channels {
		now.at[ch] = [2]float64{r.v.Channels[ch].Scale.V, r.v.Channels[ch].Ground}
	}
	if now != r.painted {
		r.painted = now
		r.paint.RenderHD(r.page, r.f, &r.v, true)
	}
	r.h.Shown(r.paint.TargetsHD(&r.v, nil))
	return &r.v
}

// later lets d go by, a Tick at its end, and draws.
// TRLC-LINKS: REQ-DSO-401
func (r *hdHand) later(d time.Duration) {
	r.clk.advance(d)
	r.h.Tick()
	r.draw()
}

// finger is a report of finger n, 20 ms after the last, and the next picture.
// TRLC-LINKS: REQ-DSO-405
func (r *hdHand) finger(n int, at image.Point, down, began bool) {
	r.clk.advance(20 * time.Millisecond)
	r.report(n, at, down, began)
	r.draw()
}

// report is a report of finger n now.
// TRLC-LINKS: REQ-DSO-405
func (r *hdHand) report(n int, at image.Point, down, began bool) {
	ev := hal.InputEvent{Source: hal.FromTouch, Kind: hal.TouchEvent, TouchX: at.X, TouchY: at.Y, Contact: n, Down: down}
	if down && !began {
		ev.Gesture = hal.TouchMove
	}
	r.c.Input(ev)
}

// target is the middle of the target with that id, where the hit test gives it.
// TRLC-LINKS: REQ-DSO-401
func (r *hdHand) target(id string) image.Point {
	r.t.Helper()
	at, ok := r.find(id)
	if !ok {
		r.t.Fatalf("no target %s to hit in workspace %d, drawer %q", id, r.v.State.Workspace, r.v.Drawer.ID)
	}
	return at
}

// find is a place where a finger hits target id.
// TRLC-LINKS: REQ-DSO-401
func (r *hdHand) find(id string) (image.Point, bool) {
	l := r.h.shown.targets
	for _, t := range l {
		if t.ID != id {
			continue
		}
		mid := t.R.Min.Add(t.R.Max).Div(2)
		for _, off := range []image.Point{{}, {X: -25}, {X: 25}, {Y: -25}, {Y: 25}, {X: -60}, {X: 60}, {X: 120, Y: 150}, {X: -300, Y: 60}, {Y: 215}, {X: 60, Y: 215}, {Y: -170}} {
			if p := mid.Add(off); p.In(t.R) && hdHit(p, l) == id {
				return p, true
			}
		}
	}
	return image.Point{}, false
}

// hdHit is the target a finger landing at p is on, by the recogniser.
// TRLC-LINKS: REQ-DSO-405
func hdHit(p image.Point, l []gesture.Target) string {
	best, way := -1, 0
	for i, t := range l {
		if !p.In(t.R) {
			continue
		}
		d := t.R.Min.Add(t.R.Max).Sub(p.Mul(2))
		if w := d.X*d.X + d.Y*d.Y; best < 0 || t.Area < l[best].Area || t.Area == l[best].Area && w < way {
			best, way = i, w
		}
	}
	if best < 0 {
		return ""
	}
	return l[best].ID
}

// tap taps target id, long after what was before.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-406
func (r *hdHand) tap(id string) {
	r.t.Helper()
	at := r.target(id)
	r.later(time.Second)
	r.finger(0, at, true, true)
	r.finger(0, at, false, false)
}

// hold holds target id.
// TRLC-LINKS: REQ-DSO-405
func (r *hdHand) hold(id string) {
	r.t.Helper()
	at := r.target(id)
	r.later(time.Second)
	r.finger(0, at, true, true)
	r.later(650 * time.Millisecond)
	r.finger(0, at, false, false)
}

// take lands on target id and drags it by the ways given, without lifting.
// TRLC-LINKS: REQ-DSO-405
func (r *hdHand) take(id string, ways ...image.Point) image.Point {
	r.t.Helper()
	at := r.target(id)
	r.later(time.Second)
	r.finger(0, at, true, true)
	for _, w := range ways {
		r.finger(0, at.Add(w), true, false)
	}
	return at
}

// drag drags target id by the ways given, and lifts.
// TRLC-LINKS: REQ-DSO-405
func (r *hdHand) drag(id string, ways ...image.Point) {
	r.t.Helper()
	at := r.take(id, ways...)
	r.finger(0, at.Add(ways[len(ways)-1]), false, false)
}

// two lands two fingers together at a and b, moves them by da and db in four
// steps, and lifts.
// TRLC-LINKS: REQ-DSO-405
func (r *hdHand) two(a, b, da, db image.Point) {
	r.later(time.Second)
	r.report(0, a, true, true)
	r.report(1, b, true, true)
	for i := 1; i <= 4; i++ {
		r.finger(0, a.Add(da.Mul(i).Div(4)), true, false)
		r.finger(1, b.Add(db.Mul(i).Div(4)), true, false)
	}
	r.finger(0, a.Add(da), false, false)
	r.finger(1, b.Add(db), false, false)
}

// key presses and lets go a key, long after what was before.
// TRLC-LINKS: REQ-DSO-408
func (r *hdHand) key(name string) {
	r.later(time.Second)
	r.c.Input(key(name))
	ev := key(name)
	ev.Down = false
	r.c.Input(ev)
	r.draw()
}

// turn turns a knob, long after what was before.
// TRLC-LINKS: REQ-DSO-408
func (r *hdHand) turn(name string, n int) {
	r.later(time.Second)
	r.c.Input(knob(name, n))
	r.draw()
}

// done are the steps that can be undone.
// TRLC-LINKS: REQ-DSO-407
func (r *hdHand) done() int { d, _ := r.h.hist.Steps(); return len(d) }

// step is the newest step, as "name: from > to".
// TRLC-LINKS: REQ-DSO-407
func (r *hdHand) step() string {
	d, _ := r.h.hist.Steps()
	if len(d) == 0 {
		return ""
	}
	return d[0].Name + ": " + d[0].From + " > " + d[0].To
}

// says is the notice on the screen.
// TRLC-LINKS: REQ-DSO-417
func (r *hdHand) says() string { return r.v.Notice.Line1 + " | " + r.v.Notice.Line2 }

// open opens a drawer as a link does.
// TRLC-LINKS: REQ-DSO-401
func (r *hdHand) open(id string, page int) {
	r.h.open(id)
	r.h.u.Page = page
	r.h.publish()
	r.draw()
}

// work waits for work in the background to end.
// TRLC-LINKS: REQ-DSO-407
func (r *hdHand) work() {
	r.t.Helper()
	for end := time.Now().Add(time.Minute); len(r.h.work) > 0 || r.h.savedNow; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			r.t.Fatalf("still at work: %s, mask %q", r.h.work[0].name, r.c.MaskStatus())
		}
		r.clk.advance(20 * time.Millisecond)
		r.h.Tick()
		next := *r.f
		r.show(&next) // what is built is built from new records
	}
}

// hdDiff names the settings in which a and b differ.
// TRLC-LINKS: REQ-DSO-407
func hdDiff(a, b *hdSettings) (out []string) {
	var walk func(name string, x, y reflect.Value)
	walk = func(name string, x, y reflect.Value) {
		if hdEqual(x, y) {
			return
		}
		if x.Kind() == reflect.Struct && hdOpenStruct(x.Type()) {
			for i := range x.NumField() {
				walk(name+"."+x.Type().Field(i).Name, x.Field(i), y.Field(i))
			}
			return
		}
		if k := x.Kind(); k == reflect.Array || k == reflect.Slice && x.Len() == y.Len() {
			for i := range x.Len() {
				walk(name+"."+itoa(i), x.Index(i), y.Index(i))
			}
			return
		}
		out = append(out, fmt.Sprintf("%s: %v, %v", name, x, y))
	}
	walk("", reflect.ValueOf(*a), reflect.ValueOf(*b))
	return out
}

// same fails when the settings are not want.
// TRLC-LINKS: REQ-DSO-407
func (r *hdHand) same(want *hdSettings, when string) {
	r.t.Helper()
	if d := r.differs(want); len(d) > 0 {
		r.t.Fatalf("%s: these settings differ: %v", when, d)
	}
}

// differs are the settings that are not as in want. The channel the cursors
// are on is none: they follow the selected one.
// TRLC-LINKS: REQ-DSO-407
func (r *hdHand) differs(want *hdSettings) []string {
	now := r.h.settings()
	if a, b := &want.Panel, &now.Panel; a.CursorOf != b.CursorOf {
		like := *want
		like.Panel.CursorOf, like.Panel.CursorV, want = b.CursorOf, b.CursorV, &like
	}
	// a level line put on the picture again is worked out anew: a rounding of its
	// last bits is no change
	for k, v := range want.Panel.CursorV {
		if n := now.Panel.CursorV[k]; n != v && math.Abs(n-v) <= 1e-12*math.Abs(v) {
			like := *want
			like.Panel.CursorV[k], want = n, &like
		}
	}
	return hdDiff(want, now)
}

// near fails when got is not want within a part in a thousand of of.
// TRLC-LINKS: REQ-DSO-405
func near(t *testing.T, what string, got, want, of float64) {
	t.Helper()
	if math.Abs(got-want) > of*1e-3 {
		t.Errorf("%s is %g, want %g", what, got, want)
	}
}

// ids are the targets of the picture, each once.
// TRLC-LINKS: REQ-DSO-401
func (r *hdHand) ids() (out []string) {
	for _, t := range r.h.shown.targets {
		if !slices.Contains(out, t.ID) {
			out = append(out, t.ID)
		}
	}
	return out
}
