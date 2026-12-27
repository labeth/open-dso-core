// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// TestVisualPictures: each bus's picture draws from its spans (a MIDI
// capture's pushes and releases, DMX's levels, LEDs, PS/2's keys, the
// readings, the frames), says what it shows, and paints the picture.
// TRLC-LINKS: REQ-DSO-281
func TestVisualPictures(t *testing.T) {
	sp := func(kind, text string, i0, val int) decode.Span {
		return decode.Span{Kind: kind, Text: text, I0: i0, I1: i0 + 10, Val: val}
	}
	data := func(i0 int, vals ...int) []decode.Span {
		out := []decode.Span{}
		for k, v := range vals {
			out = append(out, sp("data", "", i0+20*k, v))
		}
		return out
	}
	cases := []struct {
		proto string
		spans []decode.Span
		want  string // in the line beside the title
	}{
		{"midi", data(100, 0x90, 60, 100, 0x90, 64, 90, 0x80, 60, 0), "2 pushed (filled), 1 released"},
		{"dmx512", append([]decode.Span{sp("sof", "BRK", 0, 0)}, data(10, 0, 255, 128, 7)...), "3 slots"},
		{"ws281x", append(append([]decode.Span{sp("sof", "", 0, 0)}, data(10, 255, 0, 0, 0, 255, 0)...), sp("rw", "RST", 500, 0)), "2 LEDs"},
		{"ps2", data(0, 0x1c, 0xf0, 0x1c, 0xe0, 0x74), "3 key events"},
		{"irnec", []decode.Span{sp("sof", "LDR", 0, 0), sp("data", "A04", 10, 4), sp("data", "C16", 30, 0x16)}, "newest"},
		{"caliper", []decode.Span{sp("rw", "12.34mm", 0, 1234)}, "newest"},
		{"lin", []decode.Span{sp("sof", "BRK", 0, 0), sp("data", "ID02", 10, 0xc2), sp("data", "12", 20, 0x12), sp("data", "CKCB", 30, 0xcb)}, "1 identifier"},
		{"canfd", []decode.Span{sp("sof", "SOF", 0, 0), sp("id", "123", 5, 0x123), sp("data", "55", 10, 0x55)}, "1 identifier"},
		{"uart", data(0, 'H', 'i', '\n'), "text"},
	}
	for _, k := range cases {
		sf := NewImage565(m800)
		a := visArea{x0: 0, y0: 30, w: 770, h: 380, n: 1000, dt: 1e-5}
		title, sub := visDrawBus(sf, a, decode.Result{OK: true, Proto: k.proto, Spans: k.spans})
		if title == "" || !strings.Contains(sub, k.want) {
			t.Fatalf("%s: %q / %q, want %q", k.proto, title, sub, k.want)
		}
		painted := 0
		for y := a.y0; y < a.y0+a.h; y++ {
			for x := range a.w {
				if at565(sf, x, y) != 0 {
					painted++
				}
			}
		}
		if painted < 20 {
			t.Fatalf("%s: the picture painted %d pixels", k.proto, painted)
		}
	}
}

// TestVisualPicturesNeverBreak: random spans of every kind, every plot a
// layout makes, a record with no samples: each picture draws without a panic,
// and inside its rectangle on Visual's own plots, in every typeface.
// TRLC-LINKS: REQ-DSO-281, REQ-DSO-324
func TestVisualPicturesNeverBreak(t *testing.T) {
	defer Night()
	protos := []string{"midi", "dmx512", "ws281x", "ps2", "irnec", "caliper", "wiegand", "pwm", "dcf77", "quad", "stepper", "lin", "canfd", "uart", "spi"}
	kinds := []string{"data", "data", "data", "sof", "rw", "id", "frame-error"}
	texts := []string{"", "A04", "C16", "F42", "C4660", "12.34mm", "26b", "50.0%", "MIN12", "HR3", "DAY9", "MON1", "YR26", "F12", "R-3", "ID02", "CK12", "!CK12", "RST", "H12"}
	seed := uint32(5)
	rnd := func(n int) int { seed = seed*1664525 + 1013904223; return int(seed>>8) % n }
	for it := range 3000 {
		useSkin(&wsview.Layout{Typeface: it % len(design.Typefaces)})
		skin.RUnlock()
		var spans []decode.Span
		for k, n := 0, rnd(400); k < n; k++ {
			spans = append(spans, decode.Span{Kind: kinds[rnd(len(kinds))], Text: texts[rnd(len(texts))], I0: rnd(5000), I1: rnd(5000), Val: rnd(1 << 20)})
		}
		sf := NewImage565(m800)
		// Visual's plots (the rail's menu, a sheet's; from the top) must hold
		// the picture; any other size of plot only must not break it
		isReal := rnd(2) == 0
		p := partPlot([]int{30, 116}[rnd(2)], 0)
		if !isReal {
			p = partPlot(rnd(W), rnd(300))
		}
		a := visArea{x0: 0, y0: p.y0 + 16, w: p.w, h: p.h - 18, n: rnd(3) * rnd(10000), dt: float64(rnd(3)) * 1e-6}
		proto := protos[rnd(len(protos))]
		visDrawBus(sf, a, decode.Result{OK: true, Proto: proto, Spans: spans})
		for y := 0; isReal && y < H; y++ {
			for x := 0; x < W; x++ {
				o := (y*W + x) * 2
				if (sf.Pix[o] != 0 || sf.Pix[o+1] != 0) && (x < a.x0 || x >= a.x0+a.w || y < a.y0 || y >= a.y0+a.h) {
					t.Errorf("iteration %d %s: pixel (%d,%d) outside %+v", it, proto, x, y, a)
					x, y = W, H
				}
			}
		}
	}
}

