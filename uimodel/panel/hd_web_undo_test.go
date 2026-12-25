// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/uimodel"
)

// press presses a button of a drawer by its text.
// TRLC-LINKS: REQ-DSO-418
func (w *webRig) press(id, row, button string) uimodel.DrawerResult {
	w.t.Helper()
	w.d = w.p.Drawers(0)
	for _, d := range w.d.Drawers {
		for n, pg := range d.Pages {
			for _, x := range pg.Controls {
				if i := slices.Index(x.Options, button); d.ID == id && x.Row == row && i >= 0 {
					return w.p.Use(uimodel.DrawerCall{Op: uimodel.DrawerOpPress, Drawer: id, Page: n + 1, Slot: x.Slot, Row: row, N: i + 1})
				}
			}
		}
	}
	w.t.Fatalf("no button %q of %s in %s", button, row, id)
	return uimodel.DrawerResult{}
}

// An Auto setup that a page began is one step, made when the sweep has ended:
// what somebody then changes at the scope is
// not in it, and undoing it gives back the settings before.
// TRLC-LINKS: REQ-DSO-418
func TestTouchPageAutoSetupIsOneStep(t *testing.T) {
	w := newWebRig(t)
	set := func(id string, v any) {
		t.Helper()
		if r := w.c.SheetSet(id, v, ""); !r.OK {
			t.Fatal(r.Error)
		}
	}
	first := w.values()
	// a sweep as Autoset runs it, ended by hand: from is the state before it
	from := w.c.markChanges()
	c := w.c
	stop := make(chan struct{})
	before := w.p.keep(rowByID["sys.autoset"])
	c.mu.Lock()
	c.autosetBusy, c.autosetStop, c.autosetFrom = true, stop, from
	c.autosetRun++
	run := c.autosetRun
	c.mu.Unlock()
	w.p.steps.sweep = &pageSweep{number: run, before: before, main: "sys.autoset", name: "Auto setup"}

	if d := w.p.Drawers(0); d.Busy != "Auto setup is running" {
		t.Errorf("during the sweep: busy %q", d.Busy)
	}
	if err := rowByID["ch1.offset"].setN(c, 1); err != nil { // the sweep's own changes
		t.Fatal(err)
	}
	if err := c.setNorm(true); err != nil {
		t.Fatal(err)
	}
	if d := w.p.Drawers(0); len(d.Done) != 0 {
		t.Errorf("a step before the sweep's end: %v", d.Done)
	}
	c.endAutoset(stop)
	set("ch2.coupling", 1) // at the scope, afterwards
	d := w.p.Drawers(0)
	if len(d.Done) != 1 || d.Done[0].Name != "Auto setup" || d.Busy != "" {
		t.Fatalf("steps %v, busy %q", d.Done, d.Busy)
	}
	if r := w.p.Use(uimodel.DrawerCall{Op: uimodel.DrawerOpUndo}); !r.OK {
		t.Fatal(r.Error)
	}
	if l := differ(first, w.values()); len(l) != 1 || !strings.HasPrefix(l[0], "ch2.coupling") {
		t.Errorf("undone, but %v; only the scope's own change stays", l)
	}
}

// What a clearing took comes back with its Undo, and is cleared again by Redo;
// one that the scope has stored since is not touched.
// TRLC-LINKS: REQ-DSO-418
func TestTouchPageUndoGivesBackWhatWasCleared(t *testing.T) {
	w := newWebRig(t)
	undo := func(op string) {
		t.Helper()
		if r := w.p.Use(uimodel.DrawerCall{Op: op}); !r.OK {
			t.Fatalf("%s: %s", op, r.Error)
		}
	}
	has := func() (a, b bool) { s := w.c.snap(); return s.refHas[0], s.refHas[1] }
	fr := toneFrame("")
	fr.Seq = 2
	w.c.OnFrame(fr)
	if err := w.c.storeRef(0); err != nil {
		t.Fatal(err)
	}
	if r := w.press("reference", "cmp.clear_refs", "Clear R1 and R2"); !r.OK || r.Step == nil || r.Step.Name != "Reference: clear R1 and R2" {
		t.Fatalf("%q %+v", r.Error, r.Step)
	}
	if a, _ := has(); a {
		t.Fatal("R1 was not cleared")
	}
	undo(uimodel.DrawerOpUndo)
	if a, b := has(); !a || b {
		t.Errorf("undone: R1 %v, R2 %v", a, b)
	}
	undo(uimodel.DrawerOpRedo)
	if a, _ := has(); a {
		t.Error("done again: R1 is there")
	}
	if err := w.c.storeRef(0); err != nil { // the scope's own, a new one
		t.Fatal(err)
	}
	fresh := w.c.refs[0].gen
	undo(uimodel.DrawerOpUndo)
	if w.c.refs[0].gen != fresh {
		t.Error("Undo put the old reference over the one stored since")
	}

	w.c.eng.SetMask(&engine.Mask{})
	if !w.c.eng.Snapshot().MaskSet {
		t.Fatal("no mask to clear")
	}
	if r := w.press("mask", "cmp.clear_mask", "Clear mask"); !r.OK || w.c.eng.Snapshot().MaskSet {
		t.Fatalf("the mask is still there: %q", r.Error)
	}
	undo(uimodel.DrawerOpUndo)
	if !w.c.eng.Snapshot().MaskSet {
		t.Error("the mask did not come back")
	}
	undo(uimodel.DrawerOpRedo)
	if w.c.eng.Snapshot().MaskSet {
		t.Error("the mask was not cleared again")
	}
}

