// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/webserver"
	"github.com/labeth/open-dso-core/webserver/webtest"
)

// recordingSettings keeps the controls it is handed.
type recordingSettings struct{ got []webserver.Control }

// settingsScope is the fake with its controls recorded.
type settingsScope struct {
	*webtest.Fake
	s *recordingSettings
}

// TRLC-LINKS: REQ-DSO-162
func (s settingsScope) Settings() webserver.Settings { return s.s }

// TRLC-LINKS: REQ-DSO-162
func (r *recordingSettings) Set(_ context.Context, c webserver.Control) webserver.Applied {
	r.got = append(r.got, c)
	return webserver.Applied{OK: true, Value: c.Value}
}

// A per-channel control reaches the scope with its channel (value_v as the
// value), any other with none; a channel is never read out of a name.
// TRLC-LINKS: REQ-DSO-162
func TestSetControls(t *testing.T) {
	rs := &recordingSettings{}
	h := webserver.New(settingsScope{Fake: webtest.NewFake(false), s: rs}).Handler()
	for _, body := range []string{
		`{"control":"vdiv","ch":1,"value":0.5}`,
		`{"control":"coupling","ch":0,"value":1}`,
		`{"control":"offset","ch":3,"value":-0.25}`,
		`{"control":"triglevel","ch":2,"value_v":0.125}`,
		`{"control":"tdiv","value":1e-6}`,
		`{"control":"vdiv2","value":1}`,
	} {
		rec := serve(t, h, http.MethodPost, "/api/set", body)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
			t.Fatalf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	want := []webserver.Control{
		{Name: "vdiv", Ch: 1, Value: 0.5},
		{Name: "coupling", Ch: 0, Value: 1},
		{Name: "offset", Ch: 3, Value: -0.25},
		{Name: "triglevel", Ch: 2, Value: 0.125},
		{Name: "tdiv", Ch: -1, Value: 1e-6},
		{Name: "vdiv2", Ch: -1, Value: 1},
	}
	if len(rs.got) != len(want) {
		t.Fatalf("%d controls", len(rs.got))
	}
	for i, w := range want {
		if g := rs.got[i]; g.Name != w.Name || g.Ch != w.Ch || g.Value != w.Value || g.ValueV != nil {
			t.Fatalf("control %d: %+v, want %+v", i, g, w)
		}
	}
}

// A failing frame of the mask test comes with its codes and the scale it was
// taken with, and zones are volts.
// TRLC-LINKS: REQ-DSO-162
func TestMaskFailAndZones(t *testing.T) {
	h := webserver.New(webtest.NewFake(false)).Handler()
	if out := serve(t, h, http.MethodGet, "/api/maskfail?i=0", "").Body.String(); !strings.Contains(out, `"vpc1":0.04`) || !strings.Contains(out, `"c1":[`) {
		t.Fatalf("maskfail: %s", out)
	}
	if out := serve(t, h, http.MethodPost, "/api/zones", `[{"dt_lo_s":0,"dt_hi_s":1,"v_lo":0,"v_hi":1}]`).Body.String(); !strings.Contains(out, `"zones":1`) {
		t.Fatalf("zones in volts: %s", out)
	}
	// and read back as they were given: a page loaded later shows them
	if out := serve(t, h, http.MethodGet, "/api/zones", "").Body.String(); !strings.Contains(out, `"dt_hi_s":1,"v_lo":0,"v_hi":1,"avoid":false,"ch":0`) {
		t.Fatalf("the zones installed: %s", out)
	}
}

// A mask is a byte a column, as many low as high and as the window says; one
// of no columns clears it.
// TRLC-LINKS: REQ-DSO-162
func TestMaskUpload(t *testing.T) {
	h := webserver.New(webtest.NewFake(false)).Handler()
	for body, want := range map[string]string{
		`{"lo_b64":"Cgo=","hi_b64":"yMg=","win":2}`:                                 `"ok":true`,
		`{"lo_b64":"Cgo=","hi_b64":"yA==","win":2}`:                                 "length mismatch",
		`{"lo_b64":"Cgo=","hi_b64":"yMg=","win":0}`:                                 "length mismatch",
		`{"lo_b64":"","hi_b64":"","win":2}`:                                         "length mismatch",
		`{"win":0}`:                                                                 `"cleared":true`,
		`{"lo_b64":"Cgo=","hi_b64":"yMg=","win":2,"vpc":0.04,"off_v":1,"probe":10}`: `"ok":true`,
		`{"lo_b64":"Cgo=","hi_b64":"yMg=","win":2,"vpc":-1}`:                        "scale the mask was built at",
		// a channel the scope lacks is refused, never tested on another
		`{"lo_b64":"Cgo=","hi_b64":"yMg=","win":2,"ch":1}`:  `"ok":true`,
		`{"lo_b64":"Cgo=","hi_b64":"yMg=","win":2,"ch":2}`:  "CH1 and CH2",
		`{"lo_b64":"Cgo=","hi_b64":"yMg=","win":2,"ch":-1}`: "CH1 and CH2",
	} {
		if out := serve(t, h, http.MethodPost, "/api/mask", body).Body.String(); !strings.Contains(out, want) {
			t.Errorf("%s: %s, want %s", body, out, want)
		}
	}
}
