package scopeapp

import (
	"bytes"
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/settings"
	"github.com/labeth/open-dso-core/uimodel/panel"
)

// defaults is a HAL scope's power-on state: every channel on at 1 V/div,
// 1 ms/div, running.
func defaults(chans int) instrument.State {
	st := instrument.State{TimeDivS: 1e-3, Running: true}
	for range chans {
		st.Channels = append(st.Channels, hal.Channel{On: true, VoltsDiv: 1, Probe: 1, Impedance: 1e6})
	}
	return st
}

// run runs the application on b until the returned stop is called, and
// hands back its composition once the builders have run.
func run(t *testing.T, b hal.Board) (*Env, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	envc := make(chan *Env, 1)
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, b, Options{
			Logf: t.Logf, Name: "open-test", Product: "test 1.0", Defaults: defaults,
			Started: func(env *Env) { envc <- env },
		})
	}()
	var env *Env
	select {
	case env = <-envc:
	case err := <-done:
		t.Fatalf("Run: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("the composition did not come up")
	}
	return env, func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("Run did not return")
		}
	}
}

// waitFor polls cond for up to five seconds.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("no %s", what)
}

// A HAL scope's application: the board comes up, the owner loop publishes
// frames the display draws into the board's framebuffer, a change is
// saved when the application stops, and the next start restores it, C3
// and the trigger level in volts too.
// TRLC-LINKS: REQ-DSO-295, REQ-DSO-089, REQ-DSO-293
func TestRunRestoresTheSetupAcrossARestart(t *testing.T) {
	b := halfake.New(halfake.Config{Channels: 4})
	env, stop := run(t, b)
	if env.Model == nil || env.UI == nil || env.HALScope == nil || len(env.Model.State().Channels) != 4 {
		t.Fatalf("composition %+v", env)
	}
	var seq uint64
	waitFor(t, "frame", func() bool {
		seq = env.Frames.WaitNext(0, 100*time.Millisecond)
		return seq > 0
	})
	waitFor(t, "picture on the framebuffer", func() bool { return b.Presents() > 0 })

	_ = env.Model.Change(func(st *instrument.State) error {
		st.Channels[2].VoltsDiv = 2
		return st.Trigger.SetLevel(0.25, len(st.Channels))
	})
	stop()
	raw, ok := b.Storage().Settings().Get(settings.FileKey)
	if !ok || !bytes.Contains(raw, []byte(`"ch_more"`)) || !bytes.Contains(raw, []byte(`"level_v": 0.25`)) {
		t.Fatalf("the stop saved no setup:\n%s", raw)
	}

	env, stop = run(t, b)
	defer stop()
	waitFor(t, "restored setup", func() bool {
		st := env.Model.State()
		return st.Channels[2].VoltsDiv == 2 && st.Trigger.LevelV() == 0.25
	})
	if env.Setups == nil {
		t.Fatal("no setup memory")
	}
}

