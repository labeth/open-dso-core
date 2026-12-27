// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/settings"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// undoRig is a HAL scope with a mask test and a setup memory, everything on
// it set to what no factory setting is.
type undoRig struct {
	c    *Controller
	m    *instrument.Model
	mask *engine.FrameMask
	clk  *testClock
}

// TRLC-LINKS: REQ-DSO-136
func newUndoRig(t *testing.T, chans int) *undoRig {
	t.Helper()
	b := halfake.New(halfake.Config{Channels: chans})
	st := instrument.State{TimeDivS: 1e-3, Running: true, Qual: instrument.TrigQual{PulseLvl: .5, SlopeLo: .2, SlopeHi: .8, VideoNeg: true}}
	for range chans {
		st.Channels = append(st.Channels, hal.Channel{On: true, VoltsDiv: 1, Probe: 1, Impedance: 1e6})
	}
	r := &undoRig{m: instrument.New(st, nil), mask: &engine.FrameMask{}}
	s := NewHALScope(r.m, b, "open-dso test scope").WithMask(r.mask)
	r.m.SetTimebases(s.Tdivs())
	c := New(s.Engine(), s.Analog(), s.Levels(), s.Hardware(), s.Tdivs(), st.TimeDivS, t.Logf)
	r.c, r.clk = c, withClock(c)
	collect := func() settings.Settings {
		return settings.Collect(s.Engine(), s.Settings(), c, settings.ModelLevel{Model: r.m})
	}
	c.SetSetupMemory(settings.Slots{KV: &memKV{}, Collect: collect, Apply: func(st settings.Settings) {
		settings.Apply(st, s.Engine(), s.Settings(), c, settings.ModelLevel{Model: r.m}, t.Logf)
	}})
	return r
}

// dirty sets the rig up.
// TRLC-LINKS: REQ-DSO-136
func (r *undoRig) dirty(t *testing.T) {
	t.Helper()
	c := r.c
	for _, kv := range [][2]string{
		{"sys.skin", "Copper"},
		{"trig.pulse_when", "In range"},
		{"trig.pulse_min", "20us"},
		{"trig.pulse_max", "150us"},
		{"bus.protocol", "I2C"},
		{"trig.type", "Pulse"},
		{"time.tdiv", "200us"},
		{"cmp.math", "C1-C2"},
		{"meas.readouts", "On"},
		{"curs.mode", "Volts"},
		{"trig.holdoff", "300us"},
		{"ch1.vdiv", "200mV"},
		{"ch1.offset", "0.3V"},
		{"ch2.coupling", "AC"},
		{"ch2.probe", "10x"},
	} {
		if res := c.SheetSet(kv[0], nil, kv[1]); !res.OK {
			t.Fatalf("%s: %s", kv[0], res.Error)
		}
	}
	if err := c.setMatchTokens([]string{"A5", "??", "01"}); err != nil {
		t.Fatal(err)
	}
	c.lv.SetTrigLevel(0.21, 0)
	c.eng.SetTrigPosFrac(0.3)
	c.eng.SetAvgCount(8)
	c.eng.SetEresLen(3)
	if e, ok := c.eng.(interface{ SetPrecisionRate(float64) float64 }); ok {
		e.SetPrecisionRate(62.5e6)
	}
	c.mu.Lock()
	c.meas = []measItem{{ch: 1, param: 3}, {ch: 0, param: 7}}
	c.refs[0] = refWave{has: true, show: true, tdiv: 200e-6, gen: 1}
	c.refs[0].cs[0] = []uint8{1, 2, 3}
	c.refGen, c.ui.hasMaster, c.ui.masterN = 1, true, 64
	c.mu.Unlock()
	lo, hi := make([]uint8, 100), make([]uint8, 100)
	for i := range hi {
		hi[i] = 200
	}
	c.eng.SetMask(engine.BuildMaskFromEnvelope(lo, hi, 100, 0, 1, 0))
	c.eng.SetMaskMode(2)
	tapKey(c, KeyF4)
	tapKey(c, KeyDisplay) // the focus view
}

