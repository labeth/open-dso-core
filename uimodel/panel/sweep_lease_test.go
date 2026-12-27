// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/sample"
)

// endedLook is an engine whose AUTO is ended as its slow look begins.
type endedLook struct {
	*fakeEng
	stop  chan struct{}
	lease time.Duration
}

// TRLC-LINKS: REQ-DSO-137
func (e *endedLook) LeaseSearchView(d time.Duration) {
	if e.lease = d; d > 0 {
		close(e.stop)
	}
}

// AUTO ended in its slow look gives the live view back at once.
// TRLC-LINKS: REQ-DSO-137
func TestAnEndedLookGivesTheLiveViewBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, base, fe := newC(t)
		eng := &endedLook{fakeEng: base, stop: make(chan struct{})}
		c := newCtl(eng, fe, testTdivs, 500e-6, t.Logf)
		seq, flat := uint64(0), sample.FlatLine(1000)
		c.SetFrameSource(func(fn func(*sample.Frame)) {
			seq++
			fn(&sample.Frame{Seq: seq, SampleS: 1e-4, Snapshot: sample.Settings{TdivS: 1e-2}, Traces: []sample.Trace{{Codes8: flat, Valid: 1000}, {Ch: 1, Codes8: flat, Valid: 1000}}})
		})
		if _, _, ok := c.autoSweepLook(eng.stop, 1, autoSweepTdivs[len(autoSweepTdivs)-1]); ok {
			t.Fatal("the look was not ended: it proves nothing")
		}
		if eng.lease != 0 {
			t.Errorf("the search's view is held for %v", eng.lease)
		}
	})
}
