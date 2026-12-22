// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/instrument"
)

// The Level knob's push and the 50 % key are one function: the level goes
// to the middle of the trigger source's signal and the notice says the
// level it got; without a signal it stays, and that is said. 0 V is still
// one press away in the TRIG sheet's Level row.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-213
func TestLevelPushIsFiftyPercent(t *testing.T) {
	for _, key := range []string{KeyTrigLvlPush, KeySet50} {
		r := newViewRig(t)
		r.eng.set(func(st *instrument.Stats) { st.OffC1, st.OffC2 = 10223, 10223 }) // offset 0 V
		_ = r.c.setTrigLevelV(0.5)
		tapKey(r.c, key)
		if v, n := r.c.snap().trigV, r.c.View().Notice; math.Abs(v-0.5) > 0.01 || n != "Set to 50 %: no signal on C1" {
			t.Fatalf("%s without a signal: %g V, %q", key, v, n)
		}
		f := toneFrame("")
		for i, v := range f.Codes8(0) {
			f.Codes8(0)[i] = v/2 + 100 // 130..198: its middle is 1.4 div over the centre
		}
		r.show(f)
		tapKey(r.c, key)
		m, _ := r.c.measureChans()
		want := (m[0].Vmax + m[0].Vmin) / 2
		if v := r.c.snap().trigV; want < 0.2 || math.Abs(v-want) > 0.01 {
			t.Fatalf("%s: level %g V, the signal's middle is %g V", key, v, want)
		}
		if n, w := r.c.View().Notice, "Trigger level 50 % · "+qty(r.c.snap().trigV, "V", 3); n != w {
			t.Fatalf("%s: notice %q, want %q", key, n, w)
		}
	}
	r := newViewRig(t)
	_ = r.c.setTrigLevelV(0.5)
	goRow(t, r.c, "trig.level")
	pickKey(t, r.c, "0 V")
	if v := r.c.snap().trigV; math.Abs(v) > 0.01 {
		t.Fatalf("the Level row's 0 V key: %g V", v)
	}
}
