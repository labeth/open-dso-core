// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
)

// tokenBoard is a board on a core shared with the display, whose supervisor
// asked for the health token at path.
type tokenBoard struct {
	quietBoard
	path string
}

func (b tokenBoard) Platform() hal.Platform { return tokenPlatform{b.quietBoard.Platform(), b.path} }

type tokenPlatform struct {
	hal.Platform
	path string
}

func (p tokenPlatform) Handover() hal.Handover { return hal.Handover{HealthTok: p.path} }

var tokenBeats = regexp.MustCompile(` beats=(\d+) .* ts=(\d+)`)

// token is the beats and the time the token at path says; 0, 0: none.
func token(path string) (beats, ts uint64) {
	raw, _ := os.ReadFile(path)
	if m := tokenBeats.FindSubmatch(raw); m != nil {
		beats, _ = strconv.ParseUint(string(m[1]), 10, 64)
		ts, _ = strconv.ParseUint(string(m[2]), 10, 64)
	}
	return beats, ts
}

// A picture that takes for ever (a panel read back, a page's reply, on a core
// with other work) does not stop the capture loop, nor its health token: the
// owner waits for the reader no longer than its share.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-168
func TestASlowReaderDoesNotStopTheHealthToken(t *testing.T) {
	b := tokenBoard{quietBoard{halfake.New(halfake.Config{})}, filepath.Join(t.TempDir(), "app.health")}
	var hold atomic.Bool
	held, letGo := make(chan struct{}), make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	done, envs := make(chan error, 1), make(chan *Env, 1)
	go func() {
		done <- Run(ctx, b, Options{
			Logf: t.Logf, Product: "test", Defaults: defaults,
			Started: func(e *Env) { envs <- e },
			Display: Display{OnFrame: func(*sample.Frame, *render.HUD) {
				if hold.CompareAndSwap(true, false) {
					close(held)
					<-letGo
				}
			}},
		})
	}()
	defer func() {
		close(letGo)
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	env := <-envs
	waitFor(t, "health token", func() bool { n, _ := token(b.path); return n > 0 })
	hold.Store(true)
	<-held
	published := env.Model.Snapshot().Published
	waitFor(t, "captures while a picture is drawn", func() bool { return env.Model.Snapshot().Published > published+3 })
	n0, _ := token(b.path)
	waitFor(t, "fresh health token while a picture is drawn", func() bool { n, _ := token(b.path); return n > n0 })
}

// The token is written for a step of the owner that takes seconds (an FPGA
// image shifted on a busy core), and not for one that never ends, a loop that
// never ran, or one that panicked.
// TRLC-LINKS: REQ-DSO-294
func TestTheTokenOutlastsALongStepNotAWedge(t *testing.T) {
	t0 := time.Now()
	var p pulse
	if p.alive(0, t0) || p.alive(0, t0.Add(time.Second)) {
		t.Fatal("a loop that never ran is attested")
	}
	if !p.alive(7, t0) || !p.alive(7, t0.Add(7*time.Second)) {
		t.Error("a step of 7 s, the longest seen on a unit, is no wedge")
	}
	if p.alive(7, t0.Add(time.Minute)) {
		t.Error("a loop still for a minute is attested")
	}
	if !p.alive(8, t0.Add(61*time.Second)) {
		t.Error("a loop that goes on again is not attested")
	}
}

// The writer goes on while the beats stand still for a long step, and stops at
// once for an engine that panicked.
// TRLC-LINKS: REQ-DSO-294
func TestTheTokenWriterInALongStep(t *testing.T) {
	var wedged atomic.Bool
	w := &tokenWriter{
		path: filepath.Join(t.TempDir(), "app.health"), logf: t.Logf, mark: func(string) {},
		h: health{
			snap:   func() instrument.Stats { return instrument.Stats{} },
			beats:  func() uint64 { return 5 },
			wedged: wedged.Load,
		},
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() { defer close(done); w.run(stop) }()
	defer func() { close(stop); <-done }()
	var last uint64
	for range 3 {
		waitFor(t, "token of a long step", func() bool {
			_, ts := token(w.path)
			fresh := ts > last
			last = ts
			return fresh
		})
	}
	wedged.Store(true)
	w.mu.Lock() // the pass that may have seen it go on is over
	_, at := token(w.path)
	w.write(time.Now().Add(time.Minute))
	w.mu.Unlock()
	if _, ts := token(w.path); ts != at {
		t.Error("a panicked engine is attested")
	}
}

// The owner writes the token itself when the writer has not had the core: an
// FPGA image is shifted at real-time priority, and nothing else runs.
// TRLC-LINKS: REQ-DSO-294
func TestTheOwnerWritesALateToken(t *testing.T) {
	beats := uint64(1)
	w := &tokenWriter{
		path: filepath.Join(t.TempDir(), "app.health"), logf: t.Logf, mark: func(string) {},
		h: health{snap: func() instrument.Stats { return instrument.Stats{} }, beats: func() uint64 { return beats }},
	}
	w.beaten()
	if n, _ := token(w.path); n != 0 {
		t.Fatal("the owner wrote the first token")
	}
	w.write(time.Now().Add(-2 * time.Second)) // the writer's last turn
	beats = 9
	w.beaten()
	if n, _ := token(w.path); n != 9 {
		t.Errorf("the token says %d beats after the owner's ninth", n)
	}
}

// A stand of the owner's beat is logged with what the kernel was short of.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func TestAStandOfTheLoopSaysWhatItWaitedFor(t *testing.T) {
	beats, said := uint64(1), ""
	w := &tokenWriter{
		path: filepath.Join(t.TempDir(), "app.health"), mark: func(string) {},
		logf: func(f string, a ...any) { said = fmt.Sprintf(f, a...) },
		h:    health{snap: func() instrument.Stats { return instrument.Stats{} }, beats: func() uint64 { return beats }},
	}
	t0 := time.Now()
	w.write(t0)
	beats, said = 2, ""
	if w.write(t0.Add(time.Second)); said != "" {
		t.Errorf("a short step is logged: %q", said)
	}
	beats = 3
	w.write(t0.Add(4 * time.Second))
	var pages int
	var free float64
	if n, _ := fmt.Sscanf(said, "health: the capture loop's heartbeat stood still for 3s; meanwhile the program read %d pages from the disk; %f MB of memory are free", &pages, &free); n != 2 || pages > 1_000_000 {
		t.Errorf("logged %q", said)
	}
}

// A capture loop that panicked is told, on a stopped scope too: it takes no
// setting any more until the supervisor starts the scope again.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-304
func TestAPanickedLoopIsTold(t *testing.T) {
	for _, running := range []bool{true, false} {
		said, fault := "", false
		w := &tokenWriter{
			path: filepath.Join(t.TempDir(), "app.health"), logf: t.Logf, mark: func(string) {},
			h: health{
				snap:   func() instrument.Stats { return instrument.Stats{Running: running} },
				beats:  func() uint64 { return 5 },
				wedged: func() bool { return true },
				notice: func(text string, f bool) { said, fault = text, f },
			},
		}
		w.write(time.Now())
		if said != noticeWedged || !fault {
			t.Errorf("running %v: the scope says %q (fault %v)", running, said, fault)
		}
	}
}
