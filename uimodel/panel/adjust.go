// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"time"

	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The Adjust knob's jobs outside a menu (REQ-DSO-213). Horizontal Position
// has one job and its push one: the trigger position, and back to the
// centre. A view that tunes two things gives both to Adjust, whose push
// switches between them: cursor A and B, the largest peaks and the fine
// marker, the eye's threshold and its sample point, what stops a stream and
// its transcript. The tool line names the job Adjust has and the one its
// push gives it.

// adjustJobs are Adjust's two jobs in the view shown; second is "" where its
// push does something else (or nothing).
// TRLC-LINKS: REQ-DSO-213
func adjustJobs(s *sv) (first, second string) {
	switch s.ui.ws {
	case wsview.Bus:
		switch {
		case s.ui.busEye:
			return "threshold", "sample point"
		case s.ui.busStream && streamOn(s):
			return "stops " + [3]string{"by hand", "on value", "on error"}[mod3(s.decTrig)], "transcript"
		}
	case wsview.Spectrum:
		if s.viewMode == viewFFT || s.viewMode == viewSpectrogram {
			return "peak", "fine marker"
		}
	case wsview.Scope, wsview.Measure:
		if s.curOn {
			return "cursor A", "cursor B"
		}
	case wsview.Compare: // Adjust picks a row, its push runs it
	}
	return "", ""
}

// onSecond reports whether Adjust has its second job now.
// TRLC-LINKS: REQ-DSO-213
func onSecond(s *sv) bool {
	if s.ui.ws == wsview.Scope || s.ui.ws == wsview.Measure {
		return s.curOn && s.curSel == 1
	}
	return s.ui.adj2
}

// adjustSegs are the tool line's Adjust and push entries of a view with two
// Adjust jobs.
// TRLC-LINKS: REQ-DSO-213
func adjustSegs(s *sv) []wsview.Seg {
	now, next := adjustJobs(s)
	if onSecond(s) {
		now, next = next, now
	}
	return []wsview.Seg{{Key: ctlAdjust, Job: now}, {Key: ctlPush, Job: next}}
}

// adjustJobToggle is the Adjust push in a view with two Adjust jobs: the
// other one. In BUS Packets, where the push picks bytes, the view list's F5
// is the switch between every packet and the matches.
// TRLC-LINKS: REQ-DSO-213, REQ-DSO-214, REQ-DSO-217
func (c *Controller) adjustJobToggle() {
	s := c.snap()
	first, second := adjustJobs(s)
	how := "push"
	if busPackets(&s.ui) {
		first, second, how = "each packet", "packets with the match", c.viewActHow(s)
	}
	on := !onSecond(s)
	c.mu.Lock()
	if s.ui.ws == wsview.Scope || s.ui.ws == wsview.Measure {
		c.curSel = b2ic(on)
	} else {
		c.ui.adj2 = on
	}
	c.mu.Unlock()
	if s.ui.ws == wsview.Bus && s.ui.busStream {
		c.streamScrollJob(on)
	}
	now, other := first, second
	if on {
		now, other = second, first
	}
	c.toast("Adjust: "+now+"  ("+how+": "+other+")", 1400*time.Millisecond)
}

// viewActHow names the way to the view's own action (viewAction): the view
// list's F5.
// TRLC-LINKS: REQ-DSO-213
func (c *Controller) viewActHow(s *sv) string {
	return wsKeys[s.ui.ws] + " again, F5"
}

// curFineGap is the pause before a cursor detent that makes it a fine one:
// a knob turned click by click places the cursor to a pixel, a quick turn
// crosses the screen.
const curFineGap = 150 * time.Millisecond

// Cursor steps as shares of the screen.
const (
	curFineStep = 0.001
	curStep     = 0.01
)

// cursorTurn moves the active cursor by a knob turn of n detents: single
// slow ones a thousandth of the screen, quick ones a hundredth.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-213
func (c *Controller) cursorTurn(dir, n int) {
	now := c.now()
	c.mu.Lock()
	k, step := c.curSel, curStep
	if n <= 1 && now.Sub(c.ui.curTurnT) >= curFineGap {
		step = curFineStep
	}
	c.ui.curTurnT = now
	c.mu.Unlock()
	c.moveCursor(k, step*float64(dir*max(n, 1)))
}

