// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"image"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// Five hundred random changes, by knobs, keys, rows and drags, undone and done
// again in random runs: at every step of the list the settings are exactly what
// they were there (T8).
// TRLC-LINKS: REQ-DSO-407
func TestHDUndoAndRedoAreExact(t *testing.T) {
	synctest.Test(t, testHDUndoAndRedoAreExact)
}

// testHDUndoAndRedoAreExact is TestHDUndoAndRedoAreExact in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-407
func testHDUndoAndRedoAreExact(t *testing.T) {
	r := newHDHand(t)
	rnd := rand.New(rand.NewPCG(7, 11))
	rows := r.settable()
	at := []*hdSettings{r.h.settings()} // the settings after each step that is done
	var ahead []*hdSettings             // and after those that are undone, nearest first
	changed := 0
	// The level lines follow the selected channel and stay where the picture has
	// them: gone to the other channel and back, over a change of its scale, their
	// volts are others, and no step of the list did it. They are compared with those
	// of a state that no such way lies between.
	hops, on, strict := 0, at[0].Panel.CursorOf, 0
	hop := map[*hdSettings]int{at[0]: 0}
	look := func() *hdSettings {
		now := r.h.settings()
		if now.Panel.CursorOf != on {
			hops, on = hops+1, now.Panel.CursorOf
		}
		return now
	}
	same := func(want *hdSettings, when string) {
		t.Helper()
		now := look()
		if hop[want] == hops {
			strict++
		} else {
			like := *want
			like.Panel.CursorV, like.Panel.CursorOf = now.Panel.CursorV, now.Panel.CursorOf
			want = &like
		}
		r.same(want, when)
	}
	for i := 0; changed < 500 && i < 5000; i++ {
		before := r.h.settings()
		n := r.done()
		what := ""
		switch k := rnd.IntN(10); {
		case k < 4:
			knobs := slices.Sorted(slices.Values(Knobs()))
			what = knobs[rnd.IntN(len(knobs))]
			r.turn(what, rnd.IntN(9)-4)
		case k < 5:
			what = "drag"
			if _, ok := r.find("ground.1"); ok {
				r.drag("ground.1", image.Pt(0, 15), image.Pt(0, rnd.IntN(200)-100))
			}
		case k < 6:
			what = "workspace"
			r.key(softkeys[rnd.IntN(len(softkeys))])
		default:
			row := rows[rnd.IntN(len(rows))]
			what = row.id
			var vals []int
			r.h.with(func(f *hdFill) {
				if f.whyOff(row) == "" {
					vals = slices.Clone(f.opts(row, false).vals)
				}
			})
			if len(vals) == 0 {
				continue
			}
			r.later(time.Second)
			r.h.setRow(row, vals[rnd.IntN(len(vals))])
			r.work()
		}
		if d := r.differs(before); len(d) > 0 {
			changed++
			if r.done() != n+1 && n < 100 {
				t.Fatalf("%s changed %v in %d steps", what, d, r.done()-n)
			}
			now := look()
			hop[now] = hops
			at, ahead = append(at, now), nil
		} else if look(); r.done() != n {
			t.Fatalf("%s: a step %q without a change", what, r.step())
		}
		if rnd.IntN(8) > 0 {
			continue
		}
		for range rnd.IntN(12) { // back
			if r.done() == 0 {
				break
			}
			step := r.step()
			r.h.undo()
			ahead = append([]*hdSettings{at[len(at)-1]}, ahead...)
			at = at[:len(at)-1]
			same(at[len(at)-1], "Undo of "+step)
			if r.h.partly {
				t.Fatalf("Undo of %s says that not all came back", step)
			}
		}
		for range rnd.IntN(12) { // and forth
			if len(ahead) == 0 {
				break
			}
			r.h.redo(1)
			at, ahead = append(at, ahead[0]), ahead[1:]
			same(at[len(at)-1], "Redo of "+r.step())
		}
	}
	if changed < 500 {
		t.Errorf("only %d changes", changed)
	}
	if strict < 100 {
		t.Errorf("the level lines were compared after %d of the undone and redone steps only", strict)
	}
}

// settable are the rows whose choices are set at once.
// TRLC-LINKS: REQ-DSO-407
func (r *hdHand) settable() (l []*row) {
	seen := map[string]bool{}
	for i := range hdPlaces {
		row := rowByID[hdPlaces[i].row]
		if row == nil || row.set == nil || seen[row.id] || row.id == "acq.superres" {
			continue
		}
		seen[row.id] = true
		l = append(l, row)
	}
	return l
}

