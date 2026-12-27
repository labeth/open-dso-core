// Package fanout fans the engine's single-consumer frame arena out to
// multiple readers (the display renderer, the web server). The arena's
// Consume contract permits ONE consumer (its read slot is private to it);
// the fan-out is that consumer, and everyone else works on its deep copy
// under an RWMutex.
//
// The fan-out is generic over the frame type only so that a scope whose
// engine still publishes its own frame type can use it; the family's frame
// is sample.Frame (NewFrames).
// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE
package fanout

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/labeth/open-dso-core/sample"
)

// Source is the single-consumer frame producer (the engine).
// TRLC-LINKS: REQ-DSO-020
type Source[F any] interface {
	Consume() (*F, bool)
}

// Notifier is optional on a Source: Published receives after a frame was
// published. One unread notice stands for any number of frames, so the
// publisher never blocks (a channel of capacity 1, sent to without waiting
// once Consume would return the frame). The fan-out is its one reader.
// TRLC-LINKS: REQ-DSO-020
type Notifier interface {
	Published() <-chan struct{}
}

// Fanout holds the newest engine frame for every reader (display, web) and
// wakes those waiting for a fresh one.
// TRLC-LINKS: REQ-DSO-020
type Fanout[F any] struct {
	mu      sync.RWMutex
	latest  F
	back    F // Run's private staging copy, swapped with latest under mu
	has     bool
	wake    chan struct{} // closed+replaced under mu on every fresh snapshot with waiters
	waiters atomic.Int32
	// holds and backHolds count the readers that hold latest's and back's
	// storage (Hold); they are swapped with it.
	holds, backHolds *atomic.Int32
	asked            []*asker[F] // those that wait for a frame of their own (HoldNext)
	copyFn           func(dst, src *F)
	seqFn            func(*F) uint64
	// share gives a reader's copy of the snapshot a claim of its own on
	// storage the snapshot only shares, drop ends a claim; nil: none shared.
	share, drop func(*F)
}

// asker waits for a frame that want takes: publish holds it for it.
type asker[F any] struct {
	want func(*F) bool
	got  chan heldFrame[F] // of one
}

// heldFrame is a snapshot held for a reader (Hold).
type heldFrame[F any] struct {
	f       *F
	release func()
}

// New returns an empty fan-out. copyFrame deep-copies a frame into another
// reusing the destination's buffers; seq returns a frame's publish sequence
// (0: nothing published).
// TRLC-LINKS: REQ-DSO-020
func New[F any](copyFrame func(dst, src *F), seq func(*F) uint64) *Fanout[F] {
	return &Fanout[F]{wake: make(chan struct{}), holds: new(atomic.Int32), backHolds: new(atomic.Int32), copyFn: copyFrame, seqFn: seq}
}

// NewFrames returns an empty fan-out of sample.Frame. A lasting frame (a
// stopped record) and one in a slot are shared with the engine, not copied.
// TRLC-LINKS: REQ-DSO-020
func NewFrames() *Fanout[sample.Frame] {
	fo := New((*sample.Frame).Keep, func(f *sample.Frame) uint64 { return f.Seq })
	fo.share = func(f *sample.Frame) { f.Store = f.Store.Share(sample.HeldByPage) }
	fo.drop = (*sample.Frame).Release
	return fo
}

// letGo ends f's claim on storage it shares.
// TRLC-LINKS: REQ-DSO-020
func (fo *Fanout[F]) letGo(f *F) {
	if fo.drop != nil {
		fo.drop(f)
	}
}

// publish deep-copies f into Run's private back buffer outside the lock and
// swaps it with latest under mu, so readers never stall behind the copy.
// TRLC-LINKS: REQ-DSO-020
func (fo *Fanout[F]) publish(f *F) {
	if fo.backHolds.Load() > 0 { // a reader still has that storage: it is the reader's
		fo.letGo(&fo.back) // the reader's claim is its own
		var fresh F
		fo.back, fo.backHolds = fresh, new(atomic.Int32)
	}
	fo.copyFn(&fo.back, f)
	fo.show()
	fo.letGo(&fo.back) // no reader is in the old snapshot any more: a long record's memory goes back now
}

// show makes the back buffer the latest snapshot and hands it to who waits for
// one. A fault in what a reader asks for (want) lets go of the lock and forgets
// who asked, that one among them: Run begins again.
// TRLC-LINKS: REQ-DSO-020, REQ-DSO-1101
func (fo *Fanout[F]) show() {
	fo.mu.Lock()
	defer fo.mu.Unlock()
	fo.latest, fo.back = fo.back, fo.latest
	fo.holds, fo.backHolds = fo.backHolds, fo.holds
	fo.has = true
	if fo.waiters.Load() > 0 {
		close(fo.wake)                // wake WaitNext parkers; close never blocks,
		fo.wake = make(chan struct{}) // so a stuck waiter can't stall this tick
	}
	asked := fo.asked
	fo.asked = nil
	fo.asked = slices.DeleteFunc(asked, func(a *asker[F]) bool {
		if !a.want(&fo.latest) {
			return false
		}
		a.got <- fo.held()
		return true
	})
}

// snapshotEvery is the least time between two snapshots: a source faster
// than that costs no more copies, and its readers get its newest frame.
const snapshotEvery = 10 * time.Millisecond

