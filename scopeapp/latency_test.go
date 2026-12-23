// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/panel"
)

// shownScreen notes the V/div of CH1 each picture that reaches the panel
// was drawn with.
type shownScreen struct {
	canvas render.Canvas
	mu     sync.Mutex
	drawn  float64 // the last HUD's
	shown  []float64
}

// TRLC-LINKS: REQ-DSO-168
func (s *shownScreen) Canvas() render.Canvas { return s.canvas }

// TRLC-LINKS: REQ-DSO-168
func (s *shownScreen) Layer() render.Layer { return nil }

// TRLC-LINKS: REQ-DSO-168
func (s *shownScreen) Present() {
	s.mu.Lock()
	s.shown = append(s.shown, s.drawn)
	s.mu.Unlock()
}

// TRLC-LINKS: REQ-DSO-168
func (s *shownScreen) PresentRows(int, int) {}

// TRLC-LINKS: REQ-DSO-168
func (s *shownScreen) SetLight(bool) error { return nil }

// TRLC-LINKS: REQ-DSO-168
func (s *shownScreen) pictures() []float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]float64(nil), s.shown...)
}

// A knob's turn is in the next picture drawn, and in every one after it:
// running, and stopped, where no capture comes that could bring it.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-135
func TestATurnIsInTheNextPicture(t *testing.T) {
	b := halfake.New(halfake.Config{})
	scr := &shownScreen{canvas: render.NewImage565(&render.Metrics800x480)}
	ctx, cancel := context.WithCancel(t.Context())
	envc, done := make(chan *Env, 1), make(chan error, 1)
	var env *Env
	ready := make(chan struct{})
	go func() {
		done <- Run(ctx, b, Options{
			Logf: t.Logf, Product: "test", Defaults: defaults,
			Started: func(e *Env) { envc <- e },
			Display: Display{
				Open: func() (Screen, error) { return scr, nil },
				HUD: func() render.HUD {
					<-ready
					hud := env.UI.HUD(2)
					scr.mu.Lock()
					scr.drawn = hud.Ch[0].VdivV
					scr.mu.Unlock()
					return hud
				},
			},
		})
	}()
	env = <-envc
	close(ready)
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	waitFor(t, "picture", func() bool { return len(scr.pictures()) > 0 })
	for _, running := range []bool{true, false} {
		_ = env.Model.Change(func(st *instrument.State) error {
			st.Running = running
			return nil
		})
		time.Sleep(300 * time.Millisecond) // a stopped scope's picture comes to rest
		for range 3 {
			before, n, inputs := env.UI.HUD(2).Ch[0].VdivV, len(scr.pictures()), env.UI.InputsDone()
			b.Inject(hal.InputEvent{Source: hal.FromPanel, Kind: hal.KnobEvent, Knob: panel.KnobCh1Vdiv, Steps: 1})
			waitFor(t, "input", func() bool { return env.UI.InputsDone() > inputs })
			now := env.UI.HUD(2).Ch[0].VdivV
			if now == before {
				t.Fatalf("running %v: the knob turned nothing", running)
			}
			waitFor(t, "picture with the turn", func() bool {
				p := scr.pictures()
				return p[len(p)-1] == now
			})
			// the pictures since: old ones up to the turn, then none but new
			turned := false
			for _, v := range scr.pictures()[n:] {
				if turned = turned || v == now; turned && v != now {
					t.Errorf("running %v: a picture of %v V/div after one of %v", running, v, now)
				}
			}
		}
	}
}

// A still display's wait ends with an input, also one done just before it.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-135
func TestAnInputEndsTheIdleWait(t *testing.T) {
	b := halfake.New(halfake.Config{})
	env, stop := run(t, b)
	defer stop()
	_ = env.Model.Change(func(st *instrument.State) error {
		st.Running = false
		return nil
	})
	time.Sleep(300 * time.Millisecond)
	const most = 20 * time.Second
	was, seq := env.UI.InputsDone(), env.Frames.WaitNext(0, time.Second)
	b.Inject(hal.InputEvent{Source: hal.FromPanel, Kind: hal.KnobEvent, Knob: panel.KnobAdjust, Steps: 1})
	for range 2 { // while it waits, and with the input already done
		start := time.Now()
		env.display.waitIdle(seq, was, most)
		if d := time.Since(start); d > most/2 {
			t.Fatalf("the wait took %v", d)
		}
	}
	if env.UI.InputsDone() == was {
		t.Skip("a frame came first: nothing seen of the input")
	}
	start := time.Now()
	env.display.waitIdle(env.Frames.WaitNext(0, time.Second), env.UI.InputsDone(), 30*time.Millisecond)
	if d := time.Since(start); d < 25*time.Millisecond {
		t.Fatalf("with nothing new the wait took %v, want 30 ms", d)
	}
}

