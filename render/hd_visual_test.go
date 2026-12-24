// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"image"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// What an eye found in the pictures, kept from coming back.

// all are the marks of a kind.
// TRLC-LINKS: REQ-DSO-401
func (s *hdSeen) all(kind string) (l []image.Rectangle) {
	for _, m := range s.marks {
		if m.Kind == kind {
			l = append(l, m.R)
		}
	}
	return l
}

// Old traces are what somebody studies who waits for a trigger: in every skin a
// line of a graph can be read, in High contrast as well as words, and still each
// is weaker than when it is new.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-409
func TestHDOldTracesCanBeStudied(t *testing.T) {
	for i := range design.Skins {
		has := render.HDPalette(i)
		floor := 3.
		if design.Modes[design.Skins[i].Mode] == "High contrast" {
			floor = 4.5
		}
		for ch := range 4 {
			now := render.HDContrast(has["c"+strconv.Itoa(ch+1)], has["plot"])
			old := render.HDContrast(render.HDOlder(i, ch), has["plot"])
			if old < min(floor, now) || old > now {
				t.Errorf("%s: channel %d has contrast %.1f when it is old, %.1f new; at least %.1f", design.Skins[i].Name, ch+1, old, now, floor)
			}
		}
	}
}

// Four channels with one zero, as after Default setup: each tag can be read, and
// each has a place for a finger that is its own.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func TestHDEqualGroundsStandApart(t *testing.T) {
	for _, at := range []float64{0, 3.9, 4, -4, 9} {
		v, f := buck(func(v *touchui.View) {
			for ch := range v.Channels {
				v.Channels[ch].Ground = at
			}
		})
		p := hdSee(v, f, hal.XRGB8888)
		var tags []image.Rectangle
		for _, r := range p.all("tag") {
			if r.Min.X < p.fr.Plot.Min.X-4 {
				tags = append(tags, r)
			}
		}
		if len(tags) != 4 {
			t.Errorf("zero at %g: %d tags", at, len(tags))
		}
		for i := range tags {
			for _, o := range tags[:i] {
				if tags[i].Overlaps(o) {
					t.Errorf("zero at %g: the tags at %v and %v lie on each other", at, tags[i], o)
				}
			}
		}
	}
}

// Nothing stands closer to a knob's mark than two pixels: not its arrows to a
// text, a line or the next thing.
// TRLC-LINKS: REQ-DSO-408, REQ-DSO-411
func TestHDKnobMarksStandFree(t *testing.T) {
	for _, s := range hdSceneList(t) {
		p := hdSee(s.view, s.f, hal.XRGB8888)
		for _, k := range p.all("knob") {
			for _, r := range p.runs {
				if r.Ink.Overlaps(k.Inset(-2)) && !r.OnPlot {
					t.Errorf("%s: %q at %v is close to the knob's mark at %v", s.name, r.S, r.Ink, k)
				}
			}
			for i := range p.fr.HeadCells {
				if c := p.fr.HeadCells[i]; !c.Empty() && k.Overlaps(c) && !k.Inset(-2).In(c) {
					t.Errorf("%s: the knob's mark at %v leaves its cell %v", s.name, k, c)
				}
			}
		}
	}
}

// The ruler's rows have figures and no dots of the grid: "0.2" with a dot over
// its point is "0:2".
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-411
func TestHDRulerHasNoDots(t *testing.T) {
	v, f := buck(hdOnly())
	p := hdSee(v, f, hal.XRGB8888)
	ground := render.HDPalette(0)["plot"]
	for y := p.fr.Plot.Max.Y - 18; y < p.fr.Plot.Max.Y; y++ {
		for x := p.fr.Plot.Min.X + 70; x < p.fr.Plot.Max.X; x++ {
			at := image.Pt(x, y)
			if p.sf.At(x, y) != ground && !slices.ContainsFunc(p.runs, func(r render.HDTextRun) bool { return at.In(r.Ink.Inset(-2)) }) {
				t.Fatalf("something is drawn at %v beside the ruler's figures", at)
			}
		}
	}
}