// TestVisualLongFrameFits: a CAN FD frame's 64 bytes fit their row before
// the frame's count on Visual's plots, the bytes left out counted.
// TRLC-LINKS: REQ-DSO-281
func TestVisualLongFrameFits(t *testing.T) {
	spans := []decode.Span{{Kind: "sof"}, {Kind: "id", Val: 0x123}}
	for i := range 64 {
		spans = append(spans, decode.Span{Kind: "data", Val: i})
	}
	spans = append(spans, decode.Span{Kind: "sof"})
	for _, menu := range []int{30, 116} {
		p := partPlot(menu, 0)
		a := visArea{x0: 0, y0: p.y0 + 16, w: p.w, h: p.h - 18, n: 1000, dt: 1e-6}
		sf := NewImage565(m800)
		visDrawBus(sf, a, decode.Result{OK: true, Proto: "canfd", Spans: spans})
		// the frame's row: nothing past the area, and a gap before the count
		y0, cx := a.y0, a.x0+a.w-visX-UIWidth("×1", fMono)
		last, countX := -1, -1
		for x := range W {
			for y := y0; y < y0+visRowH; y++ {
				o := (y*W + x) * 2
				if sf.Pix[o] != 0 || sf.Pix[o+1] != 0 {
					switch {
					case x >= a.w:
						t.Fatalf("menu %d: pixel (%d,%d) past the area's %d columns", menu, x, y, a.w)
					case x < cx:
						last = x
					case countX < 0:
						countX = x
					}
				}
			}
		}
		if countX < 0 || countX-last < 4 {
			t.Fatalf("menu %d: the bytes run into the count (bytes end %d, count at %d)", menu, last, countX)
		}
	}
}

// A DMX slot read wrong keeps its place, so the slots after it stand at theirs,
// and only packets of start code 0 carry levels.
// TRLC-LINKS: REQ-DSO-281, REQ-DSO-278
func TestDMXSlotReadWrongKeepsItsPlace(t *testing.T) {
	packet := func(at int, vals ...int) []decode.Span {
		out := []decode.Span{{Kind: "sof", Text: "BRK", I0: at, I1: at + 5}}
		for k, v := range vals {
			sp := decode.Span{Kind: "data", I0: at + 10 + 10*k, I1: at + 19 + 10*k, Val: v}
			if v < 0 {
				sp.Kind, sp.Val = "frame-error", 0x55
			}
			out = append(out, sp)
		}
		return out
	}
	// lit is which of the first slots have a level drawn
	lit := func(spans []decode.Span) (string, string) {
		sf := NewImage565(m800)
		a := visArea{x0: 0, y0: 30, w: 770, h: 380, n: 1000, dt: 1e-5}
		_, sub := visDrawBus(sf, a, decode.Result{OK: true, Proto: "dmx512", Spans: spans})
		x0, got := UIWidth("481", fAxis)+8, []byte("......")
		cw, ch := (a.w-x0)/32, a.h/16
		for i := range 6 {
			if at565(sf, x0+i*cw+cw/2, a.y0+ch-2) != at565(sf, x0+i*cw+cw/2, a.y0+ch/2-4) {
				got[i] = 'x'
			}
		}
		return string(got), sub
	}
	if got, sub := lit(packet(0, 0, 40, 0, -1, 40, 0)); got != "x..x.." || !strings.Contains(sub, "5 slots, 1 read wrong") {
		t.Errorf("slot 3 read wrong, 1 and 4 up: drawn %q, %q", got, sub)
	}
	rdm := packet(0, 0xCC, 40, 40, 40, 40, 40)
	if got, sub := lit(rdm); got != "......" || !strings.Contains(sub, "start code CC") {
		t.Errorf("an RDM packet: drawn %q, %q", got, sub)
	}
	if got, sub := lit(append(rdm, packet(200, 0, 0, 40)...)); got != ".x...." || !strings.Contains(sub, "start code 00") {
		t.Errorf("levels beside an RDM packet: drawn %q, %q", got, sub)
	}
}

