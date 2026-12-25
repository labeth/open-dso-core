// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"bytes"
	"slices"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/touchui"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// A channel switched on over a record it is not in has no trace, no reading
// and no frequency: its place in the record is a flat line nobody sampled.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func TestAChannelNotInTheRecordIsNotDrawn(t *testing.T) {
	f := flatFrame(168, 128)
	f.Traces[1].Unread = true
	hud := HUD{Ch: [MaxChans]Channel{{VdivV: 1, Show: true}, {VdivV: 1, Show: true}}, TdivS: 500e-6, TrigPosFrac: .5, NumChans: 2, ChanExplicit: true}
	sf := NewImage565(m800)
	drawTraces(sf, fullPlot, f, hud, nil)
	if n := countColor(sf, colC2); n != 0 {
		t.Errorf("%d points of channel 2's colour over a record without it", n)
	}
	if n := countColor(sf, colC1); n == 0 {
		t.Error("channel 1 is in the record and not drawn")
	}
	if chanMeasure(f, hud, 1) != nil {
		t.Error("channel 2 is measured")
	}
	f.Flags.Set(sample.Envelope, true)
	for ch := range f.Traces {
		f.Traces[ch].Min8, f.Traces[ch].Max8 = f.Traces[ch].Codes8, f.Traces[ch].Codes8
	}
	sf = NewImage565(m800)
	drawTraces(sf, fullPlot, f, hud, nil)
	if n := countColor(sf, colC2); n != 0 {
		t.Errorf("envelope: %d points of channel 2's colour", n)
	}

	d := HD{v: &touchui.View{}}
	d.v.State.On = [4]bool{true, true}
	d.takeTraces(f)
	if d.drawn != 1 || d.order[0] != 0 {
		t.Errorf("the touch layout draws %d traces, the first of channel %d", d.drawn, d.order[0]+1)
	}
}

// refHUD is a HUD with reference A of channel 1, stored at 1 V/div, 100 us/div
// and the trigger in the middle.
// TRLC-LINKS: REQ-DSO-138
func refHUD(codes []uint8) HUD {
	hud := HUD{Ch: [MaxChans]Channel{{VdivV: 1, Show: true}, {VdivV: 1}}, TdivS: 100e-6, TrigPosFrac: .5, NumChans: 2, ChanExplicit: true}
	hud.Ref[0][0], hud.RefShow[0], hud.RefVdiv[0][0], hud.RefProbe[0][0] = codes, true, 1, 1
	hud.RefTdivS[0], hud.RefPosFrac[0] = 100e-6, .5
	return hud
}

// refExtent is the first and the last column reference A is drawn in on the row
// of code, -1 for none, by each of the two ways it is drawn.
// TRLC-LINKS: REQ-DSO-138
func refExtent(hud HUD, code float64) (at [2][2]int) {
	for i, draw := range []func(Canvas){
		func(c Canvas) { drawRefs(c, fullPlot, nil, hud) },
		func(c Canvas) { drawShellRefs(c, fullPlot, nil, hud) },
	} {
		sf := NewImage565(m800)
		draw(sf)
		at[i] = [2]int{-1, -1}
		for x := range fullPlot.w {
			if at565(sf, x, fullPlot.sy(code)) != 0 {
				if at[i][0] < 0 {
					at[i][0] = x
				}
				at[i][1] = x
			}
		}
	}
	return at
}

