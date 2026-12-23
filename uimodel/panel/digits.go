// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"strconv"

	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// Editing a number digit by digit (REQ-DSO-212): one digit of the value is
// selected, Adjust turns it (carrying as a counter does), the Adjust push
// goes on to the next finer one and round to the largest, Position and
// F2/F3 move along the digits. So any value is set exactly, beside the
// steps Down/Up and Position take while the row is not edited.

// digitEdit is the number under edit.
type digitEdit struct {
	on   bool
	at   int     // the selected digit's power of ten, in the row's unit
	v    float64 // the value asked for, not what the instrument quantised it to
	got  float64 // the row's value once v was set: another one came from elsewhere
	top  int     // the largest digit offered
	fine int     // the finest
}

// digitsShown is how many digits below the leading one an edit offers.
const digitsShown = 3

// byDigits reports a number row edited digit by digit: not one whose values
// are a ladder's (V/div, Time/div) or are written another way (hex).
// TRLC-LINKS: REQ-DSO-212
func (r *row) byDigits() bool { return r.kind == wsview.Number && !r.whole }

// finestDigit is the power of ten of the finest digit row r takes.
// TRLC-LINKS: REQ-DSO-212
func (r *row) finestDigit(s *sv) int {
	switch st := r.step(s); {
	case r.unitFor(s) == "s" && st < 0.01:
		return -10
	case r.unitFor(s) == "s":
		return -3
	case st > 0 && st < 1:
		return floorLog10(st) - 1
	}
	return 0
}

// newDigits starts the edit of row r at value v, on the digit after the
// leading one (a value of 0: on a digit the row's steps are made of).
// TRLC-LINKS: REQ-DSO-212
func newDigits(s *sv, r *row, v float64) digitEdit {
	d := digitEdit{on: true, v: v, got: v}
	finest := r.finestDigit(s)
	_, hi := r.lim(s)
	lead := finest + digitsShown
	if a := math.Abs(v); a > 0 {
		lead = floorLog10(a * (1 + 1e-9))
	} else if st := r.step(s); st > 0 {
		lead = floorLog10(st) + 1
	} else if l := r.ladder; l != nil && len(l(s)) > 1 { // the first step off 0
		lead = floorLog10(l(s)[1]*(1+1e-9)) + 1
	}
	d.top = max(finest, min(lead+1, floorLog10(max(math.Abs(hi), 1e-12)*(1+1e-9))))
	d.fine = min(max(finest, lead-digitsShown), d.top)
	d.at = clampInt(lead-1, d.fine, d.top)
	return d
}

// text is the value with every digit from the largest needed to the finest
// offered, and the index in it of the selected one's byte.
// TRLC-LINKS: REQ-DSO-212
func (d digitEdit) text(s *sv, r *row) (string, int) {
	unit := r.unitFor(s)
	fine := d.fine
	lead := max(d.at, fine)
	if a := math.Abs(d.v); a > 0 {
		lead = max(lead, floorLog10(a*(1+1e-9)))
	}
	exp, pre := 0, ""
	switch unit { // the units that take an SI prefix
	case "s", "V", "Hz", "b/s":
		exp = 3 * floorDiv(lead, 3)
		for _, p := range siSteps {
			if math.Abs(p.scale/pow10(exp)-1) < 1e-6 {
				pre = p.pre
			}
		}
		if pre == "u" && s.frame {
			pre = "µ"
		}
	}
	fine = min(fine, exp)
	dec := exp - fine
	n := strconv.FormatFloat(math.Abs(d.v)/pow10(exp), 'f', dec, 64)
	whole := len(n)
	if dec > 0 {
		whole -= dec + 1
	}
	for ; whole < lead-exp+1; whole++ { // a digit above the leading one: a zero to turn
		n = "0" + n
	}
	i := whole - 1 - (d.at - exp)
	if d.at < exp { // past the point
		i++
	}
	if d.v < 0 && math.Abs(d.v) >= pow10(fine)/2 {
		sign := choose(s.frame, "−", "-")
		n, i = sign+n, i+len(sign)
	}
	if unit != "" {
		n += choose(s.frame && unit != "%", " ", "") + pre + unit
	}
	return n, i
}

