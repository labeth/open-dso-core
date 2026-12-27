// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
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
// first (settings.Saver.While). Nor are they once the panel is stuck: they cannot be
// read then, and the last ones seen are kept.
// TRLC-LINKS: REQ-DSO-293
func (c *Controller) SettingsOwn() bool {
	c.jobs.mu.Lock()
	defer c.jobs.mu.Unlock()
	return c.jobs.lent == 0 && !c.Stuck()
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
	for _, l := range c.locks() {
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

// locks are the locks a fault may leave held, which are let go by hand.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135
func (c *Controller) locks() []*sync.Mutex {
	l := []*sync.Mutex{&c.amu, &c.mu}
	if c.snd != nil {
		l = append(l, &c.snd.mu)
	}
	return l
}

// The watch on the panel's locks looks every lockLook. The rule: a lock is never let
// go when the watch waited for that one lock through lockMost looks after it heard of
// a fault, or through lockEver looks with none heard of. A lock may be held long by
// work that goes on: a picture's analysis holds one while it decodes or folds a long
// record, on a processor it shares with the captures. So how long it was held before
// the fault says nothing, nor does the wait for another lock. With no fault heard of
// the watch waits longer than any work takes: a goroutine that waits for its own lock
// as it unwinds tells nobody of its fault. Looks are counted, not time: while the
// program stands still nobody could let go, and it makes no looks.
const (
	lockLook = time.Second
	lockMost = 10
	lockEver = 120
)

// lockWatch is how the locks are watched, and how the faults are counted.
type lockWatch struct {
	look       <-chan time.Time // when it looks
	most, ever int              // looks
	heard      func() uint64
	got        func(locks int) // each time it got one more, with how many it has had; nil: nobody asks
}

// WatchLocks finds a lock of the panel's that is never let go (Stuck), until stop
// closes: one that a fault left held where Fault does not hear of it - a page's
// request, a SCPI session, a goroutine that waits for the lock as it unwinds.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135, REQ-DSO-294
func (c *Controller) WatchLocks(stop <-chan struct{}) {
	t := time.NewTicker(lockLook) // drops the looks nobody was there for
	defer t.Stop()
	c.watchLocks(stop, lockWatch{look: t.C, most: lockMost, ever: lockEver, heard: faultkeeper.Heard})
}

// watchLocks is WatchLocks as w says.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135, REQ-DSO-294
func (c *Controller) watchLocks(stop <-chan struct{}, w lockWatch) {
	for kept := w.heard(); ; {
		select {
		case <-stop:
			return
		case <-w.look:
		}
		before := w.heard() // a fault from here on may be in a lock got already
		locks := c.locks()
		got := make(chan struct{}, len(locks))
		c.keeper().Go("the look at the panel's locks", func() { // waits its turn, so a lock that is only busy comes
			for _, l := range locks {
				func() { l.Lock(); defer l.Unlock() }()
				got <- struct{}{}
			}
		})
		waited, after := 0, 0 // the looks at the lock it waits for now: all, and those after a fault
		for had := 0; had < len(locks); {
			select {
			case <-stop:
				return
			case <-got:
				had++
				waited, after = 0, 0
				if had == len(locks) {
					kept = before
				}
				if w.got != nil {
					w.got(had)
				}
			case <-w.look:
				waited++
				if w.heard() != kept {
					after++
				}
				if after < w.most && waited < w.ever || len(got) > 0 { // got while the look came
					continue
				}
				c.stuck.Store(true)
				c.logf("panel: one of its locks is never let go: the scope starts again")
				return
			}
		}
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

// errFault is why something ended that a fault in the program ended.
var errFault = errors.New("a fault in the scope's program")

// kept is fn's error, or errFault after a fault in it: what waits for the end of
// fn hears of one.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135
func (c *Controller) kept(fn func() error) (err error) {
	defer c.failed(func() {})
	err = errFault // unless fn returns
	return fn()
}

// work is job for an AUTO or a search for a bus, noted as running before: one
// that does not start is none, or every setting after it would wait for its end
// (makeWay). The settings are lent to it until it has ended.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-212, REQ-DSO-293
func (c *Controller) work(fn func()) {
	over := c.lend()
	none := func() {
		c.mu.Lock()
		c.autosetBusy, c.autosetStop, c.ui.busDetecting = false, nil, false
		c.mu.Unlock()
	}
	if !c.job(func() {
		defer over()
		defer c.failed(none)
		fn()
	}) {
		over()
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
// An AUTO or a search for a bus puts the settings back as it does for a key.
// The channel closes once the jobs have ended and no lamp word is under way.
// The panel goroutine (Run) ends by its own stop.
// TRLC-LINKS: REQ-DSO-135
func (c *Controller) End() <-chan struct{} {
	c.jobs.mu.Lock()
	c.jobs.ended = true
	c.jobs.mu.Unlock()
	c.dropSearch()
	if c.Stuck() { // its jobs wait for ever: the scope ends without them
		none := make(chan struct{})
		close(none)
		return none
	}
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
