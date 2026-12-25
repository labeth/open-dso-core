// ENGMODEL-OWNER-UNIT: FU-DSO-DESIGN

package design

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"regexp"
	"slices"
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
	"plot: text fg dim ruler axis-c1 axis-c2 run stop pending warn trigger accent math ref ref-b c1 c2 c3 c4 fft-cursor",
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
	"lcd-box: text dim",
	"pane-bg: fg dim c1 c2 c3 c4 pending accent run stop warn",
	"on-bg: on-fg pick-fg fg dim dim-on", "tab-on: fg accent", "pick-bg: pick-fg fg dim",
	"danger-bg: danger-fg", "info-bg: info-fg fg",
	"pill: pill-fg", "pill-sel: pill-sel-fg", "fft-mark-bg: fft-cursor",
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
			if Modes[sk.Mode] == "High contrast" {
				floor = 7
			}
			dark := Modes[sk.Mode] == "Dark room"
			atLeast := func(ink, ground string, want float64) {
				if got := contrast(tok(ink), tok(ground)); got < want {
					t.Errorf("%s on %s: %.2f:1, want %.1f:1", ink, ground, got, want)
				}
			}
			for _, l := range inks {
				ground, list, _ := strings.Cut(l, ":")
				for ink := range strings.FieldsSeq(list) {
					want := floor
					// a dark room's labels are dim by design, so they keep further from the floor
					if dark && slices.Contains(labels, ink) {
						want = 5.5
						if ground == "on-bg" || ground == "pick-bg" || ground == "pill-sel" {
							want = 4.8
						}
					}
					atLeast(ink, ground, want)
				}
			}
			atLeast("slot-empty", "plot", 3) // what is off or not there
			atLeast("slot-empty", "lcd-bar2", 2.5)
			atLeast("cursor", "plot", 4.5)
			atLeast("pill-sel", "pill", 1.5) // the selected packet's bytes in the decode lane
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
			// the traces told from each other and from the marks on them
			see := []string{"full"}
			if sk.CVD {
				see = []string{"full", "protan", "deutan"}
			}
			for _, s := range see {
				if sk.CVD {
					if d := apart(tok("run"), tok("stop"), s); d < 25 {
						t.Errorf("run and stop %.0f apart to %s sight", d, s)
					}
				}
				tr := traces
				if s != "full" { // four traces and the marks are more than such a sight has room for
					tr = traces[:2]
				}
				for i, a := range tr {
					for _, b := range slices.Concat(tr[:i], []string{"trigger", "accent", "cursor", "ref", "ref-b"}) {
						want := 25.0
						if strings.HasPrefix(b, "ref") {
							if want = 20; s != "full" { // a reference is dashed and named too
								continue
							}
						}
						if d := apart(tok(a), tok(b), s); d < want {
							t.Errorf("%s and %s are %.0f apart to %s sight, want %.0f", a, b, d, s, want)
						}
					}
				}
			}
			if d := apart(tok("trigger"), tok("accent"), "full"); d < 25 {
				t.Errorf("the trigger and the accent are %.0f apart", d)
			}
		})
	}
}

// labels are the inks of names and captions.
var labels = strings.Fields("text fg dim ruler tab-fg tool-fg rail-fg dim-on dim-ctrl th card-fg pill-sel-fg")

// A trace has one colour in a mode, whatever the scheme.
// TRLC-LINKS: REQ-DSO-322
func TestTracesKeepTheirColours(t *testing.T) {
	for i := range Skins {
		leaf := &Skins[SkinOf(0, Skins[i].Mode, Skins[i].CVD)]
		for _, c := range []string{"c1", "c2", "c3", "c4", "math", "ref", "ref-b"} {
			a, _ := Skins[i].Colour(c)
			if b, _ := leaf.Colour(c); a != b {
				t.Errorf("%s: %s is %v, %s has %v", Skins[i].Name, c, a, leaf.Name, b)
			}
		}
	}
}

// A dark room's mode keeps every colour dimmer than half of Night's text.
// TRLC-LINKS: REQ-DSO-322
func TestDarkRoomIsDim(t *testing.T) {
	limit := luminance(Tokens["text"]) / 2
	for i := range Skins {
		if Modes[Skins[i].Mode] != "Dark room" {
			continue
		}
		for _, name := range TokenNames {
			c, _ := Skins[i].Colour(name)
			if l := luminance(c); l > limit {
				t.Errorf("%s: %s has luminance %.2f, want %.2f at most", Skins[i].Name, name, l, limit)
			}
		}
	}
}

// Hardware with fixed trace colours serves Night and High contrast alone, so
// long as traces are not colour-blind.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-402
func TestSkinsWithTracesOfTheirOwn(t *testing.T) {
	fixed := 0
	for i := range Skins {
		s := &Skins[i]
		if !s.OwnTraces() {
			fixed++
			if m := Modes[s.Mode]; s.CVD || (m != "Night" && m != "High contrast") {
				t.Errorf("%s takes the hardware's colours", s.Name)
			}
		}
	}
	if want := 2 * len(Schemes); fixed != want {
		t.Errorf("%d skins take the hardware's colours, want %d", fixed, want)
	}
}

