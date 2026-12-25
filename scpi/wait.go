package scpi

import (
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
)

const (
	// waitLeast is what WaitCapture allows a capture beside its own length.
	waitLeast = 10 * time.Second
	// waitMost bounds WaitCapture at any timebase: the host's connection
	// serves nothing else meanwhile.
	waitMost = 2 * time.Minute
	// armTime is what a trigger that has just been armed is given, beside
	// one screen, to fire before the scope counts as waiting for it.
	armTime  = 200 * time.Millisecond
	waitPoll = 5 * time.Millisecond
)

// WaitCapture is *OPC? and *WAI (Commons.Wait) for a scope that captures by
// itself: it returns once the newest record was captured with the settings
// as they are now, so that what a host reads next is of them. It does not
// wait for a scope that makes no capture: one stopped, with every channel
// off, or (in NORMAL and SINGLE) waiting for its trigger. The engine serves
// other sessions meanwhile, and the wait is bounded.
// TRLC-LINKS: REQ-DSO-024
func WaitCapture(c *Call) {
	for start := time.Now(); !captureDue(c.e.inst, time.Since(start)); {
		c.Unlocked(func() { time.Sleep(waitPoll) }) // the settings may change meanwhile
	}
}

// captureDue reports that WaitCapture, having waited so long, need not wait
// on.
// TRLC-LINKS: REQ-DSO-024
func captureDue(in Instrument, waited time.Duration) bool {
	s := in.State()
	if s.CaptureGen == 0 || !s.Running || len(s.Request().Channels) == 0 {
		return true
	}
	have := false
	in.WithFrame(func(f *sample.Frame) { have = f != nil && (f.CaptureGen == s.CaptureGen || f.CaptureGen == 0) })
	if have {
		return true
	}
	screen := time.Duration(10 * s.TimeDivS * float64(time.Second))
	if waited > min(waitLeast+2*screen, waitMost) {
		return true
	}
	if s.Sweep == hal.Auto && !s.Single || waited < armTime+screen {
		return false
	}
	// The rule by which the screen and the web page say WAIT: no record for a
	// second, or two and a half screens.
	since := waited
	if p, ok := in.(interface{ SincePublish() time.Duration }); ok {
		since = max(since, p.SincePublish())
	}
	return since > max(time.Second, 5*screen/2)
}
