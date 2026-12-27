// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"context"
	"errors"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// The stopped record: on a board whose readout places its whole stored
// record (hal.ScreenReader with ScreenRequest.Record), a stop shows that
// record read whole, as the SDS1000CML+ does (ADR-RUN-CONTROL-CML-RULES):
// a finished SINGLE shows its live frame and then its full record, a STOP
// lets a capture it lands in that is about to finish do so (forced once
// stopWait has passed without a trigger) and shows that record whole, gives a
// slow one up and leaves the last picture shown (Loop, stopMost), and an
// average stays shown. While stopped, a committed setting shows the held record again
// at it, without reading the board. A board that cannot place its record
// keeps the last live frame shown.
//
// A record longer than the board shows as samples (RawAccess.WholeMost) is
// held as its envelope. It is still in the board's memory: a stretch a
// surface zooms on is read from it as the live detail windows are
// (haldetail.go), and the samples of all of it once, when a lease or the
// filter needs them. Those reads are of the record as it was captured
// (recordAt), whatever was set since, and of that record alone: once the
// board holds another they are refused and what is shown stays.

// stopWait is how long a capture a STOP lands in may still wait for its
// trigger before it is forced: a stop on a triggering signal shows a
// triggered record.
const stopWait = 100 * time.Millisecond

// stoppedRecord is the cycle's stopped record.
type stoppedRecord struct {
	due     bool          // the last live frame's record awaits its whole read
	held    *sample.Frame // the stopped record read whole, shown again at a new setting
	replay  bool          // this pass shows the held record again
	content uint64        // the ContentIDs the cycle has given (newContent)
	stopAt  time.Time     // when a STOP landed in the waiting capture; zero: none
	cond    heldCond      // the held record as read, and the filter its shown copy has (haleres.go)

	at    recordAt   // the last live frame's record and what it was captured under
	whole hal.Window // the whole record's window
	short bool       // held is the record's envelope: its samples are in the board alone
	lost  bool       // the board did not give the samples: not asked again for this record
	tries int        // the reads of this record that failed in a row
	// starved: held is the screen's envelope, for want of memory for the
	// record; it is read once a slot is free (halslots.go)
	starved bool
	views   heldViews // the view windows held was given (heldDetails)
}

// recordAt is a stored record and the committed settings of its capture,
// which its reads are planned with.
type recordAt struct {
	rec  hal.RecordID
	plan hal.Plan
	cur  instrument.State
	gate *Liveness // the qualifying gate it was captured with (HALCycle.gate)
	// checked: its edge trigger was looked for on the record, and noEdge says
	// that no edge was there (placeEdge). The picture of a record says the same
	// each time it is read.
	checked, noEdge bool
	unsettled       bool // the input had not settled when it was captured (hal.CaptureStatus)
}

// heldViews is each surface's view window last read for the held record.
type heldViews [instrument.ViewSurfaces]instrument.ViewWindow

// settings is the record rec under the committed settings.
// TRLC-LINKS: REQ-DSO-008
func (c *HALCycle) settings(rec hal.RecordID) recordAt {
	return recordAt{rec: rec, plan: c.plan, cur: c.cur, gate: c.gate}
}

// atRecord runs fn with the cycle's settings those of the stopped record's
// capture and its reads bound to that record: read again after a setting, it
// has the channels, the trigger and the scales it was captured with. A record
// a session ended on, whose settings the cycle does not know, is read at the
// committed ones.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-1003
func (c *HALCycle) atRecord(fn func()) {
	if c.stopped.at.cur.Channels == nil {
		fn()
		return
	}
	plan, cur, gate := c.plan, c.cur, c.gate
	defer func() { c.plan, c.cur, c.gate, c.from = plan, cur, gate, hal.RecordID{} }()
	c.plan, c.cur, c.gate, c.from = c.stopped.at.plan, c.stopped.at.cur, c.stopped.at.gate, c.stopped.at.rec
	fn()
}

// needsSamples reports that a lease or the filter reads samples, not an
// envelope.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-010
func (c *HALCycle) needsSamples() bool {
	return c.need != (instrument.RecordNeed{}) || c.eresLen > 1
}

// recordReader is the board's readout as a ScreenReader, when it places
// the whole stored record.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-1003
func (c *HALCycle) recordReader() (hal.ScreenReader, bool) {
	sr, ok := c.b.Readout().(hal.ScreenReader)
	return sr, ok
}

