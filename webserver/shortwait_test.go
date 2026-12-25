// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"
)

// A shortage that ends within the watch's next collections is waited out, not
// answered with a refusal; an asker that leaves meanwhile ends its wait.
// TRLC-LINKS: REQ-DSO-161
func TestAPictureWaitsForTheCollector(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		s := &Server{memShort: func() bool { return time.Since(start) < 3500*time.Millisecond }}
		ran := 0
		h := s.canWait(func(http.ResponseWriter, *http.Request) { ran++ })
		gone, leave := context.WithTimeout(t.Context(), time.Second)
		defer leave()
		h(httptest.NewRecorder(), httptest.NewRequestWithContext(gone, http.MethodGet, "/api/screen.png", nil))
		if took := time.Since(start); ran != 0 || took > 1100*time.Millisecond {
			t.Errorf("ran %d for an asker that left, after %v", ran, took)
		}
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/screen.png", nil))
		if rec.Code != http.StatusOK || ran != 1 {
			t.Errorf("%d %q, ran %d", rec.Code, rec.Body, ran)
		}
	})
}
