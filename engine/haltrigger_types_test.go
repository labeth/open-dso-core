package engine

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
)

// recBoard records every trigger it is asked to program.
type recBoard struct {
	*halfake.Board
	mu    *sync.Mutex
	specs *[]hal.TriggerSpec
}

func (b recBoard) Trigger() hal.Trigger { return recTrig{b.Board.Trigger(), b.mu, b.specs} }

type recTrig struct {
	hal.Trigger
	mu    *sync.Mutex
	specs *[]hal.TriggerSpec
}

func (t recTrig) Program(s hal.TriggerSpec) error {
	t.mu.Lock()
	*t.specs = append(*t.specs, s)
	t.mu.Unlock()
	return t.Trigger.Program(s)
}

// A type a host interface set in its own levels and limits is programmed
// as it is, not placed on a learned swing; one the board refuses is
// reported with the board's reason and the state goes back.
// TRLC-LINKS: REQ-DSO-011
func TestHALProgramsExplicitTypes(t *testing.T) {
	var mu sync.Mutex
	var specs []hal.TriggerSpec
	b := recBoard{halfake.New(halfake.Config{}), &mu, &specs}
	inst := instrument.New(loopState(hal.Auto), nil)
	var heard []error
	inst.OnRefused(func(err error) { mu.Lock(); heard = append(heard, err); mu.Unlock() })
	ctx, cancel := context.WithCancel(context.Background())
	l, _ := NewHALLoop(HALConfig{Board: b, Instrument: inst, IdleWait: time.Millisecond, WaitSlice: time.Millisecond})
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	_ = inst.Change(func(s *instrument.State) error {
		s.Trigger.Type = instrument.TrigPulse
		if err := s.SetTrigParam(instrument.TrigPulse, "level", instrument.ParamValue{Num: 0.3}); err != nil {
			return err
		}
		return s.SetTrigParam(instrument.TrigPulse, "limit", instrument.ParamValue{Text: "greater"})
	})
	until := func(fn func() bool) bool {
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
			mu.Lock()
			ok := fn()
			mu.Unlock()
			if ok {
				return true
			}
		}
		return false
	}
	if !until(func() bool {
		for _, s := range specs {
			if len(s.Stages) == 1 && s.Stages[0].Node == hal.NodePulse && s.Stages[0].Levels.High == 0.3 &&
				s.Stages[0].Qual != nil && s.Stages[0].Qual.Op == hal.Longer && !s.FreeRun {
				return true
			}
		}
		return false
	}) {
		t.Fatalf("no pulse programmed as set: %+v", specs)
	}
	_ = inst.Change(func(s *instrument.State) error { s.Trigger.Type = instrument.TrigWindow; return nil })
	if !until(func() bool { return len(heard) > 0 }) || !strings.Contains(heard[0].Error(), "no such trigger node") {
		t.Fatalf("refusals heard: %v", heard)
	}
	if !until(func() bool { return inst.State().Trigger.Type == instrument.TrigPulse }) {
		t.Fatalf("the type stays %v after the refusal", inst.State().Trigger.Type)
	}
}

// refuseBus refuses every protocol stage, as a board whose trigger has no
// receiver for the bus asked for.
type refuseBus struct{ recTrig }

func (t refuseBus) Program(s hal.TriggerSpec) error {
	_ = t.recTrig.Program(s)
	if len(s.Stages) > 0 && s.Stages[0].Node == hal.NodeProtocol {
		return hal.Refuse("serial trigger", "no receiver for this bus")
	}
	return nil
}

type refuseBusBoard struct{ recBoard }

func (b refuseBusBoard) Trigger() hal.Trigger {
	return refuseBus{recTrig{b.Board.Trigger(), b.mu, b.specs}}
}

// acceptBus takes every protocol stage.
type acceptBus struct{ recTrig }

func (t acceptBus) Program(s hal.TriggerSpec) error {
	if len(s.Stages) > 0 && s.Stages[0].Node == hal.NodeProtocol {
		t.mu.Lock()
		*t.specs = append(*t.specs, s)
		t.mu.Unlock()
		return nil
	}
	return t.recTrig.Program(s)
}

type acceptBusBoard struct{ recBoard }

func (b acceptBusBoard) Trigger() hal.Trigger {
	return acceptBus{recTrig{b.Board.Trigger(), b.mu, b.specs}}
}

// A serial trigger the board refuses is reported with the board's reason
// while the bus's levels are still being learned: the board is asked
// whether it takes the request before the levels are known, and the
// captures run free meanwhile.
// TRLC-LINKS: REQ-DSO-013
func TestHALSerialRefusedBeforeLevels(t *testing.T) {
	var mu sync.Mutex
	var specs []hal.TriggerSpec
	b := refuseBusBoard{recBoard{halfake.New(halfake.Config{}), &mu, &specs}}
	s := loopState(hal.NormalSweep)
	s.Trigger.Configs[instrument.TrigEdge] = instrument.DefaultTrigConfig(instrument.TrigEdge, 2)
	inst := instrument.New(s, nil)
	c := &HALCycle{b: b, inst: inst, ext: make([]extent, 2), placed: make([]bool, 2)}
	s.SerialMode = 1
	s.Serial.Proto, s.Serial.ChA, s.Serial.ChB = 2, 0, 1
	if err := c.programTrigger(s); err != nil {
		t.Fatal(err)
	}
	if got := inst.Snapshot().SerialBackend; got != "none: no receiver for this bus" {
		t.Fatalf("serial backend %q, want the board's refusal", got)
	}
	last := specs[len(specs)-1]
	if !last.FreeRun || len(last.Stages) != 1 || last.Stages[0].Node == hal.NodeProtocol {
		t.Fatalf("last programmed %+v, want the edge running free", last)
	}
	// a board that takes the request waits for the levels, running free
	c.b = acceptBusBoard{recBoard{halfake.New(halfake.Config{}), &mu, &specs}}
	if err := c.programTrigger(s); err != nil {
		t.Fatal(err)
	}
	if got := inst.Snapshot().SerialBackend; !strings.HasPrefix(got, "none: learning the signal levels") {
		t.Fatalf("serial backend %q on a board that takes the bus, want the levels learned first", got)
	}
}

