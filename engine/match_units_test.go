// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"testing"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/decode/synth"
)

// unitsMatch arms bytes and don't-cares (-1), as the scope's editor holds
// them, on a synthetic bus's own decode.
// TRLC-LINKS: REQ-DSO-013
func unitsMatch(t *testing.T, spec synth.Spec, p SerialParams, toks ...int) bool {
	t.Helper()
	b, err := synth.Make(spec, 0)
	if err != nil {
		t.Fatal(err)
	}
	if b, err = synth.Make(spec, b.NaturalSR); err != nil {
		t.Fatal(err)
	}
	var c [2][]uint8
	for i, l := range b.Lines {
		c[i%2] = l.Codes()
	}
	d, _ := LookupSerialDecoder(p.Proto)
	p.ChB, p.MSB, p.IEEE = 1, true, true
	r := d.Decode(c[0], c[1], 1/b.NaturalSR, p)
	if !r.OK {
		t.Fatalf("%s: %s", spec, r.Error)
	}
	plain := true
	for _, v := range toks {
		plain = plain && v >= 0
	}
	for _, v := range toks {
		switch {
		case plain:
			p.Bytes = append(p.Bytes, v)
		case v < 0:
			p.Pattern = append(p.Pattern, PatternElem{Kind: PatternData})
		default:
			p.Pattern = append(p.Pattern, PatternElem{Kind: PatternData, Value: v, Mask: 0xff})
		}
	}
	ok, _ := SerialMatchSpans(r.Spans, JoinUnits(p), AnchorSpan{})
	return ok
}

// TestMatchBytesOfWideUnits: a match typed or picked as the bytes the BUS
// table shows meets the decoder's units on every protocol whose unit is wider
// than a byte, with a don't-care in any byte, and nothing else does.
// TRLC-LINKS: REQ-DSO-013
func TestMatchBytesOfWideUnits(t *testing.T) {
	word := func(k string, v int) decode.Span { return decode.Span{Kind: k, Val: v} }
	for _, c := range []struct {
		name  string
		proto int
		spans []decode.Span
		yes   [][]int
		no    [][]int
	}{
		{
			"SWD", SerSWD,
			[]decode.Span{word("sof", 0), word("data", 0xA5), word("data", 1), word("data", 0x2BA01477)},
			[][]int{{0xA5}, {0xA5, 1}, {0x2B, 0xA0, 0x14, 0x77}, {1, 0x2B, 0xA0, 0x14, 0x77}, {0xA5, 1, 0x2B, 0xA0, 0x14, 0x77}, {0xAB, 0xA0, 0x14, 0x77}, {0x2B, -1, 0x14, 0x77}, {0xA5, -1, 0x2B, 0xA0, -1, -1}},
			[][]int{{0x2B, 0xA0, 0x14, 0x78}, {0x2B, 0xA1, -1, 0x77}, {1, 0xA5}},
		},
		{
			"cJTAG", SerCJTAG,
			[]decode.Span{word("sof", 0), word("data", 0x12345678)},
			[][]int{{0x12, 0x34, 0x56, 0x78}, {0x12, -1, -1, 0x78}},
			[][]int{{0x12, 0x34, 0x56, 0x79}, {0x13, -1, -1, 0x78}},
		},
		{
			"S/PDIF", SerSPDIF,
			[]decode.Span{word("sof", 0), word("data", 0x123456), word("rw", 0), word("data", 0x789ABC)},
			[][]int{{0x12, 0x34, 0x56}, {0x78, 0x9A, -1}, {0x12, 0x34, 0x56, 0x78, 0x9A, 0xBC}},
			[][]int{{0x12, 0x34, 0x57}, {0x78, 0x9B, -1}},
		},
		{
			"MDIO", SerMDIO,
			[]decode.Span{word("sof", 0), word("data", 0x6082), word("data", 0x796D)},
			[][]int{{0x79, 0x6D}, {0x79, -1}, {-1, 0x6D}, {0x60, 0x82, 0x79, -1}},
			[][]int{{0x78, -1}, {-1, 0x6E}},
		},
		{
			"Wiegand", SerWiegand,
			[]decode.Span{word("sof", 0), word("data", 0x0012), word("data", 0x3456)},
			[][]int{{0, 0x12, -1, 0x56}, {0x34, -1}},
			[][]int{{0x35, -1}},
		},
		{
			"IR multi", SerIRMP,
			[]decode.Span{word("sof", 0), word("data", 0x0707), word("data", 0x02FD)},
			[][]int{{7, 7, 2, 0xFD}, {2, -1}},
			[][]int{{3, -1}},
		},
		{
			"ARINC 429", SerARINC,
			[]decode.Span{word("sof", 0), word("data", 0x0ABCD)},
			[][]int{{0xAB, 0xCD}, {0, 0xAB, 0xCD}, {0xAB, -1}, {0, 0xAB, -1}},
			[][]int{{0xAC, -1}},
		},
		{
			"MIL-1553", SerMIL1553,
			[]decode.Span{
				{Kind: "start", Text: "csync"},
				word("data", 0x0821),
				{Kind: "start", Text: "dsync"},
				word("data", 0x1234),
				{Kind: "start", Text: "dsync"},
				word("data", 0x5678),
				{Kind: "start", Text: "csync"},
				word("data", 0x0800),
			},
			[][]int{{8, 0x21}, {8, 0x21, 0x12, 0x34}, {0x12, 0x34, 0x56, 0x78}, {8, 0x21, 0x12, 0x34, 0x56, 0x78}, {8, 0x21, -1, -1, 0x56, -1}},
			[][]int{{8, 0x21, 0x56, 0x78}, {0x56, 0x78, 8, 0}}, // not beside each other; another message
		},
	} {
		for i, sp := range c.spans { // one after the other, a unit wide each
			c.spans[i].I0, c.spans[i].I1 = i*100, i*100+90
			_ = sp
		}
		try := func(toks []int) bool {
			p := SerialParams{Proto: c.proto}
			for _, v := range toks {
				e := PatternElem{Kind: PatternData, Value: max(v, 0), Mask: 0xff}
				if v < 0 {
					e.Mask = 0
				}
				p.Pattern = append(p.Pattern, e)
			}
			whole := WholeUnits(p)
			ok, _ := SerialMatchSpans(c.spans, JoinUnits(p), AnchorSpan{})
			for _, v := range toks {
				if v < 0 {
					return ok && whole
				}
			}
			q := SerialParams{Proto: c.proto, Bytes: toks}
			same, _ := SerialMatchSpans(c.spans, JoinUnits(q), AnchorSpan{})
			if same != ok || WholeUnits(q) != whole {
				t.Errorf("%s % X: %v as bytes, %v as a pattern", c.name, toks, same, ok)
			}
			return ok && whole
		}
		for _, toks := range c.yes {
			if !try(toks) {
				t.Errorf("%s: % X does not match", c.name, toks)
			}
		}
		for _, toks := range c.no {
			if try(toks) {
				t.Errorf("%s: % X matches", c.name, toks)
			}
		}
	}
	for _, p := range []SerialParams{{Proto: SerMDIO, Bytes: []int{0x6D}}, {Proto: SerSWD, Bytes: []int{0xA5, 1, 0x2B}}, {Proto: SerCJTAG, Bytes: []int{1, 2, 3}}} {
		if WholeUnits(p) {
			t.Errorf("protocol %d: % X are whole units", p.Proto, p.Bytes)
		}
	}
	if !WholeUnits(SerialParams{Proto: SerUART, Bytes: []int{1, 2, 3}}) {
		t.Error("a UART's bytes are units")
	}
}

