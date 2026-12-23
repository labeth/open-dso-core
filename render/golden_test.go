// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"flag"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
)

// Golden-image harness: each rendertest scene is rendered into a canvas,
// PNG-encoded (the same EncodePNG the web's screen view uses) and compared
// pixel by pixel with testdata/golden/. The renderer is pure Go over fonts
// rasterised ahead, so renders are deterministic up to cross-platform float
// rounding at trace edges.
//
// Regenerating goldens after an intended render change (commit the PNGs with
// the change that caused them):
//
//	go test ./render -run Golden -update-golden
var updateGolden = flag.Bool("update-golden", false, "rewrite testdata/golden/*.png from the current render")

// A refactor that must not move a pixel saves this platform's renders before
// it and compares against them exactly after it:
//
//	go test ./render -run Golden -golden-save /tmp/before
//	go test ./render -run Golden -golden-exact /tmp/before
var (
	goldenSave  = flag.String("golden-save", "", "also write each golden render into this directory")
	goldenExact = flag.String("golden-exact", "", "compare each golden render exactly against this directory's")
)

// hwPlane is a 1000×480 waveform plane under a 1024×600 screen.
var hwPlane = image.Rect(12, 60, 1012, 540)

// goldenCheck compares one render with its golden, as the flags say; name
// may hold a subdirectory.
func goldenCheck(t *testing.T, name string, got []byte) {
	t.Helper()
	if *goldenSave != "" {
		path := filepath.Join(*goldenSave, name+".png")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dir, base := filepath.Split(name)
	if *goldenExact != "" {
		rendertest.Check(t, filepath.Join(*goldenExact, dir), base, got, 0, false)
		return
	}
	rendertest.Check(t, filepath.Join("testdata", "golden", dir), base, got, rendertest.MaxDiffPixels, *updateGolden)
}

// The touch-first layout's scenes on the SDS800X HD's 1024×600 panel: drawn
// by the CPU (the browser demo), and as the UI over the hardware plane.
// TRLC-LINKS: REQ-DSO-299
func TestGoldenTouch(t *testing.T) {
	for _, s := range rendertest.TouchScenes() {
		t.Run(s.Name, func(t *testing.T) {
			sf := render.NewImage32(&render.Metrics1024x600, hal.XRGB8888)
			s.Draw(sf)
			goldenCheck(t, "1024x600touch/"+s.Name, render.EncodePNG(sf))
		})
		t.Run(s.Name+"_over_hw", func(t *testing.T) {
			sf := render.NewImage32(&render.Metrics1024x600, hal.ARGB8888)
			sf.SetUnder(hdPlane)
			s.Draw(sf)
			goldenCheck(t, "1024x600touch/"+s.Name+"_over_hw", render.EncodePNG(sf))
		})
	}
}

// hdPlane is the SDS800X HD's waveform plane (its board's Renderer.Area).
var hdPlane = image.Rect(19, 50, 1019, 530)

// The instrument frame's scenes (open-dso/docs/ux): the design's states
// and every workspace on the 800×480 RGB565 panel of the SDS1000CML+ and
// the SDS1000DL+, in the look those start in and in Leaf, Night and Standard,
// which the layout is measured in.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211, REQ-DSO-309
func TestGoldenShell(t *testing.T) {
	for dir, look := range map[string]design.Look{"shell": design.DefaultLook(800), "shell-leaf": {}} {
		for _, s := range rendertest.ShellScenes() {
			t.Run(dir+"/"+s.Name, func(t *testing.T) {
				sf := render.NewImage565(&render.Metrics800x480)
				s.HUD.UI.Layout.Skin, s.HUD.UI.Layout.Typeface = look.Skin, look.Typeface
				s.Draw(sf)
				goldenCheck(t, dir+"/"+s.Name, render.EncodePNG(sf))
			})
		}
	}
}
