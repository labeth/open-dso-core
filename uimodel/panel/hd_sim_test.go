// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel_test

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/simboard"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/scopeapp"
	"github.com/labeth/open-dso-core/simdemo"
	"github.com/labeth/open-dso-core/uimodel/panel"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// hdDrawers are the drawers' ids and pages.
var hdDrawers = map[string]int{
	"trigger": 2, "time": 1, "acquire": 3, "tools": 2, "cursors": 1, "display": 1, "math": 1, "reference": 1, "xy": 1, "setups": 3,
	"system": 1, "bus": 4, "fft": 3, "bode": 1, "sound": 4, "mask": 2, "undo": 1, "trig.type": 2, "bus.protocol": 5, "bus.layer": 1,
	"ch1": 2, "ch2": 2, "ch3": 2, "ch4": 2, "readings.1": 4, "readings.4": 4,
}

// The view of a simulated scope's own controller, its engine and record: in
// every workspace the head states the scope's own numbers, every settings row
// that is in use is in a drawer, and a second view allocates nothing beyond the
// reading of the controller's state.
// DEMO_PROFILE and DEMO_FILE name the scope, as for the demo's matrix.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-412, REQ-DSO-416
func TestHDViewOfASimulatedScope(t *testing.T) {
	profile, err := os.ReadFile(cmp.Or(os.Getenv("DEMO_PROFILE"), "../../simdemo/testdata/profile.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	demo, err := os.ReadFile(cmp.Or(os.Getenv("DEMO_FILE"), "../../simdemo/testdata/demo.json"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := simdemo.ParseDemo(demo)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	up, ended := make(chan *scopeapp.Env, 1), make(chan error, 1)
	go func() {
		ended <- simdemo.Run(ctx, profile, d, simdemo.Options{
			Version: "test", Started: func(_ *simboard.Board, env *scopeapp.Env) { up <- env },
		})
	}()
	var env *scopeapp.Env
	select {
	case env = <-up:
	case err := <-ended:
		stop()
		t.Fatalf("the demo ended before it started: %v", err)
	}
	ui, f := env.UI, &sample.Frame{}
	for end := time.Now().Add(60 * time.Second); f.Seq == 0 && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		env.Frames.WithFrame(func(src *sample.Frame) {
			if src != nil && src.Seq != 0 {
				ui.OnFrame(src)
				f.CopyFrom(src)
			}
		})
	}
	for id, val := range map[string]int{"cmp.math": 2, "curs.mode": 1, "meas.freq": 1<<env.Board.Profile().Channels - 1, "view.persist": 1} {
		if r := ui.SheetSet(id, val, ""); !r.OK {
			t.Errorf("%s %d: %s", id, val, r.Error)
		}
	}
	if r := ui.SheetAction("cmp.store_a", "store"); !r.OK {
		t.Errorf("store R1: %s", r.Error)
	}
	stop() // its goroutines allocate too: only then count
	if err := <-ended; err != nil {
		t.Errorf("the demo ended: %v", err)
	}
	if f.Seq == 0 {
		t.Fatal("no record in a minute")
	}
	ui.OnFrame(f)
	u, v := &panel.HDState{Frame: f}, &touchui.View{}
	nch := env.Board.Profile().Channels
	base := panel.LeastAllocs(ui.ReadState)
	if base != 0 {
		t.Errorf("reading the state allocates %g times", base)
	}
	for ws, key := range []string{"f1", "f2", "f3", "f4", "f5"} {
		for _, down := range []bool{true, false} {
			ui.Input(hal.InputEvent{Source: hal.FromPanel, Kind: hal.KeyEvent, Key: key, Down: down})
		}
		found := map[string]bool{}
		for id, pages := range hdDrawers {
			for page := 1; page <= pages; page++ {
				u.Drawer, u.Page = id, page
				if id == "setups" { // the keys are those of the chosen one
					for n := range 20 {
						u.Slot = n + 1
						ui.HDView(v, u)
						for _, ct := range v.Drawer.Rows {
							found[ct.Row] = true
						}
					}
				}
				ui.HDView(v, u)
				if n := (int(id[len(id)-1]) - '0'); strings.HasPrefix(id, "ch") && n > nch || strings.HasPrefix(id, "readings") && n > nch {
					if v.State.Drawer {
						t.Errorf("%s opens on a scope of %d channels", id, nch)
					}
					continue
				}
				if !v.State.Drawer || v.Drawer.ID != id {
					t.Errorf("%s does not open", id)
				}
				for _, ct := range v.Drawer.Rows {
					found[ct.Row] = true
				}
				if n := panel.LeastAllocs(func() { ui.HDView(v, u) }); n > base {
					t.Errorf("workspace %d, %s page %d: %g allocations of its own", ws, id, page, n-base)
				}
			}
		}
		if v.State.Workspace != touchui.Workspace(ws) {
			t.Errorf("workspace %d is %d", ws, v.State.Workspace)
		}
		for _, tab := range ui.Sheets().Tabs {
			for _, r := range tab.Rows {
				if r.Available && !found[r.ID] && r.ID != "cmp.show_b" && r.ID != "cmp.store_b" { // with R2 chosen
					t.Errorf("row %s is in no drawer", r.ID)
				}
			}
		}
	}
	if v.Seq != f.Seq || v.Memory.Rate.V <= 0 || math.Abs(v.Memory.Rate.V*f.SampleS-1) > 1e-9 && f.Content != sample.PeakPairs {
		t.Errorf("record %d of %d, %g S/s at %g s", v.Seq, f.Seq, v.Memory.Rate.V, f.SampleS)
	}
	if !slices.Contains(v.State.On[:nch], true) {
		t.Error("no channel is on")
	}
	t.Log(hdSummary(v))
	ui.Input(hal.InputEvent{Source: hal.FromPanel, Kind: hal.KeyEvent, Key: "f1", Down: true})
	for seed := range uint64(3) {
		panel.HDRandomHands(t, ui, f, seed, 1500)
	}
}

// hdSummary is the head and the dock in a line, for the log.
// TRLC-LINKS: REQ-DSO-401
func hdSummary(v *touchui.View) string {
	var s strings.Builder
	fmt.Fprintf(&s, "%v %q, %s %s CH%d %.4g V, %.4g s/div, %.4g S/s, %.4g S", v.Run.State, v.Run.Note, v.Trigger.Type, v.Trigger.Mode,
		v.Trigger.Source+1, v.Trigger.Level.V, v.Time.Div.V, v.Memory.Rate.V, v.Memory.Depth.V)
	for ch := range v.Channels {
		if r := v.Channels[ch].Readings; v.State.On[ch] {
			fmt.Fprintf(&s, "; CH%d %.5g %s, %.4g %s %s", ch+1, r[0].V, r[0].Unit+r[0].Why, r[1].V, r[1].Unit, r[1].Why)
		}
	}
	return s.String()
}
