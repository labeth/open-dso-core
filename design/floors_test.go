// ENGMODEL-OWNER-UNIT: FU-DSO-DESIGN

package design

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The touch design's floors (docs/touch-gui/DESIGN.md of the SDS800X HD,
// section 11), in the units of apartOK and contrast.
const (
	markApart    = 20.0 // trigger, error and accent, from each other and the channels
	channelApart = 12.0 // channel from channel, its number beside the colour
	blindApart   = 15.0 // both, to a colour-blind eye in the colour-blind variants
	dimApart     = 14.0 // Dark room's trigger, whose hue the dim traces and marks are near
	textFloor    = 4.5
	largeFloor   = 3.0  // a digit, a mark, a fill
	actionFloor  = 1.25 // an action key's fill, with the line at its foot
)

var (
	touchMarks    = []string{"trigger", "err", "accent"}
	touchChannels = []string{"c1", "c2", "c3", "c4"}
	blindSights   = []string{"protan", "deutan", "tritan"}
)

// tritanSight is blue-blind sight, as sights has the other two.
var tritanSight = [3][3]float64{{1.255528, -0.076749, -0.178779}, {-0.078411, 0.930809, 0.147602}, {0.004733, 0.691367, 0.303900}}

// oklab is c in OKLab times 100, as a sight has it.
// TRLC-LINKS: REQ-DSO-409
func oklab(c RGB, sight string) [3]float64 {
	m := tritanSight
	if sight != "tritan" {
		m = sights[sight]
	}
	v := linear(c)
	var o [3]float64
	for i := range o {
		o[i] = min(1, max(0, m[i][0]*v[0]+m[i][1]*v[1]+m[i][2]*v[2]))
	}
	l := math.Cbrt(0.4122214708*o[0] + 0.5363325363*o[1] + 0.0514459929*o[2])
	n := math.Cbrt(0.2119034982*o[0] + 0.6806995451*o[1] + 0.1073969566*o[2])
	s := math.Cbrt(0.0883024619*o[0] + 0.2817188376*o[1] + 0.6299787005*o[2])
	return [3]float64{
		100 * (0.2104542553*l + 0.7936177850*n - 0.0040720468*s),
		100 * (1.9779984951*l - 2.4285922050*n + 0.4505937099*s),
		100 * (0.0259040371*l + 0.7827717662*n - 0.8086757660*s),
	}
}

// apartOK is how far apart a and b look to a sight: the straight distance in
// OKLab times 100, the lesser of 8-bit colours and an RGB565 display's.
// TRLC-LINKS: REQ-DSO-409
func apartOK(a, b RGB, sight string) float64 {
	d := func(a, b RGB) float64 {
		p, q := oklab(a, sight), oklab(b, sight)
		return math.Hypot(math.Hypot(p[0]-q[0], p[1]-q[1]), p[2]-q[2])
	}
	return min(d(a, b), d(on565(a), on565(b)))
}

// chroma is how colourful c is, in OKLab times 100.
// TRLC-LINKS: REQ-DSO-409
func chroma(c RGB) float64 {
	v := oklab(c, "full")
	return math.Hypot(v[1], v[2])
}

// touchSkin reads one skin's touch colours in a test.
type touchSkin struct {
	t *testing.T
	i int
}

// tok is token name's colour in the touch layout.
// TRLC-LINKS: REQ-DSO-409
func (s touchSkin) tok(name string) RGB {
	s.t.Helper()
	c, ok := TouchColour(s.i, name)
	if !ok {
		s.t.Fatalf("%s: no token %q", Skins[s.i].Name, name)
	}
	return c
}

// mode is the name of the skin's mode.
// TRLC-LINKS: REQ-DSO-409
func (s touchSkin) mode() string { return Modes[Skins[s.i].Mode] }

// reads holds ink on ground to a contrast.
// TRLC-LINKS: REQ-DSO-409
func (s touchSkin) reads(ink, ground string, floor float64) {
	s.t.Helper()
	if got := contrast(s.tok(ink), s.tok(ground)); got < floor {
		s.t.Errorf("%s: %s on %s has contrast %.2f, at least %.2f", Skins[s.i].Name, ink, ground, got, floor)
	}
}

