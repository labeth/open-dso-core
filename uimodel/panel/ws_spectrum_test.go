// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/instrument"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
)

// SPECTRUM: the peak table finds the square wave's odd harmonics with THD,
// the view list's F5 sets a delta reference (again: off), the source follows
// the VIEW tab, and in Bode the knobs move the marker point by point.
// TRLC-LINKS: REQ-DSO-216
func TestSpectrumTools(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	press(t, c, "f3")
	r.show(toneFrame(""))
	v := c.View().Spec
	if len(v.Rows) < 4 || v.Rows[0].Freq != "1.00 kHz" || v.Rows[0].Harm != "H1" || v.Rows[1].Harm != "H3" || v.Rows[0].Rel != "0.00 dB" ||
		!strings.HasPrefix(v.Readout[2].Text, "THD ") {
		t.Fatalf("peaks %+v readout %+v", v.Rows, v.Readout)
	}
	turn(c, "adjust", 1)
	tapKey(c, KeyF3)
	pickKey(t, c, "Delta")
	if v := c.View().Spec; !v.HasRef || !strings.HasPrefix(v.Marker, "Δ ") {
		t.Fatalf("delta: %+v", v)
	}
	tapKey(c, KeyF3)
	pickKey(t, c, "Delta")
	if v := c.View().Spec; v.HasRef {
		t.Fatal("delta not off")
	}
	c.SheetSet("view.fft_source", nil, "CH2")
	r.show(toneFrame(""))
	if v := c.View().Spec; v.Ch != 1 || v.Rows[0].Freq != "3.00 kHz" {
		t.Fatalf("CH2 source: %+v", v.Rows)
	}
	r.eng.pts = []engine.BodePoint{{FreqHz: 100}, {FreqHz: 1e3, GainDB: -1}, {FreqHz: 1e4, GainDB: -10}}
	press(t, c, "f3", "f3") // spectrogram, Bode
	if v := c.View().Spec; !v.Bode || v.BodeIdx != 2 {
		t.Fatalf("Bode follows the sweep: %+v", v)
	}
	turn(c, "adjust", -2)
	if v := c.View().Spec; v.BodeIdx != 0 || !strings.HasPrefix(v.Marker, "100 Hz") {
		t.Fatalf("Bode marker %d %q", v.BodeIdx, v.Marker)
	}
	if res := c.SheetAction("view.marker", "home"); !res.OK {
		t.Fatalf("Marker row: %+v", res)
	}
	if v := c.View().Spec; v.BodeIdx != 2 {
		t.Fatalf("Marker row: %d, want the sweep followed", v.BodeIdx)
	}
}

// MEASURE: entering with nothing chosen picks Vpp and frequency of the
// shown channels; F4 again shows every value of both channels.
// TRLC-LINKS: REQ-DSO-217
func TestMeasureViews(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	press(t, c, "f4")
	r.show(toneFrame(""))
	v := c.View().Meas
	if len(v.Stats) != 4 || v.Stats[0].Name != "CH1 Vpp" || v.Stats[3].Name != "CH2 Freq" || v.Stats[1].Now != "1.00 kHz" {
		t.Fatalf("stats %+v", v.Stats)
	}
	press(t, c, "f4")
	v = c.View().Meas
	// the web's names, order and columns, preshoot too
	var names []string
	for _, r := range v.AllRows[:v.AllN] {
		names = append(names, r[0])
	}
	want := "Vpp Vmax Vmin Vmean Vrms Freq Period Duty ACrms Vtop Vbase Vampl Rise Fall +Width -Width Overshoot Preshoot"
	if !v.All || v.AllN != len(measParams) || strings.Join(names, " ") != want || v.AllSplit != 9 ||
		v.AllRows[5][1] != "1.00 kHz" || v.AllRows[5][2] != "3.00 kHz" {
		t.Fatalf("all values %d split %d: %q, Freq %+v", v.AllN, v.AllSplit, names, v.AllRows[5])
	}
}

