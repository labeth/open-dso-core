// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"slices"
	"testing"

	"github.com/labeth/open-dso-core/framecalc"
)

// The speeds stand in order, one that is none of the list's in its place: the
// step after 28800 is 38400, not the list's first. A UART chosen after a bus
// with a rate of its own has a UART's, and one chosen after a UART keeps it.
// TRLC-LINKS: REQ-DSO-214
func TestTheSpeedsStandInOrder(t *testing.T) {
	c := newViewRig(t).c
	set(t, c, "bus.protocol", "UART")
	for _, b := range []string{"300", "31250", "250000", "2000000", "9600"} {
		set(t, c, "bus.baud", b)
		var v []int
		for _, o := range rowByID["bus.baud"].options(c.snap()) {
			v = append(v, o.v)
		}
		if !slices.IsSorted(v) || !slices.Contains(v, c.snap().decBaud) {
			t.Errorf("at %s Bd the list is %v", b, v)
		}
	}
	set(t, c, "bus.protocol", "I2C")
	set(t, c, "bus.protocol", "UART")
	if b := c.snap().decBaud; b != 9600 {
		t.Errorf("after I2C the UART's 9600 Bd is %d", b)
	}
	if err := c.setDecProto(framecalc.ProtoMIDI); err != nil {
		t.Fatal(err)
	}
	set(t, c, "bus.protocol", "UART")
	if b := c.snap().decBaud; b != 115200 {
		t.Errorf("after MIDI a UART runs at %d Bd", b)
	}
}
