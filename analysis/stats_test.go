// ENGMODEL-OWNER-UNIT: FU-DSO-ANALYSIS

package analysis

import (
	"encoding/json"
	"errors"
	"math"
	"os/exec"
	"testing"
)

// TestStats checks the running figures against a direct two-pass computation,
// including the values that are skipped and an empty or single-value run.
// TRLC-LINKS: REQ-DSO-217
func TestStats(t *testing.T) {
	var s Stats
	if s.N() != 0 || !math.IsNaN(s.Mean()) || !math.IsNaN(s.Min()) || !math.IsNaN(s.Max()) ||
		!math.IsNaN(s.Sdev()) {
		t.Fatalf("empty: N %d mean %v min %v max %v sdev %v", s.N(), s.Mean(), s.Min(), s.Max(), s.Sdev())
	}
	s.Add(math.NaN())
	s.Add(math.Inf(1))
	s.Add(math.Inf(-1))
	if s.N() != 0 {
		t.Fatalf("non-finite values counted: N %d", s.N())
	}
	s.Add(2.5)
	if s.N() != 1 || s.Mean() != 2.5 || s.Min() != 2.5 || s.Max() != 2.5 || !math.IsNaN(s.Sdev()) {
		t.Fatalf("one value: N %d mean %v min %v max %v sdev %v", s.N(), s.Mean(), s.Min(), s.Max(), s.Sdev())
	}
	s.Reset()
	// a frequency read around 1 MHz: Welford keeps the spread exact where a
	// sum of squares (1e12-scale terms) would lose it
	r := rng{s: 99}
	var vals []float64
	for i := range 5000 {
		v := 1e6 + 0.37*r.gauss()
		vals = append(vals, v)
		s.Add(v)
		if i%500 == 0 {
			s.Add(math.NaN()) // a capture without a reading
		}
	}
	mean := 0.0
	for _, v := range vals {
		mean += v
	}
	mean /= float64(len(vals))
	ss := 0.0
	mn, mx := math.Inf(1), math.Inf(-1)
	for _, v := range vals {
		ss += (v - mean) * (v - mean)
		mn, mx = math.Min(mn, v), math.Max(mx, v)
	}
	sd := math.Sqrt(ss / float64(len(vals)-1))
	if s.N() != len(vals) || math.Abs(s.Mean()-mean) > 1e-12*mean || s.Min() != mn || s.Max() != mx ||
		math.Abs(s.Sdev()-sd) > 1e-9 {
		t.Errorf("N %d mean %.12g (%.12g) min %v max %v sdev %.12g (%.12g)", s.N(), s.Mean(), mean, s.Min(), s.Max(), s.Sdev(), sd)
	}
	if math.Abs(s.Sdev()-0.37) > 0.02 {
		t.Errorf("sdev %.4f, want about 0.37", s.Sdev())
	}
	s.Reset()
	if s.N() != 0 || !math.IsNaN(s.Mean()) {
		t.Errorf("after Reset: N %d mean %v", s.N(), s.Mean())
	}
	// identical values: no negative variance from rounding
	for range 1000 {
		s.Add(0.1)
	}
	if s.Sdev() != 0 || s.Mean() != 0.1 {
		t.Errorf("constant: mean %v sdev %v", s.Mean(), s.Sdev())
	}
}

// Two readings, 1 and 2: 0.707 on the screen and on the page, whose own
// statistics (wsmath.js) count the same values.
// TRLC-LINKS: REQ-DSO-217
func TestSdevAsThePage(t *testing.T) {
	for _, vals := range [][]float64{{1, 2}, {1e6, 1e6 + .5, 1e6 - .25, 1e6 + .125, 1e6 + 3}} {
		var s Stats
		for _, v := range vals {
			s.Add(v)
		}
		js, err := json.Marshal(vals)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), "node", "-e", `const { RunStats } = require("./wsmath.js"); const s = new RunStats(); for (const v of `+string(js)+`) s.add(v); console.log(JSON.stringify([s.mean, s.sdev(), s.min, s.max]));`)
		cmd.Dir = "../webclient"
		out, err := cmd.Output()
		if errors.Is(err, exec.ErrNotFound) {
			t.Skip("node is not installed")
		}
		var page [4]float64
		if err := errors.Join(err, json.Unmarshal(out, &page)); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		for k, here := range [4]float64{s.Mean(), s.Sdev(), s.Min(), s.Max()} {
			if math.Abs(here-page[k]) > 1e-12*math.Abs(here) {
				t.Errorf("%v: figure %d is %.15g here, %.15g on the page", vals, k, here, page[k])
			}
		}
		if len(vals) == 2 && math.Abs(s.Sdev()-math.Sqrt(.5)) > 1e-12 {
			t.Errorf("sigma of 1 and 2: %g", s.Sdev())
		}
	}
}
