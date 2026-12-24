// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"reflect"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/settings"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// keyEv is a front-panel key going down or coming up.
func keyEv(name string, down bool) hal.InputEvent {
	return hal.InputEvent{Source: hal.FromPanel, Kind: hal.KeyEvent, Key: name, Down: down}
}

// Entering BUS with decode off issues no detection: the protocol, the
// timebase and the trigger stay, and nothing is detecting. The BUS tab's
// Auto-detect, which warns of the time/div first and names the manual
// route, does detect.
// TRLC-LINKS: REQ-DSO-214
func TestBusEntryIssuesNoDetection(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	uart := func() { r.show(uartFrame([]string{"Hello\r\n"}, 115200, 200e-6, 200e-9, 20000)) }
	uart()
	tdiv0, mode0 := r.eng.Snapshot().TdivSet(), r.eng.stats.SerialMode
	press(t, c, "f2")
	uart()
	s := c.snap()
	if s.decProto != framecalc.ProtoOff || s.ui.busDetecting || s.ui.busNote != "" || r.eng.Snapshot().TdivSet() != tdiv0 || r.eng.stats.SerialMode != mode0 {
		t.Fatalf("BUS entry detected: proto %d detecting %v note %q tdiv %g -> %g", s.decProto, s.ui.busDetecting, s.ui.busNote, tdiv0, r.eng.Snapshot().TdivSet())
	}
	if tl := toolText(c); !strings.Contains(tl, "Adjust push:detect the bus") {
		t.Fatalf("decode off: tool line %q", tl)
	}
	help := rowByID["bus.auto_detect"].help
	if !strings.Contains(help, "time/div") || !strings.Contains(help, "By hand") {
		t.Fatalf("Auto-detect help: %q", help)
	}
	goRow(t, c, "bus.auto_detect")
	if got := rowText(c, "bus.auto_detect"); got != "Ready" {
		t.Fatalf("Auto-detect row before: %q", got)
	}
	pickKey(t, c, "Auto-detect")
	uart()
	if s := c.snap(); s.decProto != framecalc.ProtoUART || !strings.HasPrefix(s.ui.busNote, "UART") {
		t.Fatalf("Auto-detect: proto %d note %q", s.decProto, s.ui.busNote)
	}
}

// COMPARE again opens the master review naming REF A and the mask test and
// starts nothing; a held F5 (key-downs with no key-up, its auto-repeat)
// does not start it; F5 after the release starts the master.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-218, REQ-DSO-306
func TestCompareAgainOpensTheMasterReview(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	press(t, c, "f5")
	for range 8 {
		r.show(toneFrame(""))
	}
	c.Input(keyEv("f5", true)) // again: the review
	if c.stack != nil || r.eng.Snapshot().AcqMode != 0 {
		t.Fatal("F5 again started the master")
	}
	v := c.View()
	cf := v.Confirm
	if cf == nil || v.Rail || v.Keys != nil || !v.Layout.Sheet || !v.Layout.HideTraces {
		t.Fatalf("no review: %+v layout %+v", cf, v.Layout)
	}
	if cf.WSName != "COMPARE" || cf.Rows[0].Label != "Stack master" || cf.Rows[0].Value != "Review" || cf.Title != "Stack master" ||
		cf.Keys[0].Label != "Cancel" || cf.Keys[4].Label != "Start" || !cf.Keys[4].Dim {
		t.Fatalf("review %+v", cf)
	}
	var refA, mask bool
	for _, row := range cf.Rows {
		refA = refA || row.Label == "REF A"
		mask = mask || row.Value == "Test mask"
	}
	active := ""
	for _, tb := range cf.Tabs {
		if tb.Active {
			active = tb.Name
		}
	}
	if !refA || !mask || !strings.Contains(cf.Help, "REF A") || !strings.Contains(cf.Help, "mask") || active != sheetTabs[tabIndex("cmp")].name {
		t.Fatalf("the review does not name REF A and the mask test: %+v (tab %q)", cf, active)
	}
	if st := c.PanelStatus(); st.Mode != "review" || st.FKeys[4].Label != "Start" || !st.FKeys[4].Dim {
		t.Fatalf("status %s keys %+v", st.Mode, st.FKeys)
	}
	for range 5 { // F5 held: its auto-repeat
		c.Input(keyEv("f5", true))
	}
	if c.stack != nil || c.View().Confirm == nil {
		t.Fatalf("the auto-repeat started the master (stack %v) or left the review", c.stack != nil)
	}
	c.Input(keyEv("f5", false)) // released: Start is armed
	if cf := c.View().Confirm; cf == nil || cf.Keys[4].Dim {
		t.Fatalf("after the release: %+v", cf)
	}
	c.Input(keyEv("f5", true))
	if st := r.eng.Snapshot(); c.stack == nil || st.AcqMode != engine.AcqAverage || c.View().Confirm != nil {
		t.Fatalf("Start: stack %v acq %d", c.stack != nil, st.AcqMode)
	}
	for range 3 { // Start's own key, still held: its repeats do not cancel the stack
		c.Input(keyEv("f5", true))
	}
	if c.stack == nil {
		t.Fatal("the held Start key cancelled the master")
	}
	c.Input(keyEv("f5", false))
	c.Input(keyEv("f5", true)) // a new press while stacking cancels it, as before
	if c.stack != nil || c.View().Confirm != nil {
		t.Fatalf("F5 while stacking: stack %v review %v", c.stack != nil, c.View().Confirm != nil)
	}
}

