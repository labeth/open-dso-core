// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERRES

package superres

import (
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/labeth/open-dso-core/testenv"
)

// jsOpts is a PARTIAL options object for the JS side: omitempty drops zero
// fields so Object.assign({}, SRCOMP_DEFAULT, opts) fills them — mirroring
// CompOpts' zero-means-default semantics exactly.
// TRLC-LINKS: REQ-DSO-142
type jsOpts struct {
	Fbw   float64 `json:"fbw,omitempty"`
	Eps   float64 `json:"eps,omitempty"`
	Gmax  float64 `json:"gmax,omitempty"`
	Order int     `json:"order,omitempty"`
}

// TRLC-LINKS: REQ-DSO-142
func (o *jsOpts) goOpts() CompOpts {
	if o == nil {
		return CompOpts{}
	}
	return CompOpts{Fbw: o.Fbw, Eps: o.Eps, Gmax: o.Gmax, Order: o.Order}
}

// TRLC-LINKS: REQ-DSO-142
type autoCase struct {
	Table      int     `json:"table"`
	BitsGained float64 `json:"bitsGained"`
	RawNyqHz   float64 `json:"rawNyqHz"`
	Spend      float64 `json:"spend"`
}

// TRLC-LINKS: REQ-DSO-142
type compCase struct {
	Table  int       `json:"table"`
	Mean   []float32 `json:"mean"`
	DtFine float64   `json:"dtFine"`
	Opts   *jsOpts   `json:"opts,omitempty"`
	Auto   *autoCase `json:"auto,omitempty"`
}