// apart holds two tokens to a distance.
// TRLC-LINKS: REQ-DSO-409
func (s touchSkin) apart(a, b, sight string, floor float64) {
	s.t.Helper()
	if got := apartOK(s.tok(a), s.tok(b), sight); got < floor {
		s.t.Errorf("%s: %s and %s are %.1f apart to %s sight, at least %.0f", Skins[s.i].Name, a, b, got, sight, floor)
	}
}

// eachTouchSkin runs f for every skin as a subtest.
// TRLC-LINKS: REQ-DSO-409
func eachTouchSkin(t *testing.T, f func(s touchSkin)) {
	t.Helper()
	if len(Skins) != 40 {
		t.Fatalf("%d skins, the touch design counts 40", len(Skins))
	}
	for i := range Skins {
		t.Run(Skins[i].Name, func(t *testing.T) { f(touchSkin{t, i}) })
	}
}

// The measure is the design's: it gives the distances section 11 states.
// TRLC-LINKS: REQ-DSO-409
func TestDistanceIsTheDesigns(t *testing.T) {
	for _, c := range []struct {
		a, b RGB
		want float64
	}{
		{RGB{0xf5, 0xd9, 0x0a}, RGB{0x5f, 0xd3, 0x5f}, 17.5}, // Night's closest channels
		{RGB{0x8a, 0x6a, 0x00}, RGB{0x1f, 0x7a, 0x2a}, 12.9}, // Day's
		{RGB{0, 0, 0}, RGB{255, 255, 255}, 100},
		{RGB{1, 2, 3}, RGB{1, 2, 3}, 0},
	} {
		if got := apartOK(c.a, c.b, "full"); math.Abs(got-c.want) > 0.05 {
			t.Errorf("%v and %v are %.2f apart, the design has %.1f", c.a, c.b, got, c.want)
		}
	}
	// a grey stays that grey to every sight, or the simulation is mistyped
	for _, s := range blindSights {
		if d := math.Abs(oklab(RGB{128, 128, 128}, s)[0] - oklab(RGB{128, 128, 128}, "full")[0]); d > 0.1 {
			t.Errorf("%s sight moves a grey by %.2f", s, d)
		}
	}
}

// Section 11's distances: trigger, error and accent from each other and from
// each channel, channel from channel; in the colour-blind variants the same to
// red-, green- and blue-blind sight too.
// TRLC-LINKS: REQ-DSO-409
func TestTouchColoursStandApart(t *testing.T) {
	eachTouchSkin(t, func(s touchSkin) {
		seen := []string{"full"}
		if Skins[s.i].CVD {
			seen = append(seen, blindSights...)
		}
		all := slices.Concat(touchMarks, touchChannels)
		for _, sight := range seen {
			for i, a := range all {
				for _, b := range all[:i] {
					floor := markApart
					switch {
					case sight != "full":
						floor = blindApart
					case slices.Contains(touchChannels, b):
						floor = channelApart
					}
					if Skins[s.i].Name == "day" && a == "c2" && b == "err" {
						floor = 19.95 // both are fixed by section 11: 20.1 apart in 8 bits, 19.96 in RGB565
					}
					if b == "trigger" && s.mode() == "Dark room" && !Skins[s.i].CVD {
						floor = dimApart
					}
					s.apart(a, b, sight, floor)
				}
			}
		}
	})
}

