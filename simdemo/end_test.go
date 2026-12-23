package simdemo_test

import (
	"context"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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