// TestCompParityJS pins the Go falloff-compensation port to the JS reference
// (../webclient/superres_comp.js) run under node: the gain/cal/target curves
// on a dense frequency grid, the filter figures (including measF3), the
// auto-sizing (bandwidth-cap / floor / bisection) results, and the full
// srCompensate pipeline on synthetic stacks with gaps — across the example
// 51-point table, a shorter 5 MHz synthetic table without explicit F3, and an
// empty table. Curve agreement is required to 1e-9 (relative); the end-to-end
// compensated arrays to one float32 ULP (both engines round the same
// ~1e-10-agreeing float64 stream to float32 independently). Skips when node is
// unavailable (a hard failure under CI_REQUIRE_BROWSER=1).
// TRLC-LINKS: REQ-DSO-142
func TestCompParityJS(t *testing.T) {
	testenv.NeedNode(t)
	node, _ := exec.LookPath("node")

	// Tables: 0 = present bench's 51-point example, 1 = a 21-point 5 MHz table
	// up to 100 MHz with no explicit F3 (exercises derived measF3 and a 100 MHz
	// tail boundary), 2 = empty table (exercises the uncompensated no-op),
	// 3 = 1× low-BW 10 MHz probe up to 60 MHz (exercises auto below 40 MHz),
	// 4 = flat/high-BW 96 MHz table staying above −3 dB (exercises measF3 == 0).
	altH := make([]float64, 21)
	for i := range altH {
		f := float64(i) * 5e6
		u := (f - 35e6) / 12e6
		altH[i] = (1 + 0.15*math.Exp(-u*u)) / math.Hypot(1, f/55e6)
	}
	altH[0] = 1
	probe1xH := make([]float64, 31)
	for i := range probe1xH {
		probe1xH[i] = 1 / math.Hypot(1, float64(i)*2e6/10e6)
	}
	flat96H := make([]float64, 25)
	for i := range flat96H {
		flat96H[i] = 1 - 0.2*float64(i)/24
	}
	tables := []CompTable{
		compExampleTable,
		{Df: 5e6, H: altH},
		{},
		{Df: 2e6, H: probe1xH},
		{Df: 4e6, H: flat96H},
	}

	// Frequency grid: the whole 0..200 MHz cal + tail band at 0.25 MHz, the cal
	// table boundaries (100 and 200 MHz) at ±ULP-ish offsets, negatives (even
	// symmetry), and off-grid irrational-ish points.
	var freqs []float64
	for i := range 1601 {
		freqs = append(freqs, float64(i)*0.25e6)
	}
	for i := 1; i <= 26; i++ {
		freqs = append(freqs, -float64(i)*9.7e6)
	}
	freqs = append(freqs, 99.999999e6, 100e6, 100.000001e6, 199.999999e6, 200e6, 200.000001e6, 52e6, 72.8e6, 84e6, 168e6, 3.999999e6, 1.2345678e6, 399.9e6, 500e6)

	type curveCase struct {
		Table int     `json:"table"`
		Opts  *jsOpts `json:"opts,omitempty"`
	}
	curves := []curveCase{
		{0, nil},                 // pure defaults (fbw 150e6) on example table
		{0, &jsOpts{Fbw: 80e6}},  // fixed-fbw cut-only path (peak boost 0 dB)
		{0, &jsOpts{Fbw: 100e6}}, // fixed-fbw path (the web's non-auto mode)
		{0, &jsOpts{Fbw: 200e6}}, // top of the measured table (extended scan)
		{0, &jsOpts{Fbw: 150e6, Eps: 0.03, Gmax: 12, Order: 2}},
		{1, &jsOpts{Fbw: 90e6}}, // alternate table (5 MHz grid, 100 MHz end, derived F3)
		{1, &jsOpts{Fbw: 150e6}},
		{2, nil}, // empty table (identity gain, zero figures)
		{3, &jsOpts{Fbw: 20e6}},
		{4, &jsOpts{Fbw: 96e6}}, // stays above −3 dB inside table (measF3 == 0)
	}
	autos := []autoCase{
		{0, 0, 250e6, 0.8},   // no measured bits → 0 dB cut-only budget
		{0, 1.0, 250e6, 0.8}, // modest bit budgets across the dip/peak band
		{0, 1.5, 250e6, 0.8},
		{0, 2.3, 250e6, 0.8},
		{0, 3.3, 250e6, 0.8},
		{0, 5.0, 250e6, 0.8},
		{0, 7.0, 250e6, 0.9},  // high budget → the 200 MHz table-end ceiling
		{0, 3.3, 62.5e6, 0.8}, // low raw Nyquist → the 0.8·Nyq bandwidth cap
		{0, 3.3, 40e6, 0.8},   // low Nyquist ceiling
		{0, 0, 10e6, 0.8},     // slow record + 0 bits
		{0, 2.3, 0, 0},        // rawNyq/spend fallbacks (250e6 / 0.8)
		{0, 5.0, 500e6, 0.65},
		{1, 3.0, 250e6, 0.8}, // alternate table: bisection and 100 MHz end ceiling
		{1, 8.0, 500e6, 0.9},
		{2, 2.3, 250e6, 0.8}, // empty table
		{3, 0, 250e6, 0.8},   // 1× probe with 0 bits gained (cut-only)
		{3, 1.0, 250e6, 0.8}, // 1× probe with +1 bit (below 40 MHz)
		{4, 2.0, 250e6, 0.8}, // flat 96 MHz table
	}

	// srCompensate cases: gaps (leading/mid/trailing), a non-pow2 length that
	// rounds the FFT DOWN (M=520 → N=512), a clean pow2 record, the alternate
	// table, and the return-input-unchanged gates (empty table, all-gap, short,
	// dt=0).
	mkTone := func(m int, dt float64, gaps [][2]int) []float32 {
		out := make([]float32, m)
		for i := range m {
			ti := float64(i) * dt
			v := 128 + 70*math.Sin(2*math.Pi*21e6*ti) + 25*math.Sin(2*math.Pi*55e6*ti+0.7)
			if i > m/2 {
				v += 40 // a step, so the endpoint detrend path is exercised
			}
			out[i] = float32(v)
		}
		for _, g := range gaps {
			for i := g[0]; i < g[1] && i < m; i++ {
				out[i] = -1
			}
		}
		return out
	}
	allGap := make([]float32, 32)
	for i := range allGap {
		allGap[i] = -1
	}
	fine16 := 1e-9 / 16
	comps := []compCase{
		{
			Table: 0, Mean: mkTone(300, fine16, [][2]int{{0, 3}, {40, 55}, {297, 300}}), DtFine: fine16,
			Auto: &autoCase{0, 2.3, 250e6, 0.8},
		},
		{Table: 0, Mean: mkTone(256, 2e-9/32, nil), DtFine: 2e-9 / 32, Opts: &jsOpts{Fbw: 150e6}},
		{Table: 0, Mean: mkTone(520, fine16, [][2]int{{100, 104}}), DtFine: fine16, Opts: &jsOpts{Fbw: 100e6}},
		{Table: 0, Mean: mkTone(256, fine16, nil), DtFine: fine16, Opts: &jsOpts{Fbw: 200e6}},
		{Table: 1, Mean: mkTone(256, fine16, [][2]int{{10, 15}}), DtFine: fine16, Auto: &autoCase{1, 3.0, 250e6, 0.8}},
		{Table: 2, Mean: mkTone(64, fine16, nil), DtFine: fine16}, // empty table → input unchanged
		{Table: 0, Mean: allGap, DtFine: fine16},                  // all-gap → input unchanged
		{Table: 0, Mean: mkTone(7, fine16, nil), DtFine: fine16},  // <8 bins → input unchanged
		{Table: 0, Mean: mkTone(64, fine16, nil), DtFine: 0},      // dt gate → input unchanged
	}

	payload, err := json.Marshal(map[string]any{
		"tables": tables, "freqs": freqs, "curves": curves, "autos": autos, "comps": comps,
	})
	if err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(t.TempDir(), "comp.json")
	if err := os.WriteFile(tmp, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), node, "comp_parity_driver.cjs", tmp, testenv.WebDir(t)).CombinedOutput()
	if err != nil {
		t.Fatalf("node driver failed: %v\n%s", err, out)
	}
	var js struct {
		Curves []struct {
			Gain        []float64 `json:"gain"`
			Cal         []float64 `json:"cal"`
			Target      []float64 `json:"target"`
			PeakBoostDb float64   `json:"peakBoostDb"`
			RecoveredF3 float64   `json:"recoveredF3"`
			MeasF3      float64   `json:"measF3"`
		} `json:"curves"`
		Autos []struct {
			Fbw         float64 `json:"fbw"`
			Eps         float64 `json:"eps"`
			Gmax        float64 `json:"gmax"`
			BudgetDb    float64 `json:"budgetDb"`
			PeakBoostDb float64 `json:"peakBoostDb"`
			RecoveredF3 float64 `json:"recoveredF3"`
			MeasF3      float64 `json:"measF3"`
		} `json:"autos"`
		Comps []struct {
			Comp []float64 `json:"comp"`
		} `json:"comps"`
	}
	if err := json.Unmarshal(out, &js); err != nil {
		t.Fatalf("bad driver output: %v\n%s", err, out)
	}

	// near asserts |a-b| within 1e-9 relative (1e-9 absolute below 1).
	near := func(what string, a, b float64) {
		t.Helper()
		tol := 1e-9 * math.Max(1, math.Max(math.Abs(a), math.Abs(b)))
		if math.Abs(a-b) > tol || math.IsNaN(a) != math.IsNaN(b) {
			t.Errorf("%s: go=%.15g js=%.15g (Δ=%.3g)", what, a, b, a-b)
		}
	}

	if len(js.Curves) != len(curves) {
		t.Fatalf("curve count %d vs %d", len(js.Curves), len(curves))
	}
	for ci, c := range curves {
		tab := tables[c.Table]
		o := c.Opts.goOpts()
		jc := js.Curves[ci]
		od := o.withDefaults()
		for fi, f := range freqs {
			near("gain", CompGain(f, o, tab), jc.Gain[fi])
			near("calH", CompCalH(f, tab), jc.Cal[fi])
			near("targetH", CompTargetH(f, od.Fbw, od.Order), jc.Target[fi])
			if t.Failed() {
				t.Fatalf("curve %d (table %d) diverged first at f=%g", ci, c.Table, f)
			}
		}
		info := CompFigures(o, tab)
		near("peakBoostDb", info.PeakBoostDb, jc.PeakBoostDb)
		near("recoveredF3", info.RecoveredF3, jc.RecoveredF3)
		near("measF3", info.MeasF3, jc.MeasF3)
	}

	if len(js.Autos) != len(autos) {
		t.Fatalf("auto count %d vs %d", len(js.Autos), len(autos))
	}
	for ai, a := range autos {
		tab := tables[a.Table]
		o := CompAuto(a.BitsGained, a.RawNyqHz, a.Spend, tab)
		ja := js.Autos[ai]
		near("auto.fbw", o.Fbw, ja.Fbw)
		near("auto.eps", o.Eps, ja.Eps)
		near("auto.gmax", o.Gmax, ja.Gmax)
		near("auto.budgetDb", o.BudgetDb, ja.BudgetDb)
		info := CompFigures(o, tab)
		near("auto.peakBoostDb", info.PeakBoostDb, ja.PeakBoostDb)
		near("auto.recoveredF3", info.RecoveredF3, ja.RecoveredF3)
		near("auto.measF3", info.MeasF3, ja.MeasF3)
		if t.Failed() {
			t.Fatalf("auto case %d (table=%d bits=%g nyq=%g spend=%g) diverged", ai, a.Table, a.BitsGained, a.RawNyqHz, a.Spend)
		}
	}

	if len(js.Comps) != len(comps) {
		t.Fatalf("comp count %d vs %d", len(js.Comps), len(comps))
	}
	for ci, cc := range comps {
		tab := tables[cc.Table]
		var o CompOpts
		if cc.Auto != nil {
			o = CompAuto(cc.Auto.BitsGained, cc.Auto.RawNyqHz, cc.Auto.Spend, tab)
		} else {
			o = cc.Opts.goOpts()
		}
		got := Compensate(cc.Mean, cc.DtFine, o, tab)
		want := js.Comps[ci].Comp
		if len(got) != len(want) {
			t.Fatalf("comp %d length %d vs %d", ci, len(got), len(want))
		}
		var maxD float64
		for i := range got {
			if (cc.Mean[i] < 0) != (want[i] == -1) || (got[i] == -1) != (want[i] == -1) {
				t.Fatalf("comp %d gap pattern mismatch at %d: go=%g js=%g", ci, i, got[i], want[i])
			}
			d := math.Abs(float64(got[i]) - want[i])
			if d > maxD {
				maxD = d
			}
			// One float32 ULP at full code scale: both engines round a float64
			// stream agreeing to ~1e-10 into float32; only boundary values can
			// land one quantum apart.
			if d > 1e-4 {
				t.Fatalf("comp %d value mismatch at %d: go=%g js=%g (Δ=%.3g)", ci, i, got[i], want[i], d)
			}
		}
		t.Logf("comp case %d: max |Δ| = %.3g (n=%d)", ci, maxD, len(got))
	}
}
