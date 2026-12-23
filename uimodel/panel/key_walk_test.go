// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The key walk: the real controller put in every state a user can reach,
// every key of the CML+ and the DL+ pressed there on a scope of its own, and
// what the press did held against what the screen promised.

// frontKeys are the keys and pushes both scopes have but AUTO, whose sweeps
// wait for captures in real time and have tests of their own.
var frontKeys = []string{
	KeyRunStop, KeySingle, KeyF1, KeyF2, KeyF3, KeyF4, KeyF5, KeyTrigMenu, KeyAcquire, KeyDisplay, KeyHorizMenu, KeyMenu, KeyMeasure,
	KeyCursors, KeyMath, KeyDefaultSetup, KeyRef, KeySaveRecall, KeyPrint, KeyHelp, KeyCh1, KeyCh2, KeyUtility, KeySet50, KeyForce,
	KeyCh1VdivPush, KeyCh2VdivPush, KeyTrigLvlPush, KeyCh1PosPush, KeyCh2PosPush, KeyHorizPosPush, KeyTdivPush, KeyAdjustPush,
}

// walkState is one state of the walk and how to come to it.
type walkState struct {
	name string
	set  func(t *testing.T, r *viewRig)
}

// walkUART decodes a UART on the rig and shows it.
// TRLC-LINKS: REQ-DSO-211
func walkUART(r *viewRig) {
	_ = r.c.setDecProto(1 + 1) // UART
	r.c.mu.Lock()
	r.c.decBaud = 460800
	r.c.mu.Unlock()
	r.show(uartFrame([]string{"Hi!\r\n", "OK\r\n"}, 460800, 100e-6, 100e-9, 8000))
}

// screenStates are the workspaces' views, plain, with cursors, in the focus
// view, with the view list open, stopped and with a Single armed.
// TRLC-LINKS: REQ-DSO-211
func screenStates() []walkState {
	var out []walkState
	view := func(ws wsview.WS, i int) func(t *testing.T, r *viewRig) {
		return func(t *testing.T, r *viewRig) {
			t.Helper()
			if ws == wsview.Bus {
				walkUART(r)
			} else {
				r.show(toneFrame(""))
			}
			if ws != wsview.Scope {
				tapKey(r.c, softkeys[ws])
			}
			if i > 0 {
				r.c.showView(i)
			}
			if ws == wsview.Bus {
				walkUART(r)
			} else {
				r.show(toneFrame(""))
			}
		}
	}
	for w := range int(wsview.Count) {
		ws := wsview.WS(w)
		for i, l := range wsViewLabels[ws] {
			at := view(ws, i)
			name := wsview.Names[ws] + " " + l
			out = append(out, walkState{name, at})
			if ws == wsview.Scope || ws == wsview.Measure {
				out = append(out, walkState{name + ", cursors", func(t *testing.T, r *viewRig) {
					t.Helper()
					at(t, r)
					r.c.SheetSet("curs.mode", nil, "Time")
				}})
			}
			if i > 0 {
				continue
			}
			out = append(out, walkState{name + ", focus", func(t *testing.T, r *viewRig) { t.Helper(); at(t, r); tapKey(r.c, KeyDisplay) }},
				walkState{name + ", stopped", func(t *testing.T, r *viewRig) { t.Helper(); at(t, r); tapKey(r.c, KeyRunStop) }},
				walkState{name + ", Single armed", func(t *testing.T, r *viewRig) { t.Helper(); at(t, r); tapKey(r.c, KeySingle) }})
			if wsHasViewList(ws) {
				out = append(out, walkState{name + ", view list", func(t *testing.T, r *viewRig) { t.Helper(); at(t, r); tapKey(r.c, softkeys[ws]) }})
			}
		}
	}
	for _, m := range modalStates() {
		out = append(out, walkState{m.name, func(t *testing.T, r *viewRig) { t.Helper(); m.open(t, r) }})
	}
	return out
}

