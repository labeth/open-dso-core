// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
	"strings"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// AcqName is what the head says frame f went through before it is shown, with
// the bandwidth that leaves: "Avg 16 · 150 kHz", "ERes 63 · 14 kHz", "Peak" or
// "Precision", "" a plain record. Of a frame that was averaged or filtered
// here it is what was done to it, whatever is set since; else the mode of st.
// TRLC-LINKS: REQ-DSO-012, REQ-DSO-211
func AcqName(f *sample.Frame, st *instrument.Stats) string {
	name := frameAcqName(f)
	if name == "" {
		name = setAcqName(st)
		if name == "Precision" && f != nil && f.Content == sample.PeakPairs {
			return "" // the picture is an envelope of the plain samples
		}
	}
	if name == "" || f == nil || f.Cond.BandwidthHz <= 0 {
		return name
	}
	return join(name, " · ", bandText(f.Cond.BandwidthHz))
}

// bandText is a bandwidth in two figures: "400 kHz", "14 kHz".
// TRLC-LINKS: REQ-DSO-211
func bandText(hz float64) string {
	step := math.Pow(10, math.Floor(math.Log10(hz))-1)
	return qty(math.Round(hz/step)*step, "Hz", 2)
}

// frameAcqName is the averaging or filtering frame f's own conditions tell.
// TRLC-LINKS: REQ-DSO-012, REQ-DSO-211
func frameAcqName(f *sample.Frame) string {
	if f == nil {
		return ""
	}
	if _, n, ok := strings.Cut(f.Cond.Filter, "average "); ok {
		var k, of int
		if _, err := fmt.Sscanf(n, "%d/%d", &k, &of); err == nil {
			return join("Avg ", itoa(of))
		}
	}
	if _, n, ok := strings.Cut(f.Cond.Filter, "ERES "); ok {
		var length int
		if _, err := fmt.Sscanf(n, "%d-point", &length); err == nil {
			return join("ERes ", itoa(length))
		}
	}
	return ""
}

// setAcqName is the mode st sets. Average and ERes name a stopped record only
// by its own conditions: it may be from before they were set.
// TRLC-LINKS: REQ-DSO-012, REQ-DSO-211
func setAcqName(st *instrument.Stats) string {
	switch {
	case st.AcqMode == engine.AcqAverage && st.Running:
		return join("Avg ", itoa(st.AvgCount))
	case st.AcqMode == engine.AcqEres && st.Running:
		return join("ERes ", itoa(st.EresLen))
	case st.AcqMode == engine.AcqPeak && st.PeakWhy == "":
		return "Peak"
	case st.AcqMode == engine.AcqPrecision:
		return "Precision"
	}
	return ""
}

// AcqNameOf is AcqName of the settings now.
// TRLC-LINKS: REQ-DSO-012, REQ-DSO-211
func (c *Controller) AcqNameOf(f *sample.Frame) string {
	st := c.eng.Snapshot()
	return AcqName(f, &st)
}
