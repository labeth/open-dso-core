// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
)

// restartingEng is an audio stream that starts again: for a while it delivers
// nothing, as after a channel is switched off.
type restartingEng struct {
	*soundEng
	restarts bool
}

// TRLC-LINKS: REQ-DSO-266
func (e *restartingEng) SoundInfo() engine.SoundInfo {
	in := e.soundEng.SoundInfo()
	if e.restarts {
		in.State, in.Active = "starting", false
	}
	return in
}

// A channel that is switched off has no level and no pitch from then on: not while
// the stream starts again without it, and not from the samples held of it.
// TRLC-LINKS: REQ-DSO-266, REQ-DSO-267
func TestSoundReadsNoChannelThatIsOff(t *testing.T) {
	for _, restarts := range []bool{true, false} {
		tone := func(f float64) func(float64) float64 {
			return func(t float64) float64 { return math.Sin(2 * math.Pi * f * t) }
		}
		e := &restartingEng{soundEng: newSoundEng([2]func(float64) float64{tone(440), tone(1000)}, 5)}
		c := newCtl(e, &fakeFE{idx: [2]int{8, 8}}, testTdivs, 500e-6, t.Logf)
		press(t, c, "f3", "f3", "f3", "f3")
		c.View()
		now := time.Now()
		step := func(n int) {
			for range n {
				if !e.restarts {
					e.next = min(len(e.q[0]), e.next+int(soundTick.Seconds()*e.fs))
				}
				now = now.Add(soundTick)
				c.snd.step(now)
			}
		}
		step(8)
		r := c.snd.Report()
		if !r.Levels[0].OK || !r.Levels[1].OK || math.Abs(r.Hz-440) > 1 {
			t.Fatalf("both on: %+v, %g Hz", r.Levels, r.Hz)
		}
		e.restarts = restarts
		c.SetTraceOn(1, false)
		for i := range 4 {
			step(1)
			r = c.snd.Report()
			if m := c.View().Sound.Meter; r.Levels[1].OK || m[1].On || !r.Levels[0].OK || !m[0].On {
				t.Errorf("restarting %v, %d ticks after CH2 went off: levels %+v, meters on %v %v", restarts, i+1, r.Levels, m[0].On, m[1].On)
			}
		}
		c.SetTraceOn(0, false) // the tuned one
		step(1)
		if r = c.snd.Report(); r.Hz != 0 || r.Note != "" || r.Levels[0].OK {
			t.Errorf("restarting %v, CH1 off: %g Hz, %q, %+v", restarts, r.Hz, r.Note, r.Levels[0])
		}
		e.restarts = false
		c.SetTraceOn(0, true)
		c.SetTraceOn(1, true)
		step(8)
		if r = c.snd.Report(); !r.Levels[0].OK || !r.Levels[1].OK || math.Abs(r.Hz-440) > 1 {
			t.Errorf("both on again: %+v, %g Hz", r.Levels, r.Hz)
		}
	}
}
