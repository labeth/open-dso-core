// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"math/rand"
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
	"github.com/labeth/open-dso-core/sample"
)

// denseFrame is a record as a live bus at 50 µs/div gives: two channels of
// noisy bits, a few hundred samples behind each column.
// TRLC-LINKS: REQ-DSO-021
func denseFrame(seq uint64) *sample.Frame {
	const n, bit = 250_000, 1000
	f := &sample.Frame{
		Seq: seq, ContentID: seq, WinPoints: n, TriggerAt: n / 2, SampleS: 2e-9, CaptureS: 2e-9, Depth: n,
		Snapshot: sample.Settings{TdivS: 50e-6}, Status: sample.Status{Triggered: true},
		Traces: []sample.Trace{{Codes8: make([]uint8, n), Valid: n}, {Ch: 1, Codes8: make([]uint8, n), Valid: n}},
	}
	r := rand.New(rand.NewSource(int64(seq)))
	for ch, rail := range [2][2]int{{140, 215}, {40, 110}} {
		c, level := f.Codes8(ch), 0
		for i := range c {
			if i%(bit*(2-ch)) == 0 {
				level = r.Intn(2)
			}
			c[i] = uint8(rail[level] + r.Intn(7))
		}
	}
	return f
}

// BenchmarkShellPicture is a live picture of each main view on the panel in
// the look the scope starts in: a new record every time, two in turn, so the
// readings change as they do on a signal.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-168
func BenchmarkShellPicture(b *testing.B) {
	scenes := map[string]rendertest.Scene{}
	for _, s := range rendertest.ShellScenes() {
		scenes[s.Name] = s
	}
	dense := scenes["live"]
	dense.Frame, dense.HUD.TdivS, dense.HUD.SampleS = denseFrame(1), 50e-6, 2e-9
	scenes["dense"] = dense
	look := design.DefaultLook(800)
	for _, c := range [][2]string{
		{"scope", "live"},
		{"scope_dense", "dense"},
		{"zoom", "zoom"},
		{"focus", "focus"},
		{"cursors", "marks"},
		{"bus", "shell_ws_bus_packets"},
		{"spectrum", "shell_ws_spectrum"},
		{"measure", "shell_ws_measure"},
		{"compare", "shell_ws_compare"},
		{"sheet", "shell_ws_sheet"},
	} {
		b.Run(c[0], func(b *testing.B) {
			s, ok := scenes[c[1]]
			if !ok {
				b.Fatalf("no scene %q", c[1])
			}
			hud := s.HUD
			hud.UI.Layout.Skin, hud.UI.Layout.Typeface = look.Skin, look.Typeface
			two := [2]*sample.Frame{s.Frame, {}}
			two[1].CopyFrom(s.Frame)
			for ch := range two[1].Traces {
				for i, v := range two[1].Codes8(ch) {
					two[1].Codes8(ch)[i] = v - v>>6
				}
			}
			sf, seq := render.NewImage565(&render.Metrics800x480), uint64(1)<<40
			render.ResetShellHold()
			b.ReportAllocs()
			for b.Loop() {
				seq++
				f := two[seq&1]
				f.Seq, f.ContentID = seq, seq
				render.Render(sf, f, hud, true)
			}
		})
	}
}
