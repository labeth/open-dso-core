// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"testing"

	"github.com/labeth/open-dso-core/streamwire"
)

// A decoded stream runs while the display's captures are stopped for it: the
// head says so, and "Stopped" once the stream is.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-228
func TestHeadSaysAStreamRuns(t *testing.T) {
	for state, want := range map[streamwire.State]string{
		streamwire.Streaming: "Running · stream", streamwire.Starting: "Stream · starting",
		streamwire.Stopped: "Stopped", streamwire.Triggered: "Stopped", streamwire.Failed: "Stopped",
	} {
		if got, _, _ := shellState(HUD{StreamOn: true, Stream: streamwire.View{State: state}}); got != want {
			t.Errorf("stream %v: head %q, want %q", state, got, want)
		}
	}
	if _, state := trigParts(HUD{StreamOn: true, Stream: streamwire.View{State: streamwire.Streaming}}); state != "STREAM" {
		t.Errorf("the panel tile says %q", state)
	}
}
