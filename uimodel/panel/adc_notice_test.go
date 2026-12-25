// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"testing"
	"time"

	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
)

// Converters that stay stuck after the engine's recoveries show a notice
// over the plot until they convert again; a tool's notice shows first.
// TRLC-LINKS: REQ-DSO-231
func TestADCFaultNotice(t *testing.T) {
	c, eng, _ := newC(t)
	if n := c.View().Notice; n != "" {
		t.Fatalf("notice %q with healthy converters", n)
	}
	fault := "ADC fault: converter E2 not converting - restart the scope"
	eng.set(func(st *instrument.Stats) { st.ADCFault = fault })
	if n := c.View().Notice; n != fault {
		t.Errorf("notice %q", n)
	}
	c.toast("AUTO: done", time.Second)
	if n := c.View().Notice; n != "AUTO: done" {
		t.Errorf("a tool's notice: %q", n)
	}
	c.mu.Lock()
	c.ui.noticeUnt = time.Time{}
	c.mu.Unlock()
	eng.set(func(st *instrument.Stats) { st.ADCFault = "" })
	if n := c.View().Notice; n != "" {
		t.Errorf("notice %q after the converters came back", n)
	}
}

// Long work's notice (SetBusy) shows with its share done over a tool's
// notice and the converter fault, until it is cleared.
// TRLC-LINKS: REQ-DSO-211
func TestBusyNotice(t *testing.T) {
	c, eng, _ := newC(t)
	eng.set(func(st *instrument.Stats) { st.ADCFault = "ADC fault" })
	c.toast("AUTO: done", time.Second)
	c.SetBusy("Zero calibration: 1 V/div", .4)
	v := c.View()
	if v.Notice != "Zero calibration: 1 V/div" || !v.HasProgress || v.Progress != .4 {
		t.Errorf("busy view %q %v %g", v.Notice, v.HasProgress, v.Progress)
	}
	c.SetBusy("x", 3)
	if p := c.View().Progress; p != 1 {
		t.Errorf("progress %g past the end, want 1", p)
	}
	c.SetBusy("", 0)
	if v := c.View(); v.HasProgress || v.Notice != "AUTO: done" {
		t.Errorf("after clearing: %q %v", v.Notice, v.HasProgress)
	}
}

// Captures that should come and do not are said over every other notice, and
// the picture's state is no longer running; a restart is said below a tool's
// notice.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-304
func TestCaptureFaultNotice(t *testing.T) {
	c, eng, _ := newC(t)
	c.SetBusy("Zero calibration: 1 V/div", .4)
	eng.set(func(st *instrument.Stats) {
		st.Running, st.Notice, st.CaptureFault = true, "No new captures", true
	})
	if n := c.View().Notice; n != "No new captures" {
		t.Errorf("notice %q", n)
	}
	st := eng.Snapshot()
	var hud render.HUD
	if c.fillHUDWait(&hud, &st); !hud.CaptureFault {
		t.Error("the head shows live captures")
	}
	eng.set(func(st *instrument.Stats) { st.Notice, st.CaptureFault = "The scope restarted", false })
	if n := c.View().Notice; n != "Zero calibration: 1 V/div" {
		t.Errorf("long work's notice: %q", n)
	}
	c.SetBusy("", 0)
	if n := c.View().Notice; n != "The scope restarted" {
		t.Errorf("notice %q", n)
	}
}
