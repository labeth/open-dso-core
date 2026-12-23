// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"flag"
	"image"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// hdShots is where the pictures for a reader's eye go.
var hdShots = flag.String("hd-shots", "", "a folder for the touch layout's pictures")

// hdShoot keeps a picture for a reader's eye, when asked to.
// TRLC-LINKS: REQ-DSO-401
func hdShoot(t *testing.T, name string, sf Canvas) {
	t.Helper()
	if *hdShots == "" {
		return
	}
	if err := os.WriteFile(filepath.Join(*hdShots, name+".png"), EncodePNG(sf), 0o600); err != nil {
		t.Fatal(err)
	}
}

// hdSeeTexts gathers the texts that draw draws.
// TRLC-LINKS: REQ-DSO-401
func hdSeeTexts(draw func()) (runs []hdTextRun) {
	hdTextSeen = func(r hdTextRun) { runs = append(runs, r) }
	defer func() { hdTextSeen = nil }()
	draw()
	return runs
}

// Every typeface has every face with every rune, its capitals no smaller than
// the smallest text allowed, its digits all as wide as each other.
// TRLC-LINKS: REQ-DSO-324, REQ-DSO-401, REQ-DSO-410
func TestHDFacesAreWhole(t *testing.T) {
	if len(hdWordFaces) != len(design.Typefaces) {
		t.Fatalf("%d typefaces, the design has %d", len(hdWordFaces), len(design.Typefaces))
	}
	sf := NewImage32(&Metrics1024x600, hal.XRGB8888)
	runes := map[hdFace]string{}
	for face := range hdWordFaces {
		p := hdPenOn(sf, face)
		for f := range hdFaces {
			ft := p.font(f)
			name := design.Typefaces[face].Name + " " + strconv.Itoa(int(f))
			if ft.cap < 10 {
				t.Errorf("%s: a capital is %d px, 10 at least", name, ft.cap)
			}
			var all strings.Builder
			for i := range ft.glyphs {
				g := &ft.glyphs[i]
				all.WriteRune(g.r)
				if ft.glyph(g.r) != g {
					t.Errorf("%s: %q is there twice or not found", name, g.r)
				}
				if int(g.off)+int(g.w)*int(g.h) > len(hdFontData) {
					t.Fatalf("%s: %q lies behind the data", name, g.r)
				}
				if g.r >= '0' && g.r <= '9' && g.adv != ft.glyph('0').adv {
					t.Errorf("%s: %q is %d wide, 0 is %d", name, g.r, g.adv, ft.glyph('0').adv)
				}
			}
			has := all.String()
			if f < hdWords {
				if runes[0] == "" {
					runes[0] = has
				}
				if has != runes[0] {
					t.Errorf("%s has other runes than the first face", name)
				}
			}
			for _, r := range "0123456789.−–+: ABCDEFRWNx…" {
				if f >= hdWords && !strings.ContainsRune(has, r) {
					t.Errorf("%s has no %q", name, r)
				}
			}
		}
	}
	for r := rune(32); r < 127; r++ {
		if !strings.ContainsRune(runes[0], r) {
			t.Errorf("no %q", r)
		}
	}
}

// The other typefaces' words take no more room than the first one's, over the
// layout's own words: what fits in one fits in all.
// TRLC-LINKS: REQ-DSO-324
func TestHDTypefacesAreAsNarrow(t *testing.T) {
	words := strings.Split("Scope Bus FFT Measure Mask|Running|Stopped|Waiting|Record held|Edge, Auto|Pulse width, Normal|Setup/hold, Normal|Delay +235 µs|Undo|Tools|Tap to switch on|not periodic|Level stops at 15.0 V|The range ends there|Clipped|Peak-peak", "|")
	for f := range hdWords {
		std := hdPenOn(nil, 0)
		all := 0
		for _, w := range words {
			all += std.width(f, w)
		}
		for face := range hdWordFaces {
			p := hdPenOn(nil, face)
			n := 0
			for _, w := range words {
				n += p.width(f, w)
			}
			if n > all {
				t.Errorf("%s, face %d: the words are %d px, in the first typeface %d", design.Typefaces[face].Name, f, n, all)
			}
		}
	}
}

