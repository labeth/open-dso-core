// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"image"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// hdHertz reads a frequency of the ruler: "2.5" in the ruler's unit, or
// "200 kHz".
// TRLC-LINKS: REQ-DSO-403
func hdHertz(s string, unit float64) (float64, bool) {
	num, own, has := strings.Cut(s, " ")
	if has {
		u, ok := map[string]float64{"mHz": 1e-3, "Hz": 1, "kHz": 1e3, "MHz": 1e6, "GHz": 1e9}[own]
		if !ok {
			return 0, false
		}
		unit = u
	}
	x, err := strconv.ParseFloat(strings.Replace(num, "−", "-", 1), 64)
	return x * unit, err == nil
}

// hdSpecTruth checks the FFT's picture against its view: each number of both
// scales stands at its place, each peak's name over its peak, the marker's flag
// at the marker, and the window with its resolution is written.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func hdSpecTruth(t *testing.T, name string, v *touchui.View, p *hdSeen) {
	t.Helper()
	x, plot, ax := &v.FFT, p.fr.Plot, v.FreqAxis()
	if x.Empty != "" {
		if !p.text(plot, x.Empty) {
			t.Errorf("%s: nothing says %q", name, x.Empty)
		}
		return
	}
	foot := image.Rect(plot.Min.X, plot.Max.Y-18, plot.Max.X, plot.Max.Y)
	unit := 0.
	for _, r := range p.runs {
		if u, ok := map[string]float64{"Hz": 1, "kHz": 1e3, "MHz": 1e6, "GHz": 1e9}[r.S]; ok && r.Ink.In(foot) {
			unit = u
		}
	}
	at := func(hz float64) float64 { return float64(plot.Min.X) + ax.Part(hz)*float64(plot.Dx()) }
	names := map[string]float64{}
	for _, k := range x.Peaks {
		names[k.Name] = at(k.Frequency.V)
	}
	n, levels, scaled, window := 0, 0, false, false
	for _, r := range p.runs {
		mid := float64(r.Ink.Min.X+r.Ink.Max.X) / 2
		window = window || strings.Contains(r.S, v.SpecMark(touchui.SpecWindow).Text+", RBW ")
		scaled = scaled || r.S == "dBV, 0 is 1 V rms"
		if !r.OnPlot {
			continue
		}
		if r.Ink.In(foot) {
			if hz, ok := hdHertz(r.S, unit); ok {
				n++
				if want := at(hz); math.Abs(mid-want) > 14 { // the first moves aside for the edge
					t.Errorf("%s: %s stands at column %g, its place is %g", name, r.S, mid, want)
				}
			}
			continue
		}
		if want, ok := names[r.S]; ok && math.Abs(mid-want) > 24 {
			t.Errorf("%s: %s stands at column %g, its peak at %g", name, r.S, mid, want)
		}
		if db, err := strconv.ParseFloat(strings.Replace(r.S, "−", "-", 1), 64); err == nil && r.Room.Min.X == plot.Min.X+9 {
			levels++
			if got, want := (r.Ink.Min.Y+r.Ink.Max.Y)/2, p.fr.SpecY((db-x.Top.V)/x.PerDiv.V); got < want-2 || got > want+2 {
				t.Errorf("%s: %s dBV is in row %d, its level in %d", name, r.S, got, want)
			}
		}
	}
	if n < 2 || levels < 5 || !scaled || !window {
		t.Errorf("%s: %d frequencies, %d levels, unit %t, window %t", name, n, levels, scaled, window)
	}
	for i := range v.Marks {
		if m := &v.Marks[i]; m.ID != "" && !v.State.Print && m.From[0] >= 0 && m.From[0] <= 1 {
			want := float64(plot.Min.X) + m.From[0]*float64(plot.Dx())
			ok := false
			for _, k := range p.marks {
				if k.Kind == "tag" && math.Abs(float64(k.R.Min.X+k.R.Max.X)/2-want) < 20 {
					ok = true
				}
			}
			if !ok {
				t.Errorf("%s: no flag of %s at column %g", name, m.Text, want)
			}
		}
	}
	if touchui.PeakTable(&p.fr, v).Empty() {
		return
	}
	for i := range min(touchui.PeakRows, len(x.Peaks)) { // the table has the same peaks
		k := x.Peaks[touchui.PeakFirst(x)+i]
		if !p.text(p.fr.Drawer, k.Name) {
			t.Errorf("%s: the table has no %s", name, k.Name)
		}
	}
}

