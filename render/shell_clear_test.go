// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"image"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// Nothing runs through a figure of the frame, and no two figures read as
// one.

// A cursor's line runs through no reading, number or badge, wherever it is:
// it goes on above and under them.
// TRLC-LINKS: REQ-DSO-332, REQ-DSO-212
func TestACursorsLineGivesWayToTheReadings(t *testing.T) {
	line := lookPix(t, design.DefaultLook(800), "cursor")
	for _, sr := range []bool{false, true} {
		for typ := range 2 {
			drawn := 0
			for i := range 49 {
				h := rendertest.DesignHUD()
				h.UI.Layout.Skin, h.UI.Layout.Typeface = design.DefaultLook(800).Skin, design.DefaultLook(800).Typeface
				at := float64(i) / 48
				h.CurOn, h.CurType, h.CurX, h.CurY = true, typ, [2]float64{at, 0.5}, [2]float64{at, 0.9}
				h.SRActive, h.SRStatus, h.SRk, h.SRBits = sr, "stacking 12/64", 8, 2.4
				runs, g, sf := drawnTexts(h)
				var cols, rows []int
				if typ == 0 {
					cols = append(cols, g.Plot.Min.X+int(at*float64(g.Plot.Dx()-1)), g.Plot.Min.X+(g.Plot.Dx()-1)/2)
				} else {
					last := float64(g.Plot.Dy() - 1)
					rows = append(rows, g.Plot.Min.Y+int(at*last), g.Plot.Min.Y+int(0.9*last))
				}
				for _, r := range runs {
					if !r.Ink.In(g.Plot) || r.S == "A" || r.S == "B" || render.Pack565(r.C) == line {
						continue
					}
					in := r.Ink.Inset(-1) // the row over the letters and the one under them too
					for _, x := range cols {
						for y := in.Min.Y; x >= in.Min.X && x < in.Max.X && y < in.Max.Y; y++ {
							if on565Pixel(sf, x, y) == line {
								t.Fatalf("time cursor at %.3f: its line is on %q at %d,%d", at, r.S, x, y)
							}
						}
					}
					for _, y := range rows {
						for x := in.Min.X; y >= in.Min.Y && y < in.Max.Y && x < in.Max.X; x++ {
							if on565Pixel(sf, x, y) == line {
								t.Fatalf("volts cursor at %.3f: its line is on %q at %d,%d", at, r.S, x, y)
							}
						}
					}
				}
				for _, x := range cols {
					for y := g.Plot.Min.Y; y < g.Plot.Max.Y; y++ {
						if on565Pixel(sf, x, y) == line {
							drawn++
						}
					}
				}
				for _, y := range rows {
					for x := g.Plot.Min.X; x < g.Plot.Max.X; x++ {
						if on565Pixel(sf, x, y) == line {
							drawn++
						}
					}
				}
			}
			if drawn < 49*150 {
				t.Errorf("cursors %d: only %d pixels of their lines are left", typ, drawn)
			}
		}
	}
}

// beside reports two texts on one row nearer than gap columns.
// TRLC-LINKS: REQ-DSO-321
func beside(a, b image.Rectangle, gap int) bool {
	return a.Min.Y < b.Max.Y && b.Min.Y < a.Max.Y && a.Min.X < b.Max.X+gap && b.Min.X < a.Max.X+gap
}

