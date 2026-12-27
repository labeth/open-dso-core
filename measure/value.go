// ENGMODEL-OWNER-UNIT: FU-DSO-MEASURE

package measure

import "math"

// Value is r's parameter id (the panel's name of it: "pkpk", "rise"), NaN when
// r has none. What bounds it is BoundOf's to say.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-217
func (r *Result) Value(id string) float64 {
	if r == nil {
		return math.NaN()
	}
	v, ok := 0.0, true
	switch id {
	case "pkpk":
		v = r.Vpp
	case "max":
		v = r.Vmax
	case "min":
		v = r.Vmin
	case "ampl":
		v = r.Vampl
	case "top":
		v = r.Vtop
	case "base":
		v = r.Vbase
	case "mean":
		v, ok = r.Vmean, !r.Unknown(id) // an envelope may not tell it
	case "rms":
		v, ok = r.Vrms, !r.Unknown(id)
	case "acrms":
		v, ok = r.VrmsAC, !r.Unknown(id)
	case "freq":
		v, ok = r.Freq, r.HasTiming
	case "period":
		v, ok = r.Period, r.HasTiming
	case "duty":
		v, ok = r.Duty, r.HasTiming
	case "rise":
		v, ok = r.RiseS, r.RiseS > 0
	case "fall":
		v, ok = r.FallS, r.FallS > 0
	case "pwid":
		v, ok = r.PosWidthS, r.PosWidthS > 0
	case "nwid":
		v, ok = r.NegWidthS, r.NegWidthS > 0
	case "ovsh":
		v, ok = r.Overshoot, r.shootKnown()
	case "prsh":
		v, ok = r.Preshoot, r.shootKnown()
	default:
		ok = false
	}
	if !ok {
		return math.NaN()
	}
	return v
}

// shootKnown reports an overshoot and a preshoot: an envelope alone, or
// the decimated window a fast signal is timed on, holds no edge shape, and a triangle has no levels - unknown, not 0 % (the web shows
// it so).
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-311
func (r *Result) shootKnown() bool {
	return r.HasTiming && !r.ShootUnknown && (!r.EnvTiming && !r.WindowTiming || r.EdgeShape)
}