// A text stays in its room whatever the room is: whole, closer together, or
// cut with "…"; and it is whole whenever it fits.
// TRLC-LINKS: REQ-DSO-401
func TestHDTextStaysInItsRoom(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	runes := []rune("abcghjWMQ@%—…µΩ −0123456789.,I²C")
	const ink = Color(0xffffffff)
	for range 4000 {
		sf := NewImage32(&Metrics{W: 260, H: 40}, hal.XRGB8888)
		p := hdPenOn(sf, rng.Intn(len(hdWordFaces)))
		letters := make([]rune, rng.Intn(20))
		for i := range letters {
			letters[i] = runes[rng.Intn(len(runes))]
		}
		s := string(letters)
		f, room, at := hdFace(rng.Intn(int(hdFaces))), rng.Intn(220), rng.Intn(3)
		runs := hdSeeTexts(func() {
			switch at {
			case 0:
				p.text(20, 30, room, f, ink, s)
			case 1:
				p.right(20+room, 30, room, f, ink, s)
			case 2:
				p.mid(20+room/2, 30, room, f, ink, s)
			}
		})
		if s == "" || room == 0 {
			if len(runs) != 0 {
				t.Fatalf("%q in %d px is drawn", s, room)
			}
			continue
		}
		r := runs[0]
		if r.Room != image.Rect(20, 30-p.font(f).cap, 20+room, 31) {
			t.Fatalf("%q: room %v of %d px", s, r.Room, room)
		}
		if r.Cut != (r.Need-room > closer(len([]rune(s)), r.Need)) {
			t.Fatalf("%q needs %d, has %d: cut %v", s, r.Need, room, r.Cut)
		}
		if room < int(p.font(f).glyph(hdEllipsis).adv) {
			continue // not even "…" fits
		}
		for y := range 40 { // a glyph may lean a pixel or two out of its own advance
			for x := range 260 {
				if (x < 18 || x >= 20+room+2) && sf.At(x, y) != 0xff000000 {
					t.Fatalf("%q in %d px (at %d, face %d) leaves its room at %d", s, room, at, f, x)
				}
			}
		}
	}
}

// What stands on the plot has a line around it in the plot's colour, a pixel
// wide, and no backing: every pixel it changes is of a letter or next to one.
// TRLC-LINKS: REQ-DSO-411
func TestHDTextOnThePlotHasNoBacking(t *testing.T) {
	const ink, plot, trace = Color(0xffffffff), Color(0xff060b11), Color(0xff00ff00)
	for _, ground := range []Color{Transparent, trace} {
		for f := range hdFaces {
			sf := NewImage32(&Metrics{W: 300, H: 60}, hal.ARGB8888)
			sf.Fill(ground)
			pen := hdPenOn(sf, 0)
			p := pen.on(plot)
			p.text(10, 40, 280, f, ink, "−12.5 mV, T8")
			bare := NewImage32(&Metrics{W: 300, H: 60}, hal.XRGB8888)
			q := hdPenOn(bare, 0)
			q.text(10, 40, 280, f, ink, "−12.5 mV, T8")
			letter := func(x, y int) bool { return bare.At(x, y) != 0xff000000 }
			kept := 0
			for y := range 60 {
				for x := range 300 {
					near := false
					for j := -1; j <= 1; j++ {
						for i := -1; i <= 1; i++ {
							near = near || letter(x+i, y+j)
						}
					}
					switch c := sf.At(x, y); {
					case !near && c != ground:
						t.Fatalf("face %d: a pixel at %d,%d is changed, no letter is near", f, x, y)
					case c == ground && letter(x, y) && bare.At(x, y) == 0xffffffff:
						t.Fatalf("face %d: a pixel of a letter is missing at %d,%d", f, x, y)
					case c == ground && y > 28 && y < 40 && x > 10 && x < 100:
						kept++
					case c>>24 != 0xff && c != Transparent:
						t.Fatalf("face %d: a pixel at %d,%d is half transparent: %08x", f, x, y, c)
					}
				}
			}
			if kept < 100 {
				t.Errorf("face %d: only %d pixels between the letters keep the trace", f, kept)
			}
		}
	}
}