// The volts at the plot's bottom corners and the times of the ruler beside
// them do not read as one number, at any scale and in every typeface.
// TRLC-LINKS: REQ-DSO-321, REQ-DSO-324
func TestTheCornersNumbersStandApart(t *testing.T) {
	for face, tf := range design.Typefaces {
		for _, tdiv := range []float64{100e-9, 250e-9, 1e-6, 20e-6, 500e-6, 25e-3} {
			for _, vdiv := range []float64{0.05, 0.5, 1, 2, 5} {
				for _, pos := range []float64{0.5, 0.48, 0.3} {
					h := rendertest.DesignHUD()
					h.UI.Layout.Typeface = face
					h.TdivS, h.TrigPosFrac = tdiv, pos
					h.Ch[0].VdivV, h.Ch[1].VdivV = vdiv, vdiv
					runs, g, _ := drawnTexts(h)
					var volts, times []render.TextRun
					for _, r := range runs {
						_, _, ok := number(r.S)
						switch {
						case !ok || r.F != design.Sans11 || r.Y < g.Plot.Max.Y-24 || r.Y > g.Plot.Max.Y:
						case r.Ink.Max.X <= g.Plot.Min.X || r.Ink.Min.X >= g.Plot.Max.X:
							volts = append(volts, r)
						default:
							times = append(times, r)
						}
					}
					if len(times) < 5 {
						t.Fatalf("%s, %g s/div: %d times on the ruler", tf.Name, tdiv, len(times))
					}
					for _, v := range volts {
						for _, x := range times {
							if beside(v.Ink, x.Ink, 7) {
								t.Errorf("%s, %g s/div, %g V/div, trigger at %g: %q beside %q", tf.Name, tdiv, vdiv, pos, v.S, x.S)
							}
						}
					}
				}
			}
		}
	}
}

// Bode's names stand clear of the axes' numbers, whatever the ranges.
// TRLC-LINKS: REQ-DSO-216, REQ-DSO-321
func TestBodesNamesAreClear(t *testing.T) {
	for face, tf := range design.Typefaces {
		for _, r := range [][4]float64{{-20, 0, -90, 0}, {-60, 20, -180, 180}, {-3, 0, -30, 0}, {-110, 6, -360, 45}, {0, 40, 0, 90}} {
			h := rendertest.DesignHUD()
			h.UI = wsview.View{WS: wsview.Spectrum, Layout: wsview.Layout{MenuW: 30, Shell: true, Typeface: face}, Rail: true, Spec: &wsview.SpecPane{Bode: true, BodeIdx: -1, BodeRef: -1}}
			h.ViewMode = 3
			for i := range 25 {
				a := float64(i) / 24
				h.BodeFreq = append(h.BodeFreq, 100*float64(int(1)<<i))
				h.BodeGain, h.BodePhase = append(h.BodeGain, r[1]+a*(r[0]-r[1])), append(h.BodePhase, r[3]+a*(r[2]-r[3]))
			}
			runs, _, _ := drawnTexts(h)
			names := 0
			for _, n := range runs {
				if !strings.HasPrefix(n.S, "Phase · ") && !strings.HasPrefix(n.S, "Gain · ") {
					continue
				}
				names++
				for _, o := range runs {
					if o.S != n.S && beside(n.Ink, o.Ink, 4) {
						t.Errorf("%s, %v: %q at %v touches %q at %v", tf.Name, r, n.S, n.Ink, o.S, o.Ink)
					}
				}
			}
			if names != 2 {
				t.Fatalf("%s: %d names", tf.Name, names)
			}
		}
	}
}

// The byte picker names each knob's own jobs once.
// TRLC-LINKS: REQ-DSO-213, REQ-DSO-214
func TestThePickerNamesEachJobOnce(t *testing.T) {
	runs, _ := shellTexts(shellScene(t, "shell_ws_bus_picker"), design.DefaultLook(800))
	seen := map[string]int{}
	for _, r := range runs {
		if r.Y > 450 {
			seen[r.S]++
		}
	}
	for _, s := range []string{"Adjust or Position", "First byte", "Adjust", "Position", "Trigger on them", "Trigger to centre"} {
		if seen[s] != 1 {
			t.Errorf("%q %d times in the foot: %v", s, seen[s], seen)
		}
	}
}

// The head's rate in the eye is the folded record's, not that of the picture
// behind it.
// TRLC-LINKS: REQ-DSO-215, REQ-DSO-211
func TestTheEyesHeadTellsTheFoldedRecordsRate(t *testing.T) {
	s := shellScene(t, "shell_ws_bus_eye")
	e := *s.HUD.UI.Eye
	e.SampleS, s.HUD.UI.Eye = 2e-9, &e
	runs, _ := shellTexts(s, design.DefaultLook(800))
	for _, r := range runs {
		if r.Y < 24 && strings.Contains(r.S, "MS/s") {
			if !strings.HasPrefix(r.S, "500 MS/s") {
				t.Errorf("the head says %q", r.S)
			}
			return
		}
	}
	t.Error("no rate in the head")
}
