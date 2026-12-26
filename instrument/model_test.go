package instrument

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
)

func twoChannels() State {
	ch := hal.Channel{On: true, VoltsDiv: 1, Probe: 1, Impedance: 1e6}
	return State{Channels: []hal.Channel{ch, ch}, TimeDivS: 1e-3, Running: true}
}

// Equal must look at every field: a field added to State and left out of
// Equal would make a change of it move no generation, so the owner would
// never commit it.
// TRLC-LINKS: REQ-DSO-008
func TestEqualSeesEveryField(t *testing.T) {
	base := twoChannels()
	v := reflect.ValueOf(&base).Elem()
	for i := range v.NumField() {
		if v.Type().Field(i).Name == "CaptureGen" || v.Type().Field(i).Name == "ScaleGen" {
			continue // names the settings, is none
		}
		s := base.Clone()
		f := reflect.ValueOf(&s).Elem().Field(i)
		change, ok := map[reflect.Kind]func(){
			reflect.Slice: func() {
				if f.Type() == reflect.TypeFor[[]Zone]() {
					s.Zones = append(s.Zones, Zone{VLo: 1})
					return
				}
				s.Channels[1].Invert = true
			},
			reflect.Struct: func() { // its last field that is a number
				for k := f.NumField() - 1; k >= 0; k-- {
					switch g := f.Field(k); g.Kind() { //nolint:exhaustive // numbers only
					case reflect.Float64:
						g.SetFloat(g.Float() + 1)
						return
					case reflect.Int:
						g.SetInt(g.Int() + 1)
						return
					}
				}
			},
			reflect.Array:   func() { f.Index(0).SetBool(true) },
			reflect.Bool:    func() { f.SetBool(!f.Bool()) },
			reflect.Float64: func() { f.SetFloat(f.Float() + 1) },
			reflect.Int:     func() { f.SetInt(f.Int() + 1) },
		}[f.Kind()]
		if !ok {
			t.Fatalf("field %s: kind %v not covered by the test", v.Type().Field(i).Name, f.Kind())
		}
		change()
		if s.Equal(base) || base.Equal(s) {
			t.Errorf("field %s: a change is not seen", v.Type().Field(i).Name)
		}
	}
	if !base.Equal(base.Clone()) {
		t.Error("a clone differs")
	}
}

// A change moves the generation once; one that alters nothing, an error
// from the edit or a refusal from the check leaves state and generation.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-072
func TestChangeAndGeneration(t *testing.T) {
	refuse := hal.Refuse("V/div", "outside the ladder")
	m := New(twoChannels(), func(s State) error {
		if s.Channels[0].VoltsDiv > 10 {
			return refuse
		}
		return nil
	})
	g0 := m.Generation()
	if err := m.Change(func(s *State) error { s.TimeDivS = 1e-3; return nil }); err != nil || m.Generation() != g0 {
		t.Fatalf("no-op change: err %v gen %d want %d", err, m.Generation(), g0)
	}
	if err := m.Change(func(s *State) error { s.Channels[0].VoltsDiv = 2; return nil }); err != nil || m.Generation() != g0+1 {
		t.Fatalf("change: err %v gen %d", err, m.Generation())
	}
	if err := m.Change(func(s *State) error { s.Channels[0].VoltsDiv = 20; return nil }); !errors.Is(err, refuse) {
		t.Fatalf("check: %v", err)
	}
	boom := errors.New("boom")
	if err := m.Change(func(s *State) error { s.TimeDivS = 5; return boom }); !errors.Is(err, boom) {
		t.Fatalf("edit error: %v", err)
	}
	if got := m.State(); got.Channels[0].VoltsDiv != 2 || got.TimeDivS != 1e-3 || m.Generation() != g0+1 {
		t.Fatalf("state after refusals: %+v gen %d", got, m.Generation())
	}
	// State hands out a copy.
	m.State().Channels[0].VoltsDiv = 99
	if m.State().Channels[0].VoltsDiv != 2 {
		t.Fatal("State shares its channels")
	}
}

// The owner takes the force and the posted work once; what it applied
// comes back unless a controller changed the state since.
// TRLC-LINKS: REQ-DSO-008
func TestOwnerSide(t *testing.T) {
	m := New(twoChannels(), nil)
	_ = m.Force()
	ran := 0
	m.Post(func(context.Context) { ran++ })
	if !m.ForcePending() || !m.TakeForce() || m.TakeForce() || m.ForcePending() {
		t.Fatal("the force is not taken once")
	}
	if !m.HasWork() {
		t.Fatal("no work posted")
	}
	work := m.TakeWork()
	if len(work) != 1 || m.HasWork() || len(m.TakeWork()) != 0 {
		t.Fatalf("work taken %d", len(work))
	}
	work[0](context.Background())
	if ran != 1 {
		t.Fatalf("ran %d", ran)
	}
	ps, pgen := m.Wanted()
	if pgen != m.Generation() {
		t.Fatalf("generation %d want %d", pgen, m.Generation())
	}
	p := struct {
		State State
		Gen   uint64
	}{ps, pgen}
	snapped := p.State.Clone()
	snapped.Channels[0].VoltsDiv = 0.998
	m.Applied(snapped, p.Gen)
	if m.State().Channels[0].VoltsDiv != 0.998 {
		t.Fatal("applied state not taken back")
	}
	_ = m.Change(func(s *State) error { s.TimeDivS = 2e-3; return nil })
	stale := p.State.Clone()
	stale.Running = false
	m.Applied(stale, p.Gen)
	if got := m.State(); !got.Running || got.TimeDivS != 2e-3 {
		t.Fatalf("a newer change was overwritten: %+v", got)
	}

	if m.Acquisition() != Armed {
		t.Fatalf("run state %v", m.Acquisition())
	}
	m.SetRun(Triggered)
	if m.Acquisition() != Triggered {
		t.Fatalf("run state %v", m.Acquisition())
	}
	_ = m.Change(func(s *State) error { s.Running = false; return nil })
	if m.Acquisition() != Stopped {
		t.Fatalf("stopped run state %v", m.Acquisition())
	}

	var got []error
	m.OnRefused(func(err error) { got = append(got, err) })
	m.Refused(hal.Refuse("trigger zone", "no zone node"))
	if len(got) != 1 {
		t.Fatalf("refusals heard: %v", got)
	}
}

