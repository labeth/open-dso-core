// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"slices"
	"testing"

	"github.com/labeth/open-dso-core/decode"
)

// The software form follows the hardware contract on decoded spans.
// TRLC-LINKS: REQ-DSO-013
func TestMatchSequence(t *testing.T) {
	data := func(i, v int) decode.Span { return decode.Span{I0: i, I1: i, Kind: "data", Val: v} }
	sof := func(i int) decode.Span { return decode.Span{I0: i, I1: i, Kind: "sof"} }
	crcErr := func(i int) decode.Span { return decode.Span{I0: i, I1: i, Kind: "frame-error"} }
	// Two CAN packets carry AA 0F; the first ends in a CRC error.
	spans := []decode.Span{sof(0), data(1, 0x55), data(2, 0xaa), data(3, 0x0f), crcErr(4), sof(10), data(11, 0xaa), data(12, 0x0f), data(13, 0xf0)}
	if ok, at := MatchSequence(spans, SerialParams{Proto: SerCAN, Bytes: []int{0xaa, 0x0f}}); !ok || at != 11 {
		t.Fatalf("qualified data: %v %d", ok, at)
	}
	if ok, at := MatchSequence(spans, SerialParams{Proto: SerCAN, Pattern: []PatternElem{{Kind: 4, Value: 0, Mask: 0}}}); !ok || at != 4 {
		t.Fatalf("error: %v %d", ok, at)
	}
	if ok, at := MatchSequence(spans, SerialParams{Proto: SerCAN, Pattern: []PatternElem{{Kind: 2, Value: 0xa0, Mask: 0xf0}, {Kind: 2, Value: 0, Mask: 0}, {Kind: 2, Value: 0xf0, Mask: 0xff}}}); !ok || at != 11 {
		t.Fatalf("wildcards: %v %d", ok, at)
	}
	// A packet boundary breaks contiguity.
	if ok, _ := MatchSequence(spans, SerialParams{Proto: SerCAN, Pattern: []PatternElem{{Kind: 4, Value: 0, Mask: 0}, {Kind: 2, Value: 0xaa, Mask: 0xff}}}); ok {
		t.Fatal("matched across a packet boundary")
	}
	// UART is not framed: the data before an error still counts, and a long sequence matches.
	var uart []decode.Span
	for i, c := range "Hello, long sequence" {
		uart = append(uart, data(i, int(c)))
	}
	var want []int
	for _, c := range "Hello, long sequence" {
		want = append(want, int(c))
	}
	if ok, at := MatchSequence(uart, SerialParams{Proto: SerUART, Bytes: want}); !ok || at != 0 {
		t.Fatalf("UART long: %v %d", ok, at)
	}
	// I2C counts data only in transactions to the requested address.
	addr := func(i, a int) decode.Span { return decode.Span{I0: i, I1: i, Kind: "addr", Val: a} }
	rw := func(i int, t string) decode.Span { return decode.Span{I0: i, I1: i, Kind: "rw", Text: t} }
	start := decode.Span{Kind: "start"}
	i2c := []decode.Span{start, addr(1, 0x50), rw(2, "W"), data(3, 1), data(4, 2), {Kind: "stop"}, start, addr(10, 0x24), rw(11, "W"), data(12, 1), data(13, 2)}
	if ok, at := MatchSequence(i2c, SerialParams{Proto: SerI2C, Addr: 0x24, RW: 0, Pattern: []PatternElem{{Kind: 2, Value: 1, Mask: 0xff}, {Kind: 2, Value: 2, Mask: 0xff}}}); !ok || at != 12 {
		t.Fatalf("I2C address filter: %v %d", ok, at)
	}
	if ok, _ := MatchSequence(i2c, SerialParams{Proto: SerI2C, Addr: 0x24, RW: 1, Pattern: []PatternElem{{Kind: 2, Value: 1, Mask: 0xff}}}); ok {
		t.Fatal("I2C direction ignored")
	}
	// A START and the first byte after its address, in a transaction asked for.
	open1, one := PatternElem{Kind: PatternStart}, PatternElem{Kind: PatternData, Value: 1, Mask: 0xff}
	i2c[6].I0 = 9
	for _, c := range []struct {
		addr, rw int
		pat      []PatternElem
		ok       bool
		at       int
	}{
		{0x24, 0, []PatternElem{open1, one}, true, 9},
		{-1, 2, []PatternElem{open1, one}, true, 0},
		{0x24, 0, []PatternElem{open1}, true, 9},
		{0x24, 1, []PatternElem{open1}, false, -1},
		{0x24, 0, []PatternElem{open1, {Kind: PatternData, Value: 2, Mask: 0xff}}, false, -1},
		{-1, 2, []PatternElem{{Kind: PatternData, Value: 2, Mask: 0xff}, open1, one}, false, -1}, // a STOP between them
	} {
		if ok, at := MatchSequence(i2c, SerialParams{Proto: SerI2C, Addr: c.addr, RW: c.rw, Pattern: c.pat}); ok != c.ok || at != c.at {
			t.Errorf("I2C %+v at address %d, direction %d: %v at %d, want %v at %d", c.pat, c.addr, c.rw, ok, at, c.ok, c.at)
		}
	}
}