// The first capture is of the restored setup: one of the power-on settings,
// made while the setup is still being put back, is nobody's. The heartbeat
// goes on meanwhile. The false triggers' route is served.
// TRLC-LINKS: REQ-DSO-295, REQ-DSO-089, REQ-DSO-294, REQ-DSO-161
func TestNoCaptureBeforeTheSetupIsRestored(t *testing.T) {
	b := halfake.New(halfake.Config{})
	env, stop := run(t, b)
	tdiv := 0.0
	for _, v := range b.Profile().Timebase.TdivS {
		if v != env.Model.State().TimeDivS {
			tdiv = v
		}
	}
	_ = env.Model.Change(func(st *instrument.State) error { st.TimeDivS = tdiv; return nil })
	stop()

	var mu sync.Mutex
	var seen []float64
	var beats uint64
	ctx, cancel := context.WithCancel(t.Context())
	envc, webc, done := make(chan *Env, 1), make(chan http.Handler, 1), make(chan error, 1)
	go func() {
		done <- Run(ctx, b, Options{
			Logf: t.Logf, Name: "open-test", Product: "test 1.0", Defaults: defaults,
			Publish: func(f *sample.Frame) {
				mu.Lock()
				seen = append(seen, f.SampleS*float64(f.WinPoints))
				mu.Unlock()
			},
			UI: func(env *Env) (*panel.Controller, error) { // a slow start
				b0 := env.cycle.Beats()
				time.Sleep(300 * time.Millisecond)
				beats = env.cycle.Beats() - b0
				s := env.HALScope
				return panel.New(s.Engine(), s.Analog(), s.Levels(), s.Hardware(), s.Tdivs(), env.Model.State().TimeDivS, env.Logf), nil
			},
			Started: func(e *Env) { envc <- e },
			Serve:   func(h http.Handler) { webc <- h },
		})
	}()
	web := <-webc
	<-envc
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	waitFor(t, "frame", func() bool { mu.Lock(); defer mu.Unlock(); return len(seen) > 0 })
	mu.Lock()
	first := seen[0]
	mu.Unlock()
	if math.Abs(first-10*tdiv) > tdiv/10 {
		t.Errorf("the first capture spans %g s, want the restored setup's %g", first, 10*tdiv)
	}
	if beats == 0 {
		t.Error("no heartbeat while the captures are held")
	}
	rec := httptest.NewRecorder()
	web.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/debug/triggers", nil))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Errorf("/debug/triggers: %d %s", rec.Code, rec.Body)
	}
}

// copyRows lays a picture's rows into a wider framebuffer, the rows asked
// for only.
// TRLC-LINKS: REQ-DSO-168
func TestCopyRows(t *testing.T) {
	src := []byte{1, 2, 3, 4, 5, 6}
	dst := make([]byte, 12)
	copyRows(dst, 4, src, 2, 0, 3)
	if string(dst) != string([]byte{1, 2, 0, 0, 3, 4, 0, 0, 5, 6, 0, 0}) {
		t.Fatalf("%v", dst)
	}
	dst = make([]byte, 12)
	copyRows(dst, 4, src, 2, 1, 2)
	if string(dst) != string([]byte{0, 0, 0, 0, 3, 4, 0, 0, 0, 0, 0, 0}) {
		t.Fatalf("row 1 alone: %v", dst)
	}
}

// A setup file carried over from another scope keeps what both understand;
// its comparator word and its record depth are that scope's own and are not
// taken, and the screen says so. A file of this scope, or an old one that
// names none, is taken whole.
// TRLC-LINKS: REQ-DSO-089, REQ-DSO-072
func TestASetupOfAnotherScope(t *testing.T) {
	for _, c := range []struct {
		scope   string
		foreign bool
	}{{"another-scope", true}, {"", false}, {"own", false}} {
		b := halfake.New(halfake.Config{})
		env, stop := run(t, b)
		if err := env.Model.Change(func(st *instrument.State) error { return st.Trigger.SetLevel(0.25, len(st.Channels)) }); err != nil {
			t.Fatal(err)
		}
		tdiv := env.Model.State().TimeDivS
		for _, v := range b.Profile().Timebase.TdivS { // any but the default
			if v != tdiv {
				tdiv = v
				break
			}
		}
		stop() // saves the change
		s, ok := settings.Load(b.Storage().Settings(), settings.FileKey, t.Logf)
		if !ok || s.Scope != "open-test" {
			t.Fatalf("the setup saved names %q", s.Scope)
		}
		if s.Scope = c.scope; c.scope == "own" {
			s.Scope = env.Name
		}
		s.Trigger.LevelCode, s.Acq.MemDepth, s.TdivS = 30500, 4096, tdiv
		own, from := s.Foreign(env.Name)
		if (from != "") != c.foreign || (own.Trigger.LevelCode == 0) != c.foreign || (own.Acq.MemDepth == 0) != c.foreign || own.Scope != env.Name || own.TdivS != tdiv {
			t.Errorf("a setup of %q: from %q, %+v", c.scope, from, own)
		}
		if err := settings.Save(b.Storage().Settings(), settings.FileKey, s); err != nil {
			t.Fatal(err)
		}
		env, stop = run(t, b)
		waitFor(t, "restored time/div", func() bool { return env.Model.State().TimeDivS == tdiv }) // after the notice
		if n := env.UI.PanelStatus().Notice; strings.Contains(n, "another scope") != c.foreign {
			t.Errorf("a setup of %q: notice %q", c.scope, n)
		}
		stop()
	}
}

