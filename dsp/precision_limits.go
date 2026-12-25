// ENGMODEL-OWNER-UNIT: FU-DSO-DSP

package dsp

import "math"

// The CIC3 a board decimates with, alone: its step never leaves the levels it
// goes between. The FIR that flattens its passband (ConditionQ8) overshoots
// them by 7.5 %, which on a screen reads as ringing in the circuit, so no
// record shown goes through it; a spectrum divides the droop out (CIC3Droop).
const (
	// CIC3Bandwidth is its -3 dB frequency, of the output rate.
	CIC3Bandwidth = .262
	// CIC3Passband is where it has lost .24 dB.
	CIC3Passband = .075
	// CIC3Clean is up to where a spectrum of it holds: what folds back on it
	// from past the output rate's half lies 49 dB down there, and less below.
	CIC3Clean = .1346
)

// CIC3Droop is the CIC3's amplitude at frequency f of output rate rate.
// TRLC-LINKS: REQ-DSO-037, REQ-DSO-099
func CIC3Droop(f, rate float64) float64 {
	x := math.Pi * f / rate
	if !(math.Abs(x) > 1e-9) {
		return 1
	}
	s := math.Sin(x) / x
	return s * s * s
}

// CIC3NoiseGain is how much a CIC3 /reduction lowers white noise. It leaves out
// ADC nonlinearity, correlated noise, timing error and Q8 rounding.
// TRLC-LINKS: REQ-DSO-099
func CIC3NoiseGain(reduction int) float64 {
	r := float64(reduction)
	r3 := r * r * r
	return 1 / math.Sqrt(11/(20*r)+1/(4*r3)+1/(5*r3*r*r))
}
