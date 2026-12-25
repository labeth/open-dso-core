package demotest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/simboard"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/scopeapp"
	scpihost "github.com/labeth/open-dso-core/scpi/host"
	"github.com/labeth/open-dso-core/webserver"
)

// What a record's read, a picture and a page's frame take of the one core of
// an SDS1000CML+, about: 43 pictures a second with no page open.
const (
	recordCost = 9 * time.Millisecond
	drawCost   = 13 * time.Millisecond
	replyCost  = 3 * time.Millisecond
	rawCost    = 4 * time.Millisecond // a tool's raw frame: more words
	coreSlice  = time.Millisecond
)

// oneCore is a core in virtual time: work takes it a slice at a time, in turn
// with whoever else wants it.
type oneCore struct {
	free   chan struct{} // holds the core while nobody works
	used   atomic.Int64  // ns
	at     time.Time     // when busy last looked, and what was used then
	usedAt int64
}

// newOneCore is an idle core.
// TRLC-LINKS: REQ-DSO-168
func newOneCore() *oneCore {
	c := &oneCore{free: make(chan struct{}, 1), at: time.Now()}
	c.free <- struct{}{}
	return c
}

// work takes the core for d.
// TRLC-LINKS: REQ-DSO-168
func (c *oneCore) work(d time.Duration) {
	for ; d > 0; d -= coreSlice {
		<-c.free
		time.Sleep(coreSlice)
		c.used.Add(int64(coreSlice))
		c.free <- struct{}{}
	}
}

// busy is the core's busy fraction since the last call (Display.Busy).
// TRLC-LINKS: REQ-DSO-168
func (c *oneCore) busy() float64 {
	now, used := time.Now(), c.used.Load()
	f := float64(used-c.usedAt) / max(float64(now.Sub(c.at)), 1)
	c.at, c.usedAt = now, used
	return f
}

// slowScreen is a panel whose pictures cost what a slow core's do.
type slowScreen struct {
	back, layer *render.Image565
	core        *oneCore
	pictures    atomic.Int64
}

// TRLC-LINKS: REQ-DSO-168
func (s *slowScreen) Canvas() render.Canvas { return s.back }

// TRLC-LINKS: REQ-DSO-168
func (s *slowScreen) Layer() render.Layer { return s.layer }

// TRLC-LINKS: REQ-DSO-168
func (s *slowScreen) Present() {
	s.core.work(drawCost)
	s.pictures.Add(1)
}

// TRLC-LINKS: REQ-DSO-168
func (s *slowScreen) PresentRows(int, int) {}

// TRLC-LINKS: REQ-DSO-168
func (s *slowScreen) SetLight(bool) error { return nil }

// ownerPaced is a simulated board that leaves the display's share of the core
// to the owner loop, as the scopes' own boards do: its pace and quiet lock.
// Its record reads cost what a slow core's do.
type ownerPaced struct {
	*simboard.Board
	core *oneCore
}

// SetDisplayPace hides the simulated board's own (it takes no time, so the
// board is no scopeapp.PacedBoard).
// TRLC-LINKS: REQ-DSO-168
func (ownerPaced) SetDisplayPace() {}

// Readout is the simulated board's at the slow core's cost.
// TRLC-LINKS: REQ-DSO-168
func (b ownerPaced) Readout() hal.Readout { return slowReadout{b.Board.Readout(), b.core} }

type slowReadout struct {
	hal.Readout
	core *oneCore
}

// Read reads the record in the time a slow core takes.
// TRLC-LINKS: REQ-DSO-168
func (r slowReadout) Read(ctx context.Context, req hal.ReadRequest, dst []*sample.Frame, yield func()) error {
	r.core.work(recordCost)
	return r.Readout.Read(ctx, req, dst, yield)
}

// PageShare runs a scope's application, options o over a simulated board of
// cfg, in virtual time on one core with the costs of the scope's own, and
// counts the pictures its display puts up at 50 us/div with no page open and
// with one: the page takes a tenth of them at most, and sees 15 frames a second
// or more; nor does it take more while a tool on it collects raw frames, 15 a
// second or more too.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-163
func PageShare(t *testing.T, cfg simboard.Config, o scopeapp.Options) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) { pageShare(t, cfg, o) })
}

