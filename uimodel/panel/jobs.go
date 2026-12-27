// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"sync"
	"time"

	faultkeeper "github.com/labeth/open-dso-core/faults" // so named beside a test helper
)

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
	c.keeper().GoIn(&c.jobs.run, "the panel's work", fn)
	return true
}

// faultLock is how long a goroutine that failed waits for the panel's lock.
const faultLock = 5 * time.Second

// keeper starts what runs beside the panel: a fault in it is said on the
// screen, and the scope goes on.
// TRLC-LINKS: REQ-DSO-1101
func (c *Controller) keeper() faultkeeper.Keeper {
	return faultkeeper.Keeper{Logf: c.logf, Shown: c.Fault}
}

// Fault says on the screen that something of the program failed. One that
// failed with a lock of the panel's held leaves the panel standing still:
// Stuck then has the scope started again.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135
func (c *Controller) Fault() {
	locks := []*sync.Mutex{&c.amu, &c.mu}
	if c.snd != nil {
		locks = append(locks, &c.snd.mu)
	}
	for _, l := range locks {
		for end := time.Now().Add(faultLock); !l.TryLock(); time.Sleep(leaveLook) {
			if time.Now().After(end) {
				c.stuck.Store(true)
				c.logf("panel: a fault left it locked: the scope starts again")
				return
			}
		}
		if l == &c.mu {
			c.toastLocked("A fault in the scope's program ended this", 5*time.Second)
		}
		l.Unlock()
	}
}

// Stuck reports a panel that a fault left locked for good.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-294
func (c *Controller) Stuck() bool { return c.stuck.Load() }

// failed, deferred, keeps a fault as keeper does, and then puts right what waits
// for the goroutine.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135
func (c *Controller) failed(then func()) {
	r := recover()
	if r == nil {
		return
	}
	c.keeper().Note("the panel", r)
	if !c.Stuck() {
		then()
	}
}

// work is job for an AUTO or a search for a bus, noted as running before: one
// that does not start is none, or every setting after it would wait for its end
// (makeWay).
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-212
func (c *Controller) work(fn func()) {
	none := func() {
		c.mu.Lock()
		c.autosetBusy, c.autosetStop, c.ui.busDetecting = false, nil, false
		c.mu.Unlock()
	}
	if !c.job(func() {
		defer c.failed(none)
		fn()
	}) {
		none()
	}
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
	c.keeper().Go("the wait for the panel's work", func() {
		defer close(done)
		c.jobs.run.Wait()
		c.ledMu.Lock()
		defer c.ledMu.Unlock()
	})
	return done
}
