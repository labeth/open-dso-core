// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"bytes"
	"math/rand"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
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
	for i := range len(design.Skins) / 2 { // the colour-blind traces replace no ground
		sk := &design.Skins[i]
		own := map[uint16]bool{}
		for name := range design.Tokens {
			c, _ := sk.Colour(name)
			own[on565(c)] = true
		}
		left := map[uint16]string{}
		for _, name := range groundTokens {
			if c, _ := sk.Colour(name); c != design.Tokens[name] && !own[on565(design.Tokens[name])] {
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
				return a.X == b.X && a.Y == b.Y && a.S == b.S && a.F == b.F && a.Ink == b.Ink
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

// Goldens of the main scenes in every scheme and mode, one of the colour-blind
// traces in each mode, and one of each scene in every typeface.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-324
func TestGoldenSkins(t *testing.T) {
	n := 0
	golden := func(name string, l wsview.Layout, scenes ...string) {
		for _, s := range rendertest.ShellScenes() {
			if !slices.Contains(scenes, s.Name) {
				continue
			}
			n++
			t.Run(name+"/"+s.Name, func(t *testing.T) {
				s.HUD.UI.Layout.Skin, s.HUD.UI.Layout.Typeface = l.Skin, l.Typeface
				sf := render.NewImage565(&render.Metrics800x480)
				s.Draw(sf)
				goldenCheck(t, "skin/"+name+"_"+s.Name, render.EncodePNG(sf))
			})
		}
	}
	for i := 1; i < len(design.Skins); i++ {
		switch sk := &design.Skins[i]; {
		case !sk.CVD:
			golden(sk.Name, wsview.Layout{Skin: i}, "live", "shell_ws_sheet")
		case sk.Scheme == 0:
			golden(sk.Name, wsview.Layout{Skin: i}, "live")
		}
	}
	for i := 1; i < len(design.Typefaces); i++ {
		golden(design.Typefaces[i].Name, wsview.Layout{Typeface: i}, "live", "shell_ws_bus_packets", "shell_ws_measure", "shell_ws_sheet")
	}
	if want := 2*(len(design.Schemes)*len(design.Modes)-1) + len(design.Modes) + 4*(len(design.Typefaces)-1); n != want {
		t.Fatalf("%d scenes, want %d", n, want)
	}
}

// The touch layout and the earlier one follow the skin, their picture in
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
		for m := range design.Modes { // each mode and each scheme once
			i := design.SkinOf(m+1, m, m%2 == 1)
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
		hud.UI.Layout.Skin, hud.UI.Layout.Typeface = n, n%len(design.Typefaces)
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
	for i := 1; i < len(design.Skins)/2; i++ { // the colour-blind traces are drawn as the others
		t.Run(design.Skins[i].Name, func(t *testing.T) {
			w := newSweeper()
			rng := rand.New(rand.NewSource(int64(i))) //nolint:gosec // a repeatable sweep
			w.sweep(rng, 150, wsview.Layout{Skin: i})
			w.report(t)
		})
	}
}

// liveReading: two texts of one reading. A running scope's readings are taken
// again a few times a second, so also between the two pictures compared.
// TRLC-LINKS: REQ-DSO-324
func liveReading(a, b string) bool {
	for _, unit := range []string{"Hz", "Vpp"} {
		if strings.HasSuffix(a, unit) && strings.HasSuffix(b, unit) {
			return true
		}
	}
	return false
}

// asStandard tests that a picture's texts are the default typeface's, cut
// where that one's are and nowhere else, their letters clear of each other.
// TRLC-LINKS: REQ-DSO-324
func (w *sweeper) asStandard(state string, f *sample.Frame, hud render.HUD, runs []render.TextRun) {
	if w.std == nil {
		w.std = render.NewImage565(w.m)
	}
	hud.UI.Layout.Typeface = 0
	want := render.RecordTexts(w.std, func() { render.Render(w.std, f, hud, true) })
	for k := range min(len(runs), len(want)) {
		if a, b := runs[k], want[k]; a.S != b.S && !liveReading(a.S, b.S) || a.F != b.F || a.Y-b.Y >= 3 || b.Y-a.Y >= 3 {
			w.hit(state, "%q at row %d in face %d, the default typeface has %q at row %d in face %d", a.S, a.Y, a.F, b.S, b.Y, b.F)
			break
		}
	}
	if len(runs) != len(want) {
		w.hit(state, "%d texts, the default typeface has %d", len(runs), len(want))
	}
	for k := range runs {
		if runs[k].Crowded() {
			w.hit(state, "letters run together: %q", runs[k].S)
		}
	}
}

// In every typeface the panel's states keep to the layout rules, and each
// text is the default typeface's, cut where that one is and nowhere else,
// its letters clear of each other.
// TRLC-LINKS: REQ-DSO-321, REQ-DSO-324
func TestSweepTypefaces(t *testing.T) {
	for i := 1; i < len(design.Typefaces); i++ {
		t.Run(design.Typefaces[i].Name, func(t *testing.T) {
			w := newSweeper()
			w.also = w.asStandard
			for k, name := range []string{"night", "day", "birch-night", "birch-day"} {
				rng := rand.New(rand.NewSource(int64(10*i + k))) //nolint:gosec // a repeatable sweep
				w.sweep(rng, 150, wsview.Layout{Skin: design.SkinIndex(name), Typeface: i})
			}
			for _, s := range rendertest.ShellScenes() {
				s.HUD.UI.Layout.Typeface = i
				w.check(s.Name, s.Frame, s.HUD)
				s.HUD.UI.Layout.Focus = true
				w.check(s.Name+" focus", s.Frame, s.HUD)
			}
			w.report(t)
		})
	}
}

// Every typeface follows one case rule: a label is written with the letters
// it has, in none in capitals, and the head names a workspace as the tabs
// name theirs.
// TRLC-LINKS: REQ-DSO-324
func TestNoTypefaceShoutsItsLabels(t *testing.T) {
	keep := map[string]bool{"UART": true, "SCP": true, "BUS": true, "FFT": true, "MEA": true, "CMP": true, "CH1": true, "CH2": true, "TIE": true, "SAMPLES/UI": true}
	for face := range design.Typefaces {
		for _, s := range rendertest.ShellScenes() {
			s.HUD.UI.Layout.Typeface = face
			sf := render.NewImage565(&render.Metrics800x480)
			for _, r := range render.RecordTexts(sf, func() { render.Render(sf, s.Frame, s.HUD, true) }) {
				if r.Ink.Max.Y < 24 && r.X < 12 && r.S == strings.ToUpper(r.S) && !keep[r.S] {
					t.Errorf("%s in %s: the head shouts %q", s.Name, design.Typefaces[face].Name, r.S)
				}
				if drawn := r.Letters(); drawn != "" && drawn != strings.ReplaceAll(r.S, " ", "") {
					t.Errorf("%s in %s: %q is drawn as %q", s.Name, design.Typefaces[face].Name, r.S, drawn)
				}
			}
		}
	}
}
