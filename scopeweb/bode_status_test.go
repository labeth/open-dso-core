// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEWEB
package scopeweb_test

import (
	"encoding/json"
	"testing"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/scopeweb"
)

// The status says whether the Bode sweep is armed and on which channels: the
// page shows its Arm button by it, and without it showed a running sweep as
// not armed.
// TRLC-LINKS: REQ-DSO-066, REQ-DSO-164
func TestBodeStatus(t *testing.T) {
	r := newRig(t, halfake.Config{})
	b := engine.NewBode()
	web := scopeweb.New(scopeweb.Config{Board: r.b, Instrument: r.m, Frames: r.fo, Parts: scopeweb.Parts{Bode: b}}).WithCaps()
	read := func() (mode, ref, dut int) {
		t.Helper()
		data, err := json.Marshal(web.Status())
		if err != nil {
			t.Fatal(err)
		}
		var out struct {
			Mode *int `json:"bode_mode"`
			Ref  int  `json:"bode_ref"`
			Dut  int  `json:"bode_dut"`
		}
		if err := json.Unmarshal(data, &out); err != nil {
			t.Fatal(err)
		}
		if out.Mode == nil {
			t.Fatal("the status has no bode_mode")
		}
		return *out.Mode, out.Ref, out.Dut
	}
	if mode, ref, dut := read(); mode != 0 || ref != 0 || dut != 1 {
		t.Fatalf("before arming: mode %d, reference %d, DUT %d", mode, ref, dut)
	}
	b.SetBodeMode(true, 1, 0)
	if mode, ref, dut := read(); mode != 1 || ref != 1 || dut != 0 {
		t.Fatalf("armed on C2 and C1: mode %d, reference %d, DUT %d", mode, ref, dut)
	}
}
