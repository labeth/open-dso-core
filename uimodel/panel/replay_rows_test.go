// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/session"
)

// The rows a recorded capture keeps are rows of the sheets: one that is none was
// left out without a word, and the replay stood at another trigger position.
// TRLC-LINKS: REQ-DSO-295
func TestTheRowsOfACaptureExist(t *testing.T) {
	for _, id := range session.ReplayRows {
		if rowByID[id] == nil && !strings.HasPrefix(id, "ch3.") && !strings.HasPrefix(id, "ch4.") {
			t.Errorf("no row %q", id)
		}
	}
}
