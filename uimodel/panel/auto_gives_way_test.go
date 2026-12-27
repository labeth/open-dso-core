// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The search a lost bus asks for does not begin beside AUTO, whose sweep has the
// settings.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func TestNoSearchBeginsBesideAuto(t *testing.T) {
	c, _, _ := newC(t)
	c.autosetBusy = true
	began := false
	c.SetFrameSource(func(func(*sample.Frame)) { began = true })
	c.detectSync = true
	c.autoDecode()
	if began || c.searching() {
		t.Error("a search began")
	}
}

// Every key that changes what a search for a bus reads ends it; Print leaves it.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-214
func TestAKeyEndsTheBusSearch(t *testing.T) {
	t.Parallel()
	for key, ends := range map[string]bool{KeyForce: true, KeySet50: true, KeyCh2: true, KeyTrigLvlPush: true, KeyCh1PosPush: true, KeyHorizPosPush: true, KeyPrint: false} {
		synctest.Test(t, func(t *testing.T) {
			b, _, _ := searchBench(t, wsview.Bus, tone)
			b.c.eng.SetAcqMode(engine.AcqNormal)
			b.c.autoDecodeBus()
			time.Sleep(50 * time.Millisecond)
			if !b.c.searching() {
				t.Fatal("no search to end")
			}
			if busy := b.c.leave(key); busy || b.c.searching() == ends {
				t.Errorf("%s: busy %v, searching %v", key, busy, b.c.searching())
			}
			b.c.dropSearch()
			for b.c.searching() {
				time.Sleep(20 * time.Millisecond)
			}
			synctest.Wait()
		})
	}
}

// A search that does not end in time is said, and the key changes nothing: the
// search would put its own settings over the key's.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-214
func TestAKeyBesideAStuckSearch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, eng, _ := newC(t)
		c.ui.busDetecting = true // and never ends
		was := eng.Snapshot().Running
		if r := c.RemoteKey(KeyRunStop, false); r.OK || r.Error != errStillBusy.Error() {
			t.Errorf("a remote's key: %+v", r)
		}
		c.button(KeyRunStop)
		if eng.Snapshot().Running != was {
			t.Error("Run changed")
		}
		if n := c.snap().ui.notice; n != errStillBusy.Error() {
			t.Errorf("the screen says %q", n)
		}
	})
}

// waitingEng is a board that does not say whether it takes the serial trigger.
type waitingEng struct{ *fakeEng }

// TRLC-LINKS: REQ-DSO-013
func (waitingEng) TrigTypes() []instrument.TypeAvail { return nil }

// A search ended while it waits for the board's word on the frame trigger puts
// back the trigger from before, and one ended before that sets none.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func TestAnEndedSearchLeavesTheTrigger(t *testing.T) {
	for _, early := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			_, base, fe := newC(t)
			c := newCtl(waitingEng{base}, fe, testTdivs, 500e-6, t.Logf)
			if _, ok := c.eng.(typeLister); !ok {
				t.Fatal("not a board that names its trigger types")
			}
			base.set(func(st *instrument.Stats) { st.TrigType, st.SerialBackend = 1, "none: learning the signal levels" })
			_ = c.setDecoder(framecalc.ProtoI2C, true)
			base.set(func(st *instrument.Stats) { st.TrigType, st.SerialMode = 1, 0 })
			before, params := base.Snapshot(), base.SerialConfig()
			if early {
				c.dropSearch()
			} else {
				go func() { time.Sleep(time.Second); c.dropSearch() }()
			}
			c.frameBus(1e-6, false, 0)
			synctest.Wait()
			if st := base.Snapshot(); st.TrigType != before.TrigType || st.SerialMode != before.SerialMode || st.TrigSource != before.TrigSource || st.TrigCode != before.TrigCode {
				t.Errorf("early %v: type %d, serial %d; was %d, %d", early, st.TrigType, st.SerialMode, before.TrigType, before.SerialMode)
			}
			if p := base.SerialConfig(); p.Proto != params.Proto || len(p.Pattern) != len(params.Pattern) || len(p.Bytes) != len(params.Bytes) {
				t.Errorf("early %v: the match is %+v, was %+v", early, p, params)
			}
		})
	}
}

// A stopped board gives its word on the frame trigger once it runs, and is not
// waited for: Auto-detect on a stopped CML+ named the bus after a second and said so
// ten seconds later.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func TestAStoppedBoardIsNotAskedForItsTrigger(t *testing.T) {
	for _, running := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			_, base, fe := newC(t)
			c := newCtl(waitingEng{base}, fe, testTdivs, 500e-6, t.Logf)
			_ = c.setDecoder(framecalc.ProtoI2C, true)
			base.set(func(st *instrument.Stats) {
				st.TrigType, st.SerialBackend, st.Running = 1, "none: learning the signal levels", running
			})
			t0 := time.Now()
			c.frameBus(1e-6, false, 0)
			if took := time.Since(t0); (took < 5*time.Second) == running {
				t.Errorf("running %v: %v", running, took)
			}
			if base.Snapshot().SerialMode == 0 {
				t.Errorf("running %v: no trigger is set", running)
			}
		})
	}
}
