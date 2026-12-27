// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
)

// ringEng is an engine whose sound is the acquisition's own ring, with its gaps
// and its one lane where a channel is off.
type ringEng struct {
	*takeEng
	ring *engine.SoundRing
}

// TRLC-LINKS: REQ-DSO-265
func (e *ringEng) SoundInfo() engine.SoundInfo {
	in := e.takeEng.SoundInfo()
	in.Next = e.ring.Next
	return in
}

// TRLC-LINKS: REQ-DSO-265
func (e *ringEng) SoundLatest(n int, q1, q2 []uint16) engine.SoundBlock {
	return e.ring.Latest(n, q1, q2, e.fs)
}

// TRLC-LINKS: REQ-DSO-265
func (e *ringEng) SoundRead(from uint64, n int, q1, q2 []uint16) engine.SoundBlock {
	return e.ring.Read(from, n, q1, q2, e.fs)
}

// A channel switched off with SOUND open starts the stream again, with a gap and
// the other channel alone: every page reads on, from the stream and from a take
// of it, whichever of the two is off. It ended the program.
// TRLC-LINKS: REQ-DSO-265, REQ-DSO-273, REQ-DSO-300
func TestSoundWithAChannelOffReadsOn(t *testing.T) {
	tone := func(t float64) float64 { return math.Sin(2 * math.Pi * 440 * t) }
	se := newSoundEng([2]func(float64) float64{tone, tone}, 4)
	for off := range 2 {
		for page := range numSoundPages {
			e := &ringEng{&takeEng{soundEng: se, mode: "live"}, engine.NewSoundRing(18)}
			c := newCtl(e, &fakeFE{idx: [2]int{8, 8}}, testTdivs, 500e-6, t.Logf)
			press(t, c, "f3", "f3", "f3", "f3")
			c.snd.update(func(s *SoundSettings) { s.Page, s.Ch, s.VOctAuto = page, off, true })
			now := time.Now()
			push := func(n int, sc engine.SoundScale, gap bool) {
				e.ring.PushQ(se.q[0][:n], se.q[1][:n], sc, gap, now)
			}
			steps := func() {
				for range 60 {
					now = now.Add(soundTick)
					c.snd.step(now)
				}
			}
			push(9000, engine.SoundScale{VdivV: [2]float64{1, 1}}, false)
			push(5000, engine.SoundScale{VdivV: [2]float64{1, 1}, Chans: []int{1 - off}}, true)
			steps()
			if x, _ := c.snd.latest(e, 8000, 1-off); len(x) != 5000 {
				t.Errorf("CH%d off: %d samples of the other after the gap, want 5000", off+1, len(x))
			}
			c.snd.mu.Lock()
			lv := c.snd.levels
			c.snd.mu.Unlock()
			if lv[off].OK || !lv[1-off].OK {
				t.Errorf("CH%d off: levels %+v", off+1, lv)
			}
			e.take = &engine.SoundTake{SoundBlock: e.ring.Latest(14000, nil, nil, e.fs), ID: 1, Why: "stop"}
			e.mode = "stopped"
			steps()
		}
	}
}
