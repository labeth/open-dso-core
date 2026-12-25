// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"math/rand"
	"slices"
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// TestMIL1553BipolarLineKeepsItsCommandWords: a bus that rests at 0 V between
// its words, half way up its swing, reads every command and status word, the
// ones after a word ending high (parity 0) among them, whose sync then has no
// opening edge; with the rate given and found, on quiet and noisy lines, from
// the record's first word on, and the browser reads the same.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073
func TestMIL1553BipolarLineKeepsItsCommandWords(t *testing.T) {
	data := []int{0x1234, 0x5678, 0x9ABC, 0xDEF0, 0x1111, 0x2222, 0x3333, 0x4447} // 0x4447 has six ones: parity 1
	for _, last := range []int{0x4447, 0x4446} {                                  // a word ending low, one ending high
		var words []synth.MIL1553Word
		var want []int
		put := func(v int, isData bool, null float64) {
			words = append(words, synth.MIL1553Word{Value: v, Data: isData, Null: null})
			want = append(want, v)
		}
		for range 4 {
			put(0x0828, false, 10)
			for i, v := range data {
				if i == len(data)-1 {
					v = last
				}
				put(v, true, 0)
			}
			put(0x0800, false, 6)
		}
		var js jsVecs
		for _, spb := range []float64{5, 12, 50} {
			w := synth.NewLine(spb * 1e6)
			synth.MIL1553Bipolar(w, 1e-6, words, 20, 20)
			quiet := w.Codes()
			rng := rand.New(rand.NewSource(int64(last)))
			noisy := slices.Clone(quiet)
			for i := range noisy {
				noisy[i] = uint8(int(noisy[i]) + rng.Intn(13) - 6)
			}
			high := slices.Clone(quiet) // the record opens on a 0 V that reads high
			for i := range high {
				high[i] += 4
			}
			for name, c := range map[string][]uint8{"quiet": quiet, "noisy": noisy, "0 V a little high": high} {
				for _, rate := range []int{1_000_000, 0} {
					if rate == 0 && spb < 8 {
						continue // too few samples a half bit to find the rate by
					}
					r := js.add(c, nil, 1/(spb*1e6), map[string]any{"bitrate": rate}, MIL1553(c, 1/(spb*1e6), MIL1553Cfg{Bitrate: rate}))
					if !slices.Equal(r.Bytes, want) {
						t.Errorf("last word %04X, %g samples a bit, %s, rate %d: words %04X, want %04X", last, spb, name, rate, r.Bytes, want)
					}
					syncs := 0
					for _, s := range r.Spans {
						if s.Text == "csync" {
							syncs++
						}
						if s.Kind == kindFrameError {
							t.Errorf("last word %04X, %g samples a bit, %s: %+v flagged", last, spb, name, s)
						}
					}
					if syncs != 8 {
						t.Errorf("last word %04X, %g samples a bit, %s, rate %d: %d command and status syncs, want 8", last, spb, name, rate, syncs)
					}
				}
			}
		}
		js.check(t)
	}
}
