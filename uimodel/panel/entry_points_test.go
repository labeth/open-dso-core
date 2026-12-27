// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/scpi/meas"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// A setting takes effect the same from every place that sets it: a key, a page,
// SCPI, a recalled setup, Default Setup and undo.

// The FFT's window of a recalled setup and of Default Setup is the one SCOPE's
// FFT is drawn with, not only what its row says.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-216
func TestTheFFTWindowComesWithTheSetup(t *testing.T) {
	t.Cleanup(func() { framecalc.SetSpectrumWindow(framecalc.Hann) })
	c, _, _ := newC(t)
	total := func() (sum float64) {
		f := toneFrame("")
		sp, ok := framecalc.Spectrum(f, 0, f.SampleS)
		if !ok {
			t.Fatal("no spectrum")
		}
		for _, m := range sp.Mags {
			sum += m
		}
		return sum
	}
	framecalc.SetSpectrumWindow(framecalc.Rectangular)
	rect := total()
	framecalc.SetSpectrumWindow(framecalc.Hann)
	hann := total()
	if rect == hann {
		t.Fatal("the windows are not told apart here")
	}
	set(t, c, "view.fft_window", framecalc.Rectangular.Name())
	saved := c.SettingsView()
	c.DefaultSetup()
	if p := total(); p != hann {
		t.Errorf("after Default Setup the spectrum's bins add up to %g, with Hann to %g", p, hann)
	}
	c.ApplySettingsView(saved)
	if p := total(); p != rect {
		t.Errorf("a setup with Rectangular recalled: the spectrum's bins add up to %g, want %g", p, rect)
	}
}

// A setup recalled while BUS streams ends that stream first: one saved in SCOPE
// leaves none running unseen, one of BUS's Stream view streams its own bus.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-018, REQ-DSO-228
func TestARecalledSetupEndsTheBusStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, rs, uart := streamRig(t)
		c := r.c
		scope := c.SettingsView()
		press(t, c, "f2", "adjustpush") // BUS finds the UART
		uart()
		set(t, c, "bus.stream", "On")
		if !rs.Active() {
			t.Fatal("no stream runs")
		}
		streamed := c.SettingsView()
		c.ApplySettingsView(scope)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if s := c.snap(); rs.Active() || c.streaming() || s.ui.busStream || !r.eng.Snapshot().Running {
			t.Fatalf("a setup of SCOPE recalled: stream %v, wanted %v, view %v, running %v", rs.Active(), c.streaming(), s.ui.busStream, r.eng.Snapshot().Running)
		}
		c.ApplySettingsView(streamed)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if n, _ := rs.counts(); n != 2 || !rs.Active() {
			t.Fatalf("a setup of the Stream view recalled: %d starts, active %v", n, rs.Active())
		}
		c.ApplySettingsView(streamed)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if n, stops := rs.counts(); n != 3 || stops != 2 || !rs.Active() {
			t.Fatalf("recalled again: %d starts, %d stops, active %v", n, stops, rs.Active())
		}
	})
}

// A setup recalled from a page or SCPI is recalled as with the scope's own keys:
// the menu open on the scope stays, the notice offers the undo, and the key that
// recalls the slot there undoes it.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-212
func TestARecallFromOutsideIsThePanels(t *testing.T) {
	r := newUndoRig(t, 2)
	c := r.c
	if err := c.saveSlot(3); err != nil {
		t.Fatal(err)
	}
	r.dirty(t)
	tapKey(c, KeyDisplay) // out of focus
	goRow(t, c, "file.setup3")
	before := r.state()
	if err := c.SharedSetups().RecallSetup(3); err != nil {
		t.Fatal(err)
	}
	if s := c.snap(); !s.ui.open {
		t.Error("the menu open on the scope closed")
	}
	if n := c.View().Notice; !strings.Contains(n, "Setup 03 recalled") || !strings.Contains(n, "setup 03, F2 to undo") {
		t.Errorf("notice %q", n)
	}
	if k := keyLabels(c)[1]; k != "Undo" {
		t.Fatalf("F2 on the slot reads %q", k)
	}
	tapKey(c, KeyF2)
	if got := r.state(); got != before {
		t.Errorf("recall undone, but%s", diffLines(before, got))
	}
	if err := c.SharedSetups().RecallSetup(9); err == nil {
		t.Error("an empty slot recalled")
	}
}

