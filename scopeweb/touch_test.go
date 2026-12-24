// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEWEB

package scopeweb_test

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/scopeweb"
	"github.com/labeth/open-dso-core/testenv"
	"github.com/labeth/open-dso-core/uimodel/panel"
	"github.com/labeth/open-dso-core/webclient"
	"github.com/labeth/open-dso-core/webserver"
	"github.com/labeth/open-dso-core/webserver/webtest"
)

// touchRig is a four-channel 12-bit scope with a 1024 x 600 touch screen, its
// UI model and its page with the drawers.
// TRLC-LINKS: REQ-DSO-418
func touchRig(t *testing.T) (*rig, *panel.Controller) {
	t.Helper()
	r := newRig(t, halfake.Config{Channels: 4, Format: format12})
	us := panel.NewHALScope(r.m, r.b, "test").WithMask(engine.NewFrameMask())
	r.m.SetTimebases(us.Tdivs())
	ui := panel.New(us.Engine(), us.Analog(), us.Levels(), us.Hardware(), us.Tdivs(), r.m.State().TimeDivS, func(string, ...any) {})
	ui.SetFrameSource(r.fo.WithFrame)
	m := &render.Metrics1024x600
	ui.SetScreen(m.W, m.H)
	hd, err := ui.EnableHD(panel.HDOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r.web = scopeweb.New(scopeweb.Config{
		Board: r.b, Instrument: r.m, Frames: r.fo, Version: "test", Product: "open-dso test", UI: ui, Drawers: panel.NewTouchPage(ui, hd),
	}).WithCaps()
	return r, ui
}

// sheet sets a row to a text at the scope.
// TRLC-LINKS: REQ-DSO-418
func sheet(t *testing.T, ui *panel.Controller, row, text string) func() {
	t.Helper()
	return func() {
		t.Helper()
		if r := ui.SheetSet(row, nil, text); !r.OK {
			t.Fatalf("%s %s: %s", row, text, r.Error)
		}
	}
}

// The page has the screen's drawers, no control more or less, in the states
// that change them. The scope stands still: a reading is of one record.
// TRLC-LINKS: REQ-DSO-418
func TestTouchCatalogue(t *testing.T) {
	r, ui := touchRig(t)
	states := []func(){func() { r.m.SetRunning(false); time.Sleep(50 * time.Millisecond) }}
	for _, x := range [][2]string{
		{"trig.type", "Pulse"},
		{"trig.type", "Slope"},
		{"trig.type", "Video"},
		{"trig.type", "Edge"},
		{"bus.protocol", "UART"},
		{"bus.protocol", "I2C"},
		{"bus.protocol", "SPI"},
		{"bus.protocol", "CAN"},
		{"curs.mode", "Volts"},
		{"time.zoom", "10x"},
		{"cmp.math", "C1-C2"},
		{"acq.mode", "ERes"},
	} {
		states = append(states, sheet(t, ui, x[0], x[1]))
	}
	webtest.DrawersCatalogue(t, webserver.New(r.web).Handler(), ui, states...)
}

// The drawers' route: not there without the touch layout, whose caps say so;
// a use answers with the drawers after it, a refusal with its reason, and a
// wrong body changes nothing.
// TRLC-LINKS: REQ-DSO-418
func TestTouchDrawersRoute(t *testing.T) {
	plain := newRig(t, halfake.Config{Channels: 2})
	if rec := plain.serve(t, http.MethodGet, "/api/drawers", ""); rec.Code != http.StatusNotFound {
		t.Errorf("without the layout: %d", rec.Code)
	}
	if rec := plain.serve(t, http.MethodGet, "/api/caps", ""); strings.Contains(rec.Body.String(), `"drawers"`) {
		t.Error("the caps of a scope without the layout name its drawers")
	}
	r, ui := touchRig(t)
	if u, _ := r.json(t, http.MethodGet, "/api/caps", "")["ui"].(map[string]any); u["drawers"] != true {
		t.Errorf("caps ui %v", u)
	}
	if rec := r.serve(t, http.MethodPut, "/api/drawers", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("PUT: %d", rec.Code)
	}
	for _, body := range []string{"", "{", "[]", `{"op":5}`, `{}`, `{"op":"jump"}`, `{"op":"undo"}`, `{"op":"choose","drawer":"ch9","page":1,"slot":4,"row":"ch1.coupling","n":2}`} {
		if out := r.json(t, http.MethodPost, "/api/drawers", body); out["ok"] == true || out["error"] == "" || out["drawers"] == nil {
			t.Errorf("%s: ok %v, %q", body, out["ok"], out["error"])
		}
	}
	out := r.json(t, http.MethodPost, "/api/drawers", `{"op":"choose","drawer":"ch2","page":1,"slot":3,"row":"ch2.coupling","n":2}`)
	step, _ := out["step"].(map[string]any)
	if out["ok"] != true || step["name"] != "CH2 coupling" || step["to"] != "AC" || rowValue(ui, "ch2.coupling") != "AC" {
		t.Errorf("coupling: %v %v %v, the scope has %s", out["ok"], out["error"], step, rowValue(ui, "ch2.coupling"))
	}
	if out = r.json(t, http.MethodPost, "/api/drawers", `{"op":"undo"}`); out["ok"] != true || rowValue(ui, "ch2.coupling") != "DC" {
		t.Errorf("undo: %v, the scope has %s", out["error"], rowValue(ui, "ch2.coupling"))
	}
}

// rowValue is a row's text on the scope's sheets.
// TRLC-LINKS: REQ-DSO-418
func rowValue(ui *panel.Controller, id string) string {
	for _, tab := range ui.Sheets().Tabs {
		for _, r := range tab.Rows {
			if r.ID == id {
				return r.Text
			}
		}
	}
	return ""
}

// The page itself in a browser: its controls, Undo, the look.
// TRLC-LINKS: REQ-DSO-418
func TestTouchDrawersBrowser(t *testing.T) { driveTouch(t, "use") }

// Every text of the drawers and of every workspace fits with four channels, at
// two widths and three letter spacings.
// TRLC-LINKS: REQ-DSO-418
func TestTouchFitBrowser(t *testing.T) { driveTouch(t, "fit") }

// driveTouch runs a part of touch_browser.mjs on a touch scope.
// TRLC-LINKS: REQ-DSO-418
func driveTouch(t *testing.T, part string) {
	t.Helper()
	testenv.NeedNode(t)
	r, _ := touchRig(t)
	srv := httptest.NewServer(webserver.New(r.web).Handler())
	defer srv.Close()
	cmd := exec.CommandContext(t.Context(), "node", "touch_browser.mjs", srv.URL, part)
	cmd.Dir = webclient.Dir()
	out, err := cmd.CombinedOutput()
	if strings.HasPrefix(string(out), "SKIP") {
		testenv.SkipBrowser(t, "%s", out)
	}
	if err != nil || !strings.Contains(string(out), "ALL PASS") {
		t.Fatalf("touch_browser.mjs %s: %v\n%s", part, err, out)
	}
	t.Logf("%s", out)
}

// The page works as the scope's screen does: a V/div set there leaves the trace
// where it stands, and Invert, which the screen says this scope has not, is
// neither offered nor taken.
// TRLC-LINKS: REQ-DSO-418, REQ-DSO-313
func TestTouchPageKeepsThePlaceAndOffersNoInvert(t *testing.T) {
	r, _ := touchRig(t)
	set := func(body string) map[string]any { return r.json(t, http.MethodPost, "/api/set", body) }
	if out := set(`{"control":"offset","ch":0,"value":1.5}`); out["ok"] != true {
		t.Fatalf("offset: %v", out)
	}
	was := r.m.State().Channels[0]
	to := .2
	if was.VoltsDiv == to {
		to = .5
	}
	if out := set(fmt.Sprintf(`{"control":"vdiv","ch":0,"value":%g}`, to)); out["ok"] != true {
		t.Fatalf("vdiv: %v", out)
	}
	now := r.m.State().Channels[0]
	if a, b := was.OffsetV/was.VoltsDiv, now.OffsetV/now.VoltsDiv; now.VoltsDiv == was.VoltsDiv || math.Abs(a-b) > .05 {
		t.Errorf("at %g V/div the trace stood %.2f div off the centre, at %g V/div %.2f", was.VoltsDiv, a, now.VoltsDiv, b)
	}
	if out := set(`{"control":"invert","ch":2,"value":1}`); out["ok"] == true || r.m.State().Channels[2].Invert {
		t.Errorf("invert was taken: %v", out)
	}
	caps := r.json(t, http.MethodGet, "/api/caps", "")
	if f, _ := caps["features"].(map[string]any)["invert"].(map[string]any); f["ok"] == true || f["why"] == "" {
		t.Errorf("the caps offer invert: %v", f)
	}
}
