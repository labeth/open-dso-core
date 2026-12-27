// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT

package instrument

import (
	"slices"
	"time"

	"github.com/labeth/open-dso-core/hal/prototrig"
)

// SetSerialMode arms the serial trigger (1) on the bus and match
// SetSerialParams set, or turns it off (0): the board's protocol trigger
// then decides every capture in place of the trigger type.
// TRLC-LINKS: REQ-DSO-013
func (m *Model) SetSerialMode(mode int) {
	if mode != 0 {
		mode = 1
	}
	m.set(func(s *State) { s.SerialMode = mode })
}

// SetSerialParams sets the serial trigger's bus and match.
// TRLC-LINKS: REQ-DSO-013
func (m *Model) SetSerialParams(p prototrig.SerialParams) {
	p.Bytes, p.Pattern = append([]int(nil), p.Bytes...), append([]prototrig.PatternElem(nil), p.Pattern...)
	m.set(func(s *State) { s.Serial = p })
}

// SerialConfig is the serial trigger's bus and match.
// TRLC-LINKS: REQ-DSO-013
func (m *Model) SerialConfig() prototrig.SerialParams {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.want.Serial // the request alone: the state's other parts stay uncopied
	p.Bytes, p.Pattern = slices.Clone(p.Bytes), slices.Clone(p.Pattern)
	return p
}

// Backends says what decides the trigger the state asks for (OWNER): for a
// pulse, slope or video trigger and for the serial trigger, "hardware" when
// the board's trigger takes it, or "none: <why>" while it cannot and the
// captures run untriggered; "" when the state asks for neither.
type Backends struct {
	Trigger, Serial string
	// Zone is the zone trigger's decider, as Trigger's, "" while no zones
	// are armed.
	Zone string
	// PlacedV is the level in volts at which a pulse trigger that is a share
	// of the swing was programmed; Placed says that there is one.
	PlacedV float64
	Placed  bool
}

// PlacedLevel is Backends.PlacedV, false without one.
// TRLC-LINKS: REQ-DSO-011
func (m *Model) PlacedLevel() (float64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.backends.PlacedV, m.backends.Placed
}

// SetBackends records what decides the trigger (OWNER).
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-013
func (m *Model) SetBackends(b Backends) {
	m.mu.Lock()
	m.backends = b
	m.mu.Unlock()
}

// SetPeakWhy records why peak detect is not to be had at the settings
// committed, of the timebase tdivS, "" when it is (OWNER). Of a timebase set
// since nothing is said until it is committed: a choice made right after it is
// not refused for the one before.
// TRLC-LINKS: REQ-DSO-012
func (m *Model) SetPeakWhy(s string, tdivS float64) {
	m.mu.Lock()
	m.peakWhy, m.peakTdivS = s, tdivS
	m.mu.Unlock()
}

// SetPeakNote records what the trigger does not see in peak detect
// (hal.PeakNoter), "" for nothing (OWNER).
// TRLC-LINKS: REQ-DSO-012
func (m *Model) SetPeakNote(s string) {
	m.mu.Lock()
	m.peakNote = s
	m.mu.Unlock()
}

// SetRateNote records what holds a channel shown alone at the rate of more
// (hal.RateNoter), "" for nothing (OWNER).
// TRLC-LINKS: REQ-DSO-010
func (m *Model) SetRateNote(s string) {
	m.mu.Lock()
	m.rateNote = s
	m.mu.Unlock()
}

// trigHealth counts the hardware edge triggers whose record had no
// crossing at the index, and their recent share.
type trigHealth struct {
	falses uint64
	share  float64
	noted  time.Time      // the last one checked
	bad    time.Time      // since when they are dropped, all or most; zero: they are not
	kept   []FalseTrigger // the last falseTrigKeep
}

// NoteTrigger counts a hardware edge trigger checked on its record (OWNER):
// noise, it had no crossing at the index and was dropped. The share is an
// average over about the last twenty triggers (Stats.NoiseTriggers).
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-016
func (m *Model) NoteTrigger(noise bool) {
	x := 0.0
	m.mu.Lock()
	if noise {
		x = 1
		m.trig.falses++
		if m.trig.bad.IsZero() {
			m.trig.bad = time.Now()
		}
	}
	m.trig.share += (x - m.trig.share) / 20
	if !noise && m.trig.share < .5 { // one good one among many dropped changes nothing
		m.trig.bad = time.Time{}
	}
	m.trig.noted = time.Now()
	m.mu.Unlock()
}

// recentShare is the share while triggers come: none checked for a while (the
// signal is gone, the level moved off it) and it says nothing about now.
// TRLC-LINKS: REQ-DSO-011
func (h *trigHealth) recentShare(tdivS float64) float64 {
	if time.Since(h.noted).Seconds() > max(3, 50*tdivS) {
		return 0
	}
	return h.share
}

// rejectedAfter is how long the triggers have to be dropped, all or most, before
// it is said; rejectedHold how long after the last of a few it still holds.
const (
	rejectedAfter = time.Second
	rejectedHold  = 10 * time.Second
)

// rejected reports a board that triggers while next to no trigger is good: for
// more than a second every one was dropped, however few they are, or most of
// the last twenty or so. None coming at all is a scope that waits.
// TRLC-LINKS: REQ-DSO-011
func (h *trigHealth) rejected(tdivS float64) bool {
	hold := max(rejectedHold, time.Duration(50*tdivS*float64(time.Second)))
	return !h.bad.IsZero() && time.Since(h.bad) > rejectedAfter && time.Since(h.noted) < hold
}

// ClearNoiseTriggers forgets the share (OWNER): the trigger, the timebase or
// the mode changed, and the next triggers say anew.
// TRLC-LINKS: REQ-DSO-011
func (m *Model) ClearNoiseTriggers() {
	m.mu.Lock()
	m.trig.share, m.trig.bad = 0, time.Time{}
	m.mu.Unlock()
}
