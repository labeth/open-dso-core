// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"

	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The Level knob's push and the 50 % key are one function: the level goes
// to the middle of the trigger source's signal and the notice says the
// level it got; without a signal it stays, and that is said. 0 V is still
// one press away in the TRIG sheet's Level row.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-213
func TestLevelPushIsFiftyPercent(t *testing.T) {
	for _, key := range []string{KeyTrigLvlPush, KeySet50} {
		r := newViewRig(t)
		r.eng.set(func(st *instrument.Stats) { st.OffC1, st.OffC2 = 10223, 10223 }) // offset 0 V
		_ = r.c.setTrigLevelV(0.5)
		tapKey(r.c, key)
		if v, n := r.c.snap().trigV, r.c.View().Notice; math.Abs(v-0.5) > 0.01 || n != "Set to 50 %: no signal on C1" {
			t.Fatalf("%s without a signal: %g V, %q", key, v, n)
		}
		f := toneFrame("")
		for i, v := range f.Codes8(0) {
			f.Codes8(0)[i] = v/2 + 100 // 130..198: its middle is 1.4 div over the centre
		}
		r.show(f)
		tapKey(r.c, key)
		m, _ := r.c.measureChans()
		want := (m[0].Vmax + m[0].Vmin) / 2
		if v := r.c.snap().trigV; want < 0.2 || math.Abs(v-want) > 0.01 {
			t.Fatalf("%s: level %g V, the signal's middle is %g V", key, v, want)
		}
		if n, w := r.c.View().Notice, "Trigger level 50 % · "+qty(r.c.snap().trigV, "V", 3); n != w {
			t.Fatalf("%s: notice %q, want %q", key, n, w)
		}
	}
	r := newViewRig(t)
	_ = r.c.setTrigLevelV(0.5)
	goRow(t, r.c, "trig.level")
	pickKey(t, r.c, "0 V")
	if v := r.c.snap().trigV; math.Abs(v) > 0.01 {
		t.Fatalf("the Level row's 0 V key: %g V", v)
	}
}

// modalState is one review, editor or picker: how it is opened and what its
// F5 commits.
type modalState struct {
	name   string
	open   func(t *testing.T, r *viewRig)
	up     func(u *uiState) bool
	commit func(r *viewRig) error // what F5 must have done
}

// modalStates are all of them. TestModalStatesAreAllListed fails when the
// controller gains one that is missing here.
func modalStates() []modalState {
	uart := func(r *viewRig) { r.show(uartFrame([]string{"Hi!\r\n", "OK\r\n"}, 460800, 100e-6, 100e-9, 20000)) }
	bus := func(r *viewRig) {
		_ = r.c.setDecProto(framecalc.ProtoUART)
		r.c.mu.Lock()
		r.c.decBaud = 460800
		r.c.mu.Unlock()
		uart(r)
	}
	armed := func(want ...int) func(r *viewRig) error {
		return func(r *viewRig) error {
			if p := r.eng.SerialConfig(); !reflect.DeepEqual(p.Bytes, want) || r.eng.Snapshot().SerialMode == 0 {
				return fmt.Errorf("match %v, serial mode %d; want %v armed", p.Bytes, r.eng.Snapshot().SerialMode, want)
			}
			return nil
		}
	}
	return []modalState{
		{"match editor", func(t *testing.T, r *viewRig) {
			t.Helper()
			bus(r)
			goRow(t, r.c, "bus.match")
			tapKey(r.c, KeyAdjustPush)
			r.c.mu.Lock()
			r.c.kb.toks, r.c.kb.cur = []string{"41", "42"}, 2
			r.c.mu.Unlock()
		}, func(u *uiState) bool { return u.open && u.sub == subMatch }, armed(0x41, 0x42)},
		{"sheet picker", func(t *testing.T, r *viewRig) {
			t.Helper()
			bus(r)
			goRow(t, r.c, "bus.match")
			pickKey(t, r.c, "From screen")
		}, func(u *uiState) bool { return u.open && u.sub == subPick }, armed(0x48)},
		{"BUS picker", func(_ *testing.T, r *viewRig) {
			bus(r)
			tapKey(r.c, KeyF2)
			uart(r)
			tapKey(r.c, KeyAdjustPush)
		}, func(u *uiState) bool { return u.wpick }, armed(0x48)},
		{"setup overwrite", func(t *testing.T, r *viewRig) {
			t.Helper()
			r.c.SetSetupMemory(&memSlots{saved: map[int]bool{1: true}})
			goRow(t, r.c, "file.setup1")
			tapKey(r.c, KeyF1) // Save or Replace
		}, func(u *uiState) bool { return u.confirm.kind == confirmSlot }, func(r *viewRig) error {
			if n := r.c.View().Notice; n != "Setup saved to slot 1" {
				return fmt.Errorf("notice %q", n)
			}
			return nil
		}},
		{"reference overwrite", func(t *testing.T, r *viewRig) {
			t.Helper()
			r.show(toneFrame(""))
			if err := r.c.storeRef(0); err != nil {
				t.Fatal(err)
			}
			goRow(t, r.c, "cmp.store_a")
			tapKey(r.c, KeyF1) // Store now
		}, func(u *uiState) bool { return u.confirm.kind == confirmRef }, func(r *viewRig) error {
			if n := r.c.View().Notice; !strings.HasPrefix(n, "Ref A replaced") {
				return fmt.Errorf("notice %q", n)
			}
			return nil
		}},
		{"master", func(_ *testing.T, r *viewRig) {
			for range 6 {
				r.show(toneFrame(""))
			}
			tapKey(r.c, KeyF5)
			tapKey(r.c, KeyF5)
		}, func(u *uiState) bool { return u.confirm.kind == confirmMaster }, func(r *viewRig) error {
			if !r.c.snap().stacking {
				return fmt.Errorf("no master is stacking, notice %q", r.c.View().Notice)
			}
			return nil
		}},
	}
}