// TestMatchBytesOnTheWire is the same from waveforms: a match of the bytes
// the BUS table shows fires on the bus that sent them.
// TRLC-LINKS: REQ-DSO-013
func TestMatchBytesOnTheWire(t *testing.T) {
	mil := synth.Spec{Proto: "mil1553", Payload: []int{0x0828, 0x1234, 0x5678}}
	if !unitsMatch(t, mil, SerialParams{Proto: SerMIL1553, Baud: 1000000}, 0x12, 0x34, 0x56, -1) {
		t.Error("MIL-1553: two data words of a message do not match")
	}
	if unitsMatch(t, mil, SerialParams{Proto: SerMIL1553, Baud: 1000000}, 0x12, 0x34, 0x57, -1) {
		t.Error("MIL-1553: words that were not sent match")
	}
}

// A stream or a trigger told the variant the decoder found in the frames reads
// them as the decoder does on its own: the two number the variants alike.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-240
func TestVariantFoundReadsTheSame(t *testing.T) {
	for proto, spec := range map[int]synth.Spec{
		SerRCEncode: {Proto: "rcencode"}, SerOOK: {Proto: "ook"}, SerPJDL: {Proto: "pjdl"},
		SerIRMP: {Proto: "irmp", Set: map[string]string{"code": "kaseikyo"}}, SerIRSIRC: {Proto: "irsirc"},
	} {
		b, err := synth.Make(spec, 0)
		if err != nil {
			t.Fatal(err)
		}
		d, ok := LookupSerialDecoder(proto)
		if !ok {
			t.Fatalf("no decoder %d", proto)
		}
		w := b.Lines[0].Wave(1.1 * b.Period)
		codes := make([]uint8, int(3*1.1*b.Period*b.NaturalSR))
		for i := range codes {
			codes[i] = uint8(56 + 144*w.At(float64(i)/b.NaturalSR))
		}
		p := SerialParams{Proto: proto}
		free := d.Decode(codes, nil, 1/b.NaturalSR, p)
		if !free.OK || free.FrameBits == 0 {
			t.Errorf("%s: %d as the variant found (%s)", spec.Proto, free.FrameBits, free.Error)
			continue
		}
		p.Bits = free.FrameBits
		if told := d.Decode(codes, nil, 1/b.NaturalSR, p); told.Text != free.Text || told.FrameBits != free.FrameBits {
			t.Errorf("%s: told %d it reads %q, on its own %q", spec.Proto, p.Bits, told.Text, free.Text)
		}
	}
}
