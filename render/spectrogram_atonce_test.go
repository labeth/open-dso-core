// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"sync"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// A screen grab blits the waterfall while the display pushes rows and
// clears it: under the race detector, no row is read while it is painted.
// TRLC-LINKS: REQ-DSO-068
func TestSpectrogramPushBesideAGrab(t *testing.T) {
	sg := NewSpectrogram()
	a, b := sgSine(4096, 25e6, 2e-9), sgSine(16384, 60e6, 2e-9)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			sf := NewImage565(m800)
			for range 20 {
				drawSpectrogramMark(sf, fullPlot, sg, false, nil)
			}
		})
	}
	for i := range 40 {
		sg.Push(a, 0, 0.5/2e-9)
		sg.Push(b, 1, 0.5/2e-9)
		if i%16 == 15 {
			sg.Clear()
		}
	}
	wg.Wait()
	if sg.rows == 0 {
		t.Fatal("no rows pushed")
	}
}

// The other views of the waterfall, beside the pushes and clears: the
// frame's plot on both kinds of page and through a window without pixels of
// its own, and the sheet's thumbnail.
// TRLC-LINKS: REQ-DSO-068, REQ-DSO-212
func TestSpectrogramPushBesideItsViews(t *testing.T) {
	g := shellGeoOf(m800, &wsview.View{}, 0)
	mark := &wsview.SpecPane{HasMark: true, MarkHz: 50e6, MarkText: "50 MHz", HasRef: true, RefHz: 20e6}
	shell := func(sf Canvas, sg *Spectrogram) {
		drawShellSpectrogram(sf, windowOf(sf, g.gx, g.gy, winMetrics(m800, g.gw, g.gh)), sg, mark, g)
	}
	thumb := func(sf Canvas, sg *Spectrogram) {
		drawThumb(sf, nil, HUD{Spect: sg}, &wsview.Sheet{ThumbView: 4})
	}
	page565 := func() Canvas { return NewImage565(m800) }
	page32 := func() Canvas { return NewImage32(m800, hal.ARGB8888) }
	for _, v := range []struct {
		name string
		page func() Canvas
		draw func(Canvas, *Spectrogram)
	}{
		{"plot, RGB565", page565, shell},
		{"plot, 32 bits", page32, shell},
		{"plot, by pixels", func() Canvas { return pixelSurface{NewImage565(m800)} }, shell},
		{"full screen, 32 bits", page32, func(sf Canvas, sg *Spectrogram) { drawSpectrogramMark(sf, fullPlot, sg, false, mark) }},
		{"thumbnail, RGB565", page565, thumb},
		{"thumbnail, 32 bits", page32, thumb},
	} {
		t.Run(v.name, func(t *testing.T) {
			sg := NewSpectrogram()
			a := sgSine(4096, 25e6, 2e-9)
			sg.Push(a, 0, 0.5/2e-9)
			var wg sync.WaitGroup
			wg.Go(func() {
				sf := v.page()
				for range 20 {
					v.draw(sf, sg)
				}
			})
			for i := range 40 {
				sg.Push(a, 0, 0.5/2e-9)
				if i%16 == 15 {
					sg.Clear()
				}
			}
			wg.Wait()
		})
	}
}
