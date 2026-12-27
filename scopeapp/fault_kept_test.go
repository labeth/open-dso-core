// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/faults"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/render"
)

// brokenScreen is a screen whose first pictures fail.
type brokenScreen struct {
	darkScreen
	failed int
	drawn  atomic.Int32
}

// TRLC-LINKS: REQ-DSO-168
func (s *brokenScreen) Present() { s.drawn.Add(1) }

// TRLC-LINKS: REQ-DSO-168
func (s *brokenScreen) Canvas() render.Canvas {
	if s.failed++; s.failed <= 2 {
		panic("a fault in the display")
	}
	return s.darkScreen.Canvas()
}

// A fault in the display's loop leaves the scope running: it captures, its screen
// comes back, the fault is counted and it ends in order.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-295
func TestAFaultInTheDisplayLeavesTheScope(t *testing.T) {
	scr := &brokenScreen{darkScreen: darkScreen{shownScreen: shownScreen{canvas: render.NewImage565(&render.Metrics800x480)}}}
	before, _ := faults.Seen()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	envs, done := make(chan *Env, 1), make(chan error, 1)
	go func() {
		done <- Run(ctx, halfake.New(halfake.Config{}), Options{
			Logf: t.Logf, Product: "test", Defaults: defaults, Started: func(e *Env) { envs <- e },
			Display: Display{Open: func() (Screen, error) { return scr, nil }},
		})
	}()
	env := <-envs
	waitUntil := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(time.Minute); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("no %s", what)
			}
		}
	}
	waitUntil("fault", func() bool { n, _ := faults.Seen(); return n >= before+2 })
	at := env.Model.Snapshot().Frames
	waitUntil("capture after it", func() bool { return env.Model.Snapshot().Frames > at+3 })
	waitUntil("picture after it", func() bool { return scr.drawn.Load() > 0 })
	cancel()
	if err := <-done; err != nil {
		t.Error(err)
	}
}
