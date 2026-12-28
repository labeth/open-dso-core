// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERRES

package superres

import (
	"math"
	"testing"
)

// Node-free sanity for the compensation port (the cross-engine truth lives in
// comp_jsparity_test.go): the curve's anchor points, the auto sizing's caps,
// custom tables, missing-table no-op, and Compensate's contract (gap
// preservation, DC preservation, in-band restoration, and the
// return-input-unchanged gates).
// TRLC-LINKS: REQ-DSO-142
func TestCompCurveBasics(t *testing.T) {
	tab := compExampleTable
	if h := CompCalH(0, tab); h != 1 {
		t.Errorf("CalH(0) = %g, want 1", h)
	}
	if h := CompCalH(52e6, tab); h < 1.45 || h > 1.55 { // +3.5 dB probe ground-lead peak
		t.Errorf("CalH(52 MHz) = %g, want ≈ 1.50", h)
	}
	if h := CompCalH(72.8e6, tab); h > 0.73 || h < 0.68 { // ≈ −3 dB first crossing
		t.Errorf("CalH(72.8 MHz) = %g, want ≈ 0.707", h)
	}
	if h := CompCalH(84e6, tab); h < 0.45 || h > 0.50 { // −6.5 dB dip
		t.Errorf("CalH(84 MHz) = %g, want ≈ 0.475", h)
	}
	if h := CompCalH(1e9, tab); h < 1e-4-1e-12 {
		t.Errorf("CalH tail floor broken: %g", h)
	}
	o := CompOpts{} // defaults: fbw 150e6, order 3, eps 0.06, gmax 6
	for f := 0.0; f <= 400e6; f += 1e6 {
		if g := CompGain(f, o, tab); g > 6+1e-12 {
			t.Fatalf("gain %g at %g Hz exceeds gmax", g, f)
		}
	}
	// Gain must be allowed below 1 where |H| > 1 (52 MHz resonance peak).
	if g := CompGain(52e6, o, tab); g >= 1 || g <= 0.5 {
		t.Errorf("CompGain(52 MHz) = %g, want in (0.5, 1)", g)
	}
	// Hc*G within 1 dB of target from 4 MHz to 0.7*fbw for fbw 100e6 and 150e6.
	for _, fbw := range []float64{100e6, 150e6} {
		opt := CompOpts{Fbw: fbw}
		for f := 4e6; f <= 0.7*fbw; f += 0.5e6 {
			hg := CompCalH(f, tab) * CompGain(f, opt, tab)
			ht := CompTargetH(f, fbw, 3)
			if errDb := math.Abs(20 * math.Log10(hg/ht)); errDb >= 1.0 {
				t.Errorf("fbw=%g f=%g: |Hc*G/Ht| err = %.3f dB, want < 1 dB", fbw, f, errDb)
			}
		}
	}
	info := CompFigures(o, tab)
	if info.MeasF3 != 72.8e6 {
		t.Errorf("MeasF3 = %g, want 72.8e6", info.MeasF3)
	}
	if info.RecoveredF3 < 125e6 || info.RecoveredF3 > 140e6 {
		t.Errorf("default recovered −3 dB %g Hz, want ~132.7 MHz", info.RecoveredF3)
	}
	if info.PeakBoostDb < 5 || info.PeakBoostDb > 8 {
		t.Errorf("default peak boost %g dB, want ~6.1 dB", info.PeakBoostDb)
	}
	info200 := CompFigures(CompOpts{Fbw: 200e6}, tab)
	if info200.RecoveredF3 < 160e6 || info200.RecoveredF3 > 180e6 {
		t.Errorf("200 MHz recovered −3 dB %g Hz, want ~170.2 MHz", info200.RecoveredF3)
	}
	if info200.PeakBoostDb < 10 || info200.PeakBoostDb > 12.5 {
		t.Errorf("200 MHz peak boost %g dB, want ~11.1 dB", info200.PeakBoostDb)
	}
	if info80 := CompFigures(CompOpts{Fbw: 80e6}, tab); info80.PeakBoostDb < 0 || info80.PeakBoostDb > 0.5 {
		t.Errorf("80 MHz peak boost %g dB, want 0 dB (cut-only)", info80.PeakBoostDb)
	}
}