// SPECTRUM's FFT and spectrogram ask for the frames a spectrum can be taken
// of, as the web's FFT does (the full-rate record on short screens, else the
// filtered decimated one), so both surfaces transform the same samples, not
// the live envelope; Bode keeps its own frames.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
func TestSpectrumLeasesSpectrumFrames(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	press(t, c, "f3") // FFT
	n0 := r.eng.specLeases.Load()
	r.show(toneFrame(""))
	if r.eng.specLeases.Load() == n0 {
		t.Fatal("the FFT did not lease spectrum frames")
	}
	press(t, c, "f3") // spectrogram
	n1 := r.eng.specLeases.Load()
	r.show(toneFrame(""))
	if r.eng.specLeases.Load() == n1 {
		t.Fatal("the spectrogram did not lease spectrum frames")
	}
	press(t, c, "f3") // Bode
	n2 := r.eng.specLeases.Load()
	r.show(toneFrame(""))
	if r.eng.specLeases.Load() != n2 {
		t.Fatal("Bode leased spectrum frames")
	}
	// leaving them gives the lease back at once: the decimated spectrum frames
	// are filtered, and MEASURE's statistics took them for 3 s after
	if r.eng.specReleases.Load() != 1 {
		t.Fatalf("Bode: %d releases, want 1", r.eng.specReleases.Load())
	}
	press(t, c, "f3", "f3") // SOUND, then FFT again
	r.show(toneFrame(""))
	press(t, c, "f4") // MEASURE
	r.show(toneFrame(""))
	if r.eng.specReleases.Load() != 2 {
		t.Fatalf("MEASURE: %d releases, want 2", r.eng.specReleases.Load())
	}
}

// Timing taken on a peak-detect envelope holds no edge shape: overshoot is
// unknown ("---"), as rise and fall are and as the web shows it, not "0%";
// a sampled capture's overshoot reads.
// TRLC-LINKS: REQ-DSO-217
func TestOvershootUnknownOnEnvelopeTiming(t *testing.T) {
	i := measIndex("ovsh")
	env := &measure.Result{HasTiming: true, EnvTiming: true}
	if v := measValue(env, i); !math.IsNaN(v) || fmtMeas(i, v, readGrid{}) != "---" {
		t.Fatalf("envelope timing: overshoot %g (%q)", v, fmtMeas(i, v, readGrid{}))
	}
	sampled := &measure.Result{HasTiming: true, Overshoot: 3.5}
	if v := measValue(sampled, i); v != 3.5 {
		t.Fatalf("sampled: overshoot %g", v)
	}
}

// The scope sets the frequency response's channels and clears its points (the
// VIEW tab's Bode rows, as the web's selectors and Clear; the LCD's Bode view
// arms the chosen channels): picking the other row's channel swaps the two,
// the armed state stays, DEFAULT SETUP restores C1 / C2 disarmed and forgets
// the points.
// TRLC-LINKS: REQ-DSO-066
func TestBodeChannelsAndClear(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	r.eng.SetBodeMode(true, 0, 1)
	r.eng.pts = []engine.BodePoint{{FreqHz: 1e3}, {FreqHz: 1e4}}
	r.eng.set(func(st *instrument.Stats) { st.BodePoints = 2 })
	if res := c.SheetSet("view.bode_ref", nil, "C2"); !res.OK {
		t.Fatalf("Bode REF C2: %+v", res)
	}
	if st := r.eng.Snapshot(); st.BodeRef != 1 || st.BodeDut != 0 || st.BodeMode != 1 {
		t.Fatalf("REF C2: ref %d dut %d mode %d, want 1 0 armed", st.BodeRef, st.BodeDut, st.BodeMode)
	}
	if res := c.SheetSet("view.bode_dut", nil, "C2"); !res.OK {
		t.Fatalf("Bode DUT C2: %+v", res)
	}
	if st := r.eng.Snapshot(); st.BodeRef != 0 || st.BodeDut != 1 {
		t.Fatalf("DUT C2: ref %d dut %d, want 0 1", st.BodeRef, st.BodeDut)
	}
	if got := rowText(c, "view.bode_clear"); got != "2 points" {
		t.Fatalf("clear row status %q", got)
	}
	if res := c.SheetAction("view.bode_clear", "clear"); !res.OK || len(r.eng.pts) != 0 {
		t.Fatalf("clear: %+v, %d points left", res, len(r.eng.pts))
	}
	r.eng.SetBodeMode(true, 1, 0)
	c.DefaultSetup()
	if st := r.eng.Snapshot(); st.BodeMode != 0 || st.BodeRef != 0 || st.BodeDut != 1 {
		t.Fatalf("DEFAULT SETUP: mode %d ref %d dut %d", st.BodeMode, st.BodeRef, st.BodeDut)
	}
}

