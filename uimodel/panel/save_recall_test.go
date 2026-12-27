// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/settings"
)

// The Save/Recall key opens the FILE tab: a row per numbered setup with what
// it holds, saving and recalling from the F-keys beside it, and the lamp says
// the settings are the ones last saved or recalled.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-212
func TestSaveRecallKeyFileTab(t *testing.T) {
	c, eng, _ := newC(t)
	m := &memSlots{saved: map[int]bool{}}
	c.SetSetupMemory(m)
	press(t, c, "f2", "saverecall")
	st := c.PanelStatus()
	if st.Sheet.Tab != "file" || st.Sheet.Row.ID != "file.setup1" || st.FKeys[0].Label != "Save" || st.FKeys[1].Value != "empty" {
		t.Fatalf("Save/Recall key: %+v keys %+v", st.Sheet, st.FKeys)
	}
	turn(c, "adjust", 1) // slot 2
	pickKey(t, c, "Recall")
	if !strings.Contains(c.View().Notice, "setup 2 is empty") || len(m.rec) != 0 {
		t.Fatalf("recall of an empty slot: %q %v", c.View().Notice, m.rec)
	}
	pickKey(t, c, "Save")
	if !m.saved[2] || c.View().Notice != "Setup saved to slot 2" || eng.lastLEDs()&ledSaveRec == 0 {
		t.Fatalf("save: %v %q lamps %#04x", m.saved, c.View().Notice, eng.lastLEDs())
	}
	if st := c.PanelStatus(); st.FKeys[1].Value != "into BUS" || !strings.HasPrefix(rowText(c, "file.setup2"), "BUS") {
		t.Fatalf("slot 2 after save: keys %+v row %q", st.FKeys, rowText(c, "file.setup2"))
	}
	c.SheetSet("trig.mode", nil, "Normal")
	if c.afterInput(); eng.lastLEDs()&ledSaveRec != 0 {
		t.Fatal("the lamp stayed lit after a change")
	}
	pickKey(t, c, "Recall")
	if len(m.rec) != 1 || m.rec[0] != 2 || eng.lastLEDs()&ledSaveRec == 0 {
		t.Fatalf("recall: %v lamps %#04x", m.rec, eng.lastLEDs())
	}
	press(t, c, "saverecall")
	mustState(t, c, "BUS", "workspace")
}

// slowSlots is a store whose save takes until go: a stick that syncs slowly.
type slowSlots struct {
	memSlots
	in, done chan struct{}
}

// TRLC-LINKS: REQ-DSO-136
func (m *slowSlots) SaveSetup(n int) error {
	close(m.in)
	<-m.done
	return m.memSlots.SaveSetup(n)
}

// A setup's save syncs three times. It takes the settings of the press, and
// neither the keys, nor the picture, nor the captures wait for the stick; the
// notice says that it is being saved, and how it ended.
// TRLC-LINKS: REQ-DSO-136
func TestASlowSaveHoldsNeitherKeysNorPicture(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newViewRig(t)
		m := &slowSlots{memSlots{saved: map[int]bool{}}, make(chan struct{}), make(chan struct{})}
		r.c.SetSetupMemory(m)
		r.c.looping.Store(true)
		defer r.c.looping.Store(false)
		if err := r.c.saveSlot(3); err != nil { // a wait for the stick ends the test as a deadlock
			t.Fatal(err)
		}
		<-m.in
		if n := r.c.PanelStatus().Notice; n != "Setup 03: saving..." {
			t.Errorf("under way: %q", n)
		}
		r.show(fastUART())
		_ = r.c.HUD(2)
		if err := r.c.saveSlot(4); !errors.Is(err, errSetupSaving) {
			t.Errorf("a second save meanwhile: %v", err)
		}
		if err := r.c.recallSlot(3); !errors.Is(err, errSetupSaving) {
			t.Errorf("a recall of it meanwhile: %v", err)
		}
		close(m.done)
		synctest.Wait()
		if n := r.c.PanelStatus().Notice; !m.saved[3] || n != "Setup saved to slot 3" {
			t.Errorf("the save: %v, %q", m.saved, n)
		}
	})
}

// failSlots is a store that cannot write.
type failSlots struct{ memSlots }

// TRLC-LINKS: REQ-DSO-136
func (*failSlots) SaveSetup(int) error { return errors.New("no space left on device") }

// A save that failed says why.
// TRLC-LINKS: REQ-DSO-136
func TestAFailedSaveSaysWhy(t *testing.T) {
	c, _, _ := newC(t)
	c.SetSetupMemory(&failSlots{memSlots{saved: map[int]bool{}}})
	press(t, c, "saverecall")
	pickKey(t, c, "Save")
	if n := c.View().Notice; n != "Setup 01 not saved: no space left on device" {
		t.Errorf("notice %q", n)
	}
}

// PRINT saves through the hardcopy hook and shows the file name; without a
// hook it says so, not claim-and-ignore.
// TRLC-LINKS: REQ-DSO-136
func TestPrintKeyShowsResult(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, _, _ := newC(t)
		press(t, c, "print")
		if n := c.View().Notice; n != "Print unavailable: this scope has no USB screenshot" {
			t.Fatalf("no hook: notice %q", n)
		}
		done := make(chan struct{})
		c.SetHardcopy(func() (string, error) { defer close(done); return "SDS0007.png", nil })
		press(t, c, "print")
		<-done
		deadline := time.Now().Add(time.Second)
		for c.View().Notice != "Print · screenshot saved to USB · SDS0007.png" {
			if time.Now().After(deadline) {
				t.Fatalf("notice %q", c.View().Notice)
			}
			time.Sleep(time.Millisecond)
		}
	})
}

// A slot's row summarises what it holds: the workspace, the timebase, the
// trigger, the channels, the decoder and the view.
// TRLC-LINKS: REQ-DSO-136
func TestSetupSummary(t *testing.T) {
	st := settings.Settings{
		TdivS: 500e-6, Trigger: settings.Trigger{Rising: true, Source: 1, LevelCode: 31437},
		Ch:     [2]settings.Channel{{VdivV: 1, Probe: 10}, {VdivV: 0.5, Probe: 1}},
		Decode: settings.Decode{Proto: 2}, ViewMode: 2,
		UI: settings.UI{Set: true, Workspace: 2},
	}
	if got := setupSummary(st, &boardLevels{}); got != "SPECTRUM  500us/div  C2^ 0V  C1 10V C2 500mV  UART  FFT" {
		t.Fatalf("summary %q", got)
	}
}

// The reason a recall failed is the store's, not always "empty".
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-072
func TestARecallSaysTheStoresReason(t *testing.T) {
	c, _, _ := newC(t)
	c.SetSetupMemory(&memSlots{saved: map[int]bool{1: true}, bad: errors.New("setup 1 is damaged")})
	press(t, c, "f2", "saverecall")
	pickKey(t, c, "Recall")
	if n := c.View().Notice; !strings.Contains(n, "setup 1 is damaged") || strings.Contains(n, "empty") {
		t.Fatalf("notice %q", n)
	}
}
