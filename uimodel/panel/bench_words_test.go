// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/uimodel"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The foot says what the workspace key does now: with the view list open it
// is one of the list's choices, not the list's opener.
// TRLC-LINKS: REQ-DSO-211
func TestFootSaysWhatTheKeyDoesWhileTheListIsOpen(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	c.mu.Lock()
	c.decProto = framecalc.ProtoUART
	c.mu.Unlock()
	for _, x := range []struct {
		ws         wsview.WS
		key        string
		shut, open string
		pane       func(wsview.View) string
	}{
		{wsview.Bus, KeyF2, "F2 again: " + viewsAgain, "F2: Eye diagram", func(v wsview.View) string { return v.Bus.Again }},
		{wsview.Spectrum, KeyF3, "F3 again: " + viewsAgain, "F3: BODE", func(v wsview.View) string { return v.Spec.Again }},
	} {
		c.switchWS(x.ws)
		if got := x.pane(c.View()); got != x.shut {
			t.Errorf("list shut: %q, want %q", got, x.shut)
		}
		tapKey(c, x.key)
		if s := c.snap(); !s.ui.listing(s.now) {
			t.Fatalf("%s again opened no list", x.key)
		}
		if got := x.pane(c.View()); !strings.EqualFold(got, x.open) {
			t.Errorf("list open: %q, want %q", got, x.open)
		}
		c.closeViewList()
	}
}

// A row the settings leave unused is drawn dim: no F-key and no knob
// changes it, and each says what the row needs. A Source key changed the
// edge trigger's channel behind a serial trigger.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-212
func TestUnusedRowDoesNotChange(t *testing.T) {
	c, eng, _ := spiCtl(t, wsview.Scope)
	if err := c.armSerial(); err != nil {
		t.Fatal(err)
	}
	shape := c.snap().shape()
	c.mu.Lock()
	c.ui.open = true
	for i, tab := range sheetTabs {
		if tab.id == "trig" {
			c.ui.tab = i
		}
	}
	for i, r := range tabRows(c.ui.tab, shape) {
		if r.id == "trig.edge" {
			c.ui.rowAt[c.ui.tab] = i
		}
	}
	c.mu.Unlock()
	was := eng.Snapshot()
	for name, do := range map[string]func(){
		"F3": func() { c.sheetPressF(2) }, "Position": func() { c.sheetPosition(1, 1) }, "Adjust push": c.sheetAdjustPush,
	} {
		c.toast("", 0)
		do()
		s := c.snap()
		if st := eng.Snapshot(); st.TrigSource != was.TrigSource || st.TrigRising != was.TrigRising || s.ui.edit {
			t.Errorf("%s changed a row not in use: source %d rising %v, editing %v", name, st.TrigSource, st.TrigRising, s.ui.edit)
		}
		if !strings.Contains(s.ui.notice, "not in use: needs Type other than Serial") {
			t.Errorf("%s: notice %q", name, s.ui.notice)
		}
	}
}

// The push offers the number set last in a sheet for a minute, not for ever.
// TRLC-LINKS: REQ-DSO-213
func TestAdjustOfferRunsOut(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	offer := func() bool { return strings.Contains(toolText(c), "take Holdoff") }
	if res := c.SheetSet("trig.holdoff", nil, "50 ms"); !res.OK {
		t.Fatal(res.Error)
	}
	c.setAdjTarget(rowByID["trig.holdoff"]) // as its F-keys and knobs do
	if !offer() {
		t.Fatalf("no offer: %q", toolText(c))
	}
	r.clk.advance(adjOfferFor - time.Second)
	if !offer() {
		t.Error("the offer ran out early")
	}
	press(t, c, "adjustpush") // taken, and let go of 10 s later: offered another minute
	r.clk.advance(adjHoldFor)
	if s := c.snap(); adjTarget(s) != nil || !offer() {
		t.Errorf("10 s unused: still held %v, offered %v", adjTarget(s) != nil, offer())
	}
	r.clk.advance(adjOfferFor)
	if offer() {
		t.Error("offered for ever")
	}
	press(t, c, "adjustpush")
	if s := c.snap(); adjTarget(s) != nil {
		t.Error("the push took what it no longer offers")
	}
}

// A trigger on any byte is one wording on the head, the sheet, the list and
// its caption; any other match reads as the head has it there, and on its row
// as the tokens the row takes back.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-214
func TestAnyByteIsOneWording(t *testing.T) {
	c, _, _ := spiCtl(t, wsview.Scope)
	for _, x := range [][2]string{{"SOF ??", "any byte"}, {"??", "any byte"}, {"55 AA", "55 AA"}, {"SOF 55", "SOF 55"}, {"55 ERR", "55 ERR"}} {
		if err := c.setMatchTokens(strings.Fields(x[0])); err != nil {
			t.Fatal(err)
		}
		if got := matchText(c.snap()); got != x[1] {
			t.Errorf("%s written %q, want %q", x[0], got, x[1])
		}
		if back, err := parseMatchText(matchText(c.snap())); err != nil || matchWords(back) != matchWords(strings.Fields(x[0])) {
			t.Errorf("%s: the row's text is taken back as %q, %v", x[0], back, err)
		}
		words := string(uimodel.AppendMatch(nil, x[0]))
		if got := busMatchText(c.snap(), matchTokens(c.snap()), 2); !strings.HasSuffix(got, words+": 2 packets") {
			t.Errorf("%s: the caption %q, the head %q", x[0], got, words)
		}
	}
}
