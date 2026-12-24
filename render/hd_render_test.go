// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"math/rand"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// hdSeen is a picture and what was written on it.
type hdSeen struct {
	sf    *render.Image32
	runs  []render.HDTextRun
	marks []render.HDMark
	fr    touchui.Frame
	hd    *render.HD
}

// hdSee draws v and gathers its texts and marks.
// TRLC-LINKS: REQ-DSO-401
func hdSee(v *touchui.View, f *sample.Frame, format hal.PixelFormat) hdSeen {
	s := hdSeen{sf: render.NewImage32(&render.Metrics1024x600, format), fr: touchui.LayoutOf(v.State), hd: &render.HD{}}
	s.runs, s.marks = render.HDSee(func() { s.hd.RenderHD(s.sf, f, v, false) })
	return s
}

// text reports a text of the picture that begins so within r.
// TRLC-LINKS: REQ-DSO-401
func (s *hdSeen) text(r image.Rectangle, want string) bool {
	return slices.ContainsFunc(s.runs, func(t render.HDTextRun) bool {
		return strings.HasPrefix(t.S, want) && t.Ink.In(r)
	})
}

// in is what is written in r, from the left to the right of each line.
// TRLC-LINKS: REQ-DSO-401
func (s *hdSeen) in(r image.Rectangle) string {
	var l []render.HDTextRun
	for _, t := range s.runs {
		if t.Ink.Overlaps(r) {
			l = append(l, t)
		}
	}
	slices.SortStableFunc(l, func(a, b render.HDTextRun) int {
		if d := a.Room.Max.Y - b.Room.Max.Y; d < -6 || d > 6 {
			return d
		}
		return a.Ink.Min.X - b.Ink.Min.X
	})
	var b strings.Builder
	for _, t := range l {
		b.WriteString(t.S + "|")
	}
	return b.String()
}

// mark is the first mark of a kind.
// TRLC-LINKS: REQ-DSO-401
func (s *hdSeen) mark(kind string) image.Rectangle {
	for _, m := range s.marks {
		if m.Kind == kind {
			return m.R
		}
	}
	return image.Rectangle{}
}

// faults lists what is wrong with a picture's texts: one that is cut, that
// leaves its room or the screen, that lies on another or under a sign.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-410, REQ-DSO-411
func (s *hdSeen) faults() (out []string) {
	screen := image.Rect(0, 0, 1024, 600)
	say := func(format string, a ...any) { out = append(out, fmt.Sprintf(format, a...)) }
	var tags []image.Rectangle
	for _, m := range s.marks {
		if m.Kind == "tag" || m.Kind == "notice" {
			tags = append(tags, m.R)
		}
	}
	onTag := func(r image.Rectangle) bool {
		return slices.ContainsFunc(tags, r.In)
	}
	for i, t := range s.runs {
		if t.Cut {
			say("%q is cut in %v", t.S, t.Room)
		}
		if t.Ink.Empty() {
			continue
		}
		if !t.Ink.In(screen) {
			say("%q at %v leaves the screen", t.S, t.Ink)
		}
		if t.Ink.Min.X < t.Room.Min.X-2 || t.Ink.Max.X > t.Room.Max.X+1 {
			say("%q at %v leaves its room %v", t.S, t.Ink, t.Room)
		}
		for _, o := range s.runs[:i] {
			if x := t.Ink.Intersect(o.Ink); !x.Empty() && (!onTag(t.Ink) || !onTag(o.Ink)) { // of two tags on each other the upper is whole
				say("%q lies on %q by %v", t.S, o.S, x)
			}
		}
		for _, m := range s.marks {
			switch m.Kind {
			case "tag", "notice", "chip", "cut", "strip.window", "zoom.window", "failed", "run.fill", "focus", "on": // they hold texts, or are places
				if (m.Kind == "tag" || m.Kind == "notice") && m.R.Overlaps(t.Ink) && !onTag(t.Ink) {
					say("%q lies under a tag at %v", t.S, m.R)
				}
			case "button", "chosen", "display": // they hold their words whole
				if t.Ink.Overlaps(m.R) && !t.Ink.In(m.R) {
					say("%q at %v leaves the %s %v", t.S, t.Ink, m.Kind, m.R)
				}
			default:
				if x := t.Ink.Intersect(m.R); !x.Empty() && (!onTag(t.Ink) || m.Kind != "knob" && m.Kind != "measured") {
					say("%q lies on %s by %v", t.S, m.Kind, x)
				}
			}
		}
	}
	return out
}

// Every text of every picture fits its place in every typeface, and none lies
// on another.
// TRLC-LINKS: REQ-DSO-324, REQ-DSO-401, REQ-DSO-410, REQ-DSO-411
func TestHDTextsFit(t *testing.T) {
	for _, s := range hdSceneList(t) {
		for face := range design.Typefaces {
			v := *s.view
			v.Typeface = face
			p := hdSee(&v, s.f, hal.XRGB8888)
			for _, f := range p.faults() {
				t.Errorf("%s, %s: %s", s.name, design.Typefaces[face].Name, f)
			}
		}
	}
}

