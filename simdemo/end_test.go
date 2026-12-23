package simdemo_test

import (
	"context"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/simboard"
	"github.com/labeth/open-dso-core/scopeapp"
	"github.com/labeth/open-dso-core/simdemo"
)

// A scope stopped in the middle of the panel's work leaves none of it
// running: a bus search went on for seconds with the board gone, reading
// frames and logging. And nothing is logged once Run has returned.
// TRLC-LINKS: REQ-DSO-295, REQ-DSO-135
func TestTheScopesEndEndsItsWork(t *testing.T) {
	profileYAML, _, d := fixture(t)
	for name, start := range map[string]func(*scopeapp.Env) bool{
		"a bus search": func(env *scopeapp.Env) bool {
			return env.UI.InjectButtonWait("f2", 5*time.Second) && env.UI.InjectButtonWait("adjustpush", 5*time.Second)
		},
		"AUTO": func(env *scopeapp.Env) bool {
			return env.UI.InjectButtonWait("f1", 5*time.Second) && env.UI.InjectButtonWait("auto", 5*time.Second)
		},
		"AUTO in BUS": func(env *scopeapp.Env) bool {
			return env.UI.InjectButtonWait("f2", 5*time.Second) && env.UI.InjectButtonWait("auto", 5*time.Second)
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			var lines, late atomic.Int64
			var over atomic.Bool
			up, ended := make(chan *scopeapp.Env, 1), make(chan error, 1)
			go func() {
				err := simdemo.Run(ctx, profileYAML, d, simdemo.Options{
					Version: "test", Started: func(_ *simboard.Board, env *scopeapp.Env) { up <- env },
					Logf: func(string, ...any) {
						lines.Add(1)
						if over.Load() {
							late.Add(1)
						}
					},
				})
				over.Store(true)
				ended <- err
			}()
			var env *scopeapp.Env
			select {
			case env = <-up:
			case err := <-ended:
				t.Fatalf("the scope did not start: %v", err)
			}
			if !start(env) {
				t.Fatal("a key does not run")
			}
			time.Sleep(100 * time.Millisecond)
			stop()
			if err := <-ended; err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, 1<<20)
			for g := range strings.SplitSeq(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
				if strings.Contains(g, "open-dso-core/uimodel") || strings.Contains(g, "open-dso-core/settings") || strings.Contains(g, "open-dso-core/engine") {
					t.Errorf("still running after the scope's end:\n%s", g)
				}
			}
			env.Logf("a request that outlasted the scope")
			if lines.Load() == 0 || late.Load() != 0 {
				t.Errorf("%d lines logged, %d of them after the scope's end", lines.Load(), late.Load())
			}
		})
	}
}

// boardUse counts what reaches the board of a scope.
type boardUse struct {
	*simboard.Board
	arms atomic.Int64
}

type countedAcquirer struct {
	hal.Acquirer
	n *atomic.Int64
}

// TRLC-LINKS: REQ-DSO-1001
func (a countedAcquirer) Arm() error {
	a.n.Add(1)
	return a.Acquirer.Arm()
}

// TRLC-LINKS: REQ-DSO-1001
func (b *boardUse) Acquirer() hal.Acquirer { return countedAcquirer{b.Board.Acquirer(), &b.arms} }

// A piece of the panel's work that does not end holds the scope's end for two
// seconds and no longer, and reaches the board no more: the owner loop that
// carries out its settings has ended, and it lights no lamp.
// TRLC-LINKS: REQ-DSO-295, REQ-DSO-135
func TestAStuckWorkerReachesNoBoard(t *testing.T) {
	profileYAML, _, d := fixture(t)
	var lamps, shown atomic.Int64
	o := simdemo.Options{Version: "test", OnLamps: func([]string) { lamps.Add(1) }, OnPresent: func([]byte, int, int) { shown.Add(1) }}
	sim, err := simdemo.Board(profileYAML, d, o)
	if err != nil {
		t.Fatal(err)
	}
	b := &boardUse{Board: sim}
	up, ended := make(chan *scopeapp.Env, 1), make(chan error, 1)
	so := simdemo.Compose(d, o, sim)
	so.Started = func(env *scopeapp.Env) { up <- env }
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go func() { ended <- scopeapp.Run(ctx, b, so) }()
	var env *scopeapp.Env
	select {
	case env = <-up:
	case err := <-ended:
		t.Fatal(err)
	}
	stuck, let, worked := make(chan struct{}), make(chan struct{}), make(chan struct{})
	env.UI.SetHardcopy(func() (string, error) { // the panel's own background work
		close(stuck)
		<-let
		defer close(worked)
		env.Model.SetRunning(!env.Model.Snapshot().Running)
		env.UI.SyncLEDs()
		return "", nil
	})
	if !env.UI.InjectButtonWait("print", 5*time.Second) {
		t.Fatal("the print key does not run")
	}
	<-stuck
	time.Sleep(200 * time.Millisecond)
	from := time.Now()
	stop()
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	if took := time.Since(from); took < 1900*time.Millisecond || took > 2900*time.Millisecond {
		t.Errorf("the scope ended after %v, want the 2 s it waits for its work", took)
	}
	arms, lit, pictures := b.arms.Load(), lamps.Load(), shown.Load()
	if arms == 0 || lit == 0 || pictures == 0 {
		t.Fatalf("%d arms, %d lamp words, %d pictures while it ran", arms, lit, pictures)
	}
	close(let)
	<-worked
	time.Sleep(300 * time.Millisecond)
	if a, l, p := b.arms.Load(), lamps.Load(), shown.Load(); a != arms || l != lit || p != pictures {
		t.Errorf("after the scope's end: %d arms, %d lamp words, %d pictures", a-arms, l-lit, p-pictures)
	}
}