// keepsRecords reports that a stop shows the whole stored record in the
// committed state: the board places it and no average is shown.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-012
func (c *HALCycle) keepsRecords() bool {
	_, ok := c.recordReader()
	return ok && c.cur.Mode != hal.Average
}

// stopOnly reports that the wanted state s differs from the committed one
// only by a stopped run: the commit is the stop itself.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func (c *HALCycle) stopOnly(s instrument.State) bool {
	if s.Running || !c.cur.Running {
		return false
	}
	s.Running, s.Single = c.cur.Running, c.cur.Single
	return s.Equal(c.cur)
}

// stops reports that the wanted state s stops the run: the capture in flight
// finishes and shows whole. What was set with the stop is committed after it,
// as if set while stopped; the capture given up for it left no record.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func (c *HALCycle) stops(s instrument.State) bool { return !s.Running && c.cur.Running }

// movedUnder reports that a setting, beside the stop itself, may have changed
// under the record placeEdge looks at: the settings it goes by are no longer known
// to be the record's. whole: the record is read whole, a stopped one.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func (c *HALCycle) movedUnder(whole bool) bool {
	if s, gen := c.wanted(); c.stops(s) {
		return !c.stopOnly(s)
	} else if !whole {
		return gen != c.gen
	}
	return c.stopped.at.cur.Channels == nil // else read at its own settings (atRecord)
}

// stoppedPlan is Plan's capture while stopped: the stored record read
// whole when its read is due, the held record again after a setting
// committed while stopped, or with the stop (stopAlone: the commit was the
// stop itself, whose record is shown),
// else none.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func (c *HALCycle) stoppedPlan(committed, stopAlone bool) (Capture, bool) {
	r := &c.stopped
	r.replay = false
	if r.due {
		return Capture{Replay: true, Normal: true, Norm: true}, true
	}
	if r.starved && c.mem.slots.Free() {
		r.starved, r.due = false, true // the memory it waited for is there: read whole
		return Capture{Replay: true, Normal: true, Norm: true}, true
	}
	if committed && !stopAlone && r.held != nil {
		if r.held.Store.Held() && r.cond.length != filterLen(c.eresLen) {
			return Capture{Replay: true, Normal: true, Norm: true}, true // read again (stoppedFrame), to be filtered in its own memory
		}
		r.replay = true
		return Capture{Replay: true, Normal: true, Norm: true}, true
	}
	if r.held != nil && r.short && c.viewsMoved() {
		r.replay = true // a surface zoomed on the held envelope: its stretch is read
		return Capture{Replay: true, Normal: true, Norm: true}, true
	}
	return Capture{}, false
}

// viewsMoved reports a surface that leases another view window than the
// held record was given. A lease that ended moves nothing: the window read
// stays with the record.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021
func (c *HALCycle) viewsMoved() bool {
	for s := range instrument.ViewSurfaces {
		if v, ok := c.inst.ViewLease(s); ok && v != c.stopped.views[s] {
			return true
		}
	}
	return false
}

// livePlan forgets the stopped record and the roll view shown: a capture
// is armed over them.
// TRLC-LINKS: REQ-DSO-008
func (c *HALCycle) livePlan() {
	c.forgetStopped()
	c.roll.shown = false
}

// recordTimes is how long the committed plan's record takes before its trigger
// and after it.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func (c *HALCycle) recordTimes() (pre, fill time.Duration) {
	p := &c.plan
	whole := float64(p.Depth) * p.SampleS
	if !(whole > 0) {
		return 0, 0
	}
	before := min(whole, max(0, p.Request.PretrigFrac*whole+float64(p.Request.PretrigRoom)*p.SampleS))
	return time.Duration(before * float64(time.Second)), time.Duration((whole - before) * float64(time.Second))
}

// watchStop reports a STOP that landed in the waiting capture of a board that
// keeps records: the capture may finish, if it does soon (Finish).
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func (c *HALCycle) watchStop() bool {
	if !c.keepsRecords() && c.settle.tries == 0 || c.inst.HasWork() || c.recordNeed() != c.need || c.replace {
		return false
	}
	s, _ := c.wanted()
	if !c.stops(s) {
		return false
	}
	if c.stopped.stopAt.IsZero() {
		c.stopped.stopAt = time.Now()
	}
	return true
}

// stopForceDue takes the forced trigger that ends a capture a STOP landed
// in once it has waited stopWait.
// TRLC-LINKS: REQ-DSO-011
func (c *HALCycle) stopForceDue() bool {
	r := &c.stopped
	if r.stopAt.IsZero() || time.Since(r.stopAt) < stopWait {
		return false
	}
	r.stopAt = time.Time{}
	return true
}

