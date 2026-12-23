// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
)

// drawnTexts draws the frame of hud over the design's record and gives its
// texts and regions. The scenes before it hold nothing: a hold that ran out
// between the picture and its regions gave another plot than the one drawn.
// TRLC-LINKS: REQ-DSO-321
func drawnTexts(hud render.HUD) ([]render.TextRun, render.ShellRegions, *render.Image565) {
	render.ResetShellHold()
	f := rendertest.DesignFrame()
	f.Snapshot.TdivS = hud.TdivS
	sf := render.NewImage565(&render.Metrics800x480)
	runs := render.RecordTexts(sf, func() { render.Render(sf, f, hud, true) })
	return runs, render.ShellRegionsOf(&render.Metrics800x480, f, hud), sf
}

// number reads an axis number ("-2.55", "2.5 ms") and its unit's scale.
// TRLC-LINKS: REQ-DSO-321
func number(s string) (v float64, unit string, ok bool) {
	n, unit, _ := strings.Cut(s, " ")
	v, err := strconv.ParseFloat(strings.Replace(n, "−", "-", 1), 64)
	return v, unit, err == nil
}

// An offset between whole divisions reads true on the axis: every number is
// within a twentieth of a division of its line's volts, no two alike.
// TRLC-LINKS: REQ-DSO-321
func TestAxisNumbersTellTheOffset(t *testing.T) {
	for _, vdiv := range []float64{2e-3, 5e-3, 10e-3, 20e-3, 50e-3, 0.1, 0.2, 0.5, 1, 2, 5, 10} {
		for _, probe := range []float64{1, 1000} {
			for _, off := range []float64{0, 0.5, -0.5, 1, 0.3178, -3.46, 7.5} {
				h := rendertest.DesignHUD()
				h.Ch[0].VdivV, h.Ch[0].Probe, h.Ch[0].OffV = vdiv, probe, off*vdiv
				h.Ch[1].Show = false
				runs, g, _ := drawnTexts(h)
				scale, seen, n := 1.0, map[string]bool{}, 0
				for _, r := range runs {
					if _, u, ok := number(r.S); ok && u == "mV" && r.F == design.Sans11 {
						scale = 1000
					}
				}
				for _, r := range runs {
					v, _, ok := number(r.S)
					if !ok || r.F != design.Sans11 || r.Ink.Max.X > g.Plot.Min.X {
						continue
					}
					line := math.Round(float64(r.Y+8-g.Plot.Min.Y) * 8 / float64(g.Plot.Dy()-1))
					want := (4 - line - off) * vdiv * probe * scale
					if math.Abs(v-want) > 0.0501*vdiv*probe*scale || seen[r.S] {
						t.Errorf("%g V/div %g×, offset %g divisions: line %g reads %q, is %g (seen before: %v)", vdiv, probe, off, line, r.S, want, seen[r.S])
					}
					seen[r.S], n = true, n+1
				}
				if n < 7 {
					t.Errorf("%g V/div offset %g: %d axis numbers", vdiv, off, n)
				}
			}
		}
	}
}