// What each bus's receivers never send is refused in words, and nothing else:
// the general image's UART receiver and the one on the samples report bytes and
// errors, I2C's a START and bytes, MIL-1553's words and errors, the symbol
// trigger a frame's start and bits.
// TRLC-LINKS: REQ-DSO-013
func TestSerialRefusal(t *testing.T) {
	sof, bad, unit := PatternElem{Kind: PatternStart}, PatternElem{Kind: PatternError}, PatternElem{Kind: PatternData, Value: 1, Mask: 0xff}
	cmd := PatternElem{Kind: PatternData, Value: MILCommand, Mask: MILCommand}
	for _, d := range SerialDecoderList() {
		noSOF := d.ID == SerUART || d.ID == SerMIDI || d.ID == SerMIL1553
		noERR := d.ID == SerI2C || d.ID >= SerLIN && d.ID != SerMIDI
		for _, c := range []struct {
			pat     []PatternElem
			refused bool
		}{
			{[]PatternElem{unit}, false},
			{[]PatternElem{sof, unit}, noSOF},
			{[]PatternElem{unit, sof}, noSOF || d.ID >= SerLIN},
			{[]PatternElem{bad}, noERR},
			{[]PatternElem{cmd}, d.ID != SerMIL1553},
		} {
			if why := SerialRefusal(SerialParams{Proto: d.ID, Pattern: c.pat}); (why != "") != c.refused {
				t.Errorf("%s %+v: %q, refused must be %v", d.Name, c.pat, why, c.refused)
			}
		}
	}
	if why := SerialRefusal(SerialParams{Pattern: []PatternElem{bad}}); why != "" {
		t.Errorf("no bus: %q", why)
	}
}

// The frame a frame-start trigger fires in opens at its SOF, SYNC or START,
// past its own fields; a unit with nothing marked before it opens itself.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-223
func TestFrameOpening(t *testing.T) {
	can := []decode.Span{
		{I0: 0, I1: 9, Kind: "data"},
		{I0: 50, I1: 51, Kind: "sof"},
		{I0: 52, I1: 80, Kind: "id"},
		{I0: 81, I1: 90, Kind: "ctl"},
		{I0: 91, I1: 110, Kind: "data"},
	}
	if at := frameOpening(can, 111); at != 50 {
		t.Fatalf("CAN frame opens at %d, want its SOF at 50", at)
	}
	if at := frameOpening(can, 10); at != 0 {
		t.Fatalf("a unit with no opening before it: %d", at)
	}
	if at := frameOpening(can, 300); at != -1 {
		t.Fatalf("no unit ends near 300: %d", at)
	}
	// The Manchester image fires as the frame's fourth word ends (the bench:
	// 24 us past the SYNC at 1 Mb/s): the frame still opens at its SYNC. A
	// frame before it, an idle gap away, is not this one's.
	man := []decode.Span{
		{I0: 0, I1: 8, Kind: "data"},
		{I0: 20, I1: 24, Kind: "start", Text: "SYNC"},
		{I0: 20, I1: 28, Kind: "data"},
		{I0: 28, I1: 36, Kind: "data"},
		{I0: 36, I1: 44, Kind: "data"},
		{I0: 44, I1: 52, Kind: "data"},
	}
	if at := frameOpening(man, 52); at != 20 {
		t.Fatalf("Manchester frame fired on its fourth word opens at %d, want its SYNC at 20", at)
	}
	usb := []decode.Span{
		{I0: 0, I1: 5, Kind: "start", Text: "SYNC"},
		{I0: 5, I1: 10, Kind: "addr", Text: "DATA0"},
		{I0: 10, I1: 15, Kind: "data"},
		{I0: 15, I1: 20, Kind: "data"},
		{I0: 20, I1: 25, Kind: "data"},
	}
	if at := frameOpening(usb, 25); at != 0 {
		t.Fatalf("USB packet fired on its third byte opens at %d, want its SYNC at 0", at)
	}
	gapped := []decode.Span{{I0: 0, I1: 4, Kind: "sync"}, {I0: 4, I1: 12, Kind: "data"}, {I0: 40, I1: 48, Kind: "data"}}
	if at := frameOpening(gapped, 48); at != 40 {
		t.Fatalf("a unit an idle gap after the last frame opens at %d, want itself at 40", at)
	}
}

