// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/sound"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// soundEng is the panel's fake engine with an audio stream: two channels of
// samples (1 V/div, 40 mV a code) that grow as the test advances it, and
// the FPGA's edge marks computed from them at the level asked for (the
// comparator's re-arm below level - hysteresis, its fire at level).
// TRLC-LINKS: REQ-DSO-273
type soundEng struct {
	*fakeEng
	fs     float64
	q      [2][]uint16
	next   int
	lease  time.Time
	mark   engine.SoundMarkConfig
	marked bool
}

// TRLC-LINKS: REQ-DSO-273
func newSoundEng(fn [2]func(t float64) float64, seconds float64) *soundEng {
	e := &soundEng{fakeEng: newEng(), fs: 500e6 / 8192}
	n := int(seconds * e.fs)
	for ch := range 2 {
		e.q[ch] = make([]uint16, n)
		for i := range e.q[ch] {
			v := fn[ch](float64(i) / e.fs)
			e.q[ch][i] = uint16(math.Max(0, math.Min(65535, math.Round(v/0.04*256)+32768)))
		}
	}
	return e
}

// TRLC-LINKS: REQ-DSO-273
func (e *soundEng) LeaseSound(d time.Duration) { e.lease = time.Now().Add(d) }

// TRLC-LINKS: REQ-DSO-273
func (e *soundEng) SoundInfo() engine.SoundInfo {
	return engine.SoundInfo{State: "streaming", Active: true, RateHz: e.fs, Next: uint64(e.next), Marks: true, MarkCfg: e.mark}
}

// TRLC-LINKS: REQ-DSO-273
func (e *soundEng) SetSoundMarks(c engine.SoundMarkConfig) { e.mark, e.marked = c, true }

// marks are the FPGA's marks on [from, to).
// TRLC-LINKS: REQ-DSO-273
func (e *soundEng) marks(from, to int) []engine.SoundMark {
	if !e.marked {
		return nil
	}
	var out []engine.SoundMark
	q := e.q[e.mark.Ch]
	lvl, low, high := int(e.mark.Level)<<8, (int(e.mark.Level)-int(e.mark.Hyst))<<8, (int(e.mark.Level)+int(e.mark.Hyst))<<8
	armR, armF := false, false
	for i := max(1, from-2000); i < to; i++ {
		v := int(q[i])
		if e.mark.Rising && armR && v >= lvl {
			if i >= from {
				out = append(out, engine.SoundMark{At: uint64(i), Ch: e.mark.Ch, Rising: true})
			}
			armR = false
		}
		if e.mark.Falling && armF && v <= lvl {
			if i >= from {
				out = append(out, engine.SoundMark{At: uint64(i), Ch: e.mark.Ch, Rising: false})
			}
			armF = false
		}
		if v < low {
			armR = true
		}
		if v > high {
			armF = true
		}
	}
	return out
}

// TRLC-LINKS: REQ-DSO-273
func (e *soundEng) SoundRead(from uint64, n int, q1, q2 []uint16) engine.SoundBlock {
	a := min(int(from), e.next)
	b := min(a+n, e.next)
	return engine.SoundBlock{
		First: uint64(a), N: b - a, Q1: append(q1[:0], e.q[0][a:b]...), Q2: append(q2[:0], e.q[1][a:b]...),
		RateHz: e.fs, Scales: []engine.SoundScale{{VdivV: [2]float64{1, 1}}}, Marks: e.marks(a, b), Next: uint64(e.next),
	}
}

// TRLC-LINKS: REQ-DSO-273
func (e *soundEng) SoundLatest(n int, q1, q2 []uint16) engine.SoundBlock {
	return e.SoundRead(uint64(max(0, e.next-n)), n, q1, q2)
}

// TRLC-LINKS: REQ-DSO-273
func (e *soundEng) SoundMarksSince(from uint64) []engine.SoundMark { return e.marks(int(from), e.next) }

// run advances the stream by d in service ticks.
// TRLC-LINKS: REQ-DSO-273
func (e *soundEng) run(c *Controller, d time.Duration, now *time.Time) {
	for t := time.Duration(0); t < d; t += soundTick {
		e.next = min(len(e.q[0]), e.next+int(soundTick.Seconds()*e.fs))
		*now = now.Add(soundTick)
		c.snd.step(*now)
	}
}

