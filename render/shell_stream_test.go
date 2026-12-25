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
}

// A scope whose captures do not come does not say that it runs, triggered or
// not; stopped, it captures nothing.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-304
func TestShellSaysNoCaptures(t *testing.T) {
	for _, hud := range []HUD{{Running: true, Trigd: true}, {Running: true, Norm: true}, {Running: true, Single: true}, {Running: true}} {
		hud.CaptureFault = true
		if got, _, _ := shellState(hud); got != "No captures" {
			t.Errorf("%+v: %q", hud, got)
		}
	}
	if got, _, _ := shellState(HUD{}); got != "Stopped" {
		t.Errorf("stopped: %q", got)
	}
}