// What a finger is on is lit where its button is seen, not where it is felt.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func TestHDPressedIsTheButton(t *testing.T) {
	scenes := hdSceneList(t)
	for i := range scenes {
		s := &scenes[i]
		if s.view.Drawer.ID == "" {
			continue
		}
		p := hdSee(s.view, s.f, hal.XRGB8888)
		boxes := append(p.all("button"), p.all("chosen")...)
		for _, g := range p.hd.TargetsHD(s.view, nil) {
			if g.Area != gesture.Button || !strings.HasPrefix(g.ID, "pick:") {
				continue
			}
			v := *s.view
			v.Lit = g.ID
			lit := hdSee(&v, s.f, hal.XRGB8888)
			if r := lit.mark("lit"); !slices.Contains(boxes, r) {
				t.Errorf("%s: %s is lit at %v, which is no button", s.name, g.ID, r)
			}
		}
	}
}

// The value beside a mark that a finger moves stands where no trace runs.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-411
func TestHDDragValueIsClearOfTraces(t *testing.T) {
	colours := map[render.Color]bool{}
	for ch := range 4 {
		colours[render.HDPalette(0)["c"+strconv.Itoa(ch+1)]] = true
	}
	for _, volts := range []float64{0, 3, 6, 9, 11.5, 12} {
		still := func(v *touchui.View) { v.Trigger.Level.V = volts }
		v, f := buck(hdOnly(0), still)
		without := hdSee(v, f, hal.XRGB8888)
		v.Drag = touchui.Dragged{ID: touchui.GripLevel, Value: v.Trigger.Level, Colour: "trigger"}
		with := hdSee(v, f, hal.XRGB8888)
		found := false
		for _, r := range with.runs {
			if !r.OnPlot || slices.ContainsFunc(without.runs, func(o render.HDTextRun) bool { return o.S == r.S && o.Ink == r.Ink }) {
				continue
			}
			found = true
			n := 0
			for y := r.Ink.Min.Y; y < r.Ink.Max.Y; y++ {
				for x := r.Ink.Min.X; x < r.Ink.Max.X; x++ {
					if colours[without.sf.At(x, y)] {
						n++
					}
				}
			}
			if n > 0 {
				t.Errorf("a level of %g V: %q stands on %d points of a trace", volts, r.S, n)
			}
		}
		if !found {
			t.Errorf("a level of %g V: no value beside the mark", volts)
		}
	}
}

// Stopped and waiting are seen from across the room: the run cell is filled, each
// in a colour of its own, in every skin, and its word can be read on it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-409
func TestHDStoppedIsSeen(t *testing.T) {
	for i := range design.Skins {
		seen := map[render.Color]string{}
		has := render.HDPalette(i)
		for _, focus := range []bool{false, true} {
			for state, word := range map[touchui.RunState]string{touchui.Running: "Running", touchui.Stopped: "Stopped", touchui.Waiting: "Waiting"} {
				v, f := buck(func(v *touchui.View) { v.Skin, v.State.Focus, v.Run = i, focus, touchui.Run{State: state, Note: "x"} })
				p := hdSee(v, f, hal.XRGB8888)
				cell := p.fr.HeadCells[touchui.HeadRun]
				ground := p.sf.At(cell.Max.X-3, cell.Min.Y+3)
				if o := seen[ground]; o != "" && o != word {
					t.Errorf("%s: %s looks as %s", design.Skins[i].Name, word, o)
				}
				seen[ground] = word
				if filled := ground != has["head"]; filled != (state != touchui.Running) {
					t.Errorf("%s: %s is filled: %v", design.Skins[i].Name, word, filled)
				}
				k := slices.IndexFunc(p.runs, func(r render.HDTextRun) bool { return r.S == word && r.Ink.In(cell) })
				if k < 0 {
					t.Errorf("%s: %q is not said in %q", design.Skins[i].Name, word, p.in(cell))
				} else if c := render.HDContrast(p.runs[k].Color, ground); c < 4.5 {
					t.Errorf("%s: %q has contrast %.1f", design.Skins[i].Name, word, c)
				}
			}
		}
	}
}