// fakeSwitches are the screen's two switches.
type fakeSwitches map[string]bool

// TRLC-LINKS: REQ-DSO-418
func (f fakeSwitches) HDSwitch(row string) bool { return f[row] }

// TRLC-LINKS: REQ-DSO-418
func (f fakeSwitches) SetHDSwitch(row string, on bool) { f[row] = on }

// Focus and the touch lock are the screen's: they cannot be used without it,
// and with it they are switches that are no step.
// TRLC-LINKS: REQ-DSO-418
func TestTouchPageScreenSwitches(t *testing.T) {
	w := newWebRig(t)
	for _, row := range []string{hdFocus, hdLock} {
		call, ct := w.find("tools", row, "")
		call.Op, call.N = uimodel.DrawerOpChoose, 1
		if r := w.p.Use(call); r.OK || r.Error != "Only at the scope" || ct.Off != "Only at the scope" {
			t.Errorf("%s without the screen: %v %q, dim %q", row, r.OK, r.Error, ct.Off)
		}
		sw := fakeSwitches{}
		p := NewTouchPage(w.c, sw)
		for _, n := range []int{1, 0} {
			call.N = n
			if r := p.Use(call); !r.OK || r.Step != nil || sw[row] != (n == 1) || len(r.Done) != 0 {
				t.Errorf("%s to %d: %q, step %v, now %v", row, n, r.Error, r.Step, sw[row])
			}
		}
	}
}

// Pages that read and change the drawers beside the running panel, which
// changes settings itself, neither race nor block.
// TRLC-LINKS: REQ-DSO-418
func TestTouchPageBesideThePanel(t *testing.T) {
	w := newWebRig(t)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { w.c.Run(stop, nil); close(done) }()
	defer func() { close(stop); <-done }()
	call, _ := w.find("ch1", "ch1.coupling", "")
	call.Op = uimodel.DrawerOpChoose
	var wg sync.WaitGroup
	for k := range 4 {
		wg.Go(func() {
			for i := range 12 {
				switch k {
				case 0:
					w.p.Drawers(i & 1)
				case 1:
					c := call
					c.N = 1 + i%3
					if r := w.p.Use(c); !r.OK {
						t.Errorf("%d: %s", i, r.Error)
					}
				case 2:
					w.p.Use(uimodel.DrawerCall{Op: []string{uimodel.DrawerOpUndo, uimodel.DrawerOpRedo}[i&1]})
				case 3:
					w.c.SheetSet("ch2.offset", float64(i)/10, "")
				}
			}
		})
	}
	wg.Wait()
	if v := w.values()["ch2.offset"].f; math.Abs(v-1.1) > .02 {
		t.Errorf("the scope's own setting ended at %g", v)
	}
}

// A scope without a roll says that, not a time/div it does not have.
// TRLC-LINKS: REQ-DSO-418
func TestTouchRollReason(t *testing.T) {
	w := newWebRig(t)
	if _, ct := w.find("time", "time.roll", ""); ct.Off != "No roll here" {
		t.Errorf("%q", ct.Off)
	}
}

// A setting a page makes in a drawer ends the Auto setup that runs, and is
// made on the settings from before.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-418
func TestATouchPagesSettingEndsAuto(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWebRig(t)
		c, stop := w.c, make(chan struct{})
		offset, was := rowText(c, "ch1.offset"), rowText(c, "ch1.coupling")
		from := c.markChanges()
		c.mu.Lock()
		c.autosetBusy, c.autosetStop, c.autosetFrom = true, stop, from
		c.autosetRun++
		c.mu.Unlock()
		if err := rowByID["ch1.offset"].setN(c, 1); err != nil { // the sweep's own change
			t.Fatal(err)
		}
		go func() {
			<-stop
			if err := rowByID["ch1.offset"].setN(c, 0); err != nil { // and its restore
				t.Error(err)
			}
			c.endAutoset(stop)
		}()
		call, _ := w.find("ch1", "ch1.coupling", "")
		call.Op, call.N = uimodel.DrawerOpChoose, 2
		if r := w.p.Use(call); !r.OK || c.AutosetBusy() {
			t.Fatalf("%v %q, Auto runs %v", r.OK, r.Error, c.AutosetBusy())
		}
		if now := rowText(c, "ch1.coupling"); now == was || rowText(c, "ch1.offset") != offset {
			t.Errorf("coupling %s, was %s; offset %s, was %s", now, was, rowText(c, "ch1.offset"), offset)
		}
	})
}
