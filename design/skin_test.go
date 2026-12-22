// ENGMODEL-OWNER-UNIT: FU-DSO-DESIGN

package design

import (
	"encoding/json"
	"io/fs"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// on565 is c as an RGB565 display shows it.
// TRLC-LINKS: REQ-DSO-322
func on565(c RGB) RGB {
	r, g, b := c.R>>3, c.G>>2, c.B>>3
	return RGB{r<<3 | r>>2, g<<2 | g>>4, b<<3 | b>>2}
}

// linear is c's red, green and blue as light, 0..1.
// TRLC-LINKS: REQ-DSO-322
func linear(c RGB) (v [3]float64) {
	for i, x := range [3]uint8{c.R, c.G, c.B} {
		f := float64(x) / 255
		if f <= 0.04045 {
			v[i] = f / 12.92
		} else {
			v[i] = math.Pow((f+0.055)/1.055, 2.4)
		}
	}
	return v
}

// luminance is WCAG's relative luminance.
// TRLC-LINKS: REQ-DSO-322
func luminance(c RGB) float64 {
	v := linear(c)
	return 0.2126*v[0] + 0.7152*v[1] + 0.0722*v[2]
}

// contrast is WCAG's contrast ratio of a and b, 1 to 21: the lesser of the
// web page's and an RGB565 display's.
// TRLC-LINKS: REQ-DSO-322
func contrast(a, b RGB) float64 {
	ratio := func(a, b RGB) float64 {
		x, y := luminance(a), luminance(b)
		return (max(x, y) + 0.05) / (min(x, y) + 0.05)
	}
	return min(ratio(a, b), ratio(on565(a), on565(b)))
}

// lab is a colour given as light in CIELAB (D65).
// TRLC-LINKS: REQ-DSO-322
func lab(v [3]float64) (l [3]float64) {
	f := func(t float64) float64 {
		if t > 216.0/24389 {
			return math.Cbrt(t)
		}
		return (24389.0/27*t + 16) / 116
	}
	x := f((0.4124*v[0] + 0.3576*v[1] + 0.1805*v[2]) / 0.95047)
	y := f(0.2126*v[0] + 0.7152*v[1] + 0.0722*v[2])
	z := f((0.0193*v[0] + 0.1192*v[1] + 0.9505*v[2]) / 1.08883)
	return [3]float64{116*y - 16, 500 * (x - y), 200 * (y - z)}
}

// The colours of red-blind (protan) and green-blind (deutan) sight, as light
// (Machado et al. 2009, full severity).
var sights = map[string][3][3]float64{
	"full":   {{1, 0, 0}, {0, 1, 0}, {0, 0, 1}},
	"protan": {{0.152286, 1.052583, -0.204868}, {0.114503, 0.786281, 0.099216}, {-0.003882, -0.048116, 1.051998}},
	"deutan": {{0.367322, 0.860646, -0.227968}, {0.280085, 0.672501, 0.047413}, {-0.011820, 0.042940, 0.968881}},
}

// apart is how far apart a and b look to a sight, in CIELAB (ΔE 1976).
// TRLC-LINKS: REQ-DSO-322
func apart(a, b RGB, sight string) float64 {
	see := func(c RGB) [3]float64 {
		v, m := linear(c), sights[sight]
		var o [3]float64
		for i := range o {
			o[i] = min(1, max(0, m[i][0]*v[0]+m[i][1]*v[1]+m[i][2]*v[2]))
		}
		return lab(o)
	}
	p, q := see(a), see(b)
	return math.Sqrt((p[0]-q[0])*(p[0]-q[0]) + (p[1]-q[1])*(p[1]-q[1]) + (p[2]-q[2])*(p[2]-q[2]))
}

// Inks on the grounds they are written on, ground first.
var inks = []string{
	"plot: text fg dim ruler axis-c1 axis-c2 run stop pending warn trigger accent math ref c1 c2 c3 c4 fft-cursor",
	"screen: text fg dim run stop warn trigger c1 c2",
	"card: text card-fg",
	"bg: text fg dim c1 c2 run stop pending warn",
	"panel: text fg dim th th-row accent math ref c1 c2 warn err ref-b",
	"ctrl: text fg btext dim-ctrl",
	"input: fg", "row-hover: fg",
	"head: fg dim", "web-head: fg dim", "toolbar: fg dim", "ticker: fg dim",
	"well: rail-fg fg dim",
	"lcd-bar: fg dim tab-fg tool-fg tool-key run stop pending accent c1 c2 c3 c4 trigger",
	"lcd-bar2: fg dim tab-fg tool-fg tool-key pending accent c1 c2 warn",
	"lcd-menu: text dim trigger", "lcd-box: text dim",
	"pane-bg: fg dim c1 c2 c3 c4 pending accent run stop warn",
	"on-bg: on-fg fg dim-on", "tab-on: fg accent", "pick-bg: pick-fg fg dim",
	"danger-bg: danger-fg", "info-bg: info-fg fg",
	"pill: pill-fg", "pill-sel: pill-fg", "fft-mark-bg: fft-cursor",
	"accent: accent-ink", "cursor-badge: cursor-ink",
	"c1: badge-ink", "c2: badge-ink", "c3: badge-ink", "c4: badge-ink", "trigger: badge-ink", "math: badge-ink", "ref: badge-ink",
}

// Every skin can be read: text on its grounds, traces on the plot, the
// grid under the traces, the traces apart from each other and the markers.
// TRLC-LINKS: REQ-DSO-322
func TestSkinsCanBeRead(t *testing.T) {
	for i := range Skins {
		sk := &Skins[i]
		t.Run(sk.Name, func(t *testing.T) {
			tok := func(name string) RGB {
				c, ok := sk.Colour(name)
				if !ok {
					t.Fatalf("no token %q", name)
				}
				return c
			}
			floor := 4.5
			if sk.Name == "contrast" {
				floor = 7
			}
			atLeast := func(ink, ground string, want float64) {
				if got := contrast(tok(ink), tok(ground)); got < want {
					t.Errorf("%s on %s: %.2f:1, want %.1f:1", ink, ground, got, want)
				}
			}
			for _, l := range inks {
				ground, list, _ := strings.Cut(l, ":")
				for _, ink := range strings.Fields(list) {
					atLeast(ink, ground, floor)
				}
			}
			atLeast("slot-empty", "plot", 3) // what is off or not there
			atLeast("slot-empty", "lcd-bar2", 2.5)
			atLeast("cursor", "plot", 4.5)
			traces, weakest := []string{"c1", "c2", "c3", "c4"}, 21.0
			for _, c := range traces {
				atLeast(c, "plot", 3)
				weakest = min(weakest, contrast(tok(c), tok("plot")))
			}
			for g, want := range map[string]float64{"grid": 1.2, "grid-minor": 1.5, "axis": 1.35, "centre": 1.35} {
				if got := contrast(tok(g), tok("plot")); got < want || got > 0.75*weakest {
					t.Errorf("%s on the plot: %.2f:1, want %.2f:1 to %.2f:1 (three quarters of the weakest trace)", g, got, want, 0.75*weakest)
				}
			}
			marks := append(traces[:2:2], "trigger", "accent")
			see := []string{"full"}
			if sk.Name == "cvd" {
				see = []string{"full", "protan", "deutan"}
				for _, s := range see {
					if d := apart(tok("run"), tok("stop"), s); d < 25 {
						t.Errorf("run and stop %.0f apart to %s sight", d, s)
					}
				}
			}
			for _, s := range see {
				for a := range marks {
					for b := range a {
						if a >= 2 && b >= 2 {
							continue
						}
						if d := apart(tok(marks[a]), tok(marks[b]), s); d < 25 {
							t.Errorf("%s and %s are %.0f apart to %s sight, want 25", marks[a], marks[b], d, s)
						}
					}
				}
			}
		})
	}
}

// The dark room's skin keeps every colour dimmer than half of Night's text.
// TRLC-LINKS: REQ-DSO-322
func TestDarkRoomIsDim(t *testing.T) {
	limit := luminance(Tokens["text"]) / 2
	for name, c := range Skins[SkinIndex("dark")].Tokens {
		if l := luminance(c); l > limit {
			t.Errorf("%s has luminance %.2f, want %.2f at most", name, l, limit)
		}
	}
}

// The skins are those of tokens.json, Night (no override) first, and each has
// its overrides in tokens.css under its data-skin.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func TestSkinParity(t *testing.T) {
	raw, err := os.ReadFile("tokens.json")
	if err != nil {
		t.Fatal(err)
	}
	var src struct {
		Skins []struct {
			Name, Label string
			Tokens      map[string]string
		}
	}
	if err := json.Unmarshal(raw, &src); err != nil {
		t.Fatal(err)
	}
	css, err := fs.ReadFile(CSS, "tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	if len(src.Skins) != len(Skins) || len(Skins) < 3 || Skins[0].Name != "night" || len(Skins[0].Tokens) != 0 {
		t.Fatalf("%d skins of tokens.json's %d: run go generate ./design", len(Skins), len(src.Skins))
	}
	for i, s := range src.Skins {
		sk := Skins[i]
		if sk.Name != s.Name || sk.Label != s.Label || len(sk.Tokens) != len(s.Tokens) || SkinIndex(s.Name) != i {
			t.Errorf("skin %d is %s %q with %d tokens, tokens.json %s %q %d", i, sk.Name, sk.Label, len(sk.Tokens), s.Name, s.Label, len(s.Tokens))
		}
		vars := map[string]string{}
		if m := regexp.MustCompile(`(?s):root\[data-skin="` + s.Name + `"\] \{(.*?)\}`).FindSubmatch(css); m != nil {
			for _, v := range regexp.MustCompile(`--([\w-]+):\s*(#[0-9a-f]{6})`).FindAllStringSubmatch(string(m[1]), -1) {
				vars[v[1]] = v[2]
			}
		}
		if len(vars) != len(s.Tokens) {
			t.Errorf("tokens.css sets %d colours for %s, want %d", len(vars), s.Name, len(s.Tokens))
		}
		for name, hex := range s.Tokens {
			v, _ := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
			if want := (RGB{uint8(v >> 16), uint8(v >> 8), uint8(v)}); sk.Tokens[name] != want || vars[name] != strings.ToLower(hex) {
				t.Errorf("%s %s: Go %v, css %q, tokens.json %s", s.Name, name, sk.Tokens[name], vars[name], hex)
			}
		}
	}
	if SkinIndex("no such skin") != 0 {
		t.Error("an unknown skin is not the default")
	}
}