// state is everything an undo must bring back, as text.
// TRLC-LINKS: REQ-DSO-136
func (r *undoRig) state() string {
	c := r.c
	js, err := json.Marshal(r.m.State()) // the values, not the pointers to them
	if err != nil {
		panic(err)
	}
	m := strings.ReplaceAll(string(js), ",", ",\n")
	view := c.SettingsView()
	st := c.eng.Snapshot()
	env := r.mask.MaskEnvelope()
	c.mu.Lock()
	defer c.mu.Unlock()
	refs := c.refs
	for i := range refs {
		refs[i].gen = 0
	}
	masked := "no mask"
	if env != nil {
		masked = fmt.Sprintf("mask %v %v %d", env.Lo, env.Hi, st.MaskMode)
	}
	return strings.Join([]string{
		m, fmt.Sprintf("%+v", view), fmt.Sprintf("%+v", refs), masked,
		fmt.Sprintf("meas %v master %v %d ws %d focus %v open %v", c.meas, c.ui.hasMaster, c.ui.masterN, c.ui.ws, c.ui.focus, c.ui.open),
	}, "\n")
}

// diffLines are the lines of a and b that differ.
// TRLC-LINKS: REQ-DSO-136
func diffLines(a, b string) string {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	var out strings.Builder
	for i := range al {
		if i < len(bl) && al[i] != bl[i] {
			out.WriteString("\nwas " + al[i] + "\nnow " + bl[i])
		}
	}
	return out.String()
}

// Default Setup applies at once and lands in SCOPE with no menu and no focus
// view; the same key within ten seconds puts everything back: the settings,
// the serial trigger's match, the bus, the mask, the chosen readouts, the
// references and the view. The colours were never touched. After ten
// seconds, or once a setting changed, the key sets the factory settings
// again; a remote's second press and *RST's never undo.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-211
func TestDefaultSetupUndo(t *testing.T) {
	for _, chans := range []int{2, 4} {
		r := newUndoRig(t, chans)
		c := r.c
		r.dirty(t)
		before, skin := r.state(), c.skin
		tapKey(c, KeyDefaultSetup)
		v := c.View()
		if v.WS != wsview.Scope || v.Sheet != nil || c.snap().ui.focus || c.skin != skin || skin == 0 {
			t.Fatalf("Default Setup: workspace %d, sheet %v, focus %v, skin %d", v.WS, v.Sheet != nil, c.snap().ui.focus, c.skin)
		}
		for _, want := range []string{"Default Setup", "SCOPE", "press again to undo"} {
			if !strings.Contains(v.Notice, want) {
				t.Errorf("notice %q does not say %q", v.Notice, want)
			}
		}
		factory := r.state()
		if factory == before {
			t.Fatal("nothing was set up")
		}
		r.clk.advance(9 * time.Second)
		if n := c.View().Notice; !strings.Contains(n, "press again to undo") {
			t.Errorf("after 9 s the notice is %q", n)
		}
		tapKey(c, KeyDefaultSetup)
		if got := r.state(); got != before {
			t.Fatalf("%d channels: undone, but%s", chans, diffLines(before, got))
		}
		if n := c.View().Notice; !strings.HasPrefix(n, "Undone") {
			t.Errorf("notice after the undo %q", n)
		}

		tapKey(c, KeyDefaultSetup)
		r.clk.advance(undoFor + time.Millisecond)
		tapKey(c, KeyDefaultSetup) // too late: factory settings again
		if got := r.state(); got != factory {
			t.Fatalf("a late press:%s", diffLines(factory, got))
		}
		boardKnob(c, KnobCh1Vdiv, 2)
		tapKey(c, KeyDefaultSetup) // a setting changed since: it does its own job
		if got := r.state(); got != factory {
			t.Fatalf("a press after a change:%s", diffLines(factory, got))
		}
		for range 2 {
			if res := c.RemoteKey(KeyDefaultSetup, true); !res.OK {
				t.Fatal(res.Error)
			}
		}
		if got := r.state(); got != factory {
			t.Fatalf("a remote's second press:%s", diffLines(factory, got))
		}
	}
}