// stoppedFrame is the frame a stopped pass shows: the held record again,
// with what is needed of it since read from the board where it is held as
// an envelope, or the stored record read whole (held for the next setting).
// false: nothing to show (the read failed; the last frame stays shown).
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-1003
func (c *HALCycle) stoppedFrame(ctx context.Context) (*sample.Frame, Verdict, bool) {
	r := &c.stopped
	if r.replay {
		if r.short {
			release := c.quietRead()
			defer c.quiet.end() // also on a fault in the read
			if !c.needsSamples() || r.lost || !c.heldSamples(ctx) {
				c.heldDetails(ctx)
			}
			release()
		}
		g := *c.reconditioned(r) // a published frame never changes: the copy is numbered anew
		return &g, Verdict{FullRecall: true}, true
	}
	r.due = false
	c.awaitSlot(ctx)
	release := c.quietRead()
	defer c.quiet.end()
	f, ok := c.readWhole(ctx)
	release()
	if !ok {
		if r.tries++; r.tries < stoppedTries {
			r.due = true // the record is in the board: the next pass reads it again
			time.Sleep(c.cfg.IdleWait)
			return nil, Verdict{}, false
		}
		r.tries = 0
		if r.held != nil {
			r.cond.length = filterLen(c.eresLen) // not asked for again
			c.inst.Refused(hal.Refuse("enhanced resolution", "the stopped record is no longer in the acquisition memory: it stays as it is shown"))
		} else {
			c.inst.Refused(hal.Refuse("the stopped record", "the acquisition memory did not give it"))
		}
		return nil, Verdict{}, false
	}
	r.tries = 0
	c.hold(f)
	return r.held, Verdict{FullRecall: true}, true
}

// stoppedTries is how often the stopped record is read before the scope gives it
// up: a board that is short of time or memory for a moment has it still.
const stoppedTries = 3

// hold places and filters the whole record f as read and holds it.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-012
func (c *HALCycle) hold(f *sample.Frame) {
	c.letHeldGo()
	r := &c.stopped
	c.atRecord(func() { c.placeTrigger(f, true, !f.Status.Triggered || f.Status.Forced) })
	f.Status.Unsettled = r.at.unsettled
	stampProbes(f, r.at.cur) // read after the settings of now were committed
	r.cond = heldCond{raw: f}
	if c.eresLen > 1 && f.Store.Held() { // no copy of a long record: the board has it as it was
		c.condition(f)
		r.cond = heldCond{length: filterLen(c.eresLen)}
	} else if c.eresLen > 1 {
		raw := &sample.Frame{}
		raw.CopyFrom(f)
		r.cond = heldCond{raw: raw, length: c.eresLen}
		c.condition(f)
	}
	if f.ContentID == 0 {
		f.ContentID = r.newContent()
	}
	f.Lasting = true // read into storage of its own, shown again as it is
	r.held = f
}

// forgetStopped forgets the stopped record and gives its memory back. Nothing
// else writes over c.stopped: the record's only hold would go with it.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-295
func (c *HALCycle) forgetStopped() {
	c.letHeldGo()
	c.stopped = stoppedRecord{content: c.stopped.content}
}

// recordOverrun tells the stopped record that a session has the acquisition
// memory now: a read of it that is due would find the session's words, not the
// record, so none is made, and what is held of it stays as it is shown.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-018
func (c *HALCycle) recordOverrun() {
	r := &c.stopped
	r.due, r.starved, r.tries, r.lost = false, false, 0, true
}

// letHeldGo ends the cycle's hold on the stopped record's memory: the frame
// shown and the one as read, which may be one.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-295
func (c *HALCycle) letHeldGo() {
	r := &c.stopped
	if r.cond.raw != nil {
		r.cond.raw.Store.Drop()
	}
	if r.held != nil {
		r.held.Store.Drop()
	}
}

