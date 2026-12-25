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
