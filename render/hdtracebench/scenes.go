// Package hdtracebench measures how fast a scope draws the touch layout's
// traces by software (render.HDTracer): the benchmark of the touch design's
// check U6. The scope runs it as cmd/hdtracebench; go test's benchmarks and
// the pictures the tests hold use the same scenes.
//
// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER
package hdtracebench

import (
	"image"
	"math"
	"math/rand/v2"
	"time"

	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
	"github.com/labeth/open-dso-core/sample"
)

// The plots of the touch layout: the whole width, beside a drawer, and in
// Focus.
var (
	Wide   = image.Rect(19, 50, 1019, 530)
	Narrow = image.Rect(19, 50, 823, 530)
	Focus  = image.Rect(10, 25, 1015, 575)
)

// Ground is the plot's colour, Colors the channels', Halos their halo: a
// quarter of the way from the ground.
var (
	Ground = render.RGB(5, 10, 16)
	Colors = [4]render.Color{render.RGB(0xf8, 0xd8, 0x08), render.RGB(0xf0, 0x68, 0xc8), render.RGB(0x18, 0xc8, 0xe8), render.RGB(0x48, 0xd0, 0x58)}
	Halos  = [4]render.Color{render.RGB(0x46, 0x41, 0x0e), render.RGB(0x44, 0x23, 0x41), render.RGB(0x0a, 0x3d, 0x4a), render.RGB(0x17, 0x40, 0x24)}
)

// Scene is a picture of four channels to draw.
type Scene struct {
	Name    string
	Samples int             // a channel's record
	R       image.Rectangle // the plot
	Signals [4]func(i int) float64
	Interp  bool // joined by lines: fewer samples than columns
	Halo    bool
	Persist time.Duration
	// Stress marks a scene harder than a scope's signals: it tells how much
	// is in hand, and is no part of the verdict.
	Stress bool
}

// Scenes are the pictures measured. The records are what a screen of ten
// divisions holds at 500 MS/s from 1 µs to 1 ms a division, four channels on.
// TRLC-LINKS: REQ-DSO-021
func Scenes() []Scene {
	return []Scene{
		{Name: "1000 columns, 5 k", Samples: 5_000, R: Wide, Signals: mixed(5_000), Halo: true},
		{Name: "804 columns, 5 k", Samples: 5_000, R: Narrow, Signals: mixed(5_000), Halo: true},
		{Name: "focus, 5 k", Samples: 5_000, R: Focus, Signals: mixed(5_000), Halo: true},
		{Name: "few samples, joined", Samples: 600, R: Wide, Signals: mixed(600), Interp: true, Halo: true},
		{Name: "50 k", Samples: 50_000, R: Wide, Signals: mixed(50_000), Halo: true},
		{Name: "500 k", Samples: 500_000, R: Wide, Signals: mixed(500_000), Halo: true},
		{Name: "afterglow, 50 k", Samples: 50_000, R: Wide, Signals: mixed(50_000), Halo: true, Persist: time.Second},
		{Name: "noise 2 div, 50 k", Samples: 50_000, R: Wide, Signals: noisy(1), Halo: true},
		{Name: "four full bands", Samples: 50_000, R: Wide, Signals: bands(), Halo: true, Stress: true},
		{Name: "deep record, 5 M", Samples: 5_000_000, R: Wide, Signals: mixed(5_000_000), Halo: true, Stress: true},
	}
}

// noise is a repeatable source of normal noise: a table, so that a deep
// record is made quickly.
// TRLC-LINKS: REQ-DSO-021
func noise(seed uint64) func(i int) float64 {
	r := rand.New(rand.NewPCG(seed, 800)) //nolint:gosec // a repeatable signal, no secret
	var tab [8191]float64
	for i := range tab {
		tab[i] = r.NormFloat64()
	}
	return func(i int) float64 { return tab[(i+i/8191*37)%len(tab)] }
}