// digitText names the digit of power of ten at of row r: "100 mV".
// TRLC-LINKS: REQ-DSO-212
func digitText(s *sv, r *row, at int) string {
	u := r.unitFor(s)
	switch u {
	case "s", "V", "Hz", "b/s":
		return si(pow10(at), u)
	}
	return strconv.FormatFloat(pow10(at), 'f', max(0, -at), 64) + u
}

// pow10 is 10^n.
// TRLC-LINKS: REQ-DSO-212
func pow10(n int) float64 { return math.Pow(10, float64(n)) }

// floorDiv is a/b rounded down (b > 0).
// TRLC-LINKS: REQ-DSO-212
func floorDiv(a, b int) int {
	q := a / b
	if a%b < 0 {
		q--
	}
	return q
}

// digitsNow is the number under edit, taken again from the row when its
// value was changed from elsewhere (its own knob, a page).
// TRLC-LINKS: REQ-DSO-212
func digitsNow(s *sv, r *row) digitEdit {
	d := s.ui.digits
	if !d.on {
		return d
	}
	if v := r.val(s); math.Abs(v-d.got) > 1e-9*math.Max(math.Abs(v), math.Abs(d.got)) {
		at := d.at
		d = newDigits(s, r, v)
		d.at = clampInt(at, d.fine, d.top)
	}
	return d
}

// digitTurn is Adjust on the digit: the value n of it on, stopping at the
// row's range with a notice.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) digitTurn(s *sv, r *row, n int) error {
	d := digitsNow(s, r)
	lo, hi := r.lim(s)
	v := math.Round(d.v/pow10(d.fine))*pow10(d.fine) + float64(n)*pow10(d.at)
	if x, err := strconv.ParseFloat(strconv.FormatFloat(v, 'g', 12, 64), 64); err == nil {
		v = x // 200 µs, not 199.99999999999998
	}
	if math.Abs(v) < pow10(d.fine)/2 {
		v = 0
	}
	var err error
	if v < lo || v > hi {
		v = clampF(v, lo, hi)
		c.toast(r.label+": "+choose(v == lo, "the least", "the most")+" is "+r.format(s, v), noticeFor)
	}
	if v != d.v {
		err = r.setNumber(c, s, v)
	}
	if err == nil {
		d.v = v
	}
	d.got = r.val(c.snap())
	if math.Abs(v) >= pow10(d.top) {
		d.top = floorLog10(math.Abs(v) * (1 + 1e-9))
	}
	c.mu.Lock()
	c.ui.digits = d
	c.mu.Unlock()
	return err
}

// digitMove selects another digit: n finer (or larger, below 0); wrap goes
// from the finest round to the largest.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) digitMove(n int, wrap bool) {
	s := c.snap()
	d := digitsNow(s, curRow(&s.ui))
	if d.top == d.fine {
		c.toast("This number has one digit. F5: done", noticeFor)
		return
	}
	at := d.at - n
	if at < d.fine && wrap {
		at = d.top
	}
	d.at = clampInt(at, d.fine, d.top)
	c.mu.Lock()
	c.ui.digits = d
	c.mu.Unlock()
}

// levelStep is one Level knob detent at the source's V/div (tip volts): a
// 1-2-5 step of at most a twentieth of a division, 0 where the board's level
// grid is too coarse for it (then a detent is one step of the grid).
// TRLC-LINKS: REQ-DSO-213
func levelStep(vdivTip, grid float64) float64 {
	if !(vdivTip > 0) {
		return 0
	}
	t := vdivTip / 20 * (1 + 1e-9)
	p := pow10(floorLog10(t))
	step := p
	for _, k := range []float64{2, 5} {
		if k*p <= t {
			step = k * p
		}
	}
	if step < 2*grid {
		return 0
	}
	return step
}

// levelDetents is the level n detents on from v: on round multiples of
// step, the first detent going to the next one from a level between two.
// TRLC-LINKS: REQ-DSO-213
func levelDetents(v, step, grid float64, n int) float64 {
	const near = 0.6 // of a grid step: a round level read back quantised is that level
	if n > 0 {
		return (math.Floor((v+near*grid)/step) + float64(n)) * step
	}
	return (math.Ceil((v-near*grid)/step) + float64(n)) * step
}
