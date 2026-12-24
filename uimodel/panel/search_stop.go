// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"runtime"
	"sync/atomic"
	"time"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
)

// A look's calculation is bounded: a busy line beside an open input took the
// CML+ 14 s to name no bus. The whole record has lookWhole; what it does not
// name by then is looked for in the first lookShare of it, in lookPart.
const (
	lookWhole = 3 * time.Second
	lookPart  = 2 * time.Second
	lookShare = 8
	leaveWait = 2 * time.Second       // a key's wait for what it stops to end
	leaveLook = 5 * time.Millisecond  // how often it looks
	dropLook  = 20 * time.Millisecond // how often a calculation's wait does
)

// dropSearch ends the search for a bus under way: its waits and its
// calculation give up at once. The next search starts anew (searchAnew).
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func (c *Controller) dropSearch() { c.searchDrop.Store(true) }

// searchAnew begins a search: one dropped before is over.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) searchAnew() { c.searchDrop.Store(false) }

// stopsAuto reports a key or knob that ends AUTO, and leavesSearch one that
// ends a search for a bus without it (a menu works beside that one, and a
// protocol picked there ends it; the Adjust knob moves in menus and lists).
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-223
func stopsAuto(key string) bool { return key != KeyPrint && key != KeyHelp }

// TRLC-LINKS: REQ-DSO-135, REQ-DSO-214
func leavesSearch(key string) bool {
	return key == KeyRunStop || key == KeySingle || key == KeyDefaultSetup || knobNames[key] && key != KnobAdjust
}

// leaveKnob is leave for a knob: the step it takes next is from the settings
// as they are back. A menu open keeps the knobs that move in it to itself.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-137, REQ-DSO-214, REQ-DSO-223
func (c *Controller) leaveKnob(name string) (busy bool) {
	c.mu.Lock()
	auto, search := c.autosetBusy, c.ui.busDetecting
	menu := c.ui.menuUp(c.now())
	c.mu.Unlock()
	if !auto && (!search || menu && (name == KnobTdiv || name == KnobHorizPos)) {
		return false
	}
	busy = c.leave(name)
	c.resync()
	return busy
}

// leave ends AUTO or the search for a bus that key (or a knob) ends, the settings
// going back to what they were, before the key does its own job. busy reports that AUTO
// still runs (the key does not end it, or it did not end in time).
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-137, REQ-DSO-214, REQ-DSO-223
func (c *Controller) leave(key string) (busy bool) {
	c.mu.Lock()
	auto, search := c.autosetBusy, c.ui.busDetecting
	if !auto && !search {
		c.mu.Unlock()
		return false
	}
	if auto && !stopsAuto(key) || !auto && !leavesSearch(key) {
		c.mu.Unlock()
		return auto
	}
	if c.autosetStop != nil {
		close(c.autosetStop)
		c.autosetStop = nil
	}
	c.mu.Unlock()
	c.dropSearch()
	for end := time.Now().Add(leaveWait); time.Now().Before(end); time.Sleep(leaveLook) {
		c.mu.Lock()
		auto, search = c.autosetBusy, c.ui.busDetecting
		c.mu.Unlock()
		if !auto && !search {
			break
		}
	}
	return auto
}

// detectIn is the detection on frame f's pair of lines, within the look's time
// and until the search is dropped. The calculation left behind ends itself
// between two decoders.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) detectIn(f *sample.Frame, pair [2]int) decode.Result {
	if res, ok := c.detectFor(f, pair, lookWhole); ok || c.searchDropped() {
		return res
	}
	part := framecalc.Head(f, framecalc.Valid(f)/lookShare)
	res, _ := c.detectFor(part, pair, lookPart)
	return res
}

// detectFor is detectIn on the whole of f, for at most d; ok is false without an
// answer.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) detectFor(f *sample.Frame, pair [2]int, d time.Duration) (res decode.Result, ok bool) {
	var left atomic.Bool
	answer := make(chan decode.Result, 1)
	go atSearchPriority(func() {
		answer <- framecalc.DetectPairStep(f, "hex", pair, func() {
			if left.Load() {
				runtime.Goexit()
			}
		})
	})
	defer left.Store(true)
	end := time.NewTimer(d)
	defer end.Stop()
	look := time.NewTicker(dropLook)
	defer look.Stop()
	for {
		select {
		case res = <-answer:
			return res, true
		case <-end.C:
			return res, false
		case <-look.C:
			if c.searchDropped() {
				return res, false
			}
		}
	}
}