// Cancel (F1, or Menu) leaves the review and writes nothing: REF A, the mask
// and the acquisition stay as they were. A remote's press is a press and a
// release, so a remote F5 again then F5 starts.
// TRLC-LINKS: REQ-DSO-218, REQ-DSO-306
func TestMasterReviewCancelWritesNothing(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	press(t, c, "f5")
	for range 8 {
		r.show(toneFrame(""))
	}
	if err := c.captureRef(0); err != nil { // REF A occupied
		t.Fatal(err)
	}
	ref0, st0 := c.RefView(), r.eng.Snapshot()
	calls0 := len(r.eng.calls)
	for _, cancel := range []string{"f1", "menu"} {
		press(t, c, "f5")
		if cf := c.View().Confirm; cf == nil || cf.Rows[3].Value != "Occupied" || !strings.Contains(cf.Help, "replaces REF A") {
			t.Fatalf("review over an occupied REF A: %+v", cf)
		}
		press(t, c, cancel)
		st := r.eng.Snapshot()
		if c.View().Confirm != nil || c.stack != nil || !reflect.DeepEqual(c.RefView(), ref0) || st.MaskSet != st0.MaskSet ||
			st.MaskMode != st0.MaskMode || st.AcqMode != st0.AcqMode || st.AvgCount != st0.AvgCount || len(r.eng.calls) != calls0 {
			t.Fatalf("%s: review %v stack %v, refs or mask changed, calls %v", cancel, c.View().Confirm != nil, c.stack != nil, r.eng.calls[calls0:])
		}
		if n := c.View().Notice; !strings.Contains(n, "Cancelled") || !strings.Contains(n, "REF A") {
			t.Fatalf("%s: notice %q", cancel, n)
		}
		if c.snap().ui.ws != wsview.Compare {
			t.Fatalf("%s: left COMPARE", cancel)
		}
	}
	// the remote's presses: press and release each
	for i := range 2 {
		if !c.InjectButton("f5") {
			t.Fatalf("remote press %d of F5 refused", i+1)
		}
	}
	for range 2 {
		(<-c.inject)()
	}
	if c.stack == nil {
		t.Fatal("remote F5 again, F5: no master")
	}
}

