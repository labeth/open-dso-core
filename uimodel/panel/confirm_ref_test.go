// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/instrument"
)

// Storing over an occupied reference opens a review that names it, with F1
// to cancel: nothing is replaced before F5, pressed anew.
// TRLC-LINKS: REQ-DSO-306, REQ-DSO-138
func TestStoringOverAReferenceIsReviewed(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	r.show(toneFrame(""))
	goRow(t, c, "cmp.store_b")
	pickKey(t, c, "Store now")
	if c.View().Confirm != nil || !c.refs[1].has {
		t.Fatal("an empty reference is not stored at once")
	}
	was := c.refs[1].gen
	r.eng.set(func(st *instrument.Stats) { st.TrigPosFrac = 0.2 })
	r.show(toneFrame("other"))
	open := func() {
		t.Helper()
		goRow(t, c, "cmp.store_b")
		pickKey(t, c, "Store now")
		cf := c.View().Confirm
		if cf == nil || cf.Title != "REF B" || !strings.Contains(cf.Help, "REF B") || !cf.Keys[0].Sel || cf.Keys[4].Label != "Replace" {
			t.Fatalf("review %+v", cf)
		}
	}
	open()
	tapKey(c, KeyF1)
	if c.View().Confirm != nil || c.refs[1].gen != was {
		t.Fatal("Cancel replaced it")
	}
	open()
	tapKey(c, KeyF5)
	if c.View().Confirm != nil || c.refs[1].gen == was {
		t.Fatal("Replace left it")
	}
}
