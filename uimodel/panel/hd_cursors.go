// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"time"

	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The cursors by hand: Adjust moves one by a pixel a detent, and a finger that
// comes near an edge of a trace puts it on that edge.

// hdSnap is the switch that lets a dragged cursor stand on an edge. It is the
// screen's: no setting, and no step.
const hdSnap = hdOwn + "snap"

const (
	// hdSpinGap is the longest time between two detents of one spin.
	hdSpinGap = 100 * time.Millisecond
	// hdSpinSlow is how many detents of a spin go by single pixels.
	hdSpinSlow = 5
	// hdSpinMost is how many pixels a detent of a long spin goes.
	hdSpinMost = 10
	// hdSnapMost is how many samples are looked at for an edge at the most.
	hdSnapMost = 400_000
	// hdSnapCodes is how high a signal is, at the least, that has edges.
	hdSnapCodes = 6
)

// hdSpin counts the detents of one spin.
type hdSpin struct {
	at time.Time
	n  int
}

// pixels is how far n more detents go.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-408
func (s *hdSpin) pixels(n int, now time.Time) float64 {
	if since := now.Sub(s.at); since < 0 || since > hdSpinGap || (n > 0) != (s.n > 0) {
		s.n = 0
	}
	s.at, s.n = now, s.n+n
	quick := max(s.n, -s.n) - hdSpinSlow
	return float64(n) * float64(clampInt(quick, 1, hdSpinMost))
}

// cursorBy moves the cursor of row r by n detents.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-408
func (h *HD) cursorBy(r *row, n int) error {
	s := &h.scr
	px, k := h.spin.pixels(n, h.c.now()), b2ic(r.id == rowCursB)
	val, lo, hi := 0.0, 0.0, 0.0
	h.with(func(f *hdFill) {
		val = r.val(f.s)
		lo, hi = cursorRange(f.s)
	})
	h.c.mu.Lock()
	volts := h.c.curType == 1
	h.c.mu.Unlock()
	step := (hi - lo) / float64(max(s.frame.Plot.Dy(), 1))
	if !volts {
		if step = s.pixelS(); step <= 0 { // no picture yet
			step = (hi - lo) / float64(max(s.frame.Plot.Dx(), 1))
		}
	}
	h.c.setCursorAt(k, clampF(val+px*step, min(lo, hi), max(lo, hi)))
	return nil
}

// pixelS is how many seconds of the record a column of the plot is.
// TRLC-LINKS: REQ-DSO-405
func (s *hdScreen) pixelS() float64 {
	win := choose(s.state.Zoom, s.zoomed, s.window)
	return (win[1] - win[0]) * s.seconds / float64(max(s.frame.Plot.Dx(), 1))
}

// hdWant is where a finger holds a time cursor, and how near an edge has to be
// for the cursor to stand on it, both in seconds; reach 0: nowhere.
type hdWant struct {
	at, reach float64
}

// hdEdgeAt is the edge that was found for a hdWant.
type hdEdgeAt struct {
	want hdWant
	ok   bool
	at   float64
}

// snapped is where the cursor of a finger at t stands.
// TRLC-LINKS: REQ-DSO-405
func (h *HD) snapped(t float64) float64 {
	h.u.want = hdWant{}
	if h.u.NoSnap {
		return t
	}
	h.u.want = hdWant{at: t, reach: hdSnapPx * h.scr.pixelS()}
	if e := &h.scr.edge; e.ok && math.Abs(e.at-t) <= h.u.want.reach {
		return e.at
	}
	return t
}

// snapNow sets the dragged cursor again once the picture has told of the edge
// that is near the finger.
// TRLC-LINKS: REQ-DSO-405
func (h *HD) snapNow() {
	d := &h.drag
	if d.id != hdCursorMarks[0] && d.id != hdCursorMarks[1] {
		h.u.want = hdWant{}
		return
	}
	if e := &h.scr.edge; e.want == h.u.want && e.ok && d.edge != e.at {
		d.edge, d.moved = e.at, true
	}
}

// setSnap turns the standing on edges on or off.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func (h *HD) setSnap(on bool) {
	h.u.NoSnap = !on
	h.say(HDChange, "Snap to edges", choose(on, "A finger puts a cursor on an edge", "Cursors go where you put them"))
}

