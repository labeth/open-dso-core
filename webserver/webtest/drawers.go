// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webtest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/testenv"
	"github.com/labeth/open-dso-core/uimodel"
	"github.com/labeth/open-dso-core/uimodel/panel"
	"github.com/labeth/open-dso-core/uimodel/touchui"
	"github.com/labeth/open-dso-core/webclient"
)

// pageRow is one row of the drawers as the page shows it
// (touch_catalogue.cjs).
type pageRow struct {
	Drawer  string   `json:"drawer"`
	Title   string   `json:"title"`
	Page    string   `json:"page"`
	Key     string   `json:"key"`
	Row     string   `json:"row"`
	Label   string   `json:"label"`
	Why     string   `json:"why"`
	Value   string   `json:"value"`
	Typed   bool     `json:"typed"`
	List    bool     `json:"list"`
	Buttons []string `json:"buttons"`
	On      int      `json:"on"`
	Dim     bool     `json:"dim"`
	Named   bool     `json:"named"`
}

// setupPlaces are the places a scope keeps setups in.
const setupPlaces = 20

// DrawersCatalogue holds that the page of a touch scope offers what its
// screen does and nothing else (REQ-DSO-418, rule T3), without a browser: in
// every state that states sets (the scope stopped), each control of every page of every drawer of
// ui's view is on the page, with the same label, choices, the same one on,
// and dim with the same reason. Two drawers differ, for the page scrolls: each
// place of the Setups list has a row, and the cursors' rows stand there dim
// while the screen leaves them out. h is the scope's web server.
// TRLC-LINKS: REQ-DSO-418
func DrawersCatalogue(t *testing.T, h http.Handler, ui *panel.Controller, states ...func()) {
	t.Helper()
	testenv.NeedNode(t)
	type shown struct {
		screen []touchui.Drawer
		served uimodel.Drawers
	}
	var all []shown
	var bodies []json.RawMessage
	for _, set := range states {
		set()
		// the board may take back what was set a moment later: both are of one
		// state when the screen is the same before and after the page's answer
		var x shown
		var body []byte
		same := false
		for try := 0; try < 200 && !same; try++ {
			was := fmt.Sprintf("%+v", x.screen)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/drawers", http.NoBody))
			x, body = shown{}, rec.Body.Bytes()
			if err := json.Unmarshal(body, &x.served); err != nil {
				t.Fatalf("/api/drawers: %d %v", rec.Code, err)
			}
			x.served.Drawers = slices.DeleteFunc(x.served.Drawers, func(d uimodel.Drawer) bool { return d.ID == "screen" }) // the page's alone
			for _, d := range x.served.Drawers {
				for n := range d.Pages {
					x.screen = append(x.screen, screenDrawer(ui, d.ID, n+1))
				}
			}
			same = was == fmt.Sprintf("%+v", x.screen)
		}
		if !same {
			t.Fatal("the scope does not stand still: a running one has new readings with every record")
		}
		all, bodies = append(all, x), append(bodies, body)
	}
	in, err := json.Marshal(bodies)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "node", "touch_catalogue.cjs")
	cmd.Dir, cmd.Stdin = webclient.Dir(), bytes.NewReader(in)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("touch_catalogue.cjs: %v", err)
	}
	var pages [][]pageRow
	if err := json.Unmarshal(out, &pages); err != nil || len(pages) != len(all) {
		t.Fatalf("%v: %d states of %d", err, len(pages), len(all))
	}
	for i, x := range all {
		left := map[string]pageRow{}
		for _, r := range pages[i] {
			left[r.Key] = r
		}
		setups := 0
		for key, r := range left {
			drawer, _, _ := strings.Cut(key, "/")
			row := key[strings.LastIndexByte(key, '/')+1:]
			switch {
			case drawer == "setups" && (row == "sys.default" || strings.HasPrefix(row, "file.setup")):
				setups++
			case drawer == "cursors" && r.Dim && r.Why != "" && strings.HasPrefix(row, "curs."):
			default:
				continue
			}
			if drawer == "setups" || !onScreen(x.screen, drawer, row) {
				delete(left, key)
			}
		}
		if setups != 1+setupPlaces {
			t.Errorf("state %d: %d rows of setups on the page, want Default setup and %d", i, setups, setupPlaces)
		}
		for _, d := range x.screen {
			if d.ID == "setups" {
				continue
			}
			for slot := range d.Rows {
				ct := &d.Rows[slot]
				if ct.Kind == touchui.More || ct.Kind == touchui.Heading || ct.Kind == touchui.Text && ct.Label == "" {
					continue
				}
				key := fmt.Sprintf("%s/%d/%d/%s", d.ID, d.Page, slot+1, ct.Row)
				r, ok := left[key]
				if !ok {
					t.Errorf("state %d: %s %q is not on the page", i, key, ct.Label)
					continue
				}
				delete(left, key)
				if why := unlike(&r, ct); why != "" {
					t.Errorf("state %d: %s: %s: the page has %+v, the screen %+v", i, key, why, r, ct)
				}
			}
		}
		for key := range left {
			if strings.HasPrefix(key, "screen/") {
				continue
			}
			t.Errorf("state %d: the page has %s, the screen has not", i, key)
		}
	}
}