// mixed are the signals of a bench across n samples, in divisions from the
// centre line: a square with ringing, a noisy sine, a dense burst and a
// slow triangle.
// TRLC-LINKS: REQ-DSO-021
func mixed(n int) [4]func(i int) float64 {
	n1, n2, n3, n4 := noise(1), noise(2), noise(3), noise(4)
	at := func(i int) float64 { return float64(i) / float64(n) } // 0 to 1 across the screen
	return [4]func(i int) float64{
		func(i int) float64 {
			t := math.Mod(at(i)*5, 1) * 2 // five periods
			edge, s := math.Mod(t, 1), 1.0
			if t >= 1 {
				s = -1
			}
			return 2.4 + s*(0.9-0.7*math.Exp(-edge*22)*math.Cos(edge*150)) + 0.03*n1(i)
		},
		func(i int) float64 { return 0.6 + 1.1*math.Sin(2*math.Pi*4*at(i)) + 0.06*n2(i) },
		func(i int) float64 {
			d := (at(i) - 0.5) / 0.12
			return -1.4 + 0.9*math.Exp(-d*d)*math.Sin(2*math.Pi*180*at(i)) + 0.04*n3(i)
		},
		func(i int) float64 { return -3 + 0.6*math.Abs(math.Mod(at(i)*6, 2)-1) + 0.04*n4(i) },
	}
}

// noisy are four channels of noise two divisions apart, of rms r tenths of a
// division and more: ragged edges in every column.
// TRLC-LINKS: REQ-DSO-021
func noisy(r float64) [4]func(i int) float64 {
	var out [4]func(i int) float64
	for ch := range out {
		n := noise(uint64(10 + ch))
		out[ch] = func(i int) float64 { return 3 - 2*float64(ch) + 0.3*r*n(i) }
	}
	return out
}

// bands are four fast signals that each fill almost the whole plot.
// TRLC-LINKS: REQ-DSO-021
func bands() [4]func(i int) float64 {
	var out [4]func(i int) float64
	for ch := range out {
		n := noise(uint64(20 + ch))
		f := 0.37 + 0.06*float64(ch)
		out[ch] = func(i int) float64 { return 3.6*math.Sin(f*float64(i)) + 0.1*n(i) }
	}
	return out
}

// copies is how many records a scene's pictures go round: a scope's next
// record is not in the processor's cache.
const copies = 3

// Picture is a scene ready to draw.
type Picture struct {
	Scene  Scene
	frames [copies]*sample.Frame
	tracer render.HDTracer
	traces [4]render.HDTrace
	plot   render.HDPlot
	seq    uint64
}

// New makes scene s's records.
// TRLC-LINKS: REQ-DSO-021
func New(s Scene) *Picture {
	p := &Picture{}
	p.Records(s)
	p.plot = render.HDPlot{R: s.R, Traces: p.traces[:], Span: s.Samples, Ground: Ground, Persist: s.Persist, Since: 40 * time.Millisecond}
	p.plot.Flags.Set(sample.Interp, s.Interp)
	for ch := range p.traces {
		p.traces[ch].Color = Colors[ch]
		if s.Halo {
			p.traces[ch].Halo = Halos[ch]
		}
	}
	return p
}

// Records gives p the records of scene s, whose plot is p's.
// TRLC-LINKS: REQ-DSO-021
func (p *Picture) Records(s Scene) {
	p.Scene = s
	p.frames[0] = rendertest.Frame12(s.Samples, s.Signals[:]...)
	for i := 1; i < copies; i++ {
		p.frames[i] = &sample.Frame{}
		p.frames[i].CopyFrom(p.frames[0])
	}
}

// Frame is the next record, numbered.
// TRLC-LINKS: REQ-DSO-021
func (p *Picture) Frame() *sample.Frame {
	f := p.frames[p.seq%copies]
	p.seq++
	f.Seq = p.seq
	return f
}

// Next draws the next record's traces on sf.
// TRLC-LINKS: REQ-DSO-021
func (p *Picture) Next(sf render.Canvas) {
	p.draw(sf, p.Frame())
}

// Again draws the last record's picture once more, as when only the readings
// around it changed.
// TRLC-LINKS: REQ-DSO-021
func (p *Picture) Again(sf render.Canvas) {
	p.draw(sf, p.frames[(max(p.seq, 1)-1)%copies])
}

// TRLC-LINKS: REQ-DSO-021
func (p *Picture) draw(sf render.Canvas, f *sample.Frame) {
	for ch := range p.traces {
		p.traces[ch].Rec = &f.Traces[ch]
	}
	p.plot.Seq = f.Seq
	p.tracer.Draw(sf, &p.plot)
}
