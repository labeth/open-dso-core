// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// The gaps between an SWD bus's transfers read as a SENT frame of five data
// nibbles whose CRC checks by chance, beside one that does not: no name.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func TestOneShortFrameIsNoSENT(t *testing.T) {
	bus, err := synth.Make(synth.Variants("swd")[0], 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, sc := range sweepScopes {
		if l, _ := sweepLookOn(busWaves(bus), "swd", sc, 10e-6, 135); l.found && l.res.Proto == "sent" {
			t.Errorf("on the %s an SWD bus is named SENT: %s", sc.name, l.res.Text)
		}
	}
}
