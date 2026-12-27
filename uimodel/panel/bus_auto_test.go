// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/decode/synth"
	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// AUTO in BUS scans for the bus anew: the bus decoded before is forgotten
// (an I2C set by hand), the UART on the inputs is filled in, the trigger goes
// on the start of its messages (the hardware pulse qualifier on the idle
// before the first character) near the left of the screen, and the notice
// says what it chose.
// TRLC-LINKS: REQ-DSO-223
func TestAutoInBusScansAndFramesTheBus(t *testing.T) {
	synctest.Test(t, testAutoInBusScansAndFramesTheBus)
}

// testAutoInBusScansAndFramesTheBus is TestAutoInBusScansAndFramesTheBus in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-223
func testAutoInBusScansAndFramesTheBus(t *testing.T) {
	c, eng, _ := newEnvRig(t)
	eng.leased.Store(true) // sampled captures, as the sweep's lease gives
	set(t, c, "bus.protocol", "I2C")
	c.mu.Lock()
	c.ui.ws = wsview.Bus
	c.mu.Unlock()
	press(t, c, "auto")
	s := c.snap()
	st := eng.Snapshot()
	if s.decProto != framecalc.ProtoUART || s.decBaud != 115200 || !s.decAuto || c.AutosetBusy() {
		t.Fatalf("AUTO in BUS: protocol %d baud %d filled %v busy %v", s.decProto, s.decBaud, s.decAuto, c.AutosetBusy())
	}
	if st.TrigType != 1 || st.TrigPosFrac != busTrigPos || !strings.Contains(s.ui.busNote, "TRIG: UART first byte (idle >") {
		t.Fatalf("framing: trigger type %d at %g, note %q", st.TrigType, st.TrigPosFrac, s.ui.busNote)
	}
	if q := st.TrigQual; q.PulseCond != engine.CondGreater || !(q.PulseMaxNs > 87e3 && q.PulseMaxNs < 300e3) {
		t.Fatalf("idle qualifier %+v: over a message's longest high time (10 bits, 87 us) and under its 300 us idle", q)
	}
}

// AUTO in the other workspaces stays the autoset.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func TestAutoOutsideBusIsAutoset(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, _, _ := newC(t)
		c.SetFrameSource(func(fn func(*sample.Frame)) { fn(fastUART()) })
		press(t, c, "auto")
		c.mu.Lock()
		msg := c.autosetMsg
		c.mu.Unlock()
		if msg != "AUTOSET..." {
			t.Fatalf("AUTO in SCOPE runs %q, not the autoset", msg)
		}
		press(t, c, "auto") // cancel
		for i := 0; i < 400 && c.AutosetBusy(); i++ {
			time.Sleep(5 * time.Millisecond)
		}
	})
}