// The bytes of a packet in the lane are of one size, also at the plot's edge,
// which leaves one out sooner than it makes it small.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func TestHDLaneBytesHaveOneSize(t *testing.T) {
	v, f := bus(hdList(5, 50e-6, false))
	w := v.Window
	for i := range 40 {
		by := (w[1] - w[0]) * float64(i) / 200
		v.Window = [2]float64{w[0] + by, w[1] + by}
		p := hdSee(v, f, hal.XRGB8888)
		faces := map[string]bool{}
		for _, r := range p.runs {
			if _, err := strconv.ParseUint(r.S, 16, 8); err == nil && len(r.S) == 2 && r.Ink.In(p.fr.Lane) {
				faces[strconv.Itoa(int(r.Face))] = true
			}
		}
		if len(faces) > 1 {
			t.Fatalf("moved by %d/200 of the window the bytes have %d sizes", i, len(faces))
		}
	}
}

// A measurement's row is told in one unit, and the bar beside it has a name.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-414
func TestHDMeasureRowHasOneUnit(t *testing.T) {
	val := func(id string, x float64) touchui.Value { return hdValue(id, x, "Hz", 5) }
	v, f := buck(work(touchui.Measure), hdTable, func(v *touchui.View) {
		m := v.Measure
		m.Rows = slices.Clone(m.Rows)
		m.Rows[0].Now, m.Rows[0].Mean, m.Rows[0].Minimum, m.Rows[0].Maximum = val("meas.1.freq", 999.97), val("meas.1.freq.mean", 1000.01), val("meas.1.freq.min", 999.91), val("meas.1.freq.max", 1000.2)
		v.Measure = m
	})
	p := hdSee(v, f, hal.XRGB8888)
	list := p.in(p.fr.List)
	if !strings.Contains(list, "Min|Max") { // over the bar's ends
		t.Errorf("the bar has no heading in %q", list)
	}
	if !strings.Contains(list, "kHz") || strings.Contains(strings.ReplaceAll(list, "kHz", ""), "999.9") {
		t.Errorf("a row has two units: %q", list)
	}
}

// Every tab's word has a margin, in every typeface.
// TRLC-LINKS: REQ-DSO-324, REQ-DSO-401
func TestHDTabsHaveMargins(t *testing.T) {
	for face := range design.Typefaces {
		v, f := buck(func(v *touchui.View) { v.Typeface = face })
		p := hdSee(v, f, hal.XRGB8888)
		for i := range 5 {
			tab := p.fr.HeadCells[i]
			for _, r := range p.runs {
				if r.Ink.Overlaps(tab) && !r.Ink.In(tab.Inset(4)) {
					t.Errorf("%s: %q at %v has no margin in its tab %v", design.Typefaces[face].Name, r.S, r.Ink, tab)
				}
			}
		}
	}
}

// In Focus a notice covers neither a reading nor the trigger: it stands on the
// plot.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-417
func TestHDFocusNoticeCoversNoReading(t *testing.T) {
	fr := touchui.LayoutOf(touchui.State{Focus: true, On: [4]bool{true, true, true, true}})
	if fr.Notice.Empty() || !fr.Notice.In(fr.Plot) {
		t.Errorf("the notice at %v is not on the plot %v", fr.Notice, fr.Plot)
	}
}

// The strip of the record is whole: from column to column a trace goes on.
// TRLC-LINKS: REQ-DSO-404
func TestHDStripHasNoHoles(t *testing.T) {
	v, f := bus()
	v.State.On, v.Selected = [4]bool{true}, 0
	p := hdSee(v, f, hal.XRGB8888)
	r := p.fr.HeadCells[touchui.HeadMemory]
	ground := render.HDPalette(0)["head"]
	last, holes, full := image.Rectangle{}, 0, 0
	for x := r.Min.X; x < r.Max.X; x++ {
		col := image.Rectangle{}
		for y := r.Min.Y + 20; y < r.Max.Y; y++ {
			if render.HDContrast(p.sf.At(x, y), ground) > 3 {
				col = col.Union(image.Rect(x, y, x+1, y+1))
			}
		}
		if !col.Empty() && !last.Empty() && last.Max.X == col.Min.X && (col.Min.Y > last.Max.Y || last.Min.Y > col.Max.Y) {
			holes++
		}
		if !col.Empty() {
			full++
		}
		last = col
	}
	if holes > 0 || full < 50 {
		t.Errorf("%d holes in %d columns of the strip", holes, full)
	}
}

