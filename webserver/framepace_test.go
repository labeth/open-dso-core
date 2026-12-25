// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// A feed gives a frame every pace however many ask, the raw feed beside the
// picture's; the first after a pause comes at once, and a request that may not
// wait so long, or has gone, waits no longer.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-168
func TestFramePace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var s Server
		count := func(raw bool, clients int) *int {
			n := new(int)
			for range clients {
				go func() {
					for end := time.Now().Add(990 * time.Millisecond); ; {
						if s.pace.wait(t.Context(), raw, time.Second) <= 0 || time.Now().After(end) {
							return
						}
						*n++
					}
				}()
			}
			return n
		}
		one := count(false, 1)
		raw := count(true, 3)
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if *one != 25 || *raw != 25 {
			t.Errorf("%d pictures and %d raw frames in a second, want 25 each", *one, *raw)
		}
		s.SetFramePace(100 * time.Millisecond)
		slow := count(false, 1)
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if *slow != 10 {
			t.Errorf("%d pictures in a second, want 10", *slow)
		}
		s.SetFramePace(0)
		if s.pace.every != FramePace {
			t.Errorf("a pace of %v, want %v at the fastest", s.pace.every, FramePace)
		}

		s.SetFramePace(100 * time.Millisecond)
		t0 := time.Now()
		if left := s.pace.wait(t.Context(), false, time.Second); left != time.Second || time.Since(t0) != 0 {
			t.Errorf("the first after a pause waited %v, %v left", time.Since(t0), left)
		}
		if left := s.pace.wait(t.Context(), false, 30*time.Millisecond); left != 0 || time.Since(t0) != 30*time.Millisecond {
			t.Errorf("a wait of 30 ms took %v, %v left", time.Since(t0), left)
		}
		gone, cancel := context.WithCancel(t.Context())
		cancel()
		if left := s.pace.wait(gone, false, time.Second); left != 0 || time.Since(t0) != 30*time.Millisecond {
			t.Errorf("a request that has gone waited %v", time.Since(t0))
		}
	})
}
