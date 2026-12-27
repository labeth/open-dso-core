// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"sync"
	"sync/atomic"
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

// keeper starts what runs beside the panel: a fault in it is said on the
// screen, and the scope goes on.
// TRLC-LINKS: REQ-DSO-1101
func (c *Controller) keeper() faultkeeper.Keeper {
	return faultkeeper.Keeper{Logf: c.logf, Shown: c.Fault}
}

// Fault says on the screen that something of the program failed, and looks whether
// it left a lock of the panel's held: Stuck then has the scope started again. It
// waits for no lock, whoever holds one: while the screen's is busy the next read of
// the panel for a picture says it (sayFaultLocked).
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135
func (c *Controller) Fault() {
	c.faulted.Store(true)
	if c.mu.TryLock() {
		c.sayFaultLocked()
		c.mu.Unlock()
	}
	if c.faults.Add(1) > 1 {
		return // the look under way looks once more
	}
	look := func() {
		t := time.NewTicker(lockLook)
		defer t.Stop()
		for n := int64(1); n > 0; {
			n = c.faults.Load()
			if !c.lookAfterFault(t.C) {
				return // stuck: no look finds more
			}
			n = c.faults.Add(-n)
		}
	}
	if !c.job(look) { // the scope ends, and waits for no more work
		c.keeper().Go("the look at what a fault left locked", look)
	}
}

// sayFaultLocked puts a fault not yet said on the screen (c.mu held).
// TRLC-LINKS: REQ-DSO-1101
func (c *Controller) sayFaultLocked() {
	if c.faulted.Swap(false) {
		c.toastLocked("A fault in the scope's program ended this", 5*time.Second)
	}
}

// lookAfterFault looks at the panel's locks until each was let go since the fault
// just heard of; false: one never is.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135
func (c *Controller) lookAfterFault(look <-chan time.Time) bool {
	l := lockLooks{locks: c.locks()}
	soon := time.NewTicker(dropLook) // most are let go at once
	defer soon.Stop()
	for {
		held, stuck := l.look(1) // the fault came after the look before the first
		if stuck {
			c.foundStuck()
			return false
		}
		for next := false; !next; {
			if !held {
				return true
			}
			select {
			case <-look:
				next = true
			case <-soon.C:
				held = l.held()
			}
		}
	}
}

// panelLock is a lock of the panel's that counts how often it was taken: whoever
// finds it held twice knows whether that is one hold or two.
type panelLock struct {
	sync.Mutex
	taken atomic.Uint32
}

// Lock takes the lock.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135
func (l *panelLock) Lock() {
	l.Mutex.Lock()
	l.taken.Add(1)
}

// locks are the locks a fault may leave held, which are let go by hand.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135
func (c *Controller) locks() []*panelLock {
	l := []*panelLock{&c.amu, &c.mu}
	if c.snd != nil {
		l = append(l, &c.snd.mu)
	}
	return l
}

// The panel's locks are looked at every lockLook. The rule, for the watch and after a
// fault alike: a lock is never let go when one hold of it lasted through lockMost
// looks after a fault was heard of, or through lockEver looks with none heard of. A
// lock may be held long by work that goes on: a picture's analysis holds one while it
// folds or measures a long record, on a processor it shares with the captures. So how
// long it was held before the fault says nothing, nor does a lock that is found held
// each time by another. With no fault heard of it takes longer than any work: a
// goroutine that waits for its own lock as it unwinds tells nobody of its fault. Looks
// are counted, not time: while the program stands still nobody could let go, and it
// makes no looks.
const (
	lockLook = time.Second
	lockMost = 10
	lockEver = 120
)

// lockHold is one hold of a lock, as the looks found it.
type lockHold struct {
	held          bool
	taken         uint32 // panelLock's count
	heard         uint64 // the faults heard of before it began
	waited, after int    // the looks since the one that found it: all, and those after a fault
}

// lockLooks are the looks at locks, one after the other. Its zero value but for the
// locks has heard of no fault.
type lockLooks struct {
	locks []*panelLock
	holds []lockHold
	looks int
	heard uint64 // the faults heard of at the last look
}

// look looks once, with heard faults heard of by now. held reports a lock that one hold
// has had since the first look, stuck one that is never let go.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135
func (l *lockLooks) look(heard uint64) (held, stuck bool) {
	if l.holds == nil {
		l.holds = make([]lockHold, len(l.locks))
	}
	for i, m := range l.locks {
		h := &l.holds[i]
		if m.TryLock() {
			m.Unlock()
			*h = lockHold{}
			continue
		}
		if n := m.taken.Load(); !h.held || n != h.taken {
			*h = lockHold{held: true, taken: n, heard: l.heard} // a fault since the look before may be its
		} else {
			h.waited++
			if heard != h.heard {
				h.after++
			}
		}
		held = held || h.waited == l.looks
		stuck = stuck || h.after >= lockMost || h.waited >= lockEver
	}
	l.heard = heard
	l.looks++
	return held, stuck
}

// held reports, between two looks, a lock that one hold has had since the first look.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135
func (l *lockLooks) held() bool {
	for i, m := range l.locks {
		if h := &l.holds[i]; !h.held || h.waited < l.looks-1 {
			continue
		}
		if m.TryLock() {
			m.Unlock()
		} else if m.taken.Load() == l.holds[i].taken {
			return true
		}
	}
	return false
}

// WatchLocks finds a lock of the panel's that is never let go (Stuck), until stop
// closes: one that a fault left held where Fault does not hear of it - a page's
// request, a SCPI session, a goroutine that waits for the lock as it unwinds.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135, REQ-DSO-294
func (c *Controller) WatchLocks(stop <-chan struct{}) { c.watchLocks(stop, faultkeeper.Heard) }

// watchLocks is WatchLocks with the count of the faults heard of.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135, REQ-DSO-294
func (c *Controller) watchLocks(stop <-chan struct{}, heard func() uint64) {
	t := time.NewTicker(lockLook) // drops the looks nobody was there for
	defer t.Stop()
	l := lockLooks{locks: c.locks(), heard: heard()}
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		if _, stuck := l.look(heard()); stuck {
			c.foundStuck()
			return
		}
	}
}

// foundStuck notes that a lock is never let go.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-294
func (c *Controller) foundStuck() {
	if !c.stuck.Swap(true) {
		c.logf("panel: one of its locks is never let go: the scope starts again")
	}
}

// Stuck reports a panel that a fault left locked for good.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-294
func (c *Controller) Stuck() bool { return c.stuck.Load() }

// failed, deferred, keeps a fault as keeper does, and then puts right what waits
// for the goroutine (nil: nothing), once the panel's locks can be had for it; not
// on a stuck panel.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135
func (c *Controller) failed(then func()) {
	r := recover()
	if r == nil {
		return
	}
	c.keeper().Note("the panel", r)
	if then != nil && c.letGo() {
		then()
	}
}

// letGo waits until each of the panel's locks was let go since a fault Fault heard of;
// false: the panel is stuck.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135
func (c *Controller) letGo() bool {
	for _, l := range c.locks() {
		for n := l.taken.Load(); l.taken.Load() == n; time.Sleep(leaveLook) { // else another has had it since
			if l.TryLock() {
				l.Unlock()
				break
			}
			if c.Stuck() {
				return false
			}
		}
	}
	return !c.Stuck()
}

// errFault is why something ended that a fault in the program ended.
var errFault = errors.New("a fault in the scope's program")

// kept is fn's error, or errFault after a fault in it: what waits for the end of
// fn hears of one.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135
func (c *Controller) kept(fn func() error) (err error) {
	defer c.failed(nil)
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
