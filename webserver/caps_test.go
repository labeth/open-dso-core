// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver_test

import (
	"net/http"
	"regexp"
	"testing"

	"github.com/labeth/open-dso-core/webserver"
	"github.com/labeth/open-dso-core/webserver/webtest"
	"github.com/labeth/open-dso-core/webserver/wire"
)

// A four-channel 12-bit scope with caps passes the
// conformance suite.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164
func TestConformanceWide(t *testing.T) {
	webtest.Run(t, func() webserver.Scope { return webtest.NewWide() })
}

// A two-channel 8-bit scope with caps passes it too.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164
func TestConformanceTwin(t *testing.T) {
	webtest.Run(t, func() webserver.Scope { return webtest.NewTwin() })
}

// A scope with caps puts api and caps_gen first in its status and keeps
// the rest of its document; one without caps serves it as it is.
// TRLC-LINKS: REQ-DSO-164
func TestStatusCapsGen(t *testing.T) {
	wide := serve(t, webserver.New(webtest.NewWide()).Handler(), http.MethodGet, "/api/status", "").Body.String()
	if !regexp.MustCompile(`^\{"api":2,"run_id":[1-9]\d*,"frame_ms":40,"caps_gen":1,"band":"sim",`).MatchString(wide) {
		t.Fatalf("status with caps: %s", wide)
	}
	plain := serve(t, webserver.New(webtest.NewFake(false)).Handler(), http.MethodGet, "/api/status", "").Body.String()
	if want := `{"mask_gen":0,"running":true,"seq":1,"tdiv_s":0.000001}` + "\n"; plain != want {
		t.Fatalf("status without caps: %q, want %q", plain, want)
	}
}

// Every frame request is answered in the one frame wire, from any scope and
// whatever else its query says.
// TRLC-LINKS: REQ-DSO-163
func TestFrameWire(t *testing.T) {
	for name, sc := range map[string]webserver.Scope{"fake": webtest.NewFake(false), "twin": webtest.NewTwin(), "wide": webtest.NewWide()} {
		h := webserver.New(sc).Handler()
		for _, p := range []string{"/api/frame.bin", "/api/frame.bin?v=1", "/api/frame.bin?raw=1", "/api/frame.bin?since=1"} {
			if _, err := wire.DecodeFrame(serve(t, h, http.MethodGet, p, "").Body.Bytes()); err != nil {
				t.Errorf("%s of the %s scope: %v", p, name, err)
			}
		}
	}
}
