// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import "testing"

// The navigator's bracket is inside it wherever the view lies, one beside the
// record too: it drew spans of a negative length there.
// TRLC-LINKS: REQ-DSO-310
func TestNavBracketStaysInside(t *testing.T) {
	for _, c := range []struct {
		from, to float64
		a, e     int
	}{
		{0, 1, 0, 763}, {.25, .5, 191, 382}, {.5, .5, 382, 384}, {-.25, -.245, 0, 2}, {1.5, 2, 761, 763}, {-3, 4, 0, 763},
	} {
		if a, e := navBracket(c.from, c.to, 764); a != c.a || e != c.e {
			t.Errorf("%g to %g is columns %d to %d, want %d to %d", c.from, c.to, a, e, c.a, c.e)
		}
	}
}
