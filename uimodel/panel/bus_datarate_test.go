// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/settings"
)

// synthFrame is a bus's record as a capture of the scope.
// TRLC-LINKS: REQ-DSO-214
func synthFrame(t *testing.T, s synth.Spec) *sample.Frame {
	t.Helper()
	c1, c2, dt, _ := synthRecord(t, s, 2)
	n := len(c1)
	return &sample.Frame{
		WinPoints: n, TriggerAt: float64(n / 2), SourcePtp: 170, SampleS: dt, Content: sample.RawFullRate,
		Snapshot: sample.Settings{TdivS: float64(n) * dt / 10}, Status: sample.Status{Triggered: true},
		Traces: []sample.Trace{{Codes8: c1, Valid: n}, {Ch: 1, Codes8: c2, Valid: n}},
	}
}

// TestCANFDDataRateRow: a CAN FD bus's data rate is a row of the BUS tab.
// On Auto it tells the rate the frames' CRCs showed, and an armed trigger is
// told it; set by hand, the decode and the trigger take it, a restart keeps
// it, and another protocol drops it.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214
func TestCANFDDataRateRow(t *testing.T) {
	r := newViewRig(t)
	set(t, r.c, "bus.protocol", "UART")
	if row := rowByID["bus.data_rate"]; row.relevant(r.c.snap()) {
		t.Error("a UART has a data rate")
	}
	set(t, r.c, "bus.protocol", "CAN")
	set(t, r.c, "bus.bit_rate", "500kb/s")
	r.c.setTrigTypeIndex(r.eng.stats, trigSerial)
	press(t, r.c, "f2")
	r.show(synthFrame(t, synth.Spec{Proto: "canfd", Set: map[string]string{"fd": "1", "baud": "500k", "databaud": "2M"}}))
	r.c.jobs.run.Wait() // the trigger is told in a job of its own
	s := r.c.snap()
	if txt := rowByID["bus.data_rate"].longText(s); s.decDataBaud != 0 || txt != "Auto: 2Mbit/s" {
		t.Errorf("Auto reads %q (set %d)", txt, s.decDataBaud)
	}
	if p := r.eng.SerialConfig(); p.Proto != engine.SerCAN || p.DataBaud != 2000000 {
		t.Errorf("the trigger waits on protocol %d at a data rate of %d", p.Proto, p.DataBaud)
	}
	if res := r.c.SheetSet("bus.data_rate", nil, "5Mb/s"); !res.OK {
		t.Fatalf("5 Mb/s: %+v", res)
	}
	s = r.c.snap()
	if p := r.eng.SerialConfig(); s.decDataBaud != 5000000 || p.DataBaud != 5000000 || decodeParamsOf(s).DataBaud != 5000000 {
		t.Errorf("set to 5 Mb/s: row %d, trigger %d, decode %d", s.decDataBaud, p.DataBaud, decodeParamsOf(s).DataBaud)
	}
	r2 := newViewRig(t)
	r2.c.ApplySettingsView(r.c.SettingsView())
	if got := r2.c.snap().decDataBaud; got != 5000000 {
		t.Errorf("after a restart %d", got)
	}
	r2.c.ApplySettingsView(settings.ViewState{Decode: settings.Decode{Proto: framecalc.ProtoCAN, Baud: 500000, DataBaud: 12345}})
	if got := r2.c.snap().decDataBaud; got != 0 {
		t.Errorf("a rate the row has not: %d", got)
	}
	set(t, r.c, "bus.protocol", "1553")
	if got := r.c.snap().decDataBaud; got != 0 {
		t.Errorf("another protocol keeps %d", got)
	}
}

// TestModbusTriggerTakesTheFramingFound: with the parity on Auto a trigger on
// a bus the screen decodes as 8N1 waits for 8N1, not for the standard's even
// parity.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214
func TestModbusTriggerTakesTheFramingFound(t *testing.T) {
	r := newViewRig(t)
	set(t, r.c, "bus.protocol", "Modbus")
	set(t, r.c, "bus.bit_rate", "19200")
	r.c.setTrigTypeIndex(r.eng.stats, trigSerial)
	if p := r.eng.SerialConfig(); p.Parity != parityEven {
		t.Errorf("nothing seen yet: parity %q", p.Parity)
	}
	press(t, r.c, "f2")
	r.show(synthFrame(t, synth.Spec{Proto: "modbus", Set: map[string]string{"baud": "19200", "parity": "none", "stop": "1"}}))
	r.c.jobs.run.Wait()
	if p := r.eng.SerialConfig(); p.Parity != parityNone {
		t.Errorf("8N1 on screen (%s): the trigger waits for parity %q", strings.TrimSpace(r.c.snap().ui.busNote), p.Parity)
	}
}

