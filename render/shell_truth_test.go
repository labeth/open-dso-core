// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
)

// siUnits scale a figure's prefix.
var siUnits = map[string]float64{"p": 1e-12, "n": 1e-9, "µ": 1e-6, "m": 1e-3, "": 1, "k": 1e3, "M": 1e6}

// quantity reads "1.50 V", "50 µs/div" or "−300 mV" in unit's base.
// TRLC-LINKS: REQ-DSO-331
func quantity(s, unit string) (float64, bool) {
	s = strings.ReplaceAll(s, "−", "-")
	v, u, ok := number(s)
	pre, has := strings.CutSuffix(u, unit)
	k, known := siUnits[pre]
	return v * k, ok && has && known
}

// skinPix is the default skin's token as the display has it.
// TRLC-LINKS: REQ-DSO-322
func skinPix(t *testing.T, name string) uint16 {
	t.Helper()
	c, ok := design.Skins[0].Colour(name)
	if !ok {
		t.Fatalf("no token %q", name)
	}
	return render.Pack565(render.Color(uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)))
}

// truthStates are the plot's states a picture must agree with itself in.
// TRLC-LINKS: REQ-DSO-331
func truthStates() map[string]render.HUD {
	out := map[string]render.HUD{}
	add := func(name string, edit func(h *render.HUD)) {
		h := rendertest.DesignHUD()
		edit(&h)
		out[name] = h
	}
	add("whole record", func(h *render.HUD) { h.TdivS = 2e-3 })
	add("navigator", func(*render.HUD) {})
	add("decode strip", func(h *render.HUD) { h.DecProto, h.DecBaud = 2, 9600 })
	add("strip, zoom", func(h *render.HUD) { h.DecProto, h.DecBaud, h.Zoom = 2, 9600, 5 })
	add("focus", func(h *render.HUD) { h.UI.Layout.Focus = true })
	add("focus, strip", func(h *render.HUD) { h.UI.Layout.Focus, h.DecProto, h.DecBaud = true, 2, 9600 })
	add("super-resolution", func(h *render.HUD) { h.SRActive = true })
	for _, z := range []int{2, 5, 10, 20, 50, 100, 200} {
		add(fmt.Sprintf("zoom %d", z), func(h *render.HUD) { h.Zoom = z })
	}
	add("zoom, panned", func(h *render.HUD) { h.Zoom, h.ZoomOff = 10, 0.03; h.Ch[0].OffV, h.TrigLvlDiv = 0.15, 1.65 })
	add("cursors", func(h *render.HUD) { h.CurOn, h.CurX = true, [2]float64{0.31, 0.64} })
	add("cursors, zoom", func(h *render.HUD) { h.CurOn, h.CurX, h.Zoom = true, [2]float64{0.31, 0.64}, 10 })
	add("trace at the rail", func(h *render.HUD) { h.Ch[1].OffV = -3.2 })
	add("probe, offset", func(h *render.HUD) {
		h.Ch[0].Probe, h.Ch[0].OffV, h.Ch[1].VdivV, h.Ch[1].OffV = 10, 0.37, 0.2, 0.31
	})
	return out
}

