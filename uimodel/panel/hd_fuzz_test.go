// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"image"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// Random hands on the scope of the tests.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-406, REQ-DSO-407, REQ-DSO-408, REQ-DSO-417
func TestHDRandomHands(t *testing.T) {
	for seed := range uint64(4) {
		newHDHand(t).random(seed, 2500)
	}
}

// HDRandomHands sends n random inputs of seed to a program's own controller,
// whose loops have ended and which shows record f.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-407, REQ-DSO-408
func HDRandomHands(t *testing.T, c *Controller, f *sample.Frame, seed uint64, n int) {
	t.Helper()
	r := &hdHand{t: t, c: c, clk: withClock(c), f: f}
	c.detectSync = true
	c.lastInput, c.wakeUntil = time.Time{}, time.Time{} // of a clock that ran ahead of this one
	c.setups = nil                                      // no file is written
	c.hardcopy = nil
	c.jobs.mu.Lock()
	c.jobs.ended = false // the program's loops are over, its jobs are the hand's again
	c.jobs.mu.Unlock()
	h, err := c.EnableHD(HDOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r.h = h
	r.draw()
	r.random(seed, n)
}

// hdFinger is a finger of a random hand.
type hdFinger struct {
	down   bool
	at, by image.Point // by: where it goes with each report
}

// random sends n random inputs: fingers that land, tremble, slide, lift and
// lose their end, knobs, keys and waiting. After each it checks that nothing
// changed but by a step, by a drag that is under way or by the level a Default
// setup finds, that the picture shows
// the scope's values, and, when the hands are off, that Undo and Redo are exact.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-406, REQ-DSO-407, REQ-DSO-408, REQ-DSO-417
func (r *hdHand) random(seed uint64, n int) {
	r.t.Helper()
	rnd := rand.New(rand.NewPCG(seed, 42))
	var fingers [5]hdFinger
	var trail []string
	keys, knobs := hdAllKeys(), slices.Sorted(slices.Values(Knobs()))
	drawers := slices.Sorted(maps.Keys(hdDrawerDefs))
	say := func(f string, a ...any) { trail = append(trail, fmt.Sprintf(f, a...)) }
	fail := func(f string, a ...any) {
		r.t.Helper()
		r.t.Fatalf("seed %d: %s\nafter:\n%s", seed, fmt.Sprintf(f, a...), strings.Join(trail[max(0, len(trail)-25):], "\n"))
	}
	r.h.c.resync()
	last, count := r.h.settings(), r.h.steps
	names := map[string]int{} // what the steps were called
	placed := r.c.midTo.Load().moved()
	defer func() {
		r.t.Logf("seed %d: %v", seed, names)
		if len(names) < 8 && !r.t.Failed() {
			r.t.Errorf("seed %d: only %d settings were changed: %v", seed, len(names), names)
		}
	}()
	for range n {
		r.clk.advance(time.Duration(rnd.IntN(40)) * time.Millisecond)
		began := r.h.drag.before // a drag that is cancelled goes back there
		switch k := rnd.IntN(100); {
		case k < 15: // a quick tap, mostly in a drawer
			l := slices.DeleteFunc(slices.Clone(r.h.shown.targets), func(q gesture.Target) bool {
				return r.v.State.Drawer && !strings.Contains(q.ID, ":") && rnd.IntN(6) > 0
			})
			if fingers[0].down || len(l) == 0 {
				continue
			}
			q := l[rnd.IntN(len(l))]
			p := q.R.Min.Add(q.R.Max).Div(2)
			say("tap at %v, on %s", p, hdHit(p, r.h.shown.targets))
			r.report(0, p, true, true)
			r.clk.advance(50 * time.Millisecond)
			r.report(0, p, false, false)
		case k < 17:
			id := drawers[rnd.IntN(len(drawers))]
			say("open %s", id)
			r.h.open(id)
			r.h.publish()
		case k < 70:
			r.randomFinger(rnd, &fingers, say)
		case k < 80:
			name, by := knobs[rnd.IntN(len(knobs))], rnd.IntN(7)-3
			say("knob %s %d", name, by)
			r.c.Input(knob(name, by))
		case k < 85:
			name := keys[rnd.IntN(len(keys))]
			if name == KeyAuto || name == KeyPrint {
				continue // a sweep and a file: the walk has them
			}
			say("key %s", name)
			r.c.Input(key(name))
		case k < 97:
			r.clk.advance(time.Duration(rnd.IntN(700)) * time.Millisecond)
			r.h.Tick()
		default: // the hands go off, one after another
			for i := range fingers {
				if fingers[i].down {
					fingers[i].down = false
					r.report(i, fingers[i].at, false, false)
				}
			}
			say("hands off")
			r.later(time.Second)
			r.work()
		}
		if len(r.h.work) > 0 {
			r.work()
		}
		r.draw()
		if m := r.c.midTo.Load().moved(); m != nil && m != placed { // the level of a Default setup, a part of its step
			placed = m
			hdMerge(&last.Inst.Trigger, &m.was, &m.now)
		}
		now := r.h.settings()
		if d := hdChanges(last, now); len(d) > 0 && r.h.steps == count && r.h.drag.id == "" && (began == nil || !hdSame(began, now)) {
			fail("changed without a step: %v", d)
		}
		if d, _ := r.h.hist.Steps(); r.h.steps != count && len(d) > 0 {
			names[d[0].Name]++
		}
		last, count = now, r.h.steps
		if why := r.wrongPicture(); why != "" {
			fail("%s", why)
		}
		if r.h.drag.id != "" || r.done() == 0 || slices.ContainsFunc(fingers[:], func(f hdFinger) bool { return f.down }) {
			continue
		}
		step := r.step()
		r.h.undo()
		if r.h.partly {
			fail("Undo of %q says that not all came back", step)
		}
		r.h.redo(1)
		if d := hdChanges(now, r.h.settings()); len(d) > 0 {
			fail("Undo and Redo of %q: %v", step, d)
		}
		last, count = r.h.settings(), r.h.steps
		r.h.publish()
	}
}

// randomFinger lands, moves or lifts one of the fingers.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func (r *hdHand) randomFinger(rnd *rand.Rand, fingers *[5]hdFinger, say func(string, ...any)) {
	i := min(rnd.IntN(3)*rnd.IntN(3), len(fingers)-1) // mostly one or two
	f := &fingers[i]
	switch {
	case !f.down || rnd.IntN(40) == 0: // now and then its end was lost
		f.down = true
		f.at = image.Pt(rnd.IntN(1024), rnd.IntN(600))
		if l := r.h.shown.targets; rnd.IntN(4) > 0 && len(l) > 0 {
			q := l[rnd.IntN(len(l))].R
			f.at = q.Min.Add(image.Pt(rnd.IntN(max(q.Dx(), 1)), rnd.IntN(max(q.Dy(), 1))))
		}
		f.by = image.Pt(rnd.IntN(31)-15, rnd.IntN(31)-15)
		if rnd.IntN(3) == 0 {
			f.by = image.Point{}
		}
		say("finger %d lands at %v, on %s", i, f.at, hdHit(f.at, r.h.shown.targets))
		r.report(i, f.at, true, true)
	case rnd.IntN(6) == 0:
		f.down = false
		say("finger %d lifts at %v", i, f.at)
		r.report(i, f.at, false, false)
	default:
		f.at = f.at.Add(f.by).Add(image.Pt(rnd.IntN(3)-1, rnd.IntN(3)-1))
		f.at = image.Pt(clampInt(f.at.X, 0, 1023), clampInt(f.at.Y, 0, 599))
		say("finger %d goes to %v", i, f.at)
		r.report(i, f.at, true, false)
	}
}

