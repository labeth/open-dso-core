// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// A fault in AUTO or in a search for a bus puts every setting back before the
// settings pass for the user's again.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-137, REQ-DSO-214, REQ-DSO-223, REQ-DSO-293
func TestAFaultInAutoPutsTheSettingsBack(t *testing.T) {
	for _, x := range []struct {
		name  string
		begin func(*testing.T, *Controller)
	}{
		{"AUTO's sweep", func(t *testing.T, c *Controller) { t.Helper(); pressAuto(t, c, false) }},
		{"AUTO's search for the bus", func(t *testing.T, c *Controller) { t.Helper(); pressAuto(t, c, true) }},
		{"Auto-detect", func(t *testing.T, c *Controller) {
			t.Helper()
			was := c.snap().st.TdivSet()
			c.autoDecodeBus()
			for end := time.Now().Add(time.Minute); c.snap().st.TdivSet() == was; time.Sleep(5 * time.Millisecond) {
				if time.Now().After(end) || !c.searching() {
					t.Fatal("the search never stepped the time/div: it proves nothing")
				}
			}
		}},
	} {
		t.Run(x.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b, _, before := searchBench(t, wsview.Bus, tone)
				var fail atomic.Bool
				source := b.c.frameFn
				b.c.frameFn = func(fn func(*sample.Frame)) {
					if fail.Swap(false) {
						panic("a fault in the frames")
					}
					source(fn)
				}
				x.begin(t, b.c)
				fail.Store(true)
				for end := time.Now().Add(5 * time.Minute); !b.c.SettingsOwn(); time.Sleep(time.Millisecond) {
					if time.Now().After(end) {
						t.Fatal("it never ended")
					}
				}
				if fail.Load() {
					t.Fatal("no fault: it proves nothing")
				}
				if b.c.AutosetBusy() || b.c.searching() {
					t.Error("it is still under way")
				}
				if d := settingsDiffer(before, allSettings(b.c)); len(d) > 0 {
					t.Errorf("not as before: %v", d)
				}
				<-b.c.End()
			})
		})
	}
}

// A fault in Auto-detect puts the settings back wherever in the search it strikes: at
// each of the first reads of a capture in turn, the look at whether the scope waits for
// its trigger before the search proper among them.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-214, REQ-DSO-293
func TestAFaultAnywhereInAutoDetectPutsTheSettingsBack(t *testing.T) {
	for at := range int64(12) {
		t.Run(fmt.Sprintf("read %d", at), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b, _, before := searchBench(t, wsview.Bus, tone)
				var reads atomic.Int64
				source := b.c.frameFn
				b.c.frameFn = func(fn func(*sample.Frame)) {
					if reads.Add(1) == at+1 {
						panic("a fault in the frames")
					}
					source(fn)
				}
				b.c.autoDecodeBus()
				for end := time.Now().Add(5 * time.Minute); !b.c.SettingsOwn(); time.Sleep(time.Millisecond) {
					if time.Now().After(end) {
						t.Fatal("it never ended")
					}
				}
				if reads.Load() <= at {
					t.Fatal("no fault: it proves nothing")
				}
				if b.c.searching() {
					t.Error("it is still under way")
				}
				if d := settingsDiffer(before, allSettings(b.c)); len(d) > 0 {
					t.Errorf("not as before: %v", d)
				}
				<-b.c.End()
			})
		})
	}
}
