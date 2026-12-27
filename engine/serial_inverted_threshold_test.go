// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/decode/synth"
)

// A stream of an inverted UART between codes 150 and 230 is started with the
// comparator between them, not at the threshold of the line turned over, where
// it never switches.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-013
func TestAnInvertedStreamsComparatorIsAtTheLinesOwnLevel(t *testing.T) {
	const fs = 100e6
	bus, err := synth.Make(synth.Spec{Proto: "uart"}, fs)
	if err != nil {
		t.Fatal(err)
	}
	line := bus.Lines[0].Codes()
	for i, c := range line {
		line[i] = 150
		if c < 128 {
			line[i] = 230
		}
	}
	p, err := ParamsFromDecode(SerialParams{Inverted: true}, decode.UART(line, 1/fs, decode.UARTCfg{Inverted: true}), 1/fs)
	if err != nil || math.Abs(p.Threshold-190) > 5 {
		t.Fatalf("comparator at %g on a line between 150 and 230 (%v)", p.Threshold, err)
	}
}
