// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"testing"
	"testing/synctest"

	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// guideText is a guide page as text.
// TRLC-LINKS: REQ-DSO-212
func guideText(p []gl) string {
	var b strings.Builder
	for _, l := range p {
		b.WriteString(l.Text + "\n")
	}
	return b.String()
}

// The help is true: each workspace's page names every view its key again
// shows and what Adjust and its push do in each, in the words of the tool
// line the panel draws there; the sheets' page every tab with the key that
// opens it; the keys' page every key the panel has, and none it has not.
// Every page fits its panel.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-211
func TestGuideSaysWhatThePanelDoes(t *testing.T) {
	synctest.Test(t, testGuideSaysWhatThePanelDoes)
}

// testGuideSaysWhatThePanelDoes is TestGuideSaysWhatThePanelDoes in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-211
func testGuideSaysWhatThePanelDoes(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	c.SetDecodeStream(&viewStream{})
	uart := func() { r.show(uartFrame([]string{"Hi!\r\n"}, 460800, 100e-6, 100e-9, 20000)) }
	uart()
	tapKey(c, KeyF2)
	press(t, c, "adjustpush") // finds the bus
	c.mu.Lock()
	c.ui.ws = wsview.Scope
	c.mu.Unlock()
	for i := range int(wsview.Count) {
		ws := wsview.WS(i)
		page := guideText(guideWS(ws, c.nch))
		if c.ui.ws != ws {
			tapKey(c, softkeys[ws])
		}
		views := 1
		switch {
		case wsHasViewList(ws):
			views = 4
		case ws != wsview.Compare:
			views = 2
		}
		for v := range views {
			uart()
			view := c.PanelStatus().View
			if !strings.Contains(page, view) {
				t.Errorf("%s: view %q is not in its page\n%s", wsview.Names[ws], view, page)
			}
			tool := c.PanelStatus().Tool
			if absent := c.View().Sound != nil && c.snap().absentWhy(featSound) != ""; len(tool) > 0 && !absent && tool[0].Knob == ctlAdjust && (ws != wsview.Bus || v != 2) { // the stream's stop is its setting's
				job := tool[0].Job
				if !strings.Contains(page, job) {
					t.Errorf("%s %s: Adjust's job %q is not in its page\n%s", wsview.Names[ws], view, job, page)
				}
				if push := tool[1]; push.Knob == ctlPush && ws != wsview.Compare && !strings.Contains(page, push.Job) {
					t.Errorf("%s %s: Adjust push's job %q is not in its page\n%s", wsview.Names[ws], view, push.Job, page)
				}
			}
			if v+1 < views {
				press(t, c, strings.ToLower(softkeys[ws]))
			}
		}
		_, own := tabOrder(ws, c.nch)
		order, _ := tabOrder(ws, c.nch)
		for _, ti := range order[:own] {
			if !strings.Contains(page, sheetTabs[ti].name) {
				t.Errorf("%s: tab %s is not in its page", wsview.Names[ws], sheetTabs[ti].name)
			}
		}
	}

	sheets := guideText(guideSheet(c.nch))
	for ti, tb := range sheetTabs {
		if has := strings.Contains(sheets, "\n"+tb.name+": "+tb.title); has != tabShown(ti, c.nch) {
			t.Errorf("tab %s in the guide: %v", tb.name, has)
		}
	}
	keys := map[string]bool{}
	for _, k := range guideKeys {
		for _, id := range k.keys {
			if !coreKeys[id] {
				t.Errorf("the guide names key %q, which the panel has not", id)
			}
			keys[id] = true
		}
	}
	for id := range tabKeys {
		if ti, ok := keyTabs[id]; ok {
			keys[id] = keys[id] || sheetTabs[ti].key != "" || strings.Contains(sheets, "Math, Ref")
		}
	}
	for id := range coreKeys {
		soft := id == KeyF1 || id == KeyF2 || id == KeyF3 || id == KeyF4 || id == KeyF5
		if !keys[id] && !soft && id != KeyTrigAuto && id != KeyTrigNormal { // the two mode keys no CML+ or DL+ has
			t.Errorf("key %q is not in the guide", id)
		}
	}
	for i, p := range guidePages()[c.nch] {
		n := 0
		for _, l := range p {
			n += 1 + len([]rune(l.Text))/76
		}
		if n > 26 {
			t.Errorf("page %d is %d lines:\n%s", i, n, guideText(p))
		}
	}
}
