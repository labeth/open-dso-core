// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEWEB

package scopeweb

import (
	"slices"
	"testing"

	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/webserver/wire"
)

// A windowed reply names the columns that show time no capture covered, as
// the whole record's does its samples.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-163
func TestAWindowNamesItsGaps(t *testing.T) {
	held := make([]bool, 1000)
	for i := 200; i < 300; i++ {
		held[i] = true
	}
	f := &sample.Frame{WinPoints: 1000, TriggerAt: -1, Traces: []sample.Trace{{Valid: 1000, Codes8: make([]uint8, 1000), Held: held}}}
	if got := heldColumns(new(wire.ReplyBuf), f, 100, 0.5); !slices.Equal(got, [][2]int{{20, 30}}) {
		t.Errorf("columns %v, want 20 to 30", got)
	}
	f.Traces[0].Held = make([]bool, 1000)
	if got := heldColumns(new(wire.ReplyBuf), f, 100, 0.5); got != nil {
		t.Errorf("a record of no gap: %v", got)
	}
}

// A scope that plans its records offers the decades up to its deepest.
// TRLC-LINKS: REQ-DSO-164
func TestRecordDepths(t *testing.T) {
	for deepest, want := range map[int][]int{100_000_000: {10_000, 100_000, 1_000_000, 10_000_000, 100_000_000}, 14_000: {10_000, 14_000}, 2000: {2000}} {
		if got := recordDepths(deepest); !slices.Equal(got, want) {
			t.Errorf("%d: %v, want %v", deepest, got, want)
		}
	}
}
