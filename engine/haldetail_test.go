package engine

import (
	"context"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// envBoard is the fake whose readout places the screen as an envelope of
// 100 buckets, as a scope's live view reads a deep record.
type envBoard struct {
	*halfake.Board
	roles *roleCount
}

func (b envBoard) Readout() hal.Readout { return envReadout{b.Board.Readout(), b.roles} }

type envReadout struct {
	hal.Readout
	roles *roleCount // nil: not counted
}

// roleCount counts the windows read, by role.
type roleCount struct {
	mu sync.Mutex
	n  map[sample.Role]int
}

// TRLC-LINKS: REQ-DSO-021
func (r *roleCount) of(role sample.Role) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.n[role]
}

// TRLC-LINKS: REQ-DSO-021
func (r envReadout) Read(ctx context.Context, q hal.ReadRequest, dst []*sample.Frame, progress func()) error {
	if r.roles != nil {
		r.roles.mu.Lock()
		for _, w := range q.Windows {
			r.roles.n[w.Role]++
		}
		r.roles.mu.Unlock()
	}
	return r.Readout.Read(ctx, q, dst, progress)
}

func (envReadout) ScreenWindow(r hal.ScreenRequest) (hal.Window, error) {
	if r.Record || !r.Envelope {
		return hal.Window{Role: hal.Main, StartSample: -1000, Span: 2000, Want: sample.RawFullRate}, nil
	}
	return hal.Window{Role: hal.Main, StartSample: -1000, Span: 2000, Points: 100, Want: sample.PeakPairs}, nil
}

// A live envelope carries its edge windows, raw at the record's rate, read
// once and carried to the frames between reads under one numbered read;
// a surface's view lease adds its stretch read at full detail, where it
// lies among the envelope's values.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021
func TestHALDetailWindows(t *testing.T) {
	b := envBoard{Board: halfake.New(halfake.Config{PeriodSamples: 400})}
	s := loopState(hal.NormalSweep)
	s.Trigger.Configs[instrument.TrigEdge] = instrument.DefaultTrigConfig(instrument.TrigEdge, 2)
	inst := instrument.New(s, nil)
	inst.LeaseMoments(time.Minute)
	c := startLoop(b, inst)
	got := c.waitFor(t, 3)
	var reads []uint64
	for _, f := range got[:3] {
		if f.Content != sample.PeakPairs {
			t.Fatalf("live frame %v, want the envelope", f.Content)
		}
		e := f.Detail(sample.Edge)
		if e == nil || e.Frame.Content != sample.RawFullRate || e.Frame.Len() != edgeWindowSamples {
			t.Fatalf("edge window %+v, want %d raw samples", e, edgeWindowSamples)
		}
		if f.Detail(sample.EdgeOpp) == nil {
			t.Fatal("no window on the opposite edge")
		}
		reads = append(reads, e.Read)
		for i := range f.Traces {
			if tr := &f.Traces[i]; tr.Unread && tr.Moments != (sample.Moments{}) {
				t.Fatalf("a channel that is off has moments %+v", tr.Moments)
			}
		}
		// the square's moments, of its samples: half high, two divisions either
		// way of the middle, which its extremes alone do not say
		if m := f.Traces[0].Moments; m.Read != e.Read || math.Abs(m.Mean-128) > 1 || math.Abs(math.Sqrt(m.Var)-2*f.Traces[0].CodesPerDiv8()) > 1 {
			t.Fatalf("moments %+v beside edge read %d", m, e.Read)
		}
	}
	if reads[0] != reads[2] {
		t.Fatalf("edge reads %v within %v, want one read carried", reads, EdgeDetailEvery)
	}
	inst.LeaseView(int(ViewWeb), instrument.ViewWindow{A: -.05, B: .05, Cols: 400}, time.Second)
	var f *sample.Frame
	var v *sample.Detail
	for deadline := time.Now().Add(5 * time.Second); v == nil && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		c.mu.Lock()
		for _, f = range c.frames {
			if v = ViewDetail(f, ViewWeb); v != nil { // read once, for the page that opened it
				break
			}
		}
		c.mu.Unlock()
	}
	c.stop()
	if v == nil {
		t.Fatal("no view window under the lease")
	}
	if v.Frame.Len() < 2 || !(v.To > v.From) {
		t.Fatalf("view window %d values at %g..%g", v.Frame.Len(), v.From, v.To)
	}
	// the stretch is a tenth of the screen about the trigger
	if mid := (v.From + v.To) / 2; mid < f.TriggerAt-2 || mid > f.TriggerAt+2 {
		t.Fatalf("view window about %g, trigger at %g", mid, f.TriggerAt)
	}
}

