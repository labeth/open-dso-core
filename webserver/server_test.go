// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/webserver"
	"github.com/labeth/open-dso-core/webserver/webtest"
)

// The server passes its own conformance suite over the fake scope, with
// every optional part and with none.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-162, REQ-DSO-163, REQ-DSO-164
func TestConformanceFake(t *testing.T) {
	t.Run("full", func(t *testing.T) {
		webtest.Run(t, func() webserver.Scope { return webtest.NewFake(false) }, webserver.WithPprof())
	})
	t.Run("bare", func(t *testing.T) {
		webtest.Run(t, func() webserver.Scope { return webtest.NewFake(true) })
	})
}

// serve runs one request against h.
// TRLC-LINKS: REQ-DSO-161
func serve(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body)))
	return rec
}

// A control's reply carries ok, the value applied and why it was refused;
// one that cannot be refused carries no err.
// TRLC-LINKS: REQ-DSO-162
func TestSetReply(t *testing.T) {
	h := webserver.New(webtest.NewFake(false)).Handler()
	for body, want := range map[string]string{
		`{"control":"tdiv","value":1e-6}`:     `{"applied":0.000001,"err":"","ok":true}`,
		`{"control":"tdiv","value":100}`:      `{"applied":100,"err":"tdiv not in ladder","ok":false}`,
		`{"control":"memdepth","value":4096}`: `{"applied":4096,"ok":true}`,
	} {
		if got := strings.TrimSpace(serve(t, h, http.MethodPost, "/api/set", body).Body.String()); got != want {
			t.Errorf("%s: %s, want %s", body, got, want)
		}
	}
}

// A page's lease is renewed by its polls and given back with end=1 (204),
// the view window by view=a,b,cols and ended by view=off.
// TRLC-LINKS: REQ-DSO-163
func TestFrameLeases(t *testing.T) {
	f := webtest.NewFake(false)
	h := webserver.New(f).Handler()
	serve(t, h, http.MethodGet, "/api/frame.bin?lease=spectrum&cols=64", "")
	if f.Lease(webserver.NeedSpectrum) != 3*time.Second {
		t.Fatalf("spectrum lease %v", f.Lease(webserver.NeedSpectrum))
	}
	if rec := serve(t, h, http.MethodGet, "/api/frame.bin?lease=spectrum&end=1", ""); rec.Code != http.StatusNoContent || f.Lease(webserver.NeedSpectrum) != 0 {
		t.Fatalf("end: %d, lease %v", rec.Code, f.Lease(webserver.NeedSpectrum))
	}
	serve(t, h, http.MethodGet, "/api/frame.bin?view=0.1,0.2,1200&cols=64", "")
	if f.Lease(webserver.NeedView) != 2*time.Second {
		t.Fatalf("view lease %v", f.Lease(webserver.NeedView))
	}
	serve(t, h, http.MethodGet, "/api/frame.bin?view=off&cols=64", "")
	if f.Lease(webserver.NeedView) != 0 {
		t.Fatal("view=off kept the view")
	}
}

