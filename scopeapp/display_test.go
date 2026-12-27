// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP
package scopeapp

import (
	"testing"
	"time"

	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/webserver"
)

// A hardware counter remains live even when the displayed capture is held.
// TRLC-LINKS: REQ-DSO-021
func TestCounterRepaintsHeldDisplay(t *testing.T) {
	h := render.HUD{Counter: "Counter CH1 1 kHz"}
	before := renderSigOf(nil, h, false)
	h.Counter = "Counter CH1 2 kHz"
	if before == renderSigOf(nil, h, false) {
		t.Fatal("counter change did not repaint a stopped display")
	}
}

// A stopped picture is drawn again once a setting that it shows is another, also
// one that came from the page or over SCPI.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-018
func TestAStoppedPictureShowsEverySettingOfADecode(t *testing.T) {
	before := renderSigOf(nil, render.HUD{}, false)
	for name, set := range map[string]func(*render.HUD){
		"acquisition's name": func(h *render.HUD) { h.AcqName = "Peak" },
		"bit order":          func(h *render.HUD) { h.DecLSB = true },
		"parity":             func(h *render.HUD) { h.DecParity = "even" },
		"polarity":           func(h *render.HUD) { h.DecInverted = true },
		"data rate":          func(h *render.HUD) { h.DecDataBaud = 2e6 },
		"data delay":         func(h *render.HUD) { h.DecDelayNs = 12 },
		"math's channels":    func(h *render.HUD) { h.MathCh = [2]int{1, 0} },
		"X-Y's channels":     func(h *render.HUD) { h.XYCh = [2]int{1, 0} },
	} {
		h := render.HUD{}
		if set(&h); renderSigOf(nil, h, false) == before {
			t.Errorf("another %s leaves a stopped picture as it was", name)
		}
	}
}

// The spectrogram has a row of each frame of its source, C1 switched off too.
// TRLC-LINKS: REQ-DSO-068, REQ-DSO-168
func TestTheSpectrogramWithoutCH1(t *testing.T) {
	codes := make([]uint8, 4096)
	for i := range codes {
		codes[i] = uint8(128 + i%7)
	}
	rows := 0
	sp := render.NewSpectrogram()
	sp.Now = func() time.Time { rows++; return time.Unix(int64(rows), 0) } // asked for with every row
	f := &sample.Frame{Seq: 1, SampleS: 1e-6, Depth: len(codes), WinPoints: len(codes), Traces: []sample.Trace{
		{Ch: 0, Valid: len(codes), Format: sample.Format8}, {Ch: 1, Valid: len(codes), Format: sample.Format8, Codes8: codes, CodesPerDiv: 25},
	}}
	w := waterfall{src: -1}
	hud := render.HUD{ViewMode: 4, NumChans: 2, FFTSrc: 1}
	w.feed(sp, f, &hud)
	w.feed(sp, f, &hud)
	if rows != 1 {
		t.Errorf("%d rows of one frame, want 1", rows)
	}
	hud.FFTSrc = 0
	w.feed(sp, f, &hud)
	if rows != 1 {
		t.Error("a row of a channel that is off")
	}
}

// Next to no pictures leave the page its slowest pace, not one that overflowed.
// TRLC-LINKS: REQ-DSO-168
func TestThePagesPaceWithoutPictures(t *testing.T) {
	for _, lcd := range []float64{1e-30, 1e-12, 1e-3, 100} {
		g := newDisplayGov()
		g.lcd = lcd
		g.step(instrument.Stats{Running: true, FPS: 30}, lcd, 1, true)
		if g.page < webserver.FramePace || g.page > slowestPage || lcd < 1 && g.page != slowestPage {
			t.Errorf("%g pictures a second: the page has a frame every %v", lcd, g.page)
		}
	}
}
