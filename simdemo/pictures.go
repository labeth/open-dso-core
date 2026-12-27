package simdemo

import (
	"sync"
	"time"

	"github.com/labeth/open-dso-core/faults"
)

// presentEvery is the least time between two pictures handed to the page:
// the page draws at most this often, and the copy to JS costs the one
// thread the demo has.
const presentEvery = time.Second / 30

// Pictures hands the display's pictures to the page at most each
// presentEvery: of those that come sooner the last is shown when its time has
// come, so the page ends on the display's last picture.
type Pictures struct {
	// Show gives one picture to the page.
	Show func(rgba []byte, w, h int)

	mu   sync.Mutex
	at   time.Time
	last []byte // waits for its time; nil when none does
	buf  []byte // last's memory, kept
	w, h int
}

// Present takes a picture; rgba is the display's own and changes after.
// TRLC-LINKS: REQ-DSO-298
func (p *Pictures) Present(rgba []byte, w, h int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	wait := presentEvery - time.Since(p.at)
	if wait <= 0 && p.last == nil {
		p.at = time.Now()
		p.Show(rgba, w, h)
		return
	}
	first := p.last == nil
	p.buf = append(p.buf[:0], rgba...)
	p.last, p.w, p.h = p.buf, w, h
	if first {
		faults.Keeper{}.After(wait, "the demo's last picture", p.due)
	}
}

// due shows the picture that waited.
// TRLC-LINKS: REQ-DSO-298
func (p *Pictures) due() {
	p.mu.Lock()
	defer p.mu.Unlock()
	last := p.last
	p.at, p.last = time.Now(), nil // first: a fault in Show ends no later picture
	p.Show(last, p.w, p.h)
}