// hdExtras are results as the panel makes them, with its longest texts.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func hdExtras() []touchui.Extra {
	lab := func(l string, v touchui.Value) touchui.Labelled { return touchui.Labelled{Label: l, Value: v} }
	val := hdValue
	return []touchui.Extra{
		{ID: "cursors", Badge: "B", Title: "B − A", Colour: "cursor", Values: [4]touchui.Labelled{lab("", val("cursors.time", -385.4e-6, "s", 4)), lab("1/Δ", val("cursors.rate", 277.8e3, "Hz", 4)), lab("A", val("cursors.a", -123.4e-6, "s", 4)), lab("B", val("cursors.b", -508.8e-6, "s", 4))}},
		{ID: "cursors", Badge: "A", Title: "B − A", Colour: "cursor", Values: [4]touchui.Labelled{lab("", val("cursors.time", 0, "s", 4)), lab("1/Δ", hdNone("cursors.rate", "Hz", "A and B are together")), lab("A", val("cursors.a", 0, "s", 4)), lab("B", val("cursors.b", 0, "s", 4))}},
		{ID: "cursors", Badge: "4", Title: "B − A, CH4", Colour: "c4", Values: [4]touchui.Labelled{lab("", val("cursors.level", -385.4e-3, "V", 4)), {}, lab("A", val("cursors.a", 112.5e-3, "V", 4)), lab("B", val("cursors.b", -272.9e-3, "V", 4))}},
		{ID: "math", Badge: "M", Title: "CH1 × CH2", Colour: "math", Values: [4]touchui.Labelled{lab("Peak-peak", val("math.pkpk", 385.4e-3, "V²", 4)), lab("per div", val("math.scale", .2, "V²", 3))}},
		{ID: "math", Badge: "M", Title: "CH1 − CH2", Colour: "math", Values: [4]touchui.Labelled{lab("Peak-peak", hdNone("math.pkpk", "V", "clipped")), lab("per div", val("math.scale", 100, "V", 3))}},
		{ID: "ref2", Badge: "R2", Title: "Reference", Colour: "ref-b", Values: [4]touchui.Labelled{lab("per div", val("ref2.tdiv", 200e-6, "s", 4)), lab("CH4", val("ref2.vdiv", .2, "V", 4))}},
		{ID: "bus", Title: "MIL-STD-1553", Colour: "bus", Bad: true, Values: [4]touchui.Labelled{lab("Packets", val("bus.packets", 1048, "", 5)), lab("Errors", val("bus.errors", 104, "", 5))}},
		{ID: "bus", Title: "I²C", Colour: "bus", Values: [4]touchui.Labelled{lab("Packets", hdNone("bus.packets", "", "no packets")), lab("Errors", hdNone("bus.errors", "", "no packets"))}},
		{ID: "marker", Badge: "H11", Title: "Marker", Colour: "fft-cursor", Values: [4]touchui.Labelled{lab("", val("fft.marker", 99.998e3, "Hz", 5)), lab("", val("fft.marker.level", -114.6, "dBV", 4)), lab("to H1", val("fft.marker.relative", -102.4, "dB", 4))}},
		{ID: "marker", Title: "Marker", Colour: "fft-cursor", Values: [4]touchui.Labelled{lab("", hdNone("fft.marker", "Hz", "no peak")), lab("", hdNone("fft.marker.level", "dBV", "no peak")), lab("to largest", hdNone("fft.marker.relative", "dB", "no peak"))}},
		{ID: "mask", Badge: "2", Title: "Mask test", Colour: "c2", Word: "Passing", Values: [4]touchui.Labelled{lab("Failures", val("mask.failed", 0, "", 9)), lab("Passes", val("mask.passed", 1204812, "", 9)), lab("Skipped", val("mask.skipped", 204812, "", 9))}},
		{ID: "mask", Badge: "2", Title: "Mask test", Colour: "c2", Word: "Failed", Bad: true, Values: [4]touchui.Labelled{lab("Failures", val("mask.failed", 12048, "", 9)), lab("Passes", val("mask.passed", 1204812, "", 9))}},
		{ID: "mask", Badge: "2", Title: "Mask test", Colour: "c2", Word: "Skipping", Values: [4]touchui.Labelled{lab("Failures", val("mask.failed", 0, "", 9)), lab("Passes", val("mask.passed", 0, "", 9)), lab("Skipped", val("mask.skipped", 4812, "", 9))}},
		{ID: "mask", Badge: "2", Title: "Mask test", Colour: "c2", Word: "No captures yet"},
		{ID: "mask", Badge: "2", Title: "Mask test", Colour: "c2", Word: "Not testing", Note: [2]string{"CH2 coupling changed", "Build new"}},
		{ID: "mask", Badge: "2", Title: "Mask test", Colour: "c2", Word: "Not testing", Note: [2]string{"CH2 is not captured", "Set it nearer to 0"}},
	}
}

// Every result beside four, two and no channels, in every typeface; and a
// value never without its unit.
// TRLC-LINKS: REQ-DSO-324, REQ-DSO-401, REQ-DSO-403, REQ-DSO-410
func TestHDResultsFit(t *testing.T) {
	for i, e := range hdExtras() {
		for n := 1; n <= 4; n++ {
			for face := range design.Typefaces {
				v, f := buck(extra(e), func(v *touchui.View) { v.State.On = [4]bool{true, n > 1, n > 2, n > 3} })
				v.Typeface = face
				p := hdSee(v, f, hal.XRGB8888)
				for _, x := range p.faults() {
					t.Errorf("result %d (%s) beside %d channels, %s: %s", i, e.ID, n, design.Typefaces[face].Name, x)
				}
				if e.Word == "" && !strings.Contains(p.in(p.fr.Cells[touchui.CellExtra]), e.Title) && e.Badge == "" {
					t.Errorf("result %d beside %d channels has no name: %s", i, n, p.in(p.fr.Cells[touchui.CellExtra]))
				}
			}
		}
	}
}

// The cursors' cell gives every number three figures at the least, names 1/Δ,
// and in volts says whose they are.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-410
func TestHDCursorsCellIsPrecise(t *testing.T) {
	l := hdExtras()
	for i, want := range map[int][]string{0: {"−385", "1/Δ", "278|kHz", "−123", "−509"}, 2: {"−385", "11", "−273", "|4|"}} {
		for n := 1; n <= 4; n++ {
			v, f := buck(extra(l[i]), func(v *touchui.View) { v.State.On = [4]bool{true, n > 1, n > 2, n > 3} })
			p := hdSee(v, f, hal.XRGB8888)
			said := strings.NewReplacer("277.8", "278", "508.8", "509", "272.9", "273").Replace(p.in(p.fr.Cells[touchui.CellExtra]))
			for _, w := range want {
				if !strings.Contains(said, w) {
					t.Errorf("result %d beside %d channels: no %q in %q", i, n, w, said)
				}
			}
		}
	}
}

