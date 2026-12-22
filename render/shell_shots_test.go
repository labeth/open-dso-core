// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
)

var (
	shellShots = flag.String("shell-shots", "", "write the instrument frame's scenes as PNGs into this directory")
	shellSkin  = flag.String("shell-skin", design.DefaultSkin, "the colour skin of -shell-shots (design.Skins' name)")
	shellFace  = flag.String("shell-face", design.DefaultTypeface, "their typeface (design.Typefaces' name)")
)

// TestShellShots writes the frame's scenes for review (-shell-shots dir).
// TRLC-LINKS: REQ-DSO-309
func TestShellShots(t *testing.T) {
	if *shellShots == "" {
		t.Skip("no -shell-shots directory")
	}
	for _, s := range rendertest.ShellScenes() {
		sf := render.NewImage565(&render.Metrics800x480)
		s.HUD.UI.Layout.Skin = design.SkinIndex(*shellSkin)
		s.HUD.UI.Layout.Typeface = design.TypefaceIndex(*shellFace)
		s.Draw(sf)
		if err := os.WriteFile(filepath.Join(*shellShots, s.Name+".png"), render.EncodePNG(sf), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