// A marker left above the span a slower timebase gives goes back to the
// largest peak: it named a frequency the spectrum no longer holds, with the
// level of the span's top bin.
// TRLC-LINKS: REQ-DSO-216
func TestSpectrumMarkerOutsideTheSpan(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	press(t, c, "f3")
	r.show(toneFrame(""))
	c.amu.Lock()
	span := c.ana.spec.SpanHz
	c.amu.Unlock()
	c.mu.Lock()
	c.ui.specF, c.ui.specFSet = 0.9*span, true
	c.mu.Unlock()
	slow := toneFrame("")
	slow.SampleS *= 10
	slow.Snapshot.TdivS *= 10
	r.show(slow)
	v := c.View().Spec
	if !v.HasMark || v.MarkHz > span/10 || !v.Rows[0].Sel {
		t.Fatalf("marker at %s of a %s span: %q", si(v.MarkHz, "Hz"), si(span/10, "Hz"), v.Marker)
	}
}

// SPECTRUM's Bode caption names the reference and DUT channels chosen (the
// VIEW tab swaps them), not C1 / C2 always.
// TRLC-LINKS: REQ-DSO-066
func TestBodeCaptionNamesTheChannels(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	press(t, c, "f3", "f3", "f3") // FFT, spectrogram, Bode
	r.eng.SetBodeMode(true, 1, 0)
	if v := c.View().Spec; !v.Bode || !strings.Contains(v.Caption, "(ref C2, DUT C1)") {
		t.Fatalf("sweeping, ref C2 DUT C1: %q", v.Caption)
	}
	r.eng.pts = []engine.BodePoint{{FreqHz: 1e3}, {FreqHz: 1e4}}
	if v := c.View().Spec; v.Caption != "Ref CH2, DUT CH1 · 2 points" {
		t.Fatalf("2 points, ref C2 DUT C1: %q", v.Caption)
	}
}

// The spectrogram's caption names its rows' resolution too: a row is a
// 2048-point stretch of the record, coarser than the peak table's spectrum.
// TRLC-LINKS: REQ-DSO-068, REQ-DSO-216
func TestSpectrogramCaptionNamesTheRowRBW(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	press(t, c, "f3")
	r.show(toneFrame(""))
	c.amu.Lock()
	sp := c.ana.spec
	c.amu.Unlock()
	if v := c.View().Spec; strings.Contains(v.Caption, "rows") {
		t.Fatalf("the FFT view's caption names rows: %q", v.Caption)
	}
	c.mu.Lock()
	c.viewMode = viewSpectrogram
	c.mu.Unlock()
	want := "RBW " + qty(sp.RBWHz, "Hz", 3) + " · rows " + qty(sp.RBWHz*float64(sp.N/framecalc.RowFFT), "Hz", 3)
	if v := c.View().Spec; sp.N < 2*framecalc.RowFFT || !strings.Contains(v.Caption, want) {
		t.Fatalf("spectrogram caption %q, want %q (N %d)", v.Caption, want, sp.N)
	}
}

