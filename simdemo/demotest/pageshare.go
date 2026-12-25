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

// load is what a record's read, a picture and a page's frame take of a scope's
// one core.
type load struct {
	name                string
	record, draw, reply time.Duration
}

// The loads of an SDS1000CML+ at 50 us/div, fitted to its measured rates: with
// no page open 43.5 pictures a second in Scope and 40.2 in Bus; with a page
// that got 17 and 15.5 frames a second, 36.7 and 31.8. That page asked for each
// frame, which came to 9 and 13 ms of the core. 2 ms of the 13 were records read
// and decoded for no picture, which the display's hold on the engine now
// prevents; a third of the rest was the request (measured on a PC), which a
// streamed reply saves. The costs here are what is then left: not yet measured
// on the scope.
var loads = []load{
	{"scope", 9 * time.Millisecond, 14 * time.Millisecond, 6 * time.Millisecond},
	{"bus", 11 * time.Millisecond, 14 * time.Millisecond, 8 * time.Millisecond},
}

const (
	rawCost   = 8 * time.Millisecond  // a tool's raw frame
	rawSeen   = rawCost / 2           // what of it the replying thread's clock counts
	eyeRecord = 95 * time.Millisecond // a whole record at 10 us/div read as samples: the eye's
	coreSlice = time.Millisecond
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
	cost        time.Duration // a picture's
	pictures    atomic.Int64
}

// TRLC-LINKS: REQ-DSO-168
func (s *slowScreen) Canvas() render.Canvas { return s.back }

// TRLC-LINKS: REQ-DSO-168
func (s *slowScreen) Layer() render.Layer { return s.layer }

// TRLC-LINKS: REQ-DSO-168
func (s *slowScreen) Present() {
	s.core.work(s.cost)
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
	cost time.Duration // a record read's
	read *atomic.Int64 // the records read
	dear *atomic.Bool  // a record's samples cost eyeRecord
	raw  *atomic.Bool  // the screen was last asked for as samples, not as an envelope
}

// SetDisplayPace hides the simulated board's own (it takes no time, so the
// board is no scopeapp.PacedBoard).
// TRLC-LINKS: REQ-DSO-168
func (ownerPaced) SetDisplayPace() {}

// Readout is the simulated board's at the slow core's cost.
// TRLC-LINKS: REQ-DSO-168
func (b ownerPaced) Readout() hal.Readout {
	r := b.Board.Readout()
	slow := slowReadout{r, b.core, b.cost, b.read, b.dear, b.raw}
	if sr, ok := r.(hal.ScreenReader); ok {
		return screenReadout{slow, sr}
	}
	return slow
}

type slowReadout struct {
	hal.Readout
	core *oneCore
	cost time.Duration
	read *atomic.Int64
	dear *atomic.Bool
	raw  *atomic.Bool
}

// screenReadout is a slowReadout whose board places the screen's window: the
// live picture is an envelope.
type screenReadout struct {
	slowReadout
	hal.ScreenReader
}

// ScreenWindow is the board's; the record is short enough here to be read as
// samples either way, on the scope it is not.
// TRLC-LINKS: REQ-DSO-168
func (r screenReadout) ScreenWindow(q hal.ScreenRequest) (hal.Window, error) {
	r.raw.Store(!q.Envelope)
	return r.ScreenReader.ScreenWindow(q)
}

// Read reads the record in the time a slow core takes.
// TRLC-LINKS: REQ-DSO-168
func (r slowReadout) Read(ctx context.Context, req hal.ReadRequest, dst []*sample.Frame, yield func()) error {
	cost := r.cost
	if w := req.Windows; r.dear.Load() && r.raw.Load() && len(w) > 0 && w[0].Role == hal.Main {
		cost = eyeRecord
	}
	r.core.work(cost)
	r.read.Add(1)
	return r.Readout.Read(ctx, req, dst, yield)
}

// PageShare runs a scope's application, the options of o over a simulated board
// of cfg, in virtual time on one core under each of loads, and counts the
// pictures its display puts up at 50 us/div with no page open and with one: the
// page takes a tenth of them at most, and sees 11 frames a second or more. A
// tool the user starts on it, which collects raw frames, takes a fifth with it,
// and gets 5 a second or more; one whose records are dear to read (the eye) takes
// no more, and gets one a second.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-163
func PageShare(t *testing.T, cfg simboard.Config, o func(*testing.T) scopeapp.Options) {
	t.Helper()
	for _, l := range loads {
		t.Run(l.name, func(t *testing.T) {
			opts := o(t)
			synctest.Test(t, func(t *testing.T) { pageShare(t, cfg, opts, l) })
		})
	}
}

