// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"slices"
	"testing"

	"github.com/labeth/open-dso-core/decode"
)

// The Visual view's terminal wraps a long line, keeps the last lines that fit
// and stays inside its rectangle, whatever the bytes.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-281
func TestShellTerminalStaysInside(t *testing.T) {
	for _, n := range []int{0, 1, 90, 5000} {
		var spans []decode.Span
		for i := range n {
			v := 'A' + i%26
			if n == 5000 {
				v = i * 7 % 256 // line ends and unprintable bytes too
			}
			spans = append(spans, decode.Span{Kind: kindData, Val: v})
		}
		sf := NewImage565(m800)
		a := visArea{x0: 0, y0: 100, w: 700, h: 200}
		drawShellTerminal(sf, a, spans)
		lit := 0
		for y := range H {
			for x := range W {
				o := (y*W + x) * 2
				if sf.Pix[o] == 0 && sf.Pix[o+1] == 0 {
					continue
				}
				lit++
				if x >= a.w || y < a.y0 || y >= a.y0+a.h {
					t.Fatalf("%d bytes: pixel (%d,%d) outside %+v", n, x, y, a)
				}
			}
		}
		if lit == 0 { // without a byte it says so
			t.Errorf("%d bytes: nothing drawn", n)
		}
	}
}

// Without a bus the Visual view says what to do, over the whole plot.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-281
func TestShellVisualWithoutBus(t *testing.T) {
	sf := NewImage565(m800)
	blank := slices.Clone(sf.Pix)
	drawShellVisual(sf, plotArea{y0: 60, w: 700, h: 300}, nil, HUD{})
	if slices.Equal(sf.Pix, blank) {
		t.Error("nothing drawn")
	}
}
