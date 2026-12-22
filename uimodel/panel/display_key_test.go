// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import "testing"

// DISPLAY where no Y-T plot shows opens the VIEW tab: it never switches a
// focus view that only appears later, in another workspace.
// TRLC-LINKS: REQ-DSO-321
func TestDisplayKeyWithoutAPlotOpensTheViewTab(t *testing.T) {
	for _, tc := range []struct {
		name string
		keys []string
	}{
		{"X-Y", []string{KeyF1}},
		{"eye", []string{KeyF2, KeyF2, KeyF2}},
		{"visual", []string{KeyF2, KeyF2, KeyF4}},
		{"FFT", []string{KeyF3}},
		{"waterfall", []string{KeyF3, KeyF3, KeyF2}},
		{"Bode", []string{KeyF3, KeyF3, KeyF3}},
	} {
		r := newViewRig(t)
		c := r.c
		r.show(toneFrame(""))
		boardKey(c, tc.keys...)
		boardKey(c, KeyDisplay)
		if v := c.View(); v.Sheet == nil || sheetTabs[c.ui.tab].id != "view" || c.ui.focus {
			t.Errorf("%s: DISPLAY: sheet %v focus %v", tc.name, v.Sheet != nil, c.ui.focus)
		}
	}
}