// TRLC-LINKS: REQ-DSO-168, REQ-DSO-163
func pageShare(t *testing.T, cfg simboard.Config, o scopeapp.Options) {
	t.Helper()
	core := newOneCore()
	cfg.FrameInterval = time.Millisecond
	sim, err := simboard.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !sim.Profile().Budget.QuietAcquire {
		t.Fatal("the profile's display has a core of its own")
	}
	scr := &slowScreen{core: core, back: render.NewImage565(&render.Metrics800x480), layer: render.NewImage565(&render.Metrics800x480)}
	var web http.Handler
	started := make(chan *scopeapp.Env, 1)
	o.Logf, o.Mark, o.MemoryLimit = t.Logf, nil, 0
	o.Listen, o.SCPIHost = "", scpihost.Config{}
	o.Serve = func(h http.Handler) { web = h }
	o.Display.Open = func() (scopeapp.Screen, error) { return scr, nil } // the scope's own engine stays: its pace and quiet lock
	o.Display.Busy = core.busy
	var rawUsed atomic.Int64 // ns of core the raw replies took
	o.WebOptions = append(slices.Clip(o.WebOptions), webserver.WithReplyClock(func() time.Duration { return time.Duration(rawUsed.Load()) }))
	o.Started = func(env *scopeapp.Env) { started <- env }
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- scopeapp.Run(ctx, ownerPaced{sim, core}, o) }()
	var env *scopeapp.Env
	select {
	case env = <-started:
	case err := <-done:
		stop()
		t.Fatalf("the application ended: %v", err)
	}
	defer func() {
		stop()
		if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
			t.Errorf("the application ended: %v", err)
		}
	}()
	if err := sim.Signals().Set(0, "sine,20000,2,0"); err != nil {
		t.Fatal(err)
	}
	if err := env.Model.Change(func(st *instrument.State) error {
		st.TimeDivS, st.Running, st.Sweep = 50e-6, true, hal.Auto
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// the shares settle, then a measurement
	const settle, span = 5 * time.Second, 5 * time.Second
	var frames, raws atomic.Int64
	measure := func() (lcd, page, raw float64) {
		time.Sleep(settle)
		p0, f0, r0 := scr.pictures.Load(), frames.Load(), raws.Load()
		time.Sleep(span)
		return float64(scr.pictures.Load()-p0) / span.Seconds(), float64(frames.Load()-f0) / span.Seconds(), float64(raws.Load()-r0) / span.Seconds()
	}
	alone, _, _ := measure()
	pageCtx, closePage := context.WithCancel(t.Context())
	closed := make(chan error, 2)
	go func() {
		closed <- watch(pageCtx, web, "full=1", &frames, 0, func() { core.work(replyCost) })
	}()
	beside, page, _ := measure()
	go func() { // as super-resolution asks (srLoop)
		closed <- watch(pageCtx, web, "raw=1&lease=raw", &raws, 10*time.Millisecond, func() {
			core.work(rawCost)
			rawUsed.Add(int64(rawCost))
		})
	}()
	tooled, picture, raw := measure()
	closePage()
	if err := errors.Join(<-closed, <-closed); err != nil {
		t.Fatal(err)
	}
	t.Logf("display %.1f pictures/s without a page; %.1f with one, the page %.1f frames/s; %.1f while it collects %.1f raw frames/s, the page %.1f",
		alone, beside, page, tooled, raw, picture)
	if alone < 35 {
		t.Errorf("the display alone makes %.1f pictures/s: this is no longer the scope's load", alone)
	}
	if least := min(beside, tooled); least < 0.9*alone {
		t.Errorf("a page takes the display from %.1f to %.1f pictures/s", alone, least)
	}
	if page < 15 || raw < 15 || picture < 4 {
		t.Errorf("the page sees %.1f frames/s, want 15 or more; %.1f while it collects %.1f raw, want 4 and 15", page, picture, raw)
	}
}

// costly is a reply whose sending costs the core.
type costly struct {
	*httptest.ResponseRecorder
	send func()
}

// Write sends b.
// TRLC-LINKS: REQ-DSO-163
func (c costly) Write(b []byte) (int, error) {
	c.send()
	return c.ResponseRecorder.Write(b)
}

// watch asks for the frames of query as the page does, the next a rest after
// one is in, until ctx ends, and counts them; each costs the core a send.
// TRLC-LINKS: REQ-DSO-163
func watch(ctx context.Context, web http.Handler, query string, frames *atomic.Int64, rest time.Duration, send func()) error {
	since := "0"
	for ctx.Err() == nil {
		rec := httptest.NewRecorder()
		web.ServeHTTP(costly{rec, send}, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/frame.bin?"+query+"&waitms=1000&since="+since, nil))
		seq, err := frameSeq(rec.Body.String())
		if err != nil {
			return err
		}
		if seq != since {
			frames.Add(1)
		}
		since = seq
		time.Sleep(rest)
	}
	return nil
}

// frameSeq is the sequence number in a frame reply's header.
// TRLC-LINKS: REQ-DSO-163
func frameSeq(reply string) (string, error) {
	_, rest, ok := strings.Cut(reply, `"seq":`)
	end := strings.IndexAny(rest, ",}")
	if !ok || end < 0 {
		return "", errors.New("a frame reply without a sequence number")
	}
	_, err := strconv.ParseUint(rest[:end], 10, 64)
	return rest[:end], err
}
