// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"testing"

	"github.com/labeth/open-dso-core/design"
)

// The workspace keys' names stand whole in their column in every typeface.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-324
func TestRailNamesFitEveryTypeface(t *testing.T) {
	defer setTypeface(0)
	for i := range design.Typefaces {
		setTypeface(i)
		for _, s := range railShort {
			if w := UIWidth(s, fAxis); w > shRailW-3 {
				t.Errorf("%s in %s: %d px of %d", s, design.Typefaces[i].Name, w, shRailW-3)
			}
		}
	}
}