// Saving into an occupied setup slot opens the review naming the slot and
// what it held; Cancel leaves the slot as it was, Replace (after the
// opening key's release) saves; an empty slot saves at once; a store that
// cannot say what a slot holds is treated as occupied.
// TRLC-LINKS: REQ-DSO-306, REQ-DSO-307
func TestSetupSlotReplaceReview(t *testing.T) {
	c, eng, _ := newC(t)
	m := &tdivSlots{memSlots: memSlots{saved: map[int]bool{}}, tdiv: map[int]float64{}}
	m.cur = func() float64 { return eng.Snapshot().TdivSet() }
	c.SetSetupMemory(m)
	press(t, c, "saverecall")
	turn(c, "adjust", 2) // slot 3
	pickKey(t, c, "Save")
	if !m.saved[3] || m.saves != 1 || c.View().Confirm != nil {
		t.Fatalf("empty slot: saved %v (%d) review %v", m.saved, m.saves, c.View().Confirm != nil)
	}
	m.tdiv[3] = 200e-6
	c.refreshSlot(3)
	if keyLabels(c)[0] != "Replace" {
		t.Fatalf("occupied slot keys %q", keyLabels(c))
	}
	c.Input(keyEv("f1", true)) // Replace: the review
	cf := c.View().Confirm
	if cf == nil || cf.WSName != "FILE" || cf.Rows[0].Label != "Setup 03" || cf.Rows[0].Value != "Occupied" ||
		cf.Help != "Replace setup 03 with current settings? This discards the previous setup." ||
		cf.Keys[0].Label != "Cancel" || cf.Keys[4].Label != "Replace" || !cf.Keys[4].Dim {
		t.Fatalf("review %+v", cf)
	}
	if cf.Rows[1] != (wsview.ConfirmRow{Label: "Saved", Value: "200us/div"}) || cf.Rows[2].Label != "Current" {
		t.Fatalf("review rows %+v", cf.Rows)
	}
	c.Input(keyEv("f1", true)) // F1 held: its auto-repeat neither cancels nor saves
	c.Input(keyEv("f5", true)) // F5 before the opening key's release: nothing
	if c.View().Confirm == nil || m.saves != 1 {
		t.Fatalf("held: review %v saves %d", c.View().Confirm != nil, m.saves)
	}
	c.Input(keyEv("f5", false))
	c.Input(keyEv("f1", false))
	c.Input(keyEv("f1", true)) // Cancel
	c.Input(keyEv("f1", false))
	if c.View().Confirm != nil || m.saves != 1 || m.tdiv[3] != 200e-6 || !c.PanelStatus().Sheet.Open {
		t.Fatalf("cancel: review %v saves %d slot %g", c.View().Confirm != nil, m.saves, m.tdiv[3])
	}
	if n := c.View().Notice; n != "Cancelled - setup 03 kept" {
		t.Fatalf("cancel notice %q", n)
	}
	pickKey(t, c, "Replace") // press and release: armed
	press(t, c, "f5")
	if c.View().Confirm != nil || m.saves != 2 || m.tdiv[3] != eng.Snapshot().TdivSet() {
		t.Fatalf("replace: review %v saves %d", c.View().Confirm != nil, m.saves)
	}

	// a store that cannot be read: every slot unknown, so a save reviews
	c2, _, _ := newC(t)
	m2 := &blindSlots{}
	c2.SetSetupMemory(m2)
	press(t, c2, "saverecall")
	pickKey(t, c2, "Save")
	if cf := c2.View().Confirm; cf == nil || cf.Rows[0].Value != "Unknown" || m2.saves != 0 {
		t.Fatalf("unknown slot: review %+v saves %d", cf, m2.saves)
	}
	press(t, c2, "f5")
	if m2.saves != 1 {
		t.Fatalf("unknown slot replaced: %d saves", m2.saves)
	}
}

// tdivSlots is a setup store that keeps each slot's timebase.
type tdivSlots struct {
	memSlots
	tdiv  map[int]float64
	saves int
	cur   func() float64
}

// TRLC-LINKS: REQ-DSO-307
func (m *tdivSlots) SaveSetup(n int) error {
	m.saves++
	m.saved[n] = true
	if m.cur != nil {
		m.tdiv[n] = m.cur()
	}
	return nil
}

// TRLC-LINKS: REQ-DSO-307
func (m *tdivSlots) PeekSetup(n int) (settings.Settings, bool) {
	return settings.Settings{TdivS: m.tdiv[n], UI: settings.UI{Set: true, Workspace: 1}}, m.saved[n]
}

// blindSlots is a setup store that cannot say what a slot holds.
type blindSlots struct{ saves int }

// TRLC-LINKS: REQ-DSO-307
func (m *blindSlots) SaveSetup(int) error { m.saves++; return nil }

// TRLC-LINKS: REQ-DSO-307
func (m *blindSlots) RecallSetup(int) error { return nil }

// With a mask there, the master's review offers Clear mask on F3: it turns
// the test off, removes the mask and leaves the review, and starts nothing.
// Without a mask the key is not offered and does nothing.
// TRLC-LINKS: REQ-DSO-218, REQ-DSO-139, REQ-DSO-306
func TestMasterReviewClearsTheMask(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	press(t, c, "f5")
	for range 8 {
		r.show(toneFrame(""))
	}
	press(t, c, "f5") // again: the review, its key released
	cf := c.View().Confirm
	if cf == nil || cf.Keys[2].Label != "" {
		t.Fatalf("with no mask the review offers %+v", cf)
	}
	press(t, c, "f3")
	if c.View().Confirm == nil {
		t.Fatal("F3 with no mask left the review")
	}
	press(t, c, "f1")
	installTestMask(c, 1)
	r.show(toneFrame(""))
	press(t, c, "f5")
	cf = c.View().Confirm
	if cf == nil || cf.Keys[2].Label != "Clear mask" || cf.Keys[2].Dim {
		t.Fatalf("with a mask the review offers %+v", cf)
	}
	press(t, c, "f3")
	if st := r.eng.Snapshot(); st.MaskSet || st.MaskMode != 0 || c.View().Confirm != nil || c.stack != nil {
		t.Fatalf("Clear mask: mask %v mode %d review %v stack %v", st.MaskSet, st.MaskMode, c.View().Confirm != nil, c.stack != nil)
	}
}