// The trigger is of one hue in every skin, amber to its dark brown, so that who
// changes the skin need not learn it again, and Dark room has no blue in it.
// The one exception is Dark room to colour-blind eyes: its dim channels are red
// and orange, and no amber is 15 from them to all three sights.
// TRLC-LINKS: REQ-DSO-409
func TestTouchTriggerIsAmber(t *testing.T) {
	eachTouchSkin(t, func(s touchSkin) {
		for _, name := range []string{"trigger", "trig-level"} {
			v := oklab(s.tok(name), "full")
			hue := math.Atan2(v[2], v[1]) * 180 / math.Pi
			if amber := hue > 20 && hue < 95; amber == (Skins[s.i].CVD && s.mode() == "Dark room") {
				t.Errorf("%s: the hue of %s is %.0f degrees", Skins[s.i].Name, name, hue)
			}
		}
	})
}

// Section 11's contrasts.
// TRLC-LINKS: REQ-DSO-409
func TestTouchColoursCanBeRead(t *testing.T) {
	eachTouchSkin(t, func(s touchSkin) {
		for _, ground := range []string{"dock", "drawer"} {
			for _, ink := range []string{"stale", "dim", "err-text", "fg"} {
				s.reads(ink, ground, textFloor)
			}
			for _, ink := range []string{"off", "off-c1", "off-c2", "off-c3", "off-c4", "err"} {
				s.reads(ink, ground, largeFloor)
			}
		}
		s.reads("trigger", "plot", textFloor)
		s.reads("chosen-ink", "chosen", textFloor)
		s.reads("fg", "action", textFloor)
		s.reads("chosen", "drawer", largeFloor)
		s.reads("err", "plot", largeFloor) // the failed column of a mask
		s.reads("action", "drawer", actionFloor)
	})
}

// What the design draws but section 11 has no floor for: the head, a refusal,
// a list, a tag's letter, a channel's number and ruler, the traces themselves.
// TRLC-LINKS: REQ-DSO-409
func TestTouchColoursReadWhereTheyStand(t *testing.T) {
	eachTouchSkin(t, func(s touchSkin) {
		for _, ink := range []string{"fg", "dim", "stale", "err-text"} {
			s.reads(ink, "head", textFloor)
		}
		for _, ink := range []string{"err-text", "danger-fg", "fg"} {
			s.reads(ink, "danger-bg", textFloor) // a refusal
		}
		for _, ground := range []string{"plot", "ctrl", "lcd-bar2"} {
			s.reads("fg", ground, textFloor)
			s.reads("stale", ground, textFloor)
		}
		if s.mode() == "High contrast" { // it keeps the skins' own floor for text
			for _, ink := range []string{"fg", "dim", "stale", "err-text"} {
				s.reads(ink, "dock", 7)
				s.reads(ink, "drawer", 7)
			}
		}
		s.reads("chosen", "dock", largeFloor)
		s.reads("chosen", "head", largeFloor)
		s.reads("accent", "plot", largeFloor)
		s.reads("accent-ink", "accent", textFloor)
		s.reads("trig-level", "plot", 2)
		s.reads("ref", "plot", textFloor)
		s.reads("dec-data", "plot", largeFloor)
		s.reads("math", "plot", largeFloor)
		for _, fill := range []string{"trigger", "ref", "math", "dec-data"} {
			s.reads("badge-ink", fill, textFloor) // T, R1, M, B
		}
		dimPair := Skins[s.i].CVD && s.mode() == "Dark room" // see blindDarkTrace
		for _, c := range touchChannels {
			ink, trace := textFloor, largeFloor
			if dimPair {
				ink, trace = largeFloor, blindDarkTrace
			}
			s.reads("ink-"+c, c, ink)
			s.reads(c, "plot", trace)
			s.reads("axis-"+c, "plot", textFloor)
			for _, ground := range []string{"dock", "drawer"} {
				s.reads("text-"+c, ground, textFloor)
				if on, off := contrast(s.tok("text-"+c), s.tok(ground)), contrast(s.tok("off-"+c), s.tok(ground)); on < 1.25*off {
					t.Errorf("%s: channel %s off (%.2f) stands out from the %s almost like on (%.2f)", Skins[s.i].Name, c, off, ground, on)
				}
			}
		}
		// a stale value and an off thing are seen to be so
		for _, ground := range []string{"dock", "drawer"} {
			now, stale, off := contrast(s.tok("fg"), s.tok(ground)), contrast(s.tok("stale"), s.tok(ground)), contrast(s.tok("off"), s.tok(ground))
			if now < 1.25*stale || stale < 1.25*off {
				t.Errorf("%s: on the %s a value has contrast %.2f, a stale one %.2f, Off %.2f: too close", Skins[s.i].Name, ground, now, stale, off)
			}
		}
	})
}