type frames struct{ f *sample.Frame }

func (s frames) WithFrame(fn func(*sample.Frame)) { fn(s.f) }

// Frames come from the fan-out when there is one, else from the owner's
// last published frame.
// TRLC-LINKS: REQ-DSO-020
func TestWithFrame(t *testing.T) {
	m := New(twoChannels(), nil)
	m.WithFrame(func(f *sample.Frame) {
		if f != nil {
			t.Fatal("a frame before any was published")
		}
	})
	own := &sample.Frame{Seq: 1}
	m.Published(own)
	m.WithFrame(func(f *sample.Frame) {
		if f != own {
			t.Fatal("not the published frame")
		}
	})
	fan := &sample.Frame{Seq: 2}
	m.SetFrames(frames{fan})
	m.WithFrame(func(f *sample.Frame) {
		if f != fan {
			t.Fatal("not the fan-out's frame")
		}
	})
}

// ScaleGen moves with what a record's values depend on, a V/div above all, and
// not with the trigger, the run, a channel switched on or a probe factor, which
// is worked out on the record shown.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-311
func TestScaleGeneration(t *testing.T) {
	m := New(twoChannels(), nil)
	for _, x := range []struct {
		name  string
		do    func(s *State)
		moves bool
	}{
		{"V/div", func(s *State) { s.Channels[0].VoltsDiv = 2 }, true},
		{"the same V/div", func(s *State) { s.Channels[0].VoltsDiv = 2 }, false},
		{"offset", func(s *State) { s.Channels[1].OffsetV = .5 }, true},
		{"coupling", func(s *State) { s.Channels[1].Coupling = hal.AC }, true},
		{"bandwidth limit", func(s *State) { s.Channels[1].BWLimit = 20e6 }, true},
		{"time/div", func(s *State) { s.TimeDivS = 1e-4 }, true},
		{"mode", func(s *State) { s.Mode = hal.PeakDetect }, true},
		{"probe factor", func(s *State) {
			c := &s.Channels[1]
			c.VoltsDiv, c.OffsetV, c.Probe = c.VoltsDiv*10/hal.ProbeFactor(c.Probe), c.OffsetV*10/hal.ProbeFactor(c.Probe), 10
		}, false},
		{"level", func(s *State) { _ = s.Trigger.SetLevel(.3, 2) }, false},
		{"sweep", func(s *State) { s.Sweep = hal.NormalSweep }, false},
		{"a channel off", func(s *State) { s.Channels[1].On = false }, false},
		{"stop", func(s *State) { s.Running = false }, false},
		{"run", func(s *State) { s.Running = true }, false},
		{"a writer's own", func(s *State) { s.ScaleGen = 99 }, false},
	} {
		was, captures := m.Snapshot().ScaleGen, m.Snapshot().CaptureGen
		if err := m.Change(func(s *State) error { x.do(s); return nil }); err != nil {
			t.Fatal(err)
		}
		now := m.Snapshot()
		if (now.ScaleGen != was) != x.moves || now.ScaleGen != m.State().ScaleGen || now.ScaleGen == 99 || x.moves && now.CaptureGen == captures {
			t.Errorf("%s: scale generation %d, was %d", x.name, now.ScaleGen, was)
		}
	}
}

// CaptureGen moves with everything a capture is made with, a run or a
// shot started and a channel switched off among it, and stays through a stop
// and another name for the same reader; a writer's own is not taken.
// TRLC-LINKS: REQ-DSO-008
func TestCaptureGeneration(t *testing.T) {
	m := New(twoChannels(), nil)
	for _, x := range []struct {
		name  string
		do    func(s *State)
		moves bool
	}{
		{"timebase", func(s *State) { s.TimeDivS = 1e-4 }, true},
		{"the same timebase", func(s *State) { s.TimeDivS = 1e-4 }, false},
		{"V/div", func(s *State) { s.Channels[0].VoltsDiv = 2 }, true},
		{"a channel off", func(s *State) { s.Channels[1].On = false }, true},
		{"stop", func(s *State) { s.Running = false }, false},
		{"run", func(s *State) { s.Running = true }, true},
		{"single", func(s *State) { s.Single = true }, true},
		{"a writer's own", func(s *State) { s.CaptureGen = 99 }, false},
	} {
		was := m.Snapshot().CaptureGen
		if err := m.Change(func(s *State) error { x.do(s); return nil }); err != nil {
			t.Fatal(err)
		}
		if now := m.Snapshot().CaptureGen; (now != was) != x.moves || now != m.State().CaptureGen || now == 99 {
			t.Errorf("%s: generation %d, was %d", x.name, now, was)
		}
	}
}
