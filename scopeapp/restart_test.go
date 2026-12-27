// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
)

// deafBoard is a board whose acquisition fails while deaf is set.
type deafBoard struct {
	tokenBoard
	deaf *atomic.Bool
}

type deafAcquirer struct {
	hal.Acquirer
	deaf *atomic.Bool
}

// TRLC-LINKS: REQ-DSO-294
func (b deafBoard) Acquirer() hal.Acquirer { return deafAcquirer{b.tokenBoard.Acquirer(), b.deaf} }

// TRLC-LINKS: REQ-DSO-294
func (a deafAcquirer) Arm() error {
	if a.deaf.Load() {
		return errors.New("the bus does not answer")
	}
	return a.Acquirer.Arm()
}

// startScope runs the application on b; ended waits for what Run returned.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func startScope(t *testing.T, b hal.Board, failed <-chan error, logf func(string, ...any)) (env *Env, stop func(), ended func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.WithoutCancel(t.Context()))
	done, envs := make(chan error, 1), make(chan *Env, 1)
	go func() {
		done <- Run(ctx, b, Options{
			Logf: logf, Product: "test", Defaults: defaults, Failed: failed,
			Started: func(e *Env) { envs <- e },
		})
	}()
	return <-envs, cancel, sync.OnceValue(func() error { defer cancel(); return <-done })
}

// A board that can capture no more ends the scope with the board's error, and
// the next one has its setup and its run state and says that it restarted.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func TestAFailedBoardEndsTheScopeAndTheNextGoesOn(t *testing.T) {
	for _, running := range []bool{true, false} {
		b := tokenBoard{quietBoard{halfake.New(halfake.Config{})}, filepath.Join(t.TempDir(), "app.health")}
		failed := make(chan error, 1)
		env, _, ended := startScope(t, b, failed, t.Logf)
		waitFor(t, "health token", func() bool { n, _ := token(b.path); return n > 0 })
		tb, ok := env.Model.SetTdiv(1e-3)
		if !ok {
			t.Fatal("no 1 ms/div")
		}
		env.Model.SetRunning(running)
		lost := errors.New("the worker is lost")
		failed <- lost
		if err := ended(); !errors.Is(err, lost) {
			t.Fatalf("the scope ended with %v", err)
		}
		env, stop, ended := startScope(t, b, nil, t.Logf)
		st := env.Model.Snapshot()
		if st.Running != running || st.TdivS != tb.TdivS {
			t.Errorf("after a fault: running %v at %g s/div, was %v at %g", st.Running, st.TdivS, running, tb.TdivS)
		}
		waitFor(t, "notice of the restart", func() bool {
			st := env.Model.Snapshot()
			return st.Notice == noticeRestart && !st.CaptureFault
		})
		stop()
		if err := ended(); err != nil {
			t.Errorf("asked to end: %v", err)
		}
		if run, _, _ := takeNote(b.path); run != "" {
			t.Errorf("a scope asked to end leaves the note %q", run)
		}
	}
}

// While captures fail the scope says so and stays healthy, for it serves; once they
// come again the notice is over. A stopped scope captures nothing and is well.
// Captures that fail for failMost end the scope in order.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295, REQ-DSO-008
func TestFailingCapturesAreToldAndKeepTheToken(t *testing.T) {
	var deaf atomic.Bool
	b := deafBoard{tokenBoard{quietBoard{halfake.New(halfake.Config{})}, filepath.Join(t.TempDir(), "app.health")}, &deaf}
	var mu sync.Mutex
	arms, stood := 0, ""
	env, stop, ended := startScope(t, b, nil, func(f string, a ...any) {
		mu.Lock()
		defer mu.Unlock()
		if strings.HasPrefix(f, "%s: ") {
			arms++
		}
		if strings.Contains(f, "stood still") && stood == "" {
			stood = fmt.Sprintf(f, a...)
		}
	})
	defer stop()
	frames := func() { t.Helper(); waitFor(t, "captures", func() bool { return env.Model.Snapshot().Published > 3 }) }
	frames()
	deaf.Store(true)
	waitFor(t, "notice", func() bool {
		st := env.Model.Snapshot()
		return st.CaptureFault && st.Notice == noticeFailing
	})
	old := func() bool { _, ts := token(b.path); return time.Since(time.Unix(0, int64(ts))) > 2*time.Second }
	for end := time.Now().Add(failMost * 6 / 10); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if old() {
			t.Fatal("captures fail, and the token of a scope that serves grows old")
		}
	}
	mu.Lock()
	if arms > 20 {
		t.Errorf("%d lines in the log for one dead board", arms)
	}
	if stood != "" {
		t.Errorf("the loop beats, and the log has %q", stood)
	}
	mu.Unlock()
	env.Model.SetRunning(false)
	waitFor(t, "a stopped scope's health", func() bool { return !old() && !env.Model.Snapshot().CaptureFault })
	deaf.Store(false)
	env.Model.SetRunning(true)
	n := env.Model.Snapshot().Published
	waitFor(t, "captures again", func() bool { st := env.Model.Snapshot(); return st.Published > n && !st.CaptureFault })
	deaf.Store(true)
	end := make(chan error, 1)
	go func() { end <- ended() }()
	for from := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		select {
		case err := <-end:
			if long := time.Since(from); !errors.Is(err, errCapturesStopped) || long < failMost*9/10 {
				t.Errorf("no capture for %v: the scope ends with %v", long, err)
			}
			if run, _, _ := takeNote(b.path); run != noteRunning {
				t.Errorf("the scope leaves the note %q", run)
			}
			return
		default:
		}
		if time.Since(from) > time.Minute {
			t.Fatal("captures fail for a minute and the scope goes on")
		}
	}
}