// walkRig is a scope of the walk, running, a pass of its clock after the
// state was set so no notice of the way there is left.
// TRLC-LINKS: REQ-DSO-211
func walkRig(t *testing.T, mk func(*testing.T) *viewRig, st walkState) *viewRig {
	t.Helper()
	r := mk(t)
	r.spect = nil // the walk draws no picture
	r.eng.set(func(st *instrument.Stats) { st.Running = true })
	r.c.SetSetupMemory(&memSlots{saved: map[int]bool{1: true}})
	if r.c.stream != nil {
		r.c.stream = &viewStream{}
	}
	st.set(t, r)
	r.c.mu.Lock()
	r.c.ui.notice, r.c.ui.noticeUnt, r.c.ui.noteUntil, r.c.ui.flashUntil = "", time.Time{}, time.Time{}, time.Time{}
	r.c.mu.Unlock()
	return r
}

// end stops what the scope still does in the background (a mask build, a
// super-res stack): a walk that leaves thousands of scopes at work pays for
// all of them, and a bubble ends only with its goroutines.
// TRLC-LINKS: REQ-DSO-211
func (r *viewRig) end() { <-r.c.End() }

// screenPrint is all the scope shows and is set to, without its notice.
// TRLC-LINKS: REQ-DSO-211
func screenPrint(t *testing.T, r *viewRig) string {
	t.Helper()
	v := r.c.View()
	v.Notice = ""
	d, _ := r.c.Snapshot()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("the view: %v", err)
	}
	st := r.eng.Snapshot()
	st.Seq = 0
	stream := ""
	if s := r.c.stream; s != nil {
		stream = strconv.FormatBool(s.Active())
	}
	return stream + string(b) + fmt.Sprintf("%+v%+v%v%v%v%v%+v", d, st, r.fe.idx, r.c.fe.OffsetReqV(0), r.c.fe.OffsetReqV(1), r.eng.calls, r.c.MatchEditor())
}

// away is a menu, picker, list or review over the workspace.
// TRLC-LINKS: REQ-DSO-211
func away(u *uiState) bool {
	return u.open || u.wpick || u.vlist || u.focus || u.confirm.kind != confirmNone
}

// In every state of every workspace every key does something the screen
// shows or says why not; a menu key pressed again closes what it opened;
// and Menu, at most three times, is back at the workspace.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212, REQ-DSO-135
func TestEveryKeyInEveryState(t *testing.T) {
	synctest.Test(t, testEveryKeyInEveryState)
}

// testEveryKeyInEveryState is TestEveryKeyInEveryState in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212, REQ-DSO-135
func testEveryKeyInEveryState(t *testing.T) {
	for _, mk := range []struct {
		name string
		rig  func(*testing.T) *viewRig
	}{{"CML+", newViewRig}, {"no streams", dlRig}} {
		for _, st := range screenStates() {
			for _, key := range frontKeys {
				at := mk.name + " " + st.name + ", " + key
				r := walkRig(t, mk.rig, st)
				c := r.c
				var item wsview.Key
				if k := slices.Index(softkeys, key); k >= 0 {
					switch v := c.View(); {
					case v.Confirm != nil:
						item = v.Confirm.Keys[k]
					case v.Keys != nil:
						item = v.Keys.Items[k]
					}
					if v := c.View(); (v.Confirm != nil || v.Keys != nil) && item.Label == "" {
						r.end()
						continue // no label beside the key: it promises nothing
					}
				}
				before, was := screenPrint(t, r), c.snap().ui
				boardKey(c, key)
				u := c.snap().ui
				if screenPrint(t, r) == before && c.View().Notice == "" && !item.Sel {
					t.Errorf("%s [%s]: nothing happens and nothing is said", at, item.Label)
				}
				if tabKeys[key] && !away(&was) && u.open {
					boardKey(c, key)
					if c.snap().ui.open {
						t.Errorf("%s: again leaves its menu open", at)
					}
				}
				for range 3 {
					if u := c.snap().ui; away(&u) {
						boardKey(c, choose(u.focus, KeyDisplay, KeyMenu))
					}
				}
				if u := c.snap().ui; away(&u) {
					t.Errorf("%s: Menu three times does not lead back", at)
				}
				r.end()
			}
		}
	}
}