// wrongPicture says what in the picture is not what the scope is set to.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-417
func (r *hdHand) wrongPicture() (why string) {
	v := &r.v
	r.h.with(func(f *hdFill) {
		s := f.s
		for ch := range s.nch {
			c := &v.Channels[ch]
			if v.State.On[ch] != s.chDisp[ch] {
				why = fmt.Sprintf("CH%d on: %v", ch+1, v.State.On[ch])
			}
			if want := s.vdivTip(ch); math.Abs(c.Scale.V-want) > want*1e-9 {
				why = fmt.Sprintf("CH%d's scale is %g, the picture has %g", ch+1, want, c.Scale.V)
			}
			if want := s.offV[ch] * s.probe[ch]; math.Abs(c.Position.V-want) > 1e-9+math.Abs(want)*1e-9 {
				why = fmt.Sprintf("CH%d's position is %g, the picture has %g", ch+1, want, c.Position.V)
			}
		}
		if s.st.TrigSource < s.nch && math.Abs(v.Trigger.Level.V-s.trigV) > 1e-9+math.Abs(s.trigV)*1e-9 {
			why = fmt.Sprintf("the level is %g, the picture has %g", s.trigV, v.Trigger.Level.V)
		}
	})
	for _, l := range [2]string{v.Notice.Line1, v.Notice.Line2} {
		if len([]rune(l)) > hdNoticeChars {
			why = fmt.Sprintf("a line of a notice is too long: %q", l)
		}
	}
	if v.State.Drawer && (v.Drawer.Page < 1 || v.Drawer.Page > max(v.Drawer.Pages, 1)) {
		why = fmt.Sprintf("page %d of %d", v.Drawer.Page, v.Drawer.Pages)
	}
	if v.State.Workspace > touchui.Mask {
		why = "no such workspace"
	}
	return why
}

// Reports of a glass that lost count: ends without a beginning, moves of
// contacts that never landed, the same place again, places off the glass.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func TestHDBrokenReports(t *testing.T) {
	r := newHDHand(t)
	was := r.h.settings()
	for _, p := range []image.Point{{}, {X: -50, Y: -50}, {X: 5000, Y: 5000}, {X: 400, Y: 300}} {
		r.finger(3, p, false, false)
		r.finger(3, p, true, false)
		r.finger(3, p.Add(image.Pt(90, 90)), true, false)
		r.finger(3, p, false, false)
		r.finger(3, p, false, false)
		r.c.Input(hal.InputEvent{Source: hal.FromTouch, Kind: hal.TouchEvent, Contact: 1 << 30, TouchX: p.X, TouchY: p.Y, Down: true})
	}
	r.same(was, "reports without a landing")
	if r.done() != 0 {
		t.Errorf("%d steps", r.done())
	}
}