// Run snapshots fresh frames, at most one every snapshotEvery, so the live
// preview is not limited by the display cadence. A Notifier's frame is
// snapshotted as it is published; any other source is polled. Blocks; run
// as a goroutine.
// TRLC-LINKS: REQ-DSO-020
func (fo *Fanout[F]) Run(src Source[F], stop <-chan struct{}) {
	n, ok := src.(Notifier)
	if !ok {
		fo.poll(src, stop)
		return
	}
	published := n.Published()
	rest := time.NewTimer(0)
	defer rest.Stop()
	for {
		// The rest first, then the news: a frame published in the rest has
		// left its news in the channel.
		select {
		case <-stop:
			return
		case <-rest.C:
		}
		select {
		case <-stop:
			return
		case <-published:
		}
		rest.Reset(snapshotEvery)
		fo.take(src)
	}
}

// poll looks for a fresh frame every snapshotEvery.
// TRLC-LINKS: REQ-DSO-020
func (fo *Fanout[F]) poll(src Source[F], stop <-chan struct{}) {
	t := time.NewTicker(snapshotEvery)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			fo.take(src)
		}
	}
}

// take snapshots src's frame when it is a fresh one.
// TRLC-LINKS: REQ-DSO-020
func (fo *Fanout[F]) take(src Source[F]) {
	if f, fresh := src.Consume(); f != nil && fresh {
		fo.publish(f)
	}
}

// WaitNext parks until the fan-out snapshots a frame with Seq != last,
// returning the new Seq, or until timeout elapses, returning whatever Seq is
// current (possibly last, possibly 0 if nothing has been published). No lock
// is held while parked, and Run can never block on a parker (it only closes
// the wake channel). The timer is created once, not per wake iteration.
// TRLC-LINKS: REQ-DSO-020
func (fo *Fanout[F]) WaitNext(last uint64, timeout time.Duration) uint64 {
	// A newer frame already there needs no timer or waiter registration.
	fo.mu.RLock()
	if fo.has {
		if seq := fo.seqFn(&fo.latest); seq != 0 && seq != last {
			fo.mu.RUnlock()
			return seq
		}
	}
	return fo.park(last, timeout)
}

// park is WaitNext's wait. It is called with the read lock held, and lets it
// go: the waiter is counted and has its channel under the lock its frame was
// looked at under, so publish either comes before the look or sees the
// waiter and closes that channel.
// TRLC-LINKS: REQ-DSO-020
func (fo *Fanout[F]) park(last uint64, timeout time.Duration) uint64 {
	var seq uint64
	if fo.has {
		seq = fo.seqFn(&fo.latest)
	}
	fo.waiters.Add(1)
	wake := fo.wake
	fo.mu.RUnlock()
	defer fo.waiters.Add(-1)

	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		select {
		case <-wake:
		case <-deadline.C:
			return seq
		}
		fo.mu.RLock()
		if fo.has {
			seq = fo.seqFn(&fo.latest)
		}
		wake = fo.wake
		fo.mu.RUnlock()
		if seq != 0 && seq != last {
			return seq
		}
	}
}

// WithFrame runs fn on the latest snapshot under the read lock; fn must not
// retain the pointer, and must be quick: while it runs the next snapshot
// waits, and every reader after it (the display, the web page's status)
// waits on that. Long work copies the frame and runs outside. fn receives
// nil when nothing has been published yet.
// TRLC-LINKS: REQ-DSO-020
func (fo *Fanout[F]) WithFrame(fn func(*F)) {
	fo.mu.RLock()
	defer fo.mu.RUnlock()
	if !fo.has {
		fn(nil)
		return
	}
	fn(&fo.latest)
}

// Hold is the latest snapshot to read outside the lock, without a copy, when
// want says so of it; nil else, and before the first. Its storage is the
// reader's until release, which is called once: snapshots go on beside it, in
// new storage once both of the fan-out's are taken. So one that is held costs
// at most one more of its size, and one that is not replaced meanwhile (a
// stopped record) costs nothing.
// TRLC-LINKS: REQ-DSO-020
func (fo *Fanout[F]) Hold(want func(*F) bool) (f *F, release func()) {
	fo.mu.RLock()
	defer fo.mu.RUnlock()
	if !fo.has || !want(&fo.latest) {
		return nil, nil
	}
	h := fo.held()
	return h.f, h.release
}

// held is the latest snapshot held for a reader. The lock is held.
// TRLC-LINKS: REQ-DSO-020
func (fo *Fanout[F]) held() heldFrame[F] {
	f, holds := fo.latest, fo.holds
	holds.Add(1)
	if fo.share != nil {
		fo.share(&f)
	}
	return heldFrame[F]{&f, func() {
		fo.letGo(&f)
		holds.Add(-1)
	}}
}

// ask gives a the latest snapshot if a wants it, else a waits for its own.
// TRLC-LINKS: REQ-DSO-020
func (fo *Fanout[F]) ask(a *asker[F]) {
	fo.mu.Lock()
	defer fo.mu.Unlock()
	if fo.has && a.want(&fo.latest) {
		a.got <- fo.held()
		return
	}
	fo.asked = append(fo.asked, a)
}

// HoldNext is Hold of the first snapshot that want takes, the latest or one to
// come within timeout; nil when none does. It is held as it is snapshotted, so
// the one after it cannot take its place before the reader runs again.
// TRLC-LINKS: REQ-DSO-020
func (fo *Fanout[F]) HoldNext(want func(*F) bool, timeout time.Duration) (f *F, release func()) {
	a := &asker[F]{want: want, got: make(chan heldFrame[F], 1)}
	fo.ask(a)
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case h := <-a.got:
		return h.f, h.release
	case <-t.C:
	}
	fo.mu.Lock()
	fo.asked = slices.DeleteFunc(fo.asked, func(b *asker[F]) bool { return a == b })
	fo.mu.Unlock()
	select {
	case h := <-a.got: // it came as the time ended
		return h.f, h.release
	default:
		return nil, nil
	}
}
