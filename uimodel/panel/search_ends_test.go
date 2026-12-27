// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/superres"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// allSettings is every setting: the rows of the sheets, run and sweep.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func allSettings(c *Controller) map[string]rowState {
	s := c.snap()
	all := map[string]rowState{"running": {n: b2ic(s.st.Running)}, "norm": {n: b2ic(s.st.Norm)}, "single": {n: b2ic(s.st.Single)}}
	eachRow(s, func(r *row) { all[r.id] = stateOf(s, r) })
	return all
}

// settingsDiffer names the settings of a that are others in b.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func settingsDiffer(a, b map[string]rowState) []string {
	var out []string
	for id, x := range a {
		if y, ok := b[id]; !ok || !x.is(y) {
			out = append(out, id)
		}
	}
	for id := range b {
		if _, ok := a[id]; !ok {
			out = append(out, id+" (new)")
		}
	}
	slices.Sort(out)
	return out
}

// searchBench is a scope in workspace ws set up by hand in everything AUTO
// changes, over line on both channels; dead stops its captures.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func searchBench(t *testing.T, ws wsview.WS, line func(t float64, ch int) float64) (b *simBench, dead *atomic.Bool, before map[string]rowState) {
	t.Helper()
	b = newSimBench(t, func(tt, _ float64, ch int) float64 { return line(tt, ch) })
	dead = &atomic.Bool{}
	source := b.c.frameFn
	b.c.frameFn = func(fn func(*sample.Frame)) {
		if !dead.Load() {
			source(fn)
		}
	}
	c := b.c
	for _, x := range [][2]string{{"bus.protocol", "SPI"}, {"bus.spi_mode", "3"}, {"trig.mode", "Normal"}, {"trig.edge", "C2 Fall"}, {"acq.mode", "Average"}} {
		set(t, c, x[0], x[1])
	}
	c.setVdiv(0, nearestLadderStep(testLadder, 0.2))
	c.setVdiv(1, nearestLadderStep(testLadder, 1))
	c.lv.SetOffset(0, -0.3)
	c.lv.SetOffset(1, 0.7)
	c.lv.SetTrigLevel(0.25, 1)
	_ = c.setTrigPos(0.3)
	c.setTdivNearest(2e-3)
	c.mu.Lock()
	c.ui.ws = ws
	c.mu.Unlock()
	c.resync()
	return b, dead, allSettings(c)
}

// pressAuto presses AUTO and waits until it searches for the bus (inSearch)
// or sweeps.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func pressAuto(t *testing.T, c *Controller, inSearch bool) {
	t.Helper()
	c.button(KeyAuto)
	c.keyUp(KeyAuto)
	for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		c.mu.Lock()
		auto, search := c.autosetBusy, c.ui.busDetecting
		c.mu.Unlock()
		if !auto {
			break
		}
		if search == inSearch {
			time.Sleep(150 * time.Millisecond) // into it: settings are changed
			return
		}
	}
	t.Fatal("AUTO ended before the test could end it: it proves nothing")
}

// autoEnds waits for AUTO's end.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func autoEnds(t *testing.T, c *Controller) {
	t.Helper()
	for end := time.Now().Add(5 * time.Minute); c.AutosetBusy(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("AUTO never ended")
		}
	}
	synctest.Wait()
}

// tone is a sine no bus decoder names; still is a line without a signal.
var (
	tone  = func(t float64, _ int) float64 { return 1.2 * math.Sin(2*math.Pi*1e4*t) }
	still = func(float64, int) float64 { return 0 }
)

