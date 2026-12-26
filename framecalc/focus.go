// ENGMODEL-OWNER-UNIT: FU-DSO-FRAMECALC

package framecalc

import (
	"slices"
	"strings"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/sample"
)

// What one decode takes of a record, for the memory of the 32-bit scopes,
// which a longest record of a fast clock would overrun: 1 MB of a line's edges,
// and the packets of lines that only toggle, tens of thousands of empty ones.
const (
	maxDecodeEdges   = 1 << 16
	maxDecodePackets = 1 << 12
)

// Focus is what a decode has to hold of a record it cannot take whole: the
// samples I0 to I1 on the screen first, and the packets at Marks (0: none)
// wherever they are; the trigger's always is. The zero Focus asks for nothing.
type Focus struct {
	I0, I1 int
	Marks  [3]int
}

// serves reports whether the entry's decode answers at.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func (c *decodeEntry) serves(at Focus) bool { return Covers(c.res, c.key.valid, c.at, at) }

// Covers reports whether res, decoded of valid samples for the view was, has
// what the view at shows: it holds the window with half of its width to either
// side, so that a packet its edge cuts is whole, or was is as good as the same.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func Covers(res decode.Result, valid int, was, at Focus) bool {
	if len(res.Parts) == 0 || at == (Focus{}) {
		return true
	}
	for _, m := range at.Marks {
		if m > 0 && m < valid && !slices.ContainsFunc(res.Parts, func(p decode.Part) bool { return m >= p.From && m < p.Upto }) {
			return false
		}
	}
	w := at.I1 - at.I0
	if max(at.I0-was.I0, was.I0-at.I0, at.I1-was.I1, was.I1-at.I1) <= w/16 {
		return true
	}
	lo, hi := max(at.I0-w/2, 0), min(at.I1+w/2, valid)
	return slices.ContainsFunc(res.Parts, func(p decode.Part) bool { return lo >= p.From && hi <= p.Upto })
}

// decodeParts decodes as much of f as one decode takes: all, or the parts at
// asks for; of a roll view its longest captured stretch.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func decodeParts(f *sample.Frame, p DecodeParams, at Focus) decode.Result {
	valid := Valid(f)
	if from, to := Captured(f); to-from < valid { // a roll view with a gap: short, and its two sides are no one signal
		if to == from {
			return decode.Result{} // nothing captured yet
		}
		if to-from > maxDecodeEdges { // its newest part, and said so
			return decodeEach(f, p, []decode.Part{{From: to - maxDecodeEdges, Upto: to}}, to-1)
		}
		return decodeSamples(f, p, from, to)
	}
	marks := make([]int, 0, len(at.Marks)+1)
	if t := int(f.TriggerAt); f.TriggerAt >= 0 && t < valid {
		marks = append(marks, t)
	}
	if at == (Focus{}) {
		at.I0 = valid / 2
		if len(marks) > 0 {
			at.I0 = marks[0]
		}
		at.I1 = at.I0
	}
	for _, m := range at.Marks {
		if m > 0 && m < valid {
			marks = append(marks, m)
		}
	}
	var lines []*decode.Line
	if valid > maxDecodeEdges { // else it is short, and few are of too many packets
		lines = linesOf(f, p, valid)
	}
	var was []decode.Part
	for most := maxDecodeEdges; ; most /= 2 {
		if most < maxDecodeEdges && lines == nil {
			lines = linesOf(f, p, valid)
		}
		parts := partsOf(lines, valid, at, marks, most)
		if was != nil && slices.Equal(parts, was) && most > 0 {
			continue // no fewer than before
		}
		was = parts
		res := decodeEach(f, p, parts, (at.I0+at.I1)/2)
		if packetsIn(res) > maxDecodePackets && most > 0 {
			continue
		}
		if len(parts) == 1 && parts[0].From == 0 && parts[0].Upto == valid {
			res.Parts = nil
		}
		return res
	}
}

