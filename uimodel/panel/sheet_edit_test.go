// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import "testing"

// An edit is left by Cancel, Done and the Adjust push also when its row went
// out of use meanwhile (the page set another trigger type); Cancel puts the
// row's value back, and the knob still changes nothing.
// TRLC-LINKS: REQ-DSO-212
func TestAnEditIsLeftOnARowThatWentOutOfUse(t *testing.T) {
	for _, how := range []string{labelCancel, labelDone, "push"} {
		c, _, _ := newC(t)
		if r := c.SheetSet("trig.type", nil, "Pulse"); !r.OK {
			t.Fatal(r.Error)
		}
		was := rowText(c, "trig.pulse_min")
		goRow(t, c, "trig.pulse_min")
		press(t, c, "adjustpush")
		turn(c, "adjust", 1)
		if !c.snap().ui.edit || rowText(c, "trig.pulse_min") == was {
			t.Fatal("no edit began")
		}
		if r := c.SheetSet("trig.type", nil, "Edge"); !r.OK {
			t.Fatal(r.Error)
		}
		edited := rowText(c, "trig.pulse_min")
		turn(c, "adjust", 1)
		if got := rowText(c, "trig.pulse_min"); got != edited {
			t.Errorf("%s: the knob changed an unused row to %s", how, got)
		}
		if how == "push" {
			press(t, c, "adjustpush")
		} else {
			pickKey(t, c, how)
		}
		if c.snap().ui.edit {
			t.Errorf("%s does not leave the edit", how)
		}
		if got := rowText(c, "trig.pulse_min"); how == labelCancel && got != was {
			t.Errorf("Cancel left %s, was %s (%q)", got, was, c.PanelStatus().Notice)
		}
	}
}