// An AUTO that frames nothing leaves every setting exactly as it was, however
// it ends: without a signal, without a bus, without captures, or by any key
// or knob but Print and Help - in the sweep and in the search for the bus.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func TestAutoThatFramesNothingLeavesEverySetting(t *testing.T) {
	t.Parallel()
	check := func(t *testing.T, c *Controller, before map[string]rowState) {
		t.Helper()
		after := allSettings(c)
		for _, id := range settingsDiffer(before, after) {
			t.Errorf("%s was %+v, is %+v", id, before[id], after[id])
		}
	}
	for _, tc := range []struct {
		name string
		ws   wsview.WS
		line func(float64, int) float64
		dead bool
	}{
		{"BUS, no bus", wsview.Bus, tone, false},
		{"BUS, no signal", wsview.Bus, still, false},
		{"BUS, no captures", wsview.Bus, tone, true},
		{"SCOPE, no signal", wsview.Scope, still, false},
		{"SCOPE, no captures", wsview.Scope, tone, true},
		{"SPECTRUM, no signal", wsview.Spectrum, still, false},
		{"MEASURE, no signal", wsview.Measure, still, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b, dead, before := searchBench(t, tc.ws, tc.line)
				dead.Store(tc.dead)
				b.c.button(KeyAuto)
				b.c.keyUp(KeyAuto)
				autoEnds(t, b.c)
				check(t, b.c, before)
				if s := b.c.snap(); tc.ws == wsview.Bus && !tc.dead && !strings.Contains(s.ui.busNote, "decode stays SPI") {
					t.Errorf("the note says %q", s.ui.busNote)
				}
			})
		})
	}
	names := slices.Sorted(slices.Values(append(Keys(), Knobs()...)))
	for _, inSearch := range []bool{false, true} {
		for _, name := range names {
			if name == KeyPrint || name == KeyHelp || name == KeyAuto {
				continue
			}
			t.Run(name+choose(inSearch, " in the search", " in the sweep"), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					b, _, before := searchBench(t, wsview.Bus, tone)
					if !b.c.hasKey(name) {
						return
					}
					pressAuto(t, b.c, inSearch)
					if busy := b.c.leave(name); busy {
						t.Fatal("AUTO runs on")
					}
					check(t, b.c, before)
				})
			})
		}
	}
	for _, name := range []string{KeyPrint, KeyHelp} {
		if stopsAuto(name) {
			t.Errorf("%s ends AUTO", name)
		}
	}
}

// The captures stop while AUTO searches, and a channel is switched off (from
// SCPI: AUTO refuses a page's changes): the rest is as before, the channel off.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func TestAutoEndsWithTheChannelSwitchedOff(t *testing.T) {
	t.Parallel()
	for _, captures := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			b, dead, before := searchBench(t, wsview.Bus, tone)
			pressAuto(t, b.c, true)
			if err := rowByID["ch2.on"].set(b.c, 0); err != nil {
				t.Fatal(err)
			}
			dead.Store(!captures)
			autoEnds(t, b.c)
			if d := settingsDiffer(before, allSettings(b.c)); !slices.Equal(d, []string{"ch2.on"}) {
				t.Errorf("captures %v: other settings than the channel changed: %v", captures, d)
			}
		})
	}
}

// An AUTO that finds the bus changes what frames it, and no more.
// TRLC-LINKS: REQ-DSO-223
func TestAutoThatFindsTheBusChangesWhatFramesIt(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c, _, _ := newEnvRig(t)
		c.mu.Lock()
		c.ui.ws = wsview.Bus
		c.mu.Unlock()
		before := allSettings(c)
		press(t, c, KeyAuto)
		autoEnds(t, c)
		if s := c.snap(); s.decProto != framecalc.ProtoUART {
			t.Fatalf("found %s: %s", protoName(s.decProto), s.ui.busNote)
		}
		for _, id := range settingsDiffer(before, allSettings(c)) {
			if !autoRow(id) && id != "norm" && id != "running" {
				t.Errorf("%s changed", id)
			}
		}
	})
}

