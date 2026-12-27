// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// editRow is the sheet's highlighted row as drawn.
// TRLC-LINKS: REQ-DSO-212
func editRow(t *testing.T, c *Controller) wsview.Row {
	t.Helper()
	for _, r := range c.View().Sheet.Rows {
		if r.Focus {
			return r
		}
	}
	t.Fatal("no row highlighted")
	return wsview.Row{}
}

// marked is the drawn value with the selected digit in brackets.
// TRLC-LINKS: REQ-DSO-212
func marked(r wsview.Row) string {
	if r.Digit == 0 {
		return r.Value
	}
	return r.Value[:r.Digit-1] + "[" + r.Value[r.Digit-1:r.Digit] + "]" + r.Value[r.Digit:]
}

// A number is set exactly: the Adjust push begins the edit on a digit and
// goes on to the next, Adjust turns it with carry, Position and F2/F3 move
// along the digits, F1 brings the old value back and F5 ends. The width set
// is no 1-2-5 step.
// TRLC-LINKS: REQ-DSO-212
func TestDigitEditSetsExactValues(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	_ = c.setTrigType(1)
	c.SheetSet("trig.pulse_max", nil, "10ms")
	c.SheetSet("trig.pulse_min", nil, "2us")
	goRow(t, c, "trig.pulse_min")
	press(t, c, "adjustpush")
	is := func(want string, ns float64) {
		t.Helper()
		if got := marked(editRow(t, c)); got != want || math.Abs(c.snap().pulse[1]-ns) > 1e-6 {
			t.Fatalf("drawn %q, want %q; width %g ns, want %g", got, want, c.snap().pulse[1], ns)
		}
	}
	is("2.[0]00 µs", 2000)
	turn(c, "adjust", 3)
	is("2.[3]00 µs", 2300)
	press(t, c, "adjustpush")
	turn(c, "adjust", 7)
	is("2.3[7]0 µs", 2370)
	turn(c, "horizpos", 1)
	turn(c, "adjust", -1)
	is("2.36[9] µs", 2369)
	pickKey(t, c, "Larger")
	turn(c, "adjust", 4) // a counter: it carries
	is("2.4[0]9 µs", 2409)
	press(t, c, "adjustpush", "adjustpush") // past the finest: the largest, one above the leading digit
	is("[0]2.409 µs", 2409)
	turn(c, "adjust", 1)
	is("[1]2.409 µs", 12409)
	pickKey(t, c, "Cancel")
	if v := c.snap().pulse[1]; math.Abs(v-2000) > 1e-6 || c.snap().ui.edit {
		t.Fatalf("Cancel: %g ns", v)
	}
	press(t, c, "adjustpush")
	turn(c, "adjust", 1)
	pickKey(t, c, "Done")
	if v := c.snap().pulse[1]; math.Abs(v-2100) > 1e-6 || c.snap().ui.edit {
		t.Fatalf("Done: %g ns", v)
	}
}