// The frame start each bus's hardware matcher takes: I2C's own matcher with
// any address and no bytes, SOF then any unit where the decoder reports a
// frame's start, an ARINC 429 word, a MIL-1553 command word; none for UART.
// TRLC-LINKS: REQ-DSO-223
func TestFrameStartPatterns(t *testing.T) {
	for proto, want := range map[int]string{
		framecalc.ProtoI2C: "", framecalc.ProtoSPI: "SOF ??", framecalc.ProtoCAN: "SOF ??",
		framecalc.ProtoManchester: "SOF ??", framecalc.ProtoSENT: "SOF ??", framecalc.ProtoUSB: "SOF ??", framecalc.ProtoFlexRay: "SOF ??",
		framecalc.ProtoARINC429: "??", framecalc.ProtoMIL1553: "CMD", framecalc.ProtoMIDI: "STS",
		framecalc.ProtoLIN: "SOF ??", framecalc.ProtoDMX: "SOF ??", framecalc.ProtoModbus: "SOF ??", framecalc.ProtoOneWire: "SOF ??",
		framecalc.ProtoWS281x: "SOF ??", framecalc.ProtoDHT: "SOF ??", framecalc.ProtoCEC: "SOF ??", framecalc.ProtoJ1850: "SOF ??",
		framecalc.ProtoIRNEC: "SOF ??", framecalc.ProtoIRSIRC: "SOF ??", framecalc.ProtoIRRC5: "SOF ??", framecalc.ProtoIRRC6: "SOF ??",
		framecalc.ProtoDALI: "SOF ??", framecalc.ProtoUSBPD: "SOF ??", framecalc.ProtoSPDIF: "SOF ??", framecalc.ProtoPS2: "SOF ??",
		framecalc.ProtoSWD: "SOF ??", framecalc.ProtoMDIO: "SOF ??", framecalc.ProtoWiegand: "SOF ??",
	} {
		b, p, name, ok := sofPattern(proto)
		if got := strings.Join(tokensOf(engine.SerialParams{Bytes: b, Pattern: p}), " "); !ok || got != want || name == "" {
			t.Fatalf("%s: %q (%v %q), want %q", protoName(proto), got, ok, name, want)
		}
		if !defaultMatch(engine.SerialParams{Bytes: b, Pattern: p}) {
			t.Fatalf("%s: its own frame-start match reads as the user's", protoName(proto))
		}
		bb, pp, err := compileTokens(tokensOf(engine.SerialParams{Bytes: b, Pattern: p}), 0xff)
		if err != nil || len(bb) != len(b) || len(pp) != len(p) {
			t.Fatalf("%s: the tokens do not read back: %v %v %v", protoName(proto), bb, pp, err)
		}
	}
	if _, _, _, ok := sofPattern(framecalc.ProtoUART); ok {
		t.Fatal("UART's matcher fires on every character: no frame start")
	}
	for _, toks := range [][]string{{"AA"}, {"55", "??"}, {"SOF", "12"}, {"SOF", "ERR"}, {"SOF", "??", "34"}, {"SOF"}} {
		b, p, err := compileTokens(toks, 0xff)
		if err != nil {
			t.Fatal(err)
		}
		if user := (engine.SerialParams{Bytes: b, Pattern: p}); defaultMatch(user) {
			t.Fatalf("the match %q the user typed reads as the frame-start trigger's: AUTO replaces it", toks)
		}
	}
	for _, user := range []engine.SerialParams{{Bytes: []int{0xAA}}, {Pattern: []engine.PatternElem{{Kind: 2, Value: 0x55, Mask: 0xff}, {Kind: 2}}}} {
		if defaultMatch(user) {
			t.Fatalf("a match the user set reads as the default: %+v", user)
		}
	}
}

// Bytes the user set win over the frame start: the serial trigger arms on
// them.
// TRLC-LINKS: REQ-DSO-223
func TestUserMatchWinsOverFrameStart(t *testing.T) {
	r := newViewRig(t)
	r.show(fastUART())
	set(t, r.c, "bus.protocol", "UART")
	if err := r.c.setMatchTokens([]string{"4F", "4B"}); err != nil {
		t.Fatal(err)
	}
	note := r.c.frameTrigger(busMsgs{})
	if p := r.eng.SerialConfig(); r.eng.stats.SerialMode == 0 || len(p.Bytes) != 2 || p.Bytes[0] != 0x4F || note != "TRIG: your match 4F 4B" {
		t.Fatalf("armed %d on %+v: %q", r.eng.stats.SerialMode, p, note)
	}
}

// BUS's own detection (the Adjust push in BUS, decode off) arms the frame
// start: a UART's first character after the idle between its messages.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func TestBusEntryArmsTheFrameStart(t *testing.T) {
	r := newViewRig(t)
	r.show(fastUART())
	press(t, r.c, "f2", "adjustpush")
	r.show(fastUART())
	if r.c.snapProto() != framecalc.ProtoUART || !strings.Contains(r.c.snap().ui.busNote, "TRIG: UART first byte") {
		t.Fatalf("entry: protocol %d note %q", r.c.snapProto(), r.c.snap().ui.busNote)
	}
}

// The idle the UART trigger starts after: midway between a message's longest
// high time and the shortest idle between two; none when the messages run
// into each other.
// TRLC-LINKS: REQ-DSO-223
func TestUARTIdleWidth(t *testing.T) {
	if w := uartIdle(busMsgs{highRun: 100e-6, idle: 300e-6}); w < 199.9e-6 || w > 200.1e-6 {
		t.Fatalf("idle %g", w)
	}
	if w := uartIdle(busMsgs{highRun: 100e-6, idle: 120e-6}); w != 0 {
		t.Fatalf("no clear idle, but %g", w)
	}
}