// TRLC-LINKS: REQ-DSO-168, REQ-DSO-163
func pageShare(t *testing.T, cfg simboard.Config, o scopeapp.Options, l load) {
	t.Helper()
	core := newOneCore()
	cfg.FrameInterval = time.Millisecond
	// the live picture is an envelope, as the scopes' own boards read it; only a
	// tool reads samples
	cfg.Profile.RawAccess.WholeMost = cfg.Profile.RawAccess.MaxDepth
	sim, err := simboard.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !sim.Profile().Budget.QuietAcquire {
		t.Fatal("the profile's display has a core of its own")
	}
	scr := &slowScreen{core: core, cost: l.draw, back: render.NewImage565(&render.Metrics800x480), layer: render.NewImage565(&render.Metrics800x480)}
	var web http.Handler
	started := make(chan *scopeapp.Env, 1)
	o.Logf, o.Mark, o.MemoryLimit = t.Logf, nil, 0
	o.Listen, o.SCPIHost = "", scpihost.Config{}
	o.Serve = func(h http.Handler) { web = h }
	o.Display.Open = func() (scopeapp.Screen, error) { return scr, nil } // the scope's own engine stays: its pace and quiet lock
	o.Display.Busy = core.busy
	var records atomic.Int64
	var dear atomic.Bool
	var rawUsed atomic.Int64 // ns of core the raw replies took
	o.WebOptions = append(slices.Clip(o.WebOptions), webserver.WithReplyClock(func() time.Duration { return time.Duration(rawUsed.Load()) }))
	o.Started = func(env *scopeapp.Env) { started <- env }
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- scopeapp.Run(ctx, ownerPaced{sim, core, l.record, &records, &dear, new(atomic.Bool)}, o)
	}()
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
	measure := func() (lcd, read, page, raw float64) {
		time.Sleep(settle)
		p0, c0, f0, r0 := scr.pictures.Load(), records.Load(), frames.Load(), raws.Load()
		time.Sleep(span)
		return float64(scr.pictures.Load()-p0) / span.Seconds(), float64(records.Load()-c0) / span.Seconds(), float64(frames.Load()-f0) / span.Seconds(), float64(raws.Load()-r0) / span.Seconds()
	}
	alone, _, _, _ := measure()
	pageCtx, closePage := context.WithCancel(t.Context())
	closed := make(chan error, 2)
	go func() {
		closed <- watch(pageCtx, web, "full=1&stream=1000", &frames, 0, func() { core.work(l.reply) })
	}()
	beside, read, page, _ := measure()
	go func() { // as super-resolution asks (srLoop)
		closed <- watch(pageCtx, web, "raw=1&lease=raw", &raws, 10*time.Millisecond, func() {
			core.work(rawCost)
			rawUsed.Add(int64(rawSeen))
		})
	}()
	tooled, _, picture, raw := measure()
	dear.Store(true)
	eyed, _, _, eyes := measure()
	closePage()
	if err := errors.Join(<-closed, <-closed); err != nil {
		t.Fatal(err)
	}
	t.Logf("display %.1f pictures/s without a page; %.1f with one of %.1f records, the page %.1f frames/s; %.1f while it collects %.1f raw frames/s, the page %.1f; %.1f while it collects %.1f dear records/s",
		alone, beside, read, page, tooled, raw, picture, eyed, eyes)
	if alone < 35 {
		t.Errorf("the display alone makes %.1f pictures/s: this is no longer the scope's load", alone)
	}
	if beside < 0.9*alone || tooled < 0.8*alone {
		t.Errorf("a page takes the display from %.1f to %.1f pictures/s, and to %.1f while it collects", alone, beside, tooled)
	}
	if eyed < 0.8*alone || eyes < 0.9 {
		t.Errorf("an eye on the page takes the display from %.1f to %.1f pictures/s for %.1f records/s, want a fifth at most for 0.9", alone, eyed, eyes)
	}
	if page < 11 || raw < 5 || picture < 4 {
		t.Errorf("the page sees %.1f frames/s, want 11 or more; %.1f while it collects %.1f raw, want 4 and 5", page, picture, raw)
	}
}

// costly is a reply of one or more frames whose sending costs the core, a
// frame a write.
type costly struct {
	*httptest.ResponseRecorder
	send   func()
	frames *atomic.Int64 // those that bring news
}

// Write sends b.
// TRLC-LINKS: REQ-DSO-163
func (c costly) Write(b []byte) (int, error) {
	c.send()
	if !strings.Contains(string(b), `"unchanged":true`) {
		c.frames.Add(1)
	}
	c.Body.Reset() // the last frame is what is asked on from
	return c.ResponseRecorder.Write(b)
}

// watch asks for the frames of query as the page does, the next a rest after
// one is in, until ctx ends, and counts them; each costs the core a send.
// TRLC-LINKS: REQ-DSO-163
func watch(ctx context.Context, web http.Handler, query string, frames *atomic.Int64, rest time.Duration, send func()) error {
	since := "0"
	for ctx.Err() == nil {
		rec := httptest.NewRecorder()
		web.ServeHTTP(costly{rec, send, frames}, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/frame.bin?"+query+"&waitms=1000&since="+since, nil))
		seq, err := frameSeq(rec.Body.String())
		if err != nil {
			return err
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
