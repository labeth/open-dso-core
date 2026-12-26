// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/settings"
	"github.com/labeth/open-dso-core/superres"
)

// A two-line bus picked keeps the data channel chosen; on the clock's own, the
// data goes to the channel after it, one the scope has.
// TRLC-LINKS: REQ-DSO-018
func TestATwoLineBusKeepsItsDataChannel(t *testing.T) {
	c, _, _ := halRig(t, 4)
	for _, x := range []struct{ clk, data, want int }{{0, 2, 2}, {2, 1, 1}, {2, 2, 3}, {3, 3, 0}, {1, 0, 0}} {
		c.decChA, c.decChB = x.clk, x.data
		if err := c.setDecoder(framecalc.ProtoI2C, false); err != nil {
			t.Fatal(err)
		}
		if c.decChA != x.clk || c.decChB != x.want {
			t.Errorf("clock CH%d, data CH%d: now CH%d and CH%d, want data CH%d", x.clk+1, x.data+1, c.decChA+1, c.decChB+1, x.want+1)
		}
	}
}

// Averages and ERes length take a key before their mode is on: picking one
// sets it, as their help says.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-135
func TestPickingALengthTakesTheKey(t *testing.T) {
	c, _, _ := newC(t)
	s := c.snap()
	defer s.release()
	for _, id := range []string{"acq.averages", "acq.eres"} {
		if c.unusedRow(s, rowByID[id]) {
			t.Errorf("%s: the key is refused: %q", id, c.View().Notice)
		}
	}
}

// The holdoff is the trigger's, whatever its type, and Default Setup's zero
// too.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-136
func TestTheHoldoffStaysWithTheTrigger(t *testing.T) {
	c, m, b := halRig(t, 2)
	m.SetTrigCaps(b.Trigger().Caps)
	m.OnTrigType(instrument.CarryTrigger)
	m.SetHoldoff(1e-3)
	pick := func(typ string, want float64) {
		t.Helper()
		if r := c.SheetSet("trig.type", nil, typ); !r.OK {
			t.Fatalf("%s: %+v", typ, r)
		}
		if h := m.Snapshot().HoldoffS; h != want {
			t.Errorf("%s: holdoff %g, want %g", typ, h, want)
		}
	}
	pick("Pulse", 1e-3)
	pick("Edge", 1e-3)
	c.DefaultSetup()
	pick("Pulse", 0)
}

// An armed or spent single shot is no saved setting: the trigger mode it
// replaced is; Normal set by hand is saved.
// TRLC-LINKS: REQ-DSO-089, REQ-DSO-011
func TestASingleShotIsNotSaved(t *testing.T) {
	c, m, _ := halRig(t, 2)
	saved := func() bool { return settings.Collect(as[settings.Engine](c.eng), nil, c, nil).Trigger.Norm }
	if err := c.single1(); err != nil {
		t.Fatal(err)
	}
	if saved() {
		t.Error("Auto, then SINGLE: Normal is saved")
	}
	m.OwnerStop(true)
	if saved() {
		t.Error("Auto, a shot taken: Normal is saved")
	}
	if err := c.setNorm(true); err != nil {
		t.Fatal(err)
	}
	if !saved() {
		t.Error("Normal set by hand after a shot: Auto is saved")
	}
	if err := c.single1(); err != nil {
		t.Fatal(err)
	}
	if !saved() {
		t.Error("Normal, then SINGLE: Auto is saved")
	}
}

