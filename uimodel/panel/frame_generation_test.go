// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// genFrame is the live view of spiBus at tdiv captured with settings gen.
// TRLC-LINKS: REQ-DSO-214
func genFrame(seq, gen uint64, tdiv float64) *sample.Frame {
	f := spiFrameFrom(seq, tdiv, 0, 360e-6, true) // in the pause before a packet
	f.CaptureGen = gen
	return f
}

// listCounts are the packets the list's caption's rows and the sheet's
// summary count.
// TRLC-LINKS: REQ-DSO-214
func listCounts(c *Controller) (rows int, sheet string) {
	s := c.snap()
	c.amu.Lock()
	defer c.amu.Unlock()
	r, live, _ := busShown(s, &c.ana)
	sheet, _ = listedPackets(c.ana.res, r, live, false)
	return len(r), sheet
}

// The packet list is of the captures shown: a slower capture still in the
// pipeline as the time per division changed gives it no rows, and neither do
// the rows of a stopped or a leased record, longer than the pictures, once
// the scope runs. "14 packets" of 500 us/div stood at 50 us/div for good.
// TRLC-LINKS: REQ-DSO-214
func TestPacketListLeavesWhatIsNoLongerCaptured(t *testing.T) {
	c, eng, _ := spiCtl(t, wsview.Bus)
	set := func(gen uint64, tdiv float64) {
		eng.statMu.Lock()
		eng.stats.CaptureGen, eng.stats.TdivS = gen, tdiv
		eng.statMu.Unlock()
	}
	check := func(step string, want int) {
		t.Helper()
		if n, sheet := listCounts(c); n != want || sheet != join(itoa(want), " ", plural(want, "packet"), ", ", itoa(8*want), " bytes on screen") {
			t.Errorf("%s: %d rows, sheet %q, want %d packets", step, n, sheet, want)
		}
	}
	deep := func(seq, gen uint64) *sample.Frame { // 5 ms of samples
		f := spiFrame(seq, 500e-6, 512e-9, false)
		f.CaptureGen = gen
		return f
	}
	set(1, 500e-6)
	c.OnFrame(deep(1, 1))
	many, _ := listCounts(c)
	if many < 8 {
		t.Fatalf("500 us/div lists %d packets", many)
	}
	set(2, 50e-6)
	for seq := uint64(2); seq < 5; seq++ {
		c.OnFrame(deep(seq, 1)) // captured before the change
	}
	check("the plot acquiring", 0) // its picture is gone, and the rows with it
	if p := c.busPane(c.snap()); len(p.Lines) != 0 || len(p.Marks) != 0 || p.Empty != busAcquiring || strings.Contains(p.Caption, "packet") {
		t.Errorf("the plot acquiring: %d lines, %d marks, %q, caption %q", len(p.Lines), len(p.Marks), p.Empty, p.Caption)
	}
	c.OnFrame(genFrame(5, 2, 50e-6))
	check("50 us/div", 1)

	eng.SetRunning(false)
	c.OnFrame(deep(6, 2)) // the stopped record, read whole
	check("stopped", many)
	eng.SetRunning(true)
	set(3, 50e-6)
	c.OnFrame(deep(7, 2)) // still shown as the run starts
	c.OnFrame(genFrame(8, 3, 50e-6))
	check("running again", 1)

	c.OnFrame(deep(9, 3)) // a lease's record at the same settings
	c.OnFrame(genFrame(10, 3, 50e-6))
	check("a lease ended", 1)
}