// onScreen reports whether drawer id of the screen has the row.
// TRLC-LINKS: REQ-DSO-418
func onScreen(screen []touchui.Drawer, id, row string) bool {
	for i := range screen {
		if screen[i].ID == id && slices.ContainsFunc(screen[i].Rows, func(ct touchui.Control) bool { return ct.Row == row }) {
			return true
		}
	}
	return false
}

// screenDrawer is page n of drawer id on ui's screen.
// TRLC-LINKS: REQ-DSO-418
func screenDrawer(ui *panel.Controller, id string, n int) touchui.Drawer {
	var v touchui.View
	u := panel.HDState{Drawer: id, Page: n}
	ui.HDView(&v, &u)
	d := v.Drawer
	d.Rows = slices.Clone(d.Rows)
	return d
}

// unlike says in what the page's row is not the screen's control, "" when it
// is the same.
// TRLC-LINKS: REQ-DSO-418
func unlike(r *pageRow, ct *touchui.Control) string {
	button := ct.Kind == touchui.Action || ct.Kind == touchui.Remove
	screenOnly := ct.Off == "" && r.Why == "Only at the scope" && ct.Kind == touchui.Switch
	switch {
	case !r.Named:
		return "a control without a name"
	case button && len(ct.Options) == 0:
		if !slices.Equal(r.Buttons, []string{ct.Label}) {
			return "the button"
		}
	case r.Label != ct.Label:
		return "the label"
	case button || ct.Kind == touchui.Choice:
		if want := had(ct); !slices.Equal(r.Buttons, want) {
			return "the choices"
		}
	case r.List: // the screen's opens a list; the one that is on stands in the row
		if r.On < 1 || r.On > len(r.Buttons) || ct.On > 0 && ct.On <= len(ct.Options) && r.Buttons[r.On-1] != ct.Options[ct.On-1] {
			return "the list"
		}
	}
	switch {
	case screenOnly:
	case r.Why != ct.Off || ct.Off != "" && ct.Kind != touchui.Gauge && !r.Dim || ct.Off == "" && r.Dim:
		return "what is dim, or why"
	case ct.Kind == touchui.Choice && r.On != ct.On:
		return "the one that is on"
	case ct.Kind == touchui.Switch && (r.On == 1) != (ct.On != 0):
		return "on and off"
	case ct.Kind == touchui.Stepper && len(ct.Options) > 0 && ct.On > 0 && r.Value != ct.Options[ct.On-1]:
		return "the value"
	case ct.Value.Unit != "" && ct.Value.Why == "" && strings.TrimSpace(r.Value) == "":
		return "no value"
	}
	return ""
}

// had are the names of a control's buttons that can be used: the page leaves
// out those that the screen has greyed.
// TRLC-LINKS: REQ-DSO-418
func had(ct *touchui.Control) (names []string) {
	for k, o := range ct.Options {
		if ct.Has(k) {
			names = append(names, o)
		}
	}
	return names
}
