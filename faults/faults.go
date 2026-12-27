// ENGMODEL-OWNER-UNIT: FU-DSO-FAULTS

// Package faults keeps a fault in one goroutine from ending a scope's program:
// every goroutine of the program is started here. A panic is logged with its
// calls, counted, and shown on the scope where it has a screen; what else the
// scope does goes on, and a loop begins again. The acquisition's owner loop
// contains its own (engine.Loop). Test scan keeps a bare go statement out.
package faults

import (
	"fmt"
	"os"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
)

// Keeper starts goroutines whose faults it keeps. Its zero value logs to the
// standard error.
type Keeper struct {
	Logf  func(format string, args ...any)
	Shown func() // shows on the scope that something of it failed; nil: it has nowhere to
}

// again is the pause before a loop that failed begins again.
const again = 250 * time.Millisecond

// Go runs fn, called name in the log, on its own goroutine.
// TRLC-LINKS: REQ-DSO-1101
func (k Keeper) Go(name string, fn func()) {
	go k.keep(name, fn)
}

// GoIn is Go for a goroutine wg waits for.
// TRLC-LINKS: REQ-DSO-1101
func (k Keeper) GoIn(wg *sync.WaitGroup, name string, fn func()) {
	wg.Go(func() { k.keep(name, fn) })
}

// Loop runs fn, which returns once stop is closed, on a goroutine wg waits for,
// and again after a fault.
// TRLC-LINKS: REQ-DSO-1101
func (k Keeper) Loop(wg *sync.WaitGroup, name string, stop <-chan struct{}, fn func()) {
	k.GoIn(wg, name, func() { k.Again(name, stop, fn) })
}

// Again runs fn until it returns: after a fault once more, unless stop is closed.
// TRLC-LINKS: REQ-DSO-1101
func (k Keeper) Again(name string, stop <-chan struct{}, fn func()) {
	for k.keep(name, fn) {
		select {
		case <-stop:
			return
		case <-time.After(again):
		}
	}
}

// After runs fn once d has passed.
// TRLC-LINKS: REQ-DSO-1101
func (k Keeper) After(d time.Duration, name string, fn func()) *time.Timer {
	return time.AfterFunc(d, func() { k.keep(name, fn) })
}

// keep runs fn and reports whether it failed.
// TRLC-LINKS: REQ-DSO-1101
func (k Keeper) keep(name string, fn func()) (failed bool) {
	defer func() {
		if r := recover(); r != nil {
			failed = true
			k.Note(name, r)
		}
	}()
	fn()
	return false
}

// Note logs, counts and shows fault r of name. Call it in the deferred function
// that recovered r, for a goroutine with more to put right after it.
// TRLC-LINKS: REQ-DSO-1101
func (k Keeper) Note(name string, r any) {
	logf := k.Logf
	if logf == nil {
		logf = func(format string, args ...any) { _, _ = fmt.Fprintf(os.Stderr, format+"\n", args...) }
	}
	if same := count(fmt.Sprintf("%s: %v", name, r)); same <= 3 {
		logf("PANIC in %s, the scope goes on: %v\n%s", name, r, debug.Stack())
	} else if same&(same-1) == 0 { // one that comes again and again does not fill the log
		logf("PANIC in %s, %d times now: %v", name, same, r)
	}
	if k.Shown != nil {
		defer func() {
			if r := recover(); r != nil {
				count(fmt.Sprintf("showing a fault: %v", r))
			}
		}()
		k.Shown()
	}
}

// noted are the program's faults, for its status document.
var noted struct {
	mu   sync.Mutex
	n    uint64
	last string
	same int // how often the last one came, one after the other
}

// count counts fault what, and returns how often it came now without another.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-164
func count(what string) int {
	heard.Add(1)
	noted.mu.Lock()
	defer noted.mu.Unlock()
	if noted.n == 0 || what != noted.last {
		noted.last, noted.same = what, 0
	}
	noted.n++
	noted.same++
	return noted.same
}

// Count counts a fault that is kept elsewhere: the owner loop's own.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-164
func Count(name string, r any) { count(fmt.Sprintf("%s: %v", name, r)) }

// heard is how many faults there were, those in a page's request too.
var heard atomic.Uint64

// Request hears of a fault in a page's request, which its server keeps and counts.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-294
func Request() { heard.Add(1) }

// Heard is how many faults there were, in the program's goroutines and in the
// requests: whoever finds it changed knows that something was cut short.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-294
func Heard() uint64 { return heard.Load() }

// Seen is how many faults the program has kept, and what the last one was.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-164
func Seen() (n uint64, last string) {
	noted.mu.Lock()
	defer noted.mu.Unlock()
	return noted.n, noted.last
}
