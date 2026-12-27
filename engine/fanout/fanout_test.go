// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package fanout

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/sample"
)

// tickSource publishes a fresh frame with an advancing Seq each time `fresh`
// is armed; otherwise it re-presents the last frame as stale.
// TRLC-LINKS: REQ-DSO-020
type tickSource struct {
	seq   atomic.Uint64
	fresh atomic.Bool
	f     sample.Frame
}

// TRLC-LINKS: REQ-DSO-020
func (s *tickSource) Consume() (*sample.Frame, bool) {
	if !s.fresh.Swap(false) {
		return &s.f, false
	}
	s.f.Seq = s.seq.Add(1)
	s.f.Traces = []sample.Trace{
		{Valid: 4, Codes8: []uint8{1, 2, 3, 4}},
		{Valid: 4, Codes8: []uint8{4, 3, 2, 1}},
	}
	return &s.f, true
}

// A parked waiter wakes on the next publish. In a synctest bubble the
// ticker's time is the bubble's and Wait returns once the waiter is parked.
// TRLC-LINKS: REQ-DSO-020
func TestWaitNextWakesOnPublish(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := &tickSource{}
		fo := NewFrames()
		stop := make(chan struct{})
		defer close(stop)
		go fo.Run(src, stop)

		src.fresh.Store(true)
		if seq := fo.WaitNext(0, time.Second); seq != 1 {
			t.Fatalf("WaitNext(0) = %d, want 1", seq)
		}
		done := make(chan uint64, 1)
		go func() { done <- fo.WaitNext(1, time.Second) }()
		synctest.Wait() // the waiter is parked
		select {
		case <-done:
			t.Fatal("WaitNext returned with nothing new")
		default:
		}
		src.fresh.Store(true)
		if seq := <-done; seq != 2 {
			t.Fatalf("parked WaitNext = %d, want 2", seq)
		}
	})
}

// With nothing new, WaitNext returns the current Seq after its timeout.
// TRLC-LINKS: REQ-DSO-020
func TestWaitNextTimesOutIdle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := &tickSource{}
		fo := NewFrames()
		stop := make(chan struct{})
		defer close(stop)
		go fo.Run(src, stop)

		src.fresh.Store(true)
		if seq := fo.WaitNext(0, time.Second); seq != 1 {
			t.Fatalf("setup publish: seq = %d", seq)
		}
		t0 := time.Now()
		seq := fo.WaitNext(1, 120*time.Millisecond) // nothing new coming
		if el := time.Since(t0); el != 120*time.Millisecond {
			t.Fatalf("timeout took %v, want 120ms", el)
		}
		if seq != 1 {
			t.Fatalf("idle WaitNext = %d, want unchanged 1", seq)
		}
	})
}

// TRLC-LINKS: REQ-DSO-020
func TestWaitNextConcurrentWithReaders(t *testing.T) {
	src := &tickSource{}
	fo := NewFrames()
	stop := make(chan struct{})
	defer close(stop)
	go fo.Run(src, stop)

	// Hammer WithFrame while frames publish and waiters park (race detector food).
	done := make(chan struct{})
	go func() {
		for range 50 {
			fo.WithFrame(func(_ *sample.Frame) {})
			time.Sleep(time.Millisecond)
		}
		close(done)
	}()
	last := uint64(0)
	for i := range 3 {
		src.fresh.Store(true)
		got := fo.WaitNext(last, time.Second)
		if got == last {
			t.Fatalf("iteration %d: no advance from %d", i, last)
		}
		last = got
	}
	<-done
}

// The snapshot is a copy: the producer reusing its frame does not reach it,
// and a reader sees nil before the first publish.
// TRLC-LINKS: REQ-DSO-020
func TestSnapshotIsACopy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := &tickSource{}
		fo := NewFrames()
		stop := make(chan struct{})
		defer close(stop)
		fo.WithFrame(func(f *sample.Frame) {
			if f != nil {
				t.Error("a frame before any publish")
			}
		})
		go fo.Run(src, stop)
		src.fresh.Store(true)
		fo.WaitNext(0, time.Second)
		src.f.Traces[0].Codes8[0] = 99
		fo.WithFrame(func(f *sample.Frame) {
			if f.Seq != 1 || f.Traces[0].Codes8[0] != 1 {
				t.Errorf("snapshot seq %d code %d", f.Seq, f.Traces[0].Codes8[0])
			}
		})
	})
}