// Back to a step undoes it and all after it, at once; Redo of the n-th does all
// up to it. The taps of the Undo drawer do that.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func TestHDBackToAStep(t *testing.T) {
	r := newHDHand(t)
	at := []*hdSettings{r.h.settings()}
	for i := range 6 {
		r.turn("ch1pos", 1+i)
		at = append(at, r.h.settings())
	}
	r.open("undo", 1)
	r.tap("done.3")
	r.same(at[3], "back to the third step from the newest")
	if d, u := r.h.hist.Steps(); len(d) != 3 || len(u) != 3 {
		t.Errorf("%d done, %d undone", len(d), len(u))
	}
	r.tap("undone.2")
	r.same(at[5], "two done again")
	for r.done() > 0 {
		r.h.undo()
	}
	r.same(at[0], "all undone")
	if r.h.undo(); r.h.u.notice.lines[0] != "Nothing to undo" {
		t.Errorf("an empty list says %q", r.h.u.notice.lines[0])
	}
}

// Turns of one knob within 600 ms are one step, whose way back is to before the
// first and whose way forth is to after the last; later or of another they are
// not.
// TRLC-LINKS: REQ-DSO-407
func TestHDTurnsJoin(t *testing.T) {
	r := newHDHand(t)
	was := r.h.settings()
	for range 5 {
		r.clk.advance(300 * time.Millisecond)
		r.c.Input(knob("ch1pos", 1))
	}
	is := r.h.settings()
	if r.done() != 1 {
		t.Fatalf("five quick turns are %d steps", r.done())
	}
	r.h.undo()
	r.same(was, "Undo of the turns")
	r.h.redo(1)
	r.same(is, "Redo of the turns")
	r.turn("ch1pos", 1)
	r.c.Input(knob("triglevel", 1))
	if r.done() != 3 {
		t.Errorf("%d steps, want 3", r.done())
	}
}

// What someone else changed meanwhile stays when a step is undone.
// TRLC-LINKS: REQ-DSO-407
func TestHDUndoLeavesOtherChanges(t *testing.T) {
	r := newHDHand(t)
	r.turn("ch1pos", 3)
	if err := r.c.setOffsetTip(1, 2); err != nil { // a web page
		t.Fatal(err)
	}
	was := r.offset(1)
	r.h.undo()
	near(t, "CH1", r.offset(0), 0, 1e-6)
	near(t, "CH2, set by another", r.offset(1), was, 1e-6)
}

// Default setup is one step.
// TRLC-LINKS: REQ-DSO-407
func TestHDDefaultSetupIsOneStep(t *testing.T) {
	r := newHDHand(t)
	r.turn("ch1pos", 3)
	r.turn("tdiv", 1)
	r.h.setRow(rowByID[hdRowCursors], 1)
	was, n := r.h.settings(), r.done()
	r.key(KeyDefaultSetup)
	if r.done() != n+1 || !strings.HasPrefix(r.step(), "Default setup") {
		t.Fatalf("%d steps, %q", r.done()-n, r.step())
	}
	r.h.undo()
	r.same(was, "Undo of Default setup")
}

// The steps' names tell the settings apart, since turns join by name, and stand
// in a notice's line.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-417
func TestHDStepNames(t *testing.T) {
	by := map[string]string{}
	for id, name := range hdStepNames() {
		if name == "" || utf8.RuneCountInString(name) > hdNoticeChars {
			t.Errorf("row %s is called %q", id, name)
		}
		if by[name] != "" {
			t.Errorf("rows %s and %s are both %q", by[name], id, name)
		}
		by[name] = id
	}
	for ch := range maxChans {
		for p := range measParams {
			name := hdMeasStep(ch, p)
			if by[name] != "" {
				t.Errorf("%q names two steps", name)
			}
			by[name] = "a reading"
		}
	}
}

// Every part of the settings that is changed is given back: a field added to
// hdSettings must be restored too.
// TRLC-LINKS: REQ-DSO-407
func TestHDEveryPanelSettingIsRestored(t *testing.T) {
	r := newHDHand(t)
	r.c.resync() // as every change begins
	was := r.h.settings()
	v := reflect.ValueOf(&was.Panel).Elem()
	for f := range v.Type().Fields() {
		if f.Name == "Refs" || f.Name == "CursorHome" || f.Name == "Meas" {
			continue // whole things: the walk stores references and measurements
		}
		will := *was
		x := reflect.ValueOf(&will.Panel).Elem().FieldByIndex(f.Index)
		hdNudge(x)
		if hdSame(&was.Panel, &will.Panel) {
			t.Errorf("%s was not changed", f.Name)
			continue
		}
		r.h.restore(was, &will)
		now := r.h.settings()
		if y := reflect.ValueOf(&now.Panel).Elem().FieldByIndex(f.Index); !hdEqual(x, y) {
			t.Errorf("%s is %v, want %v", f.Name, y, x)
		}
		r.h.restore(now, was) // now: a channel that goes takes the trigger along
		if d := hdDiff(was, r.h.settings()); len(d) > 0 {
			t.Errorf("%s: %v did not come back", f.Name, d)
		}
	}
}

