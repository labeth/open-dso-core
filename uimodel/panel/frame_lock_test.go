// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"math/rand"
	"runtime"
	"testing"
	"testing/synctest"

	"github.com/labeth/open-dso-core/sample"
)

// A bus search and a decode of the screen run on a copy of the frame: the
// frame source's callback (the fan-out's read lock on the scope) is held
// only for the copy. Run on the snapshot itself, a search on a busy line
// held the lock for over a minute on the scope, and the LCD and the web
// page's status waited behind the next snapshot all that time.
// TRLC-LINKS: REQ-DSO-020, REQ-DSO-214
func TestBusSearchHoldsTheFrameOnlyToCopyIt(t *testing.T) {
	synctest.Test(t, testBusSearchHoldsTheFrameOnlyToCopyIt)
}

// testBusSearchHoldsTheFrameOnlyToCopyIt is TestBusSearchHoldsTheFrameOnlyToCopyIt in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-020, REQ-DSO-214
func testBusSearchHoldsTheFrameOnlyToCopyIt(t *testing.T) {
	c, _, _ := newC(t)
	// a busy line: a UART's characters over noise-like level changes
	rng := rand.New(rand.NewSource(1))
	f := uartFrame([]string{"Hi!\r\n", "OK\r\n"}, 460800, 100e-6, 100e-9, 250000)
	for i := range len(f.Codes8(1)) {
		if rng.Intn(7) == 0 {
			f.Codes8(1)[i] = uint8(rng.Intn(256))
		}
	}
	// Each call lends a fresh snapshot and wipes it once the callback
	// returns, as the next capture overwrites the fan-out's: work done on
	// the snapshot itself rather than a copy finds nothing. What the callback
	// does is judged by what it allocates, not by the clock, which a loaded
	// host stretches: a copy makes the frame's few slices, a decode over
	// twice as many and a search tens of thousands.
	copied := leastAllocs(func(count func(func())) {
		count(func() { new(sample.Frame).CopyFrom(f) })
	})
	var count func(func())
	c.SetFrameSource(func(fn func(*sample.Frame)) {
		var g sample.Frame
		g.CopyFrom(f)
		count(func() { fn(&g) })
		clear(g.Codes8(0))
		clear(g.Codes8(1))
	})
	check := func(name string, run func() bool) {
		t.Helper()
		held := leastAllocs(func(n func(func())) {
			count = n
			if !run() {
				t.Fatalf("%s found nothing on the frame: it read the snapshot after letting it go", name)
			}
		})
		if held > copied+3 {
			t.Errorf("%s: %d allocations while the frame was held, a copy of it makes %d", name, held, copied)
		}
	}
	check("search", func() bool { _, _, ok := c.detectOnScreen(); return ok })
	set(t, c, "bus.protocol", "UART")
	set(t, c, "bus.baud", "460800")
	check("decode", func() bool { _, _, ok := c.decodeOnScreen(); return ok })
}

// leastAllocs is the least number of allocations made in the counted parts of
// a run, over three runs: another goroutine's cannot be in all of them.
// TRLC-LINKS: REQ-DSO-020, REQ-DSO-214
func leastAllocs(run func(count func(func()))) uint64 {
	least := uint64(math.MaxUint64)
	for range 3 {
		var n uint64
		run(func(fn func()) {
			var a, b runtime.MemStats
			runtime.ReadMemStats(&a)
			fn()
			runtime.ReadMemStats(&b)
			n += b.Mallocs - a.Mallocs
		})
		least = min(least, n)
	}
	return least
}
