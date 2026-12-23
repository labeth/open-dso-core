// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math/rand"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// A random walk of real key presses (each with its release at once) and
// knob turns of a board's sizes, on a scope with every feature and on one
// without the streams. After every step no key stays muted; under a review
// the hidden sheet stays put but for keys that leave it; and from wherever
// the walk is Menu, pressed at most three times, is back at the workspace.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-212, REQ-DSO-306
func TestBoardWalkKeepsItsWayOut(t *testing.T) {
	synctest.Test(t, testBoardWalkKeepsItsWayOut)
}

// testBoardWalkKeepsItsWayOut is TestBoardWalkKeepsItsWayOut in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-212, REQ-DSO-306
func testBoardWalkKeepsItsWayOut(t *testing.T) {
	keys := make([]string, 0, len(tabKeys)+24)
	for k := range tabKeys {
		keys = append(keys, k)
	}
	keys = append(keys, KeyF1, KeyF2, KeyF3, KeyF4, KeyF5, KeyF5, KeyMenu, KeyHelp, KeyAdjustPush, KeyHorizPosPush, KeyTdivPush,
		KeyRunStop, KeySingle, KeySet50, KeyForce, KeyPrint, KeyCh1, KeyCh2, KeyCh1VdivPush, KeyCh1PosPush, KeyTrigLvlPush, KeyDefaultSetup)
	slices.Sort(keys)
	knobs := make([]string, 0, len(knobNames))
	for k := range knobNames {
		knobs = append(knobs, k)
	}
	slices.Sort(knobs)
	for i, rig := range []func(*testing.T) *viewRig{newViewRig, dlRig} {
		r := rig(t)
		c := r.c
		c.SetSetupMemory(&memSlots{saved: map[int]bool{1: true, 2: true}})
		rng := rand.New(rand.NewSource(int64(7 + i)))
		reviews := 0
		for step := range 2500 {
			before := c.snap().ui
			var did string
			if rng.Intn(3) > 0 {
				did = keys[rng.Intn(len(keys))]
				if before.confirm.kind == confirmNone && rng.Intn(12) == 0 { // often enough at a review
					did = choose(rng.Intn(2) == 0, KeySaveRecall, KeyF5)
				}
				boardKey(c, did)
			} else {
				did = knobs[rng.Intn(len(knobs))]
				boardKnob(c, did, []int{1, -1, 5, -9, 50, 100, -100}[rng.Intn(7)])
			}
			r.clk.advance(300 * time.Millisecond)
			if step%7 == 0 {
				r.show(toneFrame(""))
			}
			if step%31 == 0 {
				r.show(uartFrame([]string{"Hi!\r\n"}, 460800, 100e-6, 100e-9, 8000))
			}
			u := c.snap().ui
			if u.mute != "" || u.keyNow != "" {
				t.Fatalf("rig %d step %d %s: key %q muted, %q held", i, step, did, u.mute, u.keyNow)
			}
			if before.confirm.kind != confirmNone {
				reviews++
				if u.confirm.kind != confirmNone && (u.open != before.open || u.tab != before.tab || u.rowAt != before.rowAt || u.focus != before.focus || u.ws != before.ws) {
					t.Fatalf("rig %d step %d: %s worked behind the review", i, step, did)
				}
			}
			if bad := checkUIInvariants(c); len(bad) > 0 {
				t.Fatalf("rig %d step %d %s: %v", i, step, did, bad)
			}
			if step%50 == 49 {
				for range 3 {
					if u := c.snap().ui; u.open || u.wpick || u.confirm.kind != confirmNone {
						boardKey(c, KeyMenu)
					}
				}
				if u := c.snap().ui; u.open || u.wpick || u.confirm.kind != confirmNone {
					t.Fatalf("rig %d step %d: no way out: open %v picker %v review %v", i, step, u.open, u.wpick, u.confirm.kind)
				}
			}
		}
		if reviews < 20 {
			t.Fatalf("rig %d: only %d steps under a review", i, reviews)
		}
	}
}
