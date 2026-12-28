// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/instrument"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/sample"
)

// installTestMask puts a two-column mask in the engine with its test in mode.
// TRLC-LINKS: REQ-DSO-139, REQ-DSO-218
func installTestMask(c *Controller, mode int) {
	c.eng.SetMask(&engine.Mask{Lo: []uint8{10, 10}, Hi: []uint8{200, 200}, WinCols: 2})
	c.eng.SetMaskMode(mode)
}

// Clear mask (the COMPARE sheet, the phone's Menus) removes the mask: its
// test goes off and its counts are zeroed. With nothing to clear it is not
// available.
// TRLC-LINKS: REQ-DSO-139, REQ-DSO-218
func TestClearMaskRow(t *testing.T) {
	c, eng, _ := newC(t)
	withClock(c)
	if res := c.SheetAction("cmp.clear_mask", "clear"); res.OK {
		t.Fatalf("with no mask: %+v", res)
	}
	installTestMask(c, 2)
	eng.set(func(st *instrument.Stats) { st.MaskPass, st.MaskFail = 40, 2 })
	res := c.SheetAction("cmp.clear_mask", "clear")
	st := eng.Snapshot()
	if !res.OK || st.MaskSet || st.MaskMode != 0 || st.MaskPass != 0 || st.MaskFail != 0 || !strings.HasPrefix(res.Notice, "Mask cleared") {
		t.Fatalf("clear: %+v, the engine's mask %v, mode %d, pass %d, fail %d", res, st.MaskSet, st.MaskMode, st.MaskPass, st.MaskFail)
	}
}

// COMPARE's MASK row push steps the test of a mask that exists: off,
// counting, stop on fail, off again, each named before the push, and never
// removes the mask however often it is pressed.
// TRLC-LINKS: REQ-DSO-139, REQ-DSO-218
func TestCompareMaskPushKeepsTheMask(t *testing.T) {
	c, eng, _ := newC(t)
	withClock(c)
	c.mu.Lock()
	c.ui.cmpRow = cmpMask
	c.mu.Unlock()
	installTestMask(c, 0)
	for i := range 7 {
		want := []struct {
			text string
			mode int
		}{{"push: count", 1}, {"push: stop on fail", 2}, {"push: test off", 0}}[i%3]
		if got := cmpActionText(c.snap(), cmpMask); got != want.text {
			t.Fatalf("push %d, before mode %d: %q, want %q", i, want.mode, got, want.text)
		}
		c.cmpAction()
		if st := eng.Snapshot(); !st.MaskSet || st.MaskMode != want.mode || eng.mask == nil {
			t.Fatalf("push %d, after %q: mask %v mode %d", i, want.text, st.MaskSet, st.MaskMode)
		}
	}
}

// A mask build running when the mask is cleared installs nothing when it
// ends, though its frames would make one.
// TRLC-LINKS: REQ-DSO-139
func TestClearStopsAMaskBuild(t *testing.T) {
	c, eng, _ := newC(t)
	var seq uint64
	c.SetFrameSource(func(fn func(*sample.Frame)) {
		seq++
		n := 64
		sig := make([]uint8, n)
		for i := range sig {
			sig[i] = 100
			if i >= n/2 {
				sig[i] = 180
			}
		}
		fn(&sample.Frame{Seq: seq, WinPoints: n, TriggerAt: float64(n / 2), SampleS: 2e-9, Snapshot: sample.Settings{TdivS: 1e-6}, Traces: []sample.Trace{{Codes8: sig, Valid: n}, {Ch: 1, Codes8: sig, Valid: n}}})
	})
	c.mu.Lock()
	gen := c.maskGen
	c.mu.Unlock()
	c.clearMask()
	c.maskBuildRun(gen, 8, 1, 2, 0, .5)
	if eng.Snapshot().MaskSet {
		t.Fatal("a build started before Clear mask installed its mask")
	}
	c.mu.Lock()
	gen = c.maskGen
	c.mu.Unlock()
	c.maskBuildRun(gen, 8, 1, 2, 0, .5)
	if !eng.Snapshot().MaskSet {
		t.Fatal("a build after the clear installed nothing: the test's frames make no mask")
	}
}