// A knob turned while AUTO runs ends it and then acts, on the settings from
// before: the scope's own, one injected and a remote panel's, in the sweep
// and in the search.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-137, REQ-DSO-162, REQ-DSO-223
func TestAKnobEndsAutoAndActs(t *testing.T) {
	t.Parallel()
	turn := map[string]func(c *Controller, knob string){
		"own": func(c *Controller, knob string) {
			c.Input(hal.InputEvent{Source: hal.FromPanel, Kind: hal.KnobEvent, Knob: knob, Steps: 1})
		},
		"injected": func(c *Controller, knob string) { c.resync(); c.lcdKnob(knob, 1, 1) },
		"remote": func(c *Controller, knob string) {
			if r := c.RemoteKnob(knob, 1, 1, false); !r.OK {
				panic(r.Error)
			}
		},
	}
	want := map[string]string{KnobTdiv: "time.tdiv", KnobCh1Vdiv: "ch1.vdiv", KnobCh2Pos: "ch2.offset", KnobTrigLevel: "trig.level"}
	for from, do := range turn {
		for knob, id := range want {
			for _, inSearch := range []bool{false, true} {
				t.Run(from+" "+knob+choose(inSearch, " in the search", " in the sweep"), func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						still, _, _ := searchBench(t, wsview.Bus, tone)
						do(still.c, knob)
						stepped := allSettings(still.c) // the same turn without AUTO
						b, _, before := searchBench(t, wsview.Bus, tone)
						pressAuto(t, b.c, inSearch)
						at := time.Now()
						do(b.c, knob)
						if b.c.AutosetBusy() || time.Since(at) > time.Second {
							t.Fatalf("AUTO busy %v %s after the turn", b.c.AutosetBusy(), time.Since(at))
						}
						now := allSettings(b.c)
						if d := settingsDiffer(stepped, now); len(d) > 0 {
							t.Errorf("not as the turn alone leaves them: %v", d)
						}
						if now[id].is(before[id]) {
							t.Errorf("%s did not move", id)
						}
					})
				})
			}
		}
	}
}

// A search for a bus by itself (Auto-detect) ends by a knob that changes what
// it reads; Adjust moves on in menus and lists beside it.
// TRLC-LINKS: REQ-DSO-214
func TestAKnobEndsTheBusSearch(t *testing.T) {
	t.Parallel()
	for knob, ends := range map[string]bool{KnobTdiv: true, KnobCh1Vdiv: true, KnobTrigLevel: true, KnobAdjust: false} {
		synctest.Test(t, func(t *testing.T) {
			b, _, _ := searchBench(t, wsview.Bus, tone)
			b.c.eng.SetAcqMode(engine.AcqNormal)
			b.c.autoDecodeBus()
			time.Sleep(50 * time.Millisecond)
			if !b.c.searching() {
				t.Fatal("no search to end")
			}
			b.c.lcdKnob(knob, 1, 1)
			if b.c.searching() == ends {
				t.Errorf("%s: searching %v", knob, b.c.searching())
			}
			for b.c.searching() {
				time.Sleep(20 * time.Millisecond)
			}
			synctest.Wait()
		})
	}
}

// Adjust moves a selection: beside AUTO it moves the rows of an open menu, and
// with nothing open it does nothing, a remote's answered so. A value it has
// open in the menu is a setting: it ends AUTO first.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-137, REQ-DSO-213
func TestAdjustBesideAuto(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		name         string
		inSearch     bool
		menu, edited bool
	}{
		{"nothing open, in the sweep", false, false, false},
		{"nothing open, in the search", true, false, false},
		{"a menu, in the sweep", false, true, false},
		{"a menu, in the search", true, true, false},
		{"a value, in the search", true, true, true},
	} {
		t.Run(x.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b, _, before := searchBench(t, wsview.Bus, tone)
				pressAuto(t, b.c, x.inSearch)
				row := ""
				if x.menu {
					b.c.mu.Lock() // as it stands open; opening it by its key ends AUTO
					b.c.ui.open, b.c.ui.edit = true, x.edited
					b.c.mu.Unlock()
					b.c.resync()
					row = b.c.PanelStatus().Sheet.Row.ID
				}
				b.c.lcdKnob(KnobAdjust, 1, 1)
				if got := !b.c.AutosetBusy(); got != x.edited {
					t.Errorf("AUTO ended: %v", got)
				}
				if moved := x.menu && b.c.PanelStatus().Sheet.Row.ID != row; moved != (x.menu && !x.edited) {
					t.Errorf("the selection moved: %v, from %q", moved, row)
				}
				if !x.menu {
					if r := b.c.RemoteKnob(KnobAdjust, 1, 1, false); r.OK || r.Error != autosetRefusal {
						t.Errorf("a remote's: %+v", r)
					}
				}
				if x.edited {
					return
				}
				b.c.lcdKnob(KnobTdiv, 1, 1) // ends it: the settings from before are back
				autoEnds(t, b.c)
				for _, id := range settingsDiffer(before, allSettings(b.c)) {
					if !strings.HasPrefix(id, "time.") {
						t.Errorf("changed: %s", id)
					}
				}
			})
		})
	}
}

