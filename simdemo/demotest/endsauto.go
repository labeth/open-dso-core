// ENGMODEL-OWNER-UNIT: FU-DSO-DEMOTEST

package demotest

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/scopeapp"
	"github.com/labeth/open-dso-core/simdemo"
)

// entry is a way a setting comes into a running scope: what it sends, and the
// row it changes.
type entry struct {
	name, row string
	send      func(r *autoRig) error
}

// autoRig is a scope's composition with its web server and its SCPI.
type autoRig struct {
	env *scopeapp.Env
	h   http.Handler
}

// post sends body to path and wants it taken.
// TRLC-LINKS: REQ-DSO-162
func (r *autoRig) post(path, body string) error {
	w := httptest.NewRecorder()
	r.h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))) //nolint:noctx // the handler ends with the test
	if got := w.Body.String(); w.Code != http.StatusOK || !strings.Contains(strings.ToLower(got), `"ok":true`) {
		return fmt.Errorf("%s %s: %d %s", path, body, w.Code, got)
	}
	return nil
}

// position is the row of the trigger's place on the screen.
const position = "time.trig_pos"

// values is every setting's value, by its row.
// TRLC-LINKS: REQ-DSO-212
func (r *autoRig) values() map[string]any {
	out := map[string]any{}
	for _, tab := range r.env.UI.Sheets().Tabs {
		for i := range tab.Rows {
			if row := &tab.Rows[i]; row.Value != nil {
				out[row.ID] = row.Value
			}
		}
	}
	return out
}

// entries are the ways in: the panel's knob, a remote's knob and rows, the
// page's controls, SCPI.
// TRLC-LINKS: REQ-DSO-024, REQ-DSO-135, REQ-DSO-162, REQ-DSO-212
func entries() []entry {
	web := func(name, row, path, body string) entry {
		return entry{name, row, func(r *autoRig) error { return r.post(path, body) }}
	}
	return []entry{
		{"the panel's Time/div", "time.tdiv", func(r *autoRig) error {
			if !r.env.UI.InjectKnob("tdiv", 1, 2) {
				return errors.New("the knob was not taken")
			}
			return nil
		}},
		web("a remote's Time/div", "time.tdiv", "/api/panel", `{"knob":"tdiv","dir":1,"steps":2,"remote":true}`),
		web("a row's time/div", "time.tdiv", "/api/sheets/set", `{"row":"time.tdiv","text":"20us"}`),
		web("a row's V/div", "ch1.vdiv", "/api/sheets/set", `{"row":"ch1.vdiv","text":"2V"}`),
		web("a row typed", "time.tdiv", "/api/panel", `{"set":{"row":"time.tdiv","text":"20us"}}`),
		web("the page's time/div", "time.tdiv", "/api/set", `{"control":"tdiv","value":2e-5}`),
		web("a row's position", position, "/api/sheets/set", `{"row":"time.trig_pos","value":30}`),
		{"the panel's Position", position, func(r *autoRig) error {
			if !r.env.UI.InjectKnob("horizpos", 1, 3) {
				return errors.New("the knob was not taken")
			}
			return nil
		}},
		web("the page's position", position, "/api/set", `{"control":"trigpos","value":0.3}`),
		web("the page's V/div", "ch1.vdiv", "/api/set", `{"control":"vdiv","ch":0,"value":2}`),
		{"SCPI's TDIV", "time.tdiv", func(r *autoRig) error {
			if got := r.env.SCPI.Exec([]byte("TDIV 20US\n")); len(got) > 0 {
				return fmt.Errorf("SCPI answers %q", got)
			}
			return nil
		}},
	}
}

// SettingsEndAuto holds a scope's composition to one rule for every way a
// setting comes in while AUTO, or a search for a bus, runs: it ends, every
// setting goes back, the one sent is made and stays, and nothing else has
// changed. own puts the scope's own parts into the composition, with its SCPI
// (nil: the core's, which has none).
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-137, REQ-DSO-162, REQ-DSO-212, REQ-DSO-214, REQ-DSO-223
func SettingsEndAuto(t *testing.T, profile, demo []byte, own func(o *scopeapp.Options)) {
	t.Helper()
	for _, work := range []string{"scope", "bus", "search"} {
		for _, e := range entries() {
			if own == nil && strings.HasPrefix(e.name, "SCPI") {
				continue
			}
			t.Run(work+"/"+e.name, func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) { settingEndsAuto(t, profile, demo, own, work, e) })
			})
		}
	}
}

// settingEndsAuto is one way in, during AUTO in Scope or in Bus, or Auto-detect
// (search).
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-137, REQ-DSO-162, REQ-DSO-212, REQ-DSO-214, REQ-DSO-223
func settingEndsAuto(t *testing.T, profile, demo []byte, own func(o *scopeapp.Options), work string, e entry) {
	t.Helper()
	d, err := simdemo.ParseDemo(demo)
	if err != nil {
		t.Fatal(err)
	}
	r := &autoRig{}
	b, env := Start(t, profile, d, simdemo.Options{Version: "test", Own: own, Serve: func(h http.Handler) { r.h = h }})
	r.env = env
	b.SetFrameInterval(100 * time.Millisecond)
	for ch := range b.Signals().Inputs() { // no bus, and a tone AUTO in Scope frames
		if err := b.Signals().Set(ch, "sine,1234,2,0"); err != nil {
			t.Fatal(err)
		}
	}
	ws := "bus"
	if work == "scope" {
		ws = work
	}
	do := func(path, body string) {
		t.Helper()
		if err := r.post(path, body); err != nil {
			t.Fatal(err)
		}
	}
	do("/api/panel", `{"workspace":"`+ws+`"}`)
	do("/api/sheets/set", `{"row":"time.tdiv","text":"100us"}`)
	time.Sleep(time.Second)
	before := r.values()
	if work == "search" {
		do("/api/sheets/action", `{"row":"bus.auto_detect"}`)
	} else {
		do("/api/panel", `{"button":"auto","for":"`+ws+`"}`)
	}
	runs := func() bool { st := env.UI.PanelStatus(); return st.AutosetBusy || st.Display.DecDetecting }
	time.Sleep(250 * time.Millisecond)
	if !runs() {
		t.Fatal("nothing runs to end: the test shows nothing")
	}
	t0 := time.Now()
	if err := e.send(r); err != nil {
		t.Fatal(err)
	}
	for runs() || reflect.DeepEqual(r.values()[e.row], before[e.row]) {
		if time.Since(t0) > 1500*time.Millisecond {
			t.Fatalf("%v later: Auto runs %v, %s is %v", time.Since(t0), runs(), e.row, r.values()[e.row])
		}
		time.Sleep(10 * time.Millisecond)
	}
	made := r.values()[e.row]
	time.Sleep(2 * time.Second) // what still ran would set its own by now
	after := r.values()
	if !reflect.DeepEqual(after[e.row], made) {
		t.Errorf("%s was made %v, and is %v afterwards", e.row, made, after[e.row])
	}
	var other []string
	for row, v := range before {
		if row == "ch1.offset" && e.row == "ch1.vdiv" { // the trace stays on its line: other volts
			continue
		}
		if row != e.row && !reflect.DeepEqual(after[row], v) {
			other = append(other, fmt.Sprintf("%s %v, was %v", row, after[row], v))
		}
	}
	if slices.Sort(other); len(other) > 0 {
		t.Errorf("also changed: %s", strings.Join(other, "; "))
	}
}