// TestCompCustomAndEmptyTable checks a shorter custom table (tail matched at
// its end, computed F3, auto capped at table end) and an empty table (no-op).
// TRLC-LINKS: REQ-DSO-142
func TestCompCustomAndEmptyTable(t *testing.T) {
	// Single-pole 40 MHz response on a 5 MHz grid up to 100 MHz (21 points),
	// without F3 set so compMeasF3 derives it from H.
	h := make([]float64, 21)
	for i := range h {
		f := float64(i) * 5e6
		h[i] = 1 / math.Hypot(1, f/40e6)
	}
	custom := CompTable{Df: 5e6, H: h}
	if got := CompCalH(100e6, custom); math.Abs(got-h[20]) > 1e-12 {
		t.Errorf("CalH at table end = %g, want %g", got, h[20])
	}
	if got := CompCalH(150e6, custom); got >= h[20] || got <= 1e-4 {
		t.Errorf("CalH in tail = %g, want decay below %g", got, h[20])
	}
	info := CompFigures(CompOpts{Fbw: 80e6}, custom)
	if math.Abs(info.MeasF3-40e6) > 1e6 {
		t.Errorf("derived MeasF3 = %g Hz, want ~40 MHz", info.MeasF3)
	}
	// Auto ceiling must stop at the 100 MHz end of custom, not 200 MHz.
	if o := CompAuto(10, 500e6, 0.9, custom); o.Fbw > 100e6+1 {
		t.Errorf("auto fbw = %g Hz, exceeds 100 MHz table end", o.Fbw)
	}
	// Missing/empty table must be a no-op (never falls back to compExampleTable).
	var empty CompTable
	if got := CompCalH(52e6, empty); got != 1 {
		t.Errorf("CompCalH on empty table = %g, want 1", got)
	}
	if got := CompGain(52e6, CompOpts{}, empty); got != 1 {
		t.Errorf("CompGain on empty table = %g, want 1", got)
	}
	if fig := CompFigures(CompOpts{}, empty); fig != (CompInfo{}) {
		t.Errorf("CompFigures on empty table = %+v, want zeros", fig)
	}
	sig := []float32{100, 120, 140, 160, 180, 160, 140, 120, 100, 120, 140, 160, 180, 160, 140, 120}
	if got := Compensate(sig, 1e-9, CompOpts{}, empty); &got[0] != &sig[0] {
		t.Error("Compensate on empty table should return input unchanged")
	}
}

// TRLC-LINKS: REQ-DSO-142
func TestCompAutoCaps(t *testing.T) {
	tab := compExampleTable
	// More bits → monotonically higher RECOVERED −3 dB (fbw itself saturates at
	// the 200 MHz end of the measured table; the shrinking eps keeps buying
	// bandwidth).
	prev := 0.0
	for _, bits := range []float64{1.0, 1.5, 2.3, 3.3, 5} {
		o := CompAuto(bits, 250e6, 0.8, tab)
		info := CompFigures(o, tab)
		if info.RecoveredF3 <= prev {
			t.Errorf("auto recovered −3 dB not monotone: bits=%g f3=%g (prev %g)", bits, info.RecoveredF3, prev)
		}
		if info.PeakBoostDb > o.BudgetDb+0.01 {
			t.Errorf("bits=%g: peak boost %g dB exceeds budget %g dB", bits, info.PeakBoostDb, o.BudgetDb)
		}
		prev = info.RecoveredF3
	}
	// The raw-Nyquist ceiling: a 62.5 MHz Nyquist caps fbw at 50 MHz.
	if o := CompAuto(7, 62.5e6, 0.8, tab); o.Fbw > 0.8*62.5e6+1 {
		t.Errorf("fbw %g exceeds the 0.8·Nyquist cap", o.Fbw)
	}
	// The 200 MHz measured-table ceiling at 1 GS/s (500 MHz Nyquist).
	if o := CompAuto(7, 500e6, 0.8, tab); o.Fbw > 200e6+1 {
		t.Errorf("fbw %g exceeds the 200 MHz table cap", o.Fbw)
	}
	// Small positive budget on the example table stays within its noise budget
	// (cut-only through the 52 MHz resonance peak).
	if o := CompAuto(0.1, 250e6, 0.8, tab); o.Fbw < 40e6-1 || CompFigures(o, tab).PeakBoostDb > o.BudgetDb+0.05 {
		t.Errorf("small-budget auto fbw=%g peak=%g budget=%g", o.Fbw, CompFigures(o, tab).PeakBoostDb, o.BudgetDb)
	}
	// Slow record whose 0.8·Nyquist lies below 40 MHz.
	if o := CompAuto(0, 10e6, 0.8, tab); o.Fbw > 8e6+1 || CompFigures(o, tab).PeakBoostDb < 0 {
		t.Errorf("slow-record auto fbw=%g peak=%g", o.Fbw, CompFigures(o, tab).PeakBoostDb)
	}
	// Low-bandwidth 1× probe (10 MHz single-pole, 60 MHz end) with +1.0 bit:
	// auto must stay within its noise budget (not pinned to a 40 MHz floor).
	h1x := make([]float64, 31)
	for i := range h1x {
		h1x[i] = 1 / math.Hypot(1, float64(i)*2e6/10e6)
	}
	tab1x := CompTable{Df: 2e6, H: h1x}
	o1x := CompAuto(1.0, 250e6, 0.8, tab1x)
	info1x := CompFigures(o1x, tab1x)
	if info1x.PeakBoostDb > o1x.BudgetDb+0.05 || o1x.Fbw >= 40e6 {
		t.Errorf("1× probe auto violated budget: fbw=%g peak=%.2f dB budget=%.2f dB", o1x.Fbw, info1x.PeakBoostDb, o1x.BudgetDb)
	}
	// Zero bits gained (e.g. drizzle): 0 dB boost budget (cut-only, never boosts noise).
	o0 := CompAuto(0, 250e6, 0.8, tab)
	info0 := CompFigures(o0, tab)
	if o0.BudgetDb != 0 || info0.PeakBoostDb != 0 || CompGain(52e6, o0, tab) >= 1 || info0.RecoveredF3 < 65e6 {
		t.Errorf("0-bit auto = (budget=%g peak=%g g52=%g f3=%g), want cut-only 0 dB boost", o0.BudgetDb, info0.PeakBoostDb, CompGain(52e6, o0, tab), info0.RecoveredF3)
	}
}