// DEFAULT SETUP clears the mask and the serial trigger's match: no bytes,
// any I2C address and direction, as a trigger never armed; the bus settings
// return to power-on with the decoder (SENT showed the last bus's rate).
// TRLC-LINKS: REQ-DSO-139, REQ-DSO-013
func TestDefaultSetupClearsMatchAndMask(t *testing.T) {
	c, eng, _ := newC(t)
	withClock(c)
	c.SheetSet("bus.protocol", nil, "I2C")
	c.SheetSet("bus.i2c_address", nil, "0x50")
	c.SheetSet("bus.protocol", nil, "UART")
	c.mu.Lock()
	c.decBaud, c.decChA, c.decChB, c.decCPOL = 999873, 1, 0, true // the bus found before
	c.mu.Unlock()
	if res := c.SheetSet("bus.match", nil, "AA"); !res.OK {
		t.Fatalf("match: %+v", res)
	}
	installTestMask(c, 1)
	res := c.SheetAction("sys.default", "")
	p := eng.SerialConfig()
	if !res.OK || len(p.Bytes) != 0 || len(p.Pattern) != 0 || p.Addr != -1 || p.RW != 2 || rowText(c, "bus.match") != "any byte" {
		t.Fatalf("Default setup: %+v, the match %+v, the row %q", res, p, rowText(c, "bus.match"))
	}
	if st := eng.Snapshot(); st.MaskSet || st.MaskMode != 0 {
		t.Fatalf("Default setup kept the mask: set %v mode %d", st.MaskSet, st.MaskMode)
	}
	// the bus settings return to power-on: a bus found later starts afresh
	c.mu.Lock()
	baud, chA, chB, cpol, cpha := c.decBaud, c.decChA, c.decChB, c.decCPOL, c.decCPHA
	c.mu.Unlock()
	if baud != 115200 || chA != 0 || chB != 1 || cpol || cpha {
		t.Fatalf("bus after default setup: %d baud, C%d/C%d, cpol %v cpha %v", baud, chA+1, chB+1, cpol, cpha)
	}
}

// DEFAULT SETUP clears the installed zones as well as turning the zone trigger
// off, so no old zone rectangles stay on the display or in the status; undoing
// the key within the offer puts both back.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-014
func TestDefaultSetupClearsZones(t *testing.T) {
	c, m, _ := halRig(t, 2)
	withClock(c)
	want := []instrument.Zone{
		{DtLoS: -1e-6, DtHiS: 1e-6, VLo: -0.5, VHi: 0.5, Ch: 0},
		{DtLoS: 2e-6, DtHiS: 4e-6, VLo: 0.2, VHi: 0.8, Avoid: true, Ch: 1},
	}
	m.SetZones(want)
	m.SetZoneMode(instrument.ZoneTrigger)
	if len(c.HUD(2).Zones) != len(want) {
		t.Fatalf("before default setup: HUD shows %d zones, want %d", len(c.HUD(2).Zones), len(want))
	}
	c.DefaultSetup()
	if st := m.Snapshot(); st.ZoneMode != instrument.ZoneOff || st.ZoneCount != 0 || len(m.Zones()) != 0 || len(c.HUD(2).Zones) != 0 {
		t.Fatalf("after default setup: mode %d count %d zones %d hud %d", st.ZoneMode, st.ZoneCount, len(m.Zones()), len(c.HUD(2).Zones))
	}
	// KeyDefaultSetup clears them too, and pressing again within the offer puts them back
	m.SetZones(want)
	m.SetZoneMode(instrument.ZoneTrigger)
	tapKey(c, KeyDefaultSetup)
	if st := m.Snapshot(); st.ZoneMode != instrument.ZoneOff || st.ZoneCount != 0 || len(m.Zones()) != 0 || len(c.HUD(2).Zones) != 0 {
		t.Fatalf("after Default Setup key: mode %d count %d zones %d hud %d", st.ZoneMode, st.ZoneCount, len(m.Zones()), len(c.HUD(2).Zones))
	}
	tapKey(c, KeyDefaultSetup)
	if st := m.Snapshot(); st.ZoneMode != instrument.ZoneTrigger || st.ZoneCount != len(want) || len(m.Zones()) != len(want) || len(c.HUD(2).Zones) != len(want) {
		t.Fatalf("after Default Setup undo: mode %d count %d zones %d hud %d", st.ZoneMode, st.ZoneCount, len(m.Zones()), len(c.HUD(2).Zones))
	}
}

