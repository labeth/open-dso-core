// ENGMODEL-OWNER-UNIT: FU-DSO-MEASURE

package measure

import "math"

// The parameters that more than one rule names, by the panel's names.
const (
	idBase = "base"
	idMean = "mean"
	idRise = "rise"
	idFall = "fall"
	idOver = "ovsh"
	idPre  = "prsh"
)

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
	case idBase:
		v = r.Vbase
	case idMean:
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
	case idRise:
		v, ok = r.RiseS, r.RiseS > 0
	case idFall:
		v, ok = r.FallS, r.FallS > 0
	case "pwid":
		v, ok = r.PosWidthS, r.PosWidthS > 0
	case "nwid":
		v, ok = r.NegWidthS, r.NegWidthS > 0
	case idOver:
		v, ok = r.Overshoot, r.shootKnown()
	case idPre:
		v, ok = r.Preshoot, r.shootKnown()
	default:
		ok = false
	}
	if !ok {
		return math.NaN()
	}
	return v
}

// shootKnown reports an overshoot and a preshoot: the record holds an edge (one
// is enough: a single step has them) of a signal that settles at a top and a base,
// and its shape. An envelope alone, or the decimated window a fast signal is timed
// on, holds no edge shape, and a triangle has no levels - unknown, not 0 %.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-311
func (r *Result) shootKnown() bool {
	return (r.HasTiming || r.RiseS > 0 || r.FallS > 0) && !r.ShootUnknown && (!r.EnvTiming && !r.WindowTiming || r.EdgeShape)
}

// Saying is how a figure that is not exact reads: the mark before it, "" for no
// figure at all, and why ("" when the record merely lacks it).
type Saying struct {
	ID   string `json:"id"` // the parameter
	Mark string `json:"mark"`
	Why  string `json:"why"`
}

// Of is what r's Said tells of parameter id, false when it is a plain number.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
func (r *Result) Of(id string) (Saying, bool) {
	if r != nil && r.Said != nil {
		for _, s := range *r.Said {
			if s.ID == id {
				return s, true
			}
		}
	}
	return Saying{}, false
}

// ids are the parameters, by the panel's names.
var ids = [...]string{
	"pkpk", "max", "min", "ampl", "top", idBase, idMean, "rms", "acrms", "freq", "period", "duty",
	idRise, idFall, "pwid", "nwid", idOver, idPre,
}

// Said is r as v shows it, for a surface that has no measure package: each of
// its figures that is no plain number told of (Result.Said), and 0 where a level
// is less than a 256th of a code, which nothing resolves (a mean of 23 uV at
// 1 V/div).
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
func (v View) Said(r *Result) *Result {
	if r == nil {
		return nil
	}
	c := *r
	c.settle(math.Abs(v.VoltsPerCode) / 256)
	said := make([]Saying, 0, len(ids))
	c.Said = &said
	for _, id := range ids {
		b, why := c.BoundOf(id)
		if none := math.IsNaN(c.Value(id)); none || b != Exact {
			mark := b.Mark()
			if none {
				mark = ""
			}
			said = append(said, Saying{id, mark, why})
		}
	}
	return &c
}
