// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"bytes"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/sample"
)

// slotFrame is a frame of n samples of value v in a slot of s.
// TRLC-LINKS: REQ-DSO-1003
func slotFrame(t *testing.T, s *sample.Slots, n int, v uint8) *sample.Frame {
	t.Helper()
	h, ok := s.Take()
	if !ok {
		t.Fatal("no slot")
	}
	codes, _ := h.Memory()
	codes = codes[:n]
	for i := range codes {
		codes[i] = v
	}
	return &sample.Frame{SampleS: 1e-6, Depth: n, WinPoints: n, Store: h, Traces: []sample.Trace{{Format: sample.Format8, Codes8: codes, Valid: n}}}
}

// detectWith has a look run det until the test ends.
// TRLC-LINKS: REQ-DSO-214
func detectWith(t *testing.T, det func(f *sample.Frame, format string, pair [2]int, step func()) decode.Result) {
	t.Helper()
	was := detectPair
	detectPair = det
	t.Cleanup(func() { detectPair = was })
}

// A bus search that runs out of time in a decoder leaves it the record it
// reads: its memory goes back to the acquisition when the decoder ends.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-1003
func TestASearchGivenUpKeepsItsRecord(t *testing.T) {
	const n = 1 << 12
	for _, part := range []bool{false, true} {
		slots := sample.NewSlots(1, n)
		slots.Poison()
		f := slotFrame(t, slots, n, 77)
		release, read := make(chan struct{}), make(chan []uint8, 1)
		detectWith(t, func(f *sample.Frame, _ string, _ [2]int, _ func()) decode.Result {
			<-release
			read <- bytes.Clone(f.Codes8(0))
			return decode.Result{}
		})
		c := &Controller{}
		look := f
		if part { // of the record's own words
			head := *f
			head.Traces = []sample.Trace{f.Traces[0]}
			look = &head
		}
		if _, ok := c.detectFor(look, [2]int{0, 0}, time.Millisecond); ok {
			t.Fatal("an answer from a decoder that has not ended")
		}
		f.Release()
		if slots.Free() {
			t.Errorf("part %v: the record's memory is free while the decoder reads it", part)
		}
		close(release)
		if got := <-read; len(got) != n || bytes.Count(got, []byte{77}) != n {
			t.Errorf("part %v: the decoder read %d samples, not all of the record", part, len(got))
		}
		for end := time.Now().Add(10 * time.Second); !slots.Free(); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("part %v: the ended decoder keeps the record", part)
			}
		}
	}
}

// A fault in a search's decoder, or in a job beside the panel, ends that and
// not the program: the screen says so and nothing waits for it.
// TRLC-LINKS: REQ-DSO-001, REQ-DSO-135, REQ-DSO-214
func TestAFaultBesideThePanelIsTold(t *testing.T) {
	told := func(c *Controller) bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.sayFaultLocked() // as the next read for a picture does: the lock may have been busy
		return c.ui.notice == "A fault in the scope's program ended this" && !c.ui.busDetecting && !c.autosetBusy
	}
	detectWith(t, func(*sample.Frame, string, [2]int, func()) decode.Result { panic("index out of range") })
	c := &Controller{logf: t.Logf}
	f := &sample.Frame{SampleS: 1e-6, Traces: []sample.Trace{{Format: sample.Format8, Codes8: make([]uint8, 64), Valid: 64}}}
	if res, ok := c.detectFor(f, [2]int{0, 0}, 10*time.Second); !ok || res.OK || !told(c) {
		t.Errorf("a decoder's fault: %+v %v, notice %q", res, ok, c.ui.notice)
	}
	c = &Controller{logf: t.Logf}
	c.ui.busDetecting, c.autosetBusy = true, true
	c.work(func() { panic("a fault") })
	<-c.End()
	if !told(c) {
		t.Errorf("a search's fault: busy %v %v, notice %q", c.ui.busDetecting, c.autosetBusy, c.ui.notice)
	}
}
