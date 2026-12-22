// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"testing"

	"github.com/labeth/open-dso-core/design"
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
		for _, look := range []design.Look{{}, design.DefaultLook(800)} {
			s.HUD.UI.Layout.Skin, s.HUD.UI.Layout.Typeface = look.Skin, look.Typeface
			sf := render.NewImage565(&render.Metrics800x480)
			render.Render(sf, s.Frame, s.HUD, true)
			if n := testing.AllocsPerRun(20, func() { render.Render(sf, s.Frame, s.HUD, true) }); n > limit {
				t.Errorf("%s in %s: %v allocations a frame, at most %v", s.Name, design.Skins[look.Skin].Name, n, limit)
			}
		}
	}
}

// Another skin or typeface makes no more garbage than Leaf in Night and Standard.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322, REQ-DSO-324
func TestEveryLookLeavesNoGarbage(t *testing.T) {
	count := func(s rendertest.Scene, skin, face int) float64 {
		s.HUD.UI.Layout.Skin, s.HUD.UI.Layout.Typeface = skin, face
		sf := render.NewImage565(&render.Metrics800x480)
		render.Render(sf, s.Frame, s.HUD, true)
		return testing.AllocsPerRun(20, func() { render.Render(sf, s.Frame, s.HUD, true) })
	}
	for _, s := range rendertest.ShellScenes() {
		most := count(s, 0, 0)
		for skin := range design.Skins {
			if design.Skins[skin].CVD { // other values of the same colours
				continue
			}
			face := skin % len(design.Typefaces)
			if n := count(s, skin, face); n > most {
				t.Errorf("%s in %s, %s: %v allocations a frame, Leaf %v", s.Name, design.Skins[skin].Name, design.Typefaces[face].Name, n, most)
			}
		}
		for face := range design.Typefaces {
			if n := count(s, 0, face); n > most {
				t.Errorf("%s in %s: %v allocations a frame, Standard %v", s.Name, design.Typefaces[face].Name, n, most)
			}
		}
		t.Logf("%-28s leaf %v, copper-night %v, condensed %v", s.Name, most, count(s, design.SkinIndex("copper-night"), 0), count(s, 0, design.TypefaceIndex("condensed")))
	}
}
