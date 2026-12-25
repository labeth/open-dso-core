// ENGMODEL-OWNER-UNIT: FU-DSO-SAMPLE

package sample

import (
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// inSlot is a frame of n samples of code c in a slot of s.
func inSlot(t *testing.T, s *Slots, n int, c uint8) *Frame {
	t.Helper()
	h, ok := s.Take()
	if !ok {
		t.Fatal("no slot free")
	}
	codes, words := h.Memory()
	for i := range n {
		codes[i], words[i] = c, uint16(c)<<8
	}
	return &Frame{Store: h, Traces: []Trace{{Codes8: codes[:n:n], Precision: words[:n:n], Valid: n}}}
}

// A slot is shared, not copied, by who keeps the frame; it goes back when the
// last of them lets go, and its memory is used again; with all of them held
// there is none, and the notice's names say who has them.
// TRLC-LINKS: REQ-DSO-1003, REQ-DSO-295
func TestSlotsAreSharedAndUsedAgain(t *testing.T) {
	s := NewSlots(2, 64)
	s.Poison()
	f := inSlot(t, s, 64, 7)
	at := &f.Codes8(0)[0]
	var screen, search Frame
	screen.Keep(f)
	search.KeepFor(&screen, HeldBySearch)
	f.Store.Drop()
	screen.Release()
	if &search.Codes8(0)[0] != at || search.Codes8(0)[63] != 7 || search.Precision(0)[63] != 7<<8 {
		t.Fatal("the search's record is not the one read")
	}
	g := inSlot(t, s, 64, 9)
	if _, ok := s.Take(); ok || s.Free() {
		t.Fatal("a third slot of two")
	}
	if who := s.Holders(); who != "the capture and a bus search or decode" {
		t.Errorf("held by %q", who)
	}
	search.Release()
	if len(search.Traces) != 0 || *at != 0xA5 {
		t.Error("the slot given back is still readable")
	}
	select {
	case <-s.Freed():
	default:
		t.Error("no news of the free slot")
	}
	h := inSlot(t, s, 1, 1)
	if &h.Codes8(0)[0] != at {
		t.Error("the free slot was not used again")
	}
	g.Store.Drop()
	h.Store.Drop()
	if st := s.Stats(); st != (SlotStats{Slots: 2, Made: 2, Refuse: 1}) {
		t.Errorf("%+v", st)
	}
}

// A copy of a frame in a slot is its own; the frame that held the slot before
// lets it go when it takes another.
// TRLC-LINKS: REQ-DSO-1003, REQ-DSO-020
func TestCopyLeavesTheSlot(t *testing.T) {
	s := NewSlots(1, 8)
	f := inSlot(t, s, 8, 3)
	var g, k Frame
	g.CopyFrom(f)
	k.Keep(f)
	k.CopyFrom(&Frame{Traces: []Trace{{Codes8: []uint8{1}, Valid: 1}}})
	f.Store.Drop()
	if g.Store.Held() || g.Codes8(0)[7] != 3 || k.Codes8(0)[0] != 1 || s.Stats().InUse != 0 {
		t.Errorf("copy %v, kept %v, %+v", g.Codes8(0), k.Codes8(0), s.Stats())
	}
}

// A forgotten hold is counted and its slot comes back; one dropped or shared
// after the last is counted too.
// TRLC-LINKS: REQ-DSO-1003, REQ-DSO-295
func TestForgottenHoldsAreCounted(t *testing.T) {
	s := NewSlots(1, 8)
	var said atomic.Pointer[string]
	s.OnLost(func(who string) { said.Store(&who) })
	func() { _ = inSlot(t, s, 8, 3) }()
	for end := time.Now().Add(20 * time.Second); said.Load() == nil; time.Sleep(time.Millisecond) {
		if runtime.GC(); time.Now().After(end) {
			t.Fatal("the forgotten slot never came back")
		}
	}
	f := inSlot(t, s, 8, 4)
	twin := *f // a copy of the value is no second hold
	f.Store.Drop()
	twin.Store.Drop()
	if st := s.Stats(); !strings.HasPrefix(st.LostBy, "the capture, taken at sample.inSlot:") || !strings.Contains(st.LostBy, "TestForgottenHoldsAreCounted") {
		t.Errorf("lost by %q", st.LostBy)
	}
	if n := said.Load(); n == nil || *n != s.Stats().LostBy {
		t.Error("the log was not told")
	}
	if st := s.Stats(); st.Lost != 1 || st.Twice != 1 || st.InUse != 0 || !s.Free() {
		t.Errorf("%+v", st)
	}
	if strings.Contains(s.Holders(), "capture") {
		t.Error("a free slot has a holder")
	}
}

// A computer short of memory keeps two slots: an unused third is given up at
// once, one in use when it comes back, and none is made until there is memory
// again. No record in use is touched.
// TRLC-LINKS: REQ-DSO-1003, REQ-DSO-295
func TestShortOfMemoryTheThirdSlotGoes(t *testing.T) {
	s := NewSlots(3, 8)
	take := func() Hold {
		h, ok := s.Take()
		if !ok {
			t.Fatal("no slot")
		}
		return h
	}
	made := func(want int) {
		t.Helper()
		if st := s.Stats(); st.Made != want {
			t.Fatalf("%d slots are made, want %d", st.Made, want)
		}
	}
	a, b, c := take(), take(), take()
	codes, _ := c.Memory()
	codes[0] = 7
	s.Lean(true)
	made(3)
	a.Drop()
	made(2)
	if s.Free() {
		t.Error("a third slot is offered while memory is short")
	}
	if _, ok := s.Take(); ok {
		t.Error("a third slot is made while memory is short")
	}
	if got, _ := c.Memory(); got[0] != 7 {
		t.Error("a record in use changed")
	}
	b.Drop()
	made(2)
	b = take()
	s.Lean(false)
	d := take()
	made(3)
	for _, h := range []*Hold{&b, &c, &d} {
		h.Drop()
	}
	s.Lean(true)
	made(2)
	if st := s.Stats(); st.Lost != 0 || st.Twice != 0 || st.InUse != 0 {
		t.Errorf("%+v", st)
	}
}
