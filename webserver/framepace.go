// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"context"
	"net/http"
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

	// changeShown is how long after a setting sent by a page its picture
	// comes twice as often: the change is seen soon, whatever the pace.
	changeShown = 500 * time.Millisecond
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
	cost  time.Duration // of the raw replies, processor time, smoothed
	tool  time.Time     // when a tool last asked
	set   time.Time     // when a page last sent a setting
	last  [2]time.Time  // when each feed's last turn was
	wake  chan struct{} // closed when a setting is sent; nil: nobody waits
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

// now is the page feed's pace.
// TRLC-LINKS: REQ-DSO-163
func (p *framePace) now() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	return max(p.every, FramePace)
}

// interval is the time from a feed's turn to its next.
// TRLC-LINKS: REQ-DSO-163
func (p *framePace) interval(feed int, now time.Time) time.Duration {
	switch {
	case feed == rawFeed && !p.busy:
		return 0
	case feed == rawFeed:
		return min(time.Duration(float64(p.cost)/rawShare), rawSlowest)
	case now.Sub(p.set) < changeShown:
		return max(p.every/2, FramePace)
	case p.busy && now.Sub(p.tool) < toolGone:
		return max(p.every, toolPicture)
	}
	return max(p.every, FramePace)
}

// turn takes the feed's turn when it is due (0), or says how long until then
// and what is closed when that may have changed.
// TRLC-LINKS: REQ-DSO-163
func (p *framePace) turn(feed int, now time.Time) (time.Duration, <-chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if left := p.last[feed].Add(p.interval(feed, now)).Sub(now); left > 0 {
		if p.wake == nil {
			p.wake = make(chan struct{})
		}
		return left, p.wake
	}
	p.last[feed] = now
	return 0, nil
}

// changed notes that a page sent a setting, whose picture it waits for.
// TRLC-LINKS: REQ-DSO-163
func (p *framePace) changed() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.set = time.Now()
	if p.wake != nil {
		close(p.wake)
		p.wake = nil
	}
}

// polls are the requests a page sends by POST all the time: no settings.
// A stack sent to be measured sets nothing either.
var polls = map[string]bool{"/api/sound.bin": true, "/api/stream/frames.bin": true, "/api/measure": true}

// noteChanges is h, each POST carried out noted as a page's setting, a poll's
// apart.
// TRLC-LINKS: REQ-DSO-163
func (p *framePace) noteChanges(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		if r.Method == http.MethodPost && !polls[r.URL.Path] {
			p.changed() // carried out: the next frames show it
		}
	})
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
		if p.cost > 0 { // one reply's varies twofold
			cost = (p.cost + cost) / 2
		}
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
		left, wake := p.turn(feed, now)
		if left == 0 {
			return end.Sub(now)
		}
		if most = end.Sub(now); most <= 0 {
			return 0
		}
		t := time.NewTimer(min(left, most))
		select {
		case <-t.C:
		case <-wake:
			t.Stop()
		case <-ctx.Done():
			t.Stop()
			return 0
		}
	}
}
