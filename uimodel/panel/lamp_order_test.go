// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"slices"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
)

// slowLamps is a lamp latch whose first write is held up.
type slowLamps struct {
	entered, release chan struct{}
	writes           int
	lit              []string
}

func (l *slowLamps) Events() <-chan hal.InputEvent { return nil }

func (l *slowLamps) SetLamps(on []string) error {
	l.writes++
	if l.writes == 1 {
		close(l.entered)
		<-l.release
	}
	l.lit = on
	return nil
}

// Two goroutines light the lamps (a key and a sweep's end): the later state
// is the one latched, whichever write was held up.
// TRLC-LINKS: REQ-DSO-135
func TestLampsLatchInOrder(t *testing.T) {
	c, eng, _ := newC(t)
	in := &slowLamps{entered: make(chan struct{}), release: make(chan struct{})}
	c.mu.Lock()
	c.input, c.ledSet = in, false
	c.mu.Unlock()
	eng.SetRunning(true)
	first, second := make(chan struct{}), make(chan struct{})
	go func() { c.pushLEDs(); close(first) }()
	<-in.entered
	eng.SetRunning(false)
	go func() { c.pushLEDs(); close(second) }()
	select {
	case <-second: // it overtook the first write
	case <-time.After(100 * time.Millisecond):
	}
	close(in.release)
	<-first
	<-second
	c.pushLEDs() // the 40 ms tick
	if !slices.Contains(in.lit, "stop") || slices.Contains(in.lit, "run") {
		t.Fatalf("stopped, lamps %v", in.lit)
	}
}