// A setup saved while a master averages holds the acquisition the user set.
// TRLC-LINKS: REQ-DSO-089, REQ-DSO-218
func TestAMastersAveragesAreNotSaved(t *testing.T) {
	c, eng, _ := newC(t)
	eng.SetAvgCount(64)
	eng.SetAcqMode(engine.AcqAverage)
	c.mu.Lock()
	c.stack = &stackState{n: 64, prevMode: engine.AcqNormal, prevAvg: 16}
	c.mu.Unlock()
	if a := settings.Collect(eng, nil, c, nil).Acq; a.Mode != engine.AcqNormal || a.AvgCount != 16 {
		t.Errorf("while a master averages: mode %d, %d averages saved", a.Mode, a.AvgCount)
	}
	c.stackCancel("", true)
	if a := settings.Collect(eng, nil, c, nil).Acq; a.Mode != engine.AcqAverage {
		t.Errorf("no master: mode %d saved, want the one set", a.Mode)
	}
}

// A reference's or a mask's setup comes back with the type of trigger it was
// taken with, also from the store.
// TRLC-LINKS: REQ-DSO-138, REQ-DSO-224
func TestASetupTakenKeepsItsTriggerType(t *testing.T) {
	c, m, _ := halRig(t, 2) // the board refuses no type
	n := 0
	for _, a := range as[typeLister](c.eng).TrigTypes() {
		if !a.OK {
			continue
		}
		n++
		if err := m.SetTrigTypeOf(a.Type); err != nil {
			t.Fatal(err)
		}
		c.mu.Lock()
		c.refs[0] = refWave{has: true}
		c.mu.Unlock()
		s := c.takeSetup()
		c.mu.Lock()
		c.refs[0].setup = s
		c.mu.Unlock()
		c.ApplyRefs(c.RefsState())
		_ = m.SetTrigTypeOf(instrument.TrigEdge)
		c.mu.Lock()
		s = c.refs[0].setup
		c.mu.Unlock()
		c.applySetup(s)
		if got := m.State().Trigger.Type; got != a.Type {
			t.Errorf("%v came back as %v", a.Type, got)
		}
	}
	if n < 5 {
		t.Fatalf("only %d types run on the rig", n)
	}
}

// An AUTO that frames nothing leaves the type of trigger it found, a window
// trigger too (its number is the Type row's Serial on a scope of five types).
// TRLC-LINKS: REQ-DSO-137
func TestAutoPutsTheTriggerTypeBack(t *testing.T) {
	c, m, _ := halRig(t, 2)
	c.decProto = framecalc.ProtoUART
	for _, typ := range []instrument.TrigType{instrument.TrigWindow, instrument.TrigRunt, instrument.TrigVideo} {
		_ = m.SetTrigTypeOf(typ)
		e := c.autoEntryNow()
		_ = m.SetTrigTypeOf(instrument.TrigEdge)
		e.rows = nil // the rows' own way back would hide it
		c.restoreAuto(e, false)
		if st := m.State(); st.Trigger.Type != typ || st.SerialMode != 0 {
			t.Errorf("%v came back as %v, serial mode %d", typ, st.Trigger.Type, st.SerialMode)
		}
	}
	if err := c.armSerial(); err != nil {
		t.Fatal(err)
	}
	e := c.autoEntryNow()
	c.setTrigTypeIndex(c.eng.Snapshot(), 0)
	e.rows = nil
	c.restoreAuto(e, false)
	if m.State().SerialMode == 0 {
		t.Error("the armed serial trigger did not come back")
	}
}

// The trigger at the screen's left edge reads so, steps from there and is
// saved.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-213, REQ-DSO-089
func TestTheTriggerAtTheLeftEdge(t *testing.T) {
	c, m, _ := halRig(t, 2)
	at := func() float64 {
		s := c.snap()
		defer s.release()
		return rowByID["time.trig_pos"].val(s)
	}
	m.SetTrigPosFrac(0)
	if v := at(); v != 0 {
		t.Errorf("at the left edge the row reads %g %%", v)
	}
	saved := settings.Collect(as[settings.Engine](c.eng), nil, nil, nil)
	c.trigPosTurn(1)
	if v := at(); v != 1 {
		t.Errorf("one step from the left edge: %g %%", v)
	}
	settings.Apply(saved, as[settings.Engine](c.eng), nil, nil, nil, nil)
	if v := at(); v != 0 {
		t.Errorf("restored: %g %%", v)
	}
	m.SetTrigPosFrac(.3)
	settings.Apply(settings.Settings{TdivS: 1e-3}, as[settings.Engine](c.eng), nil, nil, nil, nil)
	if v := at(); v != 30 {
		t.Errorf("a file without a position moved it to %g %%", v)
	}
}

