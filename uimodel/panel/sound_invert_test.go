// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/engine"
)

// saw is a sawtooth of f Hz that rises in a tenth of its period, 2 V high,
// about 1 V.
// TRLC-LINKS: REQ-DSO-272
func saw(f float64) func(float64) float64 {
	return func(t float64) float64 {
		p := math.Mod(t*f, 1)
		if p < 0.1 {
			return 20 * p
		}
		return 2 - (p-0.1)*2/0.9
	}
}

// SOUND reads an inverted channel as it is shown: the DC with its sign turned,
// the cycle from its rise as seen, the take upside down with its columns.
// TRLC-LINKS: REQ-DSO-272, REQ-DSO-265, REQ-DSO-020, REQ-DSO-275
func TestSoundReadsAnInvertedChannelAsShown(t *testing.T) {
	e := &takeEng{soundEng: newSoundEng([2]func(float64) float64{saw(220), saw(220)}, 5), mode: "live"}
	c := newCtl(e, &fakeFE{idx: [2]int{8, 8}}, testTdivs, 500e-6, t.Logf)
	inv := &flips{}
	c.SetInverter(inv)
	press(t, c, "f3", "f3", "f3", "f3")
	c.View()
	now := time.Now()
	for _, down := range []bool{false, true} {
		inv[0] = down
		e.run(c, 2*time.Second, &now)
		c.snd.mu.Lock()
		cy, dc, n := c.snd.cycleShown, c.snd.levels[0].DC, len(c.snd.cycles)
		c.snd.mu.Unlock()
		want := choose(down, -1.0, 1.0)
		if n == 0 || math.Abs(dc-want) > 0.1 {
			t.Fatalf("inverted %v: %d cycles, DC %g V, want %g V", down, n, dc, want)
		}
		if (cy.RiseS > cy.FallS) != down {
			t.Errorf("inverted %v: rise %g s, fall %g s", down, cy.RiseS, cy.FallS)
		}
		if e.mark.Rising == down || e.mark.Falling != down {
			t.Errorf("inverted %v: the FPGA marks %+v", down, e.mark)
		}
	}
	e.take = &engine.SoundTake{SoundBlock: e.SoundRead(0, e.next, nil, nil), ID: 1, Why: "stop"}
	e.mode = "stopped"
	for _, down := range []bool{true, false} {
		inv[0] = down
		e.run(c, 300*time.Millisecond, &now)
		if tk := c.View().Sound.Take; (tk.VLo[0] < -1) != down || (tk.VHi[0] > 1) == down {
			t.Errorf("inverted %v: the take from %g V to %g V", down, tk.VLo[0], tk.VHi[0])
		}
	}
}

// A gate on an inverted channel opens on its rise as shown, at the level shown.
// TRLC-LINKS: REQ-DSO-268, REQ-DSO-020
func TestSoundGateOfAnInvertedChannel(t *testing.T) {
	e := newSoundEng([2]func(float64) float64{
		func(t float64) float64 { return choose(t > 1 && t < 1.5, 2.0, 0) * math.Sin(2*math.Pi*330*t) },
		func(t float64) float64 { return choose(t > 1 && t < 1.5, -4.0, 0) },
	}, 6)
	c := newCtl(e, &fakeFE{idx: [2]int{8, 8}}, testTdivs, 500e-6, t.Logf)
	c.SetInverter(&flips{false, true})
	c.SetSoundSettings(SoundSettings{A4: 440, Ref: "dbu", Cycles: 2, Gate: 1, GateV: 1.5, Page: soundPageADSR})
	c.snd.lcdWS = true // SOUND shows on the LCD
	now := time.Now()
	e.run(c, 300*time.Millisecond, &now)
	if err := c.SoundAction("adsr_arm"); err != nil {
		t.Fatal(err)
	}
	e.run(c, 4*time.Second, &now)
	c.snd.mu.Lock()
	defer c.snd.mu.Unlock()
	if on := float64(c.snd.gateOn) / e.fs; c.snd.adsr != adsrDone || math.Abs(on-1) > 0.01 {
		t.Errorf("the envelope is %s, its gate opened at %g s, want 1 s", c.snd.adsr, on)
	}
}

