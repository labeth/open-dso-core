// Package rendertest holds the display's golden scenes: fixed frames and HUD
// snapshots covering every view and workspace, rendered by the core's golden
// tests at each screen's metrics and by a board's own golden test through
// its display path.
// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER
package rendertest

import (
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
)

// Scene is one golden picture: a frame (nil when the view draws from the
// HUD alone) and the HUD it is drawn with.
type Scene struct {
	Name  string
	Frame *sample.Frame
	HUD   render.HUD
	// Prefill starts the canvas on a colour no frame uses, as the display's
	// back buffer holds the last frame: Render must paint every pixel.
	Prefill bool
}

// Draw renders the scene into sf as a live frame.
// TRLC-LINKS: REQ-DSO-021
func (s Scene) Draw(sf render.Canvas) {
	if s.Prefill {
		sf.Fill(render.RGB(255, 0, 255))
	}
	render.ResetShellHold()
	render.Render(sf, s.Frame, s.HUD, true)
}

// Views are the display's views with no workspace pane beside them, fresh
// each call (a HUD's spectrogram holds state).
// TRLC-LINKS: REQ-DSO-021
func Views() []Scene {
	return []Scene{
		sceneYTDual(),
		sceneYTDecodeUART(),
		sceneFFTPeaks(),
		sceneXY(),
		sceneMeasurePanel(),
		sceneEnvelope(),
		sceneBode(),
		sceneSpectrogram(),
		sceneCursorsTime(),
		sceneCursorsVolts(),
		sceneSuperresReview(),
		sceneSuperresReviewFFT(),
	}
}

// workspaces are every workspace's states, fresh each call.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211
func workspaces() []Scene {
	return []Scene{
		sceneScopeRail(),
		sceneBusPackets(),
		sceneBusPicker(),
		sceneBusEye(),
		sceneBusStream(),
		sceneSpectrumPeaks(),
		sceneSpectrumWindow(),
		sceneMeasureStats(),
		sceneCompare(),
		sceneSheet(),
		sceneSheetPicker(),
		sceneMatchEditor(),
		sceneSoundModulation(),
		sceneSoundEnvelope(),
		sceneSoundTake(),
		sceneSoundHarmonics(),
	}
}
