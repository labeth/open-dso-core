package panel

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/instrument"
)

// typedEng is the fake engine with the trigger types its board runs.
type typedEng struct {
	*fakeEng
	avail []instrument.TypeAvail
}

// TRLC-LINKS: REQ-DSO-011
func (e typedEng) TrigTypes() []instrument.TypeAvail { return e.avail }

// typedHardware is a scope that lists its trigger types.
type typedHardware struct {
	Hardware
	typeLister
}

// A trigger type the engine refuses is refused on the Type row with the
// engine's reason, and the row keeps the type it had: it never reads the
// old type back as if the pick had been taken.
// TRLC-LINKS: REQ-DSO-011
func TestTrigTypeRefusedSaysWhy(t *testing.T) {
	eng := typedEng{fakeEng: newEng(), avail: []instrument.TypeAvail{
		{Type: instrument.TrigEdge, OK: true},
		{Type: instrument.TrigPulse, Why: "the trigger has no pulse node"},
		{Type: instrument.TrigSlope, OK: true},
		{Type: instrument.TrigVideo, OK: true},
	}}
	c := newCtl(eng, &fakeFE{idx: [2]int{8, 8}}, testTdivs, 500e-6, t.Logf)
	res := c.SheetSet("trig.type", nil, "Pulse")
	if res.OK || !strings.Contains(res.Error, "pulse node") {
		t.Fatalf("Pulse refused by the engine: %+v, want its reason", res)
	}
	for _, tab := range c.Sheets().Tabs {
		for _, r := range tab.Rows {
			if r.ID == "trig.type" && r.Text != "Edge" {
				t.Errorf("Type row after the refusal = %q, want Edge", r.Text)
			}
		}
	}
	if res := c.SheetSet("trig.type", nil, "Slope"); !res.OK {
		t.Errorf("Slope, which the engine runs: %+v", res)
	}
}

// While a bus trigger is armed the Type row of a scope that lists its types
// reads Serial and offers it, on the display and so on the phone; without one
// it offers the scope's own types only.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-212
func TestTrigTypeRowNamesTheSerialTrigger(t *testing.T) {
	eng := typedEng{fakeEng: newEng(), avail: []instrument.TypeAvail{{Type: instrument.TrigEdge, OK: true}, {Type: instrument.TrigPulse, OK: true}}}
	c := newCtl(eng, &fakeFE{idx: [2]int{8, 8}}, testTdivs, 500e-6, t.Logf)
	c.hw = typedHardware{c.hw, eng}
	if got := len(trigTypeOpts(c.snap())); got != 2 || rowText(c, "trig.type") != "Edge" {
		t.Fatalf("no bus trigger: %d types, reads %q", got, rowText(c, "trig.type"))
	}
	eng.SetSerialMode(1)
	if got := len(trigTypeOpts(c.snap())); got != 3 || rowText(c, "trig.type") != "Serial" {
		t.Fatalf("a bus trigger armed: %d types, reads %q", got, rowText(c, "trig.type"))
	}
}