// A recalled setup is undone from the slot's own row, whose key reads Undo
// while it is offered; a reference replaced or deleted by the same key again.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-138, REQ-DSO-212
func TestRecallAndReferenceUndo(t *testing.T) {
	r := newUndoRig(t, 2)
	c := r.c
	if err := c.saveSlot(3); err != nil {
		t.Fatal(err)
	}
	r.dirty(t)
	tapKey(c, KeyDisplay) // out of focus
	goRow(t, c, "file.setup3")
	tapKey(c, KeyMenu)
	before := r.state()
	tapKey(c, KeySaveRecall)
	pickKey(t, c, "Recall")
	if n := c.View().Notice; !strings.Contains(n, "Setup 03 recalled into SCOPE") || !strings.Contains(n, "Save/Recall, F2 to undo") {
		t.Fatalf("notice %q", n)
	}
	if r.state() == before {
		t.Fatal("the recall changed nothing")
	}
	tapKey(c, KeySaveRecall)
	if k := keyLabels(c)[1]; k != "Undo" {
		t.Fatalf("F2 on the slot reads %q", k)
	}
	tapKey(c, KeyF2)
	if c.snap().ui.open {
		tapKey(c, KeyMenu)
	}
	if got := r.state(); got != before {
		t.Fatalf("recall undone, but%s", diffLines(before, got))
	}

	v := newViewRig(t)
	c = v.c
	v.show(toneFrame(""))
	goRow(t, c, "cmp.store_a")
	pickKey(t, c, "Store now")
	first := c.refs[0]
	if n := c.View().Notice; strings.Contains(n, "undo") {
		t.Errorf("a store in an empty reference offers %q", n)
	}
	v.eng.set(func(st *instrument.Stats) { st.TrigPosFrac = 0.2 })
	v.show(toneFrame("other"))
	for _, step := range []struct{ row, key string }{{"cmp.store_a", "Replace"}, {"cmp.store_a", labelClear}, {"cmp.clear_refs", "Clear A + B"}} {
		goRow(t, c, step.row)
		pickKey(t, c, step.key)
		if step.key == "Replace" { // reviewed first
			tapKey(c, KeyF5)
		}
		if n := c.View().Notice; !strings.Contains(n, "press again to undo") {
			t.Errorf("%s: notice %q", step.key, n)
		}
		if reflect.DeepEqual(c.refs[0].cs, first.cs) && c.refs[0].posFrac == first.posFrac {
			t.Fatalf("%s left the reference", step.key)
		}
		pickKey(t, c, "Undo")
		got := c.refs[0]
		got.gen = first.gen
		if !reflect.DeepEqual(got, first) {
			t.Fatalf("%s undone: %+v", step.key, got)
		}
	}
}

// A factory reset puts on the look of a new instrument and the Default Setup
// key undoes it with the rest; Default Setup keeps the look, and its undo
// leaves one chosen since alone.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-322, REQ-DSO-324
func TestFactoryResetUndoesTheLook(t *testing.T) {
	c := newUndoRig(t, 2).c
	look := func(skin, face int) {
		c.mu.Lock()
		c.skin, c.typeface = skin, face
		c.mu.Unlock()
	}
	is := func(when string, skin, face int) {
		t.Helper()
		if s := c.snap(); s.skin != skin || s.typeface != face {
			t.Errorf("%s: skin %d typeface %d, want %d %d", when, s.skin, s.typeface, skin, face)
		}
	}
	def := c.defLook
	skin, face := def.Skin+1, def.Typeface+1
	look(skin, face)
	if err := c.factoryResetKey(); err != nil {
		t.Fatal(err)
	}
	is("factory reset", def.Skin, def.Typeface)
	boardKey(c, KeyDefaultSetup)
	is("undone", skin, face)
	boardKey(c, KeyDefaultSetup)
	is("Default Setup", skin, face)
	look(skin+1, face)
	boardKey(c, KeyDefaultSetup)
	is("Default Setup undone", skin+1, face)
}
