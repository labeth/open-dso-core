// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
)

// pagedScreen is a panel of its own page, as a framebuffer is: what Present
// copied there, with the pixels spoil leaves wrong.
type pagedScreen struct {
	back  *render.Image565
	page  []byte
	spoil atomic.Bool // the next pictures leave one pixel of the old one
	reads atomic.Int32
}

// TRLC-LINKS: REQ-DSO-168
func (s *pagedScreen) Canvas() render.Canvas { return s.back }

// TRLC-LINKS: REQ-DSO-168
func (s *pagedScreen) Layer() render.Layer { return nil }

// TRLC-LINKS: REQ-DSO-168
func (s *pagedScreen) Present() {
	copy(s.page, s.back.Pix)
	if s.spoil.Load() {
		s.page[2*(200*800+300)] ^= 0x10
	}
}

// TRLC-LINKS: REQ-DSO-168
func (s *pagedScreen) PresentRows(y0, y1 int) { copy(s.page[1600*y0:1600*y1], s.back.Pix[1600*y0:]) }

// TRLC-LINKS: REQ-DSO-168
func (s *pagedScreen) SetLight(bool) error { return nil }

// TRLC-LINKS: REQ-DSO-168
func (s *pagedScreen) ReadShown(dst []byte) error {
	s.reads.Add(1)
	copy(dst, s.page)
	return nil
}

// /debug/panel.png is the page the panel shows, over the same picture drawn
// afresh: alike, running and stopped, on a page whose strips are kept; one
// pixel left wrong is counted and placed, though screen.png cannot show it.
// Unasked, the page is never read.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-168
func TestPanelProofShowsThePageOnShow(t *testing.T) {
	scr := &pagedScreen{back: render.NewImage565(&render.Metrics800x480), page: make([]byte, 2*800*480)}
	ctx, cancel := context.WithCancel(t.Context())
	envc, webc, done := make(chan *Env, 1), make(chan http.Handler, 1), make(chan error, 1)
	go func() {
		done <- Run(ctx, halfake.New(halfake.Config{}), Options{
			Logf: t.Logf, Product: "test", Defaults: defaults,
			Started: func(e *Env) { envc <- e },
			Serve:   func(h http.Handler) { webc <- h },
			Display: Display{Open: func() (Screen, error) { return scr, nil }},
		})
	}()
	web, env := <-webc, <-envc
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	ask := func() *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		web.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/debug/panel.png", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
		return rec
	}
	time.Sleep(500 * time.Millisecond)
	if n := scr.reads.Load(); n != 0 {
		t.Fatalf("the page was read %d times, unasked", n)
	}
	for _, running := range []bool{true, false} {
		_ = env.Model.Change(func(st *instrument.State) error { st.Running = running; return nil })
		for range 4 {
			rec := ask()
			if d := rec.Header().Get("X-Panel-Diff"); d != "0" {
				t.Fatalf("running %v: %s pixels differ in %s", running, d, rec.Header().Get("X-Panel-Box"))
			}
			img, err := png.Decode(bytes.NewReader(rec.Body.Bytes()))
			if err != nil || img.Bounds() != image.Rect(0, 0, 800, 960) {
				t.Fatalf("picture %v, %v", img, err)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	scr.spoil.Store(true)
	_ = env.Model.Change(func(st *instrument.State) error { st.TimeDivS *= 2; return nil }) // a new picture
	waitFor(t, "the pixel left over", func() bool {
		h := ask().Header()
		n, _ := strconv.Atoi(h.Get("X-Panel-Diff"))
		return n == 1 && h.Get("X-Panel-Box") == "300,200,301,201"
	})
}
