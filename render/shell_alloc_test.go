// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"testing"

	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
)

// Drawing a frame leaves next to no garbage: the instrument's processor is
// fully used and its memory small, and a collector at work makes the knobs
// miss detents. The numbers are what the frame's few lasting caches take;
// a text buffer that moved to the heap shows here at once.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211
func TestAFrameLeavesNoGarbage(t *testing.T) {
	most := map[string]float64{"shell_ws_scope": 3, "shell_ws_bus_packets": 8, "shell_ws_spectrum": 5, "shell_ws_measure": 1, "shell_ws_compare": 3, "focus": 3}
	for _, s := range rendertest.ShellScenes() {
		limit, ok := most[s.Name]
		if !ok {
			continue
		}
		sf := render.NewImage565(&render.Metrics800x480)
		render.Render(sf, s.Frame, s.HUD, true)
		if n := testing.AllocsPerRun(20, func() { render.Render(sf, s.Frame, s.HUD, true) }); n > limit {
			t.Errorf("%s: %v allocations a frame, at most %v", s.Name, n, limit)
		}
	}
}
