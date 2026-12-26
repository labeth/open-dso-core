// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEWEB

package scopeweb_test

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
)

// From the page a setting obeys the same rule as on the scope's own screen: a
// new time/div keeps the trigger's place on the screen, the holdoff ends at the
// scope's 10 s, and a qualifier's level and line stay in their ranges.
// TRLC-LINKS: REQ-DSO-162, REQ-DSO-011
func TestThePageKeepsTheScopesRules(t *testing.T) {
	r := newRig(t, halfake.Config{Channels: 2})
	r.set(t, `{"control":"tdiv","value":1e-3}`)
	r.set(t, `{"control":"trigpos","value":0.2}`)
	was := r.m.State()
	r.set(t, `{"control":"tdiv","value":1e-4}`)
	now := r.m.State()
	if a, b := was.DelayS/was.TimeDivS, now.DelayS/now.TimeDivS; a == 0 || math.Abs(a-b) > 1e-9 {
		t.Errorf("the trigger moved from %g to %g divisions", a, b)
	}
	for _, body := range []string{`{"control":"holdoff","value":30}`, `{"control":"trig.holdoff","value":30}`} {
		r.set(t, `{"control":"holdoff","value":0}`)
		r.set(t, body)
		if h := r.m.State().Trigger.Active().HoldoffS; h != instrument.MaxHoldoffS {
			t.Errorf("%s: holdoff %g s", body, h)
		}
	}
	r.set(t, `{"control":"pulseparams","lvl":0,"min":100,"max":1000}`)
	r.set(t, `{"control":"slopeparams","lo":0,"hi":1,"min":100,"max":1000}`)
	r.set(t, `{"control":"videoparams","line":9999}`)
	if q := r.m.State().Qual; q.PulseLvl != .05 || q.SlopeLo != .05 || q.SlopeHi != .95 || q.VideoLine != 625 {
		t.Errorf("qualifiers %+v", q)
	}
}