// A knob of a channel that is switched off sets it and says so, and Force
// says what it did or why it cannot.
// TRLC-LINKS: REQ-DSO-213, REQ-DSO-135
func TestHiddenChannelKnobAndForceSaySo(t *testing.T) {
	r := newViewRig(t)
	r.c.mu.Lock()
	r.c.chDisp[1] = false
	r.c.mu.Unlock()
	for _, id := range []string{KnobCh2Pos, KnobCh2Vdiv} {
		r.clk.advance(time.Minute)
		boardKnob(r.c, id, 1)
		if n := r.c.View().Notice; !strings.HasPrefix(n, "CH2 is off") {
			t.Errorf("%s: notice %q", id, n)
		}
	}
	for running, want := range map[bool]string{true: "Forced", false: "Force: stopped"} {
		r.eng.set(func(st *instrument.Stats) { st.Running = running })
		boardKey(r.c, KeyForce)
		if n := r.c.View().Notice; !strings.HasPrefix(n, want) && !strings.HasPrefix(n, "Force: this scope") {
			t.Errorf("Force, running %v: notice %q", running, n)
		}
	}
}

// In every state every knob does something the screen shows, in one
// direction at least, or says why not.
// TRLC-LINKS: REQ-DSO-213
func TestEveryKnobInEveryState(t *testing.T) {
	synctest.Test(t, testEveryKnobInEveryState)
}

// testEveryKnobInEveryState is TestEveryKnobInEveryState in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-213
func testEveryKnobInEveryState(t *testing.T) {
	for _, st := range screenStates() {
		for _, id := range []string{KnobHorizPos, KnobCh1Pos, KnobCh2Pos, KnobTdiv, KnobCh1Vdiv, KnobCh2Vdiv, KnobAdjust, KnobTrigLevel} {
			acts := false
			for _, n := range []int{2, -2} {
				r := walkRig(t, newViewRig, st)
				before := screenPrint(t, r)
				boardKnob(r.c, id, n)
				acts = acts || screenPrint(t, r) != before || r.c.View().Notice != ""
				r.end()
			}
			if !acts {
				t.Errorf("%s, %s: nothing happens and nothing is said", st.name, id)
			}
		}
	}
}

// What the tool line, the F-key column and the rail promise is what happens:
// a knob or push named with a job acts, one with none is named so.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-213
func TestHintsNameKeysThatAct(t *testing.T) {
	synctest.Test(t, testHintsNameKeysThatAct)
}

// testHintsNameKeysThatAct is TestHintsNameKeysThatAct in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-213
func testHintsNameKeysThatAct(t *testing.T) {
	for _, st := range screenStates() {
		r := walkRig(t, newViewRig, st)
		tool := r.c.PanelStatus().Tool
		r.end()
		knob := ""
		for _, seg := range tool {
			push := seg.Knob == ctlPush
			if !push {
				knob = seg.Knob
			}
			if strings.HasPrefix(seg.Job, "no job") {
				continue
			}
			var id, pushID string
			switch knob {
			case ctlAdjust:
				id, pushID = KnobAdjust, KeyAdjustPush
			case ctlPosition:
				id, pushID = KnobHorizPos, KeyHorizPosPush
			case "S/DIV":
				id, pushID = KnobTdiv, KeyTdivPush
			case ctlPosition + " push":
				pushID, push = KeyHorizPosPush, true
			case "Zoom":
				pushID, push = KeyTdivPush, true
			case "Run/Stop":
				pushID, push = KeyRunStop, true
			case "Menu":
				pushID, push = KeyMenu, true
			default:
				t.Errorf("%s: the tool line names %q", st.name, knob)
				continue
			}
			acts := false
			for _, dir := range []int{1, -1} {
				x := walkRig(t, newViewRig, st)
				if push && pushID == KeyHorizPosPush {
					x.c.eng.SetTrigPosFrac(0.2)
				}
				before := screenPrint(t, x)
				if push {
					boardKey(x.c, pushID)
				} else {
					boardKnob(x.c, id, 3*dir)
				}
				acts = acts || screenPrint(t, x) != before || x.c.View().Notice != ""
				x.end()
			}
			if !acts {
				t.Errorf("%s: %s %s is said to be %q and does nothing", st.name, knob, choose(push, "push", "turn"), seg.Job)
			}
		}
	}
}