// A reading has one size and one place whatever it reads.
// TRLC-LINKS: REQ-DSO-410
func TestHDReadingsHaveOneSize(t *testing.T) {
	values := []touchui.Value{
		hdValue("", 0, "V", 4), hdValue("", -.3854, "V", 4), hdValue("", 99.99e3, "Hz", 5), hdNone("", "Hz", "not periodic"), hdNone("", "V", "clipped"),
		hdValue("", 1e-12, "s", 4), hdValue("", -999.96, "V", 4), hdValue("", 1.99e9, "Hz", 5), hdNone("", "Hz", "needs a faster time/div"),
	}
	for _, wide := range []bool{true, false} {
		for place := range 2 {
			face, foot, right := -1, 0, 0
			for _, x := range values {
				for _, name := range []string{"max", "freq"} {
					if name == "freq" && place == 1 {
						continue
					}
					x.ID = "meas.2." + name
					v, f := buck(func(v *touchui.View) {
						v.Channels[1].Readings[place] = x
						v.Channels[1].Clipped = x.Why == "clipped"
						if !wide {
							extra(hdExtras()[0])(v)
						}
					})
					p := hdSee(v, f, hal.XRGB8888)
					for _, e := range p.faults() {
						t.Errorf("%g %s %s: %s", x.V, x.Unit, x.Why, e)
					}
					cell := p.fr.Cells[1]
					if p.fr.Wide {
						cell.Min.X += 112
					}
					if !wide && place == 1 {
						continue // it has no place there
					}
					half := image.Rect(cell.Min.X, cell.Min.Y, cell.Max.X, cell.Min.Y+36)
					if place == 1 || !wide {
						half = image.Rect(cell.Min.X, cell.Min.Y+40, cell.Max.X, cell.Max.Y)
					}
					n := 0
					for _, r := range p.runs {
						if !r.Ink.In(half) || !strings.ContainsAny(r.S, "0123456789–") {
							continue
						}
						n++
						if name == "max" && place == 0 || place == 1 {
							if face >= 0 && (int(r.Face) != face || r.Room.Max.Y != foot) {
								t.Errorf("wide %t place %d: %q in face %d at %d, others in %d at %d", wide, place, r.S, r.Face, r.Room.Max.Y, face, foot)
							}
							face, foot, right = int(r.Face), r.Room.Max.Y, r.Room.Max.X
						}
					}
					if n != 1 {
						t.Errorf("wide %t place %d: %g %s is written %d times: %s", wide, place, x.V, x.Unit, n, p.in(half))
					}
				}
			}
			_ = right
		}
	}
}

// ---- the truth ----

// hdPart is the time and the unit of the ruler's numbers: seconds at a column,
// from two of its numbers.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-404
func (s *hdSeen) seconds(t *testing.T, _ *touchui.View) (at func(x float64) float64, ok bool) {
	t.Helper()
	p := s.fr.Plot
	foot := image.Rect(p.Min.X, p.Max.Y-18, p.Max.X, p.Max.Y)
	unit := 0.
	type num struct{ x, v float64 }
	var l []num
	for _, r := range s.runs {
		if !r.OnPlot || !r.Ink.In(foot) {
			continue
		}
		switch r.S {
		case "s":
			unit = 1
		case "ms":
			unit = 1e-3
		case "µs":
			unit = 1e-6
		case "ns":
			unit = 1e-9
		case "ps":
			unit = 1e-12
		default:
			if strings.HasSuffix(r.S, "from the middle") {
				return nil, false
			}
			x, err := strconv.ParseFloat(strings.Replace(r.S, "−", "-", 1), 64)
			if err != nil {
				t.Errorf("the ruler says %q", r.S)
				continue
			}
			l = append(l, num{float64(r.Room.Min.X+r.Room.Max.X) / 2, x})
		}
	}
	if len(l) < 2 || unit == 0 {
		t.Errorf("the ruler has %d numbers, unit %g", len(l), unit)
		return nil, false
	}
	a, b := l[0], l[len(l)-1]
	per := (b.v - a.v) * unit / (b.x - a.x)
	for _, n := range l {
		if want := a.v*unit + (n.x-a.x)*per; math.Abs(n.v*unit-want) > 2*math.Abs(per) {
			t.Errorf("the ruler's %g is at the place of %g", n.v*unit, want)
		}
	}
	return func(x float64) float64 { return a.v*unit + (x-a.x)*per }, true
}

// hdTruth checks that head, ruler, axis, tags and strip say the same.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-404
func hdTruth(t *testing.T, name string, v *touchui.View, p *hdSeen) {
	t.Helper()
	if v.State.Workspace == touchui.FFT {
		hdSpecTruth(t, name, v, p)
		return
	}
	plot, win := p.fr.Plot, v.Window
	if v.State.Zoom {
		win = v.Zoomed
	}
	if !v.State.Print && !v.State.Focus && v.Notice.ID == "" { // T1
		r := p.fr.HeadCells[touchui.HeadMemory]
		strip := image.Rect(r.Min.X+10, 23, r.Max.X-10, 41)
		a, b := render.HDStripWindow(strip, v.Window)
		if got := p.mark("strip.window"); got.Min.X != a || got.Max.X != b {
			t.Errorf("%s: the strip frames %v, the window is %d to %d", name, got, a, b)
		}
		if b-a > 6 {
			for i, x := range [2]int{a, b} {
				if part := float64(x-strip.Min.X) / float64(strip.Dx()); math.Abs(part-min(max(v.Window[i], 0), 1)) > 1/float64(strip.Dx()) {
					t.Errorf("%s: the strip's edge %d is at %g of the record, the plot's at %g", name, i, part, v.Window[i])
				}
			}
		}
	}
	sec, ok := p.seconds(t, v)
	if !ok {
		return
	}
	px := math.Abs(sec(1) - sec(0))
	// time zero is where the trigger is, and the tag stands there
	at := float64(plot.Min.X) + (v.Trigger.At-win[0])/(win[1]-win[0])*float64(plot.Dx())
	far := 1 + max(float64(plot.Min.X)-at, at-float64(plot.Max.X), 0)/200 // read from two numbers of the ruler
	if got := sec(at); math.Abs(got) > 2.5*px*far {
		t.Errorf("%s: at the trigger the ruler says %g s", name, got)
	}
	if !v.State.Zoom { // the ruler's division is the head's
		div := v.Time.Div
		if v.State.Workspace == touchui.Bus && v.Time.Zoomed.ID != "" {
			div = v.Time.Zoomed
		}
		if got, want := px*p.fr.DivPx, div.V; math.Abs(got/want-1) > .02 {
			t.Errorf("%s: a division is %g s by the ruler, %g by the head", name, got, want)
		}
		full := float64(plot.Min.X) + (5-p.fr.From)*p.fr.DivPx
		if got, want := sec(full), v.Time.Delay.V; v.Time.Delay.ID != "" && math.Abs(got-want) > 2.5*px {
			t.Errorf("%s: the centre is at %g s by the ruler, the delay is %g", name, got, want)
		}
	}
	for i := range v.Marks {
		if m := &v.Marks[i]; m.ID != "" && m.Axis == touchui.TimeAxis && m.Value.Unit == "s" {
			if got := sec(float64(p.fr.TimeX(m.From[0], win))); m.From[0] >= win[0] && m.From[0] <= win[1] && math.Abs(got-m.Value.V) > 2.5*px {
				t.Errorf("%s: cursor %s is at %g s by the ruler, its value is %g", name, m.Text, got, m.Value.V)
			}
		}
	}
	hdAxisTruth(t, name, v, p)
	hdHeadTruth(t, name, v, p)
}