// TestCompHostileAndFlatTables checks that broken/hostile tables are rejected
// without producing NaN/negative gain, and that a table staying above −3 dB
// reports MeasF3 == 0 rather than inventing a crossing in the 120 MHz tail.
// TRLC-LINKS: REQ-DSO-142
func TestCompHostileAndFlatTables(t *testing.T) {
	bad := []CompTable{
		{Df: math.Inf(1), H: []float64{1, 0.5}},
		{Df: 1e15, H: []float64{1, 0.5}},
		{Df: 1e4, H: []float64{1, 0.5}},
		{Df: 4e6, H: []float64{1, math.NaN(), 0.8}},
		{Df: 4e6, H: []float64{1, math.Inf(1), 0.8}},
		{Df: 4e6, H: []float64{1, -0.06, 0.8}},
		{Df: 4e6, H: []float64{1, 0, 0.8}},
		{Df: 4e6, H: make([]float64, 257)},
		{Df: 4e6, H: []float64{1, 0.8}, F3: math.Inf(1)},
		{Df: 4e6, H: []float64{1, 0.8}, F3: -1},
	}
	for i := range bad[7].H {
		bad[7].H[i] = 1
	}
	for i, bt := range bad {
		if bt.valid() {
			t.Errorf("bad table %d accepted as valid", i)
		}
	}
	// Table staying above −3 dB up to 96 MHz (h[last] = 0.80, F3 = 0): no tail fabrication.
	flatH := make([]float64, 25)
	for i := range flatH {
		flatH[i] = 1 - 0.2*float64(i)/24
	}
	flat := CompTable{Df: 4e6, H: flatH}
	if f3 := CompFigures(CompOpts{Fbw: 96e6}, flat).MeasF3; f3 != 0 {
		t.Errorf("flat table MeasF3 = %g Hz, want 0 (not extrapolated tail)", f3)
	}
}

