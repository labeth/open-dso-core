// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/instrument"
)

// The Holdoff row steps Off and 1-2-5 up to its 10 s limit from the scope's
// Position knob, not in decades stopping at 1 s.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-011
func TestHoldoffStepsOneTwoFiveToTenSeconds(t *testing.T) {
	c, _, _ := newC(t)
	press(t, c, "trigmenu")
	goRow(t, c, "trig.holdoff")
	var seen []string
	for range 20 {
		seen = append(seen, rowText(c, "trig.holdoff"))
		turn(c, "horizpos", 1)
	}
	want := "Off 100us 200us 500us 1ms 2ms 5ms 10ms 20ms 50ms 100ms 200ms 500ms 1s 2s 5s 10s 10s"
	if got := strings.Join(seen[:18], " "); got != want {
		t.Fatalf("the ladder:\n got %s\nwant %s", got, want)
	}
}

// On a board whose trigger holds off up to 30 s the row's knob, its limit and a
// typed value go there.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-011
func TestHoldoffGoesToTheBoardsLongest(t *testing.T) {
	r := newViewRig(t)
	for _, most := range []float64{0, 30} {
		r.eng.set(func(st *instrument.Stats) { st.HoldoffMostS = most })
		want := max(most, instrument.MaxHoldoffS)
		s := r.c.snap()
		rows := trigRows()
		row := rows[slices.IndexFunc(rows, func(r *row) bool { return r.id == "trig.holdoff" })]
		if lo, hi := row.lim(s); lo != 0 || hi != want {
			t.Errorf("most %g: the row goes from %g to %g", most, lo, hi)
		}
		if l := row.ladder(s); l[len(l)-1] != want || l[len(l)-2] != map[bool]float64{true: 20, false: 5}[most == 30] {
			t.Errorf("most %g: the ladder ends %v", most, l[len(l)-3:])
		}
	}
}