// A message longer than the screen after the trigger moves the timebase on
// as long as the bus's bits stay resolved: by the live view, or by a sampled
// record that BUS then decodes at a lower frame rate.
// TRLC-LINKS: REQ-DSO-223
func TestMessageTimebase(t *testing.T) {
	c, _, _ := newC(t)
	if td := c.messageTimebase(1e-3, 0, 8.7e-6, 50e-6); td != 200e-6 {
		t.Fatalf("a 1 ms message at 50us/div: %g", td)
	}
	if td := c.messageTimebase(1e-3, 0, 0.1e-6, 50e-6); td != 200e-6 {
		t.Fatalf("bits only a sampled record resolves: %g, want 200us/div", td)
	}
	if td := c.messageTimebase(1e-3, 0, 2e-9, 50e-6); td != 50e-6 {
		t.Fatalf("bits no slower timebase resolves: %g", td)
	}
}

// AUTO pressed while a detection runs (BUS entry's, seconds at the full
// rate) sweeps once it has ended: the two set the timebase and the vertical
// each for itself, and the one ending last left its own.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func TestAutoWaitsForTheDetectionUnderWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, eng, _ := newEnvRig(t)
		eng.leased.Store(true)
		c.mu.Lock()
		c.ui.ws = wsview.Bus
		c.ui.busDetecting = true // BUS entry's detection, under way
		c.mu.Unlock()
		tdiv0 := eng.Snapshot().TdivS
		done := make(chan struct{})
		go func() {
			defer close(done)
			press(t, c, "auto")
		}()
		time.Sleep(300 * time.Millisecond)
		if td := eng.Snapshot().TdivS; td != tdiv0 {
			t.Fatalf("AUTO swept during the detection: timebase %g -> %g", tdiv0, td)
		}
		c.mu.Lock()
		c.ui.busDetecting = false // the detection ends
		c.mu.Unlock()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Fatal("AUTO never ran after the detection ended")
		}
		if s := c.snap(); s.decProto != framecalc.ProtoUART || c.AutosetBusy() {
			t.Fatalf("AUTO after the detection: protocol %d busy %v", s.decProto, c.AutosetBusy())
		}
	})
}

// AUTO pressed on a page frames for the page's workspace: with the LCD on
// SCOPE, a page on BUS gets BUS's scan and framing, not SCOPE's autoset, and
// the LCD stays on SCOPE. An unknown workspace is refused.
// TRLC-LINKS: REQ-DSO-226
func TestPageAutoFramesThePagesWorkspace(t *testing.T) {
	synctest.Test(t, testPageAutoFramesThePagesWorkspace)
}

// testPageAutoFramesThePagesWorkspace is TestPageAutoFramesThePagesWorkspace in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-226
func testPageAutoFramesThePagesWorkspace(t *testing.T) {
	c, eng, _ := newEnvRig(t)
	eng.leased.Store(true)
	set(t, c, "bus.protocol", "I2C")
	if c.InjectAutoFor("nowhere") {
		t.Fatal("AUTO for an unknown workspace was taken")
	}
	if !c.InjectAutoFor("bus") {
		t.Fatal("AUTO for BUS was not queued")
	}
	(<-c.inject)()
	s := c.snap()
	if s.ui.ws != wsview.Scope {
		t.Fatalf("the LCD moved to workspace %d", s.ui.ws)
	}
	if s.decProto != framecalc.ProtoUART || !s.decAuto || eng.Snapshot().TrigPosFrac != busTrigPos {
		t.Fatalf("a page's AUTO on BUS: protocol %d filled %v trigger at %g, want BUS's scan and framing", s.decProto, s.decAuto, eng.Snapshot().TrigPosFrac)
	}
	if c.autoFor != 0 {
		t.Fatalf("the page's workspace outlived its press: %d", c.autoFor)
	}
}

// With the LCD on BUS, a page on SPECTRUM gets SPECTRUM's framing (fifty
// cycles of the FFT source), and the LCD key keeps the LCD's workspace.
// TRLC-LINKS: REQ-DSO-226, REQ-DSO-224
func TestPageAutoOnSpectrumWhileTheLCDIsOnBus(t *testing.T) {
	t.Parallel()
	synctest.Test(t, testPageAutoOnSpectrumWhileTheLCDIsOnBus)
}