// How a value is written, at the edges.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-410
func TestHDValuesAreWritten(t *testing.T) {
	nan := math.NaN()
	for _, c := range []struct {
		v      float64
		unit   string
		why    string
		digits int
		want   string
	}{
		{0, "V", "", 4, "0.000 V"},
		{math.Copysign(0, -1), "V", "", 3, "0.00 V"},
		{0, "s", "", 3, "0 s"},
		{0, "Hz", "", 1, "0 Hz"},
		{-.3854, "V", "", 4, "−385.4 mV"},
		{99990, "Hz", "", 4, "99.99 kHz"},
		{99999, "Hz", "", 4, "100.0 kHz"},
		{999.96, "Hz", "", 4, "1.000 kHz"},
		{999.94, "Hz", "", 4, "999.9 Hz"},
		{999.5, "V", "", 3, "1.00 kV"},
		{5e-6, "s", "", 3, "5.00 µs"},
		{.05, "s", "", 3, "50.0 ms"},
		{2.35e-4, "s", "", 3, "235 µs"},
		{1.5e-13, "s", "", 3, "0.150 ps"},
		{4e-15, "s", "", 3, "0.00400 ps"},
		{2.5e12, "Hz", "", 3, "2500 GHz"},
		{nan, "Hz", "not periodic", 4, "– Hz"},
		{12, "Hz", "not periodic", 4, "– Hz"},
		{nan, "Hz", "", 4, "– Hz"},
		{math.Inf(1), "", "", 4, "–"},
		{36.21, "%", "", 4, "36.21 %"},
		{100, "%", "", 4, "100.0 %"},
		{.04, "%", "", 4, "0.040 %"},
		{.0004, "%", "", 4, "0 %"},
		{-.0004, "%", "", 4, "0 %"},
		{-.9996, "%", "", 3, "−1.00 %"},
		{-61.24, "dBV", "", 4, "−61.24 dBV"},
		{123456, "", "", 9, "123456"},
		{123456, "", "", 5, "123456"},
		{0, "", "", 5, "0"},
		{10, "×", "", 3, "10×"},
		{2.5, "×", "", 2, "2.5×"},
		{.18, "div", "", 2, "0.2 div"},
		{.18, "div", "", 3, "0.18 div"},
		{.0123, "V²", "", 4, "12300 mV²"},
		{12.3, "V²", "", 3, "12.3 V²"},
		{5e8, "S/s", "", 4, "500.0 MS/s"},
		{2.5e5, "S", "", 3, "250 kS"},
	} {
		v := touchui.Value{V: c.v, Unit: c.unit, Why: c.why, Digits: 9}
		if got := string(appendHDValue(nil, &v, c.digits)); got != c.want {
			t.Errorf("%g %q, %d digits: %q, want %q", c.v, c.unit, c.digits, got, c.want)
		}
	}
}

// Any value is written with the digits asked for, close to what it is, with
// a real minus, and never as minus zero.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-410
func TestHDValuesAreTrue(t *testing.T) {
	scale := map[string]float64{"p": 1e-12, "n": 1e-9, "µ": 1e-6, "m": 1e-3, "": 1, "k": 1e3, "M": 1e6, "G": 1e9}
	rng := rand.New(rand.NewSource(2))
	for range 200000 {
		x := (rng.Float64()*2 - 1) * math.Pow(10, float64(rng.Intn(23)-11))
		if rng.Intn(4) == 0 { // near a decade
			x = math.Copysign(math.Pow(10, float64(rng.Intn(20)-10))*(1+(rng.Float64()-.5)*1e-3), x)
		}
		digits := 1 + rng.Intn(6)
		v := touchui.Value{V: x, Unit: "V"}
		got := string(appendHDValue(nil, &v, digits))
		num, unit := hdSplit(got)
		if strings.Contains(num, "-") || !strings.HasSuffix(unit, "V") {
			t.Fatalf("%g: %q", x, got)
		}
		y, err := strconv.ParseFloat(strings.Replace(num, "−", "-", 1), 64)
		if err != nil {
			t.Fatalf("%g: %q", x, got)
		}
		y *= scale[strings.TrimSuffix(unit, "V")]
		if math.Abs(y-x) > .5001*math.Pow(10, math.Floor(math.Log10(math.Abs(x)))+1-float64(digits)) {
			t.Fatalf("%g with %d digits is written %q", x, digits, got)
		}
		if y == 0 || strings.HasPrefix(num, "−") != (x < 0) {
			t.Fatalf("%g is written %q", x, got)
		}
		n := len(strings.TrimLeft(strings.NewReplacer("−", "", ".", "").Replace(num), "0"))
		if a := math.Abs(x); n != digits && a >= 1e-12 && a < 9e11 && (n != 3 || digits > 2) && (n != 2 || digits > 1) {
			t.Fatalf("%g with %d digits is written %q", x, digits, got)
		}
	}
}