// A scope's own routes are served beside the API.
// TRLC-LINKS: REQ-DSO-161
func TestExtensionsServed(t *testing.T) {
	h := webserver.New(webtest.NewFake(false)).Handler()
	if rec := serve(t, h, http.MethodGet, "/api/fake/hello", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"hello":"fake"`) {
		t.Fatalf("extension: %d %s", rec.Code, rec.Body.String())
	}
	if rec := serve(t, webserver.New(webtest.NewFake(true)).Handler(), http.MethodGet, "/api/fake/hello", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("no extension: %d", rec.Code)
	}
}

// A record comes back as its header and both channels' codes; one refused
// is a 409 naming why.
// TRLC-LINKS: REQ-DSO-280
func TestRecord(t *testing.T) {
	f := webtest.NewFake(false)
	h := webserver.New(f).Handler()
	rec := serve(t, h, http.MethodGet, "/api/record.bin?sample_s=1e-6", "")
	if rec.Code != http.StatusOK || rec.Body.Len() < 4+2*2000 {
		t.Fatalf("record: %d, %d bytes", rec.Code, rec.Body.Len())
	}
	serve(t, h, http.MethodPost, "/api/set", `{"control":"run","value":0}`)
	if rec := serve(t, h, http.MethodGet, "/api/record.bin?sample_s=1e-6", ""); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "stopped") {
		t.Fatalf("stopped: %d %s", rec.Code, rec.Body.String())
	}
}

// A page of another site cannot set the scope through a visitor's browser;
// the scope's own page, and tools that name no origin, can.
// TRLC-LINKS: REQ-DSO-161
func TestAnotherSitesPageSetsNothing(t *testing.T) {
	h := webserver.New(webtest.NewFake(false)).Handler()
	for _, tc := range []struct {
		name, method, origin, site string
		refused                    bool
	}{
		{"the scope's page", http.MethodPost, "http://example.com", "", false},
		{"curl", http.MethodPost, "", "", false},
		{"another site", http.MethodPost, "http://evil.test", "", true},
		{"a sandboxed page", http.MethodPost, "null", "", true},
		{"another site, said by the browser", http.MethodPost, "", "cross-site", true},
		{"another site reads", http.MethodGet, "http://evil.test", "", false},
	} {
		path, body := "/api/set", `{"control":"tdiv","value":0.001}`
		if tc.method == http.MethodGet {
			path, body = "/api/status", ""
		}
		r := httptest.NewRequestWithContext(t.Context(), tc.method, "http://example.com"+path, strings.NewReader(body))
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		if tc.site != "" {
			r.Header.Set("Sec-Fetch-Site", tc.site)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if got := w.Code == http.StatusForbidden; got != tc.refused {
			t.Errorf("%s: %d %s, want refused %v", tc.name, w.Code, w.Body, tc.refused)
		}
	}
}

// A GET only reads: what claims the scope for a page, or holds SOUND's
// stream, is a POST, which another site's page cannot send (sameOrigin).
// TRLC-LINKS: REQ-DSO-162
func TestWhatChangesTheScopeIsAPost(t *testing.T) {
	h := webserver.New(webtest.NewFake(false)).Handler()
	for _, path := range []string{"/api/claim", "/api/sound.bin?max=4"} {
		if rec := serve(t, h, http.MethodGet, path, ""); rec.Code == http.StatusOK {
			t.Errorf("GET %s: %d", path, rec.Code)
		}
		if rec := serve(t, h, http.MethodPost, path, ""); rec.Code != http.StatusOK {
			t.Errorf("POST %s: %d", path, rec.Code)
		}
	}
}

// A page another browser took over works nothing any more: whatever it still
// sends is refused as its frames are, and the scope keeps its settings. The
// page that has the scope, and what names no epoch (SCPI's tools, the phone
// remote), is served.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-162
func TestASupersededPageChangesNothing(t *testing.T) {
	srv := webserver.New(webtest.NewFake(false))
	h := srv.Handler()
	claim := func() string {
		if rec := serve(t, h, http.MethodPost, "/api/claim", ""); rec.Code != http.StatusOK {
			t.Fatalf("claim: %d", rec.Code)
		}
		return strconv.FormatUint(srv.Epoch().Current(), 10)
	}
	old, now := claim(), claim()
	ask := func(method, path, epoch string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader("{}"))
		if epoch != "" {
			r.Header.Set(webserver.EpochHeader, epoch)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, p := range []string{
		"/api/set", "/api/panel", "/api/refs", "/api/sheets/set", "/api/sheets/action", "/api/stream/page", "/api/stream/frames.bin",
		"/api/drawers", "/api/zones", "/api/serial", "/api/mask", "/api/sound.bin?max=4", "/api/sound", "/api/setup", "/api/any/extension",
	} {
		rec := ask(http.MethodPost, p, old)
		var out struct {
			OK  *bool  `json:"ok"`
			Err string `json:"err"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusConflict || out.OK == nil || *out.OK || out.Err == "" {
			t.Errorf("POST %s of a page taken over: %d %s", p, rec.Code, rec.Body)
		}
		for who, epoch := range map[string]string{"the page that has the scope": now, "a tool": ""} {
			if rec := ask(http.MethodPost, p, epoch); rec.Code == http.StatusConflict {
				t.Errorf("POST %s of %s: refused, %s", p, who, rec.Body)
			}
		}
	}
	// a read can hold a lease of the scope's
	if rec := ask(http.MethodGet, "/api/record.bin?sample_s=1e-6", old); rec.Code != http.StatusConflict {
		t.Errorf("a record for a page taken over: %d", rec.Code)
	}
	// the beacon of a page that goes carries no header
	if rec := ask(http.MethodPost, "/api/stream/page?epoch="+old, ""); rec.Code != http.StatusConflict {
		t.Errorf("the beacon of a page taken over: %d", rec.Code)
	}
	// and a page may always claim the scope again
	if rec := ask(http.MethodPost, "/api/claim", ""); rec.Code != http.StatusOK {
		t.Errorf("claiming again: %d", rec.Code)
	}
}