// Every number row that is edited digit by digit draws the digit Adjust
// turns, and a turn changes the value by that digit's worth within the row's
// range; the hint and the remote's tool line name it.
// TRLC-LINKS: REQ-DSO-212
func TestDigitEditOnEveryNumberRow(t *testing.T) {
	seen := 0
	for _, x := range reachContexts() {
		r := rigFor(t, x)
		c := r.c
		for ti := range sheetTabs {
			for _, rw := range tabRows(ti, c.shape()) {
				if !tabShown(ti, c.nch) || !rw.byDigits() || !rw.relevant(c.snap()) {
					continue
				}
				goRow(t, c, rw.id)
				was := rw.val(c.snap())
				tapKey(c, KeyAdjustPush)
				d, row := digitsNow(c.snap(), rw), editRow(t, c)
				if row.Digit == 0 || row.Digit > len(row.Value) || row.Value[row.Digit-1] < '0' || row.Value[row.Digit-1] > '9' {
					t.Errorf("%s: %s at %g draws %q, digit %d", x.name, rw.id, was, row.Value, row.Digit)
				}
				if j := c.PanelStatus().Tool[1].Job; !strings.HasPrefix(j, "digit ") {
					t.Errorf("%s: tool line %q", rw.id, j)
				}
				lo, hi := rw.lim(c.snap())
				n := 1
				if was+pow10(d.at) > hi {
					n = -1
				}
				want := clampF(was+float64(n)*pow10(d.at), lo, hi)
				boardKnob(c, KnobAdjust, n)
				after := digitsNow(c.snap(), rw)
				if tol := pow10(d.at)*0.51 + 1e-12; math.Abs(rw.val(c.snap())-want) > tol {
					t.Errorf("%s: %s %g by %g reads %g, want %g (%+v; %q)", x.name, rw.id, was, float64(n)*pow10(d.at), rw.val(c.snap()), want, after, c.View().Notice)
				}
				tapKey(c, KeyF1)
				if c.snap().ui.edit {
					t.Errorf("%s: Cancel left the edit", rw.id)
				}
				seen++
			}
		}
	}
	if seen < 15 {
		t.Fatalf("only %d rows edited", seen)
	}
}

// The Level knob stops at round levels: multiples of a 1-2-5 step of at most
// a twentieth of a division, going to the next one from a level between two;
// where the board's level grid is coarser a detent is one step of it.
// TRLC-LINKS: REQ-DSO-213
func TestLevelKnobStopsAtRoundLevels(t *testing.T) {
	const grid = 1.0 / 911
	for _, x := range []struct{ vdiv, want float64 }{{1, .05}, {2, .1}, {5, .2}, {.5, .02}, {.1, .005}, {.02, 0}, {10, .5}} {
		if got := levelStep(x.vdiv, grid); math.Abs(got-x.want) > 1e-12 {
			t.Errorf("%g V/div: step %g V, want %g", x.vdiv, got, x.want)
		}
	}
	for _, x := range []struct {
		v    float64
		n    int
		want float64
	}{{1.2345, 1, 1.25}, {1.2345, -1, 1.2}, {1.25 - .4*grid, 1, 1.3}, {1.25 + .4*grid, -1, 1.2}, {-.02, 1, 0}, {.02, -1, 0}, {0, 3, .15}} {
		if got := levelDetents(x.v, .05, grid, x.n); math.Abs(got-x.want) > 1e-9 {
			t.Errorf("%g V %+d: %g V, want %g", x.v, x.n, got, x.want)
		}
	}
	r := newViewRig(t)
	c := r.c
	c.SheetSet("trig.level", nil, "0.333V")
	step := c.snap().trigStep
	for range 5 {
		turn(c, "triglevel", 1)
		if v := c.snap().trigV; math.Abs(v/step-math.Round(v/step))*step > 0.6*c.snap().trigGrid {
			t.Fatalf("level %g V is no multiple of %g V", v, step)
		}
	}
	if v := c.snap().trigV; math.Abs(v-(math.Floor(.333/step)+5)*step) > c.snap().trigGrid {
		t.Fatalf("five detents up from 0.333 V: %g V (step %g)", v, step)
	}
}

// The digits an edit offers reach as far as the row does on either side: with a
// range that ends at 0 only the finest could be chosen.
// TRLC-LINKS: REQ-DSO-212
func TestDigitsReachTheLowerLimitToo(t *testing.T) {
	for _, x := range []struct {
		lo, hi, v float64
		top       int
	}{{-5e-3, 0, -3e-3, -3}, {-18e-3, 2e-3, -3e-3, -2}, {-5e-3, 5e-3, 1e-3, -3}} {
		r := &row{kind: wsview.Number, unit: "s", lim: constLim(x.lo, x.hi), step: constStep(1e-3)}
		if d := newDigits(&sv{}, r, x.v); d.top != x.top || d.fine >= d.top {
			t.Errorf("%g .. %g s at %g s: digits 1e%d to 1e%d, want the largest 1e%d", x.lo, x.hi, x.v, d.fine, d.top, x.top)
		}
	}
}