// A master's mask is built from the live raw captures after it, in their
// geometry, as the MASK row builds one: on the SRAM images the averaged master
// is a filtered record at 256 ns while the live captures are peak-detect
// readouts at 488 ns over another window, and averaging flattens the ringing
// every raw capture shows. Averaged captures still in flight are not part of
// it, a live capture passes it, the test starts in the master's mode, and a
// clear while it builds drops it.
// TRLC-LINKS: REQ-DSO-218, REQ-DSO-139
func TestMasterMaskFromLiveCaptures(t *testing.T) {
	synctest.Test(t, testMasterMaskFromLiveCaptures)
}

// testMasterMaskFromLiveCaptures is TestMasterMaskFromLiveCaptures in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-218, REQ-DSO-139
func testMasterMaskFromLiveCaptures(t *testing.T) {
	wave := func(tS float64) uint8 { // a UART-like line: 8.68 us bits
		if bit := int(math.Floor(tS/8.68e-6)) + 1000; bit%3 == 0 || bit%7 == 1 {
			return 60
		}
		return 200
	}
	frame := func(n, win int, edge, sampleS float64, peak bool, filter string) *sample.Frame {
		sig := make([]uint8, n)
		for i := range sig {
			sig[i] = wave((float64(i) - edge) * sampleS)
		}
		f := &sample.Frame{WinPoints: win, TriggerAt: edge, SampleS: sampleS, Cond: sample.Conditioning{Filter: filter}, Snapshot: sample.Settings{TdivS: 100e-6}, Traces: []sample.Trace{{Codes8: sig, Valid: n}, {Ch: 1, Codes8: sig, Valid: n}}}
		if peak {
			f.Content, f.Flags = sample.PeakPairs, sample.Ordered
		}
		return f
	}
	master := frame(4721, 3906, 2408, 256e-9, false, "CIC3 + compensated FIR; block average 64/64 (waveform aligned)")
	live := frame(4096, 2049, 1355, 488e-9, true, "peak-detect display readout")
	start := func(prevMask int, feed func(seq uint64) *sample.Frame) (*Controller, *fakeEng) {
		c, eng, _ := newC(t)
		var seq uint64
		var mu sync.Mutex
		c.SetFrameSource(func(fn func(*sample.Frame)) {
			mu.Lock()
			seq++
			f := *feed(seq)
			f.Seq = seq
			mu.Unlock()
			fn(&f)
		})
		c.mu.Lock()
		c.maskN = 8
		c.stack = &stackState{n: 64, src: 0, prevMode: 0, prevAvg: 16, prevMask: prevMask}
		c.mu.Unlock()
		c.stackFinish(master)
		return c, eng
	}
	built := func(eng *fakeEng) bool {
		for range 100 {
			if eng.Snapshot().MaskSet {
				return true
			}
			time.Sleep(20 * time.Millisecond)
		}
		return false
	}

	// the averaged captures first, then the live ones
	c, eng := start(2, func(seq uint64) *sample.Frame {
		if seq <= 3 {
			return master
		}
		return live
	})
	if !built(eng) {
		t.Fatal("no mask from the live captures after the master")
	}
	m := eng.mask
	if m == nil || !m.FrameIdent || m.WinCols != 2049 || m.SampleS != 488e-9 || !m.PeakDetect || m.TdivS != 100e-6 || eng.Snapshot().MaskMode != 2 {
		t.Fatalf("the master's mask %+v, test mode %d: want the live geometry, stop on fail", m, eng.Snapshot().MaskMode)
	}
	left := int(math.Round(live.TriggerAt - float64(m.WinCols)*0.5))
	for j := range m.WinCols {
		if v := live.Codes8(0)[left+j]; v < m.Lo[j] || v > m.Hi[j] {
			t.Fatalf("column %d: the live sample %d is outside its master's mask [%d, %d]", j, v, m.Lo[j], m.Hi[j])
		}
	}
	if err := c.clearRefs(); err != nil {
		t.Fatal(err)
	}
	if got := rowByID["cmp.stack_master"].status(c.snap()); got != "none" {
		t.Fatalf("after Clear refs the master row says %q", got)
	}

	// Clear mask while it builds: nothing is installed
	c, eng = start(0, func(uint64) *sample.Frame { return live })
	c.clearMask()
	if built(eng) {
		t.Fatal("Clear mask while the master's mask was built: installed anyway")
	}
}

