// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// pushBefore is the scope before a push.
type pushBefore struct {
	*sv
	picker string
}

// pushDid reports whether the push that was said to do job did it on x; known
// is false for a job this test has no proof of.
// TRLC-LINKS: REQ-DSO-213
func pushDid(x *viewRig, job string, before pushBefore) (did, known bool) {
	now := x.c.snap()
	switch job {
	case jobCentre, "centre trigger":
		return now.st.TrigPosFrac == 0.5, true
	case "cursor A", "cursor B", "peak", "fine marker", "threshold", "sample point", "transcript":
		tool := x.c.PanelStatus().Tool
		return len(tool) > 0 && tool[0].Job == job, true
	case "time cursors":
		return now.curOn && !before.curOn, true
	case "pick bytes":
		return now.ui.wpick, true
	case "row action":
		return x.c.View().Notice != "" || now.maskBusy != before.maskBusy, true
	case "detect the bus", "try again":
		return x.c.View().Notice != "", true
	case "delta", "delta off":
		return (now.ui.bodeRef >= 0) == (job == "delta") || strings.Contains(x.c.View().Notice, "No Bode points yet"), true
	case "type":
		return fmt.Sprintf("%+v", x.c.PanelStatus().Picker) != before.picker, true
	case "trigger on them":
		return now.st.SerialMode != 0 && !now.ui.wpick && now.ui.sub != subPick, true
	case jobZoom, "on packet", "finer samples":
		return now.zoom > 1 && before.zoom <= 1 || x.c.View().Notice != "", true
	case "zoom off":
		return now.zoom == 1, true
	case "let go":
		return !now.ui.adjHeld, true
	case "edit":
		return now.ui.edit, true
	}
	if strings.HasPrefix(job, "stops ") {
		tool := x.c.PanelStatus().Tool
		return tool[0].Job == job, true
	}
	if strings.HasPrefix(job, "take ") {
		return now.ui.adjHeld, true
	}
	return false, false
}

// pushKeys are the pushes by the knob a hint names.
var pushKeys = map[string]string{
	ctlAdjust: KeyAdjustPush, ctlPosition: KeyHorizPosPush, "S/DIV": KeyTdivPush, labelZoom: KeyTdivPush,
}

// Every push a hint names, on a pane's tool line and on the settings sheets,
// does the job it is said to do.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212, REQ-DSO-213
func TestPushHintsSayWhatThePushDoes(t *testing.T) {
	synctest.Test(t, testPushHintsSayWhatThePushDoes)
}

// testPushHintsSayWhatThePushDoes is TestPushHintsSayWhatThePushDoes in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212, REQ-DSO-213
func testPushHintsSayWhatThePushDoes(t *testing.T) {
	type hint struct{ knob, job string }
	check := func(st walkState, h hint) {
		x := walkRig(t, newViewRig, st)
		defer x.end()
		x.c.eng.SetTrigPosFrac(0.2)
		before := pushBefore{x.c.snap(), fmt.Sprintf("%+v", x.c.PanelStatus().Picker)}
		boardKey(x.c, pushKeys[h.knob])
		if did, known := pushDid(x, h.job, before); !known {
			t.Errorf("%s: the %s push's job %q has no proof here", st.name, h.knob, h.job)
		} else if !did {
			t.Errorf("%s: the %s push is said to %q and does not (notice %q)", st.name, h.knob, h.job, x.c.View().Notice)
		}
	}
	states := screenStates()
	order, _ := tabOrder(wsview.Scope, 2)
	for _, i := range order {
		states = append(states, walkState{"sheet " + sheetTabs[i].name, func(t *testing.T, r *viewRig) {
			t.Helper()
			r.show(toneFrame(""))
			for j := range sheetTabs[i].rows {
				if row := &sheetTabs[i].rows[j]; (*row).kind == wsview.Enum || (*row).kind == wsview.Number {
					if (*row).relevant(r.c.snap()) {
						goRow(t, r.c, (*row).id)
						return
					}
				}
			}
		}})
	}
	for _, st := range states {
		r := walkRig(t, newViewRig, st)
		v, tool := r.c.View(), r.c.PanelStatus().Tool
		r.end()
		var hints []hint
		knob := ""
		for _, seg := range tool {
			name, push := strings.CutSuffix(seg.Knob, " push")
			push = push || name == ctlPush || name == labelZoom
			if name != ctlPush {
				knob = name
			}
			if push && pushKeys[knob] != "" && !strings.HasPrefix(seg.Job, "no job") {
				hints = append(hints, hint{knob, seg.Job})
			}
		}
		if v.Sheet != nil && v.Sheet.Hint.Col != wsview.Amber {
			for _, part := range render.SheetHints(v.Sheet) {
				if head, job, ok := strings.Cut(part, "⤓"); ok {
					knob, _, _ := strings.Cut(head, " ·")
					hints = append(hints, hint{knob, strings.TrimSpace(job)})
				}
			}
		}
		for _, h := range hints {
			check(st, h)
		}
	}
}
