// ENGMODEL-OWNER-UNIT: FU-DSO-STREAMVIEW

package streamview

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/decodedlines"
)

// A loss before the stream's first frame, and one whose place is not known, are
// listed beside the frames and not two years later.
// TRLC-LINKS: REQ-DSO-018
func TestALossBeforeTheFirstFrameHasATime(t *testing.T) {
	loss, data := decodedlines.EventLoss, decodedlines.EventData
	for name, x := range map[string]struct {
		ev    []decodedlines.Event
		times []string
	}{
		"placed":     {[]decodedlines.Event{{Kind: loss, Sample: 1000, Count: 3}, {Kind: data, Sample: 5000, Value: 'a'}}, []string{"+0.0000", "+0.0080"}},
		"no place":   {[]decodedlines.Event{{Kind: loss, Count: 3}, {Kind: data, Sample: 5_000_000, Value: 'a'}}, []string{"+0.0000", "+0.0000"}},
		"among them": {[]decodedlines.Event{{Kind: data, Sample: 5000, Value: 'a'}, {Kind: loss, Count: 3}}, []string{"+0.0000", "+0.0000"}},
	} {
		tr := decodedlines.New(1, 100)
		tr.Add(x.ev)
		tr.Flush()
		page := New(nil, nil) // and as the worker's lines reach the program
		b := decodedlines.Batch{Counters: tr.Counters}
		for i := range tr.Count() {
			b.Indices, b.Lines = append(b.Indices, i), append(b.Lines, *tr.At(i))
		}
		page.appendLocked(b)
		for _, tr := range []*decodedlines.Transcript{tr, page.t} {
			for i, want := range x.times {
				if got := strings.Fields(tr.Format(i))[0]; got != want {
					t.Errorf("%s: line %d is at %s ms, want %s", name, i, got, want)
				}
			}
		}
	}
}

// A loss the worker lists before the frames, sent on its own, does not make the
// frames that follow stand hours later.
// TRLC-LINKS: REQ-DSO-018
func TestALossWithoutAPlaceIsNotTheStreamsStart(t *testing.T) {
	c := New(nil, nil)
	c.appendLocked(decodedlines.Batch{Indices: []int{0}, Lines: []decodedlines.Line{{Note: "LOST 3"}}})
	c.appendLocked(decodedlines.Batch{Indices: []int{1}, Lines: []decodedlines.Line{{Sample: 5_000_000_000, N: 1}}})
	for i := range 2 {
		if got := strings.Fields(c.t.Format(i))[0]; got != "+0.0000" {
			t.Errorf("line %d is at %s ms", i, got)
		}
	}
}

// Lines that were gone before the program read them count as lost: the stream
// no longer says gap-free, and its rate is of the lines there are.
// TRLC-LINKS: REQ-DSO-018
func TestLinesMissedAreLost(t *testing.T) {
	c := New(nil, nil)
	send := func(from, n int) {
		b := decodedlines.Batch{Counters: decodedlines.Counters{Units: uint64(from + n)}}
		for i := from; i < from+n; i++ {
			b.Indices = append(b.Indices, i)
			b.Lines = append(b.Lines, decodedlines.Line{Sample: uint64(i) * 1000, N: 1})
		}
		c.appendLocked(b)
	}
	send(0, 10)
	if c.t.Lost != 0 {
		t.Fatalf("%d lost with none missed", c.t.Lost)
	}
	send(40000, 1)
	send(40001, 10)
	if c.t.Lost != 39990 || decodedlines.StreamMode("gap-free", c.t.Lost) != "with gaps" {
		t.Errorf("%d lost, want 39990", c.t.Lost)
	}
	if r, ok := c.t.Rate(); !ok || r < 499e3 || r > 501e3 {
		t.Errorf("%g units a second, want 500000", r)
	}
}
