package engine

import (
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// A frame of the channels on is laid out a trace a channel: a channel off
// is a flat trace at the format's centre as long as the others, and a
// frame of every channel is left as it is.
// TRLC-LINKS: REQ-DSO-001, REQ-DSO-1003
func TestPlaceChannels(t *testing.T) {
	format := sample.CodeFormat{Bits: 8, Storage: sample.U8, Max: 255, Mid: 128}
	c2 := sample.Trace{Ch: 1, Format: format, Codes8: []uint8{10, 200, 30}, Valid: 3, CodesPerDiv: 25}
	f := &sample.Frame{Traces: []sample.Trace{c2}}
	placeChannels(f, 2)
	if len(f.Traces) != 2 || f.Traces[0].Ch != 0 || f.Traces[1].Ch != 1 {
		t.Fatalf("traces %+v", f.Traces)
	}
	if got := f.Codes8(1); len(got) != 3 || got[1] != 200 {
		t.Fatalf("C2 moved: %v", got)
	}
	if got := f.Traces[0].Codes8; len(got) != 3 || f.Codes8(0) != nil || got[0] != 128 || got[2] != 128 || f.Traces[0].Valid != 3 || f.Traces[0].CodesPerDiv != 25 {
		t.Fatalf("C1 off: %+v", f.Traces[0])
	}
	if !f.Traces[0].Unread || f.Traces[1].Unread {
		t.Error("the line that holds C1's place is not told from C2's samples")
	}
	both := &sample.Frame{Traces: []sample.Trace{{Ch: 0, Codes8: []uint8{1}}, {Ch: 1, Codes8: []uint8{2}}}}
	placeChannels(both, 2)
	if both.Codes8(0)[0] != 1 || both.Codes8(1)[0] != 2 {
		t.Fatalf("both on changed: %+v", both.Traces)
	}
	c1 := &sample.Frame{Traces: []sample.Trace{{Ch: 0, Format: format, Codes8: []uint8{5, 6}, Valid: 2}}}
	placeChannels(c1, 2)
	if c1.Codes8(0)[1] != 6 || len(c1.Traces[1].Codes8) != 2 || c1.Traces[1].Codes8[0] != 128 {
		t.Fatalf("C2 off: %+v", c1.Traces)
	}
}