// testPageAutoOnSpectrumWhileTheLCDIsOnBus is TestPageAutoOnSpectrumWhileTheLCDIsOnBus in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-226, REQ-DSO-224
func testPageAutoOnSpectrumWhileTheLCDIsOnBus(t *testing.T) {
	sq := square(100e3, 0, 3.3)
	b := newSimBench(t, func(tt, _ float64, _ int) float64 { return sq(tt) })
	b.c.mu.Lock()
	b.c.ui.ws = wsview.Bus
	b.c.ui.views[wsview.Spectrum] = viewFFT
	b.c.mu.Unlock()
	if !b.c.InjectAutoFor("spectrum") {
		t.Fatal("AUTO for SPECTRUM was not queued")
	}
	(<-b.c.inject)()
	for end := time.Now().Add(20 * time.Second); b.c.AutosetBusy() && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
	b.c.mu.Lock()
	n, lcd := b.c.ui.notice, b.c.ui.ws
	b.c.mu.Unlock()
	if !strings.HasPrefix(n, "AUTO (SPECTRUM): 50 cycles") || lcd != wsview.Bus {
		t.Fatalf("notice %q, LCD on %d: want SPECTRUM's framing with the LCD left on BUS", n, lcd)
	}
}

// A stream that needs another FPGA image says so while it starts: a UART
// framed on the qualifier image streams on the general image's receiver.
// TRLC-LINKS: REQ-DSO-018
func TestStreamImageNote(t *testing.T) {
	if n := streamImageNote(testHW{}, framecalc.ProtoUART, 115200, "qualify"); n != "loading the general FPGA image, about 1 s: the qualifier image has no UART receiver" {
		t.Fatalf("UART on the qualifier image: %q", n)
	}
	if n := streamImageNote(testHW{}, framecalc.ProtoSENT, 0, "general"); !strings.HasPrefix(n, "loading the packet FPGA image") {
		t.Fatalf("SENT on the general image: %q", n)
	}
	for _, c := range []struct {
		proto int
		image string
	}{{framecalc.ProtoUART, "general"}, {framecalc.ProtoCAN, "packet"}, {framecalc.ProtoUSB, "line"}, {framecalc.ProtoI2C, ""}} {
		if n := streamImageNote(testHW{}, c.proto, 0, c.image); n != "" {
			t.Fatalf("proto %d on %q: %q, want none", c.proto, c.image, n)
		}
	}
}

// A UART that sends without a pause has no idle to trigger on, and the hunt
// for one ends where the records come too coarse to read it: every AUTO at
// 921600 Bd waited four seconds at 500us/div for a record that resolved the
// bus, and none was to come. A board that serves no record yet is still
// waited for.
// TRLC-LINKS: REQ-DSO-223
func TestAutoHuntsNoIdleOnCoarseRecords(t *testing.T) {
	synctest.Test(t, testAutoHuntsNoIdleOnCoarseRecords)
}

// testAutoHuntsNoIdleOnCoarseRecords is TestAutoHuntsNoIdleOnCoarseRecords in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-223
func testAutoHuntsNoIdleOnCoarseRecords(t *testing.T) {
	const bit = 1.0 / 921600
	for _, served := range []bool{true, false} {
		c, eng, _ := newC(t)
		set(t, c, "bus.protocol", "UART")
		set(t, c, "bus.baud", "921600")
		seq := uint64(0)
		c.SetFrameSource(func(fn func(*sample.Frame)) {
			td := eng.Snapshot().TdivS
			if td > 60e-6 && !served {
				fn(nil)
				return
			}
			dt := 10e-9
			if td > 60e-6 {
				dt = 1e-6 // the records are sampled, and too coarse
			}
			f := uartFrame([]string{strings.Repeat("U0a", 40)}, 921600, 0, dt, 8192)
			seq++
			f.Seq, f.Snapshot.TdivS = seq, td
			fn(f)
		})
		c.setTdivNearest(20e-6)
		t0 := time.Now()
		c.measureSlower(busMsgs{}, bit, func(busMsgs) bool { return false })
		took := time.Since(t0)
		if served && took > 3*time.Second {
			t.Errorf("records too coarse to read: the hunt took %v", took)
		}
		if !served && took < idleLookWait {
			t.Errorf("no record served yet: given up on after %v", took)
		}
	}
}

