// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A page is a frame client while it keeps asking: one that stopped asking
// 5 s ago is not shown as one for 3 s.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-168
func TestFrameClientExpires(t *testing.T) {
	var s Server
	if s.FrameClient(time.Hour) {
		t.Fatal("a page before any asked for a frame")
	}
	s.frameAt.Store(time.Now().UnixNano())
	if !s.FrameClient(time.Second) {
		t.Fatal("no page right after a frame request")
	}
	s.frameAt.Store(time.Now().Add(-5 * time.Second).UnixNano())
	if s.FrameClient(3 * time.Second) {
		t.Fatal("a page that stopped asking 5 s ago still shows the scope")
	}
}

// A request that ends in a panic is counted, and the status names it.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-164
func TestAPanicInAHandlerIsCounted(t *testing.T) {
	s := &Server{}
	h := s.counted(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cut" {
			panic(http.ErrAbortHandler)
		}
		if r.URL.Path == "/bad" {
			var none []int
			_ = none[len(r.URL.Path)]
		}
	}))
	for _, p := range []string{"/good", "/cut", "/bad"} {
		func() {
			defer func() {
				if r := recover(); (r != nil) != (p != "/good") {
					t.Errorf("%s: net/http sees %v", p, r)
				}
			}()
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, p, nil))
		}()
	}
	if n, what := s.panics.Load(), s.lastPanic.Load(); n != 1 || what == nil || !strings.HasPrefix(*what, "/bad: runtime error: index") {
		t.Errorf("%d panics, the last %v", n, what)
	}
}

// Short of memory, the scope refuses what can wait and says why; the page's
// own frames and status go on.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-163
func TestAScopeShortOfMemoryRefusesWhatCanWait(t *testing.T) {
	short := true
	s := &Server{memShort: func() bool { return short }}
	ran := 0
	h := s.canWait(func(http.ResponseWriter, *http.Request) { ran++ })
	ask := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/debug/panel.png", nil))
		return rec
	}
	if rec := ask(); rec.Code != http.StatusServiceUnavailable || ran != 0 || !strings.Contains(rec.Body.String(), "short of memory") || rec.Header().Get("Retry-After") == "" {
		t.Errorf("%d %q, ran %d", rec.Code, rec.Body, ran)
	}
	short = false
	if rec := ask(); rec.Code != http.StatusOK || ran != 1 || s.memRefused.Load() != 1 {
		t.Errorf("%d, ran %d, %d refused", rec.Code, ran, s.memRefused.Load())
	}
}
