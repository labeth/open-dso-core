// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package rendertest

import (
	"math"
	"strconv"
	"sync/atomic"

	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/panel"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The instrument frame's scenes (open-dso/docs/ux): the design's own
// example — CH1 a 0 to 3 V, 1 kHz square at 1 V/div; CH2 a 2 Vpp, 2.5 kHz
// sine two divisions lower; 500 µs/div at 1.024 MS/s, the view 5 ms of a
// 20 ms record — in the states the reference pictures show, and every
// workspace scene of Scenes laid out in the frame.

// contents numbers the fixtures' records.
var contents atomic.Uint64

// newContent is a record's ContentID, never given twice: the renderer keeps
// what it measured by it, and a scene changes its record's codes or volts.
// With one number for all, a scene read the volts of the scene drawn first.
// TRLC-LINKS: REQ-DSO-021
func newContent() uint64 { return 1000 + contents.Add(1) }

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
		ContentID: newContent(),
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
			Tool: []wsview.Seg{{Key: keyAdjust, Job: "Holdoff"}, {Key: keyPush, Job: "edit"}, {Key: keyPosition, Job: jobTriggerPosition}, {Key: keyPush, Job: jobCentre}},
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
		panel.SceneTexts(&s.HUD.UI)
		if b := s.HUD.UI.Bus; b != nil && len(b.Lines) > 0 {
			s.Frame = PacketFrame()
			packetTexts(b, s.Frame)
			s.HUD.TdivS = 200e-6
		}
		switch s.Name { // figures that agree with the picture's
		case "ws_spectrum_window": // peaks inside the plot's 10 MHz
			sp := *s.HUD.UI.Spec
			sp.Rows = append(sp.Rows[:0:0], sp.Rows...)
			for i := range sp.Rows {
				sp.Rows[i].Freq = strconv.FormatFloat(float64(2*sp.Rows[i].Num-1)/4, 'f', -1, 64) + "MHz"
			}
			sp.Marker, sp.MarkHz, sp.MarkText = "MKR 5.75MHz  -18.3dBV", 5.75e6, "M 5.75MHz -18.3dBV"
			s.HUD.UI.Spec = &sp
			s.HUD.TdivS, s.Frame.Snapshot.TdivS = 20e-6, 20e-6
		case "ws_spectrum":
			s.HUD.TdivS, s.Frame.Snapshot.TdivS = 20e-6, 20e-6
		case "ws_sound_harm": // 27 cent under C#3's 138.59 Hz
			s.HUD.UI.Sound.Hz = "136.45 Hz"
		}
		if s.Frame.WinPoints == 4096 && s.HUD.SampleS == 0.5e-6 {
			s.HUD.TdivS, s.Frame.Snapshot.TdivS = 200e-6, 200e-6 // 2 ms at the bus fixture's 2 MS/s
		}
		if span := 10 * s.HUD.TdivS; s.HUD.UI.Sound == nil && math.Abs(float64(s.Frame.WinPoints)*s.Frame.SampleS/span-1) > 0.05 {
			s.Frame.SampleS = span / float64(s.Frame.WinPoints) // the record is the screen's
			s.HUD.SampleS = s.Frame.SampleS
		}
		s.Name = "shell_" + s.Name
		out = append(out, s)
	}
	return out
}

// PacketFrame is a UART capture of six packets with an idle line between
// them, the trigger on the third's start; the fourth's last byte has its stop bit
// low.
// TRLC-LINKS: REQ-DSO-214
func PacketFrame() *sample.Frame {
	const lead, spb = 548, 8
	f := BusFrame()
	c1 := f.Codes8(0)
	for i := range c1 {
		c1[i] = 210
	}
	for p := range packetCount {
		at := lead + p*packetPitch
		for k, b := range []byte("Hi\x55\xAA") {
			for bit := range 10 { // start, eight data bits, stop
				low := bit == 0 || bit < 9 && b>>(bit-1)&1 == 0 || bit == 9 && p == 3 && k == 3
				if low {
					for i := range spb {
						c1[at+(10*k+bit)*spb+i] = 40
					}
				}
			}
		}
	}
	f.Seq, f.ContentID = 104, newContent()
	f.TriggerAt, f.WinPoints, f.Snapshot.TdivS = lead+2*packetPitch, 4000, 200e-6
	return f
}

// The packets of PacketFrame and the samples from one's start to the next's.
const packetCount, packetPitch = 6, 500

// packetTexts gives b the list and the marks of PacketFrame's packets.
// TRLC-LINKS: REQ-DSO-214
func packetTexts(b *wsview.BusPane, f *sample.Frame) {
	b.Marks = nil
	for i := range packetCount {
		at := int(f.TriggerAt) + (i-2)*packetPitch
		b.Marks = append(b.Marks, wsview.PacketMark{I0: at, I1: at + 40*8, Num: i + 1, Sel: i == 1, Match: i != 3, Bad: i == 3})
		if i < len(b.Lines) {
			b.Lines[i].Start = []string{"−500 µs", "−250 µs", "0 s", "+250 µs", "+500 µs", "+750 µs"}[i]
			b.Lines[i].Hex, b.Lines[i].Err, b.Lines[i].Bad = []string{"48", "69", "55", "AA"}, make([]bool, 4), i == 3
			if i == 3 {
				b.Lines[i].Hex[3], b.Lines[i].Err[3] = "ER", true
			}
		}
	}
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
		b.Facts = []wsview.Fact{{Name: "UART", Value: "CH1"}, {Name: "Baud", Value: "250000 · 8N1"}, {Name: "Packet 02", Value: "−250 µs"}, {Name: "Length", Value: "4 bytes"}}
	case v.Eye != nil:
		v.Eye.Caption, v.Eye.SampleS = "UART 31250 8N1 on C1", 0.5e-6
		v.Eye.Figures[0] = [4][2]string{{"BIT RATE", "31.250 kbit/s"}, {"UI", "32us 64.0 samples"}, {"CROSSING", "50.0 %"}, {"FOLDED", "212 UI"}}
		v.Eye.Figures[2] = [4][2]string{{"TIE RMS", "410ns"}, {"TIE PK-PK", "2.1us"}, {"RJ / DJ", "180ns / 1.2us"}, {"PER / C2C", "390ns / 610ns"}}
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
			{Name: "CH1 Freq", Col: wsview.C1, Now: "800 Hz", Mean: "800 Hz", Min: "799 Hz", Max: "801 Hz", Sdev: "0.40 Hz", N: "48"},
			{Name: "CH2 Vpp", Col: wsview.C2, Now: "2.40 V", Mean: "2.40 V", Min: "2.38 V", Max: "2.42 V", Sdev: "10.0 mV", N: "48"},
			{Name: "CH2 Freq", Col: wsview.C2, Now: "800 Hz", Mean: "800 Hz", Min: "798 Hz", Max: "802 Hz", Sdev: "0.90 Hz", N: "48"},
		}
		m.Facts = []wsview.Fact{
			{Name: "A", Value: "−750 µs"},
			{Name: "B", Value: "+750 µs"},
			{Name: "Δt", Value: "1.50 ms", Col: wsview.Amber},
			{Name: "1/Δt", Value: "667 Hz", Col: wsview.Amber},
			{Name: "ΔV", Value: "CH1 −5.76 V  CH2 −1.41 V"},
		}
	}
}
