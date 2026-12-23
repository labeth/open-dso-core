// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"testing"

	"github.com/labeth/open-dso-core/hal"
)

// boardKey is a key of a board whose matrix gives presses as edges: the
// press and its release in one read, however long the key is held.
func boardKey(c *Controller, keys ...string) {
	for _, k := range keys {
		c.Input(keyEv(k, true))
		c.Input(keyEv(k, false))
	}
}

// boardKnob is one knob event of the board's panel.
func boardKnob(c *Controller, name string, steps int) {
	c.Input(hal.InputEvent{Source: hal.FromPanel, Kind: hal.KnobEvent, Knob: name, Steps: steps})
}

// slotReview is the FILE tab open with the review over saving on slot 1.
func slotReview(t *testing.T) *viewRig {
	t.Helper()
	r := newViewRig(t)
	c := r.c
	c.SetSetupMemory(&memSlots{saved: map[int]bool{}})
	r.show(toneFrame(""))
	if err := c.saveSlot(1); err != nil {
		t.Fatal(err)
	}
	goRow(t, c, "file.setup1")
	pickKey(t, c, "Replace")
	if c.View().Confirm == nil {
		t.Fatal("no review over an occupied slot")
	}
	return r
}

// The press that opens a review never answers it, even where the board
// reports the release at once; the second press does.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-218, REQ-DSO-306
func TestBoardPressOpensAndSecondStarts(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	boardKey(c, KeyF5)
	for range 8 {
		r.show(toneFrame(""))
	}
	boardKey(c, KeyF5)
	if cf := c.View().Confirm; cf == nil || c.stack != nil || cf.Keys[4].Dim {
		t.Fatalf("one press: review %+v stack %v", cf, c.stack != nil)
	}
	boardKey(c, KeyF5)
	if c.stack == nil || c.View().Confirm != nil {
		t.Fatalf("second press: stack %v review %v", c.stack != nil, c.View().Confirm != nil)
	}
}

// Under a review the knobs that work the hidden sheet turn nothing: not
// its row, its value, its tab, nor their pushes, which say what the
// review's keys are; the Position push centres the trigger as everywhere.
// TRLC-LINKS: REQ-DSO-306, REQ-DSO-212
func TestReviewHoldsTheHiddenSheet(t *testing.T) {
	r := slotReview(t)
	c := r.c
	c.mu.Lock() // a value row under the review
	ti := tabIndex("acq")
	c.ui.tab, c.ui.rowAt[ti] = ti, rowIndex("acq.mode", c.shape())
	c.mu.Unlock()
	r.eng.SetTrigPosFrac(0.3)
	row0, tab0, mode0, zoom0, pos0 := c.ui.rowAt[ti], c.ui.tab, rowText(c, "acq.mode"), c.zoom, r.eng.Snapshot().TrigPosFrac
	boardKnob(c, KnobAdjust, 1)
	boardKnob(c, KnobHorizPos, 1)
	boardKnob(c, KnobTdiv, 1)
	boardKey(c, KeyTdivPush, KeyAdjustPush)
	if n := c.View().Notice; n != "F1 cancels, F5 confirms" {
		t.Fatalf("a push under the review said %q", n)
	}
	if c.ui.rowAt[ti] != row0 || c.ui.tab != tab0 || rowText(c, "acq.mode") != mode0 || c.zoom != zoom0 || r.eng.Snapshot().TrigPosFrac != pos0 {
		t.Fatalf("under the review: row %d->%d tab %d->%d mode %q->%q zoom %d->%d", row0, c.ui.rowAt[ti], tab0, c.ui.tab, mode0, rowText(c, "acq.mode"), zoom0, c.zoom)
	}
	boardKey(c, KeyHorizPosPush)
	if c.View().Confirm == nil || r.eng.Snapshot().TrigPosFrac != 0.5 {
		t.Fatalf("the review closed, or the trigger stayed at %g", r.eng.Snapshot().TrigPosFrac)
	}
}