// The reads beside the picture take the capture loop's time, so they are made
// for a surface that shows them alone: none of a mean or an RMS while nobody
// asks, and of the page's zoomed stretch one for each frame the page takes,
// however many are captured. (They cost the CML+ a sixteenth of its pictures,
// and half of them with the page zoomed.)
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-010, REQ-DSO-021
func TestHALReadsNoDetailNobodyTakes(t *testing.T) {
	n := &roleCount{n: map[sample.Role]int{}}
	b := envBoard{halfake.New(halfake.Config{PeriodSamples: 400}), n}
	s := loopState(hal.NormalSweep)
	s.Trigger.Configs[instrument.TrigEdge] = instrument.DefaultTrigConfig(instrument.TrigEdge, 2)
	inst := instrument.New(s, nil)
	web := int(ViewWeb)
	inst.LeaseView(web, instrument.ViewWindow{A: -.05, B: .05, Cols: 400}, time.Minute)
	c := startLoopTaken(b, inst, true)
	defer c.stop()
	seen := 0
	more := func(k int) []*sample.Frame {
		t.Helper()
		got := c.waitFor(t, seen+k)[seen:]
		seen += len(got)
		return got
	}
	for start := time.Now(); time.Since(start) < EdgeDetailEvery+100*time.Millisecond; {
		more(20)
	}
	if got := n.of(sample.Stretch); got != 0 {
		t.Errorf("%d stretches read with no mean or RMS shown", got)
	}
	if got := n.of(sample.RoleView(web)); got != 1 {
		t.Errorf("the page's window read %d times in %d frames, want once for the page that opened it", got, seen)
	}
	const pages = 4
	for range pages {
		inst.AskView(web)
		with := 0
		for with == 0 {
			for _, f := range more(1) {
				if (ViewDetail(f, ViewWeb) != nil) == f.NoView {
					t.Fatalf("a frame with NoView %v has the window %v", f.NoView, !f.NoView)
				}
				if !f.NoView {
					with++
				}
			}
		}
		more(10)
	}
	if got := n.of(sample.RoleView(web)); got > 2*pages+1 {
		t.Errorf("the page's window read %d times for %d of %d frames", got, pages+1, seen)
	}
	if !inst.LeaseMoments(time.Minute) || inst.LeaseMoments(time.Minute) {
		t.Error("the first to ask for the mean is not told so, or the second is")
	}
	for start := time.Now(); ; {
		if f := more(1)[0]; f.Traces[0].Moments.Read != 0 {
			break
		}
		if time.Since(start) > 5*time.Second {
			t.Fatal("no mean of the samples for who asks for it")
		}
	}
	if got := n.of(sample.Stretch); got == 0 {
		t.Error("a mean of no samples")
	}
}

// A zoomed stretch is asked for in buckets a fabric reduces: whole words, two
// buckets of them, no coarser than wanted and over all of the stretch. Else
// every sample of it goes to the processor.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021
func TestAViewIsReadInTheFabricsBuckets(t *testing.T) {
	for _, w := range []hal.Window{
		{StartSample: -25001, Span: 55003, Points: 1000},
		{StartSample: 7, Span: 8192, Points: 1024},
		{StartSample: -3, Span: 1<<20 - 5, Points: 402},
	} {
		got, ok := viewFabric(w)
		per := got.Span / int64(got.Points)
		if !ok || per*int64(got.Points) != got.Span || per%4 != 0 || got.StartSample%4 != 0 || got.Points%2 != 0 {
			t.Errorf("%+v is read as %+v (%v)", w, got, ok)
		}
		if per > w.Span/int64(w.Points) || got.StartSample > w.StartSample || got.StartSample+got.Span < w.StartSample+w.Span || got.Span > w.Span+2*per+4 {
			t.Errorf("%+v is read as %+v: coarser, short of it or far past it", w, got)
		}
		if got.Points > 2*viewMaxBuckets {
			t.Errorf("%+v is read in %d buckets", w, got.Points)
		}
	}
	for _, w := range []hal.Window{{Span: 3000}, {Span: 3000, Points: 1000}} {
		if _, ok := viewFabric(w); ok {
			t.Errorf("%+v is not read sample by sample", w)
		}
	}
}

// slowStretches is a board whose reads of the moments' stretches take a while,
// and noted when.
type slowStretches struct {
	envBoard
	mu sync.Mutex
	at []time.Time
}

func (b *slowStretches) Readout() hal.Readout {
	return slowReadout{envReadout{b.Board.Readout(), nil}, b}
}

type slowReadout struct {
	envReadout
	b *slowStretches
}

func (r slowReadout) Read(ctx context.Context, q hal.ReadRequest, dst []*sample.Frame, progress func()) error {
	if len(q.Windows) > 0 && q.Windows[0].Role == sample.Stretch {
		r.b.mu.Lock()
		r.b.at = append(r.b.at, time.Now())
		r.b.mu.Unlock()
		time.Sleep(20 * time.Millisecond)
	}
	return r.envReadout.Read(ctx, q, dst, progress)
}

// After a setting the mean and RMS are of captures at it alone, and what the
// first one gave is read again at once and once more within the second: only
// then do the reads keep to their hundredth of the time. (A first capture that was
// off gave the mean shown for two seconds.)
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021
func TestTheMeanIsReadAgainSoonAfterASetting(t *testing.T) {
	b := &slowStretches{envBoard: envBoard{Board: halfake.New(halfake.Config{PeriodSamples: 400})}}
	s := loopState(hal.NormalSweep)
	s.Trigger.Configs[instrument.TrigEdge] = instrument.DefaultTrigConfig(instrument.TrigEdge, 2)
	inst := instrument.New(s, nil)
	show := func(d time.Duration) { // a surface shows the mean for d
		for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			inst.LeaseMoments(time.Second)
		}
	}
	c := startLoopTaken(b, inst, true)
	defer c.stop()
	c.waitFor(t, 3)
	show(1500 * time.Millisecond) // the first setting's three
	b.mu.Lock()
	before := len(b.at)
	b.mu.Unlock()
	set := time.Now()
	if err := inst.Change(func(s *instrument.State) error { s.Channels[0].VoltsDiv *= 2; return nil }); err != nil {
		t.Fatal(err)
	}
	show(1700 * time.Millisecond)
	b.mu.Lock()
	var after []time.Duration
	for _, at := range b.at[before:] {
		after = append(after, at.Sub(set).Round(time.Millisecond))
	}
	b.mu.Unlock()
	if len(after) != 3 || after[1]-after[0] > 400*time.Millisecond || after[2] > 1500*time.Millisecond {
		t.Errorf("%d reads before, then %v after the setting, want one at once, one soon and one within the second", before, after)
	}
}