// The fan-out runs over another frame type with the scope's copy function.
// TRLC-LINKS: REQ-DSO-020
func TestOtherFrameType(t *testing.T) {
	type frame struct {
		Seq   uint64
		Codes []byte
	}
	copies := 0
	fo := New(func(dst, src *frame) {
		copies++
		dst.Seq = src.Seq
		dst.Codes = append(dst.Codes[:0], src.Codes...)
	}, func(f *frame) uint64 { return f.Seq })
	f := &frame{Seq: 3, Codes: []byte{7}}
	fo.copyFn(&fo.latest, f) // as one Run tick does
	fo.has = true
	if seq := fo.WaitNext(2, time.Second); seq != 3 || copies != 1 {
		t.Fatalf("seq %d copies %d", seq, copies)
	}
}

// notifySource is a tickSource that says when it published.
type notifySource struct {
	tickSource
	news chan struct{}
}

// TRLC-LINKS: REQ-DSO-020
func (s *notifySource) Published() <-chan struct{} { return s.news }

// TRLC-LINKS: REQ-DSO-020
func (s *notifySource) publish() {
	s.fresh.Store(true)
	select {
	case s.news <- struct{}{}:
	default:
	}
}

// A Notifier's frame wakes its waiter as it is published; a polled source's
// at the next tick. The bubble's clock moves only while every goroutine
// waits, so a wait of no time is exactly 0.
// TRLC-LINKS: REQ-DSO-020
func TestPublishToWake(t *testing.T) {
	after := func(t *testing.T, src Source[sample.Frame], publish func()) (took time.Duration) {
		t.Helper()
		synctest.Test(t, func(t *testing.T) {
			if n, ok := src.(*notifySource); ok {
				n.news = make(chan struct{}, 1)
			}
			fo := NewFrames()
			stop := make(chan struct{})
			defer close(stop)
			go fo.Run(src, stop)
			time.Sleep(23 * time.Millisecond) // between two ticks
			at := time.Now()
			publish()
			if fo.WaitNext(0, time.Second) != 1 {
				t.Fatal("no frame")
			}
			took = time.Since(at)
		})
		return took
	}
	n := &notifySource{}
	if d := after(t, n, n.publish); d != 0 {
		t.Errorf("notified: woke %v after the publish, want at once", d)
	}
	p := &tickSource{}
	if d := after(t, p, func() { p.fresh.Store(true) }); d != 7*time.Millisecond {
		t.Errorf("polled: woke %v after the publish, want 7ms", d)
	}
}

// A source faster than the snapshots is taken at most every 10 ms, its
// newest frame at the end of the rest, none lost.
// TRLC-LINKS: REQ-DSO-020
func TestNotifiedSnapshotsRest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := &notifySource{news: make(chan struct{}, 1)}
		fo := NewFrames()
		stop := make(chan struct{})
		defer close(stop)
		src.publish() // before Run: its notice waits
		go fo.Run(src, stop)
		if seq := fo.WaitNext(0, time.Second); seq != 1 {
			t.Fatalf("the frame before Run: seq %d", seq)
		}
		start := time.Now()
		for range 5 { // in the rest: one snapshot
			time.Sleep(time.Millisecond)
			src.publish()
		}
		if seq := fo.WaitNext(1, time.Second); seq != 2 || time.Since(start) != 10*time.Millisecond {
			t.Fatalf("seq %d after %v, want 2 after 10ms", seq, time.Since(start))
		}
		src.publish()
		if fo.WaitNext(2, time.Second) != 3 || time.Since(start) != 20*time.Millisecond {
			t.Fatalf("the last frame came after %v, want 20ms", time.Since(start))
		}
	})
}

// A held snapshot stays as it was while others are published beside it, and
// costs one more copy at most however many those are.
// TRLC-LINKS: REQ-DSO-020
func TestAHeldSnapshotStays(t *testing.T) {
	const n = 1 << 16
	fo := NewFrames()
	frame := func(seq uint64) *sample.Frame {
		f := &sample.Frame{Seq: seq, Traces: []sample.Trace{{Codes8: make([]uint8, n), Valid: n}}}
		for i := range f.Traces[0].Codes8 {
			f.Traces[0].Codes8[i] = uint8(seq)
		}
		return f
	}
	if f, _ := fo.Hold(func(*sample.Frame) bool { return true }); f != nil {
		t.Fatal("a snapshot before the first")
	}
	fo.publish(frame(1))
	if f, _ := fo.Hold(func(*sample.Frame) bool { return false }); f != nil {
		t.Fatal("a snapshot nobody wants")
	}
	held, release := fo.Hold(func(f *sample.Frame) bool { return f.Seq == 1 })
	arrays := map[*uint8]bool{}
	for seq := uint64(2); seq < 12; seq++ {
		fo.publish(frame(seq))
		fo.WithFrame(func(f *sample.Frame) {
			if f.Seq != seq || f.Codes8(0)[n-1] != uint8(seq) {
				t.Errorf("snapshot %d after %d", f.Seq, seq)
			}
			arrays[&f.Codes8(0)[0]] = true
		})
	}
	if held.Seq != 1 || held.Len() != n || held.Codes8(0)[0] != 1 || held.Codes8(0)[n-1] != 1 {
		t.Errorf("the held snapshot became %d", held.Seq)
	}
	release()
	if len(arrays) != 2 {
		t.Errorf("%d arrays took the snapshots beside the held one, not the fan-out's 2", len(arrays))
	}
}