// Nothing that starts over with the settings takes a capture of the ones
// before: MEASURE's statistics, COMPARE's repeat verdict and BUS's eye count
// the captures of the generation set, and the frequency is not read off a
// stale one.
// TRLC-LINKS: REQ-DSO-215, REQ-DSO-217, REQ-DSO-218
func TestStaleFramesCountForNothing(t *testing.T) {
	c, eng, now := spiCtl(t, wsview.Measure)
	c.mu.Lock()
	c.meas, c.showMeas = []measItem{{ch: 0, param: mPkpk}}, true
	c.mu.Unlock()
	set := func(gen uint64) {
		eng.statMu.Lock()
		eng.stats.CaptureGen = gen
		eng.statMu.Unlock()
	}
	seq := uint64(0)
	feed := func(n int, gen uint64) {
		for range n {
			seq++
			*now = now.Add(stabEvery)
			c.OnFrame(genFrame(seq, gen, 50e-6))
		}
	}
	set(1)
	feed(4, 1)
	if c.ana.statN != 4 || len(c.ana.stabRes) != 3 {
		t.Fatalf("4 captures: %d readings, %d verdicts", c.ana.statN, len(c.ana.stabRes))
	}
	c.eng.SetTrigSource(1) // both start over
	set(2)
	feed(5, 1)
	if c.ana.statN != 0 || len(c.ana.stabRes) != 0 || c.ana.stabLows != nil {
		t.Errorf("captures of before the change: %d readings, %d verdicts", c.ana.statN, len(c.ana.stabRes))
	}
	if !(c.ana.trig.hz == 0 || c.ana.trig.ch != 1) {
		t.Errorf("the frequency of a stale capture: %+v", c.ana.trig)
	}
	feed(3, 2)
	if c.ana.statN != 3 || len(c.ana.stabRes) != 2 {
		t.Errorf("3 captures of the new settings: %d readings, %d verdicts", c.ana.statN, len(c.ana.stabRes))
	}
	eng.SetRunning(false) // stopped, the record shown is the one there is
	feed(1, 1)
	if s := c.snap(); staleFrame(s, genFrame(1, 1, 500e-6)) {
		t.Error("a stopped scope's record is stale")
	}
}

// A mask is built of captures of the settings it was started with: the ones
// in the pipeline are passed over.
// TRLC-LINKS: REQ-DSO-139
func TestMaskBuildTakesNoStaleFrame(t *testing.T) {
	synctest.Test(t, testMaskBuildTakesNoStaleFrame)
}

// testMaskBuildTakesNoStaleFrame is TestMaskBuildTakesNoStaleFrame in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-139
func testMaskBuildTakesNoStaleFrame(t *testing.T) {
	c, eng, _ := spiCtl(t, wsview.Compare)
	eng.statMu.Lock()
	eng.stats.CaptureGen = 2
	eng.statMu.Unlock()
	seq := uint64(0)
	c.SetFrameSource(func(fn func(*sample.Frame)) {
		seq++
		f := genFrame(seq, 1, 50e-6)
		if seq > 10 {
			f.CaptureGen = 2
		} else { // another height: it would widen the mask
			for i := range f.Traces[0].Codes8 {
				f.Traces[0].Codes8[i] = 250
			}
		}
		f.TriggerAt = 2048
		fn(f)
	})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	c.mu.Lock()
	gen := c.maskGen
	c.maskBuilding = true
	c.mu.Unlock()
	c.maskBuildRun(gen, 8, 1, 1, 0, .5)
	if ctx.Err() != nil {
		t.Fatal("the build hung")
	}
	eng.statMu.Lock()
	m := eng.mask
	eng.statMu.Unlock()
	if m == nil {
		t.Fatal("no mask")
	}
	for _, v := range m.Hi {
		if v > 230 {
			t.Fatalf("the mask reaches %d: a stale capture is in it", v)
		}
	}
}

// A record all inside one packet lists none and says why.
// TRLC-LINKS: REQ-DSO-214
func TestBusSaysThePacketIsCut(t *testing.T) {
	cut := decode.Result{OK: true, Proto: "spi", Spans: []decode.Span{{I0: 0, I1: 9, Kind: "gap"}}}
	for want, got := range map[string]string{
		"No packets on screen": busEmpty(decode.Result{OK: true, Proto: "spi"}, false),
		busAcquiring:           busEmpty(cut, true),
		"Packet cut at the edges: slower time/div": busEmpty(cut, false),
	} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