// The head's time/div is that of what is drawn: in the zoom the zoomed one,
// with the factor and the time/div that is set, and the ruler has the same.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-404
func TestHDZoomSaysWhatIsDrawn(t *testing.T) {
	v, f := buck(hdZoom)
	p := hdSee(v, f, hal.XRGB8888)
	head := p.in(p.fr.HeadCells[touchui.HeadTime])
	for _, want := range []string{"500", "ns", "/div", "10× of 5.00 µs"} {
		if !strings.Contains(head, want) {
			t.Errorf("the head says %q, without %q", head, want)
		}
	}
	sec, ok := p.seconds(t, v)
	if !ok {
		t.Fatal("no ruler")
	}
	if got := (sec(1) - sec(0)) * p.fr.DivPx; math.Abs(got/v.Time.Zoomed.V-1) > .02 {
		t.Errorf("a division is %g s by the ruler, %g by the head", got, v.Time.Zoomed.V)
	}
}

// The mask's band is where the view has it and nowhere else, and a failure
// stands at its place with its words; on the hardware's plane no part of the
// band is filled.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402, REQ-DSO-403
func TestHDMaskIsWhereItIs(t *testing.T) {
	v, f := hdMasked(touchui.MaskFailed, 100, 1)
	v.State.On = [4]bool{} // the band alone
	with := hdSee(v, f, hal.XRGB8888)
	none := *v
	none.Mask.Low, none.Mask.High = nil, nil
	without := hdSee(&none, f, hal.XRGB8888)
	m, plot, told := &v.Mask, with.fr.Plot, with.mark("failed")
	banded := func(x, y int) bool { // there or beside it: the grid has pixels of its own
		for k := range 9 {
			if q := image.Pt(x-1+k%3, y-1+k/3); with.sf.At(q.X, q.Y) != without.sf.At(q.X, q.Y) {
				return true
			}
		}
		return false
	}
	at := with.fr.TimeX((m.FailedAt[0]+m.FailedAt[1])/2, v.Window)
	for x := plot.Min.X + 2; x < plot.Max.X-2; x += 7 {
		if max(x-at, at-x) < 12 {
			continue // tinted, half a division beyond the band
		}
		i := (x - plot.Min.X) * len(m.Low) / plot.Dx()
		lo, hi := m.Low[i], m.High[i]
		in := [2]float32{lo, hi}
		for j := max(i-3, 0); j < min(i+4, len(m.Low)); j++ { // where it is steep a column has several
			lo, hi = min(lo, m.Low[j]), max(hi, m.High[j])
			in = [2]float32{max(in[0], m.Low[j]), min(in[1], m.High[j])}
		}
		top, bot := with.fr.LevelY(float64(hi)), with.fr.LevelY(float64(lo))
		mid := with.fr.LevelY(float64(in[0]+in[1]) / 2)
		if in[0] < in[1] && !image.Pt(x, mid).In(told) && mid > plot.Min.Y && mid < plot.Max.Y && !banded(x, mid) {
			t.Errorf("column %d: no band in row %d", x, mid)
		}
		for y := plot.Min.Y; y < plot.Max.Y; y++ {
			if (y < top-1 || y > bot+1) && with.sf.At(x, y) != without.sf.At(x, y) {
				t.Fatalf("column %d: something of the mask in row %d, its band is %d to %d", x, y, top, bot)
			}
		}
	}
	if b := with.mark("failed"); b.Empty() || at-b.Max.X > 40 || b.Overlaps(image.Rect(at-8, 0, at+8, 600)) || !with.text(b, "Failed here") {
		t.Errorf("the failure at column %d is told at %v", at, b)
	}
}
