// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"testing"
)

// A channel switched on over a stopped record it is not in reads nothing: its
// flat stand-in measured 0 V peak to peak.
// TRLC-LINKS: REQ-DSO-403
func TestAChannelNotInTheRecordReadsNothing(t *testing.T) {
	r := newHDHand(t)
	f := toneFrame("")
	r.show(f)
	if v := r.draw().Channels[1].Readings[0].V; math.IsNaN(v) {
		t.Fatal("channel 2 is in this record and reads nothing")
	}
	g := toneFrame("")
	g.Traces[1].Unread = true
	r.show(g)
	v := r.draw()
	for _, x := range v.Channels[1].Readings {
		if x.ID != "" && !math.IsNaN(x.V) {
			t.Errorf("%s reads %g on a channel nobody sampled", x.ID, x.V)
		}
	}
	if math.IsNaN(v.Channels[0].Readings[0].V) {
		t.Error("channel 1 lost its readings")
	}
}
