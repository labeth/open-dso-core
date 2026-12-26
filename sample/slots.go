// ENGMODEL-OWNER-UNIT: FU-DSO-SAMPLE

package sample

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
)

// Holder is who keeps a long record's memory.
type Holder uint8

// The holders of a record.
const (
	HeldByCapture Holder = iota // the acquisition: the record read last, or stopped on
	HeldByScreen                // the newest frame every reader shares
	HeldBySearch                // a bus search or a decode of the record
	HeldByPage                  // a web page's or a program's transfer
	holderCount
)

// holderNames are the holders as a notice names them.
var holderNames = [holderCount]string{"the capture", "the picture on screen", "a bus search or decode", "a download by a web page"}

// Slots is a scope's memory for long records: a fixed number of equal slots,
// each made at its first use and used again after that, so that no capture
// allocates memory in the record's proportion and the records held at one
// time are never more than the slots. A slot goes back once every hold on it
// is dropped. ANY.
type Slots struct {
	size int

	mu     sync.Mutex
	unmade int
	lean   bool // no more than leanSlots are kept (Lean)
	idle   []*slab
	out    []*lent
	freed  chan struct{}
	stats  SlotStats
	poison bool
	onLost func(string)
}

// SlotStats counts what the slots did.
type SlotStats struct {
	Slots  int    `json:"slots"`
	Made   int    `json:"made"`
	InUse  int    `json:"in_use"`
	Refuse uint64 `json:"refused"` // asked for with none free
	Lost   uint64 `json:"lost"`    // holds forgotten: the collector gave the slot back
	Twice  uint64 `json:"twice"`   // holds dropped twice
	LostBy string `json:"lost_by"` // who forgot the last one lost, and where it was taken
}

// slab is a slot's memory: a code and a precision word a sample.
type slab struct {
	codes []uint8
	words []uint16
}

// lent is a slot in use; guarded by its Slots' lock.
type lent struct {
	of     *Slots
	mem    *slab // nil once given back
	claims []claim
	last   uint32 // the newest claim's number
}

// claim is one hold not dropped yet: whose, and the calls that took it.
type claim struct {
	id  uint32
	who Holder
	at  [claimDepth]uintptr
}

// claimDepth is the calls a claim keeps: from the slot up to what the user or
// the page did.
const claimDepth = 14

// claim adds a hold for who, taken by the caller's caller, and returns its
// number. The Slots' lock is held.
// TRLC-LINKS: REQ-DSO-1003, REQ-DSO-295
func (t *lent) claim(who Holder) uint32 {
	t.last++
	c := claim{id: t.last, who: who}
	runtime.Callers(3, c.at[:])
	t.claims = append(t.claims, c)
	return c.id
}

// String is the claim for the log: the holder, then the calls, newest first.
// TRLC-LINKS: REQ-DSO-1003, REQ-DSO-295
func (c claim) String() string {
	n := slices.Index(c.at[:], 0)
	if n < 0 {
		n = len(c.at)
	}
	var out strings.Builder
	out.WriteString(holderNames[c.who] + ", taken at")
	for fs := runtime.CallersFrames(c.at[:n]); n > 0; {
		f, more := fs.Next()
		name := f.Function[strings.LastIndexByte(f.Function, '/')+1:]
		fmt.Fprintf(&out, " %s:%d", name, f.Line)
		if !more {
			break
		}
	}
	return out.String()
}

// lease is what every hold on a slot points at: once the collector finds none
// left, one with a claim still open was forgotten (lent.lost).
type lease struct{ *lent }

// Hold is one holder's claim on a slot, kept in the frame whose words lie
// there; the zero Hold is none. Copying the value makes no second claim:
// Share does.
type Hold struct {
	l  *lease
	id uint32
}

// NewSlots is n slots of size samples each; none is made yet.
// TRLC-LINKS: REQ-DSO-1003, REQ-DSO-295
func NewSlots(n, size int) *Slots {
	return &Slots{size: size, unmade: n, freed: make(chan struct{}, 1), stats: SlotStats{Slots: n}}
}

// Size is the samples a slot holds, over every channel.
// TRLC-LINKS: REQ-DSO-1003
func (s *Slots) Size() int { return s.size }

// Poison has every slot given back overwritten, so that a test sees who reads
// a record past its hold.
// TRLC-LINKS: REQ-DSO-1003
func (s *Slots) Poison() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.poison = true
}

// Take is a slot for the capture, false when all are held.
// TRLC-LINKS: REQ-DSO-1003, REQ-DSO-295
func (s *Slots) Take() (Hold, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var m *slab
	switch k := len(s.idle); {
	case k > 0:
		m, s.idle = s.idle[k-1], s.idle[:k-1]
	case s.mayMake():
		s.unmade--
		s.stats.Made++
		m = &slab{codes: make([]uint8, s.size), words: make([]uint16, s.size)}
	default:
		s.stats.Refuse++
		return Hold{}, false
	}
	t := &lent{of: s, mem: m}
	id := t.claim(HeldByCapture)
	s.out = append(s.out, t)
	l := &lease{t}
	runtime.AddCleanup(l, (*lent).lost, t)
	return Hold{l: l, id: id}, true
}