// blindDarkTrace is the least contrast of a trace in Dark room's colour-blind
// variants. Seven colours 15 apart to all three sights do not fit between 3:1
// on the plot and the mode's limit of luminance: with traces at 3:1 the best
// set found has its closest pair 14.2 apart. The distance is a floor of
// REQ-DSO-409, the trace's contrast is not, so channels 3 and 4 give way. Their
// numbers stand on dock and drawer in text-c3 and text-c4, which are lighter.
const blindDarkTrace = 2.55

// outshone are the skins whose chosen fill is lighter than their dimmest
// trace, and why. It is never lighter than the brightest one.
// TRLC-LINKS: REQ-DSO-409
func outshone(s *Skin) bool {
	leafContrast := s.Name == "contrast"               // section 11 fixes its fill
	blindDark := s.CVD && Modes[s.Mode] == "Dark room" // its dimmest trace is below 3:1 (blindDarkTrace), the fill may not be
	return leafContrast || blindDark
}

// The chrome is never brighter than the signal. On a dark ground its fills
// have no more luminance than the dimmest trace; on a light one, where every
// colour is darker than the ground, they are less colourful than the least
// colourful trace.
// TRLC-LINKS: REQ-DSO-409
func TestTouchChromeDoesNotOutshineTheSignal(t *testing.T) {
	fills := []string{"chosen", "action", "dock", "drawer", "head", "danger-bg", "trig-level"}
	eachTouchSkin(t, func(s touchSkin) {
		measure, what := luminance, "luminance"
		if s.mode() == "Day" {
			measure, what = chroma, "chroma"
		}
		for _, on := range []func(RGB) RGB{func(c RGB) RGB { return c }, on565} {
			least, most := math.Inf(1), 0.0
			for _, c := range touchChannels {
				v := measure(on(s.tok(c)))
				least, most = min(least, v), max(most, v)
			}
			for _, f := range fills {
				v, limit := measure(on(s.tok(f))), least
				if f == "chosen" && outshone(&Skins[s.i]) {
					if limit = most; v <= least {
						t.Errorf("%s: the chosen fill needs no exception any more", Skins[s.i].Name)
					}
				}
				if v > limit {
					t.Errorf("%s: %s has %s %.3f, a trace %.3f", Skins[s.i].Name, f, what, v, limit)
				}
			}
		}
		if s.mode() != "Day" { // "muted: 26 to 60 % of the foreground's luminance"
			if part := luminance(s.tok("chosen")) / luminance(s.tok("fg")); part < 0.255 || part > 0.61 {
				t.Errorf("%s: the chosen fill has %.0f %% of the foreground's luminance", Skins[s.i].Name, 100*part)
			}
		}
	})
}

// hardwareTraces are the colours in which the SDS800X HD's FPGA draws channels
// 1 to 4: yellow, magenta, cyan and green (spec 07, 7.1). The spec has the
// names only; the values are this design's and have not been measured on a
// unit. In every skin whose traces the hardware draws (Skin.OwnTraces false)
// the touch layout's c1 to c4 are these.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-409
func hardwareTraces() [4]RGB {
	return [4]RGB{{0xf5, 0xd9, 0x0a}, {0xf0, 0x6c, 0xc4}, {0x35, 0xc8, 0xe8}, {0x5f, 0xd3, 0x5f}}
}

