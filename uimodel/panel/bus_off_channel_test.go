// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"testing"
	"time"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/sample"
)

// With a channel off the search weighs the line that is on against its
// envelope and its shortest run, as with both on: without, a fast bus's alias
// stood.
// TRLC-LINKS: REQ-DSO-214
func TestTheSearchWeighsTheChannelThatIsOn(t *testing.T) {
	fx := loadFlash104(t)
	for off := range 2 {
		c, _, _ := newC(t)
		c.detectSync = true
		shown := "env100us"
		c.SetFrameSource(func(fn func(*sample.Frame)) {
			f := fx.frame(shown, 100e-6)
			f.Traces[off] = sample.Trace{Ch: off, Valid: f.Len(), Unread: true}
			fn(f)
		})
		all := func(*sample.Frame, bool) bool { return true }
		runs, busy, seen := c.envelopeRuns(false, all)
		if on := 1 - off; !seen || !(runs[on] > 0) || !(busy[on] > 0) || runs[off] != 0 {
			t.Errorf("C%d off: envelope seen %v, runs %v, busy %v", off+1, seen, runs, busy)
		}
		shown = "dec100us"
		l := c.detectWith(true, true, all, func() (decode.Result, float64, bool) { return decode.Result{}, 0, false }, time.Millisecond)
		if on := 1 - off; l.runs[on] == 0 || l.runs[off] != 0 {
			t.Errorf("C%d off: the record's shortest runs %v", off+1, l.runs)
		}
	}
}

// A find on two lines is weighed on both, whatever the bus.
// TRLC-LINKS: REQ-DSO-214
func TestABusOfTwoLinesIsWeighedOnBoth(t *testing.T) {
	for proto, n := range map[string]int{"i2c": 2, "spi": 2, "swd": 2, "mdio": 2, "cjtag": 2, "uart": 1, "can": 1} {
		if got := busLines(decode.Result{Proto: proto, Roles: decode.Roles{ChA: 1, ChB: 0}}); len(got) != n || got[0] != 1 {
			t.Errorf("%s: lines %v, want %d", proto, got, n)
		}
	}
}