// The ruler's numbers are round times from the trigger, each over its place in
// the plot, at any trigger position, zoom and pan: a 0 where the trigger is in
// view, no two alike, steps of 1, 2, 2.5 or 5 of a decade.
// TRLC-LINKS: REQ-DSO-321, REQ-DSO-331
func TestRulerTellsTheTime(t *testing.T) {
	units := map[string]float64{"s": 1, "ms": 1e-3, "µs": 1e-6, "ns": 1e-9, "ps": 1e-12}
	for _, tdiv := range []float64{2.5e-9, 1e-6, 500e-6, 2.5e-3, 50} {
		for _, pos := range []float64{0.02, 0.03, 0.5, 0.51, 0.75, 1} {
			for _, z := range []struct {
				zoom int
				pan  float64
			}{{1, 0}, {2, 0}, {50, 0}, {50, 0.02}, {50, -0.38}} {
				h := rendertest.DesignHUD()
				h.TdivS, h.TrigPosFrac, h.Zoom, h.ZoomOff = tdiv, pos, z.zoom, z.pan
				runs, g, _ := drawnTexts(h)
				state := fmt.Sprintf("%g s/div at %g, zoom %d pan %g", tdiv, pos, z.zoom, z.pan)
				var labels []render.TextRun
				unit, zero := 0.0, false
				for _, r := range runs {
					if v, u, ok := number(r.S); ok && r.F == design.Sans11 && r.Ink.In(g.Plot) && r.Y > g.Plot.Max.Y-20 {
						labels = append(labels, r)
						unit = max(unit, units[u])
						zero = zero || v == 0
					}
				}
				left, span := -pos*10*tdiv, 10*tdiv // the plot's left end from the trigger
				if z.zoom > 1 {
					win := float64(5120 / z.zoom) // whole samples of the 5120 the screen has, the record four screens
					span = 10 * tdiv * win / 5120
					left = -0.5*span + z.pan*4*10*tdiv
				}
				var at []float64
				seen := map[string]bool{}
				for _, r := range labels {
					v, _, _ := number(r.S)
					if seen[r.S] {
						t.Errorf("%s: %q twice", state, r.S)
					}
					seen[r.S] = true
					at = append(at, v)
					mid := float64(r.Ink.Min.X+r.Ink.Max.X)/2 - float64(g.Plot.Min.X)
					want := (v*unit - left) / span * float64(g.Plot.Dx())
					if edge := mid < 45 || mid > float64(g.Plot.Dx())-60; !edge && math.Abs(mid-want) > 4 || edge && math.Abs(mid-want) > 45 {
						t.Errorf("%s: %q stands at column %.0f, its time is at %.0f", state, r.S, mid, want)
					}
				}
				if in := left <= 0 && left+span >= 0; in != zero {
					t.Errorf("%s: the trigger in view %v, a 0 on the ruler %v", state, in, zero)
				}
				slices.Sort(at)
				if len(at) < 6 {
					t.Fatalf("%s: %d numbers", state, len(at))
				}
				step := math.Inf(1)
				for i := range at[1:] {
					step = min(step, at[i+1]-at[i])
				}
				m := step / math.Pow(10, math.Floor(math.Log10(step)+1e-6))
				if !slices.ContainsFunc([]float64{1, 2, 2.5, 5}, func(k float64) bool { return math.Abs(m-k) < 0.01 }) {
					t.Errorf("%s: the step is %g", state, step)
				}
				for _, v := range at {
					if k := v / step; math.Abs(k-math.Round(k)) > 0.01 {
						t.Errorf("%s: %g is no multiple of %g", state, v, step)
					}
				}
			}
		}
	}
}

// The zero badges and the level's badge sit on their traces' rows: a trace at
// 0 V runs into its badge, one at the level into the level's, also grounded,
// AC coupled or inverted.
// TRLC-LINKS: REQ-DSO-321
func TestBadgesSitOnTheirTraces(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(c *render.Channel)
	}{
		{"DC", func(*render.Channel) {}},
		{"inverted", func(c *render.Channel) { c.Inv = true }},
		{"GND", func(c *render.Channel) { c.Cpl = 2 }},
	} {
		for ch := range 2 {
			for _, div := range []float64{-3, -0.52, 0, 1.24, 2.8} {
				h := rendertest.DesignHUD()
				h.Ch[1-ch].Show, h.TrigSrc, h.TrigLvlDiv = false, ch, 0
				c := &h.Ch[ch]
				c.OffV = div * c.VdivV
				tc.edit(c)
				if tc.name != "GND" { // the level at 0 V: its row too
					h.TrigLvlDiv = div
				}
				f := rendertest.DesignFrame()
				codes := f.Codes8(ch)
				for i := range codes {
					codes[i] = rendertest.Clamp(128 + 25*div)
				}
				sf := render.NewImage565(&render.Metrics800x480)
				runs := render.RecordTexts(sf, func() { render.Render(sf, f, h, true) })
				g := render.ShellRegionsOf(&render.Metrics800x480, f, h)
				trace := -1
				for y := g.Plot.Min.Y; y < g.Plot.Max.Y && trace < 0; y++ {
					if render.Pack565(sf.At(g.Plot.Max.X-80, y)) == render.Pack565(render.ChanColor(ch)) {
						trace = y
					}
				}
				marks := map[string]string{"1": "zero", "2": "zero", "T": "level"}
				found := 0
				for _, r := range runs {
					if marks[r.S] == "" || r.F != design.Sans12B || r.S == "T" && r.Y < g.Plot.Min.Y+5 {
						continue
					}
					found++
					if mid := (r.Ink.Min.Y + r.Ink.Max.Y) / 2; (tc.name != "GND" || r.S != "T") && (mid < trace-2 || mid > trace+2) {
						t.Errorf("%s CH%d at %g divisions: the %s badge is at row %d, the trace at %d", tc.name, ch+1, div, marks[r.S], mid, trace)
					}
				}
				if trace < 0 || found == 0 {
					t.Errorf("%s CH%d at %g: trace row %d, %d badges", tc.name, ch+1, div, trace, found)
				}
			}
		}
	}
}

