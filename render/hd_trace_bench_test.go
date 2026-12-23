// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"flag"
	"path/filepath"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/hdtracebench"
	"github.com/labeth/open-dso-core/render/rendertest"
)

var updateHDTrace = flag.Bool("update-hd-trace", false, "rewrite testdata/hd_trace/*.png from the current tracer")

// hdCanvas is a touch screen's page in the plot's ground colour.
// TRLC-LINKS: REQ-DSO-021
func hdCanvas() *render.Image32 {
	im := render.NewImage32(&render.Metrics1024x600, hal.ARGB8888)
	im.Fill(hdtracebench.Ground)
	return im
}

// The scenes measured look as they did: no pixel may differ, on any
// processor.
// TRLC-LINKS: REQ-DSO-021
func TestHDTraceGoldens(t *testing.T) {
	names := map[string]string{
		"1000 columns, 5 k": "wide", "804 columns, 5 k": "narrow", "focus, 5 k": "focus", "few samples, joined": "joined",
		"afterglow, 50 k": "afterglow", "noise 2 div, 50 k": "noise", "four full bands": "bands",
	}
	for _, s := range hdtracebench.Scenes() {
		name, ok := names[s.Name]
		if !ok {
			continue
		}
		im := hdCanvas()
		p := hdtracebench.New(s)
		p.Next(im)
		if s.Persist > 0 { // the signals upside down, on the first ones' glow
			for ch, g := range s.Signals {
				s.Signals[ch] = func(i int) float64 { return -g(i) }
			}
			p.Records(s)
			im.Fill(hdtracebench.Ground)
			p.Next(im)
		}
		rendertest.Check(t, filepath.Join("testdata", "hd_trace"), name, render.EncodePNG(im), 0, *updateHDTrace)
	}
}

// A picture of new records allocates nothing once the tracer has seen its
// size: neither the traces, nor their halo, nor the afterglow.
// TRLC-LINKS: REQ-DSO-021
func TestHDTracesLeaveNoGarbage(t *testing.T) {
	for _, s := range hdtracebench.Scenes() {
		if s.Samples > 1_000_000 {
			continue // as the others, and slow to make
		}
		im, p := hdCanvas(), hdtracebench.New(s)
		p.Next(im)
		if n := testing.AllocsPerRun(10, func() { p.Next(im) }); n != 0 {
			t.Errorf("%s: %v allocations a picture", s.Name, n)
		}
		if n := testing.AllocsPerRun(10, func() { p.Again(im) }); n != 0 {
			t.Errorf("%s: %v allocations a picture of the same record", s.Name, n)
		}
	}
}

// BenchmarkHDTraces draws the four traces of each scene, a new record each
// time ("new"), the same one again ("same"), and by fine.go ("fine.go", a new
// record, without halo or afterglow: the way it was).
//
//	go test ./render -run - -bench HDTraces -benchmem
//	GOOS=linux GOARCH=arm64 go test -c -o hdtrace.test ./render
//
// TRLC-LINKS: REQ-DSO-021
func BenchmarkHDTraces(b *testing.B) {
	for _, s := range hdtracebench.Scenes() {
		b.Run(s.Name, func(b *testing.B) {
			im, p := hdCanvas(), hdtracebench.New(s)
			p.Next(im)
			b.Run("new", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					p.Next(im)
				}
			})
			b.Run("same", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					p.Again(im)
				}
			})
			if s.Halo {
				bare := s
				bare.Halo = false
				q := hdtracebench.New(bare)
				b.Run("no halo", func(b *testing.B) {
					for b.Loop() {
						q.Next(im)
					}
				})
			}
			b.Run("fine.go", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					f := p.Frame()
					for ch := range f.Traces {
						render.DrawFine(im, s.R, f.Seq, ch, f.Traces[ch].Codes16, nil, 0, s.Samples, s.Interp, hdtracebench.Colors[ch])
					}
				}
			})
		})
	}
}
