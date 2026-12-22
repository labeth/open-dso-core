// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import "testing"

// DISPLAY switches the focus view on and off and asks the engine for
// nothing; with a sheet open it stays the sheet's VIEW tab key, and the
// focus comes back when the sheet closes.
// TRLC-LINKS: REQ-DSO-321
func TestDisplayKeySwitchesFocus(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	r.show(toneFrame(""))
	calls := len(r.eng.calls)
	press(t, c, KeyDisplay)
	if v := c.View(); !v.Layout.Focus || v.Sheet != nil || v.Keys != nil {
		t.Fatalf("DISPLAY: no focus view: %+v", v.Layout)
	}
	press(t, c, KeyMenu) // a sheet covers it
	if v := c.View(); v.Layout.Focus || !v.Layout.Sheet {
		t.Fatalf("sheet over the focus view: %+v", v.Layout)
	}
	press(t, c, KeyDisplay) // the VIEW tab's key while a sheet is open
	if v := c.View(); !v.Layout.Sheet {
		t.Fatalf("DISPLAY closed the sheet: %+v", v.Layout)
	}
	press(t, c, KeyMenu)
	if v := c.View(); !v.Layout.Focus {
		t.Fatalf("the focus view did not come back: %+v", v.Layout)
	}
	press(t, c, KeyDisplay)
	if v := c.View(); v.Layout.Focus || !v.Rail {
		t.Fatalf("DISPLAY again: the frame is not back: %+v", v.Layout)
	}
	if n := len(r.eng.calls); n != calls {
		t.Fatalf("DISPLAY made %d engine calls: %v", n-calls, r.eng.calls[calls:])
	}
}