// Where the hardware draws the traces the channels have its colours; and in
// every mode a channel has one colour whatever the scheme.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-409
func TestTouchChannelColours(t *testing.T) {
	hw, owned := hardwareTraces(), 0
	eachTouchSkin(t, func(s touchSkin) {
		sk := &Skins[s.i]
		leaf := touchSkin{t, SkinOf(0, sk.Mode, sk.CVD)}
		for n, c := range touchChannels {
			if got := s.tok(c); got != leaf.tok(c) {
				t.Errorf("%s: %s is %v, in Leaf %v", sk.Name, c, got, leaf.tok(c))
			} else if !sk.OwnTraces() && got != hw[n] {
				t.Errorf("%s: %s is %v, the hardware draws %v", sk.Name, c, got, hw[n])
			}
		}
		if !sk.OwnTraces() {
			owned++
		}
	})
	if owned != 10 {
		t.Errorf("%d skins have the hardware's traces, want 10", owned)
	}
}

// One accent with one job, and a channel's colour means the channel: what
// marks the selection is the accent, the run state is neutral, and no mark,
// word or other trace has a channel's colour.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-409
func TestTouchColoursMeanOneThing(t *testing.T) {
	same := map[string]string{
		"cursor": "accent", "focus": "accent", "fft-cursor": "accent", "cursor-badge": "accent",
		"run": "fg", "stop": "fg", "pending": "fg", "dec-bad": "err", "danger-fg": "err-text", "warn": "err-text",
	}
	eachTouchSkin(t, func(s touchSkin) {
		for a, b := range same {
			if s.tok(a) != s.tok(b) {
				t.Errorf("%s: %s is %v, %s %v", Skins[s.i].Name, a, s.tok(a), b, s.tok(b))
			}
		}
		for _, c := range touchChannels {
			for _, other := range []string{"dec-data", "math", "ref", "err-text"} {
				s.apart(other, c, "full", 8)
			}
			s.apart("chosen", c, "full", 7.5) // Leaf Day's, as designed
		}
	})
}

// Dark room's touch colours stay dim, as TestDarkRoomIsDim has it for the
// skins, on an RGB565 display too.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-409
func TestTouchDarkRoomIsDim(t *testing.T) {
	limit := luminance(Tokens["text"]) / 2
	eachTouchSkin(t, func(s touchSkin) {
		if s.mode() != "Dark room" {
			return
		}
		for _, name := range TouchTokenNames {
			c := s.tok(name)
			if l := max(luminance(c), luminance(on565(c))); l > limit {
				t.Errorf("%s: %s has luminance %.3f, %.3f at most", Skins[s.i].Name, name, l, limit)
			}
		}
	})
}

// The five skins that the design gives values for have them (section 11).
// TRLC-LINKS: REQ-DSO-409
func TestTouchKeepsTheDesignedValues(t *testing.T) {
	names := strings.Fields("chosen chosen-ink action err-text err trigger trig-level accent accent-ink ref")
	for skin, values := range map[string]string{
		"night":        "7c92a8 060b11 2c3e4c ff7468 fe0c18 ce902a 7a5520 eef2ff 060b11 aebccb",
		"day":          "44627f ffffff c3d0db b80008 ea0008 681400 b08a80 10204a ffffff 66737f",
		"contrast":     "b8cfe4 000000 2e3a44 ff7c68 fe0c18 ce902a a3672a ffffff 000000 c8d4e0",
		"birch-night":  "b08d57 15100c 46382a ff7c70 fe0c18 ce902a 6a4b1c f4eef6 211c18 c4b9a8",
		"copper-night": "c27c4c 120c08 44464e ff8478 fe0c18 ce902a 7a5520 eef2ff 0a0a0a aeb4bd",
	} {
		s := touchSkin{t, SkinIndex(skin)}
		for i, want := range strings.Fields(values) {
			if c := s.tok(names[i]); fmt.Sprintf("%02x%02x%02x", c.R, c.G, c.B) != want {
				t.Errorf("%s: %s is %02x%02x%02x, the design has %s", skin, names[i], c.R, c.G, c.B, want)
			}
		}
	}
	day := touchSkin{t, SkinIndex("day")}
	for name, want := range map[string]RGB{
		"c1": {0x8a, 0x6a, 0x00}, "c2": {0xb0, 0x12, 0x8c}, "c3": {0x00, 0x7a, 0xa0}, "c4": {0x1f, 0x7a, 0x2a},
		"dec-data": {0x0a, 0x5c, 0xc0}, "slot-empty": {0x7b, 0x89, 0x97},
	} {
		if got := day.tok(name); got != want {
			t.Errorf("day: %s is %v, the design has %v", name, got, want)
		}
	}
}