// The picture never contradicts itself: every axis number stands on a line
// drawn there, the head's time a division is the ruler's, a channel's volts
// a division its axis's, the level's badge at the head's level, the cursors'
// badges as far apart as their readout says.
// TRLC-LINKS: REQ-DSO-321, REQ-DSO-331
func TestThePictureNeverContradictsItself(t *testing.T) {
	for name, h := range truthStates() {
		t.Run(name, func(t *testing.T) {
			render.ResetShellHold()
			runs, g, sf := drawnTexts(h)
			var lines []int // the graticule's rows, as drawn
			grid := []uint16{skinPix(t, "grid"), skinPix(t, "centre"), skinPix(t, "axis")}
			for y := g.Plot.Min.Y; y < g.Plot.Max.Y; y++ {
				n := 0
				for x := g.Plot.Min.X; x < g.Plot.Max.X; x++ {
					if slices.Contains(grid, render.Pack565(sf.At(x, y))) {
						n++
					}
				}
				if n > g.Plot.Dx()/4 {
					lines = append(lines, y-g.Plot.Min.Y)
				}
			}
			if len(lines) != 9 {
				t.Fatalf("%d lines in the graticule: %v", len(lines), lines)
			}
			plotH := lines[8] + 1
			tdiv, rulerUnit := 0.0, ""
			type tick struct{ x, v float64 }
			var ruler []tick
			var axis [2][]tick
			var level float64
			levelY, badges, dt := -1, []float64{}, 0.0
			for _, r := range runs {
				mid := float64(r.Ink.Min.X+r.Ink.Max.X) / 2
				v, u, num := number(strings.ReplaceAll(r.S, "−", "-"))
				if q, ok := quantity(r.S, "s/div"); ok && r.Ink.Max.Y < 24 {
					tdiv = q
				}
				if q, ok := quantity(r.S, "V"); ok && r.Ink.Max.Y < 24 {
					level = q
				}
				switch {
				case num && r.F == design.Sans11 && r.Ink.In(g.Plot):
					ruler = append(ruler, tick{mid - float64(g.Plot.Min.X), v})
					if u != "" {
						rulerUnit = u
					}
				case num && r.F == design.Sans11 && r.Ink.Max.X <= g.Plot.Min.X:
					axis[0] = append(axis[0], tick{float64(r.Y) + 8 - float64(g.Plot.Min.Y), v})
				case num && r.F == design.Sans11 && r.Ink.Min.X >= g.Plot.Max.X:
					axis[1] = append(axis[1], tick{float64(r.Y) + 8 - float64(g.Plot.Min.Y), v})
				case r.S == "T" && r.Y > g.Plot.Min.Y+5:
					levelY = (r.Ink.Min.Y + r.Ink.Max.Y) / 2
				case (r.S == "A" || r.S == "B") && r.F == design.Sans12B:
					badges = append(badges, mid)
				case strings.HasPrefix(r.S, "Δt "):
					dt, _ = quantity(strings.Join(strings.Fields(r.S)[1:3], " "), "s")
				}
			}
			// the head's time a division, against the ruler
			if len(ruler) < 6 {
				t.Fatalf("%d numbers on the ruler", len(ruler))
			}
			lo, hi := ruler[0], ruler[0]
			for _, k := range ruler {
				if k.x > 60 && k.x < float64(g.Plot.Dx())-70 { // the ones at the ends are pushed in
					if lo.x <= 60 || lo.x >= float64(g.Plot.Dx())-70 || k.x < lo.x {
						lo = k
					}
					if hi.x <= 60 || hi.x >= float64(g.Plot.Dx())-70 || k.x > hi.x {
						hi = k
					}
				}
			}
			scale := siUnits[strings.TrimSuffix(rulerUnit, "s")]
			perDiv := (hi.v - lo.v) * scale / (hi.x - lo.x) * float64(g.Plot.Dx()) / 10
			if math.Abs(perDiv-tdiv) > 0.03*tdiv {
				t.Errorf("the head tells %g s/div, the ruler %g", tdiv, perDiv)
			}
			// the axes, against the grid and the channels
			for ch, a := range axis {
				if len(a) == 0 && !h.UI.Layout.Focus {
					t.Errorf("CH%d has no axis", ch+1)
				}
				c := h.Ch[ch]
				for _, k := range a {
					i := 0
					for n, y := range lines {
						if math.Abs(k.x-float64(y)) < math.Abs(k.x-float64(lines[i])) {
							i = n
						}
					}
					near := 2.0
					if i == 0 || i == 8 { // held inside the plot's ends
						near = 9
					}
					if math.Abs(k.x-float64(lines[i])) > near {
						t.Errorf("CH%d: %g stands at row %.0f, the nearest line at %d", ch+1, k.v, k.x, lines[i])
					}
					line := float64(i)
					want := ((4-line)*c.VdivV - c.OffV) * c.Probe
					if math.Abs(k.v-want) > 0.06*c.VdivV*c.Probe && math.Abs(k.v/1000-want) > 0.06*c.VdivV*c.Probe {
						t.Errorf("CH%d: line %g reads %g, is %g V", ch+1, line, k.v, want)
					}
				}
			}
			// the trigger's level
			if levelY < 0 {
				t.Fatal("no level badge")
			}
			if !h.UI.Layout.Focus {
				src := h.Ch[h.TrigSrc]
				want := (0.5 - (level/src.Probe+src.OffV)/src.VdivV/8) * float64(plotH-1)
				if name != "probe, offset" && math.Abs(float64(levelY-g.Plot.Min.Y)-want) > 3 { // there the HUD's level and place are set apart
					t.Errorf("the head's level %g V is at row %.0f, its badge at %d", level, want, levelY-g.Plot.Min.Y)
				}
			}
			// the cursors
			if h.CurOn {
				if len(badges) != 2 || dt == 0 {
					t.Fatalf("%d cursor badges, a readout of %g s", len(badges), dt)
				}
				shown := math.Abs(badges[1]-badges[0]) / float64(g.Plot.Dx()) * 10 * tdiv
				if math.Abs(shown-dt) > 0.04*10*tdiv {
					t.Errorf("the cursors are %g s apart, their readout says %g", shown, dt)
				}
			}
			if z := h.Zoom; z > 1 { // the zoom says of what
				said := false
				for _, r := range runs {
					said = said || strings.HasPrefix(r.S, fmt.Sprintf("Zoom %d× of ", z))
				}
				if !said && !h.UI.Layout.Focus {
					t.Errorf("no %q in the plot", fmt.Sprintf("Zoom %d× of", z))
				}
			}
		})
	}
}