// The VIEW tab's Peaks listed sets how many peaks the spectrogram's (and the
// FFT's) table lists and the marker steps through: 8 by default, up to 64.
// The table shows eight at a time, its window following the marker, and
// the count survives a restart; Default Setup puts it back to 8.
// TRLC-LINKS: REQ-DSO-216
func TestSpectrumPeakCount(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	press(t, c, "f3", "f3") // SPECTRUM, then the spectrogram
	r.show(toneFrame(""))
	v := c.View().Spec
	if c.viewMode != viewSpectrogram || len(v.Rows) != defPeaks || v.Rows[len(v.Rows)-1].Num != defPeaks {
		t.Fatalf("default table (view %d): %+v", c.viewMode, v.Rows)
	}
	for _, sp := range v.Readout {
		if strings.HasPrefix(sp.Text, "peaks ") {
			t.Fatalf("the default table names a window: %q", sp.Text)
		}
	}
	for _, bad := range []float64{0, maxPeaks + 1} {
		if res := c.SheetSet("view.peaks", bad, ""); res.OK {
			t.Fatalf("%g peaks taken: %+v", bad, res)
		}
	}
	if res := c.SheetSet("view.peaks", 24.0, ""); !res.OK {
		t.Fatalf("24 peaks: %+v", res)
	}
	r.show(toneFrame(""))
	c.amu.Lock()
	n := len(c.ana.peaks)
	c.amu.Unlock()
	if n <= specTableRows || n > 24 {
		t.Fatalf("%d peaks listed, want more than %d and at most 24", n, specTableRows)
	}
	v = c.View().Spec
	if len(v.Rows) != specTableRows || !strings.Contains(v.Readout[len(v.Readout)-1].Text, fmt.Sprintf(" of %d", n)) {
		t.Fatalf("table %+v readout %+v", v.Rows, v.Readout)
	}
	// Adjust steps the marker through every peak; the window keeps it shown.
	c.mu.Lock() // the marker below the first peak
	c.ui.specF, c.ui.specFSet = 0, true
	c.mu.Unlock()
	for i := range n + 2 {
		turn(c, "adjust", 1)
		v = c.View().Spec
		sel := -1
		for _, row := range v.Rows {
			if row.Sel {
				sel = row.Num
			}
		}
		if want := min(i+1, n); sel != want {
			t.Fatalf("step %d: marker on peak %d, want %d (rows %d..%d)", i+1, sel, want, v.Rows[0].Num, v.Rows[len(v.Rows)-1].Num)
		}
	}
	if v.Rows[len(v.Rows)-1].Num != n {
		t.Fatalf("at the last peak the table ends at %d of %d", v.Rows[len(v.Rows)-1].Num, n)
	}
	sv := c.SettingsView()
	if sv.UI.Peaks != 24 {
		t.Fatalf("saved %d peaks", sv.UI.Peaks)
	}
	r2 := newViewRig(t)
	r2.c.ApplySettingsView(sv)
	if got := r2.c.snap().peakN; got != 24 {
		t.Fatalf("restored %d peaks", got)
	}
	c.DefaultSetup()
	if got := c.snap().peakN; got != defPeaks {
		t.Fatalf("Default Setup: %d peaks", got)
	}
	// the factory count is not written: a file without it lists 8
	if sv = c.SettingsView(); sv.UI.Peaks != 0 {
		t.Fatalf("the factory count saved as %d", sv.UI.Peaks)
	}
	r2.c.ApplySettingsView(sv)
	if got := r2.c.snap().peakN; got != defPeaks {
		t.Fatalf("a file without the count: %d peaks", got)
	}
}

// TestPeakStep pins how Adjust walks a peak list in frequency order: from
// the marker's frequency, a detent a peak, stopping on the last, and not at
// all with no peak further that way.
// TRLC-LINKS: REQ-DSO-216
func TestPeakStep(t *testing.T) {
	ps := []Peak{{Freq: 100}, {Freq: 200}, {Freq: 300}, {Freq: 400}}
	for _, tc := range []struct {
		name       string
		f          float64
		dir, steps int
		want       int
		moved      bool
	}{
		{"on a peak, up one", 200, 1, 1, 2, true},
		{"a tone a fraction of a bin off its peak", 203, 1, 1, 2, true},
		{"between peaks, up", 250, 1, 1, 2, true},
		{"between peaks, down", 250, -1, 1, 1, true},
		{"below the list", 0, 1, 1, 0, true},
		{"three detents at once", 100, 1, 3, 3, true},
		{"past the end stops on the last", 300, 1, 5, 3, true},
		{"past the start stops on the first", 300, -1, 9, 0, true},
		{"on the last peak, up", 400, 1, 1, 0, false},
		{"above a shorter list, up", 900, 1, 1, 0, false},
		{"on the first peak, down", 100, -1, 1, 0, false},
		{"no steps is one", 100, 1, 0, 1, true},
	} {
		got, moved := peakStep(ps, tc.f, 7.5, tc.dir, tc.steps)
		if moved != tc.moved || moved && got != tc.want {
			t.Errorf("%s: peak %d moved %v, want %d moved %v", tc.name, got, moved, tc.want, tc.moved)
		}
	}
}

