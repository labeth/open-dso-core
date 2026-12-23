// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"strconv"
	"time"

	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The review before a write (REQ-DSO-306, implementation.md "Compatibility
// decisions"): a master that replaces REF A and the mask, a reference stored
// over another, or a setup slot overwritten. It names the resource and the consequence over the sheet;
// F1 (or Menu) cancels and writes nothing, F5 does the write. F5 counts
// only once the key that opened the review has been released: a held key
// and its auto-repeat (key-downs with no key-up between) do nothing. A
// remote press has no release of its own and counts as press and release.

// confirmKind is what an open review would write.
type confirmKind int

// The reviews.
const (
	confirmNone   confirmKind = iota
	confirmMaster             // COMPARE again: stack a master into REF A and build the mask
	confirmSlot               // the FILE tab: save over an occupied (or unknown) setup slot
	confirmRef                // the COMPARE tab: store over an occupied reference
	numConfirms               // how many there are
)

// confirmState is the open review: what it writes, the key that opened it
// and whether that key has been released since (the action is armed).
type confirmState struct {
	kind  confirmKind
	slot  int // the setup slot, or the reference
	key   string
	armed bool
	// a setup slot's contents as read when the review opened
	known      bool // the store could say what the slot holds
	savedTdivS float64
	savedTrig  string
}

// confirmFor is how long the notice after a cancelled review stays.
const confirmFor = 1500 * time.Millisecond

// openConfirmLocked opens a review of kind for slot (c.mu held). The key
// being handled opened it: until it is released the action stays dim and
// that key's further presses count for nothing.
// TRLC-LINKS: REQ-DSO-306, REQ-DSO-211
func (c *Controller) openConfirmLocked(cs confirmState) {
	cs.key = c.ui.keyNow
	cs.armed = cs.key == "" // opened by no key (a remote's action): armed at once
	c.ui.confirm, c.ui.vlist = cs, false
	c.ui.mute = cs.key
	c.closePickLocked()
}

// keyDown marks the key a press is handled for (the review takes it as
// the one that opened it).
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-306
func (c *Controller) keyDown(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if key == c.ui.mute {
		return false // still held since it opened or answered a review: its auto-repeat
	}
	c.ui.keyNow = key
	return true
}

// keyUp is a key released: its presses count again, and a review it opened
// is armed.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-218, REQ-DSO-306
func (c *Controller) keyUp(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ui.mute == key {
		c.ui.mute = ""
	}
	if c.ui.confirm.kind != confirmNone && c.ui.confirm.key == key {
		c.ui.confirm.armed = true
	}
	if c.ui.keyNow == key {
		c.ui.keyNow = ""
	}
}

// confirmKey routes a key while a review is open: F1 and Menu cancel, F5
// writes once armed, F3 in the master's review clears a mask that is there
// (its test off, the mask gone), the other F-keys and the pushes of Adjust
// and S/DIV only say so. The Position push centres the trigger as always.
// Other keys keep their jobs (handled false), those that open a menu after
// cancelling the review.
// TRLC-LINKS: REQ-DSO-306, REQ-DSO-218, REQ-DSO-307
func (c *Controller) confirmKey(key string) (handled bool) {
	c.mu.Lock()
	cs := c.ui.confirm
	if cs.kind == confirmNone {
		c.mu.Unlock()
		return false
	}
	switch key {
	case KeyF1, KeyMenu:
		c.ui.confirm = confirmState{}
		c.ui.mute = key // its auto-repeat must not then switch workspace or open a sheet
		c.toastLocked(confirmCancelText(cs), confirmFor)
		c.mu.Unlock()
		return true
	case KeyF5:
		if !cs.armed {
			c.mu.Unlock()
			return true // the opening press is not over yet
		}
		c.ui.confirm = confirmState{}
		c.ui.mute = key
		c.mu.Unlock()
		c.confirmRun(cs)
		return true
	case KeyF3:
		if cs.kind != confirmMaster || !cs.armed {
			c.mu.Unlock()
			return true
		}
		c.mu.Unlock()
		if !c.eng.Snapshot().MaskSet { // no mask to clear: the key is dim
			return true
		}
		c.mu.Lock()
		c.ui.confirm = confirmState{}
		c.ui.mute = key
		c.mu.Unlock()
		_ = c.clearMaskAction() // it says what it did
		return true
	case KeyF2, KeyF4, KeyAdjustPush, KeyTdivPush:
		c.toastLocked("F1 cancels, F5 confirms", confirmFor)
		c.mu.Unlock()
		return true
	}
	if c.apiDepth == 0 && leavesReview(key) { // it opens another menu, or sweeps: not behind the review
		c.ui.confirm = confirmState{}
		c.toastLocked(confirmCancelText(cs), confirmFor)
	}
	c.mu.Unlock()
	return false
}

// leavesReview reports whether key opens a menu or the focus view, or
// starts AUTO: over a review it cancels it, as over any other menu.
// TRLC-LINKS: REQ-DSO-306, REQ-DSO-212
func leavesReview(key string) bool {
	switch key {
	case KeyHelp, KeyAuto, KeyCh1VdivPush, KeyCh2VdivPush, KeyCh3VdivPush, KeyCh4VdivPush:
		return true
	}
	return tabKeys[key]
}

// reviewHolds reports whether knob name is still while a review is open:
// Adjust, Position and S/DIV would work the menu the review hides.
// TRLC-LINKS: REQ-DSO-306, REQ-DSO-212
func (c *Controller) reviewHolds(name string) bool {
	if name != KnobAdjust && name != KnobHorizPos && name != KnobTdiv {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ui.confirm.kind == confirmNone {
		return false
	}
	c.toastLocked("F1 cancels, F5 confirms", confirmFor)
	return true
}

// confirmCancelText is the notice a cancelled review leaves.
// TRLC-LINKS: REQ-DSO-306
func confirmCancelText(cs confirmState) string {
	switch cs.kind {
	case confirmRef:
		return fmt.Sprintf("Cancelled - REF %c kept", 'A'+cs.slot)
	case confirmSlot:
		return fmt.Sprintf("Cancelled - setup %02d kept", cs.slot)
	case confirmNone, confirmMaster, numConfirms:
	}
	return "Cancelled - REF A and the mask kept"
}

// confirmRun does what a review was opened for.
// TRLC-LINKS: REQ-DSO-218, REQ-DSO-306
func (c *Controller) confirmRun(cs confirmState) {
	switch cs.kind {
	case confirmMaster:
		_ = c.stackStart() // it toasts why it cannot start
	case confirmSlot:
		if err := c.saveSlot(cs.slot); err != nil {
			c.toast(err.Error(), 2000*time.Millisecond)
		}
	case confirmRef:
		if err := c.replaceRef(cs.slot); err != nil {
			c.toast(err.Error(), 2000*time.Millisecond)
		}
	case confirmNone, numConfirms:
	}
}

// openMasterReview is COMPARE again with no master stacking: the review of
// what a master replaces. It starts nothing.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-218, REQ-DSO-306
func (c *Controller) openMasterReview() {
	c.mu.Lock()
	c.openConfirmLocked(confirmState{kind: confirmMaster})
	c.mu.Unlock()
}

// storeRefAct is a reference's Store: an empty one stores at once, an
// occupied one opens the review on the LCD; pressed again while a replaced
// one can be put back, it does that. A remote's and the touch-first layout's
// store at once (reviewsHere).
// TRLC-LINKS: REQ-DSO-306, REQ-DSO-138, REQ-DSO-136
func (c *Controller) storeRefAct(i int) error {
	i &= 1
	if !c.reviewsHere() || !c.snap().refHas[i] || c.undoOn(undoStore+"AB"[i:i+1]) {
		return c.replaceRef(i)
	}
	c.mu.Lock()
	c.openConfirmLocked(confirmState{kind: confirmRef, slot: i})
	c.mu.Unlock()
	return nil
}

// slotOccupied reads slot n again and reports whether saving there
// replaces something: occupied, or unknown when the store cannot say.
// TRLC-LINKS: REQ-DSO-306, REQ-DSO-307
func (c *Controller) slotOccupied(n int) bool {
	c.mu.Lock()
	m := c.setups
	c.mu.Unlock()
	if _, ok := m.(setupPeeker); !ok {
		return m != nil // unknown: treated as occupied
	}
	c.refreshSlot(n)
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.slotUsed[n]
}

// saveSlotAct is a FILE row's Save: an empty slot saves at once, an
// occupied or unknown one opens the review on the LCD. A remote's Save
// and the touch-first layout's save at once (reviewsHere).
// TRLC-LINKS: REQ-DSO-306, REQ-DSO-307
func (c *Controller) saveSlotAct(n int) error {
	c.mu.Lock()
	m := c.setups
	c.mu.Unlock()
	if !c.reviewsHere() || !c.slotOccupied(n) {
		return c.saveSlot(n)
	}
	cs := confirmState{kind: confirmSlot, slot: n}
	if p, ok := m.(setupPeeker); ok {
		if st, used := p.PeekSetup(n); used {
			cs.known, cs.savedTdivS = true, st.TdivS
			cs.savedTrig = fmt.Sprintf("CH%d %s", st.Trigger.Source+1, choose(st.Trigger.Rising, "rising", "falling"))
		}
	}
	c.mu.Lock()
	c.openConfirmLocked(cs)
	c.mu.Unlock()
	return nil
}

// reviewsHere reports whether a write is reviewed by the panel itself: not
// for a remote's action (the web page reviews it on its own) and not on the
// touch-first layout, which draws no review and keeps its direct actions.
// TRLC-LINKS: REQ-DSO-306
func (c *Controller) reviewsHere() bool {
	c.mu.Lock()
	remote := c.apiDepth > 0
	c.mu.Unlock()
	return !remote && c.touchLayout() == nil
}

// stackMasterAct is the sheet's Stack master: on the LCD the same review as
// COMPARE again; a remote's and the touch-first layout's start (reviewsHere).
// TRLC-LINKS: REQ-DSO-218, REQ-DSO-306
func (c *Controller) stackMasterAct() error {
	if !c.reviewsHere() {
		return c.stackStart()
	}
	c.openMasterReview()
	return nil
}

// confirmView is the open review for the LCD (nil none): the sheet's tab
// strip with the review's tab active, the resource and what the model
// knows of it, and the consequence.
// TRLC-LINKS: REQ-DSO-306, REQ-DSO-218, REQ-DSO-307
func (c *Controller) confirmView(s *sv) *wsview.Confirm {
	cs := s.ui.confirm
	if cs.kind == confirmNone {
		return nil
	}
	tabID := "cmp"
	if cs.kind == confirmSlot {
		tabID = "file"
	}
	active := tabIndex(tabID)
	v := &wsview.Confirm{WSName: wsview.Names[s.ui.ws]}
	order, own := tabOrder(s.ui.ws, s.nch)
	for i, ti := range order {
		v.Tabs = append(v.Tabs, wsview.Tab{Name: sheetTabs[ti].name, Own: i < own, Active: ti == active})
	}
	v.Keys[0] = wsview.Key{Label: labelCancel, Sel: true}
	switch cs.kind {
	case confirmMaster:
		src := s.chOf(s.st.TrigSource)
		v.WSName = wsview.Names[wsview.Compare]
		v.Rows = []wsview.ConfirmRow{
			{Label: "Stack master", Value: "Review", Col: wsview.Amber},
			{Label: "Source", Value: fmt.Sprintf("CH%d", src+1)},
			{Label: "Captures", Value: strconv.Itoa(s.stackN)},
			{Label: "REF A", Value: choose(s.refHas[0], "Occupied", "Empty"), Col: choose(s.refHas[0], wsview.Warn, wsview.Text)},
			{Label: "After stacking", Value: "Test mask"},
		}
		v.Title = "Stack master"
		v.Help = choose(s.refHas[0], "Starting replaces REF A", "Starting stores the master in REF A") +
			choose(s.st.MaskSet, ", replaces the mask", ", builds a new mask") + " and begins testing live captures."
		v.Keys[4] = wsview.Key{Label: "Start", Dim: !cs.armed}
		if s.st.MaskSet { // the quick way to be rid of the mask and its test
			v.Keys[2] = wsview.Key{Label: "Clear mask", Value: "test off", Dim: !cs.armed}
		}
	case confirmSlot:
		name := fmt.Sprintf("Setup %02d", cs.slot)
		v.WSName = "FILE"
		v.Rows = []wsview.ConfirmRow{{Label: name, Value: choose(cs.known, "Occupied", "Unknown"), Col: wsview.Warn}}
		if cs.known {
			v.Rows = append(v.Rows, wsview.ConfirmRow{Label: "Saved", Value: si(cs.savedTdivS, "s") + "/div"})
		}
		v.Rows = append(v.Rows, wsview.ConfirmRow{Label: "Current", Value: si(s.st.TdivSet(), "s") + "/div"})
		if cs.known {
			v.Rows = append(v.Rows, wsview.ConfirmRow{Label: "Trigger", Value: cs.savedTrig})
		}
		v.Title = name
		v.Help = fmt.Sprintf("Replace setup %02d with current settings? This discards the previous setup.", cs.slot)
		if !cs.known {
			v.Help = fmt.Sprintf("Setup %02d could not be read and may hold settings. Replace it with current settings? This discards anything it held.", cs.slot)
		}
		v.Keys[4] = wsview.Key{Label: "Replace", Dim: !cs.armed}
	case confirmRef:
		name := fmt.Sprintf("REF %c", 'A'+cs.slot)
		v.WSName = wsview.Names[wsview.Compare]
		v.Rows = []wsview.ConfirmRow{
			{Label: name, Value: "Occupied", Col: wsview.Warn},
			{Label: "Stored", Value: si(s.refTdiv[cs.slot], "s") + "/div"},
			{Label: "Current", Value: si(s.st.TdivSet(), "s") + "/div"},
		}
		v.Title = name
		v.Help = "Replace " + name + " with the screen now?"
		v.Keys[4] = wsview.Key{Label: "Replace", Dim: !cs.armed}
	case confirmNone, numConfirms:
	}
	return v
}
