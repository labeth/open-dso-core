// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/instrument"
)

// Run control from the page and SCPI (RunControl) is the scope's own keys'.

// While BUS streams, a Single or a run in a trigger mode from outside is
// refused with the reason, Stop and the toggle end the stream, and the toggle
// starts it again.
// TRLC-LINKS: REQ-DSO-024, REQ-DSO-162, REQ-DSO-212
func TestRunControlReachesTheBusStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, rs, uart := streamRig(t)
		c := r.c
		press(t, c, "f2", "adjustpush") // BUS finds the UART
		uart()
		set(t, c, "bus.stream", "On")
		if !rs.Active() {
			t.Fatal("no stream runs")
		}
		for _, ask := range []int{RunSingle, RunAuto, RunNormal, RunGo} {
			norm := r.eng.Snapshot().Norm
			if on, err := c.RunControl(ask); !errors.Is(err, errStreamRuns) || !on || !rs.Active() || r.eng.Snapshot().Norm != norm {
				t.Errorf("asked %d while the bus streams: runs %v, %v; stream %v", ask, on, err, rs.Active())
			}
		}
		if on, err := c.RunControl(RunToggle); on || err != nil || rs.Active() {
			t.Fatalf("Run/Stop: runs %v, %v; stream %v", on, err, rs.Active())
		}
		if on, err := c.RunControl(RunToggle); !on || err != nil || !rs.Active() {
			t.Fatalf("Run/Stop again: runs %v, %v; stream %v", on, err, rs.Active())
		}
		if _, err := c.RunControl(RunStop); err != nil || rs.Active() {
			t.Fatalf("Stop: %v; stream %v", err, rs.Active())
		}
	})
}

// Run control from outside ends a decoded capture a page holds, as the keys do.
// TRLC-LINKS: REQ-DSO-024, REQ-DSO-212
func TestRunControlEndsAPagesDecodedCapture(t *testing.T) {
	for _, ask := range []int{RunAuto, RunSingle, RunStop} {
		r := newViewRig(t)
		r.eng.set(func(st *instrument.Stats) { st.DecodedWeb = true })
		if _, err := r.c.RunControl(ask); err != nil || r.eng.webEnds != 1 {
			t.Errorf("asked %d: %v, the page's capture ended %d times", ask, err, r.eng.webEnds)
		}
	}
}

// A bus stream that still reads its levels is stopped by Run/Stop and refuses
// Single: it is neither active nor waiting then, and started all the same.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-212
func TestRunStopEndsAStreamThatStarts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, rs, uart := streamRig(t)
		c := r.c
		press(t, c, "f2", "adjustpush") // BUS finds the UART
		uart()
		c.mu.Lock()
		c.detectSync = false // the start runs beside the keys, as on the scope
		c.mu.Unlock()
		set(t, c, "bus.stream", "On")
		synctest.Wait()
		if n, _ := rs.counts(); n != 0 || !c.streamRuns() {
			t.Fatalf("%d starts, runs %v: the stream was to be on its way", n, c.streamRuns())
		}
		if err := c.single1(); !errors.Is(err, errStreamRuns) {
			t.Errorf("Single while the stream starts: %v", err)
		}
		press(t, c, "run")
		if c.streamRuns() {
			t.Error("Run/Stop left the start under way")
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if n, _ := rs.counts(); n != 0 || rs.Active() || r.eng.Snapshot().Running {
			t.Errorf("a minute after Stop: %d starts, stream %v, running %v", n, rs.Active(), r.eng.Snapshot().Running)
		}
		press(t, c, "run")
		time.Sleep(time.Minute)
		synctest.Wait()
		if n, _ := rs.counts(); n != 1 {
			t.Errorf("Run again: %d starts", n)
		}
	})
}

// Force from SCPI is refused on a stopped scope, as the key is.
// TRLC-LINKS: REQ-DSO-024, REQ-DSO-212
func TestForceFromOutsideIsRefusedStopped(t *testing.T) {
	r := newViewRig(t)
	r.eng.SetRunning(false)
	if err := r.c.ForceNow(); err == nil {
		t.Error("a stopped scope took Force")
	}
}

// Auto, Single, then a setup saved in Normal recalled: Run stays in Normal on
// the scope as on the page. Without a mode chosen since, Run brings Auto back.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-136, REQ-DSO-212
func TestRunAfterSingleKeepsTheModeChosenSince(t *testing.T) {
	c, m, _ := halRig(t, 2)
	shot := func() {
		t.Helper()
		m.SetNorm(false)
		if err := c.single1(); err != nil {
			t.Fatal(err)
		}
		m.OwnerStop(true)
		c.SyncLEDs()
	}
	shot()
	_ = c.setRun(RunGo)
	if st := m.Snapshot(); st.Norm || !st.Running {
		t.Errorf("Run after Single: Normal %v, running %v", st.Norm, st.Running)
	}
	shot()
	m.SetNorm(true) // as a recall sets it
	c.SyncLEDs()
	_ = c.setRun(RunGo)
	if st := m.Snapshot(); !st.Norm || !st.Running {
		t.Errorf("Run after Single and a setup in Normal: Normal %v, running %v", st.Norm, st.Running)
	}
}