// TouchColour takes the touch layer first, the skin next, and has no colour
// for what neither knows; it allocates nothing.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-409
func TestTouchColour(t *testing.T) {
	if !slices.IsSorted(TouchTokenNames) || len(slices.Compact(slices.Clone(TouchTokenNames))) != len(TouchTokenNames) {
		t.Fatal("TouchTokenNames are not sorted, or one is there twice: a search misses some")
	}
	if len(touchColours) != len(Skins) {
		t.Fatalf("touch colours for %d skins of %d", len(touchColours), len(Skins))
	}
	for i := range Skins {
		if len(touchColours[i]) != 3*len(TouchTokenNames) {
			t.Fatalf("%s: %d bytes for %d tokens", Skins[i].Name, len(touchColours[i]), len(TouchTokenNames))
		}
		for _, name := range TokenNames { // what the touch layer leaves alone is the skin's
			want, _ := Skins[i].Colour(name)
			got, ok := TouchColour(i, name)
			if !ok || (got != want && !slices.Contains(TouchTokenNames, name)) {
				t.Errorf("%s: %s is %v %v, the skin has %v", Skins[i].Name, name, got, ok, want)
			}
		}
		if _, ok := TouchColour(i, "no such token"); ok {
			t.Errorf("%s: a colour for a token there is not", Skins[i].Name)
		}
	}
	for _, i := range []int{-1, len(Skins), math.MaxInt, math.MinInt} {
		if c, ok := TouchColour(i, "accent"); ok || c != (RGB{}) {
			t.Errorf("skin %d has a colour", i)
		}
	}
	if n := testing.AllocsPerRun(100, func() {
		_, _ = TouchColour(39, "chosen")
		_, _ = TouchColour(0, "grid")
		_, _ = TouchColour(0, "no such token")
	}); n != 0 {
		t.Errorf("a look at a colour allocates %.0f times", n)
	}
}

// The small scopes' palette has nothing of the touch layout.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-409
func TestTouchLeavesTheSkinsAlone(t *testing.T) {
	css, err := fs.ReadFile(CSS, "tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	for name := range strings.FieldsSeq("chosen chosen-ink action err-text dock drawer stale off text-c1 ink-c1 off-c1 axis-c3") {
		if _, ok := Tokens[name]; ok {
			t.Errorf("the skins have %s", name)
		}
		if bytes.Contains(css, []byte("--"+name+":")) {
			t.Errorf("tokens.css has --%s", name)
		}
		if !slices.Contains(TouchTokenNames, name) {
			t.Errorf("the touch layout has no %s", name)
		}
	}
	if c, _ := Skins[0].Colour("c3"); c != (RGB{0x4f, 0xa8, 0xff}) {
		t.Errorf("Leaf Night's channel 3 is %v in the skins", c)
	}
}

// generate runs gen_tokens.go on tokens.json as edit leaves it, in a folder of
// its own, which it returns.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-409
func generate(t *testing.T, edit func(top, touch map[string]any)) (dir string, out []byte, err error) {
	t.Helper()
	raw, err := os.ReadFile("tokens.json")
	if err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		var top map[string]any
		if err := json.Unmarshal(raw, &top); err != nil {
			t.Fatal(err)
		}
		touch, ok := top["touch"].(map[string]any)
		if !ok {
			t.Fatal("tokens.json has no touch part")
		}
		edit(top, touch)
		if raw, err = json.Marshal(top); err != nil {
			t.Fatal(err)
		}
	}
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tokens.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	gen, err := filepath.Abs("gen_tokens.go")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "go", "run", gen)
	cmd.Dir = dir
	out, err = cmd.CombinedOutput()
	return dir, out, err
}

