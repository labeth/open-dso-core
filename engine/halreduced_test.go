package engine_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/simboard"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// reducedBoard is a simulated scope that reads its live picture reduced,
// with every window it was asked for, and reads it can be made to refuse.
type reducedBoard struct {
	*simboard.Board
	log *readLog
}

type readLog struct {
	mu    sync.Mutex
	reads []loggedRead
	busy  int // reads under way
	fail  bool
}

type loggedRead struct {
	at  time.Time
	rec hal.RecordID
	w   hal.Window
}

func (l *readLog) all() []loggedRead {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.reads)
}

func (l *readLog) refuse(v bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fail = v
}

func (b reducedBoard) Readout() hal.Readout {
	r := b.Board.Readout()
	sr, ok := r.(hal.ScreenReader)
	if !ok {
		return nil
	}
	return loggedReadout{r, sr, b.log}
}

type loggedReadout struct {
	hal.Readout
	hal.ScreenReader
	log *readLog
}

func (r loggedReadout) Read(ctx context.Context, q hal.ReadRequest, dst []*sample.Frame, yield func()) error {
	r.log.mu.Lock()
	fail := r.log.fail
	for _, w := range q.Windows {
		r.log.reads = append(r.log.reads, loggedRead{time.Now(), q.Record, w})
	}
	r.log.busy++
	r.log.mu.Unlock()
	defer func() {
		r.log.mu.Lock()
		r.log.busy--
		r.log.mu.Unlock()
	}()
	if fail {
		return errors.New("the record is gone")
	}
	return r.Readout.Read(ctx, q, dst, yield)
}

// samplesEvery is the engine's least time between two reads of a deep
// record's samples for the live picture.
const samplesEvery = 500 * time.Millisecond

// frameLog runs a HAL loop over b and keeps what it publishes.
type frameLog struct {
	mu     sync.Mutex
	frames []*sample.Frame
	cancel context.CancelFunc
	done   chan struct{}
}

func startLoop(b hal.Board, inst *instrument.Model) *frameLog {
	c := &frameLog{done: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	l, _ := engine.NewHALLoop(engine.HALConfig{Board: b, Instrument: inst, IdleWait: time.Millisecond, WaitSlice: time.Millisecond, Publish: func(f *sample.Frame) {
		c.mu.Lock()
		c.frames = append(c.frames, f)
		c.mu.Unlock()
	}})
	go func() { l.Run(ctx); close(c.done) }()
	return c
}

func (c *frameLog) now() []*sample.Frame {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.frames)
}

func (c *frameLog) waitFor(t *testing.T, n int) []*sample.Frame {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if got := c.now(); len(got) >= n {
			return got
		}
	}
	t.Fatalf("published fewer than %d frames", n)
	return nil
}

func (c *frameLog) stop() []*sample.Frame {
	c.cancel()
	<-c.done
	return c.now()
}

// settled waits until the stopped loop reads and publishes nothing more and
// returns the newest frame.
func (c *frameLog) settled(t *testing.T, l *readLog) *sample.Frame {
	t.Helper()
	frames, reads, since := -1, -1, time.Now()
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		got := c.now()
		l.mu.Lock()
		n, busy := len(l.reads), l.busy
		l.mu.Unlock()
		if busy > 0 || len(got) != frames || n != reads {
			frames, reads, since = len(got), n, time.Now()
		}
		if frames > 0 && time.Since(since) > 100*time.Millisecond {
			return got[frames-1]
		}
	}
	t.Fatal("the loop does not settle")
	return nil
}

// screenAt is the time/div whose screen holds n samples at 1 GSa/s.
func screenAt(n int) float64 { return float64(n) * 1e-9 / 10 }