// A test that passes shows that nothing failed also when captures were
// skipped: the count that leaves for want of room is that of the skipped.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-410
func TestHDMaskKeepsItsFailures(t *testing.T) {
	for _, skipped := range []float64{0, 4812} {
		v, f := bus()
		v.State.On = [4]bool{true, true}
		v.State.Extra = true
		v.Extra = touchui.Extra{ID: "mask", Badge: "1", Title: "Mask test", Colour: "c1", Word: "Passing", Values: [4]touchui.Labelled{
			{Label: "Failures", Value: hdValue("mask.failed", 0, "", 9)}, {Label: "Passes", Value: hdValue("mask.passed", 179, "", 9)},
		}}
		if skipped > 0 {
			v.Extra.Values[2] = touchui.Labelled{Label: "Skipped", Value: hdValue("mask.skipped", skipped, "", 9)}
		}
		seen := ""
		var seenSb327 strings.Builder
		for _, m := range hdSee(v, f, hal.XRGB8888).runs {
			seenSb327.WriteString(m.S + "|")
		}
		seen += seenSb327.String()
		for _, want := range []string{"Failures", "Passes"} {
			if !strings.Contains(seen, want) {
				t.Errorf("%g skipped: the cell has no %s", skipped, want)
			}
		}
	}
}

// Every text of a drawer is in one typeface, also a long reason, and a
// stepper's name stands where it does when the stepper can be used.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-410, REQ-DSO-412
func TestHDReasonsKeepTheTypeface(t *testing.T) {
	at := map[string]int{}
	for _, off := range []string{"", "Needs Zoom on", "The bus is the source"} {
		v, f := buck(open("time", "Time and delay", "chosen", 1, 2), func(v *touchui.View) {
			v.Drawer.Rows = hdCtls{hdOff(hdStep("Zoom window at", hdValue("time.zoom_pan", 0, "s", 3), 0), off)}
		})
		p := hdSee(v, f, hal.XRGB8888)
		for _, r := range p.runs {
			if r.S == "Zoom window at" {
				x := (r.Ink.Min.X + r.Ink.Max.X) / 2
				if was, ok := at[r.S]; ok && max(x-was, was-x) > 12 { // the knob's mark stands before the name
					t.Errorf("%q: the name moved from %d to %d", off, was, x)
				}
				at[r.S] = x
			}
		}
		if len(at) != 1 {
			t.Fatalf("%q: no name", off)
		}
	}
}

// The day's Waiting is light, so that it is neither Stopped nor an error.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-409
func TestHDWaitingByDayIsNoError(t *testing.T) {
	for i := range design.Skins {
		if design.Modes[design.Skins[i].Mode] != "Day" {
			continue
		}
		v, f := buck(func(v *touchui.View) { v.Skin, v.Run = i, touchui.Run{State: touchui.Waiting, Note: "x"} })
		p := hdSee(v, f, hal.XRGB8888)
		c := p.fr.HeadCells[touchui.HeadRun]
		if d := render.HDContrast(p.sf.At(c.Max.X-3, c.Min.Y+3), render.RGB(0, 0, 0)); d < 9 {
			t.Errorf("%s: the ground of Waiting has contrast %.1f to black", design.Skins[i].Name, d)
		}
	}
}

// The plot of a Mask workspace without a mask says so; with one it does not.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func TestHDNoMaskIsSaid(t *testing.T) {
	for phase, want := range map[touchui.MaskPhase]bool{touchui.MaskNone: true, touchui.MaskTesting: false} {
		v, f := buck(hdOnly(0), hdMask(phase, 0, 0))
		p := hdSee(v, f, hal.XRGB8888)
		if got := slices.ContainsFunc(p.runs, func(r render.HDTextRun) bool { return r.S == "No mask: nothing is tested" }); got != want {
			t.Errorf("phase %d: said %v", phase, got)
		}
	}
}
