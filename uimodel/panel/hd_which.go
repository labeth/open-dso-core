// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"slices"

	"github.com/labeth/open-dso-core/hal"
)

// TouchFirst reports whether scope p has the touch layout (EnableHD): a touch
// screen and none of the F-keys F1..F5 among its keys. The choice is the
// profile's facts, the same for any scope that has them.
// TRLC-LINKS: REQ-DSO-401
func TouchFirst(p hal.Profile) bool {
	if !p.Display.Touch {
		return false
	}
	for _, k := range p.Inputs.Keys {
		if n, ok := KeyName(k); ok && slices.Contains(softkeys, n) {
			return false
		}
	}
	return true
}