// TestSpectrumAdjustLiveList: a running scope's peak list changes between
// detents; the marker steps on from its frequency and never back, and one
// turn of several detents steps that many peaks.
// TRLC-LINKS: REQ-DSO-216
func TestSpectrumAdjustLiveList(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	press(t, c, "f3", "f3")
	if res := c.SheetSet("view.peaks", 24.0, ""); !res.OK {
		t.Fatalf("24 peaks: %+v", res)
	}
	r.show(toneFrame(""))
	c.amu.Lock()
	full := append([]Peak(nil), c.ana.peaks...)
	c.amu.Unlock()
	if len(full) < 6 {
		t.Fatalf("%d peaks, want at least 6", len(full))
	}
	marker := func() float64 {
		f, _, _, ok := specMarker(&c.ui, &c.ana)
		if !ok {
			t.Fatal("no marker")
		}
		return f
	}
	c.mu.Lock()
	c.ui.specF, c.ui.specFSet = full[3].Freq, true
	c.mu.Unlock()
	// the next frame lists only the two lowest peaks: up has nowhere to go
	c.amu.Lock()
	c.ana.peaks = append([]Peak(nil), full[:2]...)
	c.amu.Unlock()
	turn(c, "adjust", 1)
	if f := marker(); f != full[3].Freq {
		t.Fatalf("with a shorter list the marker moved from %g to %g", full[3].Freq, f)
	}
	// down steps to the nearest lower peak the frame has
	turn(c, "adjust", -1)
	if f := marker(); f != full[1].Freq {
		t.Fatalf("down from %g: %g, want %g", full[3].Freq, f, full[1].Freq)
	}
	// the full list again: one turn of three detents steps three peaks
	c.amu.Lock()
	c.ana.peaks = full
	c.amu.Unlock()
	c.resync()
	c.dispatch("adjust", 1, 3)
	if f := marker(); f != full[4].Freq {
		t.Fatalf("three detents from %g: %g, want %g", full[1].Freq, f, full[4].Freq)
	}
}

// The FFT window is a row of the VIEW tab: its name and the bandwidth it
// gives stand in the caption, the status names it, a setup keeps it and
// Default Setup goes back to Hann. A tone off the bins reads the same level
// through each.
// TRLC-LINKS: REQ-DSO-216, REQ-DSO-070, REQ-DSO-136
func TestFFTWindowRow(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	tapKey(c, KeyF3)
	level := map[string]float64{}
	for _, name := range []string{"Hann", "Flat top", "Rectangular"} {
		if res := c.SheetSet("view.fft_window", nil, name); !res.OK {
			t.Fatal(res.Error)
		}
		r.show(toneFrame(""))
		c.amu.Lock()
		sp := c.ana.spec
		c.amu.Unlock()
		if want := name + " · RBW " + qty(sp.RBWHz, "Hz", 3); !strings.Contains(c.View().Spec.Caption, want) {
			t.Errorf("caption %q does not say %q", c.View().Spec.Caption, want)
		}
		if d, _ := c.Snapshot(); d.FFTWindow != name {
			t.Errorf("the status names %q, not %q", d.FFTWindow, name)
		}
		_, db, _, _ := specMarker(&c.snap().ui, &c.ana)
		level[name] = db
	}
	for name, db := range level { // each window's loss between bins is made good
		if math.Abs(db-level["Flat top"]) > 0.05 {
			t.Errorf("%s reads %.2f dBV, the flat top %.2f", name, db, level["Flat top"])
		}
	}
	v := c.SettingsView()
	tapKey(c, KeyDefaultSetup)
	if got := rowText(c, "view.fft_window"); got != "Hann" {
		t.Errorf("after Default Setup %s", got)
	}
	c.ApplySettingsView(v)
	if got := rowText(c, "view.fft_window"); got != "Rectangular" {
		t.Errorf("restored %s", got)
	}
	v.UI.FFTWindow = 99
	c.ApplySettingsView(v)
	if got := rowText(c, "view.fft_window"); got != "Hann" {
		t.Errorf("window 99 restored as %s", got)
	}
}