// A stored reference keeps its times: at ten times the time/div it is a tenth as
// wide about the trigger and nothing is drawn beside it; at a tenth it runs past
// the screen; a moved trigger position takes it along.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-138
func TestAReferenceKeepsItsTimes(t *testing.T) {
	hud := refHUD(slices.Repeat([]uint8{178}, 800))
	w := fullPlot.w
	for _, c := range []struct {
		tdiv, pos float64
		zoom      int
		from, to  int
	}{
		{100e-6, .5, 1, 0, w}, {1e-3, .5, 1, w * 45 / 100, w * 55 / 100}, {10e-6, .5, 1, 0, w},
		{100e-6, .25, 1, 0, w * 3 / 4}, {1e-3, .1, 1, w * 5 / 100, w * 15 / 100},
	} {
		hud.TdivS, hud.TrigPosFrac, hud.Zoom = c.tdiv, c.pos, c.zoom
		for i, at := range refExtent(hud, 178) {
			if d0, d1 := at[0]-c.from, at[1]+1-c.to; d0 < -6 || d0 > 6 || d1 < -6 || d1 > 6 {
				t.Errorf("way %d at %g s/div, trigger at %g: columns %v, want %d to %d", i, c.tdiv, c.pos, at, c.from, c.to)
			}
		}
	}
	// a pulse between the columns of a squeezed reference is still there
	codes := slices.Repeat([]uint8{128}, 800)
	codes[403] = 228
	hud = refHUD(codes)
	hud.TdivS = 1e-3
	for i, at := range refExtent(hud, 200) {
		if at[0] < 0 {
			t.Errorf("way %d: a one-column pulse is lost at ten times the time/div", i)
		}
	}
}

// A reference of an inverted channel lies on the trace it was stored from, with
// the offset and a zoomed step of the channel too.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-138
func TestAReferenceTurnsOverWithItsChannel(t *testing.T) {
	for _, zoom := range []int{1, 2} {
		for _, inv := range []bool{false, true} {
			hud := refHUD(slices.Repeat([]uint8{140}, 800))
			hud.Ch[0].Inv, hud.Ch[0].Zoom = inv, zoom
			hud.Ch[0].VdivV = 1 / float64(zoom) // the range stays 1 V/div
			c := hud.Ch[0]
			line := refLine(hud, 0, 0, 25)
			if got, want := line.of(140), c.shown(25, 140); got != want {
				t.Errorf("inverted %v, zoom %d: the reference at code %g, its trace at %g", inv, zoom, got, want)
			}
			// 1 V up on the grid: the record of now has the same signal a division (25 codes) higher
			hud.Ch[0].OffV = 1
			c = hud.Ch[0]
			line = refLine(hud, 0, 0, 25)
			if got, want := line.of(140), c.shown(25, 165); got != want {
				t.Errorf("inverted %v, zoom %d, moved 1 V: the reference at code %g, the trace at %g", inv, zoom, got, want)
			}
		}
	}
}

// The badge of a trigger off the screen waits at the end it went off, longer
// than one at its place, whose size says nothing of an edge.
// TRLC-LINKS: REQ-DSO-321
func TestTheTimeBadgeStaysAtTheEdge(t *testing.T) {
	p := plotArea{w: 700, h: 360}
	g := shellGeo{gx: 40, gy: 30, gw: 700, gh: 360}
	hud := HUD{NumChans: 2}
	for _, x := range []struct{ tx, away, x0, x1 int }{{350, 0, 384, 397}, {-1, -1, 40, 57}, {-1, 1, 723, 740}, {0, 0, 40, 53}} {
		b := trigMarks(p, hud, g, x.tx, x.away, 180)[0]
		if b.Min.X != x.x0 || b.Max.X != x.x1 {
			t.Errorf("column %d, away %d: badge %v, want columns %d to %d", x.tx, x.away, b, x.x0, x.x1)
		}
	}
	if b := trigMarks(p, hud, g, -1, 0, 180)[0]; !b.Empty() {
		t.Errorf("no trigger to show: badge %v", b)
	}
	const n = 40000
	f := &sample.Frame{WinPoints: n / 4, TriggerAt: 12000, Traces: []sample.Trace{{Codes8: make([]uint8, n), Valid: n}}}
	for off, want := range map[float64]int{0: 0, .05: -1, -.05: 1} { // the window panned right: the trigger is left of it
		if got := trigAway(f, HUD{Zoom: 10, ZoomOff: off, TrigPosFrac: .5}); got != want {
			t.Errorf("panned by %g: the trigger is away to %d, want %d", off, got, want)
		}
	}
}

