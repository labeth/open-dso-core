package engine

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// ringBoard is the fake that rolls on a gap-free stream of peak pairs, on an image
// and in memory of its own, or on captured chunks: as the SDS1000CML+.
type ringBoard struct {
	*halfake.Board
	r *ringState
}

// ringState is the board's: starts refused and planned.
type ringState struct {
	fakeStream
	im *fakeImages

	mu       sync.Mutex
	plan     hal.Plan
	short    bool // the planner knows of no memory
	refuse   int  // so many starts of the stream are refused the memory, and the planner knows then
	fail     error
	chunks   int // the chunked rolls started
	streams  int // the streams started
	wrongArm int // captures armed on the stream's image
	peakArm  int // peak captures armed
}

func newRingBoard() ringBoard {
	return ringBoard{halfake.New(halfake.Config{}), &ringState{im: &fakeImages{current: "general"}}}
}

func (b ringBoard) Images() (hal.Images, bool)     { return b.r.im, true }
func (b ringBoard) Streamer() (hal.Streamer, bool) { return b.r, true }
func (b ringBoard) Planner() hal.Planner           { return ringPlanner{b.Board.Planner(), b.r} }
func (b ringBoard) Acquirer() hal.Acquirer         { return ringAcquirer{b.Board.Acquirer(), b.r} }

func (b ringBoard) Profile() hal.Profile {
	p := b.Board.Profile()
	p.Timebase.RollFromS = 100e-3
	return p
}

const noRing = "a stream needs 11 MB of memory, and the scope has 8 MB to spare"

type ringPlanner struct {
	hal.Planner
	r *ringState
}

func (p ringPlanner) Plan(q hal.Request) (hal.Plan, error) {
	p.r.mu.Lock()
	short := p.r.short
	p.r.mu.Unlock()
	if q.Mode == hal.PeakDetect && short {
		return hal.Plan{}, hal.Refuse(hal.ModeRefusal, noRing)
	}
	plan, err := p.Planner.Plan(q)
	if err != nil || q.Mode != hal.RollMode {
		return plan, err
	}
	plan.Content, plan.AcqDecim = sample.ContentSetOf(sample.PeakPairs), 256
	if short {
		plan.Content = sample.ContentSetOf(sample.RawDecimated)
		plan.Instead = &hal.Refusal{Feature: "roll stream", Reason: noRing}
	}
	return plan, nil
}

type ringAcquirer struct {
	hal.Acquirer
	r *ringState
}

func (a ringAcquirer) Configure(p hal.Plan) error {
	a.r.mu.Lock()
	a.r.plan = p
	a.r.mu.Unlock()
	return a.Acquirer.Configure(p)
}

func (a ringAcquirer) Arm() error {
	a.r.mu.Lock()
	defer a.r.mu.Unlock()
	if a.r.plan.Mode == hal.PeakDetect {
		if a.r.refuse > 0 {
			a.r.refuse, a.r.short = a.r.refuse-1, true
			return hal.Refuse(hal.ModeRefusal, noRing)
		}
		a.r.peakArm++
	} else if a.r.im.Current().Name == "stream" {
		a.r.wrongArm++
		return errors.New("fabric lacks the envelope recall")
	}
	return a.Acquirer.Arm()
}

func (r *ringState) Kinds() []hal.Payload { return []hal.Payload{hal.PayloadChunks} }

// Start is refused before the image is loaded, or fails after it.
func (r *ringState) Start(s hal.StreamSpec) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.plan.Content.Has(sample.PeakPairs) {
		r.chunks++
		if r.im.Current().Name != "general" {
			_ = r.im.Load(context.Background(), nil)
		}
		return r.fakeStream.Start(s)
	}
	if r.refuse > 0 {
		r.refuse, r.short = r.refuse-1, true
		return hal.Refuse("roll stream", noRing)
	}
	_ = r.im.Load(context.Background(), []string{"stream"})
	if r.fail != nil {
		return r.fail
	}
	r.streams++
	return r.fakeStream.Start(s)
}

// ringRun is a loop on b with the refusals its user was told.
type ringRun struct {
	c    *HALCycle
	inst *instrument.Model
	mu   sync.Mutex
	said []string
}

func (r *ringRun) told() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.said, "\n")
}

