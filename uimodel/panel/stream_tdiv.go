// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
)

// A stream is decoded from the line itself, whatever the time/div. Only the
// levels it starts on are read from captures, and a capture shows a bus where its
// samples resolve a bit and its screen holds a message: at 200 ms/div the
// SDS1000CML+ samples a 115200 Bd UART 2.1 times a bit. Where the time/div set
// does not show the bus the levels are read at one that does, and the user's is put
// back before the stream starts, or whatever is set meanwhile is made.

const (
	// levelBits are the bits a division of a time/div the levels are read at
	// holds: a screen of a few messages, 16 samples a bit in a view of 8192.
	levelBits = 50
	// levelRate is the bit rate taken for a bus that names none (I2C, SPI, SENT):
	// its first time/div is 100 us.
	levelRate = 500e3
	// levelSamples are the samples a bit has to have for a decode of it, and
	// levelScreen the bits a screen has to hold.
	levelSamples = 3
	levelScreen  = 20
	// levelSlowest is the slowest time/div the levels are read at, but for a
	// DCF77's, whose telegram takes a minute (levelMinute).
	levelSlowest = 1.0
	levelMinute  = 10.0
	// levelTries is how often settings made meanwhile may have the levels read
	// anew.
	levelTries = 10
)

// levelTdiv is the time/div the levels of a stream are read at while it is not
// the user's.
type levelTdiv struct {
	mu   sync.Mutex // held over the step and the way back: neither overtakes the other
	on   bool
	at   float64
	prev float64
	idx  int
	over func() // the settings are the user's again (lend)
}

// stepForLevels puts the scope on time/div t to read a stream's levels; the
// time/div it is on then is returned.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228, REQ-DSO-293
func (c *Controller) stepForLevels(t float64) float64 {
	l := &c.levelAt
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.on {
		c.mu.Lock()
		l.idx = c.tdivIdx
		c.mu.Unlock()
		l.prev, l.over, l.on = c.eng.Snapshot().TdivSet(), c.lend(), true
	}
	c.setTdivNearest(t)
	l.at = c.eng.Snapshot().TdivSet()
	return l.at
}

// giveBackTdiv puts the user's time/div back where the levels of a stream are read
// at another. A time/div set past the panel meanwhile stays.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-212, REQ-DSO-228, REQ-DSO-293
func (c *Controller) giveBackTdiv() {
	l := &c.levelAt
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.on {
		return
	}
	defer l.over()
	l.on = false
	if math.Abs(c.eng.Snapshot().TdivSet()-l.at) > 1e-3*l.at {
		return
	}
	c.mu.Lock()
	c.tdivIdx = l.idx
	c.mu.Unlock()
	c.eng.SetTdiv(l.prev)
}

// steppedForLevels reports that the scope is on a time/div of stepForLevels.
// TRLC-LINKS: REQ-DSO-018
func (c *Controller) steppedForLevels() bool {
	c.levelAt.mu.Lock()
	defer c.levelAt.mu.Unlock()
	return c.levelAt.on
}

// busRate is the bit rate the decoder settings give the bus, 0 where the
// protocol names none. measured: it is the bus's own, not the protocol's usual one.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func (s *sv) busRate() (rate float64, measured bool) {
	switch {
	case s.decBaud <= 0:
		return 0, false
	case baudProto(s.decProto) || rateProto(s.decProto):
		return float64(s.decBaud), true
	case s.decProto > framecalc.ProtoFlexRay:
		return float64(s.decBaud), false
	}
	return 0, false
}

// showsBus reports whether a capture at the time/div set can show the bus: its
// record resolves the bits and its screen holds some. A bus whose own rate is not
// known is looked for.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (c *Controller) showsBus(s *sv) bool {
	rate, measured := s.busRate()
	if !measured {
		return true
	}
	t := s.st.TdivSet()
	return levelSamples*c.recordSampleS(t)*rate <= 1 && divX*t*rate >= levelScreen
}

// levelTdivs are the time/divs the levels of the bus set are read at where the
// user's shows none of it: the one its bit rate asks for, then ten times faster
// and slower (a bus's rate may be its protocol's usual one, its messages
// long).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (c *Controller) levelTdivs(s *sv) []float64 {
	rate, _ := s.busRate()
	if rate <= 0 {
		rate = levelRate
	}
	most := levelSlowest
	if s.decProto == framecalc.ProtoDCF77 {
		most = levelMinute
	}
	if m := s.st.TdivMaxS; m > 0 { // the trigger's image records no slower screen
		most = min(most, m)
	}
	var out []float64
	for _, k := range [...]float64{1, .1, 10} {
		want, best := min(levelBits/rate*k, most)*(1+1e-6), 0.0
		for _, t := range c.tdivs {
			if t <= want {
				best = max(best, t)
			}
		}
		if best == 0 && len(c.tdivs) > 0 {
			best = slices.Min(c.tdivs)
		}
		if best > 0 && !slices.Contains(out, best) {
			out = append(out, best)
		}
	}
	return out
}