// hdAxisTruth checks the level ruler against the ground, the scale and the
// trigger's level.
// TRLC-LINKS: REQ-DSO-403
func hdAxisTruth(t *testing.T, name string, v *touchui.View, p *hdSeen) {
	t.Helper()
	k := &v.Channels[v.Selected]
	if !v.State.On[v.Selected] || k.Coupling == "GND" {
		return
	}
	plot, unit, units := p.fr.Plot, 0., 0
	var rungs []render.HDTextRun
	for _, r := range p.runs {
		if !r.OnPlot || r.Room.Min.X != plot.Min.X+9 || r.Ink.Min.Y > plot.Max.Y-20 {
			continue
		}
		if n, u, ok := strings.Cut(r.S, " "); ok { // the uppermost has the unit of all
			r.S, units = n, units+1
			unit = map[string]float64{"µV": 1e-6, "mV": 1e-3, "V": 1, "kV": 1e3}[u]
		}
		rungs = append(rungs, r)
	}
	if len(rungs) > 0 && (units != 1 || unit == 0) {
		t.Errorf("%s: %d of %d numbers of the axis have a unit", name, units, len(rungs))
		return
	}
	for _, r := range rungs {
		x, err := strconv.ParseFloat(strings.Replace(r.S, "−", "-", 1), 64)
		if err != nil {
			t.Errorf("%s: the axis says %q", name, r.S)
			continue
		}
		div := x * unit / k.Scale.V
		if k.Invert {
			div = -div
		}
		if got, want := (r.Ink.Min.Y+r.Ink.Max.Y)/2, p.fr.LevelY(k.Ground+div); got < want-2 || got > want+2 {
			t.Errorf("%s: the axis's %s is in row %d, its level in %d", name, r.S, got, want)
		}
	}
}

// hdHeadTruth checks T5: the head shows the trigger that is set.
// TRLC-LINKS: REQ-DSO-403
func hdHeadTruth(t *testing.T, name string, v *touchui.View, p *hdSeen) {
	t.Helper()
	cell := p.fr.HeadCells[touchui.HeadTrigger]
	if cell.Overlaps(p.fr.Notice) && v.Notice.ID != "" {
		return
	}
	says := p.in(cell)
	if !v.State.Focus && !v.State.Print && !strings.Contains(says, v.Trigger.Type+", "+v.Trigger.Mode) {
		t.Errorf("%s: the head says %q, the trigger is %s, %s", name, says, v.Trigger.Type, v.Trigger.Mode)
	}
	if !strings.Contains(says, strconv.Itoa(v.Trigger.Source+1)+"|") {
		t.Errorf("%s: the head says %q, the source is channel %d", name, says, v.Trigger.Source+1)
	}
	if v.Trigger.Icon != "" && !slices.ContainsFunc(p.marks, func(m render.HDMark) bool { return m.Kind == "icon."+v.Trigger.Icon && m.R.In(cell) }) {
		t.Errorf("%s: no symbol %q in the head", name, v.Trigger.Icon)
	}
}

// Head, ruler, axis, tags and strip never contradict each other: in all the
// design's pictures, and wherever knobs and fingers move the window.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-404
func TestHDPicturesTellTheTruth(t *testing.T) {
	for _, s := range hdSceneList(t) {
		p := hdSee(s.view, s.f, hal.XRGB8888)
		hdTruth(t, s.name, s.view, &p)
	}
	r := rand.New(rand.NewSource(7))
	for i := range 400 {
		v, f := hdAnyView(r)
		p := hdSee(v, f, hal.XRGB8888)
		name := fmt.Sprintf("view %d", i)
		hdTruth(t, name, v, &p)
		for _, x := range p.faults() {
			t.Errorf("%s: %s", name, x)
		}
	}
}

