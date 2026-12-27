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
