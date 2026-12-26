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