// Every labelled F-key of every row of every tab does what its label says:
// an option is then the row's value, a step or an action changes something
// or says why not; the keys of the row under edit too; and Adjust's push
// and Position act or say why not.
// TRLC-LINKS: REQ-DSO-212
func TestSheetKeysDoWhatTheirLabelsSay(t *testing.T) {
	synctest.Test(t, testSheetKeysDoWhatTheirLabelsSay)
}

// testSheetKeysDoWhatTheirLabelsSay is TestSheetKeysDoWhatTheirLabelsSay in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-212
func testSheetKeysDoWhatTheirLabelsSay(t *testing.T) {
	for ti := range sheetTabs {
		if !tabShown(ti, 2) {
			continue
		}
		for ri := range tabRows(ti, rowShape{nch: 2}) {
			for _, edit := range []bool{false, true} {
				at := walkState{sheetTabs[ti].name, func(t *testing.T, r *viewRig) {
					t.Helper()
					r.show(toneFrame(""))
					tapKey(r.c, KeyMenu)
					r.c.mu.Lock()
					r.c.ui.tab = ti
					r.c.ui.rowAt[ti] = ri
					r.c.mu.Unlock()
					if edit {
						tapKey(r.c, KeyAdjustPush)
					}
				}}
				r := walkRig(t, newViewRig, at)
				r.end() // looked at, not pressed
				if edit && !r.c.snap().ui.edit {
					continue
				}
				row := curRow(&r.c.ui)
				if row.id == "sys.autoset" {
					continue // as the AUTO key
				}
				for k, item := range r.c.View().Keys.Items {
					if item.Label == "" {
						continue
					}
					x := walkRig(t, newViewRig, at)
					name := fmt.Sprintf("%s, edit %v, F%d %q", row.id, edit, k+1, item.Label)
					before := screenPrint(t, x)
					boardKey(x.c, softkeys[k])
					note := x.c.View().Notice
					if screenPrint(t, x) == before && note == "" && !item.Sel {
						t.Errorf("%s: nothing happens and nothing is said", name)
					}
					if row.kind == wsview.Enum && !edit && note == "" && row.relevant(x.c.snap()) {
						if got := row.valueText(x.c.snap()); got != item.Label {
							t.Errorf("%s: the row then reads %q", name, got)
						}
					}
					x.end()
				}
				for _, key := range []string{KeyAdjustPush, KeyHorizPosPush} {
					x := walkRig(t, newViewRig, at)
					before := screenPrint(t, x)
					boardKey(x.c, key)
					if screenPrint(t, x) == before && x.c.View().Notice == "" {
						t.Errorf("%s, edit %v: %s does nothing and says nothing", row.id, edit, key)
					}
					x.end()
				}
			}
		}
	}
}

// touchWalkRig is newViewRig on a touch screen without F-keys.
// TRLC-LINKS: REQ-DSO-299
func touchWalkRig(t *testing.T) *viewRig {
	t.Helper()
	r := newViewRig(t)
	r.c.SetTouchLayout(&render.Metrics1024x600)
	return r
}

// fkeyWord finds an F-key named in a text.
var fkeyWord = regexp.MustCompile(`[^"]*\bF[1-5]\b[^"]*`)