// measListLong reports that MEASURE's statistics have more readouts than
// rows: Adjust brings the others.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-213
func measListLong(s *sv) bool {
	return s.ui.ws == wsview.Measure && !s.ui.measAll && !s.ui.touch && len(s.meas) > wsview.MeasRows
}

// measListJob reports that Adjust scrolls MEASURE's readouts: with the cursors
// off, and with them on as its third job.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-213
func measListJob(s *sv) bool { return measListLong(s) && (!s.curOn || s.ui.adj2) }

// measFirst is the first of n readouts the statistics show.
// TRLC-LINKS: REQ-DSO-217
func measFirst(s *sv, n int) int { return clampInt(s.ui.measTop, 0, max(n-wsview.MeasRows, 0)) }

// measListTurn scrolls MEASURE's readouts n rows on.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-213
func (c *Controller) measListTurn(n int) {
	s := c.snap()
	top := clampInt(measFirst(s, len(s.meas))+n, 0, max(len(s.meas)-wsview.MeasRows, 0))
	c.mu.Lock()
	c.ui.measTop = top
	c.mu.Unlock()
}

// measJobs are Adjust's three jobs in MEASURE with the cursors on and more
// readouts than rows, in its push's order.
var measJobs = [3]string{"cursor A", "cursor B", "readouts"}

// measJobAt is the one of measJobs that Adjust has now.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-213
func measJobAt(s *sv) int {
	if s.ui.adj2 {
		return 2
	}
	return s.curSel & 1
}

// measSegs are the tool line's Adjust and push entries in MEASURE.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-213
func measSegs(s *sv) []wsview.Seg {
	long := measListLong(s)
	switch {
	case s.curOn && long:
		k := measJobAt(s)
		return []wsview.Seg{{Key: ctlAdjust, Job: measJobs[k]}, {Key: ctlPush, Job: measJobs[(k+1)%3]}}
	case s.curOn:
		return adjustSegs(s)
	}
	return []wsview.Seg{{Key: ctlAdjust, Job: choose(long, measJobs[2], jobNone)}, {Key: ctlPush, Job: "time cursors"}}
}

// cursorPush is the Adjust push where Adjust moves cursors: the other
// cursor, or MEASURE's readouts while they are more than its rows; with the
// cursors off (MEASURE) it turns the time cursors on.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-213
func (c *Controller) cursorPush() {
	s := c.snap()
	switch {
	case s.curOn && measListLong(s):
		k := (measJobAt(s) + 1) % 3
		c.mu.Lock()
		if c.ui.adj2 = k == 2; k < 2 {
			c.curSel = k
		}
		c.mu.Unlock()
		c.toast("Adjust: "+measJobs[k]+"  (push: "+measJobs[(k+1)%3]+")", 1400*time.Millisecond)
		return
	case s.curOn:
		c.adjustJobToggle()
		return
	}
	c.setCursorMode(1)
	c.mu.Lock()
	c.curSel = 0
	c.mu.Unlock()
	c.toast("Time cursors on. Adjust: cursor A  (push: cursor B; Cursors key: Volts, Off)", 2500*time.Millisecond)
}

// trigCentre is the Horizontal Position push, everywhere and always: the
// trigger (and a zoom window, BUS's packet list, a SOUND take) back to the
// centre.
// TRLC-LINKS: REQ-DSO-213
func (c *Controller) trigCentre() {
	s := c.snap()
	if !s.ui.menuUp(s.now) {
		if s.ui.ws == wsview.Spectrum && s.viewMode == viewSound {
			if msg := c.snd.takeToTrigger(); msg != "" {
				c.toast(msg, 900*time.Millisecond)
				return
			}
		}
		if busPackets(&s.ui) {
			c.busToTrigger(s)
		}
	}
	_ = c.centreTrigger() // cannot fail
	c.toast("Trigger to centre", 900*time.Millisecond)
}