// hdAnyView is a view as the panel could make one, by chance.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-404
func hdAnyView(r *rand.Rand) (*touchui.View, *sample.Frame) {
	steps := []float64{1, 2, 5}
	scale := func(from, to int) float64 { return steps[r.Intn(3)] * math.Pow(10, float64(from+r.Intn(to-from))) }
	return buck(func(v *touchui.View) {
		v.Typeface = r.Intn(5)
		s := &v.State
		s.Workspace = touchui.Workspace(r.Intn(5))
		s.Drawer, s.Focus, s.Print = r.Intn(2) == 0, r.Intn(8) == 0, r.Intn(12) == 0
		s.Zoom = r.Intn(4) == 0 && (s.Workspace == touchui.Scope || s.Workspace == touchui.Mask) && !s.Focus && !s.Print
		s.Panned, s.OwnColours, s.Board.NarrowPlane = r.Intn(2) == 0, r.Intn(2) == 0, r.Intn(2) == 0
		s.SplitRow = r.Intn(2) * r.Intn(600)
		v.Selected = r.Intn(4)
		for ch := range v.Channels {
			k, id := &v.Channels[ch], strconv.Itoa(ch+1)
			s.On[ch] = r.Intn(4) > 0
			k.Scale = hdValue("ch"+id+".vdiv", scale(-3, 2), "V", 3)
			k.Ground, k.Invert, k.Clipped = r.Float64()*14-7, r.Intn(4) == 0, r.Intn(5) == 0
			k.Coupling, k.Probe = []string{"DC", "DC", "AC", "GND"}[r.Intn(4)], []string{"1×", "10×", "1000×"}[r.Intn(3)]
			ids := []string{"freq", "pkpk", "period", "duty", "rise", "acrms", "mean", "ovsh"}
			units := []string{"Hz", "V", "s", "%", "s", "V", "V", "%"}
			for j := range k.Readings {
				n := r.Intn(len(ids))
				k.Readings[j] = hdValue("meas."+id+"."+ids[n], scale(-9, 9)*(1+r.Float64()), units[n], 4)
				if units[n] == "V" {
					k.Readings[j].V = scale(-3, 2) * (1 + r.Float64())
					if ids[n] == "mean" && r.Intn(2) == 0 {
						k.Readings[j].V *= -1
					}
				}
				if units[n] == "%" {
					k.Readings[j].V = r.Float64() * 100
				}
				if r.Intn(5) == 0 {
					why := []string{"not periodic", "no signal", "clipped", "needs a faster time/div", "not in this record", "no full record", "no record"}
					k.Readings[j] = hdNone(k.Readings[j].ID, units[n], why[r.Intn(len(why))])
				}
			}
		}
		if r.Intn(2) == 0 {
			l := hdExtras()
			extra(l[r.Intn(len(l))])(v)
		}
		types := [][2]string{{"Edge", "edge.fall"}, {"Pulse width", "pulse.rise"}, {"Setup/hold", "setup_hold.rise"}, {"Qualified", "qualified.fall"}, {"Nth edge", "nth_edge.rise"}, {"I²C bytes", "bus"}, {"UART bytes", "bus"}, {"Pattern", "pattern"}, {"Video", "video"}}
		k := types[r.Intn(len(types))]
		v.Trigger.Type, v.Trigger.Icon, v.Trigger.Mode, v.Trigger.Source = k[0], k[1], []string{"Auto", "Normal", "Single"}[r.Intn(3)], r.Intn(4)
		c := &v.Channels[v.Trigger.Source]
		v.Trigger.Level = hdValue("trig.level", (r.Float64()*12-6)*c.Scale.V, "V", 3)
		div := scale(-9, 1)
		part := []float64{1, .1, .01, .3}[r.Intn(4)]
		centre := part/2 + r.Float64()*(1-part)
		v.Trigger.At = []float64{.5, r.Float64(), centre}[r.Intn(3)]
		v.Time.Div, v.Time.Delay = hdValue("time.tdiv", div, "s", 3), hdValue("time.trig_pos", (centre-v.Trigger.At)/part*10*div, "s", 3)
		v.Window = [2]float64{centre - part/2, centre + part/2}
		if s.Zoom {
			f := []float64{2, 5, 10, 100}[r.Intn(4)]
			w := part / f
			a := v.Window[0] + r.Float64()*(part-w)
			v.Zoomed, v.Factor = [2]float64{a, a + w}, hdValue("time.zoom", f, "×", 3)
		}
		fr := touchui.LayoutOf(*s)
		from, to := fr.Seen()
		a := v.Window[0]
		v.Window = [2]float64{a + from*part, a + to*part}
		if s.Drawer {
			v.Drawer = touchui.Drawer{ID: []string{"ch1", "readings.2", "tools", "time"}[r.Intn(4)], Colour: "c1"}
		}
		if s.Workspace == touchui.FFT {
			lo, hi := scale(0, 6)*(1+r.Float64()), scale(6, 9)
			logs := r.Intn(2) == 0
			if !logs {
				lo = r.Float64() * hi * .999 * float64(r.Intn(2))
			}
			hdSpectrum(v, lo, hi, logs)
			v.FFT.Source = r.Intn(4)
			if r.Intn(4) == 0 {
				v.FFT = touchui.Spectrum{Empty: "No spectrum of this record"}
			}
			if s.Drawer {
				v.Drawer = touchui.Drawer{ID: "fft", Colour: "c1", Page: 1 + r.Intn(3), Pages: 3}
			}
		}
		if r.Intn(3) == 0 && s.Workspace != touchui.FFT {
			for i := range 2 {
				x := a + r.Float64()*part
				id := "cursor." + string(rune('a'+i))
				v.Marks = append(v.Marks, touchui.Mark{
					ID: id, Text: string(rune('A' + i)), Colour: "cursor", From: [2]float64{x, -4}, To: [2]float64{x, 4}, Active: i == 0,
					Value: hdValue("curs."+string(rune('a'+i)), (x-v.Trigger.At)/part*10*div, "s", 4),
				})
				if r.Intn(3) == 0 {
					y := r.Float64()*10 - 5
					v.Marks[i].Axis, v.Marks[i].From, v.Marks[i].To = touchui.LevelAxis, [2]float64{0, y}, [2]float64{1, y}
					v.Marks[i].Value.Unit = "V"
				}
			}
		}
		hdAnyList(r, v)
		if r.Intn(4) == 0 {
			hdNotice(touchui.Notice{ID: "refusal", Line1: "Level stops at −15.0 V", Line2: "The range ends there", Refusal: r.Intn(2) == 0, Act: []string{"", "run"}[r.Intn(2)]})(v)
		}
	})
}