// DEFAULT SETUP returns the channels to full bandwidth and the right way up:
// no 20 MHz limit stays on after it.
// TRLC-LINKS: REQ-DSO-136
func TestDefaultSetupClearsBWLimitAndInvert(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	for _, row := range []string{"ch1.bwl", "ch2.bwl", "ch1.invert", "ch2.invert"} {
		if res := c.SheetSet(row, nil, "On"); !res.OK {
			t.Fatalf("%s: %+v", row, res)
		}
	}
	if res := c.SheetAction("sys.default", ""); !res.OK {
		t.Fatalf("default setup: %+v", res)
	}
	for _, row := range []string{"ch1.bwl", "ch2.bwl", "ch1.invert", "ch2.invert"} {
		if got := rowText(c, row); got != "Off" {
			t.Errorf("%s after default setup: %q", row, got)
		}
	}
}

// DEFAULT SETUP returns the pulse, slope and video settings to their power-on
// values: a pulse width "> 13 us", a 12-30 ns slope and NTSC line 10 set from
// the web do not stay after it.
// TRLC-LINKS: REQ-DSO-136
func TestDefaultSetupResetsTheQualifiers(t *testing.T) {
	c, eng, _ := newC(t)
	eng.SetPulseParams(0.3, 0, 13000, 2)
	eng.SetSlopeParams(0.1, 0.9, 12, 30, 3)
	eng.SetVideoParams(1, 10, false)
	c.SheetSet("trig.type", nil, "Pulse")
	if rowText(c, "trig.pulse_max") != "13us" {
		t.Fatalf("the web's pulse width: %q", rowText(c, "trig.pulse_max"))
	}
	c.DefaultSetup()
	q := eng.Snapshot().TrigQual
	if q.PulseLvl != 0.5 || q.PulseMinNs != 100 || q.PulseMaxNs != 1000 || q.PulseCond != 0 || q.SlopeLo != 0.2 || q.SlopeHi != 0.8 ||
		q.SlopeMinNs != 100 || q.SlopeMaxNs != 1000 || q.SlopeCond != 0 || q.VideoStd != 0 || q.VideoLine != 0 || !q.VideoNeg {
		t.Fatalf("after default setup: %+v", q)
	}
	for row, want := range map[string]string{
		"trig.type": "Edge", "trig.pulse_when": "Any", "trig.pulse_max": "1us", "trig.slope_when": "Any",
		"trig.video_std": "PAL", "trig.video_sync": "Negative",
	} {
		if got := rowText(c, row); got != want {
			t.Errorf("%s after default setup: %q, want %q", row, got, want)
		}
	}
}

