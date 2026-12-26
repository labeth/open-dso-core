// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// lossyStream is fakeStream whose board counts its losses since the stream's
// start; with fail its next lease fails, past the wait's end.
type lossyStream struct {
	fakeStream
	lost uint64
	fail bool
}

func (s *lossyStream) Start(spec hal.StreamSpec) error {
	s.lost = 0
	return s.fakeStream.Start(spec)
}

func (s *lossyStream) Lease(ctx context.Context) (hal.StreamBlock, error) {
	if s.fail {
		s.fail = false
		<-ctx.Done()
		return hal.StreamBlock{}, errors.New("the stream broke")
	}
	return s.fakeStream.Lease(ctx)
}

func (s *lossyStream) Faults() hal.StreamFaults { return hal.StreamFaults{LostBlocks: s.lost} }

type lossyBoard struct {
	*halfake.Board
	st *lossyStream
}

func (b lossyBoard) Streamer() (hal.Streamer, bool) { return b.st, true }

// SOUND's losses add up over the run: a stream that starts again, whose board
// counts from none, takes none back; a stream that breaks is a loss and
// starts again, also when its error comes after the wait's end.
// TRLC-LINKS: REQ-DSO-265
func TestSoundLossesAddUp(t *testing.T) {
	st := &lossyStream{}
	_, c := NewHALLoop(HALConfig{Board: lossyBoard{halfake.New(halfake.Config{}), st}, Instrument: instrument.New(loopState(hal.Auto), nil)})
	ctx := context.Background()
	c.LeaseSound(time.Minute)
	step := func(what string, want int) {
		t.Helper()
		c.Claim(ctx)
		if got := c.SoundInfo().Losses; got != want {
			t.Errorf("%s: %d losses told, want %d", what, got, want)
		}
	}
	step("a start", 0)
	st.lost = 2
	step("two blocks lost", 2)
	step("no more lost", 2)
	st.lost, st.first = 3, st.first+500
	step("one lost that the board counts too", 3)
	st.fail = true
	step("the stream broke", 4)
	step("started again", 4)
	if n := st.starts.Load(); n != 2 {
		t.Errorf("%d starts of the stream, want 2", n)
	}
	st.lost = 1
	step("a block lost since", 5)
}

// markCycle is a cycle with SOUND's ring of 1024 samples and a triggered run on
// lane 0 at code 128, armed from the first sample.
func markCycle() (*HALCycle, func(first uint64, codes []uint16, marks ...hal.Mark)) {
	st := &markingStream{}
	_, c := NewHALLoop(HALConfig{Board: markBoard{halfake.New(halfake.Config{}), st}, Instrument: instrument.New(loopState(hal.Auto), nil)})
	s := &c.snd
	s.ring, s.st, s.rate, s.chans = NewSoundRing(10), st, 1000, []int{0, 1}
	s.tk.marker, s.tk.trigMode, s.tk.armed = st, true, true
	_ = st.SetMarks(hal.MarkSpec{Level: 128, Rise: true})
	c.SetSoundTakeTimes(0, 0.1)
	return c, func(first uint64, codes []uint16, marks ...hal.Mark) {
		fm := sample.CodeFormat{Bits: 16, Storage: sample.U16, Max: 0xffff, Mid: 0x8000}
		b := hal.StreamBlock{First: first, Words: codes, Formats: []sample.CodeFormat{fm}, Marks: marks}
		c.soundMarksTake(s.ring, b)
		s.push(s.ring, b, SoundScale{})
	}
}

// Armed for longer than the ring holds, a burst of crossings in one block
// triggers at its first, not at its last.
// TRLC-LINKS: REQ-DSO-275
func TestSoundTriggersAtABurstsFirstCrossing(t *testing.T) {
	c, push := markCycle()
	quiet := make([]uint16, 500)
	for i := range quiet {
		quiet[i] = 100 << 8
	}
	for i := range uint64(6) {
		push(i*500, quiet)
	}
	burst := append([]uint16(nil), quiet...)
	for _, at := range []int{100, 200, 300} {
		for i := range 20 {
			burst[at+i] = 150 << 8
		}
	}
	push(3000, burst, hal.Mark{At: 3300, Kind: hal.MarkRise, Count: 3})
	c.soundTrigStep(false)
	tk := c.SoundTake()
	if tk == nil || tk.Trig != 3100 {
		t.Fatalf("the take %+v, want the trigger at 3100", tk)
	}
}

// A mark from before its block's first sample lies in what went missing: it
// does not hold the trigger for ever.
// TRLC-LINKS: REQ-DSO-272, REQ-DSO-275
func TestAMarkInALossDoesNotHoldTheTrigger(t *testing.T) {
	c, push := markCycle()
	codes := make([]uint16, 500)
	push(5000, codes, hal.Mark{At: 4000, Kind: hal.MarkRise, Count: 2})
	push(5500, codes, hal.Mark{At: 5600, Kind: hal.MarkRise, Count: 1})
	c.soundTrigStep(false)
	if tk := c.SoundTake(); tk == nil || tk.Trig != 600 {
		t.Fatalf("the take %+v, want the trigger at 600", tk)
	}
}

// SOUND's state is asked for while the stream makes its ring (run with -race).
// TRLC-LINKS: REQ-DSO-265
func TestSoundInfoAsTheRingIsMade(t *testing.T) {
	_, c := NewHALLoop(HALConfig{Board: halfake.New(halfake.Config{}), Instrument: instrument.New(loopState(hal.Auto), nil)})
	done := make(chan struct{})
	go func() { defer close(done); c.soundRing() }()
	for range 100 {
		c.SoundInfo()
	}
	<-done
}