// readWhole reads the board's whole stored record of every enabled
// channel into one frame: as the board shows it, its samples where they are
// needed, and with an envelope's detail windows.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-1003
func (c *HALCycle) readWhole(ctx context.Context) (f *sample.Frame, ok bool) {
	sr, _ := c.recordReader()
	w, err := sr.ScreenWindow(hal.ScreenRequest{Record: true})
	if err != nil {
		c.cfg.Logf("stopped record: %v", err)
		return nil, false
	}
	r := &c.stopped
	r.whole, r.short = w, c.reduces() && w.Want == sample.PeakPairs && w.Points > 0
	if r.short && c.needsSamples() {
		if f, ok := c.readSamples(ctx); ok {
			return f, true
		}
	}
	pos := c.posFrac() // the screen's of now, for a picture that is the screen alone
	c.atRecord(func() {
		if f, err = c.read(ctx, w); errors.Is(err, errNoSlot) {
			f, err = c.starvedFrame(ctx, pos)
			r.short = false
		}
		if err != nil {
			c.cfg.Logf("stopped record: %v", err)
			return
		}
		if ok = true; !r.short {
			return
		}
		for s := range r.views {
			r.views[s], _ = c.inst.ViewLease(s)
		}
		c.edges = edgeCarry{read: c.edges.read} // this record's own
		c.moments.next = time.Time{}
		c.details(ctx, f, w, f.Status.Triggered && !f.Status.Forced)
	})
	return f, ok
}

// samplesWindow is the window of the stopped record's samples: all of
// them, or, of a record as long as the most the board hands the CPU in a
// window (RawAccess.MaxDepth) or longer, those a live picture of it gets.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-1003
func (c *HALCycle) samplesWindow() (hal.Window, error) {
	w := c.stopped.whole
	if most := c.b.Profile().RawAccess.MaxDepth; most > 0 && w.Span >= int64(most) {
		sr, _ := c.recordReader()
		return sr.ScreenWindow(hal.ScreenRequest{PosFrac: c.posFrac()})
	}
	w.Points, w.Want = int(w.Span), c.wordContent()
	return w, nil
}

// readSamples reads the samples of the stopped record a board shows as an
// envelope; false, for good, when the board does not give them.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-1003
func (c *HALCycle) readSamples(ctx context.Context) (f *sample.Frame, ok bool) {
	r := &c.stopped
	c.atRecord(func() {
		w, err := c.samplesWindow()
		if err == nil {
			f, err = c.read(ctx, w)
		}
		if err != nil {
			c.cfg.Logf("stopped record's samples: %v", err)
			return
		}
		ok = true
	})
	if !ok {
		r.lost = true
		return nil, false
	}
	r.short = false
	f.ContentID = r.newContent() // not the envelope's: what was worked out from that is not theirs
	return f, true
}

// heldSamples puts the samples of the record held as an envelope in its
// place, as it was scaled.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-1003
func (c *HALCycle) heldSamples(ctx context.Context) bool {
	was := c.stopped.held
	f, ok := c.readSamples(ctx)
	if !ok {
		return false
	}
	scaledAs(f, was)
	c.hold(f)
	return true
}

// heldDetails gives the held envelope the view windows leased now: one
// that moved is read from the stored record, the others and the edge
// windows stay. The frame held so far was published and never changes.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021
func (c *HALCycle) heldDetails(ctx context.Context) {
	r := &c.stopped
	if !c.viewsMoved() {
		return
	}
	g := *r.held
	g.Details, g.NoView = nil, false
	moved := [instrument.ViewSurfaces]bool{}
	for s := range instrument.ViewSurfaces {
		v, ok := c.inst.ViewLease(s)
		if !ok || v == r.views[s] {
			continue
		}
		moved[s], r.views[s] = true, v
		c.atRecord(func() { c.viewWindow(ctx, &g, sample.RoleView(s), v, c.moveOf(&g), true) })
	}
	for _, d := range g.Details {
		scaledAs(d.Frame, r.held)
	}
	for _, d := range r.held.Details {
		stays := true
		for s, m := range moved {
			stays = stays && (!m || d.Role != sample.RoleView(s))
		}
		if stays {
			g.Details = append(g.Details, d)
		}
	}
	r.held, r.cond.raw = &g, &g
}

// scaledAs gives frame f, read later from the record of, that record's
// scales: a board states the scale of its front end as it is set now.
// TRLC-LINKS: REQ-DSO-008
func scaledAs(f, of *sample.Frame) {
	for i := range f.Traces {
		for k := range of.Traces {
			if of.Traces[k].Ch == f.Traces[i].Ch {
				f.Traces[i].Scale, f.Traces[i].CodesPerDiv = of.Traces[k].Scale, of.Traces[k].CodesPerDiv
			}
		}
	}
}

// cycleContent marks the ContentIDs the cycle gives, apart from a board's.
const cycleContent = 1 << 63

// newContent is a ContentID the cycle gives a record it read whole or
// filtered again: never one a board gave.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-012
func (r *stoppedRecord) newContent() uint64 {
	r.content++
	return cycleContent | r.content
}
