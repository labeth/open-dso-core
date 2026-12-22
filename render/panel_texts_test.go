// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/hal/simboard"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/scopeapp"
	"github.com/labeth/open-dso-core/simdemo"
)

// panelState is one picture the UI model asked for.
type panelState struct {
	name string
	f    *sample.Frame
	hud  render.HUD
}

// panelStates drives a simulated scope's own panel through each workspace
// with its views, and each settings tab with each row and each of a row's
// choices, and gives the pictures it asked for. DEMO_PROFILE and DEMO_FILE
// name a scope's profile and demo file, as for the demo's matrix.
// TRLC-LINKS: REQ-DSO-324
func panelStates(t *testing.T) []panelState {
	t.Helper()
	profile, err := os.ReadFile(cmp.Or(os.Getenv("DEMO_PROFILE"), "../simdemo/testdata/profile.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	demo, err := os.ReadFile(cmp.Or(os.Getenv("DEMO_FILE"), "../simdemo/testdata/demo.json"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := simdemo.ParseDemo(demo)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	up := make(chan *scopeapp.Env, 1)
	ended := make(chan error, 1)
	go func() {
		defer close(ended) // read once below, or here when it did not start
		ended <- simdemo.Run(ctx, profile, d, simdemo.Options{
			Version: "test", Started: func(_ *simboard.Board, env *scopeapp.Env) { up <- env },
		})
	}()
	defer func() { // its display draws until it ended: only then record
		stop()
		if err := <-ended; err != nil {
			t.Errorf("the demo ended: %v", err)
		}
	}()
	var env *scopeapp.Env
	select {
	case env = <-up:
	case err := <-ended:
		ended <- err
		t.Fatalf("the demo ended before it started: %v", err)
	}
	ui := env.UI
	var out []panelState
	take := func(format string, args ...any) {
		f := &sample.Frame{}
		env.Frames.WithFrame(func(src *sample.Frame) {
			if src != nil {
				ui.OnFrame(src)
				f.CopyFrom(src)
			}
		})
		hud := ui.HUD(env.Board.Profile().Channels)
		hud.SampleS, hud.Trigd = f.SampleS, f.Status.Triggered
		out = append(out, panelState{fmt.Sprintf(format, args...), f, hud})
	}
	key := func(name string) {
		if !ui.InjectButtonWait(name, 10*time.Second) {
			t.Fatalf("the %s key does not run", name)
		}
	}
	knob := func(name string, dir, steps int) {
		if !ui.InjectKnob(name, dir, steps) {
			t.Fatalf("the %s knob does not run", name)
		}
		ui.SheetSet("", nil, "") // no row: it waits its turn behind the knob
	}
	time.Sleep(time.Second) // a few captures
	for _, k := range []string{"f1", "f2", "f3", "f4", "f5"} {
		for n := range 5 { // the workspace, its views at each further press
			key(k)
			time.Sleep(50 * time.Millisecond)
			take("%s pressed %d times", k, n+1)
		}
		for range 2 { // open, then closed
			key("menu")
			take("%s, its menu", k)
		}
	}
	key("f1")
	for range 3 {
		if ui.PanelStatus().Sheet.Open {
			break
		}
		key("menu")
	}
	for _, tab := range ui.Sheets().Tabs {
		for range 20 {
			if ui.PanelStatus().Sheet.Tab == tab.ID {
				break
			}
			knob("tdiv", 1, 1)
		}
		if got := ui.PanelStatus().Sheet.Tab; got != tab.ID {
			t.Errorf("the panel does not reach the %s tab: at %q", tab.Name, got)
			continue
		}
		knob("adjust", -1, 60)
		for _, r := range tab.Rows {
			take("%s, %s", tab.Name, r.Label)
			for _, o := range r.Options {
				if r.ID == "sys.skin" || r.ID == "sys.mode" || r.ID == "sys.cvd" || r.ID == "sys.typeface" {
					break // the test sets the look
				}
				if ui.SheetSet(r.ID, o.Value, "").OK {
					take("%s, %s %s", tab.Name, r.Label, o.Text)
				}
			}
			if r.Options != nil && r.Value != nil {
				ui.SheetSet(r.ID, r.Value, "")
			}
			knob("adjust", 1, 1)
		}
		take("%s, its last row", tab.Name)
	}
	return out
}

var panelShots = flag.String("panel-shots", "", "write TestPanelShots' pictures to this directory")

// TestPanelShots writes pictures of the panel as the simulated scope and the
// real controller make them, none of it made up for the picture: every
// workspace's views and every settings tab (-panel-shots dir, -shell-skin,
// -shell-face).
// TRLC-LINKS: REQ-DSO-309
func TestPanelShots(t *testing.T) {
	if *panelShots == "" {
		t.Skip("no -panel-shots directory")
	}
	for i, s := range panelStates(t) {
		if !strings.HasPrefix(s.name, "f") && !strings.HasSuffix(s.name, "its last row") {
			continue
		}
		sf := render.NewImage565(&render.Metrics800x480)
		s.hud.UI.Layout.Skin, s.hud.UI.Layout.Typeface = design.SkinIndex(*shellSkin), design.TypefaceIndex(*shellFace)
		render.Render(sf, s.f, s.hud, true)
		name := strings.Map(func(r rune) rune {
			if r == ' ' || r == ',' || r == '/' {
				return '_'
			}
			return r
		}, s.name)
		if err := os.WriteFile(filepath.Join(*panelShots, fmt.Sprintf("%03d_%s.png", i, name)), render.EncodePNG(sf), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// Every text the panel shows in a scope's use is in every typeface as whole
// as in the default one, has all its glyphs, keeps its letters apart and
// touches no other text, wherever that is so in the default one.
// TRLC-LINKS: REQ-DSO-324
func TestPanelTextsInEveryTypeface(t *testing.T) {
	if testing.Short() {
		t.Skip("drives a simulated scope through all its settings")
	}
	states := panelStates(t)
	texts := map[string]bool{}
	std := newSweeper()
	std.also = func(_ string, _ *sample.Frame, _ render.HUD, runs []render.TextRun) {
		for i := range runs {
			texts[runs[i].S] = true
		}
	}
	for _, s := range states {
		std.check(s.name, s.f, s.hud)
	}
	t.Logf("%d pictures, %d texts, %d remarks in the default typeface", len(states), len(texts), len(std.found))
	for k, h := range std.found {
		t.Logf("in the default typeface: %s, first at %s", k, h.state)
	}
	if len(states) < 200 {
		t.Fatalf("only %d pictures", len(states))
	}
	for i := 1; i < len(design.Typefaces); i++ {
		t.Run(design.Typefaces[i].Name, func(t *testing.T) {
			w := newSweeper()
			w.also = w.asStandard
			for _, s := range states {
				s.hud.UI.Layout.Typeface = i
				w.check(s.name, s.f, s.hud)
			}
			for k := range std.found {
				delete(w.found, k)
			}
			w.report(t)
		})
	}
}
