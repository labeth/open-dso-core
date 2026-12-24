// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"sync"
	"time"
)

// On a board whose acquisition shares one core with the display
// (Budget.QuietAcquire), as the SDS1000CML+'s does, the owner gives the
// display its share: while the pictures fall behind, the display's governor
// has each capture wait for the display to take the last one's frame, the pace
// (Pacing's display share) at most. The hold is no fixed time, so what a
// picture costs less goes into more captures and pictures;
// and a consumer drawing a picture or serialising a frame holds the quiet
// lock, which the owner takes while it reads the record off the board (it
// waits for them quietMost at most), so their work runs in the loop's dead time. Elsewhere the board paces itself
// and nothing waits.

// SetDisplayPace has each live capture wait for the display, up to d from the
// last (0: as fast as the board gives them).
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-008
func (c *HALCycle) SetDisplayPace(d time.Duration) { c.pace.Store(int64(max(d, 0))) }

// DisplayTook says the display begins the picture of frame seq: the capture
// held for it (AwaitDisplay) may start, and fills while the picture is drawn.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-008
func (c *HALCycle) DisplayTook(seq uint64) {
	c.taken.Store(seq)
	select {
	case c.took <- struct{}{}:
	default: // a notice waits already: its reader looks at taken
	}
}

// AwaitDisplay waits until the display has taken the newest published frame
// (true), d at most.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-008
func (c *HALCycle) AwaitDisplay(d time.Duration) bool {
	if c.taken.Load() >= c.seq {
		return true
	}
	t := time.NewTimer(d)
	defer t.Stop()
	for {
		select {
		case <-c.took:
			if c.taken.Load() >= c.seq {
				return true
			}
		case <-t.C:
			return false
		}
	}
}

// quietMost is how long the owner waits for the consumers before it reads its
// record beside them: several pictures' time. The lock spares a record some
// noise (0.2-0.5 mV on the SDS1000CML+), it guards no data; a consumer without
// the core, reading the panel's page back or encoding a long record, held the
// capture loop for seconds.
const quietMost = 250 * time.Millisecond

// quietGate is the quiet lock: any number of consumers, or the owner, who
// waits for them no longer than quietMost. A consumer that comes while the
// owner reads or waits to waits for it, and is let in when it ends, before the
// owner's next read.
type quietGate struct {
	mu      sync.Mutex
	inside  int // consumers at work
	waiting int // consumers waiting for the owner
	owner   bool
	admit   chan struct{} // closed when the owner ends; nil: nobody waits
	clear   chan struct{} // closed when the last consumer leaves; nil: the owner does not wait
}

// enter lets a consumer in.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-001
func (g *quietGate) enter() {
	g.mu.Lock()
	if !g.owner {
		g.inside++
		g.mu.Unlock()
		return
	}
	if g.admit == nil {
		g.admit = make(chan struct{})
	}
	g.waiting++
	admit := g.admit
	g.mu.Unlock()
	<-admit
}

// leave ends a consumer's work.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-001
func (g *quietGate) leave() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.inside--
	if g.inside == 0 && g.clear != nil {
		close(g.clear)
		g.clear = nil
	}
}

// take gives the owner the gate: once the consumers inside have left, or after
// most.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-001
func (g *quietGate) take(most time.Duration) {
	g.mu.Lock()
	g.owner = true
	if g.inside == 0 {
		g.mu.Unlock()
		return
	}
	left := make(chan struct{})
	g.clear = left
	g.mu.Unlock()
	t := time.NewTimer(most)
	defer t.Stop()
	select {
	case <-left:
	case <-t.C:
		g.mu.Lock()
		g.clear = nil
		g.mu.Unlock()
	}
}

// end lets in the consumers that waited for the owner.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-001
func (g *quietGate) end() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.owner = false
	g.inside += g.waiting
	g.waiting = 0
	if g.admit != nil {
		close(g.admit)
		g.admit = nil
	}
}

// QuietRLock holds the owner's record reads off while a consumer's work
// runs, quietMost at most; QuietRUnlock ends it.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-001
func (c *HALCycle) QuietRLock() { c.quiet.enter() }

// QuietRUnlock ends a QuietRLock.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-001
func (c *HALCycle) QuietRUnlock() { c.quiet.leave() }

// quietRead takes the quiet lock for a record read on a board that shares
// its core; the function returned lets it go.
// TRLC-LINKS: REQ-DSO-001
func (c *HALCycle) quietRead() func() {
	if !c.quietAcq {
		return func() {}
	}
	c.quiet.take(quietMost)
	c.Beat()
	return c.quiet.end
}
