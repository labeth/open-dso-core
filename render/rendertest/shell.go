// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package rendertest

import (
	"math"

	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The instrument frame's scenes (open-dso/docs/ux): the design's own
// example — CH1 a 0 to 3 V, 1 kHz square at 1 V/div; CH2 a 2 Vpp, 2.5 kHz
// sine two divisions lower; 500 µs/div at 1.024 MS/s, the view 5 ms of a
// 20 ms record — in the states the reference pictures show, and every
// workspace scene of Scenes laid out in the frame.

// DesignFrame is the design's example record: 20 ms at 1.024 MS/s, the
// trigger (a CH1 rising edge) in its middle, frame 102.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-309
func DesignFrame() *sample.Frame {
	const rate = 1.024e6
	const n = 20480
	const win = 5120
	f := &sample.Frame{
		WinPoints: win,
		TriggerAt: n / 2,
		SourcePtp: 75,
		SampleS:   1 / rate,
		CaptureS:  1 / rate,
		Depth:     n,
		Seq:       102,
		ContentID: 102,
		Snapshot:  sample.Settings{TdivS: 500e-6},
		Status:    sample.Status{Triggered: true},
		Traces:    []sample.Trace{{Codes8: make([]uint8, n), Valid: n}, {Ch: 1, Codes8: make([]uint8, n), Valid: n}},
	}
	for i := range n {
		t := float64(i-n/2) / rate // seconds from the trigger
		ph := math.Mod(t*1e3+1000, 1)
		c1 := 0.0
		if ph < 0.5 {
			c1 = 3
		}
		c2 := -2 + math.Sin(2*math.Pi*2500*t) // volts on the screen's scale: 2 divisions low
		f.Codes8(0)[i] = Clamp(128 + 25*c1)
		f.Codes8(1)[i] = Clamp(128 + 25*c2 + 0.5)
	}
	return f
}

// DesignHUD is the design example's HUD: both channels at 1 V/div DC, CH2
// two divisions low, the trigger CH1 rising at 1.50 V, Auto, running and
// triggered, in SCOPE.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-309
func DesignHUD() render.HUD {
	h := DefaultHUD()
	h.Ch[0].Show, h.Ch[1].Show = true, true
	h.Ch[0].Probe, h.Ch[1].Probe = 1, 1
	h.Ch[1].OffV = -2
	h.TrigLvlDiv, h.TrigLvlV = 1.5, 1.5
	h.TrigPosFrac = 0.5
	h.SampleS = 1 / 1.024e6
	h.Trigd = true
	h.ChanExplicit = true
	h.UI = ScopeView()
	return h
}

// ScopeView is SCOPE's view in the frame: Adjust on the holdoff, Position
// on the trigger position.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-213
func ScopeView() wsview.View {
	return wsview.View{
		WS: wsview.Scope, Layout: wsview.Layout{MenuW: 30, Shell: true}, Rail: true,
		Scope: &wsview.ScopePane{Pane: wsview.Pane{
			Title: "SCOPE", Again: "F1 again: X-Y",
			Tool: []wsview.Seg{{Key: keyAdjust, Job: "Holdoff"}, {Key: keyPush, Job: "edit"}, {Key: keyPosition, Job: jobTriggerPosition}, {Key: keyPush, Job: "centre"}},
		}},
	}
}

// ShellScenes are the frame's scenes: the design's states, then Scenes'
// workspace scenes in the frame.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211, REQ-DSO-309
func ShellScenes() []Scene {
	live := Scene{Name: "live", Frame: DesignFrame(), HUD: DesignHUD(), Prefill: true}
	out := []Scene{live}
	add := func(name string, edit func(h *render.HUD, f *sample.Frame)) {
		s := Scene{Name: name, Frame: DesignFrame(), HUD: DesignHUD(), Prefill: true}
		edit(&s.HUD, s.Frame)
		out = append(out, s)
	}
	add("stop", func(h *render.HUD, _ *sample.Frame) { h.Running = false })
	add("wait", func(h *render.HUD, _ *sample.Frame) {
		h.Norm, h.Waiting, h.Trigd = true, true, false
		h.TrigLvlDiv, h.TrigLvlV = 3.5, 3.5
	})
	add("arm", func(h *render.HUD, _ *sample.Frame) { h.Norm, h.Single, h.Trigd = true, true, false })
	add("hide", func(h *render.HUD, _ *sample.Frame) { h.Ch[1].Show = false })
	add("zoom", func(h *render.HUD, _ *sample.Frame) { h.Zoom = 10 })
	add("sweep", func(h *render.HUD, _ *sample.Frame) { h.AutosetBusy = true })
	add("marks", func(h *render.HUD, _ *sample.Frame) {
		h.CurOn, h.CurType, h.CurSel = true, 0, 1
		h.CurX = [2]float64{0.3, 0.6}
	})
	add("probe", func(h *render.HUD, _ *sample.Frame) { h.Ch[1].Probe = 10 })
	add("notice", func(h *render.HUD, _ *sample.Frame) {
		h.Notice = "Saved to USB: SDS00012.PNG (the full instrument screen)"
	})
	add("replace", func(h *render.HUD, _ *sample.Frame) {
		h.UI = wsview.View{
			WS:     wsview.Scope,
			Layout: wsview.Layout{MenuW: 116, Sheet: true, HideTraces: true, HideBottom: true, Shell: true},
			Confirm: &wsview.Confirm{
				WSName: "FILE",
				Tabs:   []wsview.Tab{{Name: "TRIG"}, {Name: "ACQ"}, {Name: "FILE", Active: true}, {Name: "SYS"}},
				Rows: []wsview.ConfirmRow{
					{Label: "Setup 03", Value: "Occupied", Col: wsview.Amber},
					{Label: "Saved time/div", Value: "1 ms/div"},
					{Label: "Current time/div", Value: "500 µs/div"},
					{Label: "Trigger", Value: "CH1 rising"},
				},
				Title: "Replace setup 03?",
				Help:  "Replace saves the current setup over slot 03. Cancel keeps the saved setup.",
				Keys:  [5]wsview.Key{{Label: "Cancel", Sel: true}, {}, {}, {}, {Label: "Replace", Dim: true}},
			},
		}
	})
	for _, s := range Scenes() {
		if s.HUD.UI.Layout.MenuW == 0 && s.HUD.UI.Sheet == nil && s.HUD.UI.Picker == nil {
			continue // a bare view: no workspace UI
		}
		s.HUD.UI.Layout.Shell = true
		if s.HUD.UI.Scope != nil {
			s.HUD.UI.Scope = ScopeView().Scope
		}
		s.Name = "shell_" + s.Name
		out = append(out, s)
	}
	return out
}