// In every review, editor and picker F1 is Cancel, which changes nothing of
// the trigger, and F5 commits, as their labels say; Menu cancels too. The
// match editor and the byte pickers commit alike: the match set and armed.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-214, REQ-DSO-306
func TestModalKeysCancelOnF1CommitOnF5(t *testing.T) {
	for _, m := range modalStates() {
		for _, key := range []string{KeyF1, KeyMenu, KeyF5} {
			r := newViewRig(t)
			m.open(t, r)
			u := r.c.snap().ui
			if !m.up(&u) {
				t.Fatalf("%s did not open (%q)", m.name, r.c.View().Notice)
			}
			keys := r.c.PanelStatus().FKeys
			if keys[0].Label != "Cancel" || keys[4].Label == "" || strings.HasPrefix(keys[4].Label, "Cancel") {
				t.Fatalf("%s: F1 %q, F5 %q", m.name, keys[0].Label, keys[4].Label)
			}
			match, mode := r.eng.SerialConfig(), r.eng.Snapshot().SerialMode
			tapKey(r.c, key)
			if u = r.c.snap().ui; m.up(&u) {
				t.Fatalf("%s: %s left it open (%q)", m.name, key, r.c.View().Notice)
			}
			if key == KeyF5 {
				if err := m.commit(r); err != nil {
					t.Fatalf("%s: F5: %v", m.name, err)
				}
				continue
			}
			if st := r.eng.Snapshot(); !reflect.DeepEqual(r.eng.SerialConfig(), match) || st.SerialMode != mode || r.c.snap().stacking {
				t.Fatalf("%s: %s changed something", m.name, key)
			}
			if n := r.c.View().Notice; !strings.Contains(strings.ToLower(n), "cancelled") && key == KeyF1 {
				t.Fatalf("%s: F1 said %q", m.name, n)
			}
		}
	}
}

// Every sub-mode and review kind the controller has is in modalStates.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-306
func TestModalStatesAreAllListed(t *testing.T) {
	kinds, subs := map[confirmKind]bool{}, map[int]bool{}
	for _, m := range modalStates() {
		for k := confirmNone + 1; k < numConfirms; k++ {
			if m.up(&uiState{confirm: confirmState{kind: k}}) {
				kinds[k] = true
			}
		}
		for sub := subNone + 1; sub < numSubs; sub++ {
			if m.up(&uiState{open: true, sub: sub}) {
				subs[sub] = true
			}
		}
	}
	if len(kinds) != int(numConfirms)-1 || len(subs) != numSubs-1 {
		t.Fatalf("reviews %v of %d, sub-modes %v of %d", kinds, numConfirms-1, subs, numSubs-1)
	}
}

// With no bus decoded the match editor's F5 says beforehand, on its key, and
// afterwards, in the notice, that the match is kept but not armed.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214
func TestMatchEditorSaysNotArmed(t *testing.T) {
	r := newViewRig(t)
	goRow(t, r.c, "bus.match")
	tapKey(r.c, KeyAdjustPush)
	r.c.mu.Lock()
	r.c.kb.toks, r.c.kb.cur = []string{"41"}, 1
	r.c.mu.Unlock()
	if k := r.c.PanelStatus().FKeys[4]; k.Label != "OK" || k.Value != "not armed" {
		t.Fatalf("F5 %+v", k)
	}
	tapKey(r.c, KeyF5)
	if p, n := r.eng.SerialConfig(), r.c.View().Notice; !reflect.DeepEqual(p.Bytes, []int{0x41}) || r.eng.Snapshot().SerialMode != 0 || !strings.HasPrefix(n, "Match kept, not armed: 41") {
		t.Fatalf("match %v mode %d notice %q", p.Bytes, r.eng.Snapshot().SerialMode, n)
	}
}

