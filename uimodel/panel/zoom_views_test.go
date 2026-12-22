// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"testing"
)

// In a view that draws no zoom the S/DIV push switches none on, and a zoom
// left on elsewhere does not take S/DIV or Position from their printed jobs.
// TRLC-LINKS: REQ-DSO-213
func TestNoInvisibleZoom(t *testing.T) {
	for _, tc := range []struct {
		name string
		keys []string
	}{
		{"X-Y", []string{KeyF1}},
		{"spectrogram", []string{KeyF3, KeyF3}},
		{"Bode", []string{KeyF3, KeyF3, KeyF3}},
		{"sound", []string{KeyF3, KeyF3, KeyF3, KeyF3}},
	} {
		r := newViewRig(t)
		c := r.c
		r.show(toneFrame(""))
		boardKey(c, tc.keys...)
		boardKey(c, KeyTdivPush)
		if c.zoom != 1 {
			t.Errorf("%s: the push switched on a zoom the view does not draw", tc.name)
		}
		c.zoom = 10
		t0 := r.eng.Snapshot().TdivSet()
		boardKnob(c, KnobTdiv, 1)
		if r.eng.Snapshot().TdivSet() == t0 || c.zoom != 10 {
			t.Errorf("%s: S/DIV turned the hidden zoom (%d), not the timebase", tc.name, c.zoom)
		}
		if tl := toolText(c); strings.Contains(tl, "zoom position") {
			t.Errorf("%s: tool line %q", tc.name, tl)
		}
	}
}
