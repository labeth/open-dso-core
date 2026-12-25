// ENGMODEL-OWNER-UNIT: FU-DSO-FRAMECALC

package framecalc

import (
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// A channel the record holds nothing of reads as a flat line, never as the
// channel beside it, and the line is one memory however often it is read.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-295
func TestAnAbsentChannelIsNotItsNeighbour(t *testing.T) {
	const n = 1 << 17
	for absent := range 2 {
		f := &sample.Frame{Traces: []sample.Trace{{Ch: 0, Valid: n}, {Ch: 1, Valid: n}}}
		f.Traces[absent].Unread = true
		c := make([]uint8, n)
		for i := range c {
			c[i] = uint8(i)
		}
		f.Traces[1-absent].Codes8 = c
		got := Channel(f, absent, Valid(f))
		if len(got) != n {
			t.Fatalf("C%d off: %d samples of %d", absent+1, len(got), n)
		}
		for i, v := range got {
			if v != 128 {
				t.Fatalf("C%d off reads %d at %d", absent+1, v, i)
			}
		}
		if &got[0] != &Channel(f, absent, n)[0] {
			t.Error("a line of its own for every reader")
		}
		if &Channel(f, 1-absent, n)[0] != &c[0] {
			t.Error("the channel that is on is not read where it lies")
		}
	}
}