// A reading is of one frame that checked: a frame cut or wrong after a whole one
// leaves the whole one's, and mixes nothing into it.
// TRLC-LINKS: REQ-DSO-281
func TestVisualReadingsAreOfOneWholeFrame(t *testing.T) {
	sp := func(kind, text string, val int) decode.Span { return decode.Span{Kind: kind, Text: text, Val: val} }
	button := []decode.Span{sp("sof", "LDR", 0), sp("data", "A04", 4), sp("data", "FB", 0xfb), sp("data", "C16", 0x16), sp("data", "E9", 0xe9)}
	card := []decode.Span{sp("sof", "", 0), sp("rw", "26b", 26), sp("data", "F42", 42), sp("data", "C4660", 4660)}
	minute := []decode.Span{sp("sof", "", 0), sp("data", "MIN59", 0x59), sp("data", "HR23", 0x23), sp("data", "DAY1", 1), sp("data", "MON2", 2), sp("data", "YR26", 0x26)}
	for _, k := range []struct {
		what  string
		read  func([]decode.Span) (string, string, bool)
		spans []decode.Span
		want  string // none: ""
	}{
		{"IR", visIRReading, button, "A 04  C 16"},
		{"IR, then a wrong inverse", visIRReading, append(button[:5:5], sp("sof", "LDR", 0), sp("data", "A05", 5), sp("data", "FA", 0xfa), sp("data", "C17", 0x17), sp("frame-error", "!00", 0)), "A 04  C 16"},
		{"IR, then a frame cut", visIRReading, append(button[:5:5], sp("sof", "LDR", 0), sp("data", "A05", 5), sp("frame-error", "!", 0)), "A 04  C 16"},
		{"IR, the repeat code", visIRReading, append(button[:5:5], sp("sof", "REP", 0)), "A 04  C 16"},
		{"IR, only a wrong one", visIRReading, append(button[:4:4], sp("frame-error", "!00", 0)), ""},
		{"Wiegand", visWiegandReading, card, "card 4660"},
		{"Wiegand, then a bad odd parity", visWiegandReading, append(card[:4:4], sp("sof", "", 0), sp("rw", "26b", 26), sp("data", "F7", 7), sp("parity-error", "!C9", 9)), "card 4660"},
		{"Wiegand, a bad even parity", visWiegandReading, []decode.Span{sp("sof", "", 0), sp("rw", "26b", 26), sp("parity-error", "!F7", 7), sp("data", "C9", 9)}, ""},
		{"Wiegand, 32 bits in bytes", visWiegandReading, []decode.Span{sp("sof", "", 0), sp("rw", "32b", 32), sp("data", "F0", 0xf0), sp("data", "C4", 0xc4)}, ""},
		{"DCF77", visDCFReading, minute, "23:59"},
		{"DCF77 into the next hour", visDCFReading, append(minute[:6:6], sp("sof", "", 0), sp("data", "MIN0", 0)), "23:59"},
		{"DCF77, the next hour in", visDCFReading, append(minute[:6:6], sp("sof", "", 0), sp("data", "MIN0", 0), sp("data", "HR0", 0)), "00:00"},
		{"DCF77, a bad hour", visDCFReading, append(minute[:6:6], sp("sof", "", 0), sp("data", "MIN0", 0), sp("parity-error", "!HR5", 5)), "23:59"},
	} {
		got, under, ok := k.read(k.spans)
		if ok != (k.want != "") || ok && got != k.want {
			t.Errorf("%s: %q / %q (%t), want %q", k.what, got, under, ok, k.want)
		}
	}
}
