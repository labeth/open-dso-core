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

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/uimodel/panel"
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

// A display without a page to read has no such route: a screen that cannot
// give one, no screen, and the touch layout answer 404 at once.
// TRLC-LINKS: REQ-DSO-161
func TestPanelProofIsNotThereWithoutAPage(t *testing.T) {
	plain := func() (Screen, error) {
		return &shownScreen{canvas: render.NewImage565(&render.Metrics800x480)}, nil
	}
	paged := func() (Screen, error) {
		return &pagedScreen{back: render.NewImage565(&render.Metrics1024x600), page: make([]byte, 2*1024*600)}, nil
	}
	for name, o := range map[string]Options{
		"a screen without a page": {Display: Display{Open: plain}},
		"no screen":               {Display: Display{Open: func() (Screen, error) { return nil, nil }}},
		"the touch layout":        {Display: Display{Open: paged}, Touch: func(*Env) panel.HDOptions { return panel.HDOptions{} }},
	} {
		t.Run(name, func(t *testing.T) {
			var b hal.Board = halfake.New(halfake.Config{})
			if o.Touch != nil {
				b = touchBoard{halfake.New(halfake.Config{Channels: 4}), nil}
			}
			ctx, cancel := context.WithCancel(t.Context())
			envc, webc, done := make(chan *Env, 1), make(chan http.Handler, 1), make(chan error, 1)
			o.Logf, o.Product, o.Defaults = t.Logf, "test", defaults
			o.Started, o.Serve = func(e *Env) { envc <- e }, func(h http.Handler) { webc <- h }
			go func() { done <- Run(ctx, b, o) }()
			web, env := <-webc, <-envc
			defer func() {
				cancel()
				if err := <-done; err != nil {
					t.Error(err)
				}
			}()
			if (env.HD != nil) != (o.Touch != nil) {
				t.Fatalf("the touch layout: %v", env.HD != nil)
			}
			time.Sleep(200 * time.Millisecond) // the display is up
			start, rec := time.Now(), httptest.NewRecorder()
			web.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/debug/panel.png", nil))
			if rec.Code != http.StatusNotFound || time.Since(start) > shotWait/3 {
				t.Errorf("status %d after %v", rec.Code, time.Since(start))
			}
		})
	}
}