// A loop that stands still is not shown as live, and the log has where it
// stands, once.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-304
func TestALoopThatStandsIsTold(t *testing.T) {
	hold := make(chan struct{})
	b := tokenBoard{quietBoard{halfake.New(halfake.Config{})}, filepath.Join(t.TempDir(), "app.health")}
	var stacks atomic.Int32
	env, stop, ended := startScope(t, b, nil, func(f string, a ...any) {
		if strings.Contains(f, "stands still in") && strings.Contains(fmt.Sprint(a...), "standsInHere") {
			stacks.Add(1)
		}
	})
	waitFor(t, "captures", func() bool { return env.Model.Snapshot().Published > 3 })
	env.Model.Post(func(context.Context) { standsInHere(hold) })
	waitFor(t, "notice", func() bool { st := env.Model.Snapshot(); return st.CaptureFault && st.Notice == noticeStands })
	if n := stacks.Load(); n != 1 {
		t.Errorf("the loop's place is logged %d times", n)
	}
	close(hold)
	waitFor(t, "end of the notice", func() bool { return env.Model.Snapshot().Notice == "" })
	stop()
	if err := ended(); err != nil {
		t.Error(err)
	}
}

// TRLC-LINKS: REQ-DSO-294
func standsInHere(hold <-chan struct{}) { <-hold }

// A read beats with every piece, so one that stands is no better than a loop that
// does nothing; other long work has more time before it is told.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-304
func TestAReadThatStandsIsTold(t *testing.T) {
	for _, c := range []struct {
		busy  string
		after time.Duration
		told  bool
	}{
		{"", time.Second, false},
		{"", 3 * time.Second, true},
		{"reading", time.Second, false},
		{"reading", 3 * time.Second, true},
		{"processing", 3 * time.Second, false},
		{"processing", 5 * time.Second, true},
	} {
		told := false
		w := &tokenWriter{h: health{notice: func(_ string, fault bool) { told = fault }}}
		t0 := time.Now()
		w.p.alive(7, t0)
		w.tell(instrument.Stats{Running: true, Busy: c.busy}, 7, 0, t0.Add(c.after))
		if told != c.told {
			t.Errorf("%q for %v: told %v", c.busy, c.after, told)
		}
	}
}

// slowDeafBoard is a board whose captures take 1.3 s and whose records cannot be
// read while deaf is set.
type slowDeafBoard struct {
	tokenBoard
	deaf *atomic.Bool
}

type slowAcquirer struct {
	hal.Acquirer
	armed *atomic.Int64
}

type deafReadout struct {
	hal.Readout
	deaf *atomic.Bool
}

var slowArmed atomic.Int64

// TRLC-LINKS: REQ-DSO-294
func (b slowDeafBoard) Acquirer() hal.Acquirer {
	return slowAcquirer{b.tokenBoard.Acquirer(), &slowArmed}
}

// TRLC-LINKS: REQ-DSO-294
func (b slowDeafBoard) Readout() hal.Readout { return deafReadout{b.tokenBoard.Readout(), b.deaf} }

// TRLC-LINKS: REQ-DSO-294
func (a slowAcquirer) Arm() error {
	a.armed.Store(time.Now().UnixNano())
	return a.Acquirer.Arm()
}

// TRLC-LINKS: REQ-DSO-294
func (a slowAcquirer) Wait(ctx context.Context, most time.Duration) (hal.Status, error) {
	if time.Since(time.Unix(0, a.armed.Load())) < 1300*time.Millisecond {
		time.Sleep(min(most, 10*time.Millisecond))
		return hal.Status{}, hal.ErrTimeout
	}
	return a.Acquirer.Wait(ctx, most)
}

