// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// A line's levels are learned without the spikes its probe rings with at
// each edge: a few samples past the levels do not stretch the extent, in
// 8-bit codes or 16-bit words; a line of no two levels keeps its plain
// extent.
// TRLC-LINKS: REQ-DSO-011
func TestWordExtentIgnoresRinging(t *testing.T) {
	const n = 20000
	c8 := make([]uint8, n)
	for i := range c8 {
		c8[i] = 60
		if i/500%2 == 1 {
			c8[i] = 190
		}
		if i%4000 == 500 {
			c8[i] = 250 // the overshoot of a rising edge
		}
		if i%4000 == 1000 {
			c8[i] = 5 // the undershoot of a falling edge
		}
	}
	if lo, hi := wordExtent(&sample.Trace{Format: sample.Format8, Codes8: c8, Valid: n}); lo != 60 || hi != 190 {
		t.Fatalf("8-bit extent %d..%d, want the levels 60..190", lo, hi)
	}
	f16 := sample.CodeFormat{Bits: 12, Storage: sample.U16, Min: 0, Max: 4095, Mid: 2048}
	c16 := make([]uint16, n)
	for i, v := range c8 {
		c16[i] = uint16(v) * 16
	}
	if lo, hi := wordExtent(&sample.Trace{Format: f16, Codes16: c16, Valid: n}); lo != 60*16 || hi != 190*16 {
		t.Fatalf("16-bit extent %d..%d, want the levels %d..%d", lo, hi, 60*16, 190*16)
	}
	flat := make([]uint8, n)
	for i := range flat {
		flat[i] = 128
	}
	flat[7] = 140
	if lo, hi := wordExtent(&sample.Trace{Format: sample.Format8, Codes8: flat, Valid: n}); lo != 128 || hi != 140 {
		t.Fatalf("a flat line's extent %d..%d, want its plain 128..140", lo, hi)
	}
}
