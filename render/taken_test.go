// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"bytes"
	"slices"
	"testing"

	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
	"github.com/labeth/open-dso-core/sample"
)

// takenAt is f's signal, at half its height, as a record taken at 1/k of
// hud's V/div, up codes higher and behind 1/probe of its probe factor: k 1,
// up 0 and probe 1 are the settings of now.
// TRLC-LINKS: REQ-DSO-015
func takenAt(f *sample.Frame, hud *render.HUD, seq uint64, k, up int, probe float64) *sample.Frame {
	g := *f
	g.Seq, g.ContentID = seq, 0
	g.Traces = slices.Clone(f.Traces)
	at := func(codes []uint8) []uint8 {
		out := slices.Clone(codes)
		for i, c := range out {
			out[i] = uint8(128 + (int(c)-128)/2*k + up)
		}
		return out
	}
	for i := range g.Traces {
		t := &g.Traces[i]
		cpd := t.CodesPerDiv
		if cpd == 0 {
			cpd = 25
		}
		c := hud.Ch[i]
		vpc := c.VdivV * float64(max(c.Zoom, 1)) / cpd / float64(k) * max(c.Probe, 1) / probe
		t.Codes8, t.Min8, t.Max8 = at(t.Codes8), at(t.Min8), at(t.Max8)
		t.Precision = slices.Clone(t.Precision)
		for j, w := range t.Precision {
			t.Precision[j] = uint16(0x8000 + (int(w)-0x8000)/2*k + up*256)
		}
		t.Format, t.CodesPerDiv, t.Ch, t.Probe = sample.Format8, cpd, i, max(c.Probe, 1)/probe
		t.Scale = sample.Scale{Zero: 128, PerCode: vpc, OffsetV: c.OffV*max(c.Probe, 1)/probe + float64(up)*vpc}
	}
	return &g
}

// A record held while its V/div, position or probe factor is changed is the
// same picture, reading for reading and pixel for pixel, as the record read
// again with the settings of now: every view, pane and overlay, whoever reads
// the codes in it. (The LCD drew and measured a held record at the V/div of
// now: 3.3 V became 6.6 V.)
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-021
func TestAHeldRecordIsThePictureReadAgain(t *testing.T) {
	seq := uint64(1 << 40)
	draw := func(s rendertest.Scene, k, up int, probe float64) []byte {
		seq++
		s.Frame = takenAt(s.Frame, &s.HUD, seq, k, up, probe)
		s.HUD.Running = false
		sf := render.NewImage565(&render.Metrics800x480)
		s.Draw(sf)
		return render.EncodePNG(sf)
	}
	for _, s := range slices.Concat(rendertest.Views(), rendertest.ShellScenes()) {
		if s.Frame == nil {
			continue
		}
		t.Run(s.Name, func(t *testing.T) {
			want := draw(s, 1, 0, 1)
			for _, tc := range []struct {
				k, up int
				probe float64
			}{{2, 0, 1}, {1, 9, 1}, {1, 0, 10}, {2, -7, 10}} {
				if got := draw(s, tc.k, tc.up, tc.probe); !bytes.Equal(got, want) {
					t.Errorf("taken at 1/%d of the V/div, %d codes up, 1/%g of the probe: another picture", tc.k, tc.up, tc.probe)
				}
			}
		})
	}
}

// overlays gives s what is drawn over a trace in the converter's codes, as at
// has them in the record's: two zones and a mask, or with sr the super-res
// review.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-014
func overlays(s *rendertest.Scene, sr bool, at func(ch int, code float64) float64) {
	h := &s.HUD
	if sr {
		for i, mean := range [2]*[]float32{&h.SRMean, &h.SRMean2} {
			*mean = slices.Clone(*mean)
			for j, v := range *mean {
				if v >= 0 {
					(*mean)[j] = float32(at(i, float64(v)))
				}
			}
		}
		h.SRTaken = [2]sample.Trace{s.Frame.Traces[0], s.Frame.Traces[1]}
		return
	}
	f := s.Frame
	span := float64(f.WinPoints) * f.SampleS
	for ch := range 2 {
		h.Zones = append(h.Zones, render.Zone{Ch: ch, DtLoS: -span / 4, DtHiS: span / 8 * float64(1+ch), CodeLo: int(at(ch, 106)), CodeHi: int(at(ch, 142))})
	}
	const n = 400
	h.MaskMode, h.MaskCh, h.MaskWin, h.MaskSampleS, h.MaskTdivS = 1, 1, n, span/n, f.Snapshot.TdivS
	for j := range n {
		h.MaskLo = append(h.MaskLo, uint8(at(1, float64(100+j%8*2))))
		h.MaskHi = append(h.MaskHi, uint8(at(1, float64(140+j%8*2))))
	}
}

// What is drawn over a trace in its codes stays on it: the zones, the mask and
// the super-res review of a held record are, pixel for pixel, those of the
// record read again with the settings of now, on a step that is a zoom and
// inverted too. (They stood still while the trace moved with the V/div.)
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-021, REQ-DSO-014
func TestOverlaysStayOnAHeldRecordsTrace(t *testing.T) {
	seq := uint64(1 << 41)
	views := map[string]render.HUD{}
	for _, s := range rendertest.Views() {
		if len(s.HUD.SRMean) > 0 && s.HUD.ViewMode == 0 {
			views["review"] = s.HUD
			s.HUD.ViewMode = 1
			views["review X-Y"] = s.HUD
		}
	}
	if len(views) != 2 {
		t.Fatal("no super-res review scene")
	}
	views["outlines"] = rendertest.Views()[0].HUD
	for name, hud := range views {
		for _, zoom := range []int{1, 2} {
			for _, inv := range []bool{false, true} {
				draw := func(k, up int, probe float64, with bool) []byte {
					seq++
					s := rendertest.Views()[0]
					s.HUD = hud
					s.HUD.Running = false
					for ch := range 2 {
						s.HUD.Ch[ch].Zoom, s.HUD.Ch[ch].Inv = zoom, inv
					}
					s.Frame = takenAt(s.Frame, &s.HUD, seq, k, up, probe)
					if with {
						overlays(&s, name != "outlines", func(_ int, c float64) float64 { return 128 + (c-128)/2*float64(k) + float64(up) })
					}
					sf := render.NewImage565(&render.Metrics800x480)
					s.Draw(sf)
					return render.EncodePNG(sf)
				}
				want := draw(1, 0, 1, true)
				if bytes.Equal(want, draw(1, 0, 1, false)) {
					t.Fatalf("%s: nothing drawn over the trace", name)
				}
				for _, tc := range []struct {
					k, up int
					probe float64
				}{{2, 0, 1}, {1, 9, 1}, {1, 0, 10}, {2, -7, 10}} {
					if got := draw(tc.k, tc.up, tc.probe, true); !bytes.Equal(got, want) {
						t.Errorf("%s, zoom %d, inverted %v, taken at 1/%d of the V/div, %d codes up, 1/%g of the probe: another picture", name, zoom, inv, tc.k, tc.up, tc.probe)
					}
				}
			}
		}
	}
}
