// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import "testing"

// A key that opens a menu, the focus view or AUTO over a review cancels the
// review and does its job: it never works a menu the review hides.
// TRLC-LINKS: REQ-DSO-306, REQ-DSO-212
func TestMenuKeysCancelTheReview(t *testing.T) {
	for _, k := range []string{KeyTrigMenu, KeyAcquire, KeyDisplay, KeyHorizMenu, KeyMeasure, KeyCursors, KeyUtility, KeyHelp, KeyCh1VdivPush} {
		c := slotReview(t).c
		boardKey(c, k)
		v := c.View()
		if v.Confirm != nil {
			t.Errorf("%s: the review still covers what the key opened", k)
			continue
		}
		if v.Sheet == nil || sheetTabs[c.ui.tab].id == "file" {
			t.Errorf("%s: its tab is not open (tab %s)", k, sheetTabs[c.ui.tab].id)
		}
	}
	c := slotReview(t).c
	boardKey(c, KeyAuto)
	if c.View().Confirm != nil {
		t.Error("AUTO: the review stays over the sweep")
	}
}

// A review before a write is a menu to a remote too: a knob that would move
// nothing behind it is refused in words, and MENU ON opens no sheet behind it.
// TRLC-LINKS: REQ-DSO-162, REQ-DSO-306, REQ-DSO-136
func TestARemoteKnowsTheReviewIsOpen(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	r.show(toneFrame(""))
	c.mu.Lock()
	c.openConfirmLocked(confirmState{kind: confirmMaster})
	c.mu.Unlock()
	for _, k := range []string{KnobAdjust, KnobTdiv, KnobHorizPos} {
		if res := c.RemoteKnob(k, 1, 1, false); res.OK || res.Error != menuRefusal {
			t.Errorf("%s behind the review: %+v", k, res)
		}
	}
	if !c.MenuOpen() {
		t.Error("MENU? says no menu is open")
	}
	c.SetMenuOpen(true)
	if c.ui.open || c.View().Confirm == nil {
		t.Errorf("MENU ON: a sheet is open behind the review (%v)", c.ui.open)
	}
	c.SetMenuOpen(false)
	if c.MenuOpen() || c.View().Confirm != nil {
		t.Error("MENU OFF leaves the review")
	}
	if res := c.RemoteKnob(KnobCh3Vdiv, 1, 1, false); res.OK {
		t.Errorf("a knob this scope has not got: %+v", res)
	}
}

// Default Setup from a page leaves a number under edit on the display, and its
// Cancel has the value to go back to.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-212
func TestDefaultSetupKeepsAnEditsWayBack(t *testing.T) {
	c := newViewRig(t).c
	set(t, c, "trig.type", "Pulse")
	set(t, c, "trig.pulse_max", "10ms")
	set(t, c, "trig.pulse_min", "2us")
	goRow(t, c, "trig.pulse_min")
	press(t, c, "adjustpush")
	c.mu.Lock()
	was, digits := c.ui.editWas, c.ui.digits.on
	c.apiDepth++
	c.mu.Unlock()
	c.defaultSetupUI()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.apiDepth--
	if was == 0 || !digits || !c.ui.edit {
		t.Fatalf("nothing under edit: from %g, digits %v, edit %v", was, digits, c.ui.edit)
	}
	if c.ui.editWas != was || !c.ui.digits.on {
		t.Errorf("Cancel goes back to %g, by digits %v; want %g", c.ui.editWas, c.ui.digits.on, was)
	}
}
