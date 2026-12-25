// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT

package instrument

import (
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
)

// noFrames is a fan-out nothing reached yet.
type noFrames struct{}

func (noFrames) WithFrame(fn func(*sample.Frame)) { fn(nil) }

// The stats count what was published with a fan-out as without one (the health
// token states them), and a model with one keeps no frame's memory.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-168
func TestPublishedIsCountedBesideAFanOut(t *testing.T) {
	for _, fanned := range []bool{false, true} {
		m := New(State{Sweep: hal.Auto}, nil)
		slots := sample.NewSlots(1, 8)
		h, _ := slots.Take()
		f := &sample.Frame{Seq: 7, Store: h}
		m.Published(f)
		if fanned {
			m.SetFrames(noFrames{})
			f.Seq = 8
			m.Published(f)
		}
		if st := m.Snapshot(); st.Seq != f.Seq || st.Published != f.Seq {
			t.Errorf("fan-out %v: published %d, seq %d after frame %d", fanned, st.Published, st.Seq, f.Seq)
		}
		f.Store.Drop()
		if fanned && slots.Stats().InUse != 0 {
			t.Error("the frame's memory is still held")
		}
	}
}
