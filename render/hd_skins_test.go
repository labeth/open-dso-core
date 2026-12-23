// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"image"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
)

// Every colour of the picture is a token of every skin, and none is one that
// belongs to the small scopes' menus.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-409
func TestHDColoursAreTokens(t *testing.T) {
	for _, n := range render.HDTokNames() {
		if strings.HasPrefix(n, "on-") || strings.HasPrefix(n, "pick-") || strings.HasPrefix(n, "pill-sel") || strings.HasPrefix(n, "nav-") || n == "tab-on" {
			t.Errorf("%s is not the touch layout's", n)
		}
		for i := range design.Skins {
			if _, ok := design.TouchColour(i, n); !ok {
				t.Errorf("%s has no %q", design.Skins[i].Name, n)
			}
		}
	}
}

// What only measures the signal is never as strong as the signal: grid, axis
// and the trigger's line stand out less from the plot than any trace.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-411
func TestHDChromeIsWeakerThanTheSignal(t *testing.T) {
	for i := range design.Skins {
		has := render.HDPalette(i)
		get := func(n string) render.Color { return has[n] }
		plot := get("plot")
		trace := 1e9
		for ch := 1; ch <= 4; ch++ {
			trace = min(trace, render.HDContrast(get("c"+strconv.Itoa(ch)), plot))
		}
		for _, n := range []string{"grid", "grid-minor", "axis", "trig-level"} {
			if c := render.HDContrast(get(n), plot); c >= trace {
				t.Errorf("%s: %s has a contrast of %.1f, the weakest trace %.1f", design.Skins[i].Name, n, c, trace)
			}
		}
	}
}

// hdSheet puts pictures beside each other at half their size, each point the
// mean of four.
// TRLC-LINKS: REQ-DSO-401
func hdSheet(cols int, l []*render.Image32) *render.Image32 {
	const w, h = 512, 300
	rows := (len(l) + cols - 1) / cols
	out := render.NewImage32(&render.Metrics{W: cols * w, H: rows * h}, hal.XRGB8888)
	for i, im := range l {
		at := image.Pt(i%cols*w, i/cols*h)
		for y := range h {
			for x := range w {
				var r, g, b uint32
				for _, o := range [4][2]int{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
					c := uint32(im.At(2*x+o[0], 2*y+o[1]))
					r, g, b = r+c>>16&255, g+c>>8&255, b+c&255
				}
				out.SetPixel(at.X+x, at.Y+y, render.RGB(uint8(r/4), uint8(g/4), uint8(b/4)))
			}
		}
	}
	return out
}

// Two pictures in all skins and one in all typefaces: each skin differs from
// the others, and with -hd-look the contact sheets are written.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-324, REQ-DSO-401, REQ-DSO-409
func TestHDAllSkinsAndTypefaces(t *testing.T) {
	scenes := hdSceneList(t)
	find := func(name string) *hdScene {
		return &scenes[slices.IndexFunc(scenes, func(s hdScene) bool { return s.name == name })]
	}
	write := func(name string, sf render.Canvas) {
		if *hdLook == "" {
			return
		}
		if err := os.WriteFile(filepath.Join(*hdLook, name+".png"), render.EncodePNG(sf), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"30_cursors_closed", "35_error"} {
		var l []*render.Image32
		seen := map[string]string{}
		for i := range design.Skins {
			im := hdDraw(find(name), i, 0)
			l = append(l, im)
			k := string(hdPNG(t, im))
			if o, ok := seen[k]; ok {
				t.Errorf("%s looks as %s", design.Skins[i].Name, o)
			}
			seen[k] = design.Skins[i].Name
		}
		write("sheet_skins_"+name, hdSheet(8, l))
	}
	var l []*render.Image32
	for _, name := range []string{"17_bus", "30_cursors_closed", "31_focus", "27_mask_fail"} {
		for face := range design.Typefaces {
			l = append(l, hdDraw(find(name), 0, face))
		}
	}
	write("sheet_typefaces", hdSheet(len(design.Typefaces), l))
	l = nil
	for i := range scenes {
		l = append(l, hdDraw(&scenes[i], 0, 0))
	}
	write("sheet_pictures", hdSheet(6, l))
}
