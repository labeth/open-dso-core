// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"bytes"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
)

// TestRenderCoversTheWholeCanvas draws every golden scene, and each with a
// notice, a progress bar, an autoset and a remote's note over it, on a canvas
// full of the last picture and on a blank one: a layout that does not clear
// first must paint every pixel itself.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211
func TestRenderCoversTheWholeCanvas(t *testing.T) {
	canvases := map[string]func() (render.Canvas, []byte){
		"800x480": func() (render.Canvas, []byte) {
			c := render.NewImage565(&render.Metrics800x480)
			return c, c.Pix
		},
		"1024x600": func() (render.Canvas, []byte) {
			c := render.NewImage32(&render.Metrics1024x600, hal.XRGB8888)
			return c, c.Pix
		},
		"over a plane": func() (render.Canvas, []byte) {
			c := render.NewImage32(&render.Metrics1024x600, hal.ARGB8888)
			c.SetUnder(hwPlane)
			return c, c.Pix
		},
	}
	over := map[string]func(h *render.HUD){
		"":         func(*render.HUD) {},
		"notice":   func(h *render.HUD) { h.Notice = "saved" },
		"progress": func(h *render.HUD) { h.Notice, h.UI.HasProgress, h.UI.Progress = "busy", true, 0.4 },
		"autoset":  func(h *render.HUD) { h.AutosetBusy, h.AutosetMsg = true, "sweep" },
		"remote":   func(h *render.HUD) { h.Remote = "phone: V/div" },
	}
	var scenes []rendertest.Scene
	for _, set := range [][]rendertest.Scene{rendertest.Scenes(), rendertest.FourChanScenes(), rendertest.TouchScenes(), rendertest.ShellScenes()} {
		scenes = append(scenes, set...)
	}
	for _, s := range scenes {
		for cn, mk := range canvases {
			for on, add := range over {
				hud := s.HUD
				add(&hud)
				clean, cp := mk()
				dirty, dp := mk()
				dirty.Fill(render.RGB(255, 0, 255))
				render.ResetShellHold() // each as its first picture: a held place may give way between two
				render.Render(clean, s.Frame, hud, true)
				render.ResetShellHold()
				render.Render(dirty, s.Frame, hud, true)
				if !bytes.Equal(cp, dp) {
					t.Errorf("%s on %s %s: the last picture shows through", s.Name, cn, on)
				}
			}
		}
	}
}
