// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// rcCodes is EV1527 codes, each sent twice, at a short pulse of 350 us, their
// highs longer by stretch and the lows after them as much shorter.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-251
func rcCodes(stretch float64, codes ...int) []uint8 {
	const a = 350e-6
	w := synth.NewLine(100e3)
	w.Add(0, 31*a)
	for _, code := range codes {
		for range 2 {
			for k := range 25 {
				hi, lo := a, 3*a
				switch {
				case k == 24: // the sync pulse
					lo = 31 * a
				case code>>(23-k)&1 == 1:
					hi, lo = 3*a, a
				}
				w.Add(1, hi+stretch)
				w.Add(0, lo-stretch)
			}
		}
	}
	return w.Codes()
}

// TestRemoteCodesOfLongPulses: a code of mostly ones reads as one of zeros
// does, on a receiver that stretches the highs as well: the short pulse was
// taken from the highs, and a code without short ones had no sync gap long
// enough. Here and in the browser.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-251, REQ-DSO-073
func TestRemoteCodesOfLongPulses(t *testing.T) {
	var js jsVecs
	for code, want := range map[int]string{
		0xFFFFFF: "FF FF FF SYNC", 0xFFFFFE: "FF FF 7F SYNC", 0x000001: "00 00 80 SYNC", 0: "00 00 00 SYNC", 0xA55A3C: "A5 5A 3C SYNC", //nolint:dupword // the codes' bytes
	} {
		for _, stretch := range []float64{-60e-6, 0, 40e-6, 100e-6} {
			c := rcCodes(stretch, code)
			r := js.add(c, nil, 1e-5, map[string]any{"variant": 24}, RCEncode(c, 1e-5, LineCfg{Variant: 24}))
			if !r.OK || !strings.HasPrefix(r.Text, want) || strings.Contains(r.Text, "!") {
				t.Errorf("%06X, highs %+.0f us: ok %v %q %s", code, stretch*1e6, r.OK, r.Text, r.Error)
			}
			if r.Baud < 2500 || r.Baud > 3200 {
				t.Errorf("%06X, highs %+.0f us: a short pulse of 1/%d s, want 350 us", code, stretch*1e6, r.Baud)
			}
		}
	}
	js.check(t)
}

// TestRemoteKeepsItsFormat: two keys of one EV1527 remote in a record read in
// one format, though the first one's code would do as PT2262 trits too; a
// PT2262 remote stays one when a frame of it is spoiled.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-251
func TestRemoteKeepsItsFormat(t *testing.T) {
	var js jsVecs
	c := rcCodes(0, 0xF0F0C1, 0xF0F0C2)
	if r := js.add(c, nil, 1e-5, nil, RCEncode(c, 1e-5, LineCfg{})); r.Text != "0F 0F 83 SYNC 0F 0F 83 SYNC 0F 0F 43 SYNC 0F 0F 43 SYNC" || r.FrameBits != 24 {
		t.Errorf("two keys: %d bits a frame, %q", r.FrameBits, r.Text)
	}
	w := synth.NewLine(100e3)
	w.Add(0, 31*350e-6)
	for range 3 {
		synth.RC2262Frame(w, []int{0, 1, 2, 0, 0, 1, 1, 2, 0, 1, 0, 1}, 350e-6)
	}
	c = w.Codes()
	for i := range 35 { // the first frame's first pulse as long as the low after it
		c[1120+i] = synth.CodeHi
	}
	if r := js.add(c, nil, 1e-5, nil, RCEncode(c, 1e-5, LineCfg{})); r.FrameBits != 12 || !strings.HasSuffix(r.Text, "0 1 F 0 0 1 1 F 0 1 0 1 SYNC") {
		t.Errorf("a spoiled frame: %d bits a frame, %q", r.FrameBits, r.Text)
	}
	js.check(t)
}
