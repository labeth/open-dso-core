package render

import (
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// Long work's notice draws a bar filled to its share done: at 40 % the
// bar's left part is the fill colour and its right part is not.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211
func TestDrawProgress(t *testing.T) {
	m := &Metrics800x480
	sf := NewImage32(m, hal.ARGB8888)
	p := plotOf(m, wsview.Layout{MenuW: 30})
	drawProgress(sf, p, "Zero calibration: 1 V/div", .4)
	bw := max(TextWidth("Zero calibration: 1 V/div", 1)+16, 200)
	x0, y0 := (p.w-bw)/2, (p.m.H-44)/2
	barX, barW, y := x0+8, bw-16, y0+22+3
	fill := int(.4 * float64(barW-4))
	if c := sf.At(barX+3, y); c != sf.At(barX+fill-1, y) || c != colOK {
		t.Errorf("the filled part is not filled: %#x", c)
	}
	if c := sf.At(barX+fill+6, y); c != colMenuBg {
		t.Errorf("past 40 %% the bar is %#x, want the background", c)
	}
}
