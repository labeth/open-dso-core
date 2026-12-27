// ENGMODEL-OWNER-UNIT: FU-DSO-FAULTS

package faults

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// A fault in any goroutine started here leaves the program running: it is in the
// log with its calls, counted, named and shown; a loop runs again until it is
// told to stop, and one that fails each time does not fill the log.
// TRLC-LINKS: REQ-DSO-1101
func TestAFaultIsKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var log []string
		var shown atomic.Int32
		k := Keeper{Logf: func(f string, a ...any) { mu.Lock(); log = append(log, fmt.Sprintf(f, a...)); mu.Unlock() }, Shown: func() {
			if shown.Add(1) == 1 {
				panic("the screen fails too")
			}
		}}
		before, _ := Seen()
		var wg sync.WaitGroup
		k.Go("one", func() { panic("first") })
		k.GoIn(&wg, "two", func() { var x []int; _ = x[len(log)+3] })
		k.After(time.Second, "three", func() { panic("third") })
		wg.Wait()
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if n, last := Seen(); n != before+4 || last != "three: third" { // the screen's as well
			t.Errorf("%d faults, the last %q", n-before, last)
		}
		if text := strings.Join(log, "\n"); !strings.Contains(text, "PANIC in one") || !strings.Contains(text, "faults_test.go") {
			t.Errorf("the log: %s", text)
		}
		log = nil
		stop, runs := make(chan struct{}), 0
		k.Loop(&wg, "a loop", stop, func() { runs++; panic("again") })
		time.Sleep(time.Minute)
		close(stop)
		wg.Wait()
		if runs < 200 || len(log) > 12 {
			t.Errorf("%d runs, %d lines", runs, len(log))
		}
		runs = 0
		k.Loop(&wg, "a loop that ends", nil, func() { runs++ })
		wg.Wait()
		if runs != 1 {
			t.Errorf("ran %d times", runs)
		}
	})
}