// The readings in the plot erase no trace: whatever row the traces run
// through, every column of each has its colour as it has without the
// readings, and the readings are written.
// TRLC-LINKS: REQ-DSO-332
func TestReadingsEraseNoTrace(t *testing.T) {
	for _, tc := range []struct {
		name string
		off  [2]float64
	}{
		{"CH2 at the bottom rail", [2]float64{0, -3}},
		{"CH1 at the top rail", [2]float64{1, -2}},
		{"one at each", [2]float64{1, -3}},
		{"off the screen below", [2]float64{0, -9}},
	} {
		h := rendertest.DesignHUD()
		h.Ch[0].OffV, h.Ch[1].OffV = tc.off[0], tc.off[1]
		f := rendertest.DesignFrame()
		for ch := range 2 {
			codes := f.Codes8(ch)
			base := []float64{0, -2}[ch]
			for i := range codes {
				codes[i] = rendertest.Clamp(float64(codes[i]) + 25*(tc.off[ch]-base))
			}
		}
		render.ResetShellHold()
		sf := render.NewImage565(&render.Metrics800x480)
		runs := render.RecordTexts(sf, func() { render.Render(sf, f, h, true) })
		n := 0
		for _, r := range runs {
			if strings.HasSuffix(r.S, "Vpp") {
				n++
				hit := 0
				for y := r.Ink.Min.Y; y < r.Ink.Max.Y; y++ { // a trace behind the reading of the other channel
					for x := r.Ink.Min.X; x < r.Ink.Max.X; x++ {
						for ch := range 2 {
							if r.C != render.ChanColor(ch) && render.Pack565(sf.At(x, y)) == render.Pack565(render.ChanColor(ch)) {
								hit++
							}
						}
					}
				}
				if hit > 0 {
					t.Errorf("%s: %q stands on a trace: %d pixels", tc.name, r.S, hit)
				}
			}
		}
		if n != 2 {
			t.Errorf("%s: %d Vpp readings", tc.name, n)
		}
	}
}

// The readings are of the picture's record whatever scene was drawn before
// it: one whose CH2 is at another V/div leaves nothing behind.
// TRLC-LINKS: REQ-DSO-332, REQ-DSO-021
func TestAScenesReadingsAreItsOwn(t *testing.T) {
	vpp := func(h render.HUD) (out []string) {
		render.ResetShellHold()
		runs, _, _ := drawnTexts(h)
		for _, r := range runs {
			if strings.HasSuffix(r.S, "Vpp") {
				out = append(out, r.S)
			}
		}
		return out
	}
	h := truthStates()["probe, offset"]
	if got := vpp(h); len(got) != 2 || got[1] != "400 mVpp" {
		t.Fatalf("CH2 at 200 mV/div reads %v", got)
	}
	if got := vpp(rendertest.DesignHUD()); len(got) != 2 || got[1] != "2.00 Vpp" {
		t.Errorf("CH2 at 1 V/div after it reads %v", got)
	}
}

// The readings stay where they are while a trace only touches their row now
// and then, and are back at the bottom once it has been free for a while.
// TRLC-LINKS: REQ-DSO-332
func TestReadingsDoNotJump(t *testing.T) {
	render.ResetShellHold()
	row := func(off float64) int {
		h := rendertest.DesignHUD()
		h.Ch[1].OffV = off
		f := rendertest.DesignFrame()
		codes := f.Codes8(1)
		for i := range codes {
			codes[i] = rendertest.Clamp(float64(codes[i]) + 25*(off+2))
		}
		sf := render.NewImage565(&render.Metrics800x480)
		for _, r := range render.RecordTexts(sf, func() { render.Render(sf, f, h, true) }) {
			if strings.HasSuffix(r.S, "Vpp") {
				return r.Y
			}
		}
		t.Fatal("no Vpp reading")
		return 0
	}
	low, high := row(-1), row(-3)
	if high >= low {
		t.Fatalf("a trace at the bottom: the readings at row %d, before at %d", high, low)
	}
	if again := row(-1); again != high {
		t.Errorf("the row free for one picture: the readings moved to %d", again)
	}
	last := 0
	for range 70 {
		last = row(-1)
	}
	if last != low {
		t.Errorf("the row free for long: the readings at %d, not %d", last, low)
	}
}

// A reading of the record from before the trigger now armed is dimmed with
// its trace, and still read.
// TRLC-LINKS: REQ-DSO-304
func TestOldReadingsAreDimmed(t *testing.T) {
	for _, s := range rendertest.ShellScenes() {
		if s.Name != "wait" && s.Name != "arm" && s.Name != "live" {
			continue
		}
		render.ResetShellHold()
		sf := render.NewImage565(&render.Metrics800x480)
		n := 0
		for _, r := range render.RecordTexts(sf, func() { render.Render(sf, s.Frame, s.HUD, true) }) {
			if !strings.HasSuffix(r.S, "Vpp") && !strings.HasSuffix(r.S, "kHz") {
				continue
			}
			n++
			lit := r.C == render.ChanColor(0) || r.C == render.ChanColor(1)
			if lit != (s.Name == "live") {
				t.Errorf("%s: %q lit %v", s.Name, r.S, lit)
			}
		}
		if n != 4 {
			t.Errorf("%s: %d readings", s.Name, n)
		}
	}
}
