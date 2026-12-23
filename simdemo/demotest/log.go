package demotest

import (
	"sync"
	"testing"
)

// Logf is t.Logf for a demo that t starts: the demo ends with t's context, so
// its last lines can come when the last test is over, where t.Logf panics
// and fails the package. They are dropped.
// TRLC-LINKS: REQ-DSO-295
func Logf(t *testing.T) func(string, ...any) {
	t.Helper()
	var mu sync.Mutex
	over := false
	t.Cleanup(func() { mu.Lock(); defer mu.Unlock(); over = true })
	return func(format string, a ...any) {
		mu.Lock()
		defer mu.Unlock()
		if !over {
			t.Logf(format, a...)
		}
	}
}