// A recall switches off the mask test and the zone trigger, which are of the
// picture before it, keeps the mask and the zones, and says so; a slot that is
// empty leaves them on.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-014
func TestARecallEndsTheMaskTestAndTheZones(t *testing.T) {
	c, eng, _ := newC(t)
	c.SetSetupMemory(&memSlots{saved: map[int]bool{4: true}})
	eng.set(func(st *instrument.Stats) { st.MaskSet, st.MaskMode = true, 2 })
	if err := c.recallSlot(5); err == nil || eng.Snapshot().MaskMode != 2 {
		t.Fatalf("an empty slot: %v, mask mode %d", err, eng.Snapshot().MaskMode)
	}
	if err := c.recallSlot(4); err != nil {
		t.Fatal(err)
	}
	if st := eng.Snapshot(); st.MaskMode != 0 || !st.MaskSet {
		t.Errorf("after the recall: mask mode %d, mask kept %v", st.MaskMode, st.MaskSet)
	}
	if n := c.View().Notice; !strings.Contains(n, "mask test off") {
		t.Errorf("notice %q", n)
	}

	c, m, _ := halRig(t, 2)
	c.SetSetupMemory(&memSlots{saved: map[int]bool{4: true}})
	_ = m.Change(func(s *instrument.State) error {
		s.Zones, s.ZoneMode = []instrument.Zone{{}}, instrument.ZoneOff+1
		return nil
	})
	if err := c.SharedSetups().RecallSetup(4); err != nil {
		t.Fatal(err)
	}
	if s := m.State(); s.ZoneMode != instrument.ZoneOff || len(s.Zones) != 1 {
		t.Errorf("after the recall: zone mode %d, %d zones", s.ZoneMode, len(s.Zones))
	}
	if n := c.View().Notice; !strings.Contains(n, "zone trigger off") {
		t.Errorf("notice %q", n)
	}
}

// A measurement added from outside (SCPI's PACU) is chosen as with its row: that
// parameter on that channel, beside those chosen before.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-217
func TestAddMeasChoosesTheMeasurement(t *testing.T) {
	c, _, _ := newC(t)
	for i := range meas.Params {
		p := &meas.Params[i]
		if got, want := measIndex(p.Shown()) >= 0, p.Name != "NDUTY"; got != want {
			t.Errorf("%s (%q) is shown: %v, want %v", p.Name, p.Shown(), got, want)
		}
	}
	pk, fr := measIndex("pkpk"), measIndex("freq")
	for _, x := range []struct {
		id string
		ch int
	}{{"pkpk", 0}, {"freq", 0}, {"pkpk", 1}, {"freq", 0}} {
		if !c.AddMeas(x.id, x.ch) {
			t.Fatalf("%s of C%d refused", x.id, x.ch+1)
		}
	}
	if want := []measItem{{ch: 0, param: fr}, {ch: 0, param: pk}, {ch: 1, param: pk}}; !slices.Equal(c.meas, want) || !c.showMeas {
		t.Errorf("chosen %+v, want %+v; shown %v", c.meas, want, c.showMeas)
	}
	if c.AddMeas("", 0) || c.AddMeas("pkpk", 7) {
		t.Error("a measurement the scope has not was taken")
	}
}

// A call from outside that is told the panel is busy is not made later all the
// same; one that has begun is waited for.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-212
func TestACallGivenUpIsNotMadeLater(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, _, _ := newC(t)
		c.looping.Store(true) // and the loop held by something
		ran := 0
		if c.onPanel(func() { ran++ }) || c.InjectButtonWait("defaultsetup", time.Second) {
			t.Fatal("a held panel took the call")
		}
		if n := len(c.inject); n != 2 {
			t.Fatalf("%d calls wait for the panel, want both", n)
		}
		c.mu.Lock()
		c.zoom = 5
		c.mu.Unlock()
		for range 2 {
			(<-c.inject)()
		}
		if ran != 0 || c.zoom != 5 {
			t.Errorf("made after all: the call %d times, zoom %d", ran, c.zoom)
		}
		go func() { (<-c.inject)() }()
		if !c.onPanel(func() { time.Sleep(6 * time.Second); ran++ }) || ran != 1 {
			t.Errorf("a slow call was not waited for: made %d times", ran)
		}
	})
}