// The delta reference is a place on the spectrum: its level is the one there
// now, so a generator turned down moves both ends of the difference.
// TRLC-LINKS: REQ-DSO-216
func TestDeltaReadsTheReferenceNow(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	press(t, c, "f3")
	r.show(toneFrame(""))
	tapKey(c, KeyF3)
	pickKey(t, c, "Delta")
	same := func(when string) {
		t.Helper()
		if v := c.View().Spec; !v.HasRef || !strings.HasSuffix(v.Marker, "  0.00 dB") {
			t.Errorf("%s: the marker on its reference reads %q", when, v.Marker)
		}
	}
	same("as set")
	low := toneFrame("")
	for i, v := range low.Traces[0].Codes8 {
		low.Traces[0].Codes8[i] = uint8(128 + (int(v)-128)/4)
	}
	r.show(low)
	same("a quarter of the signal")
	c.mu.Lock()
	c.ui.specRef = 1e12
	c.mu.Unlock()
	if v := c.View().Spec; !strings.HasSuffix(v.Marker, "  —") {
		t.Errorf("a reference above the span: %q", v.Marker)
	}
}

// With the source channel off the pane says so, not that the record is wrong.
// TRLC-LINKS: REQ-DSO-216
func TestSpectrumOfAChannelOff(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	press(t, c, "f3")
	f := toneFrame("")
	f.Flags |= sample.Envelope
	r.show(f)
	s := c.snap()
	if v := c.specPane(s); !strings.Contains(v.Empty, "roll or envelope") {
		t.Fatalf("an envelope: %q", v.Empty)
	}
	s.chDisp[s.fftSrc] = false
	if v := c.specPane(s); v.Empty != "CH1 is off: turn it on or choose another source" {
		t.Errorf("CH1 off: %q", v.Empty)
	}
}

// The Bode pane names the points 3 dB under the peak on each side it has one,
// and the phase between two points the short way round.
// TRLC-LINKS: REQ-DSO-216
func TestBodeBandAndPhase(t *testing.T) {
	sweep := func(gains ...float64) (pts []engine.BodePoint) {
		for i, g := range gains {
			pts = append(pts, engine.BodePoint{FreqHz: math.Pow(10, float64(i+1)), GainDB: g})
		}
		return pts
	}
	r := newViewRig(t)
	c := r.c
	press(t, c, "f3", "f3", "f3")
	for name, x := range map[string]struct {
		pts  []engine.BodePoint
		want string
	}{
		"low-pass":  {sweep(0, -1, -10, -20), "-3dB high 1 kHz"},
		"high-pass": {sweep(-20, -10, -1, 0), "-3dB low 100 Hz"},
		"band-pass": {sweep(-20, -1, 0, -10), "-3dB low 10 Hz high 10 kHz"},
		"flat":      {sweep(0, -1, 0, -2), "-3dB ---"},
	} {
		r.eng.pts = x.pts
		v := c.View().Spec
		if got := v.Readout[len(v.Readout)-1].Text; strings.ReplaceAll(got, " ", "") != strings.ReplaceAll(x.want, " ", "") {
			t.Errorf("%s: %q, want %q", name, got, x.want)
		}
	}
	r.eng.pts = []engine.BodePoint{{FreqHz: 100, PhaseDeg: 179}, {FreqHz: 200, PhaseDeg: -179}}
	c.mu.Lock()
	c.ui.bodeRef, c.ui.bodeIdx = 0, 1
	c.mu.Unlock()
	if v := c.View().Spec; !strings.HasSuffix(v.Marker, " 2°") {
		t.Errorf("from 179° to -179°: %q", v.Marker)
	}
}

// What the scope writes can be typed back: its minus sign, and the micro sign
// in either of its letters.
// TRLC-LINKS: REQ-DSO-212
func TestTypedAsTheScopeWrites(t *testing.T) {
	for _, x := range []struct {
		text, unit string
		want       float64
	}{{"−20 mV", "V", -.02}, {"5 μs", "s", 5e-6}, {"5 µs", "s", 5e-6}, {"−0x10", "", -16}} {
		if v, err := parseNumber(x.text, x.unit); err != nil || math.Abs(v-x.want) > 1e-12 {
			t.Errorf("%q: %g, %v", x.text, v, err)
		}
	}
	if _, err := parseNumber("−57,600", "V"); err == nil {
		t.Error("a comma that reads two ways is taken after the scope's minus")
	}
}