// TRLC-LINKS: REQ-DSO-294
func (r deafReadout) Read(ctx context.Context, q hal.ReadRequest, dst []*sample.Frame, yield func()) error {
	if r.deaf.Load() {
		return errors.New("the bus does not answer")
	}
	return r.Readout.Read(ctx, q, dst, yield)
}

// Records that cannot be read are told however slowly they come: the wait for the
// next one is no sign that it can be read.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-304
func TestSlowCapturesThatCannotBeReadAreTold(t *testing.T) {
	var deaf atomic.Bool
	b := slowDeafBoard{tokenBoard{quietBoard{halfake.New(halfake.Config{})}, filepath.Join(t.TempDir(), "app.health")}, &deaf}
	env, stop, ended := startScope(t, b, nil, t.Logf)
	waitFor(t, "a capture", func() bool { return env.Model.Snapshot().Published > 0 })
	deaf.Store(true)
	for end := time.Now().Add(time.Minute); !env.Model.Snapshot().CaptureFault; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no record can be read, and the scope does not say so")
		}
	}
	deaf.Store(false)
	for end := time.Now().Add(time.Minute); env.Model.Snapshot().CaptureFault; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("captures come, and the scope says they do not")
		}
	}
	stop()
	if err := ended(); err != nil {
		t.Error(err)
	}
}

// One failed capture and then long work that goes on is a healthy scope.
// TRLC-LINKS: REQ-DSO-294
func TestLongWorkAfterAFailedCaptureIsNoFault(t *testing.T) {
	var deaf atomic.Bool
	b := deafBoard{tokenBoard{quietBoard{halfake.New(halfake.Config{})}, filepath.Join(t.TempDir(), "app.health")}, &deaf}
	env, stop, ended := startScope(t, b, nil, t.Logf)
	waitFor(t, "captures", func() bool { return env.Model.Snapshot().Published > 3 })
	done := make(chan bool, 1)
	env.Model.Post(func(context.Context) { deaf.Store(true) })
	waitFor(t, "a failure", func() bool { n, _ := env.cycle.Failing(); return n > 0 })
	env.Model.Post(func(context.Context) {
		deaf.Store(false)
		told := false
		for from := time.Now(); time.Since(from) < noticeAfter+time.Second; time.Sleep(20 * time.Millisecond) {
			env.cycle.Beat()
			told = told || env.Model.Snapshot().CaptureFault
		}
		done <- told
	})
	if <-done {
		t.Error("work that goes on is told as captures that fail")
	}
	stop()
	if err := ended(); err != nil {
		t.Error(err)
	}
}

// A second fault in a row leaves the scope stopped with the reason on the screen,
// healthy, so that a setting it cannot capture at does not restart it for ever;
// captures that come again end the row.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295, REQ-DSO-304
func TestFaultsInARowEndInAStoppedScope(t *testing.T) {
	b := tokenBoard{quietBoard{halfake.New(halfake.Config{})}, filepath.Join(t.TempDir(), "app.health")}
	for n := range 4 {
		failed := make(chan error, 1)
		env, _, ended := startScope(t, b, failed, t.Logf)
		stopped := n >= faultsMost
		waitFor(t, "the run state", func() bool { return env.Model.Snapshot().Running != stopped })
		if stopped {
			waitFor(t, "the reason", func() bool { st := env.Model.Snapshot(); return st.Notice == noticeGaveUp && !st.CaptureFault })
			waitFor(t, "health token", func() bool { n, _ := token(b.path); return n > 0 })
			env.Model.SetRunning(true) // the user tries again, and it fails again
			waitFor(t, "the end of the notice", func() bool { return env.Model.Snapshot().Notice != noticeGaveUp })
		}
		failed <- errors.New("the worker is lost")
		if ended() == nil {
			t.Fatal("a lost worker did not end the scope")
		}
	}
	w := &tokenWriter{faults: 3, h: health{failing: func() (int, time.Duration) { return 0, 0 }}}
	t0 := time.Now()
	st := instrument.Stats{Running: true, Published: 5}
	w.forgive(st, t0)
	w.forgive(st, t0.Add(2*fineFor))
	if w.faults != 3 {
		t.Error("a scope without a picture since forgets its faults")
	}
	st.Published++
	w.forgive(st, t0.Add(2*fineFor))
	if w.faults != 0 {
		t.Error("captures came for two minutes and the faults still count")
	}
}