// A reading below what the channel's scale tells is 0 in the scale's unit.
// TRLC-LINKS: REQ-DSO-403
func TestHDReadingBelowTheScaleIsZero(t *testing.T) {
	var w touchui.View
	for _, c := range []struct {
		id          string
		scale, v    float64
		unit, wants string
	}{
		{"meas.1.mean", 5, .0031, "V", "0.000 V"},
		{"meas.1.mean", 5, -.0031, "V", "0.000 V"},
		{"meas.1.mean", 5, .0051, "V", "5.100 mV"},
		{"meas.2.mean", .02, -3e-6, "V", "0.000 mV"},
		{"meas.4.rms", .0005, 3e-7, "V", "0.000 µV"},
		{"meas.3.freq", 5, .0031, "Hz", "3.100 mHz"},
		{"meas.3.mean", 0, 1e-9, "V", "1.000 nV"}, // no scale is known
		{"meas.5.mean", 5, 1e-9, "V", "1.000 nV"},
		{"math.pkpk", 5, 1e-9, "V", "1.000 nV"},
	} {
		for ch := range w.Channels {
			w.Channels[ch].Scale.V = c.scale
		}
		v := touchui.Value{ID: c.id, V: c.v, Unit: c.unit}
		if got := string(appendHDReading(nil, &w, &v, 4)); got != c.wants {
			t.Errorf("%s %g on %g V/div: %q, want %q", c.id, c.v, c.scale, got, c.wants)
		}
	}
}

// Unit and figures stand together, and a value without room is rounded and
// never cut.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-410
func TestHDValueIsRoundedNotCut(t *testing.T) {
	sf := NewImage32(&Metrics{W: 400, H: 40}, hal.XRGB8888)
	p := hdPenOn(sf, 0)
	l := hdValueLook{num: hdNum18, unit: hdSans10, ink: 0xffffffff, dim: 0xff888888}
	var w touchui.View
	v := touchui.Value{V: -.385412, Unit: "V", Digits: 6}
	last := ""
	for room := 200; room >= 81; room-- {
		s := string(p.appendFit(nil, &w, &v, 6, room, &l))
		if s != last {
			t.Logf("%d px: %s", room, s)
		}
		last = s
		if p.valueWidth(&l, s) > room {
			t.Fatalf("%q needs %d, has %d", s, p.valueWidth(&l, s), room)
		}
		runs := hdSeeTexts(func() { p.valueRight(300, 30, room, &l, s) })
		if len(runs) != 2 || runs[0].Cut || runs[1].Cut || runs[1].Room.Min.X-runs[0].Room.Max.X != hdUnitGap {
			t.Fatalf("%q in %d px: %+v", s, room, runs)
		}
	}
	if last != "−385 mV" {
		t.Errorf("in 81 px it is %q", last)
	}
}

// Text allocates nothing.
// TRLC-LINKS: REQ-DSO-416
func TestHDTextAllocatesNothing(t *testing.T) {
	sf := NewImage32(&Metrics1024x600, hal.ARGB8888)
	var w touchui.View
	v := touchui.Value{ID: "meas.1.freq", V: 99987, Unit: "Hz", Digits: 5}
	var room [64]byte
	if n := testing.AllocsPerRun(50, func() {
		pen := hdPenOn(sf, 2)
		p := pen.on(0xff000000)
		l := hdValueLook{num: hdNum18, unit: hdSans10, ink: 0xffffffff, dim: 0xff888888}
		p.valueRight(300, 100, 112, &l, bstr(p.appendFit(room[:0], &w, &v, 5, 112, &l)))
		p.mid(500, 200, 80, hdSans10, 0xffffffff, "Tap to switch on")
		p.icon("edge.fall", 40, 40, 0xffffffff)
		p.icon("pulse.fall", 80, 40, 0xffffffff)
		p.knob(300, 300, hdTurnV, 0xffffffff, 0xff000000)
		p.tag(300, 400, hdUp, 24, 28, 0xffffffff)
	}); n != 0 {
		t.Errorf("%.0f allocations", n)
	}
}

