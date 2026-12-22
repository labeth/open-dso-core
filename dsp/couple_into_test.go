// ENGMODEL-OWNER-UNIT: FU-DSO-DSP

package dsp

import (
	"bytes"
	"math/rand"
	"testing"
)

// CoupleDisplayInto gives CoupleDisplay's record in the caller's room, which
// a longer or shorter record may follow, and leaves the record as it was.
// TRLC-LINKS: REQ-DSO-096
func TestCoupleDisplayInto(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	var buf []uint8
	for range 3000 {
		sig := make([]uint8, rng.Intn(300))
		lo, span := rng.Intn(256), 1+rng.Intn(256)
		for i := range sig {
			sig[i] = uint8(min(lo+rng.Intn(span), 255)) //nolint:gosec // G115: clamped to a code
		}
		orig, mode := bytes.Clone(sig), rng.Intn(4)
		if got, want := CoupleDisplayInto(&buf, sig, mode), CoupleDisplay(sig, mode); !bytes.Equal(got, want) {
			t.Fatalf("mode %d, %d samples: % x, want % x", mode, len(sig), got, want)
		}
		if !bytes.Equal(sig, orig) {
			t.Fatal("the record was changed")
		}
	}
}