// Captures that failed twice in a row with a bus trigger on come back with it off
// and the reason on the screen, the other settings and the run state kept; a third
// fault leaves the scope stopped.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295, REQ-DSO-304
func TestFaultsInARowSwitchTheBusTriggerOff(t *testing.T) {
	b := tokenBoard{quietBoard{halfake.New(halfake.Config{})}, filepath.Join(t.TempDir(), "app.health")}
	for n := range 4 {
		failed := make(chan error, 1)
		env, _, ended := startScope(t, b, failed, t.Logf)
		waitFor(t, "health token", func() bool { n, _ := token(b.path); return n > 0 })
		if n == 0 {
			if _, ok := env.Model.SetTdiv(1e-3); !ok {
				t.Fatal("no 1 ms/div")
			}
			for _, row := range [][2]string{{"bus.protocol", "UART"}, {"bus.match", "08"}, {"bus.trigger_on", "On"}} {
				if r := env.UI.SheetSet(row[0], nil, row[1]); !r.OK {
					t.Fatalf("%s: %+v", row, r)
				}
			}
		}
		st := env.Model.State()
		if armed, running := n < faultsMost, n <= faultsMost; st.Running != running || (st.SerialMode != 0) != armed {
			t.Errorf("after %d faults: running %v, the bus trigger %d", n, st.Running, st.SerialMode)
		}
		if st.TimeDivS != 1e-3 || st.Serial.Proto != engine.SerUART || !slices.Equal(st.Serial.Bytes, []int{8}) {
			t.Errorf("after %d faults: %g s/div, the bus %+v", n, st.TimeDivS, st.Serial)
		}
		if n >= faultsMost {
			want := noticeTrigOff
			if n > faultsMost {
				want = noticeGaveUp
			}
			waitFor(t, "the reason", func() bool { return env.Model.Snapshot().Notice == want })
		}
		failed <- errors.New("the worker is lost")
		if ended() == nil {
			t.Fatal("a lost worker did not end the scope")
		}
	}
}

// A loop that hangs leaves the note of a fault on a stopped scope too, as a decoded
// stream has it: what hangs it is refused after the faults a scope takes. One that
// the scope is ended in good health, or before its first pass, leaves none.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func TestAHangOfAStoppedScopeLeavesTheNote(t *testing.T) {
	for _, c := range []struct {
		beats uint64
		after time.Duration
		note  bool
	}{{5, stepMost / 2, false}, {5, stepMost + time.Second, true}, {0, stepMost + time.Second, false}} {
		w := &tokenWriter{
			path: filepath.Join(t.TempDir(), "app.health"), logf: t.Logf, mark: func(string) {}, faults: 1,
			h: health{snap: func() instrument.Stats { return instrument.Stats{} }, beats: func() uint64 { return c.beats }},
		}
		t0 := time.Now()
		w.write(t0)
		w.write(t0.Add(c.after))
		if err := w.ended(t.Context()); err != nil {
			t.Error(err)
		}
		if run, faults, _ := takeNote(w.path); (run != "") != c.note || c.note && (run != noteStopped || faults != 1) {
			t.Errorf("%d beats, the last %v ago: the note says %q, %d faults", c.beats, c.after, run, faults)
		}
	}
}

// darkScreen is a screen whose pictures wait for the owner.
type darkScreen struct {
	shownScreen
	lit atomic.Bool
}

// TRLC-LINKS: REQ-DSO-168
func (s *darkScreen) SetLight(on bool) error { s.lit.Store(on); return nil }

// A scope asked to end while its owner hangs in a record's read, where the display
// waits for it, ends in its time, its light on and its board let go of.
// TRLC-LINKS: REQ-DSO-295, REQ-DSO-168
func TestAHangingReadDoesNotKeepTheScopeFromEnding(t *testing.T) {
	scr := &darkScreen{shownScreen: shownScreen{canvas: render.NewImage565(&render.Metrics800x480)}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	envs, done := make(chan *Env, 1), make(chan error, 1)
	var let atomic.Bool
	var env *Env
	ready := make(chan struct{})
	go func() {
		done <- Run(ctx, halfake.New(halfake.Config{}), Options{
			Logf: t.Logf, Product: "test", Defaults: defaults,
			Started: func(e *Env) { envs <- e },
			OnStop:  func() { let.Store(true) },
			Display: Display{Open: func() (Screen, error) { return scr, nil }, Engine: heldEngine{pacedEngine{func() *Env { <-ready; return env }}}},
		})
	}()
	env = <-envs
	close(ready) // the display now waits for ever
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(30 * time.Second):
		t.Error("the scope does not end while its display waits")
		return
	}
	if !let.Load() || !scr.lit.Load() {
		t.Errorf("ended with OnStop run %v, the light on %v", let.Load(), scr.lit.Load())
	}
}

// heldEngine is one whose owner never lets the display in.
type heldEngine struct{ pacedEngine }

// TRLC-LINKS: REQ-DSO-168
func (heldEngine) QuietRLock() { select {} }