// AUTO starts from a clean setup: a match stored before (a recalled setup's
// AA) goes, and BUS's AUTO arms the frame start, not the old bytes.
// TRLC-LINKS: REQ-DSO-223
func TestAutoInBusDropsTheOldMatch(t *testing.T) {
	synctest.Test(t, testAutoInBusDropsTheOldMatch)
}

// testAutoInBusDropsTheOldMatch is TestAutoInBusDropsTheOldMatch in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-223
func testAutoInBusDropsTheOldMatch(t *testing.T) {
	c, eng, _ := newEnvRig(t)
	eng.leased.Store(true)
	if c.serialTrig() == nil {
		t.Skip("rig without a serial trigger")
	}
	set(t, c, "bus.protocol", "UART")
	if err := c.setMatchTokens([]string{"AA"}); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	c.ui.ws = wsview.Bus
	c.mu.Unlock()
	press(t, c, "auto")
	s := c.snap()
	if toks := tokensOf(c.serialTrig().SerialConfig()); len(toks) != 0 || strings.Contains(s.ui.busNote, "your match") {
		t.Fatalf("AUTO kept the old match %q: %q", toks, s.ui.busNote)
	}
	if !strings.Contains(s.ui.busNote, "TRIG: UART first byte") {
		t.Fatalf("AUTO did not arm the frame start: %q", s.ui.busNote)
	}
}

// An AUTO that is cancelled after it found another bus puts the match back with the
// bus it was set for: one byte of a UART is no word of the MIL-STD-1553 found.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func TestCancelledAutoPutsTheMatchBackWithItsBus(t *testing.T) {
	c, _, _ := newEnvRig(t)
	set(t, c, "bus.protocol", "UART")
	want := []string{"55"}
	if err := c.setMatchTokens(want); err != nil {
		t.Fatal(err)
	}
	e := c.autoEntryNow()
	c.autoClearMatch(e)
	set(t, c, "bus.protocol", "1553")
	c.droppedAuto(e)
	if got := tokensOf(c.serialTrig().SerialConfig()); !slices.Equal(got, want) || c.snap().decProto != e.proto {
		t.Errorf("after the cancelled AUTO the match is %q on protocol %d, want %q on %d", got, c.snap().decProto, want, e.proto)
	}
}

// A message the screen holds none of whole (cut by its end) is measured on
// slower timebases, up to messageLooks steps while a sampled record still
// resolves its bits, and the timebase goes back: AUTO then frames the
// fastest that shows it whole (an IR Denon pair at 10ms/div decoded only
// where the trigger happened to fall).
// TRLC-LINKS: REQ-DSO-223
func TestAutoMeasuresAMessageTheScreenCut(t *testing.T) {
	c, eng, _ := newC(t)
	c.detectSync = true
	set(t, c, "bus.protocol", "UART")
	set(t, c, "bus.baud", "9600")
	// one 24-character message (27.5 ms) a second, from 1 ms into the screen
	msg := []string{"0123456789abcdefghijklmn"}
	c.SetFrameSource(func(fn func(*sample.Frame)) {
		td := eng.Snapshot().TdivS
		f := uartFrame(msg, 9600, 1, 10*td/4000, 4000)
		f.Snapshot.TdivS = td
		fn(f)
	})
	c.setTdivNearest(2e-3)
	if m := c.measureMsgs(); m.longest != 0 {
		t.Fatalf("2ms/div's 20 ms screen holds the 27.5 ms message whole: %g", m.longest)
	}
	m := c.measureSlower(busMsgs{}, 1.0/9600, nil)
	if !(m.longest > 27e-3 && m.longest < 28e-3) {
		t.Fatalf("measured on a slower timebase: %g s, want 27.5 ms", m.longest)
	}
	if td := eng.Snapshot().TdivS; td != 2e-3 {
		t.Fatalf("the timebase went back to 2ms/div: %g", td)
	}
	if td := c.messageTimebase(m.longest, 0, 1.0/9600, 2e-3); td != 5e-3 {
		t.Fatalf("framed at %g, want 5ms/div (45 ms after the trigger)", td)
	}
}

