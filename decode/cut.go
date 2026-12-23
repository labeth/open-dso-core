// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"slices"
	"strings"
)

// cutRule is how a protocol whose frames open with no mark of their own (or
// none a decoder dropped into their middle can tell from data) is read at a
// record's edges, in units: the middle data span, or with bits set the bit.
type cutRule struct {
	head   float64 // the least idle before a frame that says it starts there
	tail   float64 // the least idle after the last unit that says it ended, 0: a unit read is whole
	whole, // the last frame's units stand or fall together (its value spans them)
	bits, // head and tail count bits (Result.SPB)
	mark bool // the frame's own mark is certain: only what comes before the first is not
}

// cutRules are the protocols CutEdges judges. The others' frames open with a
// break, a sync or a leader nothing in a frame looks like, or are aligned by
// their own decoder (UART, SPI).
var cutRules = map[string]cutRule{
	protoMIDI:    {head: 1},
	protoModbus:  {head: 1.5},
	protoMiller:  {head: .65, tail: .5},
	protoMorse:   {head: 4.5, tail: 4.5, bits: true}, // a dash and its pause are four
	protoOneWire: {mark: true, tail: .3},
	protoSDQ:     {mark: true},
	protoPJDL:    {head: 1, tail: .5},
	protoPDI:     {head: 1},
	protoSDCard:  {head: 1.5},
	protoSWIM:    {head: 1.5},
	protoT55xx:   {head: .5, tail: .3},
	protoWiegand: {head: 3, tail: 3, bits: true, whole: true},
	protoUSBLS:   {head: 1},
	protoLIN:     {tail: 1}, // its last byte is named the checksum
	protoDMX512:  {tail: .15},
}

// CutEdges takes from a record's decode what its edges make uncertain, the n
// samples decoded: a frame counts when the line idled before it in the
// record or when it follows one that counts, and its last unit when the line
// idles after it. What does not count becomes a "gap": the packet is marked
// cut and claims no bytes, where the rest of a frame read from its middle
// showed other bytes as good ones. A stream's windows are not read through it: they
// open in the idle line and drop their own cut frames (StreamDecoder).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func CutEdges(r Result, n int) Result {
	c, ok := cutRules[r.Proto]
	if !ok || !r.OK || len(r.Spans) == 0 {
		return r
	}
	unit := r.SPB
	if !c.bits {
		unit = middleUnit(r.Spans)
	}
	if !(unit > 0) {
		return r
	}
	drop := make([]bool, len(r.Spans))
	head, sure, end, last := c.head*unit, false, 0, 0
	for i := range r.Spans {
		s := &r.Spans[i]
		if i == 0 || s.Kind == kindSOF || s.Kind == "start" || s.Kind == kindRW && r.Proto == protoSWIM {
			last = i
			if c.mark {
				sure = sure || s.Kind == kindSOF
			} else {
				sure = sure || float64(s.I0-end) >= head
			}
		}
		drop[i], end = !sure, max(end, s.I1)
	}
	if c.tail > 0 && float64(n-1-end) < c.tail*unit {
		from := len(r.Spans) - 1
		if c.whole {
			from = last
		}
		for i := from; i < len(drop); i++ {
			drop[i] = true
		}
	}
	if !slices.Contains(drop, true) {
		return r
	}
	return withoutSpans(r, drop)
}

// middleUnit is the middle width of the data spans, 0 without one.
// TRLC-LINKS: REQ-DSO-018
func middleUnit(spans []Span) float64 {
	var w []int
	for i := range spans {
		if s := &spans[i]; s.Kind == kindData {
			w = append(w, s.I1-s.I0)
		}
	}
	if len(w) == 0 {
		return 0
	}
	slices.Sort(w)
	return float64(w[len(w)/2])
}

// withoutSpans is r with each run of dropped spans made one "gap", its text
// and bytes those of the spans left. r's own spans stay as they are.
// TRLC-LINKS: REQ-DSO-018
func withoutSpans(r Result, drop []bool) Result {
	spans := make([]Span, 0, len(r.Spans))
	var toks []string
	var bytes []int
	for i := range r.Spans {
		s := r.Spans[i]
		if drop[i] {
			if i > 0 && drop[i-1] {
				g := &spans[len(spans)-1]
				g.I0, g.I1 = min(g.I0, s.I0), max(g.I1, s.I1)
			} else {
				spans = append(spans, Span{s.I0, s.I1, "", "gap", 0})
			}
			continue
		}
		spans = append(spans, s)
		if s.Text != "" {
			toks = append(toks, s.Text)
		}
		if s.Kind == kindData {
			bytes = append(bytes, s.Val)
		}
	}
	r.Spans, r.Text, r.Bytes = spans, strings.Join(toks, " "), bytes
	return r
}
