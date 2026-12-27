// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// A bus search that finds nothing in a stopped record says so when the line
// changes faster than the record's samples show, and what to do; a line the
// samples follow, and a running scope, whose search looked at the faster
// time/divs itself, get the plain answer.
// TRLC-LINKS: REQ-DSO-214
func TestNoBusInARecordTooCoarseSaysSo(t *testing.T) {
	r := newViewRig(t)
	line := func(half int, pairs bool) *sample.Frame {
		f := toneFrame("")
		f.AcqDecim = 64
		if pairs {
			f.Content = sample.PeakPairs
			f.Flags |= sample.Ordered
		}
		for ch := range 2 {
			for i, c := 0, f.Codes8(ch); i < len(c); i++ {
				c[i] = uint8(60 + 130*(i/half%2))
			}
		}
		return f
	}
	for _, q := range []struct {
		name           string
		half           int
		pairs, running bool
		coarse         bool
	}{
		{"edges a sample apart", 1, false, false, true},
		{"an envelope that swings in every bucket", 1, true, false, true},
		{"edges 20 samples apart", 20, false, false, false},
		{"running", 1, false, true, false},
	} {
		r.eng.set(func(st *instrument.Stats) { st.Running = q.running })
		r.show(line(q.half, q.pairs))
		note := r.c.noBusNote("no bus found")
		if strings.Contains(note, "faster time/div") != q.coarse || !strings.HasPrefix(note, "no bus found") {
			t.Errorf("%s: %q", q.name, note)
		}
	}
}
