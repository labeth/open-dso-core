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
