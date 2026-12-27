package render

import (
	"fmt"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/analysis"
	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// TestDecodeStripClearsTrace: with a protocol decoded, the Y-T plot ends
// above the decode strip in every workspace, so a trace low on the screen
// (here 3.5 divisions under the centre, where the strip covered it) is drawn
// above the decoded bytes, and the -4 division row sits just over the strip.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-214
func TestDecodeStripClearsTrace(t *testing.T) {
	const n = 1024
	f := &sample.Frame{
		WinPoints: n,
		TriggerAt: n / 2,
		SourcePtp: 0,
		SampleS:   1e-6,
		Snapshot:  sample.Settings{TdivS: 100e-6},
		Status:    sample.Status{Triggered: true},
		Traces:    []sample.Trace{{Codes8: make([]uint8, n), Valid: n}, {Ch: 1, Codes8: make([]uint8, n), Valid: n}},
	}
	for i := range f.Codes8(0) {
		f.Codes8(0)[i] = 128 - 88 // -3.52 div
	}
	{
		h := defaultHUD()
		h.TdivS, h.SampleS, h.TrigPosFrac = 100e-6, 1e-6, 0.5
		h.DecProto, h.DecBaud = 2, 9600
		h.Ch[1].Show, h.Ch[0].Show, h.ChanExplicit = false, true, true
		p := fullPlot.aboveStrip()
		if p.sy(28) >= m800.decodeStripTop() || p.last() >= m800.decodeStripTop() {
			t.Fatalf("-4 div at row %d, plot ends %d: in the strip from %d", p.sy(28), p.last(), m800.decodeStripTop())
		}
		sf := NewImage565(m800)
		Render(sf, f, h)
		x, found := 300, -1
		for y := 12; y < m800.decodeStripTop(); y++ {
			if at565(sf, x, y) == pack565(colC1) {
				found = y
			}
		}
		if found < 0 {
			t.Errorf("the trace at -3.5 div is not above the decode strip (column %d)", x)
		}
		h.DecProto = 0
		if q := fullPlot; decodeStrip(h) || q.last() != H-1 {
			t.Errorf("no decode, yet the plot ends at %d", q.last())
		}
	}
}

// lateSPIFlash is a record of a 104 MHz SPI flash's bursts of msg, mode 0
// MSB first, its data launched lateS after the falling clock edge (a fast
// device's late data: past the next rising edge), the clock on C2 and the
// data on C1, sampled every 2 ns; the record starts startS into the first
// burst and its bursts are gapS apart.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func lateSPIFlash(msg []byte, lateS, startS, gapS float64, n int) (c1, c2 []uint8) {
	const period = 1 / 104e6
	type tr struct {
		t  float64
		up bool
	}
	var clk, dat []tr
	cl, dl := false, false
	set := func(list *[]tr, lvl *bool, at float64, v bool) {
		if *lvl != v {
			*list = append(*list, tr{at, v})
			*lvl = v
		}
	}
	for t := -startS; t < float64(n)*2e-9; t += float64(8*len(msg))*period + gapS {
		for i := range 8 * len(msg) {
			start := t + float64(i)*period
			set(&dat, &dl, start+lateS, msg[i/8]>>(7-i%8)&1 == 1)
			set(&clk, &cl, start+period/2, true)
			set(&clk, &cl, start+period, false)
		}
	}
	render := func(list []tr) []uint8 {
		out := make([]uint8, n)
		lvl, k := false, 0
		for i := range out {
			at := float64(i) * 2e-9
			for k < len(list) && list[k].t <= at {
				lvl = list[k].up
				k++
			}
			v := 70.0
			if lvl {
				v = 170
			}
			if k > 0 && at-list[k-1].t < 1.5e-9 { // a 1.5 ns ramp after each transition
				f := (at - list[k-1].t) / 1.5e-9
				if lvl {
					v = 70 + 100*f
				} else {
					v = 170 - 100*f
				}
			}
			out[i] = uint8(v)
		}
		return out
	}
	return render(dat), render(clk)
}

