// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// TestFlexRayFramesOfBothChannels: a frame's CRC checks from channel A's
// start value or channel B's, which its header names; one that checks from
// neither is flagged. Here and in the browser.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073
func TestFlexRayFramesOfBothChannels(t *testing.T) {
	var js jsVecs
	a := synth.FlexRayFrame(17, 5, []int{0x12, 0x34, 0x56, 0x78})
	b := synth.FlexRayOnB(a)
	bad := slices.Clone(b)
	bad[len(bad)-1] ^= 0x10
	for _, tc := range []struct {
		name, says string
		frame      []int
		good       bool
	}{{"A", " CH A", a, true}, {"B", " CH B", b, true}, {"wrong", "!", bad, false}} {
		w := synth.NewLine(100e6)
		synth.FlexRayLine(w, 10e6, [][]int{tc.frame, tc.frame}, 8, 14)
		c := w.Codes()
		r := js.add(c, nil, 10e-9, map[string]any{"bitrate": 10000000}, FlexRay(c, 10e-9, FlexRayCfg{Bitrate: 10000000}))
		if strings.Count(r.Text, tc.says) < 2 || strings.Contains(r.Text, "!") == tc.good || !slices.Equal(r.Bytes, slices.Concat(tc.frame, tc.frame)) {
			t.Errorf("channel %s: %q", tc.name, r.Text)
		}
	}
	js.check(t)
}
