// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/panel"
)

// countedEngine counts who holds the engine's record reads off.
type countedEngine struct {
	pacedEngine
	inside *atomic.Int32
}

// TRLC-LINKS: REQ-DSO-168
func (e countedEngine) QuietRLock() { e.pacedEngine.QuietRLock(); e.inside.Add(1) }

// TRLC-LINKS: REQ-DSO-168
func (e countedEngine) QuietRUnlock() { e.inside.Add(-1); e.pacedEngine.QuietRUnlock() }

// faultyPage is a screen that fails as it puts up its third picture.
type faultyPage struct {
	darkScreen
	shows atomic.Int32
}

// TRLC-LINKS: REQ-DSO-168
func (s *faultyPage) Present() {
	if s.shows.Add(1) == 3 {
		panic("a fault in the picture")
	}
}

// A picture that fails lets the captures go on at their pace: the display that
// begins again leaves no record read waiting for the one that failed.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-1101
func TestAFaultInAPictureLetsTheReadsGoOn(t *testing.T) {
	scr := &faultyPage{darkScreen: darkScreen{shownScreen: shownScreen{canvas: render.NewImage565(&render.Metrics800x480)}}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var env *Env
	var inside atomic.Int32
	ready, done := make(chan struct{}), make(chan error, 1)
	go func() {
		done <- Run(ctx, quietBoard{halfake.New(halfake.Config{})}, Options{
			Logf: t.Logf, Product: "test", Defaults: defaults,
			Started: func(e *Env) { env = e; close(ready) },
			Display: Display{
				Open:   func() (Screen, error) { return scr, nil },
				Engine: countedEngine{pacedEngine{func() *Env { <-ready; return env }}, &inside},
			},
		})
	}()
	<-ready
	waitFor(t, "picture after the fault", func() bool { return scr.shows.Load() > 5 })
	cancel()
	if err := <-done; err != nil {
		t.Error(err)
	}
	if n := inside.Load(); n != 0 {
		t.Errorf("%d pictures still hold the record reads off", n)
	}
}

// faultyFrames fail when a record is asked for.
type faultyFrames struct{}

func (faultyFrames) WithFrame(func(*sample.Frame)) { panic("a fault in the picture") }

// A display that fails while the screen is dark leaves the light on for the one
// that begins again, which takes it for on.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-1101
func TestAFaultLeavesNoDarkScreen(t *testing.T) {
	l := newLoop(true)
	l.ui.screen = panel.ScreenOff
	l.pass(touchTick)
	l.ui.screen = panel.ScreenOn
	func() {
		defer func() {
			if recover() == nil {
				t.Error("no fault: it proves nothing")
			}
		}()
		l.g.run(faultyFrames{}, make(chan struct{}))
	}()
	if !slices.Equal(l.scr.lights, []bool{false, true}) {
		t.Errorf("lights %v", l.scr.lights)
	}
}