// PRINT from a page on a scope with the touch layout says in the status's notice
// how it ended, in the words the page waits for.
// TRLC-LINKS: REQ-DSO-314, REQ-DSO-417
func TestPrintOnTheTouchLayoutTellsThePage(t *testing.T) {
	r := newHDHand(t)
	r.draw()
	var fail error
	r.c.SetHardcopy(func() (string, error) { return "SDS0007.png", fail })
	print1 := func() string {
		t.Helper()
		r.key(KeyPrint)
		for i := 0; i < 500 && len(r.h.saved) == 0; i++ {
			time.Sleep(time.Millisecond)
		}
		r.h.Tick()
		return r.c.PanelStatus().Notice
	}
	if n := print1(); n != "Print · screenshot saved to USB · SDS0007.png" {
		t.Errorf("a picture saved: %q", n)
	}
	fail = errors.New("no USB stick")
	if n := print1(); n != "Print failed: no USB stick" {
		t.Errorf("a picture not saved: %q", n)
	}
	r.c.SetHardcopy(nil)
	r.key(KeyPrint)
	if n := r.c.PanelStatus().Notice; !strings.HasPrefix(n, "Print unavailable") {
		t.Errorf("no place for a picture: %q", n)
	}
}

// sweepDone waits for the AUTO under way, in a bubble.
// TRLC-LINKS: REQ-DSO-137
func sweepDone(t *testing.T, c *Controller) {
	t.Helper()
	for end := time.Now().Add(time.Minute); c.AutosetBusy(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("AUTO does not end")
		}
	}
}

// An AUTO that ends without a fit puts Single back too: one that waited is armed
// again, one taken is stopped, and the next Run goes to the mode it replaced.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-011
func TestAutoPutsSingleBack(t *testing.T) {
	for _, taken := range []bool{false, true} {
		for _, norm := range []bool{false, true} {
			c, m, _ := halRig(t, 2)
			m.SetRunning(true)
			m.SetNorm(norm)
			m.SetSingle()
			if taken {
				m.OwnerStop(true)
			}
			was := m.Snapshot()
			e := c.autoEntryNow()
			c.eng.SetNorm(false)
			c.eng.SetRunning(true)
			c.restoreAuto(e, false)
			if st := m.Snapshot(); st.Single != was.Single || st.Running != was.Running || st.Norm != was.Norm {
				t.Errorf("shot taken %v: single %v running %v normal %v, was %v %v %v", taken, st.Single, st.Running, st.Norm, was.Single, was.Running, was.Norm)
			}
			c.mu.Lock()
			if c.single != was.Single || c.running != was.Running {
				t.Errorf("shot taken %v: the panel has single %v, running %v", taken, c.single, c.running)
			}
			c.mu.Unlock()
			if m.SetRunning(true); m.Snapshot().Norm != norm {
				t.Errorf("shot taken %v: the next Run is Normal %v, want %v", taken, m.Snapshot().Norm, norm)
			}
		}
	}
}

// AUTO in COMPARE, which sweeps nothing, leaves the serial trigger's match.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224
func TestAutoInCompareKeepsTheMatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newViewRig(t)
		c := r.c
		r.show(toneFrame(""))
		if err := c.setMatchTokens([]string{"48", "69"}); err != nil {
			t.Fatal(err)
		}
		if err := c.replaceRef(0); err != nil {
			t.Fatal(err)
		}
		before := tokensOf(c.serialTrig().SerialConfig())
		c.mu.Lock()
		c.ui.ws = wsview.Compare
		c.mu.Unlock()
		c.autoset()
		sweepDone(t, c)
		if n := c.View().Notice; !strings.HasPrefix(n, "AUTO (COMPARE)") {
			t.Fatalf("not COMPARE's own AUTO: %q", n)
		}
		if got := tokensOf(c.serialTrig().SerialConfig()); len(before) == 0 || !slices.Equal(got, before) {
			t.Errorf("the match is %q, was %q", got, before)
		}
	})
}

