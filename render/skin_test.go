// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"bytes"
	"math/rand"
	"slices"
	"sync"
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
)

// groundTokens are the colours areas are filled with.
var groundTokens = []string{
	"plot", "screen", "well", "lcd-bar", "lcd-bar2", "lcd-menu", "lcd-box", "pane-bg",
	"on-bg", "tab-on", "pick-bg", "info-bg", "danger-bg", "pill", "pill-sel", "cursor-badge", "fft-mark-bg",
}

// on565 is a token's colour as an RGB565 canvas holds it.
// TRLC-LINKS: REQ-DSO-322
func on565(c design.RGB) uint16 { return render.Pack565(render.RGB(c.R, c.G, c.B)) }

// A skin changes the colours of the frame's scenes and nothing else: the
// same texts at the same places, and no area left in a ground colour of
// Night that the skin replaces (a colour written into the code).
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-323
func TestSkinScenes(t *testing.T) {
	night := map[string][]render.TextRun{}
	for i := range design.Skins {
		sk := &design.Skins[i]
		own := map[uint16]bool{}
		for name := range design.Tokens {
			c, _ := sk.Colour(name)
			own[on565(c)] = true
		}
		left := map[uint16]string{}
		for _, name := range groundTokens {
			if _, ok := sk.Tokens[name]; ok && !own[on565(design.Tokens[name])] {
				left[on565(design.Tokens[name])] = name
			}
		}
		for _, s := range rendertest.ShellScenes() {
			s.HUD.UI.Layout.Skin = i
			sf := render.NewImage565(&render.Metrics800x480)
			runs := render.RecordTexts(sf, func() { s.Draw(sf) })
			if i == 0 {
				night[s.Name] = runs
				continue
			}
			if !slices.EqualFunc(runs, night[s.Name], func(a, b render.TextRun) bool {
				a.C, b.C = 0, 0
				return a == b
			}) {
				t.Errorf("%s in %s: the texts are not Night's", s.Name, sk.Name)
			}
			const w, h, run = 800, 480, 8
			for y := range h {
				for x, n := 0, 0; x < w; x++ {
					p := on565Pixel(sf, x, y)
					if x > 0 && p == on565Pixel(sf, x-1, y) {
						n++
					} else {
						n = 1
					}
					if name, ok := left[p]; ok && n == run {
						t.Fatalf("%s in %s: Night's %s at %d,%d", s.Name, sk.Name, name, x, y)
					}
				}
			}
		}
	}
}

// on565Pixel is the word of sf's pixel at x, y.
// TRLC-LINKS: REQ-DSO-322
func on565Pixel(sf *render.Image565, x, y int) uint16 {
	i := 2 * (y*800 + x)
	return uint16(sf.Pix[i]) | uint16(sf.Pix[i+1])<<8
}

// Goldens of the main scenes in the skins other than Night.
// TRLC-LINKS: REQ-DSO-322
func TestGoldenSkins(t *testing.T) {
	keep := []string{"live", "shell_ws_bus_packets", "shell_ws_sheet"}
	n := 0
	for i := 1; i < len(design.Skins); i++ {
		for _, s := range rendertest.ShellScenes() {
			if !slices.Contains(keep, s.Name) {
				continue
			}
			n++
			t.Run(design.Skins[i].Name+"/"+s.Name, func(t *testing.T) {
				s.HUD.UI.Layout.Skin = i
				sf := render.NewImage565(&render.Metrics800x480)
				s.Draw(sf)
				goldenCheck(t, "skin/"+design.Skins[i].Name+"_"+s.Name, render.EncodePNG(sf))
			})
		}
	}
	if n != len(keep)*(len(design.Skins)-1) {
		t.Fatalf("%d scenes of %v", n, keep)
	}
}

// The touch layout and the earlier one draw in every skin, their picture in
// Night the same after it.
// TRLC-LINKS: REQ-DSO-322
func TestSkinsOfTheOtherLayouts(t *testing.T) {
	scenes := slices.Concat(rendertest.Scenes(), rendertest.TouchScenes())
	draw := func(s rendertest.Scene, n int) []byte {
		s.HUD.UI.Layout.Skin = n
		sf := render.NewImage32(&render.Metrics1024x600, hal.XRGB8888)
		s.Draw(sf)
		return render.EncodePNG(sf)
	}
	for _, s := range scenes {
		night := draw(s, 0)
		for i := 1; i < len(design.Skins); i++ {
			if bytes.Equal(draw(s, i), night) {
				t.Errorf("%s: %s is Night's picture", s.Name, design.Skins[i].Name)
			}
		}
		if !bytes.Equal(draw(s, 0), night) {
			t.Errorf("%s: Night changed after the other skins", s.Name)
		}
	}
}

// Pictures drawn at once in different skins (a display and a grab in the
// middle of a change) each hold one skin.
// TRLC-LINKS: REQ-DSO-322
func TestSkinsAtOnce(t *testing.T) {
	live := rendertest.ShellScenes()[0]
	draw := func(n int) []byte {
		hud := live.HUD
		hud.UI.Layout.Skin = n
		sf := render.NewImage565(&render.Metrics800x480)
		render.Render(sf, live.Frame, hud, true)
		return sf.Pix
	}
	want := make([][]byte, len(design.Skins))
	for i := range want {
		want[i] = draw(i)
	}
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Go(func() {
			for k := range 12 {
				if n := (g + k) % len(want); !bytes.Equal(draw(n), want[n]) {
					t.Errorf("a picture in %s is not whole", design.Skins[n].Name)
				}
			}
		})
	}
	wg.Wait()
}

// The panel's settings keep to the layout rules in every skin (Night's own
// sweep is TestSweepStates).
// TRLC-LINKS: REQ-DSO-321, REQ-DSO-323
func TestSweepSkins(t *testing.T) {
	for i := 1; i < len(design.Skins); i++ {
		t.Run(design.Skins[i].Name, func(t *testing.T) {
			w := newSweeper()
			rng := rand.New(rand.NewSource(int64(i))) //nolint:gosec // a repeatable sweep
			w.sweep(rng, 400, i)
			w.report(t)
		})
	}
}
