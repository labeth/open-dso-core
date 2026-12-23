// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// What the panel tells and the frame has to show: the digit Adjust turns is
// marked, more bytes picked are more underlined, and the head's frequency is
// the panel's, of a trigger source with no trace on the screen too.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-214, REQ-DSO-333
func TestThePanelsFiguresAreDrawn(t *testing.T) {
	scene := func(name string) rendertest.Scene {
		for _, s := range rendertest.ShellScenes() {
			if strings.HasSuffix(s.Name, name) {
				return s
			}
		}
		t.Fatalf("no scene %s", name)
		return rendertest.Scene{}
	}
	draw := func(s rendertest.Scene) []byte {
		sf := render.NewImage565(&render.Metrics800x480)
		s.Draw(sf)
		return render.EncodePNG(sf)
	}
	for _, x := range []struct {
		what, scene string
		set         func(v *wsview.View, on bool)
	}{
		{"the picked count", "ws_bus_picker", func(v *wsview.View, on bool) {
			p := *v.Picker
			p.Count = 1
			if on {
				p.Count = 3
			}
			v.Picker = &p
		}},
		{"the trigger's frequency", "ws_bus_packets", func(v *wsview.View, on bool) {
			v.TrigFreq = "1.00 kHz"
			if on {
				v.TrigFreq = "8.88 MHz"
			}
		}},
	} {
		a, b := scene(x.scene), scene(x.scene)
		x.set(&a.HUD.UI, false)
		x.set(&b.HUD.UI, true)
		if string(draw(a)) == string(draw(b)) {
			t.Errorf("%s changes nothing on the screen", x.what)
		}
	}
	sh := func(digit int) rendertest.Scene {
		s := scene("ws_sheet_picker")
		s.HUD.UI.Sheet = rendertest.Sheet()
		s.HUD.UI.Sheet.Rows = append([]wsview.Row{{Kind: wsview.Number, Label: "Level", Value: "1.250 V", Digit: digit, Rel: true, Focus: true, Edit: true, Gauge: -1}}, s.HUD.UI.Sheet.Rows...)
		return s
	}
	if none, one, two := string(draw(sh(0))), string(draw(sh(1))), string(draw(sh(3))); none == one || one == two {
		t.Error("the digit being turned is not marked")
	}
}
