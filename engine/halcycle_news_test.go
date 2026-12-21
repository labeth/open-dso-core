// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"testing"

	"github.com/labeth/open-dso-core/engine/fanout"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// The HAL cycle tells the fan-out of each publish: one notice for the frames
// since the last, there once Consume returns the newest; none for a frame
// held back; and a consumer that takes none never holds the owner up.
// TRLC-LINKS: REQ-DSO-007, REQ-DSO-020
func TestPublishedNotice(t *testing.T) {
	var _ fanout.Notifier = (*HALCycle)(nil)
	b := halfake.New(halfake.Config{})
	_, c := NewHALLoop(HALConfig{Board: b, Instrument: instrument.New(loopState(hal.Auto), nil)})
	noticed := func() bool {
		select {
		case <-c.Published():
			return true
		default:
			return false
		}
	}
	c.Publish(&sample.Frame{}, Verdict{}, false)
	if noticed() {
		t.Fatal("a notice of a frame held back")
	}
	for range 3 {
		c.Publish(&sample.Frame{}, Verdict{}, true)
	}
	if !noticed() {
		t.Fatal("no notice")
	}
	if f, fresh := c.Consume(); !fresh || f.Seq != 3 {
		t.Fatalf("fresh %v, frame %+v; want the third", fresh, f)
	}
	if noticed() {
		t.Fatal("a second notice for frames already announced")
	}
}