// A trace that is on has its trace, its grip and its cell; a cut view has its
// mark, and the mark can be tapped.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402, REQ-DSO-405
func TestHDWhatIsOnIsThere(t *testing.T) {
	for _, s := range hdSceneList(t) {
		v := s.view
		fft := v.State.Workspace == touchui.FFT
		p := hdSee(v, s.f, hal.XRGB8888)
		targets := p.hd.TargetsHD(v, nil)
		has := func(id string) bool {
			return slices.ContainsFunc(targets, func(g gesture.Target) bool { return g.ID == id })
		}
		for ch, on := range v.State.On {
			n := strconv.Itoa(ch + 1)
			if v.State.Print {
				continue
			}
			covered := v.Notice.ID != "" && p.fr.Cells[ch].Overlaps(p.fr.Notice)
			if !has("ch"+n) && !covered {
				t.Errorf("%s: channel %s has no cell", s.name, n)
			}
			if on && !fft && (!has("trace."+n) || !has("ground."+n)) {
				t.Errorf("%s: channel %s is on: trace %t, grip %t", s.name, n, has("trace."+n), has("ground."+n))
			}
			if !on && (has("trace."+n) || has("ground."+n)) {
				t.Errorf("%s: channel %s is off and on the plot", s.name, n)
			}
			c, _ := design.TouchColour(0, "c"+n)
			least := 200.
			if b := &v.Bus; b.Chosen > 0 && v.State.Workspace == touchui.Bus { // beside the chosen packet the traces are dimmed
				part := b.Rows[b.Chosen-1].Part
				least *= min(1, (part[1]-part[0])/(v.Window[1]-v.Window[0]))
			}
			if on && !fft && float64(hdCount(p.sf, p.fr.Plot, render.RGB(c.R, c.G, c.B))) < least && !v.Run.Stale {
				t.Errorf("%s: channel %s is on and not seen", s.name, n)
			}
		}
		cut := p.fr.Divisions != 10
		if got := p.text(p.fr.Plot, "2 div hidden"); got != cut || has(touchui.TargetCut) != cut {
			t.Errorf("%s: %d divisions, the cut is marked %t, can be tapped %t", s.name, p.fr.Divisions, got, has(touchui.TargetCut))
		}
		for _, l := range v.Lines {
			c, _ := design.TouchColour(0, l.Colour)
			if hdCount(p.sf, p.fr.Plot, render.RGB(c.R, c.G, c.B)) < 200 {
				t.Errorf("%s: %s is on and not seen", s.name, l.ID)
			}
		}
	}
}

// hdCount counts the pixels of colour c in r.
// TRLC-LINKS: REQ-DSO-401
func hdCount(sf *render.Image32, r image.Rectangle, c render.Color) (n int) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if sf.At(x, y)&0xffffff == c&0xffffff {
				n++
			}
		}
	}
	return n
}

// ---- the signal is not erased ----

// Of the traces nothing is lost but under a letter and the line around it, and
// under a tag that a finger can drag.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-411
func TestHDTracesAreNotErased(t *testing.T) {
	for _, s := range hdSceneList(t) {
		v := s.view
		if v.State.Workspace == touchui.FFT || len(v.Lines) > 0 {
			continue
		}
		p := hdSee(v, s.f, hal.XRGB8888)
		// the same picture without a letter, a tag or a line: grips, marks and
		// numbers are the only things that depend on these
		bare := *v
		bare.Marks, bare.Trigger.Level = nil, touchui.Value{}
		q := hdSee(&bare, s.f, hal.XRGB8888)
		r := p.fr.Plot
		var over []image.Rectangle
		for _, x := range append(slices.Clone(p.runs), q.runs...) {
			if x.OnPlot {
				over = append(over, x.Ink.Inset(-1))
			}
		}
		for _, m := range append(slices.Clone(p.marks), q.marks...) {
			if m.R.Overlaps(r) && m.Kind != "strip.window" && m.Kind != "zoom.window" {
				over = append(over, m.R.Inset(-1))
			}
		}
		first := image.Rect((r.Min.X+r.Max.X)/2-100, r.Min.Y+134, (r.Min.X+r.Max.X)/2+100, r.Min.Y+190)
		trace := map[render.Color]bool{}
		for ch, on := range v.State.On {
			if c, _ := design.TouchColour(0, "c"+strconv.Itoa(ch+1)); on {
				trace[render.RGB(c.R, c.G, c.B)&0xffffff] = true
			}
		}
		lost := 0
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				a, b := p.sf.At(x, y)&0xffffff, q.sf.At(x, y)&0xffffff
				if a == b || !trace[b] {
					continue
				}
				at := image.Pt(x, y)
				if !slices.ContainsFunc(over, at.In) && (s.name != "33_first" || !at.In(first)) {
					lost++
				}
			}
		}
		if lost > 0 {
			t.Errorf("%s: %d pixels of the traces are erased by no letter and no tag", s.name, lost)
		}
	}
}

// ---- the plane under the picture ----

// Where the hardware draws the traces the picture is open exactly over its
// plane: opaque everywhere else, and no trace of ours in it.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-409
func TestHDHoleOverThePlane(t *testing.T) {
	for _, s := range hdSceneList(t) {
		p := hdSee(s.view, s.f, hal.ARGB8888)
		hard := p.fr.Traces == touchui.ByFPGA
		open := 0
		for y := range 600 {
			for x := range 1024 {
				in := image.Pt(x, y).In(p.fr.Plot)
				if p.sf.At(x, y) == render.Transparent {
					if open++; !in || !hard {
						t.Fatalf("%s: (%d, %d) is open, the plane is %t at %v", s.name, x, y, hard, p.fr.Plot)
					}
				}
			}
		}
		if !hard {
			continue
		}
		if share := float64(open) / float64(p.fr.Plot.Dx()*p.fr.Plot.Dy()); share < .93 && s.name != "33_first" {
			t.Errorf("%s: only %.0f %% of the plane is open", s.name, 100*share)
		}
		none := *s.f
		none.Traces = slices.Clone(s.f.Traces)
		for i := range none.Traces {
			none.Traces[i].Codes16 = make([]uint16, len(s.f.Traces[i].Codes16))
		}
		q := hdSee(s.view, &none, hal.ARGB8888)
		if !bytes.Equal(hdPNG(t, p.sf), hdPNG(t, q.sf)) {
			t.Errorf("%s: a trace is drawn over the plane", s.name)
		}
		if a, b := p.hd.TargetsHD(s.view, nil), hdSeeTargets(s); !slices.Equal(a, b) {
			t.Errorf("%s: with the plane other places can be hit", s.name)
		}
	}
}

// hdSeeTargets are the targets of a scene that software draws.
// TRLC-LINKS: REQ-DSO-401
func hdSeeTargets(s hdScene) []gesture.Target {
	p := hdSee(s.view, s.f, hal.XRGB8888)
	return p.hd.TargetsHD(s.view, nil)
}

// ---- targets ----