// SOUND on the LCD: F3 again to the fourth view, the tuner reads the tone
// to a fraction of a cent, the meters read both channels, the cycle trace
// comes from the FPGA's marks, Adjust turns the pages and V/oct takes a
// point; the settings survive a save and restore.
// TRLC-LINKS: REQ-DSO-273, REQ-DSO-267, REQ-DSO-266, REQ-DSO-272
func TestSoundView(t *testing.T) {
	f0 := 440 * math.Pow(2, 3.0/1200)
	e := newSoundEng([2]func(float64) float64{
		func(t float64) float64 { return 2 * math.Sin(2*math.Pi*f0*t) },
		func(t float64) float64 { return 0.5*math.Sin(2*math.Pi*1000*t) + 0.2 },
	}, 6)
	c := newCtl(e, &fakeFE{idx: [2]int{8, 8}}, testTdivs, 500e-6, t.Logf)
	press(t, c, "f3", "f3", "f3", "f3")
	if c.viewMode != viewSound {
		t.Fatalf("F3 x4 reached view %d", c.viewMode)
	}
	v := c.View()
	if v.Sound == nil {
		t.Fatalf("no SOUND pane: %+v", v.Layout)
	}
	now := time.Now()
	e.run(c, 2*time.Second, &now)
	p := c.View().Sound
	if !p.HasPitch || p.Note != "A4" || math.Abs(p.Cents-3) > 0.3 {
		t.Fatalf("tuner %q %+.2f c (%s)", p.Note, p.Cents, p.Hz)
	}
	if !p.Meter[0].On || !p.Meter[1].On || !strings.HasPrefix(p.Meter[0].Lines[3], "Vpp 4") {
		t.Fatalf("meters %+v", p.Meter)
	}
	// 2 V peak = 1.414 V RMS = +5.2 dBu
	if math.Abs(p.Meter[0].DB-5.23) > 0.1 {
		t.Fatalf("C1 %.2f dBu", p.Meter[0].DB)
	}
	if len(p.Traces) == 0 || p.TraceWhy != "" || math.Abs(float64(p.Traces[0][0])) > 0.1 {
		t.Fatalf("cycle trace: %d traces, why %q", len(p.Traces), p.TraceWhy)
	}
	if !e.marked || e.mark.Ch != 0 || !e.mark.Rising || absI(int(e.mark.Level)-128) > 3 {
		t.Fatalf("marks %+v", e.mark)
	}
	// Adjust: the readout pages; on harmonics the tone's H1.
	turn(c, "adjust", 3)
	e.run(c, time.Second, &now)
	p = c.View().Sound
	if p.Page != "HARMONICS" || len(p.Lines) == 0 || !strings.Contains(p.Lines[0].Text, "H1 44") {
		t.Fatalf("page %s %+v", p.Page, p.Lines)
	}
	// V/oct: the push takes a point (CV on C2: its mean 0.2 V).
	turn(c, "adjust", 1)
	press(t, c, "adjustpush")
	e.run(c, 300*time.Millisecond, &now)
	if r := c.SoundReport(false, false); len(r.VOct) != 1 || math.Abs(r.VOct[0].V-0.2) > 0.01 || math.Abs(Cents(r.VOct[0].Hz, f0)) > 1 {
		t.Fatalf("V/oct %+v", r.VOct)
	}
	// Position: the cycles drawn; the view list's F5 the tuned channel.
	turn(c, "horizpos", 1)
	tapKey(c, KeyF3)
	pickKey(t, c, "Tuner")
	if s := c.SoundSettings(); s.Cycles != 4 || s.Ch != 1 {
		t.Fatalf("settings %+v", s)
	}
	// The settings round-trip through the settings file.
	c.SetSoundSettings(SoundSettings{A4: 432, Ch: 1, Ref: "euro", Page: 2, Cycles: 1, Gate: 0, GateV: 1.5})
	sv := c.SettingsView()
	c2, _, _ := newC(t)
	c2.ApplySettingsView(sv)
	if got := c2.SoundSettings(); got.A4 != 432 || got.Ref != "euro" || got.Page != 2 || got.Cycles != 1 || got.Gate != 0 || got.GateV != 1.5 {
		t.Fatalf("restored %+v", got)
	}
}

// Cents is the interval a/b in cents (test helper).
// TRLC-LINKS: REQ-DSO-267
func Cents(a, b float64) float64 { return 1200 * math.Log2(a/b) }

