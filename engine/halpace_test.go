package engine

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// sharedCore is the fake on a core it shares with the display.
type sharedCore struct{ *halfake.Board }

func (b sharedCore) Profile() hal.Profile {
	p := b.Board.Profile()
	p.Budget.QuietAcquire = true
	return p
}

// On a board that shares its core with the display the owner paces its
// captures by the display's share and reads no record while a consumer
// holds the quiet lock.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-001
func TestHALSharedCorePaceAndQuiet(t *testing.T) {
	var mu sync.Mutex
	n := 0
	inst := instrument.New(loopState(hal.Auto), nil)
	l, c := NewHALLoop(HALConfig{
		Board: sharedCore{halfake.New(halfake.Config{})}, Instrument: inst, IdleWait: time.Millisecond, WaitSlice: time.Millisecond,
		Publish: func(*sample.Frame) { mu.Lock(); n++; mu.Unlock() },
	})
	c.SetDisplayPace(5 * time.Millisecond)
	if _, d := c.Pacing(); d != 5*time.Millisecond {
		t.Fatalf("display share %v", d)
	}
	c.SetDisplayPace(0)
	c.QuietRLock()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	held := n
	mu.Unlock()
	c.QuietRUnlock()
	if held != 0 {
		t.Fatalf("%d frames read under the quiet lock", held)
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		mu.Lock()
		got := n
		mu.Unlock()
		if got > 0 {
			return
		}
	}
	t.Fatal("no frame after the quiet lock was let go")
}

// The display's share ends when the display takes the newest frame, and after
// its full time when it does not: what a picture costs less than that goes into
// more captures.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-008
func TestTheDisplayEndsItsHold(t *testing.T) {
	const pace, frames = 40 * time.Millisecond, 10
	run := func(take bool) time.Duration {
		var c *HALCycle
		var l *Loop
		at := make(chan time.Time, 1000)
		l, c = NewHALLoop(HALConfig{
			Board: sharedCore{halfake.New(halfake.Config{})}, Instrument: instrument.New(loopState(hal.Auto), nil), IdleWait: time.Millisecond, WaitSlice: time.Millisecond,
			Publish: func(f *sample.Frame) {
				if take {
					c.DisplayTook(f.Seq)
				}
				at <- time.Now()
			},
		})
		c.SetDisplayPace(pace)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { l.Run(ctx); close(done) }()
		defer func() { cancel(); <-done }()
		first := <-at
		for range frames - 1 {
			<-at
		}
		return (<-at).Sub(first)
	}
	if d := run(false); d < (frames-1)*pace {
		t.Errorf("%d captures no display took came in %v: under %v each", frames, d, pace)
	}
	if d := run(true); d > frames*pace/2 {
		t.Errorf("%d captures the display took at once came in %v: held for the full %v each", frames, d, pace)
	}
}

// A frame taken before the wait ends it at once; an older frame's notice does
// not.
// TRLC-LINKS: REQ-DSO-168
func TestAwaitDisplay(t *testing.T) {
	c := &HALCycle{took: make(chan struct{}, 1), seq: 7}
	c.DisplayTook(6)
	if c.AwaitDisplay(5 * time.Millisecond) {
		t.Fatal("the frame before ended the wait")
	}
	go c.DisplayTook(7)
	if !c.AwaitDisplay(10 * time.Second) {
		t.Fatal("the newest frame did not end the wait")
	}
	if !c.AwaitDisplay(0) {
		t.Fatal("a frame taken already is waited for")
	}
}

// The quiet gate keeps the owner out while a consumer works, but no longer than
// its most; a consumer that comes while the owner reads waits, and is in before
// the owner can take the gate again.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-001
func TestQuietGate(t *testing.T) {
	var g quietGate
	g.enter()
	g.take(time.Millisecond) // a consumer that never leaves
	in := make(chan struct{})
	go func() { g.enter(); close(in) }()
	for {
		g.mu.Lock()
		n := g.waiting
		g.mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	select {
	case <-in:
		t.Fatal("a consumer came in while the owner reads")
	default:
	}
	g.end()
	if g.inside != 2 {
		t.Fatalf("%d consumers inside, want the first and the one that waited", g.inside)
	}
	<-in
	took := make(chan struct{})
	go func() { g.take(time.Hour); close(took) }()
	for {
		g.mu.Lock()
		owner := g.owner
		g.mu.Unlock()
		if owner {
			break
		}
		time.Sleep(time.Millisecond)
	}
	g.leave()
	select {
	case <-took:
		t.Fatal("the owner took the gate with a consumer inside")
	default:
	}
	g.leave()
	<-took
	g.end()
}