// TRLC-LINKS: REQ-DSO-142
func TestCompensateContract(t *testing.T) {
	tab := compExampleTable
	const m = 512
	// 84 MHz tone (4 exact cycles across 512 bins) attenuated by the −6.5 dB dip
	// (CalH ≈ 0.48), riding a DC offset, with a gap band.
	const fDip = 84e6
	dt := 4 / (fDip * float64(m))
	att := CompCalH(fDip, tab)
	mean := make([]float32, m)
	for i := range mean {
		mean[i] = float32(128 + 60*att*math.Sin(2*math.Pi*fDip*float64(i)*dt))
	}
	for i := 200; i < 230; i++ {
		mean[i] = -1
	}
	comp := Compensate(mean, dt, CompOpts{}, tab)
	if len(comp) != m {
		t.Fatalf("length changed: %d", len(comp))
	}
	amp := func(a []float32) float64 {
		lo, hi := math.Inf(1), math.Inf(-1)
		for i, v := range a {
			if v < 0 || i >= 200 && i < 230 {
				continue
			}
			lo = math.Min(lo, float64(v))
			hi = math.Max(hi, float64(v))
		}
		return (hi - lo) / 2
	}
	// In-band restoration: the 0.48× dip tone must come back toward unity (>0.85×).
	if got := amp(comp); got < 0.85*60 || got > 1.15*60 {
		t.Errorf("84 MHz tone amplitude after comp = %.1f codes, want ≈ 60", got)
	}
	// Peaked tone at 52 MHz (CalH ≈ 1.50) must be cut back toward unity.
	const fPeak = 52e6
	dtP := 4 / (fPeak * float64(m))
	peaked := make([]float32, m)
	for i := range peaked {
		peaked[i] = float32(128 + 60*CompCalH(fPeak, tab)*math.Sin(2*math.Pi*fPeak*float64(i)*dtP))
	}
	if got := amp(Compensate(peaked, dtP, CompOpts{}, tab)); got < 0.9*60 || got > 1.1*60 {
		t.Errorf("52 MHz peaked tone amplitude after comp = %.1f codes, want ≈ 60", got)
	}
	// Gap pattern preserved exactly.
	for i := range comp {
		if (mean[i] < 0) != (comp[i] < 0) {
			t.Fatalf("gap pattern broken at %d", i)
		}
	}
	// DC/offset preserved: a flat record (no AC content) must come back at the
	// same level — the DC bin is held at unity and G corrects magnitude only.
	flat := make([]float32, 256)
	for i := range flat {
		flat[i] = 173.25
	}
	for i := 60; i < 80; i++ {
		flat[i] = -1
	}
	fc := Compensate(flat, dt, CompOpts{}, tab)
	for i, v := range fc {
		if flat[i] < 0 {
			continue
		}
		if math.Abs(float64(v)-173.25) > 0.05 {
			t.Fatalf("flat record moved at %d: %g, want 173.25", i, v)
		}
	}

	// The unchanged gates return the input slice itself.
	short := []float32{1, 2, 3}
	if got := Compensate(short, dt, CompOpts{}, tab); &got[0] != &short[0] {
		t.Error("short input should be returned unchanged")
	}
	if got := Compensate(mean, 0, CompOpts{}, tab); &got[0] != &mean[0] {
		t.Error("dt=0 input should be returned unchanged")
	}
}

// TestCompSquare10MHz passes an ideal 10 MHz square (odd harmonics up to the
// 500 MHz 1 GS/s Nyquist) through the example table's magnitude response and
// compensates at fbw=150 MHz: peak-to-peak must stay within 10% of the ideal
// square's and overshoot no worse than uncompensated plus 10% of the step.
// TRLC-LINKS: REQ-DSO-142
func TestCompSquare10MHz(t *testing.T) {
	tab := compExampleTable
	const (
		m    = 4096
		cyc  = 8
		f0   = 10e6
		lo   = 80.0
		hi   = 180.0
		mid  = (lo + hi) / 2
		amp  = (hi - lo) / 2
		step = hi - lo
	)
	T := float64(cyc) / f0
	dt := T / float64(m)
	ideal := make([]float32, m)
	uncomp := make([]float32, m)
	for i := range m {
		ph := 2*math.Pi*float64(cyc)*float64(i)/float64(m) + math.Pi/2
		vi, vu := mid, mid
		for h := 1; h <= 49; h += 2 {
			a := (4 * amp / math.Pi) / float64(h)
			s := math.Sin(float64(h) * ph)
			vi += a * s
			vu += a * CompCalH(float64(h)*f0, tab) * s
		}
		ideal[i] = float32(vi)
		uncomp[i] = float32(vu)
	}
	comp := Compensate(uncomp, dt, CompOpts{Fbw: 150e6}, tab)
	stats := func(a []float32) (pp, ov float64) {
		mn, mx := math.Inf(1), math.Inf(-1)
		for _, v := range a {
			fv := float64(v)
			if fv < mn {
				mn = fv
			}
			if fv > mx {
				mx = fv
			}
		}
		return mx - mn, math.Max(mx-hi, lo-mn)
	}
	idealPP, _ := stats(ideal)
	_, uncompOv := stats(uncomp)
	compPP, compOv := stats(comp)
	if math.Abs(compPP-idealPP) > 0.10*idealPP {
		t.Errorf("comp peak-to-peak = %.2f, ideal = %.2f (diff > 10%%)", compPP, idealPP)
	}
	if compOv > uncompOv+0.10*step {
		t.Errorf("comp overshoot = %.2f exceeds uncomp %.2f + 10%% of step (%.2f)", compOv, uncompOv, 0.10*step)
	}
}