// AUTO that framed the signal ends the zoom, and its Undo, on the menu row and for
// a page alike, puts all it changed back; a setting changed since ends the offer.
// AUTO without a signal leaves the zoom.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-137
func TestAutoCanBeUndone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sq, dead := square(1e6, 0, 3.3), false
		b := newSimBench(t, func(tt, _ float64, _ int) float64 {
			if dead {
				return 0
			}
			return sq(tt)
		})
		c := b.c
		_ = c.setZoom(10)
		_ = c.setZoomOff(.2)
		set(t, c, "trig.mode", "Normal")
		was := c.setupMarkNow()
		zoom := func() (int, float64) { s := c.snap(); return s.zoom, s.zoomOff }
		c.runAuto()
		sweepDone(t, c)
		if z, _ := zoom(); z != 1 {
			t.Errorf("AUTO left the zoom at %d", z)
		}
		if n := c.View().Notice; !strings.HasPrefix(n, "AUTO: 2 cycles") || !strings.HasSuffix(n, autoUndoHow) {
			t.Errorf("notice %q", n)
		}
		if !c.PanelStatus().AutosetUndo {
			t.Error("the status offers no undo")
		}
		goRow(t, c, "sys.autoset")
		if k := c.PanelStatus().FKeys; len(k) < 2 || k[1].Label != "Undo" || k[1].Dim {
			t.Errorf("the row's keys: %+v", k)
		}
		if res := c.SheetAction("sys.autoset", "undo"); !res.OK {
			t.Fatalf("undo: %+v", res)
		}
		if c.setupMarkNow() != was {
			t.Error("undone, but a setting differs")
		}
		if z, off := zoom(); z != 10 || off != .2 {
			t.Errorf("undone, but the zoom is %d at %g", z, off)
		}
		if res := c.SheetAction("sys.autoset", "undo"); res.OK {
			t.Error("undone twice")
		}
		c.runAuto()
		sweepDone(t, c)
		set(t, c, "trig.mode", "Normal")
		if res := c.SheetAction("sys.autoset", "undo"); res.OK || !strings.Contains(res.Error, "a setting changed since") {
			t.Errorf("a setting changed after AUTO: %+v", res)
		}
		_ = c.setZoom(5)
		dead = true
		c.runAuto()
		sweepDone(t, c)
		if z, _ := zoom(); z != 5 || c.PanelStatus().AutosetUndo {
			t.Errorf("no signal: zoom %d, undo offered %v", z, c.PanelStatus().AutosetUndo)
		}
	})
}

// zoneBench is an engine with a zone trigger that notes how the captures of AUTO
// find the zones, the mask test and the holdoff.
type zoneBench struct {
	*fakeEng
	zone int
}

// TRLC-LINKS: REQ-DSO-014
func (e *zoneBench) SetZoneMode(m int) {
	e.zone = m
	e.set(func(st *instrument.Stats) { st.ZoneMode = m })
}

// AUTO switches off what keeps captures from it - the zone trigger, a mask test
// that stops at a fail, a holdoff longer than it waits - and puts it back, saying
// so; nothing else of the kind is touched.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-014
func TestAutoSuspendsWhatKeepsCapturesAway(t *testing.T) {
	c, eng, _ := newC(t)
	withClock(c)
	e := &zoneBench{fakeEng: eng}
	c.eng = e
	state := func() [3]float64 {
		st := e.Snapshot()
		return [3]float64{float64(st.ZoneMode), float64(st.MaskMode), st.HoldoffS}
	}
	for _, x := range []struct {
		zone, mask int
		hold       float64
		during     [3]float64
		says       string
	}{
		{1, 2, 10, [3]float64{}, "zone trigger, mask test and holdoff on again"},
		{0, 0, 5, [3]float64{}, "holdoff on again"},
		{0, 1, 1, [3]float64{0, 1, 1}, ""},
	} {
		c.eng.SetMaskMode(x.mask)
		e.SetZoneMode(x.zone)
		c.eng.SetHoldoff(x.hold)
		was := state()
		c.toast("AUTO: 2 cycles", time.Second)
		back := c.autoSuspend(c.autoEntryNow())
		if got := state(); got != x.during {
			t.Errorf("%+v: during AUTO %v", x, got)
		}
		back()
		if got := state(); got != was {
			t.Errorf("%+v: after AUTO %v, was %v", x, got, was)
		}
		if n := c.View().Notice; n != strings.TrimSuffix("AUTO: 2 cycles · "+x.says, " · ") {
			t.Errorf("%+v: notice %q", x, n)
		}
	}
}

// The page's AUTO leaves the menu open on the scope, as the phone's does; the
// scope's own key closes it.
// TRLC-LINKS: REQ-DSO-226, REQ-DSO-211
func TestAPagesAutoLeavesTheMenu(t *testing.T) {
	c, _, _ := newC(t)
	c.frameFn = nil // no sweep: the press alone
	goRow(t, c, "trig.level")
	if !c.InjectAutoFor("scope") {
		t.Fatal("not queued")
	}
	(<-c.inject)()
	if s := c.snap(); !s.ui.open || c.apiDepth != 0 {
		t.Errorf("after the page's AUTO: menu open %v, depth %d", s.ui.open, c.apiDepth)
	}
	press(t, c, "auto")
	if c.snap().ui.open {
		t.Error("the scope's own key left it open")
	}
}