// The envelope capture: armed, the FPGA's gate edge starts it, its fall
// ends the gate, and the reading follows once the sound has died away.
// TRLC-LINKS: REQ-DSO-268
func TestSoundEnvelopeCapture(t *testing.T) {
	const on, a, d, s, off, r = 1.0, 0.05, 0.08, 0.5, 1.6, 0.15
	gate := func(t float64) float64 {
		if t >= on && t < off {
			return 5
		}
		return 0
	}
	env := func(t float64) float64 {
		switch {
		case t < on:
			return 0
		case t < on+a:
			return (t - on) / a
		case t < off:
			return s + (1-s)*math.Exp(-(t-on-a)/d)
		}
		return (s + (1-s)*math.Exp(-(off-on-a)/d)) * math.Exp(-(t-off)/r)
	}
	e := newSoundEng([2]func(float64) float64{
		func(t float64) float64 { return 3 * env(t) * math.Sin(2*math.Pi*330*t) },
		gate,
	}, 6)
	c := newCtl(e, &fakeFE{idx: [2]int{8, 8}}, testTdivs, 500e-6, t.Logf)
	c.SetSoundSettings(SoundSettings{A4: 440, Ref: "dbu", Cycles: 2, Gate: 1, GateV: 1.5, Page: soundPageADSR})
	now := time.Now()
	e.run(c, 300*time.Millisecond, &now)
	c.snd.lcdWS = true // SOUND shows on the LCD
	if err := c.SoundAction("adsr_arm"); err != nil {
		t.Fatal(err)
	}
	e.run(c, 5*time.Second, &now)
	rep := c.SoundReport(false, false)
	if rep.ADSR != adsrDone || !rep.ADSRRes.OK {
		t.Fatalf("capture %s %s %+v", rep.ADSR, rep.ADSRWhy, rep.ADSRRes)
	}
	res := rep.ADSRRes
	if math.Abs(res.Attack1090-0.8*a) > 0.006 || math.Abs(res.SustainPct-50) > 4 || math.Abs(res.Release-r*math.Log(10)) > 0.04 {
		t.Fatalf("reading %+v", res)
	}
	if e.mark.Ch != 1 || !e.mark.Rising || !e.mark.Falling {
		t.Fatalf("gate marks %+v", e.mark)
	}
}

// TestSoundDriftReportReduced logs two hours of drift: a report carries
// about driftReportMax points of it, the newest among them.
// TRLC-LINKS: REQ-DSO-267
func TestSoundDriftReportReduced(t *testing.T) {
	s := newSoundSvc(&Controller{})
	for i := 0; i <= 7200*4; i++ {
		s.drift.Add(float64(i)/4, 440+float64(i%40)/100)
	}
	r := s.Report()
	last := s.drift.Points[len(s.drift.Points)-1]
	if n := len(r.Drift); n > driftReportMax+1 || n < driftReportMax/2 || r.Drift[n-1] != last || r.Drift[0] != s.drift.Points[0] {
		t.Fatalf("%d of %d points, last %+v (log's %+v)", n, len(s.drift.Points), r.Drift[n-1], last)
	}
	s.drift = sound.Drift{}
	s.drift.Add(0, 440)
	s.drift.Add(1.5, 441)
	if r := s.Report(); len(r.Drift) != 1 {
		t.Fatalf("a short log comes whole: %+v", r.Drift)
	}
}

// TestSoundVOctBounded takes many more V/oct points than the table holds:
// it keeps the newest voctMax, and a report carries no more.
// TRLC-LINKS: REQ-DSO-267
func TestSoundVOctBounded(t *testing.T) {
	s := newSoundSvc(&Controller{})
	s.hz = 440
	for range 3 * voctMax {
		if err := s.action("voct_capture"); err != nil {
			t.Fatal(err)
		}
	}
	if r := s.Report(); len(s.voct) != voctMax || len(r.VOct) != voctMax {
		t.Fatalf("table %d, report %d points", len(s.voct), len(r.VOct))
	}
}

// busySoundEng is an audio stream that cannot run (a decoded stream holds
// the fabric).
type busySoundEng struct{ *soundEng }

// TRLC-LINKS: REQ-DSO-273
func (e *busySoundEng) SoundInfo() engine.SoundInfo {
	return engine.SoundInfo{State: "a decoded stream runs (BUS): stop it to listen", RateHz: e.fs}
}

// TestSoundAutoFitNoStream runs AUTO in SOUND while the stream cannot run:
// its notice says so, not that both channels were fitted.
// TRLC-LINKS: REQ-DSO-273
func TestSoundAutoFitNoStream(t *testing.T) {
	synctest.Test(t, testSoundAutoFitNoStream)
}

