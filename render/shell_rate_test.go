// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/design"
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

// The page's address reads the same in every workspace, whole and with its
// scheme, at one place whatever the state, the trigger and the loading; no
// text of the head runs into another. The loading's percentage stands beside
// it, but for the address with a port beside an averaging's or a filter's name.
// TRLC-LINKS: REQ-DSO-012, REQ-DSO-168
func TestTheAddressIsTheSameInEveryWorkspace(t *testing.T) {
	states := map[string]func(*render.HUD){
		"triggered": func(h *render.HUD) { h.Running, h.Trigd, h.Waiting = true, true, false },
		"waiting":   func(h *render.HUD) { h.Running, h.Trigd, h.Waiting = true, false, true },
		"stopped":   func(h *render.HUD) { h.Running, h.UI.Single = false, true },
		"fault":     func(h *render.HUD) { h.Running, h.CaptureFault = true, true },
	}
	for face := range len(design.Typefaces) {
		for _, addr := range []string{"http://192.168.1.209", "http://255.255.255.255", "http://255.255.255.255:8080"} {
			for _, name := range []string{"", "Peak", "Precision", "ERes 63 · 14 kHz", "Avg 256 · 400 kHz"} {
				at := -1
				for ws := range wsview.Count {
					if face > 0 && wsview.WS(ws) != wsview.Spectrum { // the longest name
						continue
					}
					for state, set := range states {
						for trig := range 2 {
							for _, busy := range []string{"", "READ"} {
								h := rendertest.DesignHUD()
								h.AcqName, h.URL, h.TrigType, h.TdivS = name, addr, trig, 500e-6
								h.Busy, h.BusyPct, h.UI.Layout.Typeface = busy, 100, face
								set(&h)
								if h.UI.WS = wsview.WS(ws); h.UI.WS != wsview.Scope {
									h.UI.Scope = nil
								}
								runs, _, _ := drawnTexts(h)
								where := strings.Join([]string{addr, name, wsview.Names[ws], state, busy, design.Typefaces[face].Name}, ", ")
								var head []render.TextRun
								x, pct := -1, false
								for _, r := range runs {
									if r.Ink.Max.Y > 24 || strings.TrimSpace(r.S) == "" {
										continue
									}
									head = append(head, r)
									if r.S == addr {
										x = r.Ink.Min.X
									}
									pct = pct || r.S == "100%"
								}
								if at < 0 {
									at = x
								}
								if x < 0 || x != at {
									t.Errorf("%s: the address is at column %d, elsewhere at %d", where, x, at)
								}
								if tight := strings.HasSuffix(addr, ":8080") && strings.Contains(name, "·"); busy != "" && !pct && !tight && state != "fault" {
									t.Errorf("%s: no percentage", where)
								}
								for i, a := range head {
									for _, b := range head[i+1:] {
										if a.Ink.Overlaps(b.Ink) {
											t.Errorf("%s: %q runs into %q", where, a.S, b.S)
										}
									}
								}
							}
						}
					}
				}
			}
		}
	}
}

// The packet list's heading is whole in every typeface; what does not fit is a
// part left out, not a word cut off.
// TRLC-LINKS: REQ-DSO-214
func TestThePacketListsHeadingIsWhole(t *testing.T) {
	for face := range len(design.Typefaces) {
		for _, c := range []struct{ caption, least string }{
			{"18 packets, 1 cut, whole record", "18 packets, 1 cut, whole record"},
			{"118 packets, 1 cut, 40.0 us of 4.19 ms", "118 packets, 1 cut"},
			{"1118 packets, 11 cut, CH1 and CH2 clipped, 40.0 us of 4.19 ms", "1118 packets, 11 cut"},
		} {
			got := sceneTexts(t, "shell_ws_bus_packets", face, func(h *render.HUD) {
				b := *h.UI.Bus
				b.Caption = c.caption
				h.UI.Bus = &b
			})
			found := ""
			for _, s := range got {
				if strings.Contains(s, " packets") {
					found = s
				}
			}
			if !strings.HasPrefix(found, c.least) || strings.Contains(found, "…") {
				t.Errorf("face %d: %q is said as %q", face, c.caption, found)
			}
		}
	}
}
