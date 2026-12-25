// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"context"
	"sync"
	"time"
)

// FramePace is the least time between two frames of a feed: 25 a second look
// live in a browser, and each costs a scope the core its own display needs.
const FramePace = time.Second / 25

// framePace spaces the frames of the two feeds, a page's picture and a tool's
// raw one, whoever asks: a request waits for its feed's turn, and then gets
// the newest frame, one the display has too.
type framePace struct {
	mu    sync.Mutex
	every time.Duration // 0: FramePace
	due   [2]time.Time  // when the picture's and the raw feed's next turn is
}

// SetFramePace has each feed of /api/frame.bin give a frame every d at most,
// FramePace at the fastest: the display's governor slows a page that takes the
// display's core.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-168
func (s *Server) SetFramePace(d time.Duration) {
	s.pace.mu.Lock()
	defer s.pace.mu.Unlock()
	s.pace.every = max(d, FramePace)
}

// turn takes the feed's turn when it is due (0), or says how long until then.
// TRLC-LINKS: REQ-DSO-163
func (p *framePace) turn(feed int, now time.Time) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	if left := p.due[feed].Sub(now); left > 0 {
		return left
	}
	p.due[feed] = now.Add(max(p.every, FramePace))
	return 0
}

// wait parks until the picture's or the raw feed's turn, most at most, and is
// what is left of most.
// TRLC-LINKS: REQ-DSO-163
func (p *framePace) wait(ctx context.Context, raw bool, most time.Duration) time.Duration {
	feed := 0
	if raw {
		feed = 1
	}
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