// hdNudge gives a setting another value.
// TRLC-LINKS: REQ-DSO-407
func hdNudge(x reflect.Value) {
	switch x.Kind() { //nolint:exhaustive // default: what the settings have none of
	case reflect.Bool:
		x.SetBool(!x.Bool())
	case reflect.Int:
		x.SetInt(x.Int() + 1)
	case reflect.Float64:
		x.SetFloat(x.Float()/2 + 0.125)
	case reflect.String:
		x.SetString(x.String() + "x")
	case reflect.Array:
		hdNudge(x.Index(0))
	case reflect.Struct:
		hdNudge(x.Field(0))
	default:
	}
}

// Every kind of notice ends as section 7 says.
// TRLC-LINKS: REQ-DSO-417
func TestHDHowNoticesEnd(t *testing.T) {
	r := newHDHand(t)
	none := func(when string, want bool) {
		t.Helper()
		if got := r.v.Notice.Line1 == ""; got != want {
			t.Errorf("%s: notice %q", when, r.says())
		}
	}
	r.turn("ch1pos", 1) // a change
	r.later(3900 * time.Millisecond)
	none("a change after 3.9 s", false)
	r.later(200 * time.Millisecond)
	none("a change after 4.1 s", true)
	r.turn("ch1pos", 1)
	r.turn("ch1vdiv", 1000)
	if r.turn("ch1vdiv", 1000); r.v.Notice.Line2 != "The range ends there" {
		t.Errorf("at its end: %q", r.says())
	}
	at := r.target("ch2")
	r.finger(0, at, true, true)
	none("a refusal after the next input", true)
	r.finger(0, at, false, false)
	r.key(KeyPrint) // no output
	if r.v.Notice.Line2 != "Picture not saved" {
		t.Fatalf("a failed picture: %q", r.says())
	}
	r.later(9 * time.Second)
	none("a failed picture after 9 s", false)
	r.later(2 * time.Second)
	none("a failed picture after 11 s", true)

	h := r.h // an offer: used by a tap on it
	h.setup(1, "save")
	h.publish()
	r.draw()
	if r.v.Notice.Line1 != "Setup 1 is in use" || r.v.Notice.Act == "" {
		t.Fatalf("a used setup: %q", r.says())
	}
	saves, ok := r.c.setups.(*hdSlots)
	if !ok {
		t.Fatal("not the rig's setups")
	}
	n := saves.saves
	r.tap(touchui.TargetNotice)
	if saves.saves != n+1 || r.v.Notice.Line2 != "Saved" {
		t.Errorf("the offer taken: %d saves, %q", saves.saves-n, r.says())
	}
	saves.fail = true
	h.saveSetup(1)
	h.publish()
	r.draw()
	if r.v.Notice.Line1 != "Setup 1 not saved" || r.v.Notice.Line2 != "No room" {
		t.Errorf("a failed save says %q", r.says())
	}
	r.tap(touchui.TargetNotice) // a failure that offers nothing: read, it goes
	none("a failed save that was tapped", true)
	if saves.saves != n+1 {
		t.Error("the tap that took the notice away saved")
	}
}

// The offer to write over a used setup or reference goes when its drawer closes
// or changes, and after ten seconds: until then it would hide what the scope
// says, and a later tap would write over the setup.
// TRLC-LINKS: REQ-DSO-417
func TestTheOfferToReplaceEnds(t *testing.T) {
	synctest.Test(t, testTheOfferToReplaceEnds)
}

// testTheOfferToReplaceEnds is TestTheOfferToReplaceEnds in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-417
func testTheOfferToReplaceEnds(t *testing.T) {
	r := newHDHand(t)
	if err := r.c.storeRef(0); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		drawer, says string
		offer        func()
	}{
		{hdDrawSetups, "Setup 1 is in use", func() { r.h.setup(1, "save") }},
		{hdDrawRef, "R1 is in use", func() { r.h.act("cmp.store_a", 0) }},
	} {
		for _, e := range []struct {
			name string
			do   func()
			gone bool
		}{
			{"9 s", func() { r.later(9 * time.Second) }, false},
			{"11 s", func() { r.later(11 * time.Second) }, true},
			{"the drawer closed", func() { r.h.closeAll(); r.later(0) }, true},
			{"another drawer", func() { r.open(hdDrawTime, 1); r.later(0) }, true},
		} {
			r.open(x.drawer, 1)
			x.offer()
			r.later(0)
			if r.v.Notice.Line1 != x.says || r.v.Notice.Act == "" {
				t.Fatalf("no offer: %q", r.says())
			}
			e.do()
			if gone := r.v.Notice.Act == ""; gone != e.gone {
				t.Errorf("%s, %s: gone %v, says %q", x.says, e.name, gone, r.says())
			}
			r.h.u.notice = hdNotice{}
		}
	}
}