// AUTO pressed with no channel on switches them on to look, leaves those on that
// it framed, and puts them off again, the trigger on its own, when it ends without
// a fit. A channel off beside one that is on stays off.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-300
func TestAutoWithNoChannelOnSwitchesThemOn(t *testing.T) {
	c, m, _ := halRig(t, 4)
	on := func() (got [4]bool) {
		for ch, x := range m.State().Channels {
			got[ch] = x.On
		}
		return got
	}
	show := func(want [4]bool) {
		for ch, x := range want {
			c.switchChan(ch, x)
		}
	}
	show([4]bool{2: true})
	e := c.autoEntryNow()
	if c.autoShow(&e); on() != [4]bool{2: true} {
		t.Fatalf("beside a channel that is on: %v", on())
	}
	for _, ended := range []bool{false, true} {
		show([4]bool{})
		src := c.eng.Snapshot().TrigSource
		e = c.autoEntryNow()
		if c.autoShow(&e); on() != [4]bool{true, true, true, true} {
			t.Fatalf("with none on: %v", on())
		}
		c.eng.SetTrigSource(1)
		if ended {
			c.restoreAuto(e, false)
			if got := c.eng.Snapshot().TrigSource; on() != [4]bool{} || got != src {
				t.Errorf("AUTO without a fit left %v on and the trigger on C%d, want none and C%d", on(), got+1, src+1)
			}
			continue
		}
		if c.autoShowOnly(e, [maxChans]bool{1: true, 3: true}); on() != [4]bool{1: true, 3: true} {
			t.Errorf("AUTO that framed CH2 and CH4 left %v on", on())
		}
	}
}

// Auto-detect on a running scope with no channel on says so at once: no capture
// comes to search.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-300
func TestNoBusIsSearchedWithNoChannelOn(t *testing.T) {
	c, m, _ := halRig(t, 2)
	m.SetRunning(true)
	c.SetFrameSource(func(fn func(*sample.Frame)) { fn(nil) })
	for ch := range 2 {
		c.switchChan(ch, false)
	}
	searched := false
	_, _, found, _ := c.findBus(func() (decode.Result, float64, bool) { searched = true; return decode.Result{}, 0, true }, func() bool { return true })
	if searched || found {
		t.Errorf("searched %v, found %v", searched, found)
	}
	if got := c.noBusNote("no bus found"); !strings.Contains(got, "no channel is on") {
		t.Errorf("it says %q", got)
	}
}

// AUTO gives a channel that is off its V/div and position of before back, and
// leaves those shown, the trigger's and the bus's as it framed them.
// TRLC-LINKS: REQ-DSO-137
func TestAutoLeavesAChannelThatIsOff(t *testing.T) {
	c, _, _ := halRig(t, 4)
	for ch := range 4 {
		c.setVdivV(ch, .05)
		c.lv.SetOffset(ch, -.12)
	}
	e := c.autoEntryNow()
	for ch := range 4 {
		c.setVdivV(ch, 2)
		c.lv.SetOffset(ch, 0)
	}
	if err := c.setDecoder(framecalc.ProtoUART, false); err != nil {
		t.Fatal(err)
	}
	c.decChA = 3
	for ch := 1; ch < 4; ch++ {
		as[channelShower](c.fe).SetChannelOn(ch, false)
	}
	c.offAsBefore(e)
	for ch, want := range []float64{2, .05, .05, 2} {
		if v := c.fe.VdivV(ch); v != want {
			t.Errorf("CH%d is at %g V/div, want %g", ch+1, v, want)
		}
	}
	if v := c.fe.OffsetReqV(1); v > -.11 || v < -.13 {
		t.Errorf("CH2's offset is %g V", v)
	}
}