// snapEdge finds the edge nearest to where a finger holds a time cursor: where a
// trace that is on passes half its height. Of two that lie together the selected
// channel's counts.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-405, REQ-DSO-416
func (h *hdFill) snapEdge() {
	w := h.u.want
	e := &h.u.cache.snap
	*e = hdEdgeAt{want: w}
	if w.reach <= 0 || h.f == nil || h.g.sampleS <= 0 || hdReduced(h.f) {
		return
	}
	mid, reach := h.edge()+w.at/h.g.sampleS, w.reach/h.g.sampleS
	best := reach
	for ch := range h.s.nch {
		if !h.s.chDisp[ch] {
			continue
		}
		d := h.channel(ch)
		x, _, ok := h.crossings(ch, d.vals[measIndex(measBase)], d.vals[measIndex("top")])
		if !ok || math.Abs(x.high-x.low) < hdSnapCodes {
			continue
		}
		favour := choose(ch == h.v.Selected, reach/4, 0)
		if at, found := x.nearest(mid, reach); found && math.Abs(at-mid)-favour < best {
			best = math.Abs(at-mid) - favour
			e.ok, e.at = true, (at-h.edge())*h.g.sampleS
		}
	}
}

// nearest is the place nearest to sample mid, within reach, where the trace
// passes half its height.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-414
func (x *hdCrossings) nearest(mid, reach float64) (at float64, ok bool) {
	from, to := int(math.Floor(mid-reach)), int(math.Ceil(mid+reach))
	from, to = clampInt(from, 1, len(x.sig)), clampInt(to+1, 1, len(x.sig))
	if to-from > hdSnapMost {
		return 0, false
	}
	best := reach
	for i := from; i < to; i++ {
		if x.above(i-1, x.mid) == x.above(i, x.mid) {
			continue
		}
		if p := x.cross(i, x.mid).at; math.Abs(p-mid) <= best {
			best, at, ok = math.Abs(p-mid), p, true
		}
	}
	return at, ok
}

// hdCursorsOff is why a row of the cursors cannot be used.
const hdCursorsOff = "Cursors are off"

// hdSnapFill fills the switch: it is for time cursors, which a finger drags.
// TRLC-LINKS: REQ-DSO-412
func hdSnapFill(h *hdFill, ct *touchui.Control) {
	ct.On = b2ic(!h.u.NoSnap)
	switch {
	case !h.s.curOn:
		ct.Off = hdCursorsOff
	case h.s.curType == 1:
		ct.Off = "For time cursors"
	}
}

// hdScreens reports whether row is a switch of the screen itself, which has no
// setting behind it and makes no step.
// TRLC-LINKS: REQ-DSO-412, REQ-DSO-418
func hdScreens(row string) bool { return row == hdFocus || row == hdLock || row == hdSnap }

// cursorsFollow puts the volts cursors on the selected channel, whose ruler is
// beside the plot; shown: it is on. They keep their places on the screen and
// read that channel's volts there. It is no step: Undo of one that moved them
// brings back its channel with its volts, and they follow again.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-403, REQ-DSO-407
func (h *HD) cursorsFollow(shown bool) {
	c := h.c
	c.mu.Lock()
	of := c.curVCh
	c.mu.Unlock()
	if !shown || of == h.u.Selected || h.drag.id == hdCursorMarks[0] || h.drag.id == hdCursorMarks[1] {
		return
	}
	s := c.snapLent()
	defer s.release()
	c.mu.Lock()
	c.cursorVoltChLocked(s, h.u.Selected)
	c.mu.Unlock()
}

// extraCursors is the cursors' cell: their difference, and where each stands.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) extraCursors(x *touchui.Extra) {
	s := h.s
	x.ID, x.Badge, x.Title, x.Colour = hdDrawCursors, hdCursorNames[s.curSel&1], "B − A", hdCursorInk
	unit := hdUnitS
	a, b := cursorTimes(s)
	if s.curType == 1 {
		a, b = cursorVolts(s, s.curVCh)
		ch := s.chOf(s.curVCh)
		unit, x.Title, x.Badge, x.Colour = hdUnitV, join("B − A, CH", hdBadges[ch]), hdBadges[ch], hdChanTokens[ch]
	}
	x.Values[0] = touchui.Labelled{Value: h.difference(choose(s.curType == 1, "cursors.level", "cursors.time"), b-a, unit, "")}
	if s.curType != 1 {
		why := ""
		if a == b {
			why = "A and B are together"
		}
		x.Values[1] = touchui.Labelled{Label: "1/Δ", Value: h.difference("cursors.rate", 1/math.Abs(b-a), hdUnitHz, why)}
	}
	x.Values[2] = touchui.Labelled{Label: hdCursorNames[0], Value: h.difference("cursors.a", a, unit, "")}
	x.Values[3] = touchui.Labelled{Label: hdCursorNames[1], Value: h.difference("cursors.b", b, unit, "")}
}