// Free reports whether Take would give a slot now.
// TRLC-LINKS: REQ-DSO-1003
func (s *Slots) Free() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.idle) > 0 || s.mayMake()
}

// leanSlots is how many slots a computer short of memory keeps: the picture's
// and the next capture's.
const leanSlots = 2

// mayMake reports a slot not made yet that may be. The lock is held.
// TRLC-LINKS: REQ-DSO-1003, REQ-DSO-295
func (s *Slots) mayMake() bool { return s.unmade > 0 && (!s.lean || s.stats.Made < leanSlots) }

// Lean has the slots beyond leanSlots give up their memory, one in use once it
// comes back, and makes none until it is called with on false.
// TRLC-LINKS: REQ-DSO-1003, REQ-DSO-295
func (s *Slots) Lean(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lean = on
	s.trim()
}

// trim drops the unused slots a lean scope does not keep. The lock is held.
// TRLC-LINKS: REQ-DSO-1003, REQ-DSO-295
func (s *Slots) trim() {
	for k := len(s.idle); s.lean && k > 0 && s.stats.Made > leanSlots; k-- {
		s.idle[k-1] = nil
		s.idle = s.idle[:k-1]
		s.unmade++
		s.stats.Made--
	}
}

// Freed receives after a slot was given back.
// TRLC-LINKS: REQ-DSO-1003
func (s *Slots) Freed() <-chan struct{} { return s.freed }

// Stats is the counts so far.
// TRLC-LINKS: REQ-DSO-1003
func (s *Slots) Stats() SlotStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.stats
	st.InUse = len(s.out)
	return st
}

// Holders names who holds the slots in use, for a notice.
// TRLC-LINKS: REQ-DSO-1003, REQ-DSO-295
func (s *Slots) Holders() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var names []string
	for who := range holderCount {
		if slices.ContainsFunc(s.out, func(t *lent) bool { return slices.ContainsFunc(t.claims, func(c claim) bool { return c.who == who }) }) {
			names = append(names, holderNames[who])
		}
	}
	if k := len(names); k > 1 {
		return strings.Join(names[:k-1], ", ") + " and " + names[k-1]
	}
	return strings.Join(names, "")
}

// giveBack returns t's memory to the slots. Its Slots' lock is held.
// TRLC-LINKS: REQ-DSO-1003
func (t *lent) giveBack() {
	s, m := t.of, t.mem
	t.mem = nil
	if s.poison {
		for i := range m.codes {
			m.codes[i] = 0xA5
		}
		for i := range m.words {
			m.words[i] = 0xA5A5
		}
	}
	s.idle = append(s.idle, m)
	s.trim()
	s.out = slices.DeleteFunc(s.out, func(o *lent) bool { return o == t })
	select {
	case s.freed <- struct{}{}:
	default:
	}
}

// OnLost has say told, off any lock, who forgot a slot the collector gave back
// and where it was taken.
// TRLC-LINKS: REQ-DSO-1003, REQ-DSO-295
func (s *Slots) OnLost(say func(string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onLost = say
}

// lost takes back a slot whose last hold was forgotten, counts it and names
// who forgot it.
// TRLC-LINKS: REQ-DSO-1003, REQ-DSO-295
func (t *lent) lost() {
	s := t.of
	s.mu.Lock()
	if t.mem == nil {
		s.mu.Unlock()
		return
	}
	var by []string
	for _, c := range t.claims {
		by = append(by, c.String())
	}
	s.stats.Lost++
	s.stats.LostBy = strings.Join(by, "; ")
	say, who := s.onLost, s.stats.LostBy
	t.giveBack()
	s.mu.Unlock()
	if say != nil {
		say(who)
	}
}

// Held reports a hold on a slot.
// TRLC-LINKS: REQ-DSO-1003
func (h Hold) Held() bool { return h.l != nil }

// Share is a further hold on h's slot, for who; none on none.
// TRLC-LINKS: REQ-DSO-1003
func (h Hold) Share(who Holder) Hold {
	if h.l == nil {
		return Hold{}
	}
	s := h.l.of
	s.mu.Lock()
	defer s.mu.Unlock()
	if h.l.mem == nil { // shared after the last hold was dropped
		s.stats.Twice++
		return Hold{}
	}
	return Hold{l: h.l, id: h.l.claim(who)}
}

// Drop ends the hold; the last one gives the slot back. The words must not be
// read after it. Dropping none does nothing.
// TRLC-LINKS: REQ-DSO-1003
func (h *Hold) Drop() {
	l, id := h.l, h.id
	if l == nil {
		return // and nothing written: readers may share a frame that holds none
	}
	h.l = nil
	s := l.of
	s.mu.Lock()
	defer s.mu.Unlock()
	k := slices.IndexFunc(l.claims, func(c claim) bool { return c.id == id })
	if k < 0 {
		s.stats.Twice++
		return
	}
	if l.claims = slices.Delete(l.claims, k, k+1); len(l.claims) == 0 {
		l.giveBack()
	}
}

// Memory is the slot's memory: a code and a precision word for each of its
// samples, nil without a hold.
// TRLC-LINKS: REQ-DSO-1003
func (h Hold) Memory() (codes []uint8, words []uint16) {
	if h.l == nil || h.l.mem == nil {
		return nil, nil
	}
	return h.l.mem.codes, h.l.mem.words
}
