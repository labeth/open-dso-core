// ENGMODEL-OWNER-UNIT: FU-DSO-SIMDEMO

package simdemo

import (
	"image"
	"sync"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/uimodel/gesture"
)

// fingers are the bench page's fingers with the times they had on the page, as
// a touch screen's driver gives them (gesture.Source): a picture that takes
// long makes no hold of a tap.
type fingers struct {
	mu   sync.Mutex
	q    []gesture.Contact
	last time.Time
	wake chan struct{}
}

// TRLC-LINKS: REQ-DSO-298, REQ-DSO-405
func newFingers() *fingers { return &fingers{wake: make(chan struct{}, 1)} }

// put adds a report of the bench's; each is later than the one before, since a
// touch screen reports no two at one time of one finger.
// TRLC-LINKS: REQ-DSO-298, REQ-DSO-405
func (f *fingers) put(ev hal.InputEvent, at time.Time) {
	f.mu.Lock()
	if !at.After(f.last) {
		at = f.last.Add(time.Microsecond)
	}
	f.last = at
	f.q = append(f.q, gesture.Contact{
		ID: ev.Contact, At: image.Pt(ev.TouchX, ev.TouchY), Down: ev.Down, Began: ev.Down && ev.Gesture != hal.TouchMove, T: at,
	})
	f.mu.Unlock()
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

// Wake implements gesture.Source.
// TRLC-LINKS: REQ-DSO-298, REQ-DSO-405
func (f *fingers) Wake() <-chan struct{} { return f.wake }

// Take implements gesture.Source; none is ever lost.
// TRLC-LINKS: REQ-DSO-298, REQ-DSO-405
func (f *fingers) Take(dst []gesture.Contact) (int, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := copy(dst, f.q)
	f.q = f.q[n:]
	return n, false
}
