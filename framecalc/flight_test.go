package framecalc

import (
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/sample"
)

// busyFrame is a frame of n samples of a line that changes level every other
// sample: about the most work a decoder can be given.
func busyFrame(n int, id uint64) *sample.Frame {
	codes := make([]uint8, n)
	for i := range codes {
		codes[i] = uint8(40 + 170*(i/2&1))
	}
	return &sample.Frame{Traces: []sample.Trace{{Codes8: codes, Valid: n}}, SampleS: 1e-6, ContentID: id, TriggerAt: -1}
}

// A reader of a decode at hand does not wait for the long decode another
// reader asked for: the LCD's bus strip keeps its pace beside a web page that
// decodes with other settings. The long one stands still here, for want of a place,
// until the reader has its answer.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestACachedDecodeDoesNotWait(t *testing.T) {
	small, uart := busyFrame(1000, 1<<40), DecodeParams{Proto: ProtoUART, Baud: 9600}
	Decode(small, uart)
	for range cap(decodeRoom) {
		decodeRoom <- struct{}{}
	}
	leave := sync.OnceFunc(func() {
		for range cap(decodeRoom) {
			<-decodeRoom
		}
	})
	defer leave()
	long, cached := make(chan struct{}), make(chan struct{})
	fresh := busyFrame(1000, uint64(time.Now().UnixNano())) // no run before has decoded it
	go func() { defer close(long); Decode(fresh, uart) }()
	underWay := func() bool {
		if !decodeCache.TryLock() {
			return false
		}
		defer decodeCache.Unlock()
		return len(decodeCache.fly) > 0
	}
	for end := time.Now().Add(time.Minute); !underWay(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the long decode holds the cache's lock, or never began")
		}
	}
	go func() { defer close(cached); Decode(small, uart) }()
	select {
	case <-cached:
	case <-long:
		t.Error("the long decode did not stand still: it proves nothing")
	case <-time.After(time.Minute):
		t.Error("a cached decode waits for the long one")
	}
	leave()
	<-long
	<-cached
}

// Readers of one frame share one decode and one spectrum, and a reader whose
// frame's decode panics leaves the others theirs.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-070, REQ-DSO-214
func TestReadersShareTheWork(t *testing.T) {
	var mu sync.Mutex
	var fly flights[int, int]
	kept, runs := 0, 0
	enter, entered := make(chan struct{}), make(chan struct{}, 1)
	work := func() int { runs++; entered <- struct{}{}; <-enter; return 7 }
	got := make(chan int, 2)
	mu.Lock()
	go func() { got <- fly.do(&mu, 1, work, func(v int) { kept = v }) }()
	<-entered
	mu.Lock()
	go func() { got <- fly.do(&mu, 1, work, func(v int) { kept = v }) }()
	mu.Lock()   // the second reader waits, without the lock
	mu.Unlock() //nolint:staticcheck // the lock itself is what is waited for
	close(enter)
	if a, b := <-got, <-got; a != 7 || b != 7 || runs != 1 {
		t.Fatalf("%d and %d after %d runs, want 7 twice of one", a, b, runs)
	}
	mu.Lock()
	if kept != 7 || len(fly) != 0 {
		t.Errorf("kept %d, %d still under way", kept, len(fly))
	}
	func() {
		defer func() { _ = recover() }()
		fly.do(&mu, 2, func() int { panic("a decoder's") }, func(int) { t.Error("kept what panicked") })
	}()
	mu.Lock()
	if v := fly.do(&mu, 2, func() int { return 9 }, func(int) {}); v != 9 {
		t.Errorf("after a panic: %d", v)
	}
}

// Two scopes of one test process, each in a synctest bubble of its own, may ask
// for the same record's result at once: the second waits for the first. (It died
// of "receive on synctest channel from outside bubble", and the package with it.)
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestTwoBubblesShareAResult(t *testing.T) {
	var mu sync.Mutex
	var fly flights[int, int]
	working, second := make(chan struct{}), make(chan struct{})
	t.Run("both", func(t *testing.T) {
		t.Run("first", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(*testing.T) {
				mu.Lock()
				fly.do(&mu, 1, func() int { close(working); <-second; time.Sleep(time.Second); return 7 }, func(int) {})
			})
		})
		t.Run("second", func(t *testing.T) {
			t.Parallel()
			<-working
			synctest.Test(t, func(t *testing.T) {
				mu.Lock()
				close(second)
				if v := fly.do(&mu, 1, func() int { return 8 }, func(int) {}); v != 7 {
					t.Errorf("got %d, want the first scope's 7", v)
				}
			})
		})
	})
}