func newReducedBoard(t *testing.T, channels, depth, whole int) reducedBoard {
	t.Helper()
	b, err := simboard.New(simboard.Config{Depth: depth, CodesPerDiv: 7680, FrameInterval: time.Millisecond, Profile: hal.Profile{
		Channels: channels, Format: sample.CodeFormat{Bits: 12, Storage: sample.U16, Shift: 4, Min: 0x0800, Max: 0xF7F0, Mid: 0x8000},
		Rates: []hal.Rate{{SamplesPerS: 1e9, MaxChannels: channels}}, MaxDepth: depth,
		RawAccess: hal.RawAccess{WholeMost: whole},
		Display:   hal.DisplaySpec{W: 1024, H: 600, Format: hal.ARGB8888, DivsH: 10, DivsV: 8},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Signals().Set(0, "square,2e5,2,0"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Platform().BringUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	return reducedBoard{b, &readLog{}}
}

func reducedState(channels, screen int) instrument.State {
	s := instrument.State{TimeDivS: screenAt(screen), Running: true}
	for range channels {
		s.Channels = append(s.Channels, hal.Channel{On: true, VoltsDiv: 1, Probe: 1, Impedance: 1e6})
	}
	return s
}

// last waits for a newest frame that ok takes.
func (c *frameLog) last(t *testing.T, what string, ok func(*sample.Frame) bool) *sample.Frame {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		c.mu.Lock()
		var f *sample.Frame
		if n := len(c.frames); n > 0 {
			f = c.frames[n-1]
		}
		c.mu.Unlock()
		if f != nil && ok(f) {
			return f
		}
	}
	t.Fatalf("no frame: %s", what)
	return nil
}

func isEnvelope(f *sample.Frame) bool { return f.Content == sample.PeakPairs }
func isSamples(f *sample.Frame) bool  { return f.Content == sample.RawFullRate }

// The live picture of a deep record moves its envelope alone; a lease gets
// samples at once and then at most twice a second, envelopes keeping the
// picture live between; without the lease no samples are read.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-1003
func TestReducedLivePicture(t *testing.T) {
	const screen = 300_000 // four channels: over samplesAlways
	b := newReducedBoard(t, 4, screen, 100_000)
	inst := instrument.New(reducedState(4, screen), nil)
	c := startLoop(b, inst)
	c.waitFor(t, 3)
	for _, r := range b.log.all() {
		if r.w.Role == hal.Main && (r.w.Want != sample.PeakPairs || r.w.Points <= 0 || r.w.Points > 4000) || r.w.Role != hal.Main && r.w.Span > 2048 {
			t.Errorf("a live picture read %+v", r.w)
		}
	}
	renew := func() { inst.Lease("test", instrument.RecordNeed{FullRate: true}, 10*time.Second) } // the most a lease lasts
	renew()
	from := time.Now()
	c.last(t, "samples under the lease", isSamples)
	c.last(t, "an envelope between", isEnvelope)
	count := func() (raw, env int) {
		for _, f := range c.now()[3:] {
			if isSamples(f) {
				raw++
			} else {
				env++
			}
		}
		return raw, env
	}
	for time.Since(from) < 90*time.Second {
		if raw, _ := count(); raw >= 3 {
			break
		}
		renew()
		time.Sleep(10 * time.Millisecond)
	}
	c.stop()
	raw, env := count()
	if raw < 3 || env == 0 {
		t.Errorf("%d pictures of samples and %d envelopes under the lease", raw, env)
	}
	var at time.Time
	for _, r := range b.log.all() {
		if r.w.Role != hal.Main || r.w.Want == sample.PeakPairs {
			continue
		}
		if !at.IsZero() && r.at.Sub(at) < samplesEvery {
			t.Errorf("samples read again after %v", r.at.Sub(at))
		}
		at = r.at
	}
}

// The average of a deep record is that of its envelopes, minima with
// minima.
// TRLC-LINKS: REQ-DSO-012
func TestReducedAverage(t *testing.T) {
	const screen = 300_000
	b := newReducedBoard(t, 4, screen, 100_000)
	s := reducedState(4, screen)
	s.Mode, s.Averages = hal.Average, 4
	c := startLoop(b, instrument.New(s, nil))
	got := c.waitFor(t, 5)
	c.stop()
	f := got[4]
	if !isEnvelope(f) || f.Flags.Has(sample.Ordered) || f.Cond.Filter != "average 4/4" {
		t.Fatalf("the average is %v, flags %b, %q", f.Content, f.Flags, f.Cond.Filter)
	}
	for k := 0; k+1 < f.Traces[0].Valid; k += 2 {
		if f.Traces[0].Codes16[k] > f.Traces[0].Codes16[k+1] {
			t.Fatalf("pair %d is (%d, %d)", k/2, f.Traces[0].Codes16[k], f.Traces[0].Codes16[k+1])
		}
	}
}

// rawOf reads the stored record of the stopped board: the samples w covers.
func rawOf(t *testing.T, b reducedBoard, start, span int64) *sample.Frame {
	t.Helper()
	f := &sample.Frame{}
	err := b.Board.Readout().Read(t.Context(), hal.ReadRequest{Windows: []hal.Window{{Role: hal.Main, StartSample: start, Span: span, Want: sample.RawFullRate}}}, []*sample.Frame{f}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// A stopped record longer than the scope shows whole is held as its
// envelope: a zoom reads its own stretch, a deep one as samples, once; a
// setting changed since does not change the record's scale; a lease reads
// the samples of all of it, once.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-010, REQ-DSO-021, REQ-DSO-1003
func TestReducedStoppedRecord(t *testing.T) {
	const screen = 300_000
	b := newReducedBoard(t, 2, screen, 100_000)
	inst := instrument.New(reducedState(2, screen), nil)
	c := startLoop(b, inst)
	defer c.stop()
	c.waitFor(t, 2)
	inst.SetRunning(false)
	for inst.State().Running {
		time.Sleep(time.Millisecond)
	}
	held := c.settled(t, b.log)
	if !isEnvelope(held) || held.Detail(sample.Edge) == nil {
		t.Fatalf("the stopped record is %v with edge window %v", held.Content, held.Detail(sample.Edge))
	}
	whole := rawOf(t, b, -int64(screen)/2, screen)

	// a deep zoom about the trigger: a five-hundredth of the screen
	_ = inst.Change(func(s *instrument.State) error { s.Channels[0].VoltsDiv, s.TimeDivS = 2, 1e-6; return nil })
	inst.LeaseView(0, instrument.ViewWindow{A: -.001, B: .001, Cols: 800}, 50*time.Millisecond)
	z := c.last(t, "the zoom's samples", func(f *sample.Frame) bool { return f.Detail(sample.RoleView(0)) != nil })
	d := z.Detail(sample.RoleView(0))
	if !isEnvelope(z) || !isSamples(d.Frame) || d.Frame.Len() != screen/500 {
		t.Fatalf("the zoom shows %v, %d values of %v", z.Content, d.Frame.Len(), d.Frame.Content)
	}
	if !slices.Equal(d.Frame.Traces[0].Codes16, whole.Traces[0].Codes16[screen/2-screen/1000:][:screen/500]) {
		t.Error("the zoom's samples are not the record's there")
	}
	if d.Frame.Traces[0].Scale != held.Traces[0].Scale || z.Traces[0].Scale != held.Traces[0].Scale {
		t.Errorf("scale %+v, the record's is %+v", d.Frame.Traces[0].Scale, held.Traces[0].Scale)
	}
	if z.Detail(sample.Edge) == nil {
		t.Error("the zoom lost the edge windows")
	}
	n := len(b.log.all())
	time.Sleep(100 * time.Millisecond) // the lease ended: nothing is read for it
	if m := len(b.log.all()); m != n {
		t.Errorf("%d reads while nothing moved", m-n)
	}
	inst.LeaseView(1, instrument.ViewWindow{A: -.01, B: .01, Cols: 400}, time.Minute)
	z = c.last(t, "the second surface's zoom", func(f *sample.Frame) bool { return f.Detail(sample.RoleView(1)) != nil })
	if z.Detail(sample.RoleView(0)) == nil || z.Detail(sample.RoleView(1)).Frame.Content != sample.PeakPairs {
		t.Error("the second surface's zoom took the first's place, or is no envelope of its stretch")
	}

	inst.Lease("test", instrument.RecordNeed{FullRate: true}, 10*time.Second)
	f := c.last(t, "the record's samples", isSamples)
	if !slices.Equal(f.Traces[0].Codes16, whole.Traces[0].Codes16) || !slices.Equal(f.Traces[1].Codes16, whole.Traces[1].Codes16) {
		t.Error("the samples are not the record's")
	}
	if f.Traces[0].Scale != held.Traces[0].Scale {
		t.Error("the samples took the scale set since")
	}
	if f.ContentID == held.ContentID {
		t.Error("the samples have the envelope's content id: what was worked out from that answers for them")
	}
	n = len(b.log.all())
	inst.Lease("test", instrument.RecordNeed{}, 0)
	time.Sleep(50 * time.Millisecond)
	if m := len(b.log.all()); m != n {
		t.Errorf("%d reads after the samples were held", m-n)
	}
	for _, r := range b.log.all()[len(b.log.all())-3:] {
		if r.rec != held.Status.Record {
			t.Errorf("a read of the stopped record names record %+v, want %+v", r.rec, held.Status.Record)
		}
	}
}

// Stopped under a lease, the record comes as samples at once; one no
// longer than WholeMost does without a lease, and nothing is read again.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-1003
func TestReducedStopsOnSamples(t *testing.T) {
	const screen = 300_000
	for _, tc := range []struct {
		name  string
		whole int
		lease bool
	}{{"leased", 100_000, true}, {"short enough", screen, false}} {
		t.Run(tc.name, func(t *testing.T) {
			b := newReducedBoard(t, 1, screen, tc.whole)
			s := reducedState(1, screen)
			s.Single = true
			inst := instrument.New(s, nil)
			if tc.lease {
				inst.Lease("test", instrument.RecordNeed{FullRate: true}, 10*time.Second)
			}
			c := startLoop(b, inst)
			got := c.waitFor(t, 2)
			inst.LeaseView(0, instrument.ViewWindow{A: -.01, B: .01, Cols: 800}, time.Minute)
			time.Sleep(50 * time.Millisecond)
			if n := len(c.stop()); n != 2 {
				t.Errorf("published %d frames", n)
			}
			if !isSamples(got[1]) || got[1].Len() != screen {
				t.Errorf("the stopped record is %d values of %v", got[1].Len(), got[1].Content)
			}
		})
	}
}

// A board that no longer gives the stopped record costs what is shown
// nothing, and is not asked for its samples again.
// TRLC-LINKS: REQ-DSO-008
func TestReducedRecordLost(t *testing.T) {
	const screen = 300_000
	b := newReducedBoard(t, 1, screen, 100_000)
	s := reducedState(1, screen)
	s.Single = true
	inst := instrument.New(s, nil)
	c := startLoop(b, inst)
	held := c.waitFor(t, 2)[1]
	b.log.refuse(true)
	inst.Lease("test", instrument.RecordNeed{Samples: 1}, 10*time.Second)
	c.waitFor(t, 3)
	n := len(b.log.all())
	inst.Lease("test", instrument.RecordNeed{Samples: 2}, 10*time.Second)
	got := c.waitFor(t, 4)
	c.stop()
	if m := len(b.log.all()); m != n {
		t.Errorf("asked %d times more", m-n)
	}
	for _, f := range got[2:] {
		if !isEnvelope(f) || f.ContentID != held.ContentID {
			t.Errorf("shown now: %v", f.Content)
		}
	}
}

// The enhanced resolution of a deep record filters its samples, live and
// stopped.
// TRLC-LINKS: REQ-DSO-012
func TestReducedEres(t *testing.T) {
	const screen = 300_000
	b := newReducedBoard(t, 1, screen, 100_000)
	s := reducedState(1, screen)
	s.Single = true
	inst := instrument.New(s, nil)
	c := startLoop(b, inst)
	defer c.stop()
	c.waitFor(t, 2)
	_ = inst.Change(func(s *instrument.State) error { s.Mode, s.EresLen = hal.HighRes, 9; return nil })
	f := c.last(t, "the filtered record", isSamples)
	if f.Cond.Guard == 0 {
		t.Errorf("the record is not filtered: %q", f.Cond.Filter)
	}
	_ = inst.Change(func(s *instrument.State) error { s.Mode = hal.Normal; return nil })
	f = c.last(t, "the record as read", func(f *sample.Frame) bool { return f.Cond.Guard == 0 && isSamples(f) })
	if !slices.Equal(f.Traces[0].Codes16, rawOf(t, b, -screen/2, screen).Traces[0].Codes16) {
		t.Error("the record as read differs from the board's")
	}
}