// clash is the first pair of texts that touch, or a text drawn over, ""
// when every text of the picture is whole.
// TRLC-LINKS: REQ-DSO-321
func clash(runs []render.TextRun, sf *render.Image565) string {
	for i := range runs {
		if runs[i].Survives(sf) < 0.999 {
			return "drawn over: " + runs[i].S
		}
		for k := range i {
			if runs[i].Ink.Overlaps(runs[k].Ink) {
				return runs[k].S + " under " + runs[i].S
			}
		}
	}
	return ""
}

// With the trigger's badges at any place, the ruler's numbers, the units,
// the zero badges and the focus view's line keep clear of them.
// TRLC-LINKS: REQ-DSO-321
func TestTriggerBadgesHideNoText(t *testing.T) {
	for _, focus := range []bool{false, true} {
		for src := range 2 {
			for _, pos := range []float64{0.02, 0.05, 0.2, 0.5, 0.97, 1} {
				for _, lvl := range []float64{-4, -3.7, 0, 3.6, 4} {
					h := rendertest.DesignHUD()
					h.UI.Layout.Focus = focus
					h.TrigSrc, h.TrigPosFrac, h.TrigLvlDiv = src, pos, lvl
					h.Ch[0].OffV, h.Ch[1].OffV = -lvl, 3.9
					runs, _, sf := drawnTexts(h)
					if c := clash(runs, sf); c != "" {
						t.Errorf("focus %v, CH%d at %g, level %g divisions: %s", focus, src+1, pos, lvl, c)
					}
				}
			}
		}
	}
}

// The cursors' badges and arrows hide no text and no other badge, wherever
// the cursors and the trigger are, and stay in the plot.
// TRLC-LINKS: REQ-DSO-321, REQ-DSO-212
func TestCursorBadgesHideNoText(t *testing.T) {
	places := []float64{-0.1, 0, 0.01, 0.04, 0.2, 0.21, 0.5, 0.97, 1, 1.1}
	for _, focus := range []bool{false, true} {
		for typ := range 2 {
			for i, a := range places {
				for _, b := range places[i:] {
					h := rendertest.DesignHUD()
					h.UI.Layout.Focus = focus
					h.CurOn, h.CurType, h.CurSel = true, typ, i%2
					h.CurX, h.CurY = [2]float64{a, b}, [2]float64{a, b}
					h.TrigPosFrac, h.TrigSrc, h.TrigLvlDiv = min(max(a, 0.02), 1), i%2, 4-8*b
					h.TrigLvlDiv = min(max(h.TrigLvlDiv, -4), 4)
					runs, g, sf := drawnTexts(h)
					if c := clash(runs, sf); c != "" {
						t.Errorf("focus %v, cursors %d at %g and %g: %s", focus, typ, a, b, c)
					}
					for _, r := range runs {
						if (r.S == "A" || r.S == "B") && !r.Ink.In(g.Plot) {
							t.Errorf("focus %v, cursors %d at %g and %g: %s at %v, off the plot", focus, typ, a, b, r.S, r.Ink)
						}
					}
				}
			}
		}
	}
}

// The mask test's and super-res status lines are readable in the plot: they
// hide no other text and nothing hides them, with cursors and in the focus
// view too.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-321
func TestPlotStatusLines(t *testing.T) {
	for _, focus := range []bool{false, true} {
		for _, fail := range []int64{0, 67} {
			for typ := range 2 {
				for _, at := range []float64{0, 0.3, 0.9, 1} {
					h := rendertest.DesignHUD()
					h.UI.Layout.Focus = focus
					h.MaskMode, h.MaskPass, h.MaskFail, h.MaskStopped = 2, 12345, fail, fail > 0
					h.SRActive, h.SRStatus, h.SRk, h.SRBits = true, "stacking 12/64", 8, 2.4
					h.CurOn, h.CurType, h.CurX, h.CurY = true, typ, [2]float64{at, 0.95}, [2]float64{at, 0.95}
					h.TrigLvlDiv, h.Ch[0].OffV = -3.4, -3.4
					runs, _, sf := drawnTexts(h)
					if c := clash(runs, sf); c != "" {
						t.Errorf("focus %v, cursors %d at %g: %s", focus, typ, at, c)
					}
					seen := 0
					for _, r := range runs {
						if strings.HasPrefix(r.S, "MASK pass 12345") || strings.Contains(r.S, "stacking 12/64") {
							seen++
						}
					}
					if seen != 2 {
						t.Errorf("focus %v: %d of the two status lines", focus, seen)
					}
				}
			}
		}
	}
}