// While no record of the time/div set has come, nothing round the plot reads the
// old one: the picture is that of a scope without a record.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-304
func TestNoReadingsOfTheOldTimebase(t *testing.T) {
	f := flatFrame(168, 88)
	f.Depth = 123456
	for i := range f.Traces[0].Codes8 {
		f.Traces[0].Codes8[i] = uint8(100 + 60*(i/128%2))
	}
	hud := defaultHUD()
	hud.UI.WS, hud.ShowMeas = wsview.Scope, true
	hud.TdivS = 100e-3
	draw := func(f *sample.Frame) []byte {
		sf := NewImage565(m800)
		Render(sf, f, hud)
		foot := H - shFootH
		return slices.Concat(pixRows(sf, shHeadH, shHeadH+shSubH-1), pixRows(sf, foot, H))
	}
	if !bytes.Equal(draw(f), draw(nil)) {
		t.Error("the sub-bar or the foot reads the record of the old time/div")
	}
}

// pixRows are the pixels of rows [from, to) of m.
// TRLC-LINKS: REQ-DSO-021
func pixRows(m *Image565, from, to int) (b []byte) {
	for y := from; y < to; y++ {
		for x := range W {
			v := at565(m, x, y)
			b = append(b, byte(v), byte(v>>8))
		}
	}
	return b
}

// A video trigger on any line names no line 0.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-333
func TestVideoTriggerOnEveryLine(t *testing.T) {
	hud := HUD{TrigType: 3}
	if got := string(appendTrigTag(nil, hud)); got != "CH1 video · every line" {
		t.Errorf("any line: %q", got)
	}
	hud.TrigQual.VideoLine = 20
	if got := string(appendTrigTag(nil, hud)); got != "CH1 video line 20" {
		t.Errorf("line 20: %q", got)
	}
}

// The foot tells what changes the picture without a word elsewhere: the
// acquisition mode, a channel's bandwidth limit and its invert.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-333
func TestTheFootNamesModeLimitAndInvert(t *testing.T) {
	hud := defaultHUD()
	plain := footChans(nil, hud, 0, 0, 0, 1)
	for _, set := range []func(*Channel){func(c *Channel) { c.BW = true }, func(c *Channel) { c.Inv = true }} {
		h := hud
		set(&h.Ch[0])
		if footChans(nil, h, 0, 0, 0, 1) <= plain || footChans(nil, h, 0, 0, 0, 3) != footChans(nil, hud, 0, 0, 0, 3) {
			t.Error("the channel's foot does not name its limit and invert, or does so without the room")
		}
	}
	foot := func(tag string) []byte {
		h := hud
		h.AcqTag = tag
		sf := NewImage565(m800)
		Render(sf, nil, h)
		return pixRows(sf, H-shFootH, H)
	}
	if bytes.Equal(foot(""), foot("Avg 256")) {
		t.Error("the foot looks alike with and without averaging")
	}
}

// A probe factor below 1 counts: a record taken behind 0.1x is drawn and read at
// the volts it was taken with, after a change of the factor too.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-403
func TestAProbeFactorBelowOneIsDrawn(t *testing.T) {
	tr := &sample.Trace{Codes8: []uint8{128}, Valid: 1, Format: sample.Format8, CodesPerDiv: 25, Scale: sample.Scale{PerCode: .1 / 25, Zero: 128}, Probe: .1}
	k := &touchui.Channel{Coupling: "DC", Probed: 1}
	k.Scale.V = .1
	if z, s := HDPlaced(tr, k); z != 1 || s != 0 {
		t.Errorf("a record of 0.1x at its own scale is drawn %g times as tall, %g div away", z, s)
	}
	c := Channel{VdivV: 1, Probe: .1} // 1 V/div at the input
	if vpc, _ := c.scale(25); vpc != 1.0/25*hal.ProbeFactor(.1) {
		t.Errorf("%g V a code", vpc)
	}
	for p, want := range map[float64]string{.1: "0.1", .001: "0.001", 1: "1", 2.5: "2.5", 10: "10", 1000: "1000"} {
		if got := string(appendProbe(nil, p)); got != want {
			t.Errorf("the foot writes a factor of %g as %q", p, got)
		}
	}
}
