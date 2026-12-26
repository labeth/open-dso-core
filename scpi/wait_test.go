package scpi

import (
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// waitScope is a model whose frames the test publishes.
func waitScope(sweep hal.Sweep) (*Engine, *instrument.Model) {
	m := instrument.New(instrument.State{
		TimeDivS: 1e-3, Running: true, Sweep: sweep,
		Channels: []hal.Channel{{On: true, VoltsDiv: 1, Probe: 1}, {VoltsDiv: 1, Probe: 1}},
	}, nil)
	d := Dialect{Name: "w", Commands: Commons{Wait: WaitCapture}.Commands("*OPC?", "*WAI")}
	d.Commands = append(d.Commands, Command{"TDIV", func(c *Call) error {
		v, _, err := c.Float(true)
		if err != nil {
			return err
		}
		return c.Instrument().Change(func(s *State) error { s.TimeDivS = v; return nil })
	}})
	return New(d, m), m
}

// opc runs msg, which ends in *OPC?, and is how long it took.
func opc(t *testing.T, e *Engine, msg string) time.Duration {
	t.Helper()
	at := time.Now()
	if got := string(e.Exec([]byte(msg))); got != "1\n" {
		t.Fatalf("%s = %q", msg, got)
	}
	return time.Since(at)
}

// *OPC? answers once a record of the settings as they are is published, not
// at the next record: one of the settings before does not end the wait.
// TRLC-LINKS: REQ-DSO-024
func TestOPCWaitsForARecordOfTheSettings(t *testing.T) {
	e, m := waitScope(hal.Auto)
	old := m.State().CaptureGen
	m.Published(&sample.Frame{CaptureGen: old})
	if d := opc(t, e, "*OPC?"); d > time.Second {
		t.Errorf("with a record of the settings at hand *OPC? took %v", d)
	}
	go func() {
		time.Sleep(50 * time.Millisecond)
		m.Published(&sample.Frame{CaptureGen: old}) // the capture under way at the change
		time.Sleep(100 * time.Millisecond)
		m.Published(&sample.Frame{CaptureGen: m.State().CaptureGen})
	}()
	if d := opc(t, e, "TDIV 2E-3;*OPC?"); d < 150*time.Millisecond || d > 5*time.Second {
		t.Errorf("*OPC? after a new time/div took %v, want the 150 ms to its record", d)
	}
}

// A record of the settings made while the input settled ends no *OPC?, and a
// reading waits up to a second for one that is a reading at the settings.
// TRLC-LINKS: REQ-DSO-024, REQ-DSO-311
func TestAReadingIsOfTheSettings(t *testing.T) {
	e, m := waitScope(hal.Auto)
	e.Register(Command{"READ?", func(c *Call) error { WaitReading(c); c.Reply("READ", "1"); return nil }})
	frame := func(unsettled bool) *sample.Frame {
		s := m.State()
		return &sample.Frame{CaptureGen: s.CaptureGen, ScaleGen: s.ScaleGen, Status: hal.Status{Unsettled: unsettled}}
	}
	m.Published(frame(false))
	took := func(msg string) time.Duration {
		at := time.Now()
		e.Exec([]byte(msg))
		return time.Since(at)
	}
	if d := took("READ?"); d > 500*time.Millisecond {
		t.Errorf("a reading of the record at hand took %v", d)
	}
	for _, msg := range []string{"TDIV 2E-3;READ?", "TDIV 1E-3;*OPC?"} {
		go func() {
			time.Sleep(50 * time.Millisecond)
			m.Published(frame(true))
			time.Sleep(100 * time.Millisecond)
			m.Published(frame(false))
		}()
		if d := took(msg); d < 150*time.Millisecond {
			t.Errorf("%s took %v, want the 150 ms to its settled record", msg, d)
		}
	}
	if d := took("TDIV 2E-3;READ?"); d < readWait || d > 10*readWait {
		t.Errorf("a reading no record comes for took %v, want %v", d, readWait)
	}
}

// A scope that makes no capture is not waited for.
// TRLC-LINKS: REQ-DSO-024
func TestOPCDoesNotWaitWithoutCaptures(t *testing.T) {
	for name, tc := range map[string]struct {
		sweep hal.Sweep
		set   func(m *instrument.Model)
		most  time.Duration
	}{
		"stopped":               {hal.Auto, func(m *instrument.Model) { m.SetRunning(false) }, 500 * time.Millisecond},
		"every channel off":     {hal.Auto, func(m *instrument.Model) { _ = m.Change(func(s *State) error { s.Channels[0].On = false; return nil }) }, 500 * time.Millisecond},
		"waiting for a trigger": {hal.NormalSweep, func(*instrument.Model) {}, 3 * time.Second},
		"a single shot armed":   {hal.Auto, func(m *instrument.Model) { m.SetSingle() }, 3 * time.Second},
	} {
		e, m := waitScope(tc.sweep)
		tc.set(m)
		if d := opc(t, e, "TDIV 5E-3;*OPC?"); d > tc.most {
			t.Errorf("%s: *OPC? took %v", name, d)
		}
	}
}

// Without a record for a while in NORMAL the scope counts as waiting at
// once; a trigger just armed still gets its screen to fire.
// TRLC-LINKS: REQ-DSO-024
func TestOPCInNormal(t *testing.T) {
	e, m := waitScope(hal.NormalSweep)
	m.Published(&sample.Frame{CaptureGen: m.State().CaptureGen})
	time.Sleep(1100 * time.Millisecond)
	if d := opc(t, e, "TDIV 2E-3;*OPC?"); d > 900*time.Millisecond {
		t.Errorf("with no trigger lately *OPC? took %v", d)
	}
	go func() {
		time.Sleep(60 * time.Millisecond)
		m.Published(&sample.Frame{CaptureGen: m.State().CaptureGen})
	}()
	opc(t, e, "TDIV 5E-3;*OPC?")
	m.WithFrame(func(f *sample.Frame) {
		if f.CaptureGen != m.State().CaptureGen {
			t.Error("*OPC? answered before the record a trigger gave at once")
		}
	})
}
