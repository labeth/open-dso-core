// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
)

// A 32-bit canvas shows the scenes as the RGB565 one does, each pixel in
// full precision: packed to RGB565 they agree within a step or two of a
// component, where a colour is worked out from others (a letter's edge, the
// eye's shades), which a 32-bit canvas works out at 8 bits.
// TRLC-LINKS: REQ-DSO-021
func TestImage32MatchesImage565(t *testing.T) {
	m := &render.Metrics800x480
	for _, s := range rendertest.ShellScenes() {
		t.Run(s.Name, func(t *testing.T) {
			a := render.NewImage565(m)
			s.Draw(a)
			b := render.NewImage32(m, hal.XRGB8888)
			s = scene(s.Name)
			s.Draw(b)
			diff := 0
			for y := range m.H {
				for x := range m.W {
					if !near565(render.At565(a, x, y), render.Pack565(b.At(x, y))) {
						diff++
					}
				}
			}
			if diff != 0 {
				t.Fatalf("%d pixels differ", diff)
			}
		})
	}
}

// near565 reports two RGB565 pixels no component of which is more than two
// steps (of green, four) apart.
// TRLC-LINKS: REQ-DSO-021
func near565(p, q uint16) bool {
	for _, c := range []struct{ shift, mask, off int }{{11, 31, 2}, {5, 63, 4}, {0, 31, 2}} {
		d := int(p)>>c.shift&c.mask - int(q)>>c.shift&c.mask
		if d < -c.off || d > c.off {
			return false
		}
	}
	return true
}

// scene is a fresh copy of the named scene (a spectrogram holds state).
func scene(name string) rendertest.Scene {
	for _, s := range rendertest.ShellScenes() {
		if s.Name == name {
			return s
		}
	}
	panic("no scene " + name)
}

// Every scene paints every pixel at every screen's metrics: a scene that
// starts on a colour no frame uses leaves none of it.
// TRLC-LINKS: REQ-DSO-021
func TestScenesPaintEveryScreen(t *testing.T) {
	fill := render.RGB(255, 0, 255)
	for _, m := range []*render.Metrics{&render.Metrics800x480, &render.Metrics1024x600, &render.Metrics1280x800} {
		for _, s := range append(rendertest.ShellScenes(), rendertest.Views()...) {
			if !s.Prefill {
				continue
			}
			sf := render.NewImage32(m, hal.XRGB8888)
			s.Draw(sf)
			for y := range m.H {
				for x := range m.W {
					if sf.At(x, y) == fill {
						t.Fatalf("%dx%d %s: pixel (%d,%d) not painted", m.W, m.H, s.Name, x, y)
					}
				}
			}
		}
	}
}
