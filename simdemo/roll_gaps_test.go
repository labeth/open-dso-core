// ENGMODEL-OWNER-UNIT: FU-DSO-SIMBOARD

package simdemo_test

import (
	"context"
	"image"
	"slices"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/simboard"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/simdemo"
)

// rollFrame is a whole screen of the simulated board's chunked roll.
// TRLC-LINKS: REQ-DSO-010
func rollFrame(t *testing.T) *sample.Frame {
	t.Helper()
	raw, _, d := fixture(t)
	still, err := simdemo.Board(raw, d, simdemo.Options{})
	if err != nil {
		t.Fatal(err)
	}
	prof := still.Profile() // the test scope, rolling
	prof.Timebase.RollFromS = 50e-3
	b, err := simboard.New(simboard.Config{Profile: prof, CodesPerDiv: d.CodesPerDiv, Roll: &simboard.Roll{Frac: 8}})
	if err != nil {
		t.Fatal(err)
	}
	// above its zero, whose tag covers the left columns there
	if err := b.Signals().Set(0, "sine,7,1,1.5"); err != nil {
		t.Fatal(err)
	}
	s := d.Defaults(prof.Channels)
	s.TimeDivS = 50e-3
	l, c := engine.NewHALLoop(engine.HALConfig{Board: b, Instrument: instrument.New(s, nil)})
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	defer func() { stop(); <-done }()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		f, _ := c.Consume()
		if f == nil || !f.Flags.Has(sample.Roll) {
			continue
		}
		// a full screen: held stretches of a chunk's gap alone
		held, run, longest := f.Traces[0].Held, 0, 0
		for _, h := range held {
			run++
			if !h {
				run = 0
			}
			longest = max(longest, run)
		}
		if slices.Contains(held, true) && longest < len(held)/20 {
			return f
		}
	}
	t.Fatal("no screen of the roll in 30 s")
	return nil
}

// Time the scope did not observe is no line: in a chunked roll's picture the
// columns no capture covered are empty and every other one shows the trace, on
// the standard scope's page and the touch scope's.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021, REQ-DSO-402
func TestRollGapsAreEmpty(t *testing.T) {
	f := rollFrame(t)
	blank := *f // the same picture without a trace, what was held elsewhere than in f
	blank.Seq += 1 << 40
	blank.Traces = slices.Clone(f.Traces)
	for i := range blank.Traces {
		tr := &blank.Traces[i]
		tr.Held = slices.Repeat([]bool{true}, f.Len())
		tr.Codes8, tr.Precision = make([]uint8, f.Len()), make([]uint16, f.Len())
	}
	m := &render.Metrics800x480
	hud := render.HUD{NumChans: 2, SampleS: f.SampleS, TrigPosFrac: 0.5}
	x0, y0, w, h := render.ShellPlot(m, f, hud)
	shell := func(f *sample.Frame) render.Canvas {
		im := render.NewImage565(m)
		render.Render(im, f, hud)
		return im
	}
	touch := func(f *sample.Frame) render.Canvas {
		im := render.NewImage32(&render.Metrics1024x600, hal.ARGB8888)
		var d render.HDTracer
		d.Draw(im, &render.HDPlot{R: image.Rect(x0, y0, x0+w, y0+h), Span: f.Len(), Flags: f.Flags, Traces: []render.HDTrace{{Rec: &f.Traces[0], Color: render.RGB(255, 255, 0), Halo: render.RGB(60, 60, 0)}}})
		return im
	}
	type pixels interface{ At(x, y int) render.Color }
	for name, draw := range map[string]func(*sample.Frame) render.Canvas{"standard": shell, "touch": touch} {
		got, ok := draw(f).(pixels)
		none, ok2 := draw(&blank).(pixels)
		if !ok || !ok2 {
			t.Fatal("a page has no pixels")
		}
		held, gaps := f.Traces[0].Held, 0
		for x := 2; x < w-2; x++ {
			drawn := false
			for y := range h {
				drawn = drawn || got.At(x0+x, y0+y) != none.At(x0+x, y0+y)
			}
			col := held[x*len(held)/w : (x+1)*len(held)/w]
			side := held[(x-1)*len(held)/w : (x+2)*len(held)/w] // the halo's and a rounding's column
			switch {
			case !slices.Contains(side, false):
				gaps++
				if drawn {
					t.Errorf("%s: column %d of a gap is drawn", name, x)
				}
			case !slices.Contains(col, true) && !drawn:
				t.Errorf("%s: captured column %d is empty", name, x)
			}
		}
		if gaps == 0 {
			t.Errorf("%s: no column of the picture lies in a gap", name)
		}
	}
	if a, b := measure.Range(f); slices.Contains(f.Traces[0].Held[a:b], true) {
		t.Error("the measured stretch reaches over a gap")
	}
}