// A mask build ends, and its row says why, on the captures it sees and not on
// a clock: captures that keep coming with none locked, none coming, the scope
// stopped. A trigger every eight seconds builds its mask.
// TRLC-LINKS: REQ-DSO-139
func TestMaskBuildEndsOnItsCaptures(t *testing.T) {
	for _, x := range []struct {
		name   string
		every  time.Duration // a capture comes so often (0: never)
		locked bool
		stopAt uint64 // the scope is stopped after so many captures
		want   string
	}{
		{"free-running", 25 * time.Millisecond, false, 0, "build failed - no locked frames: put the trigger level on the signal"},
		{"free-running, slowly", 3 * time.Second, false, 0, "build failed - no locked frames: put the trigger level on the signal"},
		{"no captures", 0, true, 0, "build failed - no captures come"},
		{"stopped", 100 * time.Millisecond, true, 10, "build failed - the scope was stopped"},
		{"a trigger every 8 s", 8 * time.Second, true, 0, "ready"},
	} {
		t.Run(x.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, eng, _ := newC(t)
				eng.SetRunning(true)
				t0 := time.Now()
				c.SetFrameSource(func(fn func(*sample.Frame)) {
					f := smallFrame()
					f.Seq = 1
					if x.every > 0 {
						f.Seq += uint64(time.Since(t0) / x.every)
					}
					if x.stopAt > 0 && f.Seq >= x.stopAt {
						f.Seq = x.stopAt
						eng.SetRunning(false)
					}
					if !x.locked {
						f.TriggerAt, f.Status.Triggered = -1, false
					}
					fn(f)
				})
				c.mu.Lock()
				c.maskBuilding, c.maskAutoTest = true, false
				gen := c.maskGen
				c.mu.Unlock()
				c.maskBuildRun(gen, 32, 1, 2, 0, .5)
				if got := rowModel(c.snap(), rowByID["cmp.build_mask"]).Text; got != x.want {
					t.Fatalf("after %v the row says %q, want %q", time.Since(t0), got, x.want)
				}
			})
		})
	}
}

// A build that makes no mask leaves nothing behind: a later build does not
// test by itself, and the mask test a master switched off while it averaged
// goes on with the mask still there.
// TRLC-LINKS: REQ-DSO-139, REQ-DSO-218
func TestAFailedMaskBuildLeavesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, eng, fe := newC(t)
		eng.SetRunning(true)
		c.SetFrameSource(func(fn func(*sample.Frame)) { fn(smallFrame()) }) // one capture, no more
		flags := func(when string) {
			t.Helper()
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.maskBuilding || c.maskAutoTest || c.maskAutoMode != 0 || c.maskBack != 0 {
				t.Errorf("%s: building %v, tests by itself %v, mode %d, back to %d", when, c.maskBuilding, c.maskAutoTest, c.maskAutoMode, c.maskBack)
			}
		}
		_ = fe.SetCoupling(0, dsp.CoupleAC)
		c.mu.Lock()
		c.maskAutoTest = true
		c.mu.Unlock()
		c.maskBuildStart()
		flags("AC coupling")
		_ = fe.SetCoupling(0, dsp.CoupleDC)

		installTestMask(c, 0) // its test was at 2 before the master
		c.mu.Lock()
		c.stack = &stackState{n: 64, src: 0, prevAvg: 16, prevMask: 2}
		c.mu.Unlock()
		c.stackFinish(smallFrame())
		synctest.Wait()
		time.Sleep(captureGap + time.Minute)
		synctest.Wait()
		flags("no captures after the master")
		if st := eng.Snapshot(); !st.MaskSet || st.MaskMode != 2 {
			t.Errorf("the mask from before: set %v, test %d, want its test on again (2)", st.MaskSet, st.MaskMode)
		}
	})
}

// A mask is not built on a clipped trace: the converter's end hides what the
// signal does past it, and the mask would pass it.
// TRLC-LINKS: REQ-DSO-139, REQ-DSO-311
func TestNoMaskOfAClippedTrace(t *testing.T) {
	c, e, _ := newC(t)
	var seq uint64
	c.SetFrameSource(func(fn func(*sample.Frame)) {
		seq++
		f := smallFrame()
		f.Seq, f.TriggerAt = seq, float64(f.Len()/2)
		for i := range f.Codes8(0) {
			f.Codes8(0)[i] = uint8(128 + 127*(i/8%2))
		}
		fn(f)
	})
	refused := func(when string) {
		t.Helper()
		if got := rowModel(c.snap(), rowByID["cmp.build_mask"]).Text; got != "build failed - C1 is clipped: raise its V/div" {
			t.Errorf("%s the row says %q", when, got)
		}
	}
	c.maskBuildStart()
	refused("at once")
	c.mu.Lock()
	building := c.maskBuilding
	c.maskBuilding = true
	gen := c.maskGen
	c.maskMsg = ""
	c.mu.Unlock()
	if building {
		t.Error("a build began")
	}
	c.maskBuildRun(gen, 8, 1, 2, 0, .5)
	refused("clipped during the build")
	if e.Snapshot().MaskSet {
		t.Error("a mask of the clipped trace is set")
	}
}