// AUTO in BUS reads the bus from its own captures, at DC: Average (ERES,
// Precision) set before goes back to Normal, AC coupling to DC, and the bus
// is found.
// TRLC-LINKS: REQ-DSO-223
func TestAutoInBusSetsNormalAcquisition(t *testing.T) {
	synctest.Test(t, testAutoInBusSetsNormalAcquisition)
}

// testAutoInBusSetsNormalAcquisition is TestAutoInBusSetsNormalAcquisition in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-223
func testAutoInBusSetsNormalAcquisition(t *testing.T) {
	c, eng, _ := newEnvRig(t)
	eng.leased.Store(true)
	eng.SetAcqMode(engine.AcqAverage)
	if c.fe == nil {
		t.Fatal("no front end")
	}
	_ = c.fe.SetCoupling(1, dsp.CoupleAC)
	c.mu.Lock()
	c.ui.ws = wsview.Bus
	c.mu.Unlock()
	press(t, c, "auto")
	if m := eng.Snapshot().AcqMode; m != engine.AcqNormal {
		t.Fatalf("acquisition mode %d after AUTO in BUS, want Normal", m)
	}
	if s := c.snap(); s.decProto != framecalc.ProtoUART {
		t.Fatalf("protocol %d after AUTO in BUS", s.decProto)
	}
	if c.fe.Coupling(1) != dsp.CoupleDC {
		t.Fatalf("C2 coupling %d after AUTO in BUS, want DC", c.fe.Coupling(1))
	}
}

// AUTO in BUS that finds no bus leaves decode as it was: off stays off and
// BUS says NO BUS FOUND, a protocol set before stays set, and the notice
// says which.
// TRLC-LINKS: REQ-DSO-223
func TestAutoInBusFindingNothingLeavesDecodeAsItWas(t *testing.T) {
	for name, sig := range map[string]func() *sample.Frame{
		"a tone": func() *sample.Frame { return toneFrame("") },
		"flat lines": func() *sample.Frame {
			f := uartFrame([]string{"x"}, 115200, 1, 20e-9, 200000)
			for i := range f.Traces {
				f.Traces[i].Codes8 = make([]uint8, 200000)
				for k := range f.Traces[i].Codes8 {
					f.Traces[i].Codes8[k] = 128
				}
			}
			return f
		},
	} {
		for _, proto := range []string{"Off", "I2C"} {
			t.Run(name+", decode "+proto, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					c, eng, _ := newEnvRig(t)
					eng.leased.Store(true)
					f0 := sig()
					c.SetFrameSource(func(fn func(*sample.Frame)) {
						f := *f0
						f.Snapshot.TdivS = eng.Snapshot().TdivS
						fn(&f)
					})
					if proto != "Off" {
						set(t, c, "bus.protocol", proto)
					}
					c.mu.Lock()
					c.ui.ws = wsview.Bus
					c.mu.Unlock()
					press(t, c, "auto")
					s := c.snap()
					if s.ui.busFailed != (proto == "Off") || c.AutosetBusy() {
						t.Fatalf("protocol %d failed %v busy %v note %q", s.decProto, s.ui.busFailed, c.AutosetBusy(), s.ui.busNote)
					}
					if p := rowText(c, "bus.protocol"); p != proto || !strings.Contains(s.ui.busNote, "decode stays "+choose(proto == "Off", "off", proto)) {
						t.Fatalf("the row reads %q, the note %q", p, s.ui.busNote)
					}
				})
			})
		}
	}
}

// A session bus's message is its session, as the record that found the bus
// shows it: a cJTAG escape with its IR and DR scans, a SWIM command with
// its count, address and bytes, a 1-Wire reset with its Read ROM; the record's last one, which it may cut,
// is left out. Another bus has none.
// TRLC-LINKS: REQ-DSO-223
func TestSessionOfASessionBus(t *testing.T) {
	for _, tc := range []struct {
		proto       string
		least, most float64
	}{{"cjtag", 400e-6, 700e-6}, {"swim", 400e-6, 600e-6}, {"onewire", 4e-3, 8e-3}, {"uart", 0, 0}} {
		b, err := synth.Make(synth.Spec{Proto: tc.proto}, 0)
		if err != nil {
			t.Fatal(err)
		}
		sr := b.NaturalSR
		if b, err = synth.Make(synth.Spec{Proto: tc.proto}, sr); err != nil {
			t.Fatal(err)
		}
		c1 := b.Lines[0].Codes()
		c2 := make([]uint8, len(c1))
		for i := range c2 {
			c2[i] = c1[0]
		}
		if len(b.Lines) > 1 {
			c2 = b.Lines[1].Codes()
		}
		c1, c2 = slices.Concat(c1, c1, c1), slices.Concat(c2, c2, c2)
		res, st := decode.AutodetectFast(c1, c2, 1/sr, "hex")
		if s := sessionOf(res, st); s < tc.least || s > tc.most {
			t.Errorf("%s (%s): session %g s, want %g..%g", tc.proto, res.Proto, s, tc.least, tc.most)
		}
	}
}

