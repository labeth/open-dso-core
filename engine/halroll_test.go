package engine

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// rollBoard is the fake with a stream of codes that rolls from 100 ms/div.
type rollBoard struct{ streamBoard }

func (b rollBoard) Profile() hal.Profile {
	p := b.Board.Profile()
	p.Timebase.RollFromS = 100e-3
	return p
}

// AUTO at a roll timebase scrolls the board's stream: frames flagged Roll,
// untriggered, a screen of the stream's newest codes; NORMAL captures again
// and the stream stops.
// TRLC-LINKS: REQ-DSO-010
func TestHALRollOverTheStream(t *testing.T) {
	st := &fakeStream{}
	b := rollBoard{streamBoard{halfake.New(halfake.Config{}), st}}
	s := loopState(hal.Auto)
	s.TimeDivS = 200e-3
	inst := instrument.New(s, nil)
	l, c := NewHALLoop(HALConfig{Board: b, Instrument: inst, IdleWait: time.Millisecond, WaitSlice: time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	var f *sample.Frame
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if g, _ := c.Consume(); g != nil && g.Flags.Has(sample.Roll) && !g.Traces[0].Held[g.Len()-1] {
			f = g
			break
		}
		time.Sleep(time.Millisecond)
	}
	if f == nil {
		t.Fatal("no roll frame")
	}
	if f.TrigKind != sample.Untriggered || f.TriggerAt >= 0 || len(f.Traces) != 2 || st.starts.Load() == 0 {
		t.Fatalf("roll frame %+v, %d stream starts", f, st.starts.Load())
	}
	if inst.Acquisition() != instrument.Rolling {
		t.Errorf("run state %v, want Rolling", inst.Acquisition())
	}
	n := f.Len()
	if a, b := f.Traces[0].Codes8[n-2], f.Traces[0].Codes8[n-1]; b != a+1 {
		t.Errorf("the newest codes %d, %d: want the stream's ramp", a, b)
	}

	inst.SetNorm(true)
	deadline = time.Now().Add(5 * time.Second)
	for st.stops.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if st.stops.Load() == 0 {
		t.Fatal("NORMAL did not stop the roll stream")
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if g, _ := c.Consume(); g != nil && !g.Flags.Has(sample.Roll) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("no captured frame after NORMAL")
}

// failingStream is fakeStream whose first starts fail.
type failingStream struct {
	*fakeStream
	left  atomic.Int32
	err   error
	tried atomic.Int32
}

func (s *failingStream) Start(spec hal.StreamSpec) error {
	s.tried.Add(1)
	if s.left.Add(-1) >= 0 {
		return s.err
	}
	return s.fakeStream.Start(spec)
}

type failingRollBoard struct {
	rollBoard
	st *failingStream
}

func (b failingRollBoard) Streamer() (hal.Streamer, bool) { return b.st, true }

// A roll whose stream does not start for a passing error starts again a moment
// later and rolls, without a setting changed; one the board refuses, or that
// fails time after time, captures.
// TRLC-LINKS: REQ-DSO-010
func TestHALRollStartsAgainAfterAnError(t *testing.T) {
	bus := errors.New("the bus did not answer")
	for _, c := range []struct {
		name  string
		err   error
		fails int32
		roll  bool
		tries int32
	}{
		{"a passing error", bus, 2, true, 3},
		{"an error that stays", bus, 1000, false, rollTries},
		{"a refusal", hal.Refuse("roll", "not here"), 1000, false, 1},
	} {
		st := &failingStream{fakeStream: &fakeStream{}, err: c.err}
		st.left.Store(c.fails)
		b := failingRollBoard{rollBoard{streamBoard{halfake.New(halfake.Config{}), st.fakeStream}}, st}
		s := loopState(hal.Auto)
		s.TimeDivS = 200e-3
		got := startLoop(b, instrument.New(s, nil))
		f := got.waitFor(t, 1)[0]
		got.stop()
		if f.Flags.Has(sample.Roll) != c.roll || st.tried.Load() != c.tries {
			t.Errorf("%s: rolls %v after %d starts, want %v after %d", c.name, f.Flags.Has(sample.Roll), st.tried.Load(), c.roll, c.tries)
		}
	}
}
