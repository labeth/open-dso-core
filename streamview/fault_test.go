// ENGMODEL-OWNER-UNIT: FU-DSO-STREAMVIEW

package streamview

import (
	"context"
	"testing"

	"github.com/labeth/open-dso-core/decodedlines"
	"github.com/labeth/open-dso-core/engine"
)

// faultySource fails in the stream's reads.
type faultySource struct{ *fakeSource }

// TRLC-LINKS: REQ-DSO-018
func (faultySource) ReadDecodedBatchInto(context.Context, ID, []decodedlines.Event) (int, error) {
	panic("a fault in the reader")
}

// A fault in a decoded stream ends that stream, which says so and lets go of the
// board; the program goes on, and another stream can start.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-1101
func TestAFaultEndsTheStreamAlone(t *testing.T) {
	src := &fakeSource{}
	c := New(faultySource{src}, t.Logf)
	for range 2 {
		if err := c.Start(engine.SerialParams{}, engine.StreamManual, 0, "UART"); err != nil {
			t.Fatal(err)
		}
		c.Stop() // waits for its end
		if v := c.Snapshot(); v.State != Failed || v.Err != errFault.Error() {
			t.Errorf("state %v, %q", v.State, v.Err)
		}
	}
	src.mu.Lock()
	defer src.mu.Unlock()
	if !src.ended {
		t.Error("the board still streams")
	}
}

// faultyStart fails as a stream begins, once.
type faultyStart struct {
	*fakeSource
	failed *bool
}

// TRLC-LINKS: REQ-DSO-018
func (s faultyStart) BeginDecodedStream(ctx context.Context, p engine.SerialParams, trig engine.StreamTrigger, v int) (ID, error) {
	if !*s.failed {
		*s.failed = true
		panic("a fault in the start")
	}
	return s.fakeSource.BeginDecodedStream(ctx, p, trig, v)
}

// A fault as a stream starts fails that start: the next one is not refused as if it
// still went on.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-1101
func TestAFaultInAStartIsNotStillStarting(t *testing.T) {
	c := New(faultyStart{&fakeSource{}, new(bool)}, t.Logf)
	start := func() error { return c.Start(engine.SerialParams{}, engine.StreamManual, 0, "UART") }
	func() {
		defer func() { _ = recover() }()
		_ = start()
	}()
	if v := c.Snapshot(); v.State != Failed || v.Err != errFault.Error() {
		t.Errorf("state %v, %q", v.State, v.Err)
	}
	if err := start(); err != nil {
		t.Error(err)
	}
	c.Stop()
}
