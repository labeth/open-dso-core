// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"context"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// Whatever ends a stopped record's stay in the acquisition memory gives the
// memory the record was read into back at once: an image load, a converter
// recovery, a session's own record, a live capture.
// TRLC-LINKS: REQ-DSO-295, REQ-DSO-008
func TestAForgottenStoppedRecordGivesItsMemoryBack(t *testing.T) {
	for name, end := range map[string]func(*HALCycle, imageBoard){
		"image load": func(c *HALCycle, _ imageBoard) { c.img.due = []string{"qualify"}; c.loadDueImage(context.Background()) },
		"converter recovery": func(c *HALCycle, b imageBoard) {
			b.im.due, b.im.reloaded = true, true
			c.checkConverters(context.Background())
		},
		"session's record": func(c *HALCycle, _ imageBoard) {
			c.sess = &fakeSession{record: true}
			c.sessionStep(context.Background())
		},
		"live capture": func(c *HALCycle, _ imageBoard) { c.livePlan() },
	} {
		b := newImageBoard()
		_, c := NewHALLoop(HALConfig{Board: b, Instrument: instrument.New(loopState(hal.Auto), nil)})
		c.mem.slots = sample.NewSlots(1, 8)
		h, _ := c.mem.slots.Take()
		c.stopped.held = &sample.Frame{Store: h}
		if end(c, b); c.stopped.held != nil || c.mem.slots.Stats().InUse != 0 {
			t.Errorf("%s: record held %v, %+v", name, c.stopped.held != nil, c.mem.slots.Stats())
		}
	}
}
