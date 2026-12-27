// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// turns counts the frames each of clients gets of a feed in a second.
// TRLC-LINKS: REQ-DSO-163
func turns(t *testing.T, s *Server, feed, clients int) int {
	t.Helper()
	var n atomic.Int64
	end := time.Now().Add(990 * time.Millisecond)
	var wg sync.WaitGroup
	for range clients {
		wg.Go(func() {
			for s.pace.wait(t.Context(), feed, 5*time.Second) > 0 && time.Now().Before(end) {
				n.Add(1)
				time.Sleep(time.Millisecond) // the reply
			}
		})
	}
	wg.Wait()
	return int(n.Load())
}

// The page's picture comes at its pace however many ask; the first after a
// pause at once; a request that may not wait so long, or has gone, waits no
// longer.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-168
func TestFramePace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var s Server
		if n := turns(t, &s, pictureFeed, 1); n != 25 {
			t.Errorf("%d pictures in a second, want 25", n)
		}
		s.SetFramePace(100*time.Millisecond, true)
		time.Sleep(time.Second)
		if n := turns(t, &s, pictureFeed, 3); n != 10 {
			t.Errorf("%d pictures in a second, want 10", n)
		}
		s.SetFramePace(0, true)
		if s.pace.every != FramePace {
			t.Errorf("a pace of %v, want %v at the fastest", s.pace.every, FramePace)
		}

		s.SetFramePace(100*time.Millisecond, true)
		time.Sleep(time.Second)
		t0 := time.Now()
		if left := s.pace.wait(t.Context(), pictureFeed, time.Second); left != time.Second || time.Since(t0) != 0 {
			t.Errorf("the first after a pause waited %v, %v left", time.Since(t0), left)
		}
		if left := s.pace.wait(t.Context(), pictureFeed, 30*time.Millisecond); left != 0 || time.Since(t0) != 30*time.Millisecond {
			t.Errorf("a wait of 30 ms took %v, %v left", time.Since(t0), left)
		}
		gone, cancel := context.WithCancel(t.Context())
		cancel()
		if left := s.pace.wait(gone, pictureFeed, time.Second); left != 0 || time.Since(t0) != 30*time.Millisecond {
			t.Errorf("a request that has gone waited %v", time.Since(t0))
		}
	})
}

// A setting a page sends is seen soon: the picture it waits for comes at half
// the pace, a request already parked included, for as long as the change shows.
// TRLC-LINKS: REQ-DSO-163
func TestAChangeIsShownSoon(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var s Server
		s.SetFramePace(120*time.Millisecond, true)
		send := func(method, path string) {
			s.pace.noteChanges(http.NotFoundHandler()).ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), method, path, nil))
		}
		for _, c := range []struct {
			method, path string
			want         time.Duration
		}{
			{http.MethodPost, "/api/set", 60 * time.Millisecond},
			{http.MethodGet, "/api/set", 120 * time.Millisecond},
			// what a page that hears the sound or decodes the stream sends all the time
			{http.MethodPost, "/api/sound.bin", 120 * time.Millisecond},
			{http.MethodPost, "/api/stream/frames.bin", 120 * time.Millisecond},
			{http.MethodPost, "/api/measure", 120 * time.Millisecond},
		} {
			time.Sleep(time.Second)
			s.pace.wait(t.Context(), pictureFeed, time.Second)
			t0 := time.Now()
			go func() {
				time.Sleep(20 * time.Millisecond)
				send(c.method, c.path)
			}()
			s.pace.wait(t.Context(), pictureFeed, time.Second)
			if d := time.Since(t0); d != c.want {
				t.Errorf("a %s %s 20 ms after a picture: the next after %v, want %v", c.method, c.path, d, c.want)
			}
		}
	})
}

// On a busy core the raw feed keeps to its share of it by what its replies
// cost, and while a tool collects the page's picture steps back; a core with
// time to spare holds neither, and the picture is back once the tool is done.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-168
func TestARawFeedKeepsToItsShare(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var s Server
		var used time.Duration
		reply := func(cost time.Duration) {
			done := s.pace.charge(func() time.Duration { return used })
			used += cost
			done()
		}
		s.pace.collecting()
		reply(7 * time.Millisecond)
		if raw, pic := turns(t, &s, rawFeed, 1), turns(t, &s, pictureFeed, 1); raw != 990 || pic != 25 {
			t.Errorf("a core with time to spare: %d raw frames and %d pictures in a second, want 990 and 25", raw, pic)
		}
		s.SetFramePace(50*time.Millisecond, true)
		if n := turns(t, &s, rawFeed, 2); n != 10 {
			t.Errorf("%d raw frames of 7 ms in a second, want 10 (%v of the core)", n, rawShare)
		}
		reply(time.Second)
		time.Sleep(time.Second)
		if n := turns(t, &s, rawFeed, 1); n != 4 {
			t.Errorf("%d dear raw frames in a second, want 4", n)
		}
		s.pace.collecting()
		if n := turns(t, &s, pictureFeed, 1); n != 5 {
			t.Errorf("%d pictures in a second beside a tool, want 5", n)
		}
		time.Sleep(toolGone)
		if n := turns(t, &s, pictureFeed, 1); n != 20 {
			t.Errorf("%d pictures in a second after the tool, want 20", n)
		}
	})
}

// A thread's clock counts its work, not its waiting.
// TRLC-LINKS: REQ-DSO-163
func TestThreadTime(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("no thread clock")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	from := threadTime()
	time.Sleep(100 * time.Millisecond)
	if d := threadTime() - from; d > 50*time.Millisecond {
		t.Errorf("100 ms of sleep cost %v", d)
	}
	for t0 := time.Now(); threadTime()-from < 5*time.Millisecond; {
		if time.Since(t0) > 20*time.Second {
			t.Fatal("work costs nothing")
		}
	}
}