// A stopped record is shared with the engine, however often it is shown
// again; the live frame after it is a copy and leaves the record's storage
// alone.
// TRLC-LINKS: REQ-DSO-020, REQ-DSO-008
func TestAStoppedRecordIsShared(t *testing.T) {
	fo := NewFrames()
	live := &sample.Frame{Seq: 1, Traces: []sample.Trace{{Codes8: []uint8{7, 7}, Valid: 2}}}
	held := &sample.Frame{Seq: 2, Lasting: true, Traces: []sample.Trace{{Codes8: []uint8{1, 2, 3, 4}, Valid: 4}}}
	fo.publish(live)
	for seq := uint64(2); seq < 6; seq++ {
		again := *held
		again.Seq = seq
		fo.publish(&again)
		fo.WithFrame(func(f *sample.Frame) {
			if f.Seq != seq || &f.Codes8(0)[0] != &held.Codes8(0)[0] {
				t.Errorf("show %d of the record is a copy", seq)
			}
		})
	}
	for seq := uint64(6); seq < 9; seq++ {
		live.Seq = seq
		fo.publish(live)
		fo.WithFrame(func(f *sample.Frame) {
			if f.Seq != seq || f.Lasting || f.Codes8(0)[0] != 7 || &f.Codes8(0)[0] == &live.Codes8(0)[0] {
				t.Errorf("live frame %d: %+v", seq, f)
			}
		})
	}
	if c := held.Codes8(0); c[0] != 1 || c[3] != 4 {
		t.Errorf("the record became %v", c)
	}
}

// A reader that waits for a frame of its own gets that one, though others
// follow it before the reader runs; who wants none that comes is told so, and
// is not asked again.
// TRLC-LINKS: REQ-DSO-020
func TestAWaitedForSnapshotIsHeldAsItComes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fo := NewFrames()
		frame := func(seq uint64, between bool) *sample.Frame {
			return &sample.Frame{Seq: seq, Between: between, Traces: []sample.Trace{{Codes8: []uint8{uint8(seq)}, Valid: 1}}}
		}
		own := func(f *sample.Frame) bool { return !f.Between }
		type answer struct {
			f       *sample.Frame
			release func()
		}
		got := make(chan answer, 1)
		fo.publish(frame(1, true))
		go func() {
			f, release := fo.HoldNext(own, time.Second)
			got <- answer{f, release}
		}()
		synctest.Wait()
		fo.publish(frame(2, true))
		fo.publish(frame(3, false))
		for seq := uint64(4); seq < 9; seq++ {
			fo.publish(frame(seq, true))
		}
		a := <-got
		if a.f == nil || a.f.Seq != 3 || a.f.Codes8(0)[0] != 3 {
			t.Fatalf("held %+v, want frame 3", a.f)
		}
		a.release()

		t0 := time.Now()
		if f, _ := fo.HoldNext(own, time.Second); f != nil || time.Since(t0) != time.Second {
			t.Errorf("frame %v after %v, want none after 1 s", f, time.Since(t0))
		}
		fo.publish(frame(9, false))
		if len(fo.asked) != 0 || fo.holds.Load() != 0 {
			t.Errorf("%d readers still ask and %d hold", len(fo.asked), fo.holds.Load())
		}
		f, release := fo.HoldNext(own, 0)
		if f == nil || f.Seq != 9 {
			t.Fatalf("the latest is %v, want frame 9 at once", f)
		}
		release()
	})
}

// A fault in what a reader waits for costs that reader its frame, and nobody else:
// the snapshots go on.
// TRLC-LINKS: REQ-DSO-020, REQ-DSO-1101
func TestAFaultInAReadersWishLetsTheSnapshotsGoOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fo := NewFrames()
		faulty := func(*sample.Frame) bool { panic("a fault in the wish") }
		kept := func(fn func()) {
			defer func() { _ = recover() }()
			fn()
		}
		go func() { _, _ = fo.HoldNext(faulty, time.Second) }()
		synctest.Wait()
		kept(func() { fo.publish(&sample.Frame{Seq: 1}) })
		kept(func() { _, _ = fo.HoldNext(faulty, time.Second) })
		if !fo.mu.TryLock() {
			t.Fatal("the fan-out is locked for good")
		}
		fo.mu.Unlock()
		fo.publish(&sample.Frame{Seq: 2})
		if seq := fo.WaitNext(1, time.Second); seq != 2 {
			t.Errorf("snapshot %d after the fault, want 2", seq)
		}
		time.Sleep(2 * time.Second)
	})
}