// A frame-start trigger fires into its message (a frame start and the unit
// after it): AUTO in BUS frames the message with that lead before the
// trigger, moving the trigger right as far as half the screen, on the
// fastest timebase that holds both. USB PD's SOP and header are a third of
// a millisecond-long message.
// TRLC-LINKS: REQ-DSO-223
func TestMessageLeadBeforeTheTrigger(t *testing.T) {
	b, err := synth.Make(synth.Spec{Proto: "usbpd"}, 10e6)
	if err != nil {
		t.Fatal(err)
	}
	c1 := b.Lines[0].Codes()
	res := decode.USBPD(c1, 1e-7, decode.USBPDCfg{})
	m := msgsOf(res, 1e-7, len(c1))
	if m.lead < 90e-6 || m.lead > 110e-6 || m.longest < 300e-6 {
		t.Fatalf("USB PD: longest %g s, lead %g s", m.longest, m.lead)
	}
	c, _, _ := newC(t)
	td := c.messageTimebase(m.longest, m.lead, 1.7e-6, 50e-6)
	pos := busTrigPosFor(m.lead, td)
	if pre := pos * 10 * td; pre < 1.1*m.lead || pre+(m.longest-m.lead)*1.05 > 10*td || pos > busTrigPosMax {
		t.Fatalf("framed at %g s/div, trigger at %g: %g s before it", td, pos, pre)
	}
	if busTrigPosFor(0, td) != busTrigPos {
		t.Fatal("no lead: the trigger stays near the left")
	}
	// SWD's line reset, a packet of its own, fires with the transfer after
	// it: the message is both
	sw, err := synth.Make(synth.Spec{Proto: "swd", Set: map[string]string{"rate": "1M"}}, 1e8)
	if err != nil {
		t.Fatal(err)
	}
	swc, swd := sw.Lines[0].Codes(), sw.Lines[1].Codes()
	sm := msgsOf(decode.SWD(swc, swd, 1e-8, decode.ClockedCfg{}), 1e-8, len(swc))
	if sm.longest < 90e-6 {
		t.Fatalf("SWD: longest %g s, want the line reset and a transfer", sm.longest)
	}
	if u := msgsOf(decode.UART(c1, 1e-7, decode.UARTCfg{}), 1e-7, len(c1)); u.lead != 0 {
		t.Fatalf("a UART's idle trigger fires at its message's start: lead %g", u.lead)
	}
}

// On a touch layout the same bus ends in the same picture whichever look named
// it: the time/div is the one the search began at where a shorter record named
// it, and a trigger that watched another channel watches the bus.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223, REQ-DSO-401
func TestHDDetectionEndsTheSame(t *testing.T) {
	r := newHDHand(t)
	for _, c := range []struct {
		stepped float64
		frame   int
		back    bool
	}{{0, busFrameEntry, false}, {50e-6, busFrameEntry, true}, {5e-3, busFrameEntry, false}, {50e-6, busFrameAuto, false}} {
		if got := r.c.backToEntry(1e-3, c.stepped, c.frame); got != c.back {
			t.Errorf("found at %g s/div (frame %d): back %t", c.stepped, c.frame, got)
		}
	}
	set(t, r.c, "ch3.on", "on")
	set(t, r.c, "bus.protocol", "UART")
	set(t, r.c, "bus.source", "CH3")
	r.c.eng.SetTrigSource(0)
	r.c.edgeOnBus(r.c.snap())
	if st := r.c.eng.Snapshot(); st.TrigSource != 2 || st.TrigType != 0 {
		t.Errorf("the trigger is on CH%d, type %d", st.TrigSource+1, st.TrigType)
	}
}

