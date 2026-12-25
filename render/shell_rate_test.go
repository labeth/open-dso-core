// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The head tells the record's rate, not the display's share of it, with how
// many channels are sampled at it; a hidden channel that is sampled still
// says why in the foot.
// TRLC-LINKS: REQ-DSO-211
func TestHeadRateCountsTheSampledChannels(t *testing.T) {
	for _, c := range []struct {
		name       string
		c2         bool
		hz         float64
		note       string
		head, foot string
	}{
		{"two shown", true, 500e6, "", "500 MS/s/ch", ""},
		{"one alone", false, 1e9, "", "1 GS/s", "Off"},
		{"one shown, the bus trigger reads both", false, 500e6, "bus trigger", "500 MS/s/ch", "bus trigger"},
		{"one shown, two-channel rate for no other reader", false, 500e6, "", "500 MS/s", "Off"},
	} {
		h := rendertest.DesignHUD()
		h.ChanExplicit, h.Ch[1].Show = true, c.c2
		h.SampleS, h.RecordHz, h.RateNote = 156e-9, c.hz, c.note // the display reads a reduced record
		runs, _, _ := drawnTexts(h)
		has := func(s string, foot bool) bool {
			return slices.ContainsFunc(runs, func(r render.TextRun) bool {
				return strings.TrimSpace(r.S) == s && (r.Ink.Min.Y > 440) == foot && (foot || r.Ink.Max.Y < 24)
			})
		}
		if !has(c.head, false) {
			t.Errorf("%s: no %q in the head", c.name, c.head)
		}
		if c.foot != "" && !has(c.foot, true) {
			t.Errorf("%s: no %q in the foot", c.name, c.foot)
		}
	}
}

// The acquisition mode stands beside the rate, and no text of the head runs
// into another, whatever the trigger and the workspace.
// TRLC-LINKS: REQ-DSO-012, REQ-DSO-211
func TestHeadNamesTheModeInItsOwnPlace(t *testing.T) {
	for _, name := range []string{"Peak", "ERes 63 · 14 kHz", "Avg 256 · 400 kHz"} {
		for _, trig := range []int{0, 1} {
			for _, spectrum := range []bool{false, true} {
				h := rendertest.DesignHUD()
				h.AcqName, h.URL, h.TrigType, h.RecordHz, h.TdivS = name, "http://192.168.100.150:8080", trig, 1.953125e6, 500e-6
				if spectrum {
					h.UI.WS, h.UI.Scope = wsview.Spectrum, nil
				}
				runs, _, _ := drawnTexts(h)
				var head []render.TextRun
				named := false
				for _, r := range runs {
					if r.Ink.Max.Y < 24 && r.Ink.Max.X < 762 || strings.HasSuffix(r.S, "S/s/ch") {
						head = append(head, r)
						named = named || strings.TrimSpace(r.S) == name
					}
				}
				if !named {
					t.Errorf("%q, trigger %d: not in the head", name, trig)
				}
				for i, a := range head {
					for _, b := range head[i+1:] {
						if a.Ink.Overlaps(b.Ink) {
							t.Errorf("%q, trigger %d, spectrum %v: %q runs into %q", name, trig, spectrum, a.S, b.S)
						}
					}
				}
			}
		}
	}
}