// A serial trigger the board runs holds AUTO's forced captures, one going
// through every SerialFallback holds or once AutoLiveMax has passed since
// the last publish; one running free shows every capture.
// TRLC-LINKS: REQ-DSO-013
func TestHALSerialLiveness(t *testing.T) {
	var mu sync.Mutex
	var specs []hal.TriggerSpec
	s := loopState(hal.Auto)
	s.Trigger.Configs[instrument.TrigEdge] = instrument.DefaultTrigConfig(instrument.TrigEdge, 2)
	inst := instrument.New(s, nil)
	c := &HALCycle{b: refuseBusBoard{recBoard{halfake.New(halfake.Config{}), &mu, &specs}}, inst: inst, ext: make([]extent, 2), placed: make([]bool, 2)}
	busy := make([]uint8, 200)
	for i := range busy {
		busy[i] = 28
		if i%20 < 10 {
			busy[i] = 228
		}
	}
	c.learn(extentFrame(busy))
	s.SerialMode = 1
	s.Serial.Proto, s.Serial.ChA, s.Serial.ChB = 2, 0, 1
	if err := c.programTrigger(s); err != nil {
		t.Fatal(err)
	}
	c.pubAt = time.Now()
	if !c.Liveness() {
		t.Fatal("a serial trigger running free held a capture")
	}
	c.b = acceptBusBoard{recBoard{halfake.New(halfake.Config{}), &mu, &specs}}
	if err := c.programTrigger(s); err != nil {
		t.Fatal(err)
	}
	if got := inst.Snapshot().SerialBackend; got != "hardware" {
		t.Fatalf("serial backend %q", got)
	}
	shown := 0
	for range SerialFallback {
		if c.Liveness() {
			shown++
		}
	}
	if shown != 1 {
		t.Fatalf("%d of %d forced captures shown, want one", shown, SerialFallback)
	}
	c.pubAt = time.Now().Add(-AutoLiveMax)
	if !c.Liveness() {
		t.Fatal("no capture shown a second after the last publish")
	}
}

// The serial trigger's bus has a line on a channel switched off: the engine
// plans and reads it all the same, learns the bus on it and arms the
// trigger, and says what holds the hidden channel. Without a serial trigger,
// or on a one-line bus on the shown channel, only the shown one is asked for.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-013
func TestHALSerialTriggerReadsAHiddenLine(t *testing.T) {
	st := loopState(hal.Auto)
	st.Trigger.Configs[instrument.TrigEdge] = instrument.DefaultTrigConfig(instrument.TrigEdge, 2)
	st.Channels[1].On = false
	st.Serial.Proto, st.Serial.ChA, st.Serial.ChB = SerSPI, 1, 0
	chans := func(s instrument.State) []int { return StateRequest(s).Channels }
	if got := chans(st); !slices.Equal(got, []int{0}) {
		t.Fatalf("no serial trigger armed: channels %v", got)
	}
	st.SerialMode = 1
	for _, c := range []struct {
		proto, a, b int
		want        []int
	}{
		{SerSPI, 1, 0, []int{0, 1}},
		{SerI2C, 0, 1, []int{0, 1}},
		{SerQuad, 0, 1, []int{0, 1}},
		{SerUART, 0, 1, []int{0}},
		{SerUART, 1, 0, []int{0, 1}},
	} {
		s := st.Clone()
		s.Serial.Proto, s.Serial.ChA, s.Serial.ChB = c.proto, c.a, c.b
		if got := chans(s); !slices.Equal(got, c.want) {
			t.Errorf("proto %d on C%d/C%d, C2 off: channels %v, want %v", c.proto, c.a+1, c.b+1, got, c.want)
		}
	}
	off := st.Clone()
	off.Channels[0].On = false
	if got := chans(off); len(got) != 0 {
		t.Errorf("every channel off: channels %v", got)
	}

	var mu sync.Mutex
	var specs []hal.TriggerSpec
	inst := instrument.New(st, nil)
	l := startLoop(acceptBusBoard{recBoard{halfake.New(halfake.Config{}), &mu, &specs}}, inst)
	defer l.stop()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		got := inst.Snapshot()
		if got.SerialBackend == "hardware" && got.RateNote == "bus trigger" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("C2 off under an SPI trigger clocked on it: backend %q, note %q", got.SerialBackend, got.RateNote)
		}
	}
}
