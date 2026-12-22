// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"testing"
)

// The sheet's byte picker says what the Adjust push does there: it triggers
// on the byte, it does not cancel.
// TRLC-LINKS: REQ-DSO-214
func TestSheetPickerNamesTheAdjustPush(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	r.show(uartFrame([]string{"Hi!\r\n"}, 115200, 200e-6, 200e-9, 20000))
	c.SheetSet("bus.protocol", nil, "UART")
	r.show(uartFrame([]string{"Hi!\r\n"}, 115200, 200e-6, 200e-9, 20000))
	boardKey(c, KeyF2, KeyUtility)
	goRow(t, c, "bus.match")
	pickKey(t, c, "From screen")
	sub := c.View().Sheet.Sub
	if sub == nil {
		t.Fatal("no picker")
	}
	for _, l := range sub.Lines {
		if strings.Contains(l.Text, "push Adjust: cancel") {
			t.Errorf("the push arms the trigger, the picker says %q", l.Text)
		}
	}
	boardKey(c, KeyAdjustPush)
	if r.eng.stats.SerialMode == 0 {
		t.Fatal("the push did not arm the trigger")
	}
}
