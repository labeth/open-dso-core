// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"reflect"
	"time"

	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// A tool that collects whole full-rate records and asks before each (a web
// page's eye, RecordNeed.Turns) gets one for each time it asks. The passes
// between are those of the scope without the tool, their frames marked
// (sample.Frame.Between): on the SDS1000CML+'s one core a record of 10 us/div
// takes several pictures' time to read, copy and draw, and read so in every pass,
// whoever wanted it, the display fell from 38 pictures a second to 8. After a dear
// record the next turn waits, too: the turns take turnShare of the time.
const (
	// turnFree is a record's cost up to which the next turn is due at once:
	// super-resolution's at 1 us/div.
	turnFree = 20 * time.Millisecond
	// turnShare is the turns' share of the time, one in so many parts, and
	// turnMost the longest from one to the next.
	turnShare = 8
	turnMost  = 2 * time.Second
)

// turns is where the tool's turns stand.
type turns struct {
	live bool                  // a tool leases records in turns
	in   bool                  // the need asked for has the tool's in it
	need instrument.RecordNeed // that need
	took time.Time             // when the last turn's record was read
	next time.Time             // no turn before
}

// recordNeed is the need of every lease current now, a tool's only in its turn.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-010
func (c *HALCycle) recordNeed() instrument.RecordNeed {
	others, all, asked := c.inst.RecordNeeds()
	t := &c.turns
	t.need = all
	switch {
	case asked.IsZero():
		*t = turns{}
		return others
	case t.in && t.live:
	default:
		t.live = true
		t.in = !c.running || others == all || !asked.Before(t.took) && !time.Now().Before(t.next)
	}
	if t.in {
		return all
	}
	return others
}

// turnTaken marks f, read and conditioned in cost, as the tool's or as one
// between, and ends the tool's turn, at whatever rate the timebase has its record:
// a tool that lacks the full rate says so. unread: every long record's memory is
// held, so f is a picture in the record's place; the turn stays due.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-010
func (c *HALCycle) turnTaken(f *sample.Frame, cost time.Duration, unread bool) {
	t := &c.turns
	f.Between = t.live && (c.need != t.need || unread && c.running) // the need it was read for
	if !t.live || f.Between || !c.running {
		return
	}
	now := time.Now()
	t.in, t.took, t.next = false, now, now
	if cost > turnFree {
		t.next = now.Add(min(cost*(turnShare-1), turnMost))
	}
}

// turnPlanned takes need without a commit when a turn's begin or end is all
// that changed and the board is asked for the same record: only what is read
// of it differs.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-010
func (c *HALCycle) turnPlanned(s instrument.State, need instrument.RecordNeed) bool {
	if !c.turns.live || !c.running {
		return false
	}
	was, before := c.need, c.request(s)
	c.need = need
	if reflect.DeepEqual(before, c.request(s)) {
		return true
	}
	c.need = was
	return false
}