// Every icon lies in its box, a picture of its own; a type's falling side is
// its rising one upside down.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func TestHDIcons(t *testing.T) {
	seen := map[string]string{}
	for name := range hdIcons {
		for _, s := range []string{name, name + ".fall"} {
			sf := NewImage32(&Metrics{W: hdIconW + 20, H: hdIconH + 20}, hal.XRGB8888)
			p := hdPenOn(sf, 0)
			if !p.icon(s, 10, 10, 0xffffffff) {
				if strings.Count(s, ".") < 2 {
					t.Errorf("no icon %q", s)
				}
				continue
			}
			for y := range hdIconH + 20 {
				for x := range hdIconW + 20 {
					if !image.Pt(x, y).In(image.Rect(10, 10, 10+hdIconW, 10+hdIconH)) && sf.At(x, y) != 0xff000000 {
						t.Fatalf("%s leaves its box at %d,%d", s, x-10, y-10)
					}
				}
			}
			if s == name {
				if other, ok := seen[string(sf.Pix)]; ok {
					t.Errorf("%s looks like %s", s, other)
				}
				seen[string(sf.Pix)] = s
			}
		}
	}
	p := hdPenOn(NewImage32(&Metrics{W: 40, H: 40}, hal.XRGB8888), 0)
	if p.icon("no such icon", 0, 0, 0xffffffff) {
		t.Error("an icon there is not is drawn")
	}
}

// The sheet of faces, icons and marks, for a reader's eye.
// TRLC-LINKS: REQ-DSO-324, REQ-DSO-401
func TestHDTextSheet(t *testing.T) {
	sf := NewImage32(&Metrics{W: 1024, H: 860}, hal.XRGB8888)
	sf.Fill(0xff17212b)
	const ink = Color(0xffe4edf6)
	for face := range hdWordFaces {
		p := hdPenOn(sf, face)
		y := 24 + face*110
		p.text(8, y, 150, hdSans14B, ink, design.Typefaces[face].Label)
		p.text(170, y, 850, hdSans10, ink, "Scope Bus FFT Measure Mask  Edge, Auto  Tap to switch on  Setup/hold, Normal  Delay −235 µs  I²C ±Ω∞≤≥≈ →←↑↓ … 0123456789")
		p.text(170, y+22, 850, hdSans10B, ink, "CH2 position  Level stops at 15.0 V  B − A  T 1 2 3 4 R1 M")
		p.text(170, y+46, 850, hdSans12, ink, "24xx EEPROM, write A5 5A at 0x0020  Connect a probe to channel 1, then")
		p.text(170, y+70, 850, hdSans12B, ink, "Running Stopped Waiting Busy Clipped  Peak-peak 1.234 V")
	}
	p := hdPenOn(sf, 0)
	for i := hdWords; i < hdFaces; i++ {
		x := 8 + int(i-hdWords)*170
		p.text(x, 590, 165, i, ink, "−385.4kMµ")
		p.text(x, 620, 165, i, ink, "0123456789")
	}
	names := strings.Fields("scope bus fft measure mask zoom cursors display focus math reference xy auto picture setups lock tools system undo redo leave delete close back edge edge.rise edge.fall pulse pulse.fall slope slope.fall interval interval.fall dropout runt runt.fall window pattern qualified nth_edge delay setup_hold video")
	for i, n := range names {
		p.icon(n, 8+i%32*32, 640+i/32*26, ink)
	}
	for i, tn := range []hdTurn{hdTurnV, hdTurnH, hdTurnA} {
		p.knob(30+i*50, 720, tn, ink, 0xff17212b)
	}
	for i := range hdLeft + 1 {
		q := p.on(0xffff0000)
		q.tag(250+int(i)*60, 720, i, 24, 28, 0xff35c8e8)
		p.triangle(500+int(i)*30, 720, 8, i, ink)
		p.gripBars(960+int(i)*14, 780, i%2 == 0, ink)
		p.chevron(640+int(i)*30, 720, 6, i, ink)
	}
	x := p.chip(780, 720, "1", 0xfff5d90a, 0xff10141b)
	p.chip(x+6, 720, "R1", 0xffaebccb, 0xff10141b)
	p.cutBox(860, 700, 64, 49, 9, 0xff7c92a8)
	hdShoot(t, "text_sheet", sf)
}