// A scope whose build names no product still names itself in its setups, by its
// model: another's setup is known for one.
// TRLC-LINKS: REQ-DSO-089, REQ-DSO-072
func TestAScopeWithoutANameHasItsModels(t *testing.T) {
	b := halfake.New(halfake.Config{})
	ctx, cancel := context.WithCancel(t.Context())
	envs, done := make(chan *Env, 1), make(chan error, 1)
	go func() {
		done <- Run(ctx, b, Options{Logf: t.Logf, Defaults: defaults, Started: func(e *Env) { envs <- e }})
	}()
	env := <-envs
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if m := b.Profile().Identity.Model; m == "" || env.Name != m {
		t.Errorf("the scope is named %q, its model is %q", env.Name, m)
	}
}

// The application stopped in the middle of AUTO saves the settings from before
// it, not those it was looking with.
// TRLC-LINKS: REQ-DSO-293, REQ-DSO-137
func TestAStopDuringAutoSavesTheUsersSettings(t *testing.T) {
	b := halfake.New(halfake.Config{})
	env, stop := run(t, b)
	_ = env.Model.Change(func(st *instrument.State) error {
		st.TimeDivS, st.Channels[0].VoltsDiv, st.Channels[1].VoltsDiv = 1e-3, 0.05, 0.05
		return nil
	})
	before := env.Model.State()
	if r := env.UI.RemoteKey(panel.KeyAuto, true); !r.OK {
		t.Fatalf("AUTO: %+v", r)
	}
	waitFor(t, "sweep", func() bool {
		st := env.Model.State()
		return st.TimeDivS != before.TimeDivS || st.Channels[0].VoltsDiv != before.Channels[0].VoltsDiv
	})
	if !env.UI.AutosetBusy() {
		t.Fatal("AUTO ended before the stop: it proves nothing")
	}
	stop()
	s, ok := settings.Load(b.Storage().Settings(), settings.FileKey, t.Logf)
	if !ok {
		t.Fatal("no setup saved")
	}
	if s.TdivS != before.TimeDivS || s.Ch[0].VdivV != 0.05 || s.Ch[1].VdivV != 0.05 {
		t.Errorf("saved %g s/div, %g and %g V/div", s.TdivS, s.Ch[0].VdivV, s.Ch[1].VdivV)
	}
}

// Started on the settings of a newer version, the scope says so, keeps its own
// beside them and leaves them as they are.
// TRLC-LINKS: REQ-DSO-089
func TestTheSettingsOfANewerVersionAreKept(t *testing.T) {
	const raw = `{"format":999,"version":1,"tdiv_s":"slow"}`
	b := halfake.New(halfake.Config{})
	kv := b.Storage().Settings()
	if err := kv.Put(settings.FileKey, []byte(raw)); err != nil {
		t.Fatal(err)
	}
	env, stop := run(t, b)
	waitFor(t, "notice", func() bool { return strings.Contains(env.UI.PanelStatus().Notice, "newer version") })
	_ = env.Model.Change(func(st *instrument.State) error { st.TimeDivS = 1e-6; return nil })
	stop()
	if got, _ := kv.Get(settings.FileKey); string(got) != raw {
		t.Errorf("the newer file is now %s", got)
	}
	key, _ := settings.OwnKey(kv, settings.FileKey)
	if s, ok := settings.Load(kv, key, t.Logf); !ok || s.TdivS != 1e-6 {
		t.Errorf("this version's settings at %s: %v, %g s/div", key, ok, s.TdivS)
	}
}
