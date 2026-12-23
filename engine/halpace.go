// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import "time"

// On a board whose acquisition shares one core with the display
// (Budget.QuietAcquire), as the SDS1000CML+'s does, the owner gives the
// display its share: while the pictures fall behind, the display's governor
// has each capture wait for the display to take the last one's frame, the pace
// (Pacing's display share) at most. The hold is no fixed time, so what a
// picture costs less goes into more captures and pictures;
// and a consumer drawing a picture or serialising a frame holds the quiet
// lock, which the owner takes while it reads the record off the board, so
// their work runs in the loop's dead time. Elsewhere the board paces itself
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

// QuietRLock holds the owner's record reads off while a consumer's work
// runs; QuietRUnlock ends it.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-001
func (c *HALCycle) QuietRLock() { c.quiet.RLock() }

// QuietRUnlock ends a QuietRLock.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-001
func (c *HALCycle) QuietRUnlock() { c.quiet.RUnlock() }

// quietRead takes the quiet lock for a record read on a board that shares
// its core; the function returned lets it go.
// TRLC-LINKS: REQ-DSO-001
func (c *HALCycle) quietRead() func() {
	if !c.quietAcq {
		return func() {}
	}
	c.quiet.Lock()
	return c.quiet.Unlock
}