func startRing(t *testing.T, b ringBoard, s instrument.State) *ringRun {
	t.Helper()
	r := &ringRun{inst: instrument.New(s, nil)}
	r.inst.OnRefused(func(err error) {
		r.mu.Lock()
		r.said = append(r.said, err.Error())
		r.mu.Unlock()
	})
	var l *Loop
	l, r.c = NewHALLoop(HALConfig{Board: b, Instrument: r.inst, IdleWait: time.Millisecond, WaitSlice: time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return r
}

func (r *ringState) look(f func(r *ringState) bool) func() bool {
	return func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return f(r)
	}
}

// A roll stream without the memory for it rolls in chunks and says why, on the
// general image and with no capture failed; it streams once the memory is back.
// The shortage is known to the planner, or found when the stream starts.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-011, REQ-DSO-012, REQ-DSO-294
func TestHALRollWithoutMemoryForItsStream(t *testing.T) {
	for name, set := range map[string]func(*ringState){
		"known":    func(r *ringState) { r.short = true },
		"at start": func(r *ringState) { r.refuse = 1 },
	} {
		t.Run(name, func(t *testing.T) {
			b := newRingBoard()
			set(b.r)
			s := loopState(hal.Auto)
			s.TimeDivS = 200e-3
			run := startRing(t, b, s)
			f := newestRoll(t, run.c, 0)
			newestRoll(t, run.c, f.Seq)
			if got := run.told(); got != "roll stream: "+noRing {
				t.Errorf("the user was told %q", got)
			}
			if n, _ := run.c.Failing(); n != 0 || b.r.im.Current().Name != "general" || len(b.r.im.loaded()) != 0 {
				t.Errorf("%d captures failed, on the %s image after loads of %v", n, b.r.im.Current().Name, b.r.im.loaded())
			}
			b.r.mu.Lock()
			b.r.short = false
			b.r.mu.Unlock()
			waitUntil(t, "the stream once the memory is back", b.r.look(func(r *ringState) bool { return r.streams == 1 }))
			newestRoll(t, run.c, f.Seq)
			if !b.r.look(func(r *ringState) bool { return r.chunks == 1 && r.wrongArm == 0 })() {
				t.Errorf("%d chunked rolls, %d captures on the stream's image", b.r.chunks, b.r.wrongArm)
			}
		})
	}
}

// A roll stream that fails time after time gives way to captures on the general
// image, never on the stream's, and the user is told what failed.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-011, REQ-DSO-294
func TestHALRollThatFailsCapturesOnTheGeneralImage(t *testing.T) {
	b := newRingBoard()
	b.r.fail = errors.New("the drum does not start")
	s := loopState(hal.Auto)
	s.TimeDivS = 200e-3
	run := startRing(t, b, s)
	waitUntil(t, "a capture", func() bool {
		f, _ := run.c.Consume()
		return f != nil && !f.Flags.Has(sample.Roll)
	})
	if n, _ := run.c.Failing(); n != 0 || b.r.im.Current().Name != "general" || !b.r.look(func(r *ringState) bool { return r.wrongArm == 0 })() {
		t.Errorf("%d captures failed, %d on the stream's image; the %s image is loaded", n, b.r.wrongArm, b.r.im.Current().Name)
	}
	if got := run.told(); got != "roll: the drum does not start" {
		t.Errorf("the user was told %q", got)
	}
}

// A peak detect whose memory went after it was planned captures as normal and says
// why; it is peak detect again once the memory is back.
// TRLC-LINKS: REQ-DSO-012, REQ-DSO-294
func TestHALPeakDetectWithoutMemoryForItsStream(t *testing.T) {
	b := newRingBoard()
	b.r.refuse = 1
	s := loopState(hal.Auto)
	s.TimeDivS, s.Mode = 1e-3, hal.PeakDetect
	run := startRing(t, b, s)
	waitUntil(t, "a capture", func() bool { f, _ := run.c.Consume(); return f != nil })
	if got := run.told(); got != "peak detect: "+noRing {
		t.Errorf("the user was told %q", got)
	}
	if n, _ := run.c.Failing(); n != 0 || !b.r.look(func(r *ringState) bool { return r.peakArm == 0 })() {
		t.Errorf("%d captures failed, %d peak captures", n, b.r.peakArm)
	}
	b.r.mu.Lock()
	b.r.short = false
	b.r.mu.Unlock()
	waitUntil(t, "peak detect once the memory is back", b.r.look(func(r *ringState) bool { return r.peakArm > 0 }))
}