// DEFAULT SETUP returns the mask build's frames and tolerance and super-res's
// channel, grid and stop to their factory values (a restart keeps them), and
// the trigger level to 0 V with no display invert wired (the level's reset
// does not depend on the invert).
// TRLC-LINKS: REQ-DSO-136
func TestDefaultSetupResetsMaskBuildAndSuperres(t *testing.T) {
	c, eng, _ := newC(t) // no inverter
	for row, text := range map[string]string{
		"cmp.mask_frames": "128", "cmp.mask_tol": "12pt/20cd", "acq.sr_channel": "C2",
		"acq.sr_grid": "x64", "acq.sr_stop": "Time",
	} {
		if res := c.SheetSet(row, nil, text); !res.OK {
			t.Fatalf("%s %s: %+v", row, text, res)
		}
	}
	eng.SetTrigLevelCode(30000)
	c.DefaultSetup()
	for row, want := range map[string]string{
		"cmp.mask_frames": "32", "cmp.mask_tol": "5pt/8cd", "acq.sr_channel": "C1",
		"acq.sr_grid": "x32", "acq.sr_stop": "Bits", "acq.sr_target": "4",
	} {
		if got := rowText(c, row); got != want {
			t.Errorf("%s after default setup: %q, want %q", row, got, want)
		}
	}
	if got := eng.Snapshot().TrigCode; got != 31437 {
		t.Errorf("trigger level code after default setup %d, want 31437 (0 V)", got)
	}
}

// fakeEng's precision rate: DEFAULT SETUP sets the engine's own.
// TRLC-LINKS: REQ-DSO-136
func (f *fakeEng) SetPrecisionRate(hz float64) float64 {
	f.set(func(st *instrument.Stats) { st.PrecisionRateHz = hz })
	return hz
}

// DEFAULT SETUP restores every setting to power-on, each row's own default
// (its Position push) included: the averaging count, ERES length, precision
// rate and roll mode, the chosen measurements, the FFT source, the master's
// depth and the stream's stop.
// TRLC-LINKS: REQ-DSO-136
func TestDefaultSetupRestoresPowerOnSettings(t *testing.T) {
	c, eng, _ := newC(t)
	for id, v := range map[string]int{
		"acq.averages": 4, "acq.eres": 3, "cmp.master_depth": 16, "meas.freq": 1, "meas.pkpk": 1,
		"view.fft_source": 1, "bus.stream_trigger": 1, "time.roll": 1,
	} {
		if err := rowByID[id].set(c, v); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	if err := rowByID["bus.stream_value"].setN(c, 0x41); err != nil {
		t.Fatal(err)
	}
	eng.SetPrecisionRate(3906250)
	c.DefaultSetup()
	for id, want := range map[string]string{
		"acq.averages": "16", "acq.eres": "15", "cmp.master_depth": "64", "meas.freq": "Off",
		"meas.pkpk": "Off", "view.fft_source": "CH1", "bus.stream_trigger": "By hand", "bus.stream_value": "0x00", "time.roll": "Chunked",
	} {
		if got := rowText(c, id); got != want {
			t.Errorf("%s after default setup: %q, want %q", id, got, want)
		}
	}
	if got := eng.Snapshot().PrecisionRateHz; got != 31.25e6 {
		t.Errorf("precision rate after default setup: %g, want 31.25e6", got)
	}
}