// TestDecodeStripReadsTheListsBytes: a 104 MHz SPI flash's late data, at
// 100 ns/div, on a screen of a tenth of the record that starts in the middle
// of a burst. The strip shows the bytes the packet list holds for the
// samples on screen (and the bytes sent): it decodes the record with the
// panel's settings, SPI's data delay among them; without it the strip read
// each bit one clock late ("80 08 00 7F A9" for "0B 00 10 00 FF").
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestDecodeStripReadsTheListsBytes(t *testing.T) {
	msg := append([]byte{0x0B, 0x00, 0x10, 0x00, 0xFF}, "SPI FLASH 104MHZ OPEN-SDS 0123  "...)
	const n, win, delayNs = 5000, 500, 7.5
	c1, c2 := lateSPIFlash(msg, 7e-9, 1.5e-6, 2e-6, n)
	f := &sample.Frame{WinPoints: win, TriggerAt: 2600, SampleS: 2e-9, Seq: 7, Snapshot: sample.Settings{TdivS: 100e-9}, Status: sample.Status{Triggered: true}, Traces: []sample.Trace{{Codes8: c1, Valid: n}, {Ch: 1, Codes8: c2, Valid: n}}}
	h := defaultHUD()
	h.DecProto, h.DecChA, h.DecChB, h.DecDelayNs = 4, 1, 0, delayNs
	strip := decodeFrame(f, h)
	// the packet list: the panel's decode of the record, grouped
	list := analysis.Packets(framecalc.Decode(f, framecalc.Params(framecalc.ProtoSPI, 0, 0, 1, 0, false, false, false, 0, delayNs, "", false)), n)
	if !strip.OK || len(list) == 0 {
		t.Fatalf("strip %v %q, %d packets", strip.OK, strip.Error, len(list))
	}
	var whole *analysis.Packet
	for i := range list {
		if list[i].Complete {
			whole = &list[i]
			break
		}
	}
	if whole == nil || string(whole.Bytes) != string(msg) {
		t.Fatalf("the list holds no complete packet of the message: %+v", list)
	}
	left, right := 2600-win/2, 2600+win/2 // the screen: the trigger at the middle
	// the strip's text on screen, and the complete packet's bytes there
	var shown, listed []string
	var sent []byte
	k := 0
	for _, s := range strip.Spans {
		if s.Kind != "data" {
			continue
		}
		in := s.I0 >= left && s.I1 < right
		if in {
			shown = append(shown, s.Text)
		}
		if s.I0 >= whole.I0 && s.I1 <= whole.I1 {
			if in {
				listed = append(listed, fmt.Sprintf("%02X", whole.Bytes[k]))
				sent = append(sent, whole.Bytes[k])
			}
			k++
		}
	}
	got, want := strings.Join(shown, " "), strings.Join(listed, " ")
	if len(shown) < 8 || got != want || !strings.Contains(string(msg), string(sent)) {
		t.Fatalf("strip on screen %s, the list there %s (sent % X)", got, want, msg)
	}
}

// The strip's head counts the bytes the packet list shows: a record that
// begins inside a byte decodes the rest of it as a byte of its own, which is
// none of the bus's.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-214
func TestDecodeStripHeadCountsTheListsBytes(t *testing.T) {
	msg := []byte("SPI FLASH")
	const n = 5000
	c1, c2 := lateSPIFlash(msg, 0, 0.5e-6, 2e-6, n)
	f := &sample.Frame{WinPoints: n, TriggerAt: n / 2, SampleS: 2e-9, Seq: 9, Snapshot: sample.Settings{TdivS: 1e-6}, Status: sample.Status{Triggered: true}, Traces: []sample.Trace{{Codes8: c1, Valid: n}, {Ch: 1, Codes8: c2, Valid: n}}}
	h := defaultHUD()
	h.DecProto, h.DecChA, h.DecChB = 4, 1, 0
	res := decodeFrame(f, h)
	whole := 0
	for _, p := range analysis.Packets(res, n) {
		if p.Complete {
			whole += len(p.Bytes)
		}
	}
	if whole == 0 || len(res.Bytes) <= whole {
		t.Fatalf("%d bytes decoded, %d in whole packets: the record cuts none", len(res.Bytes), whole)
	}
	if got, want := decodeHead(f, h, res), fmt.Sprintf("SPI  %d bytes", whole); got != want {
		t.Errorf("head %q, want %q", got, want)
	}
}