// TestTriggerTakesTheVariantAndPolarityFound: a protocol chosen by hand, no
// detection run: what the decoder reads by itself in the frames on screen, the
// frame's length or variant and the level of its marks, is what an armed trigger
// waits for and what the web's status says. One record read otherwise does not
// move the trigger, a second does, and another protocol forgets it.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214, REQ-DSO-206
func TestTriggerTakesTheVariantAndPolarityFound(t *testing.T) {
	for _, x := range []struct {
		row   string
		bus   synth.Spec
		proto int
	}{
		{"IR Sony", synth.Spec{Proto: "irsirc", Set: map[string]string{"bits": "20"}}, engine.SerIRSIRC},
		{"Miller", synth.Spec{Proto: "miller", Set: map[string]string{"modified": "1"}}, engine.SerMiller},
		{"IR multi", synth.Spec{Proto: "irmp", Set: map[string]string{"code": "kaseikyo"}}, engine.SerIRMP},
		{"RC encode", synth.Spec{Proto: "rcencode"}, engine.SerRCEncode},
		{"Morse", synth.Spec{Proto: "morse"}, engine.SerMorse},
		{"T55xx", synth.Spec{Proto: "t55xx"}, engine.SerT55xx},
	} {
		r := newViewRig(t)
		set(t, r.c, "bus.protocol", x.row)
		r.c.setTrigTypeIndex(r.eng.stats, trigSerial)
		press(t, r.c, "f2")
		f := synthFrame(t, x.bus)
		want := framecalc.Decode(f, decodeParamsOf(r.c.snap()))
		if !want.OK || x.proto == engine.SerMiller && !want.Inverted || x.proto == engine.SerIRSIRC && want.FrameBits != 20 {
			t.Fatalf("%s: the record decodes as %d bits, inverted %v (%s)", x.row, want.FrameBits, want.Inverted, want.Error)
		}
		r.show(f)
		r.c.jobs.run.Wait()
		bits := 8
		if variantProto(x.proto + 1) {
			bits = want.FrameBits
		}
		if p := r.eng.SerialConfig(); p.Proto != x.proto || p.Bits != bits || p.Inverted != want.Inverted {
			t.Errorf("%s: the trigger waits on protocol %d of %d bits, inverted %v; the screen shows %d and %v", x.row, p.Proto, p.Bits, p.Inverted, bits, want.Inverted)
		}
		if d := r.c.display(r.c.snap()); d.DecInverted != want.Inverted || variantProto(x.proto+1) && d.DecBits != want.FrameBits {
			t.Errorf("%s: the web is told %d bits, inverted %v", x.row, d.DecBits, d.DecInverted)
		}
		other := want
		other.Inverted = !want.Inverted
		r.c.noteBusFound(r.c.snap(), &other)
		r.c.noteBusFound(r.c.snap(), &want)
		r.c.noteBusFound(r.c.snap(), &other)
		r.c.jobs.run.Wait()
		if p := r.eng.SerialConfig(); p.Inverted != want.Inverted {
			t.Errorf("%s: one record read otherwise moves the trigger", x.row)
		}
		r.c.noteBusFound(r.c.snap(), &other)
		r.c.jobs.run.Wait()
		if p := r.eng.SerialConfig(); p.Inverted == want.Inverted {
			t.Errorf("%s: the bus turned over and the trigger did not follow", x.row)
		}
		set(t, r.c, "bus.protocol", "Wiegand")
		if p := r.eng.SerialConfig(); p.Bits != 0 || p.Inverted {
			t.Errorf("%s: a Wiegand bus chosen after it waits for %d bits, inverted %v", x.row, p.Bits, p.Inverted)
		}
	}
}

// TestProtocolChangeForgetsTheFrameLength: a frame length a detection found is
// that bus's: a protocol chosen by hand after it, whose frames have several, is
// not armed with it.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214
func TestProtocolChangeForgetsTheFrameLength(t *testing.T) {
	r := newViewRig(t)
	set(t, r.c, "bus.protocol", "Wiegand")
	r.c.mu.Lock()
	r.c.decBits = 34 // as fillIn keeps it
	r.c.mu.Unlock()
	r.c.setTrigTypeIndex(r.eng.stats, trigSerial)
	if p := r.eng.SerialConfig(); p.Bits != 34 {
		t.Fatalf("the detection's length: %d", p.Bits)
	}
	set(t, r.c, "bus.protocol", "IR Sony")
	if p := r.eng.SerialConfig(); p.Bits != 0 || r.c.display(r.c.snap()).DecBits != 0 {
		t.Errorf("Sony waits for frames of %d bits, a Wiegand card's", p.Bits)
	}
}

// The rate of a slow bus is there after a restart, one out of any bus's range is
// the bus's usual one.
// TRLC-LINKS: REQ-DSO-222
func TestSlowRatesSurviveARestart(t *testing.T) {
	for _, c := range []struct{ proto, baud, want int }{
		{framecalc.ProtoMorse, 17, 17},
		{framecalc.ProtoMorse, 8, 8},
		{framecalc.ProtoDCF77, 1, 1},
		{framecalc.ProtoMorse, 0, 17},
		{framecalc.ProtoUART, 49, 115200},
		{framecalc.ProtoCAN, -3, 500000},
		{framecalc.ProtoUART, 50, 50},
	} {
		r := newViewRig(t)
		r.c.ApplySettingsView(settings.ViewState{Decode: settings.Decode{Proto: c.proto, Baud: c.baud, ChB: 1}})
		if got := r.c.SettingsView().Decode.Baud; got != c.want {
			t.Errorf("%s at %d comes back at %d, want %d", protoName(c.proto), c.baud, got, c.want)
		}
	}
}

// A 1-Wire bus that runs in overdrive is set so by hand: the decoder and the
// trigger start at that speed.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-222, REQ-DSO-013
func TestOneWireOverdriveIsSetByHand(t *testing.T) {
	r := newViewRig(t)
	set(t, r.c, "bus.protocol", "1-Wire")
	set(t, r.c, "bus.trigger_on", "On")
	for _, speed := range []string{"Overdrive", "Standard"} {
		set(t, r.c, "bus.onewire_speed", speed)
		over := speed == "Overdrive"
		if p := r.eng.SerialConfig(); p.Overdrive != over {
			t.Errorf("%s: the trigger has overdrive %v at %d b/s", speed, p.Overdrive, p.Baud)
		}
		if p := decodeParamsOf(r.c.snap()); framecalc.OneWireOverdrive(p.Baud) != over {
			t.Errorf("%s: the decoder runs at %d b/s", speed, p.Baud)
		}
		if got := rowText(r.c, "bus.onewire_speed"); got != speed {
			t.Errorf("the row reads %q, want %q", got, speed)
		}
	}
}