// What a page's emptied or mistyped field would send is refused with a reason
// and the scope keeps its setting: no value (a NaN is null in JSON, which
// decodes as 0), a negative time or count, a threshold outside the swing.
// TRLC-LINKS: REQ-DSO-162
func TestASettingWithoutAMeaningIsRefused(t *testing.T) {
	h := webserver.New(webtest.NewFake(false)).Handler()
	for _, body := range []string{
		`{"control":"holdoff","value":null}`, `{"control":"holdoff","value":-0.001}`, `{"control":"memdepth","value":-1}`,
		`{"control":"avgcount","value":-4}`, `{"control":"triglevel","ch":0,"value_v":null}`,
		`{"control":"pulseparams","lvl":0.5,"min":-10,"max":20,"cond":3}`, `{"control":"pulseparams","lvl":1.5,"min":10,"max":20,"cond":3}`,
		`{"control":"slopeparams","lo":-0.1,"hi":0.9,"min":1,"max":5,"cond":1}`, `{"control":"slopeparams","lo":0.1,"hi":0.9,"min":1,"max":null,"cond":1}`,
		`{"control":"videoparams","std":1,"line":-1,"neg":true}`,
	} {
		rec := serve(t, h, http.MethodPost, "/api/set", body)
		var out struct {
			OK  bool   `json:"ok"`
			Err string `json:"err"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.OK || out.Err == "" {
			t.Errorf("%s: %s", body, rec.Body)
		}
	}
	if rec := serve(t, h, http.MethodPost, "/api/set", `{"control":"tdiv","value":0.001}`); !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Errorf("a time/div: %s", rec.Body)
	}
}

// slowWriter is a reply to a client that takes nothing until let go.
type slowWriter struct {
	*httptest.ResponseRecorder
	at, let chan struct{}
}

// TRLC-LINKS: REQ-DSO-280
func (w slowWriter) Write(b []byte) (int, error) {
	select {
	case w.at <- struct{}{}:
	default:
	}
	<-w.let
	return w.ResponseRecorder.Write(b)
}

// A client slow to take its record holds up no other's.
// TRLC-LINKS: REQ-DSO-280
func TestASlowClientHoldsUpNoOthersRecord(t *testing.T) {
	h := webserver.New(webtest.NewFake(false)).Handler()
	w := slowWriter{httptest.NewRecorder(), make(chan struct{}, 1), make(chan struct{})}
	done := make(chan struct{})
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/record.bin?sample_s=1e-6", nil)
	go func() { h.ServeHTTP(w, req); close(done) }()
	<-w.at
	if rec := serve(t, h, http.MethodGet, "/api/record.bin?sample_s=1e-6", ""); rec.Code != http.StatusOK {
		t.Errorf("a second record while the first is on its way: %d %s", rec.Code, rec.Body.String())
	}
	close(w.let)
	<-done
	if w.Body.Len() < 4+2*2000 {
		t.Errorf("the slow client's own: %d bytes", w.Body.Len())
	}
}