// pacedEngine holds every capture of env's owner loop for its display, for as
// long as the loop may (longestPace).
type pacedEngine struct{ env func() *Env }

// TRLC-LINKS: REQ-DSO-168
func (pacedEngine) RenderPeriod() time.Duration { return 5 * time.Millisecond }

// TRLC-LINKS: REQ-DSO-168
func (e pacedEngine) SetDisplayPace(time.Duration) { e.env().cycle.SetDisplayPace(longestPace) }

// TRLC-LINKS: REQ-DSO-168
func (e pacedEngine) QuietRLock() { e.env().cycle.QuietRLock() }

// TRLC-LINKS: REQ-DSO-168
func (e pacedEngine) QuietRUnlock() { e.env().cycle.QuietRUnlock() }

// TRLC-LINKS: REQ-DSO-168
func (pacedEngine) NoteLCDFrame() {}

// A scope stops while its owner loop holds a capture for the display and the
// display waits for a frame: neither waits for the other, and the stop does
// not come to its two seconds.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-295
func TestAStopEndsTheDisplaysHold(t *testing.T) {
	for range 5 {
		scr := &shownScreen{canvas: render.NewImage565(&render.Metrics800x480)}
		ctx, cancel := context.WithCancel(t.Context())
		envc, done := make(chan *Env, 1), make(chan error, 1)
		var env *Env
		ready := make(chan struct{})
		get := func() *Env { <-ready; return env }
		go func() {
			done <- Run(ctx, halfake.New(halfake.Config{}), Options{
				Logf: t.Logf, Product: "test", Defaults: defaults,
				Started: func(e *Env) { envc <- e },
				Display: Display{Open: func() (Screen, error) { return scr, nil }, Engine: pacedEngine{get}},
			})
		}()
		env = <-envc
		close(ready)
		waitFor(t, "pictures of a paced scope", func() bool { return len(scr.pictures()) > 5 && paced(env) })
		start := time.Now()
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if d := time.Since(start); d > stopWait*3/4 {
			t.Errorf("the stop took %v", d)
		}
	}
}

// paced reports that env's owner loop holds its captures for the display.
// TRLC-LINKS: REQ-DSO-168
func paced(env *Env) bool {
	_, display := env.cycle.Pacing()
	return display > 0
}

// A setting changed while the owner loop holds a capture for the display
// makes the frame on its way one of the settings before, which the panel's
// readers skip: the display takes it all the same, so the hold ends and a
// picture of the new settings follows, time after time.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-135, REQ-DSO-008
func TestAChangeInTheHoldIsShown(t *testing.T) {
	scr := &shownScreen{canvas: render.NewImage565(&render.Metrics800x480)}
	ctx, cancel := context.WithCancel(t.Context())
	envc, done := make(chan *Env, 1), make(chan error, 1)
	var env *Env
	var drawn, stale atomic.Uint64 // the settings of the last picture's frame; pictures of older ones
	ready := make(chan struct{})
	get := func() *Env { <-ready; return env }
	go func() {
		done <- Run(ctx, halfake.New(halfake.Config{}), Options{
			Logf: t.Logf, Product: "test", Defaults: defaults,
			Started: func(e *Env) { envc <- e },
			Display: Display{
				Open: func() (Screen, error) { return scr, nil }, Engine: pacedEngine{get},
				OnFrame: func(f *sample.Frame, _ *render.HUD) {
					if f.CaptureGen != get().Model.Snapshot().CaptureGen {
						stale.Add(1)
					}
					drawn.Store(f.CaptureGen)
				},
			},
		})
	}()
	env = <-envc
	close(ready)
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	waitFor(t, "pictures of a paced scope", func() bool { return len(scr.pictures()) > 5 && paced(env) })
	for i := range 40 {
		time.Sleep(time.Duration(i*7%50) * time.Millisecond) // anywhere in the hold
		n, was := len(scr.pictures()), env.Model.Snapshot().CaptureGen
		_ = env.Model.Change(func(st *instrument.State) error {
			if i%2 == 0 {
				st.TimeDivS = map[bool]float64{true: 1e-3, false: 5e-4}[st.TimeDivS == 5e-4]
			} else {
				st.Channels[0].VoltsDiv = 3 - st.Channels[0].VoltsDiv
			}
			return nil
		})
		gen := env.Model.Snapshot().CaptureGen
		if gen == was {
			t.Fatal("the change moved no generation")
		}
		start := time.Now()
		waitFor(t, "picture of the new settings", func() bool { return drawn.Load() == gen && len(scr.pictures()) > n })
		if d := time.Since(start); d > time.Second {
			t.Errorf("change %d: shown after %v", i, d)
		}
	}
	t.Logf("%d pictures of a frame from before a change", stale.Load())
}
