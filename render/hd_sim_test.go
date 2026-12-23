// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/simboard"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/scopeapp"
	"github.com/labeth/open-dso-core/simdemo"
	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/panel"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// hdRunDemo runs a simulated scope until it has a record; it returns its
// controller at rest and the record.
// TRLC-LINKS: REQ-DSO-401
func hdRunDemo(t *testing.T) (*panel.Controller, *sample.Frame, int) {
	t.Helper()
	profile, err := os.ReadFile("../simdemo/testdata/profile.yaml")
	if err != nil {
		t.Fatal(err)
	}
	demo, err := os.ReadFile("../simdemo/testdata/demo.json")
	if err != nil {
		t.Fatal(err)
	}
	return hdRunScope(t, profile, demo)
}

// hdRunScope is hdRunDemo for the scope of a profile.
// TRLC-LINKS: REQ-DSO-401
func hdRunScope(t *testing.T, profile, demo []byte) (*panel.Controller, *sample.Frame, int) {
	t.Helper()
	t.Cleanup(render.HDFirstSkin) // the demo draws its own screen, in its own skin
	d, err := simdemo.ParseDemo(demo)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	up, ended := make(chan *scopeapp.Env, 1), make(chan error, 1)
	go func() {
		ended <- simdemo.Run(ctx, profile, d, simdemo.Options{
			Version: "test", Started: func(_ *simboard.Board, env *scopeapp.Env) { up <- env },
			Touch: func(*scopeapp.Env) panel.HDOptions { return panel.HDOptions{} }, // the rows that it alone has
		})
	}()
	var env *scopeapp.Env
	select {
	case env = <-up:
	case err := <-ended:
		t.Fatalf("the demo ended before it started: %v", err)
	}
	f := &sample.Frame{}
	for end := time.Now().Add(60 * time.Second); f.Seq == 0 && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		env.Frames.WithFrame(func(src *sample.Frame) {
			if src != nil && src.Seq != 0 {
				env.UI.OnFrame(src)
				f.CopyFrom(src)
			}
		})
	}
	stop()
	if err := <-ended; err != nil {
		t.Errorf("the demo ended: %v", err)
	}
	if f.Seq == 0 {
		t.Fatal("no record in a minute")
	}
	env.UI.OnFrame(f)
	return env.UI, f, env.Board.Profile().Channels
}

// The view that the panel makes of a simulated scope, drawn: in every
// workspace, with every kind of drawer, with cursors, maths, a reference and
// the zoom, every trigger type, in every typeface: every text fits, head and
// plot say the same, and every target can be hit.
// TRLC-LINKS: REQ-DSO-324, REQ-DSO-401, REQ-DSO-403, REQ-DSO-404, REQ-DSO-410, REQ-DSO-416
func TestHDDrawsTheSimulatedScope(t *testing.T) {
	ui, f, _ := hdRunDemo(t)
	set := func(id string, val int) {
		if r := ui.SheetSet(id, val, ""); !r.OK {
			t.Logf("%s %d: %s", id, val, r.Error)
		}
	}
	u, v := &panel.HDState{Frame: f, Layout: touchui.LayoutOf}, &touchui.View{}
	pictures := 0
	draw := func(name string) {
		ui.HDView(v, u)
		for face := range design.Typefaces {
			v.Typeface = face
			p := hdSee(v, f, hal.XRGB8888)
			pictures++
			for _, x := range p.faults() {
				t.Errorf("%s, %s: %s", name, design.Typefaces[face].Name, x)
			}
			if face > 0 {
				continue
			}
			hdTruth(t, name, v, &p)
			part := false // the lines of a long notice under its place in the head
			for _, g := range p.hd.TargetsHD(v, nil) {
				if g.ID == touchui.TargetNotice {
					if part {
						continue
					}
					part = true
				}
				if a := g.Area; (a == gesture.Button || a == gesture.Grip) && (g.R.Dx() < 47 || g.R.Dy() < 47) {
					t.Errorf("%s: %s is %d x %d px", name, g.ID, g.R.Dx(), g.R.Dy())
				}
			}
			if *hdLook != "" {
				if err := os.WriteFile(filepath.Join(*hdLook, "sim_"+name+".png"), render.EncodePNG(p.sf), 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	states := func(name string) {
		for _, id := range []string{"", "ch1", "readings.1", "trigger", "tools"} {
			for _, still := range []bool{false, true} {
				u.Drawer, u.Page, u.Fit = id, 1, touchui.Squeezed
				if still {
					if id == "" {
						continue
					}
					u.Fit = touchui.Still
				}
				u.Panned = still && id == "tools"
				draw(fmt.Sprintf("%s_%s_still%t", name, id, still))
			}
		}
		u.Drawer, u.Fit, u.Panned = "", touchui.Squeezed, false
		u.Focus = true
		draw(name + "_focus")
		u.Focus, u.Print = false, true
		draw(name + "_print")
		u.Print = false
		u.Say(panel.HDRefusal, "Level stops at −15.0 V", "The range ends there", "", time.Now())
		draw(name + "_notice")
		u.Input()
	}
	for ws, key := range []string{"f1", "f2", "f3", "f4", "f5"} {
		for _, down := range []bool{true, false} {
			ui.Input(hal.InputEvent{Source: hal.FromPanel, Kind: hal.KeyEvent, Key: key, Down: down})
		}
		states(fmt.Sprintf("ws%d", ws))
	}
	for _, down := range []bool{true, false} {
		ui.Input(hal.InputEvent{Source: hal.FromPanel, Kind: hal.KeyEvent, Key: "f1", Down: down})
	}
	for k := range 20 {
		if r := ui.SheetSet("trig.type", k, ""); r.OK {
			draw(fmt.Sprintf("trigger%d", k))
		}
	}
	set("trig.type", 1)
	set("curs.mode", 1)
	states("cursors")
	set("curs.mode", 0)
	set("cmp.math", 2)
	states("maths")
	if r := ui.SheetAction("cmp.store_a", "store"); !r.OK {
		t.Errorf("store R1: %s", r.Error)
	}
	set("cmp.math", 0)
	states("reference")
	set("time.zoom", 10)
	states("zoom")
	if ui.HDView(v, u); !v.State.Zoom {
		t.Error("the zoom is off")
	}
	set("time.zoom", 1)
	for _, id := range []string{"ch1.coupling", "ch1.vdiv", "ch1.offset", "ch1.invert", "time.tdiv", "time.trig_pos", "trig.level"} {
		for _, val := range []int{0, 1, 2, 5, 9, 12, -400, 400, 5000} {
			if r := ui.SheetSet(id, val, ""); r.OK {
				draw(fmt.Sprintf("%s_%d", id, val))
			}
		}
	}
	t.Logf("%d pictures", pictures)
	if pictures < 300 {
		t.Errorf("only %d pictures: most settings were refused", pictures)
	}
}