// The skins are tokens.json's schemes in its modes, the first of both, which
// changes nothing, first; each has a name of its own, is found by its scheme,
// mode and traces, and has its colours in tokens.css under its data-skin.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func TestSkinParity(t *testing.T) {
	raw, err := os.ReadFile("tokens.json")
	if err != nil {
		t.Fatal(err)
	}
	type choice struct{ Name, Label string }
	var src struct {
		Modes   []choice
		Schemes []struct {
			choice
			Modes map[string]struct{ Tokens, CVD map[string]string }
		}
	}
	if err := json.Unmarshal(raw, &src); err != nil {
		t.Fatal(err)
	}
	css, err := fs.ReadFile(CSS, "tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	rule := regexp.MustCompile(`(?s)(:root[^{]*) \{(.*?)\}`)
	value := regexp.MustCompile(`--([\w-]+):\s*(#[0-9a-f]{6})`)
	page := func(skin string) map[string]string { // the colours a page with that data-skin has
		vars := map[string]string{}
		for _, m := range rule.FindAllStringSubmatch(string(css), -1) {
			if m[1] == ":root" || strings.Contains(m[1], `"`+skin+`"`) {
				for _, v := range value.FindAllStringSubmatch(m[2], -1) {
					vars[v[1]] = v[2]
				}
			}
		}
		return vars
	}
	if len(src.Schemes) != len(Schemes) || len(src.Modes) != len(Modes) || len(Skins) != 2*len(Schemes)*len(Modes) {
		t.Fatalf("%d skins of %d schemes and %d modes: run go generate ./design", len(Skins), len(src.Schemes), len(src.Modes))
	}
	if Skins[0].Name != "night" || len(src.Schemes[0].Modes["night"].Tokens) != 0 {
		t.Fatalf("the default is %s", Skins[0].Name)
	}
	seen := map[string]bool{}
	for i := range Skins {
		sk := &Skins[i]
		sc, md := src.Schemes[sk.Scheme], src.Modes[sk.Mode]
		if seen[sk.Name] || SkinIndex(sk.Name) != i || SkinOf(sk.Scheme, sk.Mode, sk.CVD) != i || Schemes[sk.Scheme] != sc.Label || Modes[sk.Mode] != md.Label {
			t.Errorf("skin %d is %+v", i, sk.Name)
		}
		seen[sk.Name] = true
		vars := page(sk.Name)
		for _, name := range TokenNames {
			c, ok := sk.Colour(name)
			hex := fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
			want := fmt.Sprintf("#%02x%02x%02x", Tokens[name].R, Tokens[name].G, Tokens[name].B)
			if v, has := sc.Modes[md.Name].Tokens[name]; has {
				want = v
			}
			if v, has := sc.Modes[md.Name].CVD[name]; has && sk.CVD {
				want = v
			}
			if !ok || hex != strings.ToLower(want) || vars[name] != hex {
				t.Errorf("%s %s: Go %s, css %q, tokens.json %s", sk.Name, name, hex, vars[name], want)
			}
		}
	}
	if SkinIndex("no such skin") != 0 {
		t.Error("an unknown skin is not the default")
	}
	if _, ok := Skins[0].Colour("no such token"); ok {
		t.Error("a colour for a token there is not")
	}
}

// How far the lines a screen can hold at once stand apart, in apartOK's units,
// and what they need on the grid.
const (
	lineApart  = 10.0 // a reference or the mask from every channel, the maths and each other
	traceApart = 7.5  // channel from channel, and the maths from them
	gridIsDim  = 1.55 // a grid no brighter than this on the plot gets out of the way by itself
)

// lineTokens are the colours of the lines on the plot that stay on it with the
// traces; the channels come first.
var lineTokens = []string{"c1", "c2", "c3", "c4", "math", "ref", "ref-b", "mask"}

// The lines on the plot are told from each other by colour in every skin, on
// the small scopes and on the touch layout, and read on the ground and across
// the grid: the two references, the maths, the mask, the trigger's level and
// zero lines.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-409
func TestLinesStandApartAndCanBeSeen(t *testing.T) {
	layouts := map[string]func(i int, name string) (RGB, bool){
		"small": func(i int, name string) (RGB, bool) { return Skins[i].Colour(name) },
		"touch": TouchColour,
	}
	for layout, colour := range layouts {
		for i := range Skins {
			t.Run(layout+"/"+Skins[i].Name, func(t *testing.T) {
				tok := func(name string) RGB {
					c, ok := colour(i, name)
					if !ok {
						t.Fatalf("no token %q", name)
					}
					return c
				}
				for n, a := range lineTokens {
					for _, b := range lineTokens[:n] {
						floor := lineApart
						switch {
						case a[0] == 'c', a == "math":
							floor = traceApart
						case layout == "touch" && a == "ref" && b[0] == 'c':
							floor = 8 // its design's grey, as TestTouchColoursMeanOneThing has it
						}
						if d := apartOK(tok(a), tok(b), "full"); d < floor {
							t.Errorf("%s and %s are %.1f apart, want %.1f", a, b, d, floor)
						}
					}
				}
				atLeast := func(ink, ground string, floor float64) {
					if c := contrast(tok(ink), tok(ground)); c < floor {
						t.Errorf("%s on the %s: %.2f:1, want %.1f:1", ink, ground, c, floor)
					}
				}
				atLeast("mask", "plot", largeFloor)
				atLeast("mask", "grid", largeFloor)
				if layout == "small" { // the touch layout's level line is the fill of a badge too, dim by its design
					atLeast("trig-level", "plot", largeFloor)
					atLeast("trig-zero", "plot", largeFloor)
				}
				for _, g := range []string{"grid", "fft-grid"} {
					if contrast(tok(g), tok("plot")) <= gridIsDim {
						continue
					}
					for _, ink := range lineTokens[:7] {
						atLeast(ink, g, largeFloor)
					}
				}
			})
		}
	}
}