// Every target is as large as a finger needs and none lies under another but
// for grips and traces; the grips are GripsOf's; the plot is one, whole, last.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402, REQ-DSO-405, REQ-DSO-417
func TestHDTargets(t *testing.T) {
	check := func(name string, v *touchui.View, f *sample.Frame) {
		p := hdSee(v, f, hal.XRGB8888)
		l := p.hd.TargetsHD(v, make([]gesture.Target, 0, render.HDTargets))
		if v.State.Print {
			if len(l) != 0 {
				t.Errorf("%s: a saved picture has %d targets", name, len(l))
			}
			return
		}
		if len(l) > render.HDTargets {
			t.Errorf("%s: %d targets, room for %d", name, len(l), render.HDTargets)
		}
		if g := l[len(l)-1]; g.ID != touchui.TargetPlot || g.Area != gesture.Plot || g.R != p.fr.Plot {
			t.Errorf("%s: the last target is %+v", name, g)
		}
		ids := map[string]bool{}
		grips := touchui.GripsOf(&p.fr, v, nil)
		var got []touchui.Grip
		for i, g := range l {
			if !g.R.In(image.Rect(0, 0, 1024, 600)) {
				t.Errorf("%s: %s at %v leaves the screen", name, g.ID, g.R)
			}
			if g.Area == gesture.Plot && i < len(l)-1 {
				t.Errorf("%s: a second plot", name)
			}
			switch g.Area {
			case gesture.Button, gesture.Grip:
				if ids[g.ID] {
					t.Errorf("%s: %s twice", name, g.ID)
				}
				ids[g.ID] = true
				if g.R.Dx() < 47 || g.R.Dy() < 47 {
					t.Errorf("%s: %s is %d x %d px", name, g.ID, g.R.Dx(), g.R.Dy())
				}
			case gesture.Trace, gesture.SelectedTrace:
				if g.R.Dy() < 47 && p.fr.Plot.Dy() > 100 || !g.R.In(p.fr.Plot) {
					t.Errorf("%s: %s at %v", name, g.ID, g.R)
				}
				if sel := g.ID == "trace."+strconv.Itoa(v.Selected+1); sel != (g.Area == gesture.SelectedTrace) {
					t.Errorf("%s: %s, selected is %d", name, g.ID, v.Selected)
				}
			case gesture.Plot:
			default:
				t.Errorf("%s: %s has area %d", name, g.ID, g.Area)
			}
			if g.Area == gesture.Grip && g.ID != touchui.TargetList && !g.R.In(p.fr.Drawer) { // a list and a drawer's values are dragged too, and have no mark
				got = append(got, touchui.Grip{ID: g.ID, R: g.R})
			}
			for _, o := range l[:i] {
				if g.Area == gesture.Button && o.Area == gesture.Button && g.R.Overlaps(o.R) {
					t.Errorf("%s: %s lies on %s", name, g.ID, o.ID)
				}
			}
		}
		if len(got) != len(grips) {
			t.Fatalf("%s: %d grips of %d", name, len(got), len(grips))
		}
		for i := range grips {
			if got[i].ID != grips[i].ID || got[i].R != grips[i].R {
				t.Errorf("%s: grip %v, GripsOf has %v", name, got[i], grips[i])
			}
		}
	}
	for _, s := range hdSceneList(t) {
		check(s.name, s.view, s.f)
	}
	r := rand.New(rand.NewSource(8))
	for i := range 300 {
		v, f := hdAnyView(r)
		check(fmt.Sprintf("view %d", i), v, f)
	}
}

// What can be dragged is drawn on its own target, so that a finger that hits
// the picture hits the thing.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func TestHDTagsStandOnTheirGrips(t *testing.T) {
	r := rand.New(rand.NewSource(9))
	for i := range 300 {
		v, f := hdAnyView(r)
		p := hdSee(v, f, hal.XRGB8888)
		for _, m := range p.marks {
			if m.Kind != "tag" {
				continue
			}
			if !slices.ContainsFunc(p.hd.TargetsHD(v, nil), func(g gesture.Target) bool {
				return g.Area == gesture.Grip && image.Pt((m.R.Min.X+m.R.Max.X)/2, (m.R.Min.Y+m.R.Max.Y)/2).In(g.R)
			}) {
				t.Errorf("view %d: the tag at %v is on no grip", i, m.R)
			}
		}
	}
}

// ---- the picture as a whole ----

// A picture does not depend on what was on the canvas or on the picture
// before it: byte for byte what a new renderer draws on a new canvas.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func TestHDPicturesLeaveNothing(t *testing.T) {
	scenes := hdSceneList(t)
	r := rand.New(rand.NewSource(10))
	for _, format := range []hal.PixelFormat{hal.XRGB8888, hal.ARGB8888} {
		sf, hd := render.NewImage32(&render.Metrics1024x600, format), &render.HD{}
		for i := range 150 {
			v, f := hdAnyView(r)
			if s := &scenes[r.Intn(len(scenes))]; i%2 == 0 {
				w := *s.view
				v, f = &w, s.f
			}
			v.Skin = r.Intn(len(design.Skins))
			hd.RenderHD(sf, f, v, true)
			want := render.NewImage32(&render.Metrics1024x600, format)
			(&render.HD{}).RenderHD(want, f, v, true)
			for y := range 600 {
				for x := range 1024 {
					if sf.At(x, y) != want.At(x, y) {
						t.Fatalf("picture %d: (%d, %d) is %x, alone %x", i, x, y, sf.At(x, y), want.At(x, y))
					}
				}
			}
		}
	}
}