// A word bus's matched word begins before its data field: an ARINC 429 word
// at its label, a MIL-1553 word at its sync. Other fields stay where they are.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-223
func TestWordOpening(t *testing.T) {
	arinc := []decode.Span{{I0: 0, I1: 80, Kind: "addr"}, {I0: 100, I1: 290, Kind: "data"}, {I0: 290, I1: 310, Kind: "gap"}}
	if at := wordOpening(arinc, 100); at != 0 {
		t.Fatalf("ARINC 429 word opens at %d, want its label at 0", at)
	}
	mil := []decode.Span{{I0: 40, I1: 42, Kind: "start", Text: "csync"}, {I0: 43, I1: 59, Kind: "data"}}
	if at := wordOpening(mil, 43); at != 40 {
		t.Fatalf("MIL-1553 word opens at %d, want its sync at 40", at)
	}
	far := []decode.Span{{I0: 0, I1: 10, Kind: "addr"}, {I0: 200, I1: 290, Kind: "data"}}
	if at := wordOpening(far, 200); at != 200 {
		t.Fatalf("a label far before the field taken: %d", at)
	}
}

// A pattern that stands twice in one I2C transaction is found at the place the
// hardware fired on, the one nearest the target, whichever that is; one that
// follows in a transaction not asked for is passed over.
// TRLC-LINKS: REQ-DSO-013
func TestAPatternTwiceInOneI2CTransaction(t *testing.T) {
	data := func(at int, vals ...int) (out []decode.Span) {
		for i, v := range vals {
			out = append(out, decode.Span{Kind: SpanData, I0: at + 10*i, I1: at + 10*i + 9, Val: v})
		}
		return out
	}
	open := func(at, addr int) []decode.Span {
		return []decode.Span{{Kind: spanStart, I0: at, I1: at + 1}, {Kind: "addr", I0: at + 2, I1: at + 9, Val: addr}, {Kind: "rw", I0: at + 9, I1: at + 10, Text: "W"}}
	}
	sp := slices.Concat(open(0, 0x24), data(10, 1, 2, 7, 1, 2, 7, 1, 2), open(100, 0x30), data(110, 1, 2), open(200, 0x24), data(210, 1, 2))
	wild := []PatternElem{{Kind: PatternData, Value: 1, Mask: 0xff}, {Kind: PatternData}, {Kind: PatternData, Value: 7, Mask: 0}}
	for _, tc := range []struct{ target, want int }{{0, 10}, {38, 40}, {60, 70}, {112, 70}, {205, 210}} {
		p := SerialParams{Proto: SerI2C, Addr: 0x24, RW: 2, Pattern: wild[:2]}
		if ok, at := SerialMatchSpans(sp, p, AnchorSpan{Target: tc.target, Hi: 1000}); !ok || at != tc.want {
			t.Errorf("target %d: found %v at %d, want %d", tc.target, ok, at, tc.want)
		}
	}
}

// A nine-bit UART's match compares all nine bits: 1FF is not FF, 55 is not 155,
// and the native matcher, which has eight, is not given it.
// TRLC-LINKS: REQ-DSO-013
func TestNineBitUARTMatch(t *testing.T) {
	word := func(vals ...int) (sp []decode.Span) {
		for i, v := range vals {
			sp = append(sp, decode.Span{Kind: SpanData, Val: v, I0: 100 * i, I1: 100*i + 99})
		}
		return sp
	}
	nine := SerialParams{Proto: SerUART, Bits: 9}
	if got := UnitMask(nine); got != 0x1ff {
		t.Fatalf("a unit's mask is %X", got)
	}
	if UnitMask(SerialParams{Proto: SerUART}) != 0xff || UnitMask(SerialParams{Proto: SerUART, Bits: 7}) != 0x7f {
		t.Fatal("eight and seven bits")
	}
	for _, c := range []struct{ want, at int }{{0x1ff, 100}, {0xff, 0}, {0x55, 300}, {0x155, 200}} {
		p := nine
		p.Bytes = []int{c.want}
		if !SequenceNeeded(p) {
			t.Errorf("%X goes to the matcher of eight bits", c.want)
		}
		if e := PatternOf(p)[0]; e.Mask != 0x1ff {
			t.Errorf("%X with the mask %X", c.want, e.Mask)
		}
		if ok, at := SerialMatchSpans(word(0xff, 0x1ff, 0x155, 0x55), p, AnchorSpan{}); !ok || at != c.at {
			t.Errorf("%X matches at %d (%v), want %d", c.want, at, ok, c.at)
		}
	}
	if SequenceNeeded(nine) || SequenceNeeded(SerialParams{Proto: SerUART, Bytes: []int{0x55}}) {
		t.Error("any word, and eight bits, need no sequence")
	}
}
