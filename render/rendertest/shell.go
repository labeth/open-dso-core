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
	add("focus", func(h *render.HUD, _ *sample.Frame) { h.UI.Layout.Focus = true })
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
				Keys:  [5]wsview.Key{{Label: labelCancel, Sel: true}, {}, {}, {}, {Label: "Replace", Dim: true}},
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
		frameTexts(&s.HUD.UI)
		s.Name = "shell_" + s.Name
		out = append(out, s)
	}
	return out
}

// frameTexts gives a workspace scene the texts the panel writes for the
// frame: figures of three digits with their units, facts in place of the
// older cursor lines.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211
func frameTexts(v *wsview.View) {
	switch {
	case v.Bus != nil && v.Bus.Off:
		v.Bus.Stream, v.Bus.Caption = true, "UART 115200 8N1 on C1"
	case v.Bus != nil:
		b := v.Bus
		b.Caption = "6 packets"
		for i := range b.Lines {
			b.Lines[i].Start = []string{"−484 µs", "−376 µs", "−268 µs", "−160 µs", "−52.0 µs", "+56.0 µs"}[i%6]
		}
		b.Facts = []wsview.Fact{{Name: "UART", Value: "CH1"}, {Name: "Baud", Value: "31250 · 8N1"}, {Name: "Packet 02", Value: "−376 µs"}, {Name: "Length", Value: "4 bytes"}}
	case v.Eye != nil:
		v.Eye.Caption = "UART 31250 8N1 on C1"
	case v.Spec != nil:
		s := v.Spec
		s.Caption = "CH1 · 0–10.0 MHz · RBW 4.88 kHz · floor -71 dBV"
		s.Head = [4]string{"Frequency", "Level", "Relative", "Harmonic"}
		if len(s.Rows) == 3 {
			s.Rows = []wsview.SpecRow{
				{Num: 1, Freq: "1.00 MHz", Level: "8.90 dBV", Rel: "0.00 dB", Harm: "H1", Sel: true},
				{Num: 2, Freq: "3.00 MHz", Level: "−2.91 dBV", Rel: "−11.81 dB", Harm: "H3"},
				{Num: 3, Freq: "5.00 MHz", Level: "−11.10 dBV", Rel: "−20.00 dB", Harm: "H5"},
			}
			s.Marker, s.MarkText = "1.00 MHz  8.90 dBV  H1", "1.00 MHz"
		}
	case v.Meas != nil:
		m := v.Meas
		m.Caption = "N 48 · 2.4 s"
		m.Stats = []wsview.StatRow{
			{Name: "CH1 Vpp", Col: wsview.C1, Now: "5.68 V", Mean: "5.68 V", Min: "5.60 V", Max: "5.76 V", Sdev: "40.0 mV", N: "48"},
			{Name: "CH1 Freq", Col: wsview.C1, Now: "1.00 kHz", Mean: "1.00 kHz", Min: "999 Hz", Max: "1.00 kHz", Sdev: "0.40 Hz", N: "48"},
			{Name: "CH2 Vpp", Col: wsview.C2, Now: "4.80 V", Mean: "4.80 V", Min: "4.76 V", Max: "4.84 V", Sdev: "20.0 mV", N: "48"},
			{Name: "CH2 Freq", Col: wsview.C2, Now: "—", Mean: "—", Min: "—", Max: "—", Sdev: "—", N: "0"},
		}
		m.Facts = []wsview.Fact{
			{Name: "A", Value: "−750 µs"},
			{Name: "B", Value: "+750 µs"},
			{Name: "Δt", Value: "1.50 ms", Col: wsview.Amber},
			{Name: "1/Δt", Value: "667 Hz", Col: wsview.Amber},
			{Name: "ΔV", Value: "CH1 5.60 V  CH2 −1.20 V"},
		}
	}
}