// A scope that has ended begins no Auto and no search, and says so: a setting
// made after it is taken at once, not refused after a wait for work that never
// started.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-212
func TestNoWorkOnAScopeThatEnded(t *testing.T) {
	for name, begin := range map[string]func(*Controller){
		"Auto": (*Controller).autoset, "Auto in Bus": (*Controller).busAuto, "a search": (*Controller).autoDecode,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b, _, _ := searchBench(t, wsview.Bus, tone)
				<-b.c.End()
				begin(b.c)
				at := time.Now()
				if r := b.c.SheetSet("time.tdiv", "1ms", ""); !r.OK || time.Since(at) > 0 {
					t.Errorf("a setting after it took %v: %+v", time.Since(at), r)
				}
			})
		})
	}
}

// Nor does it begin a mask or a stack: nothing says that it builds one for
// ever, and another can be asked for.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-139, REQ-DSO-140, REQ-DSO-141
func TestNoBuildOnAScopeThatEnded(t *testing.T) {
	const n = 256
	sig := make([]uint8, n)
	for i := range sig {
		sig[i] = uint8(60 + 130*(i/64%2))
	}
	rig := func(t *testing.T) *Controller {
		t.Helper()
		_, base, fe := newC(t)
		c := newCtl(&fpgaFakeEng{fakeEng: base, requests: make(chan superres.StackRequest, 1)}, fe, testTdivs, 500e-6, t.Logf)
		c.SetFrameSource(func(fn func(*sample.Frame)) {
			fn(&sample.Frame{Seq: 1, TriggerAt: 64, SampleS: 2e-9, Traces: []sample.Trace{{Codes8: sig, Valid: n}, {Ch: 1, Codes8: sig, Valid: n}}})
		})
		<-c.End()
		return c
	}
	for _, x := range []struct {
		name    string
		begin   func(*Controller)
		running func(*Controller) bool
	}{
		{"a mask", (*Controller).maskBuildStart, func(c *Controller) bool { return c.maskBuilding }},
		{"a stack", func(c *Controller) { c.srKick() }, func(c *Controller) bool { return c.srActive || c.srSeeding || c.srSeederOn }},
		{"a stack's seed", func(c *Controller) {
			c.looping.Store(true)
			c.srKick()
			c.looping.Store(false)
		}, func(c *Controller) bool { return c.srActive || c.srSeeding || c.srSeederOn }},
		{"the FPGA's stack", func(c *Controller) { _ = c.srFPGARun() }, func(c *Controller) bool { return c.srActive || c.srFPGABusy || c.srFPGACancel != nil }},
	} {
		t.Run(x.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := rig(t)
				x.begin(c)
				c.mu.Lock()
				defer c.mu.Unlock()
				if x.running(c) {
					t.Errorf("it runs: mask %q, stack %q", c.maskMsg, c.srStatus)
				}
			})
		})
	}
}

// AUTO in BUS whose search was dropped without a press of AUTO puts its settings
// back as well.
// TRLC-LINKS: REQ-DSO-223
func TestADroppedSearchPutsAutosSettingsBack(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b, _, before := searchBench(t, wsview.Bus, tone)
		pressAuto(t, b.c, true)
		b.c.dropSearch()
		autoEnds(t, b.c)
		if d := settingsDiffer(before, allSettings(b.c)); len(d) > 0 {
			t.Errorf("not as before: %v", d)
		}
	})
}