// levelLook is what a look for a stream's levels came to.
type levelLook struct {
	res     decode.Result
	sampleS float64
	ok      bool
	came    uint64    // the captures looked at
	at      []float64 // the time/divs looked at beside the user's
	moved   bool      // settings kept being made
	untrig  bool      // the scope waited for its trigger
}

// lookForLevels reads the levels of a stream at the time/divs that show its bus,
// where the user's did not. A setting made meanwhile is made on the user's time/div
// (giveBackTdiv), and the levels are read anew once the settings rest. The user's
// time/div is back when it returns.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-212, REQ-DSO-222, REQ-DSO-228
func (c *Controller) lookForLevels(read levelSource, current func() bool) (l levelLook) {
	defer c.giveBackTdiv()
	for try := range levelTries {
		if try > 0 {
			time.Sleep(streamMoveRest)
		}
		l = levelLook{}
		s, moved := c.snap(), false
		for _, t := range c.levelTdivs(s) {
			if !c.streaming() || !current() {
				return l
			}
			if math.Abs(t-s.st.TdivSet()) <= 1e-3*t && c.showsBus(s) {
				continue // looked at already
			}
			moved = !c.lookAtTdiv(t, &l, read, current)
			if l.ok || moved {
				break
			}
			if l.untrig = c.waitingForTrigger(c.snap()); l.untrig || l.came == 0 {
				return l // no capture comes at the next either
			}
		}
		if !moved {
			return l
		}
	}
	l.moved = true
	return l
}

// lookAtTdiv is a look for a stream's levels at time/div t, into l: it ends with
// the bus read, or once streamFrames captures showed none of it, or none come.
// false: the time/div was taken away under it (giveBackTdiv).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-222, REQ-DSO-228
func (c *Controller) lookAtTdiv(t float64, l *levelLook, read levelSource, current func() bool) bool {
	first := c.frameSeq()
	at := c.stepForLevels(t)
	l.at = append(l.at, at)
	lease := func(d time.Duration) {
		if e, ok := c.eng.(sampleViewLeaser); ok {
			e.LeaseSampleView(d)
		}
	}
	defer lease(0)
	here := func(f *sample.Frame) bool {
		return f.Snapshot.TdivS == 0 && f.Seq > first+1 || math.Abs(f.Snapshot.TdivS-at) <= 1e-3*at
	}
	source := func() (decode.Result, float64, bool) { return read(here) }
	began := time.Now()
	waits := c.patientFor(decimatedWait + time.Duration(2*divX*at*float64(time.Second)))
	seen, last := uint64(0), uint64(0)
	for {
		lease(3 * time.Second)
		if !c.streaming() || !current() {
			return true
		}
		if !c.steppedForLevels() {
			return false
		}
		fresh := false
		c.frameFn(func(f *sample.Frame) {
			if searchable(f) && f.Seq != last && here(f) {
				last, fresh = f.Seq, true
			}
		})
		if fresh {
			seen++
			if res, sampleS, ok := source(); ok {
				res, sampleS = c.settledDecode(res, sampleS, source, func() bool { return current() && c.steppedForLevels() })
				if !c.steppedForLevels() {
					return false // it may be of the lines as they were before
				}
				c.logf("panel: stream: levels read at %s/div", si(at, "s"))
				l.res, l.sampleS, l.ok = res, sampleS, true
				return true
			}
		}
		if seen >= streamFrames && time.Since(began) >= streamDecodeWait || waits.out() {
			// captures without samples came too: they are no want of captures
			l.came = max(l.came, seen, c.frameSeq()-min(first+1, c.frameSeq()))
			c.logf("panel: stream: no levels read at %s/div, %d captures", si(at, "s"), seen)
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// noLevelsNote says that captures came and none showed the bus called name, at
// the time/divs looked at beside the user's.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (c *Controller) noLevelsNote(name string, at []float64) string {
	none := "no " + name + " decoded on screen"
	if len(at) > 0 {
		var ts []string
		for _, t := range at {
			ts = append(ts, si(t, "s"))
		}
		none = "no " + name + " decoded on screen, nor at " + strings.Join(ts, ", ") + "/div"
	}
	return c.noBusNote(none)
}

// awaitLevels has stream s wait where no capture came to read its bus's levels
// from, and says why: that the bus is not there is not known.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (c *Controller) awaitLevels(s Stream, l levelLook) {
	c.awaitStream(s, levelsWhy(l), true)
}

// levelsWhy is what a stream whose levels look l could not read waits for, short
// enough for the display's line with streamWaits after it.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func levelsWhy(l levelLook) string {
	switch {
	case l.moved:
		return "The settings kept changing while the stream's levels were read"
	case l.untrig:
		return "Waiting for a trigger to read the stream's levels"
	}
	return "Waiting for a capture to read the stream's levels"
}