// The lane's packets are the list's, as good or as faulty as there: an I2C
// read, whose last byte the master leaves unacknowledged to end it, is good; an
// address no device answered, a refused write byte and a USB data byte with a
// wrong CRC are not, shown a packet or a byte at a time.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-214
func TestDecodeLaneFaultsAreTheLists(t *testing.T) {
	sp := func(at int, kind, text string, v int) decode.Span {
		return decode.Span{I0: at, I1: at + 9, Kind: kind, Text: text, Val: v}
	}
	for _, c := range []struct {
		name, proto string
		spans       []decode.Span
		bad         bool
	}{
		{"a read", "i2c", []decode.Span{sp(10, "start", "S", 0), sp(20, "addr", "50", 0x50), sp(30, "rw", "R", 1), sp(40, "ack", "A", 0), sp(50, "data", "12", 0x12), sp(60, "ack", "A", 0), sp(70, "data", "34", 0x34), sp(80, "nak", "N", 1), sp(90, "stop", "P", 0)}, false},
		{"no answer to a read", "i2c", []decode.Span{sp(10, "start", "S", 0), sp(20, "addr", "50", 0x50), sp(30, "rw", "R", 1), sp(40, "nak", "N", 1), sp(90, "stop", "P", 0)}, true},
		{"a write byte refused", "i2c", []decode.Span{sp(10, "start", "S", 0), sp(20, "addr", "50", 0x50), sp(30, "rw", "W", 0), sp(40, "ack", "A", 0), sp(50, "data", "12", 0x12), sp(60, "nak", "N", 1), sp(90, "stop", "P", 0)}, true},
		{"a wrong CRC", "usbls", []decode.Span{sp(10, "sync", "SYNC", 0), sp(20, "addr", "DATA0", 3), sp(50, "data", "12", 0x12), sp(60, "crc-error", "!34", 0x34)}, true},
	} {
		list := analysis.Packets(decode.Result{OK: true, Proto: c.proto, Spans: c.spans, SPB: 1}, 200)
		if len(list) != 1 || list[0].Bad() != c.bad {
			t.Fatalf("%s: the list says %+v", c.name, list)
		}
		mark := wsview.PacketMark{I0: list[0].I0, I1: list[0].I1, Num: 1, Err: list[0].Bad()}
		for name, draw := range map[string]func(*lane){
			"packets": (*lane).drawPackets, "units": (*lane).drawUnits,
			"packets without a list": func(l *lane) { l.marks = nil; l.drawPackets() },
		} {
			sf := NewImage565(m800)
			l := lane{sf: sf, w: 800, top: 100, perCol: .25, spans: c.spans, encl: make([]bool, len(c.spans)), marks: []wsview.PacketMark{mark}, sel: -1}
			draw(&l)
			red := false
			for y := 100; y < 100+laneH; y++ {
				for x := range 800 {
					red = red || at565(sf, x, y) == pack565(cDangerFg)
				}
			}
			if red != c.bad {
				t.Errorf("%s, %s: a fault's edge %v, want %v", c.name, name, red, c.bad)
			}
		}
	}
	run := packetRun{i1: 3000}
	l := lane{w: 800, perCol: .25}
	l.addUnit(&run, &decode.Span{Kind: "nak", Text: "N"}, true)
	if got := run.str(); got != "" {
		t.Errorf("a missing acknowledge is written %q", got)
	}
}
