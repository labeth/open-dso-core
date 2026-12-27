// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"context"
	"errors"
	"runtime"
	"time"

	"github.com/labeth/open-dso-core/faults"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
)

// The long records' memory. On a board with little of it (Budget.RecordSlots)
// a long record lies in one of a few slots made once (sample.Slots), and the
// board asks for one as it reads (ReadRequest.Store). With every slot held a
// live picture is the envelope; a stop waits slotWait, then shows the screen's
// envelope, says who holds the memory, and reads the record once a slot is
// free.

const (
	// slotMin is the samples, over all channels, a frame of which gets memory
	// of its own: above every envelope, below every long record.
	slotMin = 1 << 17
	// slotWait is how long a stop waits for a slot: a bus search's look at a
	// record or a page's transfer ends within it on most records.
	slotWait = 2 * time.Second
	// slotCollect is the wait after which the garbage is collected once: a
	// slot someone forgot to give back is free again then (sample.Slots).
	slotCollect = 300 * time.Millisecond
	// slotLook is the wait between two looks.
	slotLook = 10 * time.Millisecond
)

// errNoSlot is a long read with every slot held.
var errNoSlot = errors.New("every long record's memory is in use")

// recordMem is the cycle's part in the long records' memory.
type recordMem struct {
	slots *sample.Slots
	store func(samples int) (sample.Hold, error) // take, bound once; nil: no slots
	shown sample.Hold                            // the live frame of this pass
}

// open makes the slots budget b names.
// TRLC-LINKS: REQ-DSO-295, REQ-DSO-1003
func (m *recordMem) open(b hal.Budget, logf func(string, ...any)) {
	m.slots = sample.NewSlots(b.RecordSlots, b.RecordSlot)
	m.slots.OnLost(func(who string) { logf("engine: a long record's memory was not given back by %s", who) })
	if b.RecordSlots > 0 {
		m.store = m.take
	}
}

// take is the memory for a frame of so many samples: none (the board's own)
// for a short one or one no slot fits.
// TRLC-LINKS: REQ-DSO-295, REQ-DSO-1003
func (m *recordMem) take(samples int) (sample.Hold, error) {
	if samples <= slotMin || samples > m.slots.Size() {
		return sample.Hold{}, nil
	}
	h, ok := m.slots.Take()
	if !ok {
		return h, errNoSlot
	}
	return h, nil
}

// live makes f the frame this pass holds, and lets the last pass's go.
// TRLC-LINKS: REQ-DSO-295, REQ-DSO-1003
func (m *recordMem) live(f *sample.Frame) {
	m.shown.Drop()
	if f != nil {
		m.shown = f.Store
	}
}

// Slots is the long records' memory, for its counts. ANY.
// TRLC-LINKS: REQ-DSO-295
func (c *HALCycle) Slots() *sample.Slots { return c.mem.slots }

// awaitSlot waits, slotWait at most, until a slot is free for the stored
// record. The quiet lock is not held meanwhile: who has the slots may need it
// to be done with them.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-295
func (c *HALCycle) awaitSlot(ctx context.Context) {
	if c.mem.store == nil {
		return
	}
	sr, _ := c.recordReader()
	if w, err := sr.ScreenWindow(hal.ScreenRequest{Record: true}); err != nil || w.Span <= slotMin/2 {
		return
	}
	from, collected := time.Now(), false
	for end := from.Add(slotWait); !c.mem.slots.Free() && time.Now().Before(end) && ctx.Err() == nil; {
		if !collected && time.Since(from) >= slotCollect {
			collected = true
			faults.Keeper{Logf: c.cfg.Logf}.Go("the collection of memory", runtime.GC) // beside the wait, which keeps the heartbeat
		}
		select {
		case <-c.mem.slots.Freed():
		case <-time.After(slotLook):
		case <-ctx.Done():
		}
		c.reading()
	}
}

// starvedFrame is the stopped record's screen as the envelope a live picture
// of it gets, the trigger at pos across it, for want of memory for its samples;
// it is said why.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-295, REQ-DSO-1001
func (c *HALCycle) starvedFrame(ctx context.Context, pos float64) (*sample.Frame, error) {
	sr, _ := c.recordReader()
	w, err := sr.ScreenWindow(hal.ScreenRequest{PosFrac: pos, Envelope: true})
	if err != nil {
		return nil, err
	}
	f, err := c.read(ctx, w)
	if err != nil {
		return nil, err
	}
	c.stopped.starved = true
	c.inst.Refused(hal.Refuse("whole record", "its memory is held by "+c.mem.slots.Holders()+"; the screen is shown as its envelope until that ends"))
	return f, nil
}
