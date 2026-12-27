// Package meas is the SCPI measurement engine: the parameter table (name,
// unit, the measurement field, what a reading needs), the "no reading" rule
// and the edge-delay measurements between two channels. Dialects format the
// values their own way.
package meas

import (
	"fmt"
	"math"

	"github.com/labeth/open-dso-core/measure"
)

// NoReading is the reading of a parameter the record cannot support.
const NoReading = "****"

// Param is one measurement parameter: ID is measure.Result's name of it.
type Param struct{ Name, Unit, ID string }

// Params are the parameters in their legacy order (PAVA? ALL).
var Params = []Param{
	{"PKPK", "V", "pkpk"},
	{"MAX", "V", "max"},
	{"MIN", "V", "min"},
	{"AMPL", "V", "ampl"},
	{"TOP", "V", "top"},
	{"BASE", "V", "base"},
	{"MEAN", "V", "mean"},
	{"RMS", "V", "rms"},
	{"OVSP", "%", "ovsh"},
	{"RPRE", "%", "prsh"},
	{"PER", "s", "period"},
	{"FREQ", "Hz", "freq"},
	{"PWID", "s", "pwid"},
	{"NWID", "s", "nwid"},
	{"RISE", "s", "rise"},
	{"FALL", "s", "fall"},
	{"DUTY", "%", "duty"},
	{"NDUTY", "%", "duty"}, // 100 less it
}

// Shown names the parameter as the scope's screen and the pages do ("pkpk"), "" for
// one they do not show.
// TRLC-LINKS: REQ-DSO-024
func (p *Param) Shown() string {
	if p.Name == "NDUTY" { // it is reckoned from the duty, and is not it
		return ""
	}
	return p.ID
}

var byName = func() map[string]*Param {
	m := map[string]*Param{}
	for i := range Params {
		m[Params[i].Name] = &Params[i]
	}
	return m
}()

// Lookup is the parameter named name.
// TRLC-LINKS: REQ-DSO-024
func Lookup(name string) (*Param, bool) {
	p, ok := byName[name]
	return p, ok
}

// Reading is the parameter's value in r, as the screen has it (measure.Result's
// Value and BoundOf), false when the record cannot
// support it (no measurement, no resolved period, no edge, not finite) or, clipped,
// tells only that it is more or less than a figure: the screen marks such a figure
// ">" or "<", which a reply cannot. An edge too fast for its samples is answered
// with the time they give it.
// TRLC-LINKS: REQ-DSO-024
func (p *Param) Reading(r *measure.Result) (float64, bool) {
	v := r.Value(p.ID)
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	if b, why := r.BoundOf(p.ID); b == measure.NoValue || b != measure.Exact && why == measure.WhyClipped {
		return 0, false
	}
	if p.Name == "NDUTY" {
		v = 100 - v
	}
	return v, true
}

// Legacy is the reading in the legacy form "%.6E<unit>", or NoReading.
// TRLC-LINKS: REQ-DSO-024
func (p *Param) Legacy(r *measure.Result) string {
	if v, ok := p.Reading(r); ok {
		return fmt.Sprintf("%.6E%s", v, p.Unit)
	}
	return NoReading
}
