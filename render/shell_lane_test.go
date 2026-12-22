// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/analysis"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// busScene is BUS's packets scene.
// TRLC-LINKS: REQ-DSO-214
func busScene(t *testing.T) rendertest.Scene {
	t.Helper()
	for _, s := range rendertest.ShellScenes() {
		if s.Name == "shell_ws_bus_packets" {
			return s
		}
	}
	t.Fatal("no packets scene")
	return rendertest.Scene{}
}

// draw gives the texts and the picture of a scene.
// TRLC-LINKS: REQ-DSO-021
func draw(s rendertest.Scene) ([]render.TextRun, *render.Image565) {
	render.ResetShellHold()
	sf := render.NewImage565(&render.Metrics800x480)
	return render.RecordTexts(sf, func() { render.Render(sf, s.Frame, s.HUD, true) }), sf
}

// A packet with a byte that was decoded with an error says so: "Error", in
// the fault's colour as the byte, picked or not; "OK" is a sound packet's.
// TRLC-LINKS: REQ-DSO-214
func TestABadByteMakesThePacketAnError(t *testing.T) {
	s := busScene(t)
	render.Night()
	fault := render.PlainToken("danger-fg")
	for _, sel := range []bool{false, true} {
		b := *s.HUD.UI.Bus
		b.Lines = slices.Clone(b.Lines)
		for i := range b.Lines {
			b.Lines[i].Sel, b.Lines[i].Err, b.Lines[i].Bad = i == 3 && sel, nil, false
		}
		b.Lines[3].Hex, b.Lines[3].Err, b.Lines[3].Bad = []string{"48", "ER", "55", "AA"}, []bool{false, true, false, false}, true
		b.Lines[1].Bad = true // its bad byte is on a line of its own
		s.HUD.UI.Bus = &b
		runs, _ := draw(s)
		count := map[string]int{}
		for _, r := range runs {
			if r.S != "ER" && r.S != "Error" && r.S != "OK" {
				continue
			}
			if r.C == fault || r.S == "OK" {
				count[r.S]++
			}
		}
		if count["Error"] != 2 || count["ER"] < 1 || count["OK"] != 3 {
			t.Errorf("picked %v: %v, want two errors, a bad byte and three sound packets", sel, count)
		}
	}
}

// Where a byte has no room the lane has one block a packet with its number
// and its first bytes, a framing error of the decoder's in it as "ER"; with
// room it has a block a byte.
// TRLC-LINKS: REQ-DSO-214
func TestTheLaneShowsPacketsWhereBytesHaveNoRoom(t *testing.T) {
	s := busScene(t)
	res := render.DecodeFrame(s.Frame, s.HUD)
	if !res.OK {
		t.Fatalf("the scene's bus: %s", res.Error)
	}
	var marks []wsview.PacketMark
	for i, p := range analysis.Packets(res, s.Frame.Len()) {
		marks = append(marks, wsview.PacketMark{I0: p.I0, I1: p.I1, Num: i + 1, Sel: i == 1, Bad: slices.Contains(p.ByteErr, true)})
	}
	b := *s.HUD.UI.Bus
	b.Marks = marks
	s.HUD.UI.Bus = &b
	lane := func() (texts []string) {
		runs, _ := draw(s)
		g := render.ShellRegionsOf(&render.Metrics800x480, s.Frame, s.HUD)
		for _, r := range runs {
			if r.Y >= g.FootT-40 && r.Y < g.FootT && r.Ink.Max.X < g.WsW && !r.Ink.Empty() {
				texts = append(texts, r.S)
			}
		}
		return texts
	}
	if len(marks) != 6 || !marks[3].Bad || marks[2].Bad {
		t.Errorf("the decoder's framing error is not the fourth packet's: %+v", marks)
	}
	if got := lane(); !slices.Equal(got, []string{"01", "02", "03", "04", "05", "06"}) {
		t.Errorf("bytes without room: the lane has %q", got)
	}
	s.HUD.Zoom = 5
	if got := lane(); len(got) == 0 || slices.ContainsFunc(got, func(s string) bool { return s[0] == '0' }) || !slices.Contains(got, "55") {
		t.Errorf("bytes with room: the lane has %q", got)
	}
	s.HUD.Zoom, s.Frame = 1, rendertest.BusFrame() // one long packet
	s.Frame.Snapshot.TdivS = s.HUD.TdivS
	b.Marks = []wsview.PacketMark{{I0: 60, I1: 2200, Num: 1}}
	if got := lane(); len(got) != 1 || !strings.HasPrefix(got[0], "01 · 48 69 55 AA") || !strings.HasSuffix(got[0], "…") {
		t.Errorf("one long packet: the lane has %q", got)
	}
}

// BUS tells both channels' zero, whichever the bus is read on.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-321
func TestBusMarksBothZeros(t *testing.T) {
	s := busScene(t)
	s.HUD.Ch[0].Show, s.HUD.Ch[1].Show, s.HUD.ChanExplicit = true, true, true
	s.HUD.DecChA = 1
	s.HUD.Ch[0].OffV, s.HUD.Ch[1].OffV = s.HUD.Ch[0].VdivV, -2*s.HUD.Ch[1].VdivV
	runs, _ := draw(s)
	g := render.ShellRegionsOf(&render.Metrics800x480, s.Frame, s.HUD)
	for _, want := range []string{"1", "2"} {
		if !slices.ContainsFunc(runs, func(r render.TextRun) bool {
			return r.S == want && r.Y > g.Plot.Min.Y-10 && r.Y < g.Plot.Max.Y && (r.Ink.Max.X <= g.Plot.Min.X+2 || r.Ink.Min.X >= g.Plot.Max.X-2)
		}) {
			t.Errorf("no zero marker of CH%s", want)
		}
	}
}

// Without a packet the table's header is not written over by the bus's name,
// which the facts beside it tell.
// TRLC-LINKS: REQ-DSO-214
func TestTheHeaderHasNoBusNameOverIt(t *testing.T) {
	s := busScene(t)
	b := *s.HUD.UI.Bus
	b.Lines, b.Marks, b.Caption, b.Empty = nil, nil, "UART 115200 baud 8N1 on CH1, detected", "No packet in this record"
	s.HUD.UI.Bus = &b
	runs, _ := draw(s)
	for _, r := range runs {
		if strings.HasPrefix(r.S, "UART 115200") {
			t.Errorf("%q in the table's header", r.S)
		}
	}
}