// testSoundAutoFitNoStream is TestSoundAutoFitNoStream in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-273
func testSoundAutoFitNoStream(t *testing.T) {
	quiet := func(float64) float64 { return 0 }
	e := &busySoundEng{newSoundEng([2]func(float64) float64{quiet, quiet}, 1)}
	c := newCtl(e, &fakeFE{idx: [2]int{8, 8}}, testTdivs, 500e-6, t.Logf)
	c.soundAutoFit(make(chan struct{}))
	c.mu.Lock()
	msg := c.ui.notice
	c.mu.Unlock()
	if !strings.Contains(msg, "no audio stream") || !strings.Contains(msg, "decoded stream runs") {
		t.Fatalf("AUTO's notice %q", msg)
	}
}

// Changing the channel in the cycle view shows the new channel's cycle and its
// figures alone, also where both signals stand about the same level; and a
// signal grown much smaller about its level still gets its edges marked.
// TRLC-LINKS: REQ-DSO-272, REQ-DSO-273
func TestSoundCycleFollowsTheChannel(t *testing.T) {
	e := newSoundEng([2]func(float64) float64{
		func(t float64) float64 { return 2 * math.Sin(2*math.Pi*440*t) },
		func(t float64) float64 { // small, then smaller still from the fourth second on
			return choose(t < 4, 1.5, 0.3) * math.Sin(2*math.Pi*1000*t)
		},
	}, 8)
	c := newCtl(e, &fakeFE{idx: [2]int{8, 8}}, testTdivs, 500e-6, t.Logf)
	press(t, c, "f3", "f3", "f3", "f3")
	c.View()
	now := time.Now()
	e.run(c, 2*time.Second, &now)
	shown := func() (cy sound.Cycle, n int, why string) {
		c.snd.mu.Lock()
		defer c.snd.mu.Unlock()
		return c.snd.cycleShown, len(c.snd.cycles), c.snd.cycleWhy
	}
	if cy, n, why := shown(); n == 0 || math.Abs(cy.PeriodS*440-1) > .02 {
		t.Fatalf("CH1: %d cycles of %g s, %q", n, cy.PeriodS, why)
	}
	c.soundChannel()
	if cy, n, _ := shown(); n != 0 || cy.OK {
		t.Errorf("CH2 chosen: %d cycles and a period of %g s, those of CH1", n, cy.PeriodS)
	}
	e.run(c, time.Second, &now)
	if cy, n, why := shown(); n == 0 || math.Abs(cy.PeriodS*1000-1) > .02 {
		t.Errorf("CH2: %d cycles of %g s, %q", n, cy.PeriodS, why)
	}
	if e.mark.Ch != 1 {
		t.Errorf("the marks are of CH%d", e.mark.Ch+1)
	}
	big := e.mark.Hyst
	e.run(c, 3*time.Second, &now)
	if swing := .3 / .04; float64(e.mark.Hyst) >= swing {
		t.Errorf("the small signal swings %g codes, its marks want %d (before: %d)", swing, e.mark.Hyst, big)
	}
	if _, _, why := shown(); why != "" {
		t.Errorf("the small signal: %q", why)
	}
}

// AUTO in SOUND, ended while it fits the channels, puts their V/div and offset
// back.
// TRLC-LINKS: REQ-DSO-273, REQ-DSO-293
func TestSoundAutoEndedPutsTheChannelsBack(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		e := newSoundEng([2]func(float64) float64{
			func(t float64) float64 { return 0.02 * math.Sin(2*math.Pi*440*t) },
			func(t float64) float64 { return 0.02*math.Sin(2*math.Pi*440*t) + 0.5 },
		}, 1)
		e.next = len(e.q[0])
		fe := &fakeFE{idx: [2]int{8, 8}, offReqV: [2]float64{0.1, -0.2}}
		c := newCtl(e, fe, testTdivs, 500e-6, t.Logf)
		stop := make(chan struct{})
		c.mu.Lock()
		c.autosetBusy, c.autosetStop = true, stop
		c.mu.Unlock()
		c.work(func() { c.runAutosetFor(stop, wsview.Spectrum, viewSound) })
		time.Sleep(500 * time.Millisecond) // past the first fit
		if idx, _ := fe.Snapshot(); idx == [2]int{8, 8} && c.AutosetBusy() {
			t.Fatal("nothing was fitted yet: it proves nothing")
		}
		if !c.AutosetBusy() {
			t.Fatal("the fit ended before the test could end it")
		}
		<-c.End()
		if idx, _ := fe.Snapshot(); idx != [2]int{8, 8} || fe.OffsetReqV(0) != 0.1 || fe.OffsetReqV(1) != -0.2 {
			t.Errorf("V/div steps %v, offsets %g and %g V", idx, fe.OffsetReqV(0), fe.OffsetReqV(1))
		}
	})
}