// A new trigger source keeps the level that is on its screen, and gives one
// that is off it the middle, and says so; one step either way.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-417
func TestHDTheLevelAtANewSource(t *testing.T) {
	r := newHDHand(t)
	if err := r.c.setTrigLevelV(1); err != nil {
		t.Fatal(err)
	}
	level := r.level()
	r.h.edge(1, true)
	near(t, "a level on both screens", r.level(), level, 1)
	r.h.edge(0, true)
	for range 30 { // small enough for the level, great enough for the signal
		if r.v.Channels[1].Scale.V > .11 {
			r.h.stepRow(rowByID[hdVdivIDs[1]], -1)
			r.draw()
		}
	}
	r.h.u.Input()
	was, n := r.h.settings(), r.done()
	if _, in, _ := r.h.levelIn(1); in {
		t.Fatal("the level is on CH2's screen")
	}
	r.h.edge(1, true)
	if _, in, _ := r.h.levelIn(1); !in {
		t.Errorf("the level is %g V, off the new source's screen", r.level())
	}
	if l := r.h.u.notice; !strings.HasPrefix(l.lines[0], "Level set to ") || !strings.Contains(l.lines[1], " was off CH2's") {
		t.Errorf("the notice says %q, %q", l.lines[0], l.lines[1])
	}
	if r.done() != n+1 {
		t.Errorf("%d steps", r.done()-n)
	}
	r.h.undo()
	r.same(was, "Undo of the source")
}

// The touch layout has Undo on the screen: a key pressed again does again what
// it did, and never takes it back. Recall twice is the setup, Default setup
// twice the new scope, Store twice what is on the screen.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-401, REQ-DSO-407
func TestHDAgainIsNoUndo(t *testing.T) {
	r := newHDHand(t)
	acts := map[string]func(){
		"Recall":            func() { r.h.setup(1, "recall") },
		"Default setup":     func() { r.h.key(KeyDefaultSetup, true) },
		"Factory reset":     func() { _ = r.c.factoryResetKey() },
		"Store reference":   func() { _ = r.c.replaceRef(0) },
		"Clear reference":   func() { _ = r.c.clearRefUndo(0) },
		"Clear references":  func() { _ = r.c.clearRefsUndo() },
		"Recall on the web": func() { _ = r.c.recallSlot(1) },
	}
	for name, do := range acts {
		set(t, r.c, hdVdivIDs[0], "5V")
		_ = r.c.storeRef(0)
		r.later(1)
		do()
		r.later(1)
		once, said := r.h.settings(), r.says()
		do()
		r.later(1)
		if d := hdDiff(once, r.h.settings()); len(d) > 0 && name != "Store reference" {
			t.Errorf("%s again changes %v", name, d)
		}
		if !r.c.snap().refHas[0] && name == "Store reference" {
			t.Errorf("%s again takes it away", name)
		}
		if now := r.says(); name == "Recall" && now != said {
			t.Errorf("%s says %q, then %q", name, said, now)
		}
	}
}

// A channel switched off takes its readers and the trigger with it: the notice
// tells all of that, however much it is.
// TRLC-LINKS: REQ-DSO-300, REQ-DSO-401, REQ-DSO-417
func TestHDANoticeTellsAllThatWent(t *testing.T) {
	r := newHDHand(t)
	set(t, r.c, "ch3.on", "on")
	set(t, r.c, "trig.type", "Pulse")
	r.c.eng.SetTrigSource(2)
	set(t, r.c, "bus.protocol", "UART")
	set(t, r.c, "bus.source", "CH3")
	r.show(toneFrame(""))
	r.h.Tick()
	r.h.setRow(rowByID["ch3.on"], 0)
	r.h.publish()
	r.draw()
	n := r.v.Notice
	all := strings.Join(append([]string{n.Line1, n.Line2}, n.More[:]...), " ")
	for _, want := range []string{"CH3 off", "rigger on CH1", "decode off"} {
		if !strings.Contains(all, want) {
			t.Errorf("the notice %q does not say %q", all, want)
		}
	}
	if n.More[0] != "" {
		t.Errorf("the notice does not fit its two lines: %q", all)
	}
}

// The delay ends at five divisions; the notice there says what shows the rest
// of the record, and Zoom, which looks into the screen, is not that.
// TRLC-LINKS: REQ-DSO-404, REQ-DSO-417
func TestHDTheEndOfTheDelaySaysMore(t *testing.T) {
	r := newHDHand(t)
	said := false
	for range 400 {
		r.turn("horizpos", 5)
		said = said || strings.Contains(r.says(), "A longer time/div has more")
	}
	if !said {
		t.Errorf("at the end it says %q", r.says())
	}
}
