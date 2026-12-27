// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// The threshold of an inverted line is a code of the record as it was captured,
// between the levels the line has: the comparator takes it as it is.
// TRLC-LINKS: REQ-DSO-018
func TestAnInvertedLinesThresholdIsOfTheRecordCaptured(t *testing.T) {
	const fs = 100e6
	// lifted is line l between codes 150 and 230, turned over
	lifted := func(l []uint8) []uint8 {
		lo, hi := uint8(255), uint8(0)
		for _, c := range l {
			lo, hi = min(lo, c), max(hi, c)
		}
		out := make([]uint8, len(l))
		for i, c := range l {
			out[i] = 230 - uint8(math.Round(80*float64(c-lo)/float64(hi-lo)))
		}
		return out
	}
	read := map[string]func(a, b []uint8, have bool) Result{
		"uart": func(a, _ []uint8, have bool) Result {
			return UART(a, 1/fs, UARTCfg{Inverted: true, Threshold: 180, HaveThr: have})
		},
		"i2c": func(a, b []uint8, have bool) Result {
			return I2C(a, b, 1/fs, I2CCfg{Inverted: true, Threshold: 180, HaveThr: have})
		},
		"spi": func(a, b []uint8, have bool) Result {
			return SPI(a, b, 1/fs, SPICfg{Inverted: true, MSB: true, Threshold: 180, HaveThr: have})
		},
		"flexray": func(a, _ []uint8, have bool) Result {
			return FlexRay(a, 1/fs, FlexRayCfg{Inverted: true, Threshold: 180, HaveThr: have})
		},
		"mil1553": func(a, _ []uint8, have bool) Result {
			return MIL1553(a, 1/fs, MIL1553Cfg{Inverted: true, Threshold: 180, HaveThr: have})
		},
	}
	for proto, f := range read {
		bus, err := synth.Make(synth.Spec{Proto: proto}, fs)
		if err != nil {
			t.Fatal(proto, err)
		}
		a := lifted(bus.Lines[0].Codes())
		var b []uint8
		if len(bus.Lines) > 1 {
			b = lifted(bus.Lines[1].Codes())
		}
		if r := f(a, b, false); !r.OK || math.Abs(r.Thr-190) > 5 {
			t.Errorf("%s: found threshold %g on a line between 150 and 230 (%t %s)", proto, r.Thr, r.OK, r.Error)
		}
		if r := f(a, b, true); !r.OK || r.Thr != 180 {
			t.Errorf("%s: set threshold 180 is told as %g (%t %s)", proto, r.Thr, r.OK, r.Error)
		}
	}
}