// A pause of the bus is judged on its own lines: another channel's edges do
// not make it a bus lost.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-222
func TestABusPausesOnItsOwnLines(t *testing.T) {
	flat, edges := make([]uint8, 256), make([]uint8, 256)
	for i := range edges {
		flat[i], edges[i] = 200, uint8(40+160*(i/16%2))
	}
	f := &sample.Frame{WinPoints: 256, SampleS: 1e-6}
	for ch := range 4 {
		f.Traces = append(f.Traces, sample.Trace{Ch: ch, Codes8: [][]uint8{edges, flat, flat, flat}[ch], Valid: 256})
	}
	s := &sv{decProto: framecalc.ProtoUART, decChA: 2}
	if got := decodedLines(s); len(got) != 1 || !idleLines(f, got) {
		t.Errorf("a UART idle on CH3 beside a clock on CH1: lines %v, idle %v", got, idleLines(f, got))
	}
	s.decProto, s.decChA, s.decChB = framecalc.ProtoI2C, 1, 0
	if idleLines(f, decodedLines(s)) {
		t.Error("an I2C bus with edges on its data line is idle")
	}
}

// Force on a stopped scope is refused, on the keys' scope and on the touch
// one.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-417
func TestForceStoppedIsRefused(t *testing.T) {
	c, m, _ := halRig(t, 2)
	m.SetRunning(false)
	if err := c.force(); err == nil || !strings.Contains(err.Error(), "stopped") || m.ForcePending() {
		t.Errorf("force stopped: %v, asked for %v", err, m.ForcePending())
	}
	c.Input(key(KeyForce))
	if n := c.View().Notice; !strings.HasPrefix(n, "Force: stopped") {
		t.Errorf("the key says %q", n)
	}
	r := newHDHand(t)
	r.c.eng.SetRunning(false)
	r.h.otherKey(KeyForce)
	if n := r.h.u.notice; n.kind != HDRefusal || !strings.HasPrefix(n.lines[0], "Stopped") {
		t.Errorf("the touch scope says %q", n.lines)
	}
}

// liveStream is a bus stream under way.
type liveStream struct{ fakeStream }

// TRLC-LINKS: REQ-DSO-018
func (*liveStream) Active() bool { return true }

// SINGLE does not take the captures from a bus stream under way: it says what
// stops it.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-212
func TestSingleWaitsForTheStream(t *testing.T) {
	c, eng, _ := newC(t)
	eng.SetRunning(false)
	c.mu.Lock()
	c.stream, c.decProto, c.decMode = &liveStream{}, framecalc.ProtoUART, decModeStream
	c.mu.Unlock()
	c.Input(key(KeySingle))
	if st := eng.Snapshot(); st.Single || st.Norm || !strings.Contains(c.View().Notice, "the bus stream is running") {
		t.Errorf("SINGLE while streaming: single %v, normal %v, notice %q", st.Single, st.Norm, c.View().Notice)
	}
}

// failingFPGA is an engine whose FPGA session ends in an error.
type failingFPGA struct{ *fakeEng }

// TRLC-LINKS: REQ-DSO-141
func (failingFPGA) FPGAStack(context.Context, superres.StackRequest) (superres.StackResult, error) {
	return superres.StackResult{}, errors.New("no image")
}