// The touch layout has the same keys but no F-keys: every key it has answers
// in every state, leads to no state without a way back by Menu, and neither
// its screen nor a notice names an F-key.
// TRLC-LINKS: REQ-DSO-299, REQ-DSO-135
func TestEveryKeyOnTheTouchLayout(t *testing.T) {
	synctest.Test(t, testEveryKeyOnTheTouchLayout)
}

// testEveryKeyOnTheTouchLayout is TestEveryKeyOnTheTouchLayout in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-299, REQ-DSO-135
func testEveryKeyOnTheTouchLayout(t *testing.T) {
	told := map[string]bool{}
	noFKey := func(at string, v wsview.View) {
		if v.Sheet != nil { // the touch sheet draws no side box, key line and guide
			sh := *v.Sheet
			sh.Side, sh.Hint, sh.Guide = wsview.Side{}, wsview.Span{}, nil
			v.Sheet = &sh
		}
		b, _ := json.Marshal(v)
		for _, w := range fkeyWord.FindAllString(string(b), -1) {
			if !told[w] {
				told[w] = true
				t.Errorf("%s: the screen says %q", at, w)
			}
		}
	}
	for _, st := range screenStates() {
		if st.name == "sheet picker" {
			continue // its way there is an F-key
		}
		for _, key := range frontKeys {
			if slices.Contains(softkeys, key) {
				continue
			}
			at := "touch " + st.name + ", " + key
			r := walkRig(t, touchWalkRig, st)
			c := r.c
			before := screenPrint(t, r)
			noFKey(at, c.View())
			boardKey(c, key)
			noFKey(at, c.View())
			if screenPrint(t, r) == before && c.View().Notice == "" {
				t.Errorf("%s: nothing happens and nothing is said", at)
			}
			for range 3 {
				if u := c.snap().ui; away(&u) {
					boardKey(c, KeyMenu)
				}
			}
			if u := c.snap().ui; away(&u) {
				t.Errorf("%s: Menu three times does not lead back", at)
			}
			r.end()
		}
	}
	for ti := range sheetTabs {
		if !tabShown(ti, 2) {
			continue
		}
		for ri := range tabRows(ti, rowShape{nch: 2}) {
			r := walkRig(t, touchWalkRig, walkState{sheetTabs[ti].name, func(_ *testing.T, r *viewRig) {
				r.c.mu.Lock()
				r.c.openSheetLocked(ti, "")
				r.c.ui.rowAt[ti] = ri
				r.c.mu.Unlock()
			}})
			row := curRow(&r.c.ui)
			noFKey(row.id, r.c.View())
			boardKey(r.c, KeyAdjustPush)
			noFKey(row.id+" pushed", r.c.View())
			boardKey(r.c, KeyAdjustPush)
			noFKey(row.id+" pushed twice", r.c.View())
			r.end()
		}
	}
}

// The knob pushes, Default Setup's undo and the Run key do on the touch
// layout what they do beside F-keys.
// TRLC-LINKS: REQ-DSO-299, REQ-DSO-213, REQ-DSO-136
func TestTouchKeysAndPushesActAlike(t *testing.T) {
	r := touchWalkRig(t)
	c := r.c
	r.show(toneFrame(""))
	c.eng.SetTrigPosFrac(0.2)
	boardKey(c, KeyHorizPosPush)
	if p := c.trigPos(); p != 0.5 {
		t.Errorf("Position push: trigger at %v", p)
	}
	boardKey(c, KeyTrigLvlPush)
	if n := c.View().Notice; !strings.HasPrefix(n, "Trigger level 50 %") {
		t.Errorf("Level push: notice %q", n)
	}
	_ = c.setTdivIdx(3)
	was := r.eng.Snapshot().TdivS
	boardKey(c, KeyDefaultSetup)
	if r.eng.Snapshot().TdivS == was {
		t.Fatal("Default Setup left the timebase")
	}
	boardKey(c, KeyDefaultSetup)
	if got := r.eng.Snapshot().TdivS; got != was {
		t.Errorf("Default Setup again: timebase %v, was %v", got, was)
	}
}
