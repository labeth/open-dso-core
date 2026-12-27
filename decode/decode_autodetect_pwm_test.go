// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"math"
	"math/rand/v2"
	"testing"
)

// TestAutodetectMIDIBurstIsNoPWM: a full-rate record of 2 ms holding one MIDI
// message (a Control Change, B0 07 64: three bytes at 31250 Bd) between idle
// stretches. Its bits give six steady periods, which read as PWM once the
// idle was cut from the record (AUTO's search named PWM at 500 ns/div on the
// bench's MIDI source, one search in ten). A PWM output runs on: AUTO names
// MIDI.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-256
func TestAutodetectMIDIBurstIsNoPWM(t *testing.T) {
	const sr, bit = 5e8, 32e-6
	w := newTimeline(sr)
	w.Idle(430e-6)
	for _, b := range []int{0xB0, 0x07, 0x64} {
		w.Add(0, bit)
		for k := range 8 {
			w.Add(byte(b>>k&1), bit)
		}
		w.Add(1, bit)
	}
	w.Idle(float64(1<<20)/sr - w.T)
	c := w.Codes()
	r, _ := AutodetectFast(c, idleLike(c), 1/sr, "hex")
	if r.Proto != "midi" {
		t.Fatalf("named %q (%s) %q, want MIDI", r.Proto, r.Src, r.Text)
	}
}

// A sine or a triangle that drifts, so that it crosses the threshold elsewhere
// in each period, is
// no PWM output, at any rate and beside any other line; a real one with edges
// as slow as a sample is.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-256
func TestAutodetectAnalogueWaveIsNoPWM(t *testing.T) {
	const n = 32765
	quiet := make([]uint8, n)
	for i := range quiet {
		quiet[i] = 128
	}
	wave := func(spb, noise float64, f func(phase float64) float64) []uint8 {
		r := rand.New(rand.NewPCG(1, 2))
		out := make([]uint8, n)
		for i := range out {
			_, ph := math.Modf(float64(i) / spb)
			out[i] = uint8(128.5 + 30*f(ph) + 8*math.Sin(float64(i)*8/n) + noise*r.NormFloat64())
		}
		return out
	}
	sine := func(p float64) float64 { return math.Sin(2 * math.Pi * p) }
	triangle := func(p float64) float64 { return 1 - 4*math.Abs(p-.5) }
	named := 0
	for _, spb := range []float64{9.7, 16.3, 26.2, 65.5, 131, 262} {
		for _, noise := range []float64{.6, 1.2, 2.4} {
			for what, f := range map[string]func(float64) float64{"sine": sine, "triangle": triangle} {
				c := wave(spb, noise, f)
				if pwm := PWM(c, 1e-6, LineCfg{}); pwmFillsRecord(pwm, n) && scorePhys(pwm) > 0 {
					named++
				}
				if r, _ := AutodetectFast(c, quiet, 400e-6/spb, "hex"); r.Proto == protoPWM {
					t.Errorf("a %s of %g samples a period, noise %g, is named PWM", what, spb, noise)
				}
			}
		}
	}
	if named == 0 {
		t.Error("none of these waves reads as PWM: the test shows nothing")
	}
}