// generated are the generator's files, compared byte for byte.
var generated = []string{"palette_gen.go", "tokens.css", "touch_gen.go"}

// The generated files are what tokens.json gives now, and the small scopes'
// two are the same without its touch part.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-409
func TestGeneratedFilesAreCurrent(t *testing.T) {
	same := func(dir string, files []string) {
		t.Helper()
		for _, f := range files {
			want, err := os.ReadFile(filepath.Join(dir, f))
			if err != nil {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(f); err != nil || !bytes.Equal(got, want) {
				t.Errorf("%s is not what gen_tokens.go writes (%v): run go generate ./design", f, err)
			}
		}
	}
	dir, out, err := generate(t, nil)
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	same(dir, generated)
	dir, out, err = generate(t, func(top, _ map[string]any) { delete(top, "touch") })
	if err != nil {
		t.Fatalf("without the touch part: %v: %s", err, out)
	}
	same(dir, generated[:2])
}

// What is misspelt in the touch part stops the generator, which names it.
// TRLC-LINKS: REQ-DSO-409
func TestGeneratorRefusesTouchMistakes(t *testing.T) {
	part := func(m map[string]any, keys ...string) map[string]any {
		for _, k := range keys {
			next, ok := m[k].(map[string]any)
			if !ok {
				t.Fatalf("the touch part has no %q", k)
			}
			m = next
		}
		return m
	}
	for _, c := range []struct {
		name, says string
		edit       func(touch map[string]any)
	}{
		{"token-for-all", `"chsen"`, func(m map[string]any) { part(m, "tokens")["chsen"] = "#112233" }},
		{"token-of-a-scheme", `"triger"`, func(m map[string]any) { part(m, "schemes", "birch")["triger"] = "#112233" }},
		{"token-of-a-skin", `"acccent"`, func(m map[string]any) { part(m, "skins", "day")["acccent"] = "#112233" }},
		{"scheme", `"brich"`, func(m map[string]any) { part(m, "schemes")["brich"] = map[string]any{"err": "#112233"} }},
		{"skin", `"birch-nihgt"`, func(m map[string]any) { part(m, "skins")["birch-nihgt"] = map[string]any{"err": "#112233"} }},
		{"skin-with-its-scheme-spelt-out", `"leaf-night"`, func(m map[string]any) { part(m, "skins")["leaf-night"] = map[string]any{"err": "#112233"} }},
		{"new-without-a-value", `"chosen"`, func(m map[string]any) { delete(part(m, "tokens"), "chosen") }},
		{"new-but-old", `"fg"`, func(m map[string]any) { part(m, "new")["fg"] = "text" }},
		{"colour-too-short", `"#12345"`, func(m map[string]any) { part(m, "tokens")["err"] = "#12345" }},
		{"colour-too-long", `"#1234567"`, func(m map[string]any) { part(m, "tokens")["err"] = "#1234567" }},
		{"colour-with-a-letter", `"#12345g"`, func(m map[string]any) { part(m, "tokens")["err"] = "#12345g" }},
		{"no-value", `""`, func(m map[string]any) { part(m, "tokens")["err"] = "" }},
		{"name-of-no-token", `"acent"`, func(m map[string]any) { part(m, "tokens")["focus"] = "acent" }},
		{"names-in-a-circle", `is no colour`, func(m map[string]any) {
			part(m, "tokens")["focus"] = "cursor"
			part(m, "tokens")["cursor"] = "focus"
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, out, err := generate(t, func(_, touch map[string]any) { c.edit(touch) })
			if err == nil || !strings.Contains(string(out), c.says) {
				t.Errorf("the generator says %q (%v), want an error with %s", out, err, c.says)
			}
			if _, err := os.Stat(filepath.Join(dir, "touch_gen.go")); err == nil {
				t.Error("it wrote touch_gen.go all the same")
			}
		})
	}
}