// SOUND's AUTO cancelled puts the V/div and the offsets back and says so.
// TRLC-LINKS: REQ-DSO-273, REQ-DSO-137
func TestSoundAutoCancelledPutsTheScaleBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tone := func(t float64) float64 { return 2*math.Sin(2*math.Pi*440*t) + .5 }
		e, fe := newSoundEng([2]func(float64) float64{tone, tone}, 1), &fakeFE{idx: [2]int{8, 8}}
		e.next = len(e.q[0])
		c := newCtl(e, fe, testTdivs, 500e-6, t.Logf)
		c.setVdiv(0, 3)
		c.lv.SetOffset(0, -.3)
		idx, off := c.vposs(), fe.OffsetReqV(0)
		stop := make(chan struct{})
		done := make(chan struct{})
		go func() { c.soundAutoFit(stop); close(done) }()
		time.Sleep(500 * time.Millisecond) // one reading
		if c.vposs() == idx && fe.OffsetReqV(0) == off {
			t.Fatal("the fit changed nothing yet: the test proves nothing")
		}
		close(stop)
		<-done
		if c.vposs() != idx || fe.OffsetReqV(0) != off {
			t.Errorf("V/div %v (was %v), offset %g (was %g)", c.vposs(), idx, fe.OffsetReqV(0), off)
		}
		if n := c.View().Notice; !strings.HasPrefix(n, "AUTO cancelled") {
			t.Errorf("notice %q", n)
		}
	})
}

// An envelope capture that waits for a note ends as SOUND is left everywhere, as
// the scope is used for something else and at Default Setup, and holds the audio
// stream no longer; one waited for in SOUND goes on.
// TRLC-LINKS: REQ-DSO-268, REQ-DSO-277
func TestAWaitingEnvelopeLetsGoOfTheScope(t *testing.T) {
	silence := func(float64) float64 { return 0 }
	for _, x := range []struct {
		name string
		do   func(c *Controller, now *time.Time)
		kept bool
	}{
		{"waiting on the page", func(*Controller, *time.Time) {}, true},
		{"the page gone", func(_ *Controller, now *time.Time) { *now = now.Add(2 * soundPageFor) }, false},
		{"a key of the scope outside SOUND", func(c *Controller, _ *time.Time) { c.snd.lcdTake(false) }, false},
		{"Default Setup", func(c *Controller, _ *time.Time) { c.DefaultSetup() }, false},
	} {
		e := newSoundEng([2]func(float64) float64{silence, silence}, 2)
		c := newCtl(e, &fakeFE{idx: [2]int{8, 8}}, testTdivs, 500e-6, t.Logf)
		if !c.SoundRemoteLease("web", func() {}) {
			t.Fatal("the page is refused")
		}
		now := time.Now()
		c.snd.arm(true)
		e.run(c, soundTick, &now)
		x.do(c, &now)
		e.lease = time.Time{}
		e.run(c, soundTick, &now)
		if got := c.SoundReport(false, false).ADSR; (got == adsrArmed) != x.kept || e.lease.IsZero() == x.kept {
			t.Errorf("%s: the envelope is %q, leased %v", x.name, got, !e.lease.IsZero())
		}
	}
}

// Another bandwidth limit begins a new count of the MEASURE statistics and is
// named as why, as another V/div.
// TRLC-LINKS: REQ-DSO-312
func TestStatisticsRestartOnABandwidthLimit(t *testing.T) {
	s := &sv{nch: 2}
	was := statPopOf(s)
	key := statKey(s)
	s.bwl[1] = true
	if statKey(s) == key {
		t.Error("the count goes on over another bandwidth limit")
	}
	now := statPopOf(s)
	if got := now.changed(&was); got != "bandwidth limit changed" {
		t.Errorf("it says %q", got)
	}
}

// Zeroing the statistics, by the row or a remote's action, is told to the web
// pages, which count their own.
// TRLC-LINKS: REQ-DSO-312
func TestZeroIsToldToThePages(t *testing.T) {
	c, _, _ := newC(t)
	was := c.PanelStatus()
	if r := c.SheetAction("meas.stats", "zero"); !r.OK {
		t.Fatalf("Zero: %+v", r)
	}
	if now := c.PanelStatus(); now.StatsZeroed != was.StatsZeroed+1 || now.Seq == was.Seq {
		t.Errorf("zeroed %d times, was %d; status %d, was %d", now.StatsZeroed, was.StatsZeroed, now.Seq, was.Seq)
	}
}