// A workspace key leaves the focus view, where no name of the workspace
// shows: the key of the workspace it hides brings that back and changes no
// view, another's goes there.
// TRLC-LINKS: REQ-DSO-321, REQ-DSO-211
func TestWorkspaceKeyLeavesFocus(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	r.show(toneFrame(""))
	for _, x := range []struct {
		key, view string
		ws        wsview.WS
	}{{KeyF1, "Y-T", wsview.Scope}, {KeyF4, "Statistics", wsview.Measure}} {
		tapKey(c, KeyDisplay)
		if !c.View().Layout.Focus {
			t.Fatal("no focus view")
		}
		tapKey(c, x.key)
		if v := c.View(); v.Layout.Focus || !v.Rail || v.WS != x.ws || c.PanelStatus().View != x.view {
			t.Fatalf("%s in the focus view: focus %v rail %v workspace %d view %s", x.key, v.Layout.Focus, v.Rail, v.WS, c.PanelStatus().View)
		}
	}
}

// Run after Single runs in the trigger mode set before the Single, however
// often that was pressed, and says so; a mode chosen meanwhile stays.
// TRLC-LINKS: REQ-DSO-011
func TestRunAfterSingleRestoresTheMode(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	stopped := func() { r.eng.SetRunning(false); c.SyncLEDs() } // the capture came: SINGLE stops
	single := func(n int) {
		for range n {
			tapKey(c, KeySingle)
			c.SyncLEDs()
			if !r.eng.Snapshot().Norm {
				t.Fatal("Single is not Normal")
			}
			stopped()
		}
	}
	single(2)
	tapKey(c, KeyRunStop)
	if st := r.eng.Snapshot(); st.Norm || !st.Running || !strings.Contains(c.View().Notice, "Auto") {
		t.Fatalf("Run after Single from Auto: normal %v running %v notice %q", st.Norm, st.Running, c.View().Notice)
	}
	_ = c.setNorm(true)
	single(1)
	tapKey(c, KeyRunStop)
	if !r.eng.Snapshot().Norm {
		t.Fatal("Run after Single from Normal went to Auto")
	}
	_ = c.setNorm(false)
	single(1)
	_ = c.setNorm(true) // chosen after the Single
	tapKey(c, KeyRunStop)
	if !r.eng.Snapshot().Norm {
		t.Fatal("Run undid a mode chosen after the Single")
	}
}

// Choosing Pulse gives it a condition: "< min" just over the pulse measured
// on the source, said in a notice; a condition the user set stays. The sheet
// shows the running type's rows alone, and of the limits the ones its
// condition reads.
// TRLC-LINKS: REQ-DSO-212
func TestPulseStartsUsable(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	r.show(toneFrame("")) // 1 kHz square: 500 µs high
	goRow(t, c, "trig.edge")
	rows := func() string {
		var out []string
		for _, w := range c.View().Sheet.Rows {
			if w.Kind != wsview.Header {
				out = append(out, w.Label)
			}
		}
		return strings.Join(out, ", ")
	}
	const edge = "Source/slope, Level, Mode, Type, Holdoff, Force trigger"
	if got := rows(); got != edge {
		t.Fatalf("Edge's rows: %s", got)
	}
	c.SheetSet("trig.type", nil, "Pulse")
	if q := c.snap().pulse; q[3] != 1 || q[1] < 550e3 || q[1] > 1.5e6 || !strings.Contains(c.View().Notice, "widths under") {
		t.Fatalf("Pulse began with condition %g, min %g ns, notice %q", q[3], q[1], c.View().Notice)
	}
	for cond, want := range map[string]string{
		"Any": "", "< min": ", Min width", "> max": ", Max width", "In range": ", Min width, Max width",
	} {
		c.SheetSet("trig.pulse_when", nil, cond)
		if got := rows(); got != edge+", Pulse when, Pulse level"+want {
			t.Errorf("Pulse when %s: rows %s", cond, got)
		}
	}
	c.SheetSet("trig.pulse_when", nil, "> max")
	c.SheetSet("trig.type", nil, "Edge")
	c.SheetSet("trig.type", nil, "Pulse")
	if q := c.snap().pulse; q[3] != 2 {
		t.Fatalf("the condition set before was changed to %g", q[3])
	}
}
