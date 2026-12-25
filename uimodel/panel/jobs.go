// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import "sync"

// jobs are the controller's searches, sweeps, builds and starts under way off
// the panel goroutine. They read frames and drive the engine, so the scope
// ends them (Controller.End) before it lets go of the board.
type jobs struct {
	mu    sync.Mutex
	run   sync.WaitGroup
	ended bool
}

// job runs fn off the panel goroutine; after End it runs nothing and returns
// false.
// TRLC-LINKS: REQ-DSO-135
func (c *Controller) job(fn func()) bool {
	c.jobs.mu.Lock()
	defer c.jobs.mu.Unlock()
	if c.jobs.ended {
		return false
	}
	c.jobs.run.Go(fn)
	return true
}

// work is job for an AUTO or a search for a bus, noted as running before: one
// that does not start is none, or every setting after it would wait for its end
// (makeWay).
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-212
func (c *Controller) work(fn func()) {
	if c.job(fn) {
		return
	}
	c.mu.Lock()
	c.autosetBusy, c.autosetStop, c.ui.busDetecting = false, nil, false
	c.mu.Unlock()
}

// ending reports that the scope stops: a job's waits give up.
// TRLC-LINKS: REQ-DSO-135
func (c *Controller) ending() bool {
	c.jobs.mu.Lock()
	defer c.jobs.mu.Unlock()
	return c.jobs.ended
}

// End ends the jobs under way and starts no more, and latches no more lamps:
// the one thing a job sends the board itself (all else is the owner loop's).
// The channel closes once the jobs have ended and no lamp word is under way.
// The panel goroutine (Run) ends by its own stop.
// TRLC-LINKS: REQ-DSO-135
func (c *Controller) End() <-chan struct{} {
	c.jobs.mu.Lock()
	c.jobs.ended = true
	c.jobs.mu.Unlock()
	c.mu.Lock()
	if c.autosetStop != nil {
		close(c.autosetStop)
		c.autosetStop = nil
	}
	if c.srStop != nil {
		close(c.srStop)
		c.srStop = nil
	}
	if c.srFPGACancel != nil {
		c.srFPGACancel()
	}
	c.mu.Unlock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.jobs.run.Wait()
		c.ledMu.Lock()
		defer c.ledMu.Unlock()
	}()
	return done
}
