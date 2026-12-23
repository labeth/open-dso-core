// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import "testing"

// ReadState reads the controller's state as HDView does, and lets it go: what
// that allocates is not the view's.
// TRLC-LINKS: REQ-DSO-416
func (c *Controller) ReadState() { c.snapLent().release() }

// LeastAllocs is what f allocates each time it runs: the least of a few
// counts. The count is of the whole process, so another test's goroutine or a
// pool that a collection emptied may add to one; f's own is in all.
// TRLC-LINKS: REQ-DSO-416
func LeastAllocs(f func()) float64 {
	least := testing.AllocsPerRun(10, f)
	for range 4 {
		if least == 0 {
			break
		}
		least = min(least, testing.AllocsPerRun(10, f))
	}
	return least
}
