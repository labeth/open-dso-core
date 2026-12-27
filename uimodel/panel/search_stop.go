// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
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

// A setting changed while AUTO or a search for a bus runs ends it, whichever
// way the change comes in - a key, a knob, a finger, a remote's row, the page's
// controls, SCPI: the settings go back to what they were, and then the change
// is made on them (makeWay). It is never dropped without a word. What only
// moves a selection, or shows another view, changes no setting. The time/div the
// levels of a stream are read at makes way the same way (giveBackTdiv).

// stopsAuto reports a key that ends AUTO, and leavesSearch one that ends a
// search for a bus without it (a menu works beside that one, and a setting
// changed there ends it).
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-223
func stopsAuto(key string) bool { return key != KeyPrint && key != KeyHelp }

// TRLC-LINKS: REQ-DSO-135, REQ-DSO-214
func leavesSearch(key string) bool {
	switch key {
	case KeyRunStop, KeySingle, KeyDefaultSetup, KeyForce, KeySet50, KeyTrigLvlPush, KeyTrigAuto, KeyTrigNormal, KeyHorizPosPush,
		KeyCh1, KeyCh2, KeyCh3, KeyCh4, KeyCh1PosPush, KeyCh2PosPush, KeyCh3PosPush, KeyCh4PosPush:
		return true // it changes what the search reads
	}
	return knobNames[key]
}

// knobMoves reports a knob that only moves through what is open, a menu's rows
// or tabs or an editor's bytes, and changes no setting.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-213
func (c *Controller) knobMoves(name string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	u := &c.ui
	switch name {
	case KnobTdiv:
		return u.open || u.wpick
	case KnobAdjust:
		return u.wpick || u.open && (u.sub != subNone || !u.edit)
	case KnobHorizPos:
		return u.wpick || u.open && (u.sub != subNone || u.edit && u.digits.on)
	}
	return false
}

// leaveKnob is leave for a knob: the step it takes next is from the settings
// as they are back. What a knob moves in a menu goes on beside a search, and
// Adjust's beside AUTO too; Adjust with nothing open has nothing to act on
// then, and does nothing. busy reports a knob that does not turn.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-137, REQ-DSO-214, REQ-DSO-223
func (c *Controller) leaveKnob(name string) (busy bool) {
	c.mu.Lock()
	auto, search, open := c.autosetBusy, c.ui.busDetecting, c.ui.open
	c.mu.Unlock()
	moves := c.knobMoves(name)
	if !moves {
		c.giveBackTdiv()
	}
	switch {
	case !auto && !search, moves && (!auto || name == KnobAdjust):
		return false
	case name == KnobAdjust && !open:
		return true
	}
	busy = c.endWork()
	c.resync()
	return busy
}

// leave ends AUTO or the search for a bus that key ends, before the key does
// its own job. busy reports that AUTO still runs (the key does not end it), or
// that it or the search did not end in time, which is said.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-137, REQ-DSO-214, REQ-DSO-223
func (c *Controller) leave(key string) (busy bool) {
	c.giveBackTdiv()
	c.mu.Lock()
	auto, search := c.autosetBusy, c.ui.busDetecting
	c.mu.Unlock()
	if !auto && !search {
		return false
	}
	if auto && !stopsAuto(key) || !auto && !leavesSearch(key) {
		return auto
	}
	if busy = c.endWork(); busy {
		c.toast(errStillBusy.Error(), noticeFor)
	}
	return busy
}

// endWork ends AUTO and the search for a bus, and waits until the settings are
// back as they were; busy reports one that did not end in time.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-137, REQ-DSO-214, REQ-DSO-223
func (c *Controller) endWork() (busy bool) {
	c.giveBackTdiv()
	c.mu.Lock()
	if !c.autosetBusy && !c.ui.busDetecting {
		c.mu.Unlock()
		return false
	}
	if c.autosetStop != nil {
		close(c.autosetStop)
		c.autosetStop = nil
	}
	c.mu.Unlock()
	c.dropSearch()
	for end := time.Now().Add(leaveWait); time.Now().Before(end); time.Sleep(leaveLook) {
		c.mu.Lock()
		busy = c.autosetBusy || c.ui.busDetecting
		c.mu.Unlock()
		if !busy {
			return false
		}
	}
	return true
}

// errStillBusy is the answer to a change that AUTO or a search did not make
// way for in time.
var errStillBusy = errors.New("Auto did not end in time: nothing was changed") //nolint:staticcheck // ST1005: a notice of the screen, shown as it is

// makeWay ends AUTO or the search for a bus before a setting is changed. Call
// it on the panel goroutine, before the settings the change starts from are
// read.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-137, REQ-DSO-212, REQ-DSO-214, REQ-DSO-223
func (c *Controller) makeWay() error {
	c.giveBackTdiv()
	c.mu.Lock()
	work := c.autosetBusy || c.ui.busDetecting
	c.mu.Unlock()
	if !work {
		return nil
	}
	if c.endWork() {
		return errStillBusy
	}
	c.resync()
	return nil
}

// makeWayFor is makeWay for a key or an action of row r: AUTO's own key ends
// AUTO itself, Print and Help change nothing, and Auto-detect's again leaves the
// search it began.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-214, REQ-DSO-223
func (c *Controller) makeWayFor(r *row) error {
	switch r.id {
	case "sys.autoset", "sys.print", "sys.help":
		return nil
	case "bus.auto_detect":
		if !c.AutosetBusy() {
			return nil
		}
	}
	return c.makeWay()
}

// chooseMatch is setMatchTokens for a match the user gives.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-214
func (c *Controller) chooseMatch(toks []string) error {
	if err := c.makeWay(); err != nil {
		return err
	}
	return c.setMatchTokens(toks)
}

// errPanelBusy is the answer to a call from outside that the panel did not come
// to in time.
var errPanelBusy = errors.New("the panel is busy")

// SettingComes is makeWay for a setting that reaches the instrument past the
// panel (the page's controls, SCPI): once it returns nil the setting may be
// made. It takes its turn after the keys pressed before it, so an AUTO just
// asked for is ended too.
// TRLC-LINKS: REQ-DSO-024, REQ-DSO-162, REQ-DSO-212, REQ-DSO-223
func (c *Controller) SettingComes() error {
	err := errFault // unless makeWay returns
	if !c.onPanel(func() { err = c.makeWay() }) {
		return errPanelBusy
	}
	return err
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

// detectPair is the detection a look runs.
var detectPair = framecalc.DetectPairStep

// detectFor is detectIn on the whole of f, for at most d; ok is false without an
// answer. The calculation may outlast it, so it holds the record itself: once
// f is let go of, the acquisition writes its next record there.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) detectFor(f *sample.Frame, pair [2]int, d time.Duration) (res decode.Result, ok bool) {
	var left atomic.Bool
	answer := make(chan decode.Result, 1)
	own := f
	if f.Lasting || f.Store.Held() {
		own = new(sample.Frame)
		own.KeepFor(f, sample.HeldBySearch)
	}
	c.keeper().Go("a bus search", func() {
		defer own.Release()
		defer c.failed(func() { answer <- decode.Result{} })
		atSearchPriority(func() {
			answer <- detectPair(own, "hex", pair, func() {
				if left.Load() {
					runtime.Goexit()
				}
			})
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
