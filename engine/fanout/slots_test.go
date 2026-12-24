// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package fanout

import (
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// A record in a slot goes through the fan-out uncopied, live or stopped, and
// a snapshot gives its slot back as soon as the next one is there; a reader's
// hold keeps it past that.
// TRLC-LINKS: REQ-DSO-020, REQ-DSO-295
func TestSnapshotsOfSlots(t *testing.T) {
	s := sample.NewSlots(3, 16)
	s.Poison()
	fo := NewFrames()
	show := func(seq uint64) *uint8 {
		h, ok := s.Take()
		if !ok {
			t.Fatalf("no slot for frame %d: held by %s", seq, s.Holders())
		}
		codes, _ := h.Memory()
		for i := range codes {
			codes[i] = uint8(seq)
		}
		f := &sample.Frame{Seq: seq, Store: h, Traces: []sample.Trace{{Codes8: codes, Valid: 16}}}
		fo.publish(f)
		f.Store.Drop()
		return &codes[0]
	}
	for seq := uint64(1); seq < 6; seq++ {
		at := show(seq)
		fo.WithFrame(func(f *sample.Frame) {
			if &f.Codes8(0)[0] != at || f.Codes8(0)[15] != uint8(seq) {
				t.Errorf("frame %d was copied or lost", seq)
			}
		})
		if n := s.Stats().InUse; n != 1 {
			t.Fatalf("%d slots held for one snapshot", n)
		}
	}
	held, release := fo.Hold(func(*sample.Frame) bool { return true })
	show(6)
	show(7)
	if held.Codes8(0)[0] != 5 || s.Stats().InUse != 2 {
		t.Errorf("the held record reads %d, %+v", held.Codes8(0)[0], s.Stats())
	}
	release()
	fo.publish(&sample.Frame{Seq: 8, Traces: []sample.Trace{{Codes8: []uint8{1}, Valid: 1}}})
	if st := s.Stats(); st.InUse != 0 || st.Lost != 0 || st.Twice != 0 {
		t.Errorf("after a short frame: %+v", st)
	}
}
