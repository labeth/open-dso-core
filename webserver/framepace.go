// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"context"
	"runtime"
	"sync"
	"time"
)

// FramePace is the least time between two frames of a feed: 25 a second look
// live in a browser, and each costs a scope the core its own display needs.
const FramePace = time.Second / 25

// What the raw feed may take of a busy core, and what pays for it. A tool the
// user started on the page (super-resolution, the eye, a precision fit)
// collects as fast as the display's pictures allow: rawShare of the core, by
// what its replies cost; the page's picture steps back to toolPicture for it.
const (
	rawShare    = 0.07
	rawSlowest  = 250 * time.Millisecond // however dear a reply was
	toolPicture = 200 * time.Millisecond
	toolGone    = time.Second // a tool that asked for nothing so long is done
)

// The two feeds of /api/frame.bin.
const (
	pictureFeed = iota // the page's picture
	rawFeed            // full records: a tool's, or the page's spectrum
)

// framePace spaces the frames of the two feeds, whoever asks: a request waits
// for its feed's turn, and then gets the newest frame, one the display has too.
type framePace struct {
	mu    sync.Mutex
	every time.Duration // the picture's; 0: FramePace
	busy  bool          // the display needs the core: the raw feed keeps to its share
	cost  time.Duration // of the last raw reply, processor time
	tool  time.Time     // when a tool last asked
	due   [2]time.Time  // when each feed's next turn is
}

// SetFramePace has the page's picture come every d at most, FramePace at the
// fastest, and on a busy core the raw feed keep to its share: the display's
// governor slows a page that takes the display's core.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-168
func (s *Server) SetFramePace(d time.Duration, busy bool) {
	s.pace.mu.Lock()
	defer s.pace.mu.Unlock()
	s.pace.every, s.pace.busy = max(d, FramePace), busy
}

// interval is the time from a feed's turn to its next.
// TRLC-LINKS: REQ-DSO-163
func (p *framePace) interval(feed int, now time.Time) time.Duration {
	switch {
	case feed == rawFeed && !p.busy:
		return 0
	case feed == rawFeed:
		return min(time.Duration(float64(p.cost)/rawShare), rawSlowest)
	case p.busy && now.Sub(p.tool) < toolGone:
		return max(p.every, toolPicture)
	}
	return max(p.every, FramePace)
}

// turn takes the feed's turn when it is due (0), or says how long until then.
// TRLC-LINKS: REQ-DSO-163
func (p *framePace) turn(feed int, now time.Time) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	if left := p.due[feed].Sub(now); left > 0 {
		return left
	}
	p.due[feed] = now.Add(p.interval(feed, now))
	return 0
}

// collecting notes that a tool collects.
// TRLC-LINKS: REQ-DSO-163
func (p *framePace) collecting() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tool = time.Now()
}

// charge starts a raw reply, whose cost by clock, the calling thread's
// processor time, is known when the function returned is called.
// TRLC-LINKS: REQ-DSO-163
func (p *framePace) charge(clock func() time.Duration) func() {
	runtime.LockOSThread()
	from := clock()
	return func() {
		cost := clock() - from
		runtime.UnlockOSThread()
		p.mu.Lock()
		defer p.mu.Unlock()
		p.cost = cost
	}
}

// WithReplyClock has the raw replies' cost read off clock in place of the
// thread's processor time (a simulated core's).
// TRLC-LINKS: REQ-DSO-163
func WithReplyClock(clock func() time.Duration) Option { return func(s *Server) { s.clock = clock } }

// wait parks until the feed's turn, most at most, and is what is left of most.
// TRLC-LINKS: REQ-DSO-163
func (p *framePace) wait(ctx context.Context, feed int, most time.Duration) time.Duration {
	end := time.Now().Add(most)
	for {
		now := time.Now()
		left := p.turn(feed, now)
		if left == 0 {
			return end.Sub(now)
		}
		if most = end.Sub(now); most <= 0 {
			return 0
		}
		t := time.NewTimer(min(left, most))
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return 0
		}
	}
}
