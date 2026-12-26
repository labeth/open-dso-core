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
	lent  int // activities under way that have the scope on settings of their own (lend)
}

// lend notes an activity that has the scope on settings of its own, until the
// returned function is called: once it has put them back, or has made them the
// user's. Whatever steps a setting to look at the signal goes through here;
// work does it for an AUTO and a search for a bus.
// TRLC-LINKS: REQ-DSO-293, REQ-DSO-137
func (c *Controller) lend() (over func()) {
	c.jobs.mu.Lock()
	c.jobs.lent++
	c.jobs.mu.Unlock()
	return sync.OnceFunc(func() {
		c.jobs.mu.Lock()
		c.jobs.lent--
		c.jobs.mu.Unlock()
	})
}

// SettingsOwn reports whether the scope's settings are the user's own now: no
// activity has it on settings of its own (lend). What keeps the setup asks this
// first (settings.Saver.While).
// TRLC-LINKS: REQ-DSO-293
func (c *Controller) SettingsOwn() bool {
	c.jobs.mu.Lock()
	defer c.jobs.mu.Unlock()
	return c.jobs.lent == 0
}

// job runs fn off the panel goroutine; after End it runs nothing and returns
// false. One that steps the scope's settings to put them back is work's.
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
// (makeWay). The settings are lent to it until it has ended.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-212, REQ-DSO-293
func (c *Controller) work(fn func()) {
	over := c.lend()
	if c.job(func() {
		defer over()
		fn()
	}) {
		return
	}
	over()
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
// An AUTO or a search for a bus puts the settings back as it does for a key.
// The channel closes once the jobs have ended and no lamp word is under way.
// The panel goroutine (Run) ends by its own stop.
// TRLC-LINKS: REQ-DSO-135
func (c *Controller) End() <-chan struct{} {
	c.jobs.mu.Lock()
	c.jobs.ended = true
	c.jobs.mu.Unlock()
	c.dropSearch()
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
