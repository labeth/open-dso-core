// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"strings"
	"testing"
)

// X-Y's tables put every code where the arithmetic did.
// TRLC-LINKS: REQ-DSO-021
func TestXYTablesMatchTheArithmetic(t *testing.T) {
	p := plotArea{top: 20, bot: 400, y0: 14, h: 400, w: 700, m: m800, cpd: defaultCodesPerDiv, span: 8 * defaultCodesPerDiv}
	rows := p.codeRows(lens{z: 1})
	for c := range 256 {
		if int(rows[c]) != p.sy(float64(c)) {
			t.Fatalf("code %d: row %d, sy %d", c, rows[c], p.sy(float64(c)))
		}
	}
}

// A decode error of a frame that failed its check says so, not "a faster
// time/div".
// TRLC-LINKS: REQ-DSO-214
func TestBusErrorHint(t *testing.T) {
	for _, e := range []string{"no DHT reading whose checksum checks", "no CRC-valid SENT frame", "no J1850 frame whose CRC checks"} {
		if h := busErrorHint(e); strings.Contains(h, "faster time/div") {
			t.Errorf("%q: %q", e, h)
		}
	}
	if h := busErrorHint("UART not resolved at this timebase"); !strings.Contains(h, "faster time/div") {
		t.Errorf("a timebase error: %q", h)
	}
}