// Super-res on the FPGA says why it does not start, and is off once its
// session failed.
// TRLC-LINKS: REQ-DSO-141
func TestSuperresOnTheFPGASaysNo(t *testing.T) {
	_, base, fe := newC(t)
	c := newCtl(failingFPGA{base}, fe, testTdivs, 500e-6, t.Logf)
	f := smallFrame()
	c.SetFrameSource(func(fn func(*sample.Frame)) { fn(f) })
	c.srStopMode, c.srStopVal = srStopFPGA, 4
	flat := f.Traces[0].Codes8
	f.Traces[0].Codes8 = make([]uint8, len(flat))
	if err := c.srArm(); err == nil || !strings.Contains(err.Error(), "no signal swing") {
		t.Errorf("no swing: %v", err)
	}
	f.Traces[0].Codes8 = flat
	c.detectSync = true
	if err := c.srArm(); err != nil {
		t.Fatal(err)
	}
	for range 200 {
		c.mu.Lock()
		busy, on, why := c.srFPGABusy, c.srActive, c.srStatus
		c.mu.Unlock()
		if !busy {
			if on || why != "FPGA: no image" {
				t.Errorf("after the error: on %v, %q", on, why)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Error("the session did not end")
}

// A setup's summary names the trigger type and its level, and every channel
// the setup shows.
// TRLC-LINKS: REQ-DSO-136
func TestASetupsSummaryOnFourChannels(t *testing.T) {
	st := settings.Settings{TdivS: 1e-3}
	st.Trigger = settings.Trigger{Type: int(instrument.TrigRunt), Source: 2, Rising: true, LevelV: 1.65, LevelSet: true}
	st.Ch[0].VdivV, st.ChMore[0].VdivV, st.ChMore[1].VdivV = 1, .5, 2
	st.Display.HiddenMore[1] = true
	if got, want := setupSummary(st, &boardLevels{}), "1ms/div  RUNT C3^ 1.65V  C1 1V C3 500mV"; got != want {
		t.Errorf("summary %q, want %q", got, want)
	}
}

// A pulse level of 0 in a file takes nothing of the slope's and the video
// trigger's from it.
// TRLC-LINKS: REQ-DSO-072
func TestAPulseLevelOfZeroIsRestored(t *testing.T) {
	_, eng, _ := newC(t)
	st := settings.Settings{TdivS: 500e-6}
	st.Trigger.Qualifiers = instrument.TrigQual{SlopeLo: .3, SlopeHi: .7, SlopeMinNs: 50, SlopeMaxNs: 70, VideoStd: 1, VideoLine: 10}
	settings.Apply(st, eng, nil, nil, nil, nil)
	if q := eng.Snapshot().TrigQual; q.SlopeLo != .3 || q.SlopeMaxNs != 70 || q.VideoStd != 1 || q.VideoLine != 10 {
		t.Errorf("restored: %+v", q)
	}
}

// A remote has the position pushes of every channel the scope has, and the
// trigger mode's keys.
// TRLC-LINKS: REQ-DSO-162, REQ-DSO-220
func TestARemoteZeroesEveryChannel(t *testing.T) {
	c, m, _ := halRig(t, 4)
	c.lv.SetOffset(2, .5)
	if r := c.RemoteKey("ch3pospush", false); !r.OK || m.State().Channels[2].OffsetV != 0 {
		t.Errorf("CH3's push: %+v, offset %g", r, m.State().Channels[2].OffsetV)
	}
	if r := c.RemoteKey("trignormal", false); !r.OK || m.State().Sweep != hal.NormalSweep {
		t.Errorf("Normal: %+v, sweep %v", r, m.State().Sweep)
	}
	two, _, _ := halRig(t, 2)
	if r := two.RemoteKey("ch3pospush", false); r.OK {
		t.Errorf("CH3's push on two channels: %+v", r)
	}
}

// The trigger level of a channel drawn upside down is the screen's: Set to 50 %
// and the bus's level put it at the middle as shown, the header says it, and the
// marker, turned over with the trace, stands on it.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-212, REQ-DSO-168
func TestTheLevelOfAnInvertedChannel(t *testing.T) {
	c, m, _ := halRig(t, 2)
	var inv flips
	c.SetInverter(&inv)
	if r := c.SheetSet("ch1.invert", nil, "On"); !r.OK {
		t.Fatalf("invert: %+v", r)
	}
	f := smallFrame()
	f.Traces[0].Codes8 = make([]uint8, 256)
	for i := range 256 {
		f.Traces[0].Codes8[i] = uint8(128 + 75*(i/32%2))
	}
	c.SetFrameSource(func(fn func(*sample.Frame)) { fn(f) })
	r, ok := c.measureChans()
	if !ok || r[0] == nil || r[0].Vpp <= 0 {
		t.Fatal("no measurement")
	}
	mid := (r[0].Vmax + r[0].Vmin) / 2
	at := func(what string) {
		t.Helper()
		if v := m.State().Trigger.LevelV(); math.Abs(v+mid) > 0.02 || mid <= 0 {
			t.Errorf("%s: the level is %g V, the record's middle %g", what, v, mid)
		}
	}
	c.setTrigMid()
	at("Set to 50 %")
	_ = c.setTrigLevelV(0)
	c.levelOnBus(busMsgs{has: [maxChans]bool{true}, mid: [maxChans]float64{mid}})
	at("a bus's trigger")
	st := c.eng.Snapshot()
	hud := render.HUD{NumChans: 1}
	hud.Ch[0] = render.Channel{VdivV: 1, Probe: 1, Inv: true}
	c.fillHUDLevel(&hud, &st)
	if math.Abs(hud.TrigLvlV+mid) > 0.02 || math.Abs(hud.TrigLvlDiv-mid) > 0.02 {
		t.Errorf("the header says %g V, the marker stands at %g divisions before it is turned over", hud.TrigLvlV, hud.TrigLvlDiv)
	}
	if r := c.SheetSet("curs.mode", nil, "Volts"); !r.OK {
		t.Fatalf("volt cursors: %+v", r)
	}
	c.cursorAtTrigger(0)
	if s := c.snap(); math.Abs(s.curV[0]-hud.TrigLvlV) > 1e-6 {
		t.Errorf("a cursor put at the trigger's %g V reads %g V", hud.TrigLvlV, s.curV[0])
	}
	c.idleTrigger(0, 1e-3, true)
	if m.State().Trigger.Slope() != hal.Falling {
		t.Error("the idle high of the record is a low one on the screen")
	}
}

// as is v as the interface T, which the test's rig has.
// TRLC-LINKS: REQ-DSO-212
func as[T any](v any) T {
	t, ok := v.(T)
	if !ok {
		panic("the rig is no such thing")
	}
	return t
}

// Both channels switched off under a bus trigger that reads two lines are still
// sampled: they are searched, and AUTO that found the bus leaves both lines on.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-300, REQ-DSO-013
func TestATwoLineBusWithItsChannelsOffIsSearched(t *testing.T) {
	c, _, asked := hiddenRig(t)
	c.SheetSet("bus.protocol", nil, "SPI")
	arm, _ := c.eng.(interface{ SetSerialMode(int) })
	arm.SetSerialMode(engine.SerialTrigger)
	c.syncSerialBus()
	c.eng.SetRunning(true)
	c.switchChan(0, false)
	c.switchChan(1, false)
	if noChannel(c.snap()) {
		t.Error("two sampled lines count as no channel")
	}
	e := c.autoEntryNow()
	c.autoShow(&e)
	c.autoShowOnly(e, [maxChans]bool{true, true})
	if on, _ := c.sampledNow(); !e.allOff || !on[0] || !on[1] || c.decProto != framecalc.ProtoSPI {
		t.Errorf("AUTO on both lines: on %v, decoder %d", on[:2], c.decProto)
	}
	c.switchChan(0, false)
	c.switchChan(1, false)
	if got := asked(); !slices.Equal(got, []int{0, 1}) || c.decProto != framecalc.ProtoSPI {
		t.Errorf("off again: sampled %v, decoder %d", got, c.decProto)
	}
}