// linesOf are the lines p decodes.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func linesOf(f *sample.Frame, p DecodeParams, valid int) []*decode.Line {
	lines := []*decode.Line{decode.LineOf(Channel(f, p.ChA, valid))}
	if TwoLine(p.Proto) && p.ChB != p.ChA {
		lines = append(lines, decode.LineOf(Channel(f, p.ChB, valid)))
	}
	return lines
}

// partsOf are the stretches of the lines' n samples with most edges in all that at and
// the marks ask for, in the record's order: an eighth of the edges about each
// mark, the others from the window outward. Parts that touch are one.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func partsOf(lines []*decode.Line, n int, at Focus, marks []int, most int) []decode.Part {
	stretch := func(lo, hi, most int) decode.Part { // the lines end together
		from, upto := 0, n
		for _, l := range lines {
			from, upto = l.Around(from, upto, lo, hi, most)
		}
		return decode.Part{From: from, Upto: upto}
	}
	if all := stretch(at.I0, at.I1, most); all.From == 0 && all.Upto == n {
		return []decode.Part{all}
	}
	each := most / 8
	parts := []decode.Part{stretch(at.I0, at.I1, most-each*len(marks))}
	for _, m := range marks {
		parts = append(parts, stretch(m, m, each))
	}
	slices.SortFunc(parts, func(x, y decode.Part) int { return x.From - y.From })
	out := parts[:1]
	for _, p := range parts[1:] {
		if l := &out[len(out)-1]; p.From <= l.Upto {
			l.Upto = max(l.Upto, p.Upto)
		} else {
			out = append(out, p)
		}
	}
	return out
}

// decodeEach decodes the parts one by one into one result, whose rate and
// verdict are those of the part that holds sample at.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func decodeEach(f *sample.Frame, p DecodeParams, parts []decode.Part, at int) decode.Result {
	main := max(0, slices.IndexFunc(parts, func(q decode.Part) bool { return at >= q.From && at < q.Upto }))
	res := decodeSamples(f, p, parts[main].From, parts[main].Upto)
	if len(parts) == 1 {
		res.Parts = []decode.Part{{From: parts[0].From, Upto: parts[0].Upto, Spans: len(res.Spans)}}
		return res
	}
	if p.Proto == ProtoUART && p.Baud == 0 && res.OK {
		p.Baud = res.Baud // one bus, one rate
	}
	all := make([]decode.Result, len(parts))
	for i, q := range parts {
		if i == main {
			all[i] = res
			continue
		}
		all[i] = decodeSamples(f, p, q.From, q.Upto)
		if !res.OK && all[i].OK {
			res = all[i]
		}
	}
	res.Spans, res.Bytes, res.Parts = nil, nil, make([]decode.Part, 0, len(parts))
	var texts []string
	for i, q := range parts {
		if r := &all[i]; r.OK {
			res.Spans, res.Bytes = append(res.Spans, r.Spans...), append(res.Bytes, r.Bytes...)
			if r.Text != "" {
				texts = append(texts, r.Text)
			}
		}
		res.Parts = append(res.Parts, decode.Part{From: q.From, Upto: q.Upto, Spans: len(res.Spans)})
	}
	res.Text = strings.Join(texts, " ")
	return res
}

// packetsIn is about how many packets r's spans make: the marks that open one,
// or in a stream of bytes the pauses.
// TRLC-LINKS: REQ-DSO-214
func packetsIn(r decode.Result) int {
	opened, pauses, end := 0, 0, 0
	for i := range r.Spans {
		switch s := &r.Spans[i]; s.Kind {
		case "start", "sof", "sync":
			opened++
		case "data", "frame-error", "parity-error":
			if 2*(s.I0-end) > 3*(s.I1-s.I0) {
				pauses++
			}
			end = max(end, s.I1)
		}
	}
	return max(opened, pauses)
}