// What Auto could not tell it does not state: an SPI bus whose clock is never
// seen at rest has no mode it found, and says which the decoder runs on until
// one is set by hand.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-222
func TestAutoSaysAModeItCouldNotTell(t *testing.T) {
	spi := func(rest int) (c1, c2 []uint8) {
		level := map[bool]uint8{true: 200, false: 50}
		for i := range 40 {
			for k := 7; k >= 0; k-- {
				d := level[(i*37+11)>>k&1 == 1]
				for h := range 2 { // the data move as the clock falls
					for range 25 {
						c1, c2 = append(c1, level[h == 1]), append(c2, d)
					}
				}
			}
			if i%4 == 3 {
				for range rest {
					c1, c2 = append(c1, 50), append(c2, 50)
				}
			}
		}
		return c1, c2
	}
	for _, c := range []struct {
		rest int
		want string
	}{{400, "SPI mode 0 on C1/C2"}, {0, "SPI, mode not determined (read as mode 0), on C1/C2"}} {
		r := newViewRig(t)
		c1, c2 := spi(c.rest)
		res := decode.Autodetect(c1, c2, 4e-8, "hex")
		if !r.c.fillIn(res) || r.c.snapProto() != framecalc.ProtoSPI {
			t.Fatalf("rest %d: found %s %s", c.rest, res.Proto, res.Src)
		}
		s := r.c.snap()
		r.c.mu.Lock()
		note := r.c.busNameLocked()
		r.c.mu.Unlock()
		if note != c.want || s.busName() != c.want {
			t.Errorf("rest %d: %q and %q, want %q", c.rest, note, s.busName(), c.want)
		}
		set(t, r.c, "bus.spi_mode", "0")
		if got := r.c.snap().busName(); got != "SPI mode 0 on C1/C2" {
			t.Errorf("the mode set by hand: %q", got)
		}
	}
}

// A search names the channels it had: not the one that is off.
// TRLC-LINKS: REQ-DSO-223
func TestSearchNamesTheChannelsItHad(t *testing.T) {
	for _, c := range []struct {
		off  int
		want string
	}{{-1, "CH1 or CH2"}, {1, "CH1 (CH2 is off)"}, {0, "CH2 (CH1 is off)"}} {
		ctl, _, _ := newC(t)
		if c.off >= 0 {
			ctl.SetTraceOn(c.off, false)
		}
		if got := ctl.channelsLooked(); got != c.want {
			t.Errorf("channel %d off: %q, want %q", c.off, got, c.want)
		}
		ctl.mu.Lock()
		ctl.ui.busDetecting = true
		ctl.mu.Unlock()
		p := &wsview.BusPane{}
		busOffPane(ctl.snap(), p)
		if want := "AUTO: detecting the bus on " + strings.Replace(c.want, " or ", " and ", 1) + "..."; p.Caption != want {
			t.Errorf("channel %d off: %q, want %q", c.off, p.Caption, want)
		}
		ctl.mu.Lock()
		ctl.ui.busDetecting = false
		ctl.mu.Unlock()
		p = &wsview.BusPane{}
		busOffPane(ctl.snap(), p)
		if want, got := " on "+strings.Replace(c.want, " or ", "/", 1)+";", fmt.Sprint(p); !strings.Contains(got, want) {
			t.Errorf("channel %d off: the hint %q, want %q in it", c.off, got, want)
		}
	}
}

// A record of one UART message shows no pause between two: AUTO says that, not
// that the bus has none.
// TRLC-LINKS: REQ-DSO-223
func TestAutoOnOneMessageSaysNoPauseWasSeen(t *testing.T) {
	r := newViewRig(t)
	set(t, r.c, "bus.protocol", "UART")
	for idle, want := range map[float64]string{0: "no pause between UART messages seen on this record", 50e-6: "no idle between UART messages"} {
		note, _, _ := r.c.frameTriggerAt(busMsgs{longest: 1e-3, idle: idle, highRun: 80e-6})
		if !strings.Contains(note, want) {
			t.Errorf("an idle of %g s: %q, want %q in it", idle, note, want)
		}
	}
}
