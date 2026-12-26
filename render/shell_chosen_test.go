// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// chosenMost is as many readouts as the panel lets be chosen, of both channels.
var chosenMost = []string{
	"1:pkpk", "1:freq", "2:rms", "1:max", "1:min", "1:mean", "1:rise", "1:fall", "1:duty", "2:period", "2:ovsh", "2:pwid",
}

// chosenTexts are the texts of the design example's picture with Readouts on or
// off and items chosen, and the picture.
// TRLC-LINKS: REQ-DSO-217
func chosenTexts(f *sample.Frame, on bool, items []string, set func(*render.HUD)) ([]string, *render.Image565) {
	render.ResetShellHold()
	h := rendertest.DesignHUD()
	h.ShowMeas, h.MeasItems = on, items
	if set != nil {
		set(&h)
	}
	sf := render.NewImage565(&render.Metrics800x480)
	var out []string
	for _, r := range render.RecordTexts(sf, func() { render.Render(sf, f, h) }) {
		out = append(out, r.S)
	}
	return out, sf
}

// after is the text that follows the one that says name.
// TRLC-LINKS: REQ-DSO-217
func after(texts []string, name string) string {
	if i := slices.Index(texts, name); i >= 0 && i+1 < len(texts) {
		return texts[i+1]
	}
	return "nothing"
}

// Readouts on puts every chosen measurement on SCOPE's picture; off, or with
// their channel off, there is none.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311, REQ-DSO-332
func TestTheChosenReadoutsAreOnThePicture(t *testing.T) {
	f := rendertest.DesignFrame()
	off, plain := chosenTexts(f, false, chosenMost, nil)
	_, none := chosenTexts(f, true, nil, nil)
	if !bytes.Equal(plain.Pix, none.Pix) {
		t.Error("Readouts on with nothing chosen changes the picture")
	}
	on, pic := chosenTexts(f, true, chosenMost, nil)
	if dir := os.Getenv("CHOSEN_SHOTS"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, "chosen.png"), render.EncodePNG(pic), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{
		"Vmax": "3.00 V", "Vmin": "0.00 V", "Vmean": "1.50 V", "Duty": "50.0%",
		"Rise": "<977 ns", "Fall": "<977 ns", "Vrms": "", "Period": "400 µs", "+Width": "", "Overshoot": "— No levels",
	} {
		if slices.Contains(off, name) {
			t.Errorf("Readouts off: %s is on the picture", name)
		}
		if got := after(on, name); got != want && want != "" || got == "nothing" {
			t.Errorf("%s reads %q, want %q", name, got, want)
		}
	}
	if n := strings.Count(strings.Join(on, "\n"), "Vpp"); n != 2 { // the standing readings alone
		t.Errorf("Vpp is written %d times", n)
	}
	hidden, _ := chosenTexts(f, true, chosenMost, func(h *render.HUD) { h.Ch[1].Show = false })
	if slices.Contains(hidden, "Period") || !slices.Contains(hidden, "Rise") {
		t.Errorf("CH2 off: %q", hidden)
	}
}

