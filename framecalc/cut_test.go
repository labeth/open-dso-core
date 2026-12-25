// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package framecalc_test

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/analysis"
	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/decode/synth"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
)

// cutLines are a bus's lines, the bus copies times with idle after each.
// TRLC-LINKS: REQ-DSO-018
func cutLines(b synth.Bus, copies int) [2][]uint8 {
	period := b.Period * 1.35
	if b.Continuous {
		period = b.Period
	}
	n := int(period * b.SR)
	var out [2][]uint8
	for l, line := range b.Lines {
		one := line.Codes()
		for range copies {
			for i := range n {
				out[l] = append(out[l], one[min(i, len(one)-1)])
			}
		}
	}
	return out
}

// cutDecode decodes samples [a, b) of the lines and groups them.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func cutDecode(lines [2][]uint8, a, b int, sr float64, p framecalc.DecodeParams) (decode.Result, []analysis.Packet) {
	f := &sample.Frame{Content: sample.RawFullRate, SampleS: 1 / sr, WinPoints: b - a}
	for ch, l := range lines {
		if l != nil {
			f.Traces = append(f.Traces, sample.Trace{Ch: ch, Codes8: l[a:b], Valid: b - a})
		}
	}
	r := framecalc.Decode(f, p)
	return r, analysis.Packets(r, b-a)
}

// sameClaim reports a cut record's text that says what the whole's does: a
// FlexRay header whose frame CRC the cut loses does not name its channel.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func sameClaim(cut, full string) bool {
	head, _, _ := strings.Cut(full, " CH ")
	return cut == full || cut == head
}

// wrongClaims are the units a decode of a cut record gives as good that the
// whole record does not hold at that place (at is where the cut one starts).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func wrongClaims(cut, full decode.Result, cutPs []analysis.Packet, at int) (wrong []string, listed bool) {
	tol := int(math.Max(3, math.Max(cut.SPB, full.SPB)))
	near := func(s decode.Span) bool {
		for _, q := range full.Spans {
			if q.Kind == s.Kind && sameClaim(s.Text, q.Text) && q.I1-tol <= s.I1+at && s.I1+at <= q.I1+tol {
				return true
			}
		}
		return false
	}
	for _, s := range cut.Spans {
		if s.Kind == "gap" || s.Text == "" || s.Kind == "sof" || strings.HasPrefix(s.Text, "!") || strings.HasPrefix(s.Text, "(") || strings.Contains(s.Kind, "error") {
			continue
		}
		if near(s) {
			continue
		}
		wrong = append(wrong, fmt.Sprintf("%s:%s@%d", s.Kind, s.Text, s.I0+at))
		for _, p := range cutPs {
			if p.Complete && !p.Bad() && s.I0 >= p.I0 && s.I1 <= p.I1 {
				listed = true
			}
		}
	}
	return wrong, listed
}

// cutKnown is how many of a protocol's cuts may still show a unit the whole
// record does not hold there: those that are no wrong reading - a count since
// the record's start (quad, stepper), a marker that spans to the record's
// end or stands where the cut preamble begins (ws281x, manchester), a frame's
// bits or first byte without the names a whole frame gives them (t55xx, pjdl), a
// frame the longer record passes over (em4100) - and the few that are.
var cutKnown = map[string]int{
	"quad": 97, "stepper": 97, "ws281x": 60, "manchester": 20, "t55xx": 5, "pjdl": 13, "em4100": 26,
	"miller": 2, // a pause read as a message of its own
	"uart":   5, // back to back characters with no idle and no framing error to align by
}

// A packet cut by the record's start or end is not shown with bytes the bus
// did not send, in any protocol: each is cut at 97 places from either edge
// and compared with the whole record's decode.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestCutRecordClaimsNoOtherBytes(t *testing.T) {
	const steps = 97
	for _, pr := range synth.Protocols() {
		n := framecalc.ProtoOf(pr.Proto)
		if n == framecalc.ProtoOff {
			continue
		}
		b, err := synth.Make(synth.Spec{Proto: pr.Proto}, 0)
		if err != nil {
			t.Fatal(err)
		}
		sr := b.NaturalSR
		if b, err = synth.Make(synth.Spec{Proto: pr.Proto}, sr); err != nil {
			t.Fatal(err)
		}
		lines := cutLines(b, 3)
		one := len(lines[0]) / 3
		p := framecalc.DecodeParams{Proto: n, ChB: 1, Format: "hex"}
		full, _ := cutDecode(lines, 0, len(lines[0]), sr, p)
		p.Baud = full.Baud
		full, ps := cutDecode(lines, 0, len(lines[0]), sr, p)
		if !full.OK || len(ps) < 2 {
			t.Errorf("%s: whole: ok %v, %d packets (%s)", pr.Proto, full.OK, len(ps), full.Error)
			continue
		}
		for _, end := range []bool{false, true} {
			bad, ex := 0, ""
			for k := range steps {
				at, to := one*k/steps, len(lines[0])
				if end {
					at, to = 0, one+one*k/steps
				}
				r, cps := cutDecode(lines, at, to, sr, p)
				if w, _ := wrongClaims(r, full, cps, at); len(w) > 0 {
					bad++
					if len(ex) < 200 {
						ex += fmt.Sprintf(" [%d: %.90s]", at, strings.Join(w, " "))
					}
				}
			}
			if bad > cutKnown[pr.Proto] {
				t.Errorf("%s: cut at its end %v: other bytes in %d of %d cuts:%s", pr.Proto, end, bad, steps, ex)
			}
		}
	}
}