// Old traces fade, and go at once when a setting changes what they mean.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-404
func TestHDOldTraces(t *testing.T) {
	v, f := buck(hdOnly(0), func(v *touchui.View) { v.Persist = time.Hour })
	flat := *f
	flat.Seq, flat.Traces = 2, slices.Clone(f.Traces)
	level := make([]uint16, len(f.Traces[0].Codes16))
	for i := range level {
		level[i] = 0x8000
	}
	flat.Traces[0].Codes16 = level
	sf, hd := render.NewImage32(&render.Metrics1024x600, hal.XRGB8888), &render.HD{}
	hd.RenderHD(sf, &flat, v, false)
	alone := hdPNG(t, sf)
	hd.RenderHD(sf, f, v, true)
	hd.RenderHD(sf, &flat, v, true)
	if bytes.Equal(hdPNG(t, sf), alone) {
		t.Error("persistence keeps nothing")
	}
	w := *v
	w.Window = [2]float64{.4500001, .5500001} // a new record's place: the same settings
	hd.RenderHD(sf, &flat, &w, true)
	if n := hdDiffer(t, sf, alone); n < 1000 {
		t.Errorf("a new record clears the old traces: %d pixels are left", n)
	}
	for name, change := range map[string]func(v *touchui.View){
		"scale": func(v *touchui.View) { v.Channels[0].Scale.V = 2 }, "ground": func(v *touchui.View) { v.Channels[0].Ground = 0 },
		"time/div": func(v *touchui.View) { v.Time.Div.V = 1e-6 }, "delay": func(v *touchui.View) { v.Time.Delay.V = 1e-6 },
		"drawer": func(v *touchui.View) { v.State.Drawer = true }, "skin": func(v *touchui.View) { v.Skin = 7 },
	} {
		w := *v
		change(&w)
		hd.RenderHD(sf, f, v, true)
		hd.RenderHD(sf, &flat, &w, true)
		got := hdPNG(t, sf)
		(&render.HD{}).RenderHD(sf, &flat, &w, false)
		if !bytes.Equal(got, hdPNG(t, sf)) {
			t.Errorf("another %s leaves traces that mean nothing now", name)
		}
	}
}

// hdDiffer counts the pixels in which sf differs from a picture.
// TRLC-LINKS: REQ-DSO-401
func hdDiffer(t *testing.T, sf *render.Image32, want []byte) int {
	t.Helper()
	im, err := pngOf(want)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for y := range 600 {
		for x := range 1024 {
			r, g, b, _ := im.At(x, y).RGBA()
			if c := sf.At(x, y); uint32(c>>16&255) != r>>8 || uint32(c>>8&255) != g>>8 || uint32(c&255) != b>>8 {
				n++
			}
		}
	}
	return n
}

// A steady picture and its targets allocate nothing, in every state.
// TRLC-LINKS: REQ-DSO-416
func TestHDAllocatesNothing(t *testing.T) {
	for _, s := range hdSceneList(t) {
		for _, format := range []hal.PixelFormat{hal.XRGB8888, hal.ARGB8888} {
			for _, persist := range []time.Duration{0, time.Second} {
				v := *s.view
				v.Persist = persist
				sf, hd := render.NewImage32(&render.Metrics1024x600, format), &render.HD{}
				out := make([]gesture.Target, 0, render.HDTargets)
				if n := testing.AllocsPerRun(3, func() {
					hd.RenderHD(sf, s.f, &v, true)
					out = hd.TargetsHD(&v, out[:0])
				}); n > 0 {
					t.Errorf("%s: %g allocations", s.name, n)
				}
			}
		}
	}
}

// Views that say nothing or nonsense do no harm: no view at all yet, no
// record, empty and endless windows, numbers that are none.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func TestHDSurvivesNonsense(*testing.T) {
	hdSee(&touchui.View{}, nil, hal.ARGB8888)
	hdSee(&touchui.View{Skin: 9999, Typeface: 9999}, nil, hal.ARGB8888)
	hdSee(&touchui.View{Skin: -1, Typeface: -1, Selected: -5}, &sample.Frame{}, hal.XRGB8888)
	bad := []float64{math.NaN(), math.Inf(1), math.Inf(-1), 0, -1, 1e300, -1e300, 5e-324}
	r := rand.New(rand.NewSource(11))
	num := func() float64 { return bad[r.Intn(len(bad))] }
	for range 600 {
		v, f := hdAnyView(r)
		for range 3 {
			ch := &v.Channels[r.Intn(4)]
			switch r.Intn(18) {
			case 0:
				ch.Scale.V = num()
			case 1:
				ch.Ground = num()
			case 2:
				ch.Readings[r.Intn(2)].V = num()
			case 3:
				v.Window = [2]float64{num(), num()}
			case 4:
				v.Zoomed = [2]float64{num(), num()}
			case 5:
				v.Trigger.At = num()
			case 6:
				v.Trigger.Level.V = num()
			case 7:
				v.Time.Div.V = num()
			case 8:
				v.Time.Delay.V = num()
			case 9:
				v.Selected, v.Trigger.Source = r.Intn(12)-4, r.Intn(12)-4
			case 10:
				f = &sample.Frame{Traces: []sample.Trace{{}, {Codes16: []uint16{1}}}}
			case 11:
				v.Lines = append(v.Lines, touchui.Line{ID: "math", Colour: "none", Window: [2]float64{num(), num()}, Low: []float32{float32(num())}, High: []float32{float32(num())}})
			case 12:
				v.Memory.Rate.V, v.Memory.Depth.V = num(), num()
				v.Memory.Strip[1] = touchui.Strip{On: true, Ch: 9, Low: [touchui.StripCols]float32{float32(num())}}
			case 13:
				v.State.Workspace, v.FFT.Span.V, v.FFT.Centre.V = touchui.FFT, num(), num()
			case 14:
				v.FFT.Top.V, v.FFT.PerDiv.V, v.FFT.Levels = num(), num(), append(v.FFT.Levels, float32(num()), float32(num()))
			case 15:
				v.FFT.Chosen, v.FFT.Peaks = r.Intn(9)-4, append(v.FFT.Peaks, touchui.Peak{Name: "H1", Frequency: hdValue("a", num(), "Hz", 4), Level: hdValue("b", num(), "dBV", 4)})
			case 16:
				v.State.Workspace, v.Mask.FailedAt = touchui.Mask, [2]float64{num(), num()}
				v.Mask.Low, v.Mask.High = []float32{float32(num()), 0}, []float32{float32(num()), 1}
			default:
				v.Marks = append(v.Marks, touchui.Mark{ID: "cursor.a", Axis: touchui.Axis(r.Intn(3)), From: [2]float64{num(), num()}})
			}
		}
		p := hdSee(v, f, hal.XRGB8888)
		p.hd.TargetsHD(v, nil)
	}
}