// The chosen readouts erase no trace: they stand where no trace runs, and the
// plot gives up their rows where it runs everywhere.
// TRLC-LINKS: REQ-DSO-332
func TestTheChosenReadoutsAreOnNoTrace(t *testing.T) {
	m := &render.Metrics800x480
	for _, c := range []struct {
		name   string
		lo, hi uint8
	}{{"in the middle", 100, 150}, {"at the bottom", 28, 120}, {"at the top", 140, 228}, {"at both", 28, 228}} {
		t.Run(c.name, func(t *testing.T) {
			f := rendertest.DesignFrame()
			for ch := range 2 {
				for i := range f.Codes8(ch) {
					f.Codes8(ch)[i] = []uint8{c.lo, c.hi}[i/200%2]
				}
			}
			render.ResetShellHold()
			h := rendertest.DesignHUD()
			h.ShowMeas, h.MeasItems = true, chosenMost
			sf := render.NewImage565(m)
			runs := render.RecordTexts(sf, func() { render.Render(sf, f, h) })
			_, gy, _, gh := render.ShellPlot(m, f, h)
			row := func(code uint8) int { return gy + int((0.5-(float64(code)-128)/200)*float64(gh-1)) }
			found := 0
			for _, r := range runs {
				if !slices.Contains([]string{"Vmax", "Vmin", "Vmean", "Rise", "Fall", "Duty", "Vrms", "Period", "Overshoot", "+Width"}, r.S) {
					continue
				}
				found++
				for y := r.Y + 2; y < r.Y+14; y++ {
					if y >= row(c.hi) && y <= row(c.lo) && y < gy+gh {
						t.Errorf("%s at row %d is on the trace, rows %d to %d", r.S, r.Y, row(c.hi), row(c.lo))
						break
					}
				}
			}
			if found != 10 {
				t.Errorf("%d readouts on the picture, want 10", found)
			}
			if dir := os.Getenv("CHOSEN_SHOTS"); dir != "" {
				name := fmt.Sprintf("chosen_%d_%d.png", c.lo, c.hi)
				if err := os.WriteFile(filepath.Join(dir, name), render.EncodePNG(sf), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// The chosen readouts take no memory of a picture.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-217
func TestTheChosenReadoutsLeaveNoGarbage(t *testing.T) {
	f := rendertest.DesignFrame()
	allocs := func(on bool) float64 {
		h := rendertest.DesignHUD()
		h.ShowMeas, h.MeasItems = on, chosenMost
		sf := render.NewImage565(&render.Metrics800x480)
		render.Render(sf, f, h)
		return testing.AllocsPerRun(20, func() { render.Render(sf, f, h) })
	}
	if off, on := allocs(false), allocs(true); on > off {
		t.Errorf("%v allocations a picture with the readouts, %v without", on, off)
	}
}

// MEASURE's table draws every row the panel gives it, and says which of the
// readouts chosen they are.
// TRLC-LINKS: REQ-DSO-217
func TestMeasureSaysWhichReadoutsItShows(t *testing.T) {
	for _, s := range rendertest.ShellScenes() {
		if s.Name != "shell_ws_measure" {
			continue
		}
		m := *s.HUD.UI.Meas
		m.Stats, m.More = nil, "4–8 of 8"
		for i := range wsview.MeasRows {
			m.Stats = append(m.Stats, wsview.StatRow{Name: fmt.Sprintf("CH1 row%d", i), Now: "1.00 V"})
		}
		s.HUD.UI.Meas = &m
		render.ResetShellHold()
		sf := render.NewImage565(&render.Metrics800x480)
		runs := render.RecordTexts(sf, func() { render.Render(sf, s.Frame, s.HUD) })
		if dir := os.Getenv("CHOSEN_SHOTS"); dir != "" {
			if err := os.WriteFile(filepath.Join(dir, "measure.png"), render.EncodePNG(sf), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		has := func(text string) bool {
			return slices.ContainsFunc(runs, func(r render.TextRun) bool { return r.S == text })
		}
		if !has("4–8 of 8") {
			t.Error("the table does not say which readouts it shows")
		}
		for _, q := range m.Stats {
			if !has(q.Name) {
				t.Errorf("%s is not drawn", q.Name)
			}
		}
		return
	}
	t.Fatal("no MEASURE scene")
}

// After a setting the chosen measurements are dashes until a capture taken at it
// is there, and while the input settles, as Vpp and the frequency beside them
// are; a stopped record keeps its own.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
func TestTheChosenReadoutsAreOfTheSettingsOfNow(t *testing.T) {
	f := rendertest.DesignFrame()
	f.ScaleGen = 7
	at := func(running bool, gen uint64) string {
		texts, _ := chosenTexts(f, true, chosenMost, func(h *render.HUD) { h.Running, h.ScaleGen = running, gen })
		return after(texts, "Vmax")
	}
	if got := at(true, 7); got != "3.00 V" {
		t.Errorf("at the settings: %q", got)
	}
	if got := at(true, 8); got != "—" {
		t.Errorf("after a setting: %q", got)
	}
	if got := at(false, 8); got != "3.00 V" {
		t.Errorf("stopped: %q", got)
	}
	f.Status.Unsettled = true
	if got := at(true, 7); got != "—" {
		t.Errorf("while the input settles: %q", got)
	}
}
