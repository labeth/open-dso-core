package meas

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/measure"
)

func square(n, period, phase int) []uint8 {
	c := make([]uint8, n)
	for i := range c {
		c[i] = 28
		if ((i + period - phase) % period) < period/2 {
			c[i] = 228
		}
	}
	return c
}

// Delays between two squares 10 samples apart.
// TRLC-LINKS: REQ-DSO-024
func TestDelay(t *testing.T) {
	a, b := square(1000, 100, 0), square(1000, 100, 10)
	for name, want := range map[string]float64{"LRR": 10e-9, "LFF": 10e-9, "SKEW": 10e-9, "PHA": 36} {
		v, ok := Delay(name, a, b, 1000, 1e-9, 500)
		if !ok || math.Abs(v-want) > want*1e-6 {
			t.Errorf("%s: %v %v", name, v, ok)
		}
	}
	if _, ok := Delay("FRR", a, make([]uint8, 1000), 1000, 1e-9, -1); ok {
		t.Error("flat channel has a delay")
	}
	if !IsDelay("PHA") || IsDelay("PKPK") {
		t.Error("IsDelay")
	}
}

// A reading needs what its parameter needs.
// TRLC-LINKS: REQ-DSO-024
func TestReadings(t *testing.T) {
	r := &measure.Result{Vpp: 2, Freq: 1e6, RiseS: 1e-9}
	pk, _ := Lookup("PKPK")
	fr, _ := Lookup("FREQ")
	ri, _ := Lookup("RISE")
	if pk.Legacy(r) != "2.000000E+00V" || fr.Legacy(r) != NoReading || ri.Legacy(r) != "1.000000E-09s" {
		t.Fatal(pk.Legacy(r), fr.Legacy(r), ri.Legacy(r))
	}
	r.HasTiming = true
	if fr.Legacy(r) != "1.000000E+06Hz" || pk.Legacy(nil) != NoReading {
		t.Fatal(fr.Legacy(r))
	}
	r.Duty, r.PosWidthS = 48, 1e-6
	du, _ := Lookup("DUTY")
	wd, _ := Lookup("PWID")
	if c := r.WithClip(true, false); du.Legacy(r) == NoReading || du.Legacy(c) != NoReading || wd.Legacy(c) != NoReading || fr.Legacy(c) == NoReading {
		t.Fatal(du.Legacy(c), wd.Legacy(c), fr.Legacy(c))
	}
	// Clipped, only what the cut leaves whole is answered.
	r = &measure.Result{HasTiming: true, Freq: 1e6, Period: 1e-6, Vpp: 2, RiseS: 1e-9, FallS: 1e-9}
	for i := range Params {
		p := &Params[i]
		_, whole := p.Reading(r)
		_, cut := p.Reading(r.WithClip(true, true))
		if low := p.Name == "PER" || p.Name == "FREQ"; !whole || cut != low {
			t.Errorf("%s: read %v, clipped at both ends %v", p.Name, whole, cut)
		}
	}
	mn, _ := Lookup("MIN")
	me, _ := Lookup("MEAN")
	if c := r.WithClip(false, true); mn.Legacy(c) == NoReading || me.Legacy(c) != NoReading {
		t.Errorf("clipped at the top: min %s, mean %s", mn.Legacy(c), me.Legacy(c))
	}
	if len(Params) != 18 {
		t.Fatal(len(Params))
	}
}

// An edge between the first two samples counts.
// TRLC-LINKS: REQ-DSO-024
func TestTheFirstSamplesEdgeIsFound(t *testing.T) {
	if e := FindEdges([]uint8{0, 200, 200, 0, 0, 200}); e == nil || len(e.Rise) != 2 || e.Rise[0] != .5 || len(e.Fall) != 1 {
		t.Errorf("edges %+v", e)
	}
}
