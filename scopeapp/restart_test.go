// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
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
		if run, _ := takeNote(b.path); run != "" {
			t.Errorf("a scope asked to end leaves the note %q", run)
		}
	}
}

// While captures fail the scope says so, then lets its health token grow old;
// once they come again both are over. A stopped scope captures nothing and is
// healthy.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-008
func TestFailingCapturesAreToldAndEndTheToken(t *testing.T) {
	var deaf atomic.Bool
	b := deafBoard{tokenBoard{quietBoard{halfake.New(halfake.Config{})}, filepath.Join(t.TempDir(), "app.health")}, &deaf}
	var mu sync.Mutex
	arms := 0
	env, stop, ended := startScope(t, b, nil, func(f string, a ...any) {
		mu.Lock()
		defer mu.Unlock()
		if strings.HasPrefix(f, "%s: ") {
			arms++
		}
		_ = a
	})
	defer func() {
		stop()
		if err := ended(); err != nil {
			t.Error(err)
		}
	}()
	frames := func() { t.Helper(); waitFor(t, "captures", func() bool { return env.Model.Snapshot().Published > 3 }) }
	frames()
	deaf.Store(true)
	waitFor(t, "notice", func() bool {
		st := env.Model.Snapshot()
		return st.CaptureFault && st.Notice == noticeFailing
	})
	old := func() bool { _, ts := token(b.path); return time.Since(time.Unix(0, int64(ts))) > 2*time.Second }
	for end := time.Now().Add(time.Minute); !old(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the scope attests its health with no captures")
		}
	}
	mu.Lock()
	if arms > 20 {
		t.Errorf("%d lines in the log for one dead board", arms)
	}
	mu.Unlock()
	env.Model.SetRunning(false)
	waitFor(t, "a stopped scope's health", func() bool { return !old() && !env.Model.Snapshot().CaptureFault })
	deaf.Store(false)
	env.Model.SetRunning(true)
	n := env.Model.Snapshot().Published
	waitFor(t, "captures again", func() bool { st := env.Model.Snapshot(); return st.Published > n && !st.CaptureFault })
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