// lostRingEng is soundEng whose ring has lost what lies before a sample.
type lostRingEng struct {
	*soundEng
	first uint64
}

// TRLC-LINKS: REQ-DSO-268
func (e *lostRingEng) SoundRead(from uint64, n int, q1, q2 []uint16) engine.SoundBlock {
	return e.soundEng.SoundRead(max(from, e.first), n, q1, q2)
}

// An envelope whose start the stream no longer holds has no reading, and says
// why.
// TRLC-LINKS: REQ-DSO-268
func TestSoundEnvelopeAfterAGapHasNoNumbers(t *testing.T) {
	tone := func(t float64) float64 { return 2 * math.Exp(-math.Mod(t, 1)*4) * math.Sin(2*math.Pi*330*t) }
	e := &lostRingEng{soundEng: newSoundEng([2]func(float64) float64{tone, tone}, 6)}
	c := newCtl(e, &fakeFE{idx: [2]int{8, 8}}, testTdivs, 500e-6, t.Logf)
	e.next = int(5 * e.fs)
	e.first = uint64(3 * e.fs)
	s := c.snd
	s.fs, s.gateOn = e.fs, uint64(2*e.fs)
	s.finishADSR(e, s.Settings())
	if r := c.SoundReport(false, false); r.ADSR != adsrDone || r.ADSRRes.OK || r.ADSRWhy == "" {
		t.Errorf("the envelope reads %+v (%q) of samples a second after its gate", r.ADSRRes, r.ADSRWhy)
	}
}

// A take that stands still follows the settings: the tuner reads the channel
// chosen, the plot the probe factor.
// TRLC-LINKS: REQ-DSO-275, REQ-DSO-273
func TestSoundTakeFollowsTheSettings(t *testing.T) {
	sine := func(f float64) func(float64) float64 {
		return func(t float64) float64 { return math.Sin(2 * math.Pi * f * t) }
	}
	e := &takeEng{soundEng: newSoundEng([2]func(float64) float64{sine(440), sine(1000)}, 5), mode: "stopped"}
	e.next = len(e.q[0])
	e.take = &engine.SoundTake{SoundBlock: e.SoundRead(0, e.next, nil, nil), ID: 1, Why: "stop"}
	fe := &fakeFE{idx: [2]int{8, 8}}
	c := newCtl(e, fe, testTdivs, 500e-6, t.Logf)
	press(t, c, "f3", "f3", "f3", "f3")
	c.View()
	now := time.Now()
	e.run(c, 300*time.Millisecond, &now)
	hz := func() float64 { c.snd.mu.Lock(); defer c.snd.mu.Unlock(); return c.snd.hz }
	if math.Abs(hz()-440) > 1 {
		t.Fatalf("C1 reads %g Hz, want 440 Hz", hz())
	}
	c.soundChannel()
	e.run(c, 300*time.Millisecond, &now)
	if math.Abs(hz()-1000) > 1 {
		t.Errorf("C2 reads %g Hz, want 1000 Hz", hz())
	}
	before := c.View().Sound.Take.VHi[0]
	c.fe.SetProbe(0, 10)
	if after := c.View().Sound.Take.VHi[0]; math.Abs(after/before-10) > 0.01 {
		t.Errorf("behind a 10x probe the take reaches %g V, %g V before", after, before)
	}
}

// AUTO in SOUND fits the channels that are on; one that is off keeps its scale
// and is not said to be fitted.
// TRLC-LINKS: REQ-DSO-273
func TestSoundAutoFitLeavesAChannelThatIsOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		quiet := func(float64) float64 { return 0 }
		e := newSoundEng([2]func(float64) float64{saw(220), quiet}, 1)
		e.next = len(e.q[0])
		fe := &fakeFE{idx: [2]int{8, 8}}
		c := newCtl(e, fe, testTdivs, 500e-6, t.Logf)
		c.SetTraceOn(1, false)
		c.soundAutoFit(make(chan struct{}))
		if fe.idx[1] != 8 || fe.idx[0] == 8 {
			t.Errorf("the steps are %v, want C1 fitted and C2 where it was", fe.idx)
		}
		if n := c.View().Notice; strings.Contains(n, "both") || !strings.Contains(n, "C1") {
			t.Errorf("AUTO says %q", n)
		}
	})
}
