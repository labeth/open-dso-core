// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"math"
	"strconv"

	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The keypad types a value exactly. It is a drawer like any other: its keys are
// rows of buttons, so touchui.TargetsOf has their places and a recogniser needs
// nothing new. Who opens it keeps an HDKeypad, gives every tap on "pick:N.M" to
// Press with the row's id, and fills the drawer with Fill.
//
// The unit keys are Enter: 2, ., 5, mV sets 2.5 mV. A number outside the limits
// is refused: it stays as typed, what is wrong stands above it, and the limits
// below it are in the error colour until the next key.

// HDKeypadRow begins the ids of the keypad's rows; HDKeypadDrawer is its drawer.
const (
	HDKeypadRow    = "hd.keypad"
	HDKeypadDrawer = "keypad"

	hdPadShow  = HDKeypadRow
	hdPad789   = HDKeypadRow + ".789"
	hdPad456   = HDKeypadRow + ".456"
	hdPad123   = HDKeypadRow + ".123"
	hdPad0     = HDKeypadRow + ".0"
	hdPadUnits = HDKeypadRow + ".unit"
	hdPadEdit  = HDKeypadRow + ".edit"
)

// The words of the two keys below the units, and the sign's.
const (
	hdPadDelete  = "Delete"
	hdPadDefault = "Default"
	hdPadSign    = "±"
	hdPadPoint   = "."
)

// hdPadMost is how many figures can be typed; hdPadSlack is the part of a limit
// by which a typed number may miss it: limits are worked out, 0.1 µs may be
// 1.0000000000000001e-07 s.
const (
	hdPadMost  = 9
	hdPadSlack = 1e-9
)

// hdPadUnit is a unit key: its word, and the power of ten it stands for.
type hdPadUnit struct {
	word string
	exp  int
}

// hdPadKeys are the unit keys by the value's unit. A unit that is not here has
// one key with its own name, a bare number one that says Enter.
var hdPadKeys = map[string][]hdPadUnit{
	"V":   {{"mV", -3}, {"V", 0}},
	"A":   {{"mA", -3}, {"A", 0}},
	"s":   {{"ns", -9}, {"µs", -6}, {"ms", -3}, {"s", 0}},
	"Hz":  {{"Hz", 0}, {"kHz", 3}, {"MHz", 6}},
	"b/s": {{"b/s", 0}, {"kb/s", 3}, {"Mb/s", 6}},
	"":    {{"Enter", 0}},
}

// HDKeypadOf is what a keypad types: the drawer's head, the value as it was,
// and what it may be. Default is nil where there is none.
type HDKeypadOf struct {
	Title, Badge, Colour string
	Was                  touchui.Value
	Min, Max             float64
	Default              *float64
}

// HDKeypad is a number being typed. Its zero value is not one: NewHDKeypad.
type HDKeypad struct {
	of      HDKeypadOf
	units   []hdPadUnit
	digits  string // the number typed, without its sign
	neg     bool
	typed   string // both, as shown
	limits  [1]string
	refused string
	names   [][]string // the options of its rows, made once
}

// NewHDKeypad opens a keypad with nothing typed.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-409
func NewHDKeypad(of HDKeypadOf) *HDKeypad {
	k := &HDKeypad{of: of, units: hdPadKeys[of.Was.Unit]}
	if k.units == nil {
		k.units = []hdPadUnit{{of.Was.Unit, 0}}
	}
	lim := func(x float64) string {
		return HDValueText(&touchui.Value{V: x, Unit: of.Was.Unit, Digits: hdLimitDigits(x)})
	}
	k.limits[0] = lim(of.Min) + " to " + lim(of.Max)
	units := make([]string, len(k.units))
	for i, u := range k.units {
		units[i] = u.word
	}
	sign, def := "", ""
	if of.Min < 0 {
		sign = hdPadSign
	}
	if of.Default != nil {
		def = hdPadDefault
	}
	k.names = [][]string{
		k.limits[:],
		{"7", "8", "9"},
		{"4", "5", "6"},
		{"1", "2", "3"},
		{hdPadPoint, "0", sign},
		units,
		{hdPadDelete, def},
	}
	return k
}

// hdLimitDigits is how many figures a limit needs to be told exactly, up to
// six: 10 s, not 10.0 s.
// TRLC-LINKS: REQ-DSO-403
func hdLimitDigits(x float64) int {
	m := hdMake(math.Abs(x), 6)
	n := m.n
	for n > 1 && m.figures[n-1] == '0' {
		n--
	}
	for m.exp >= 0 && n <= m.exp%3 { // the whole figures before the prefix: 250 µs
		n++
	}
	if m.exp < 0 {
		n = max(n, m.exp-3*floorDiv(m.exp, 3)+1)
	}
	return n
}

// Press is a tap on button option, from 0, of the keypad's row. done says that
// v is typed, in the value's own unit and within its limits.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-409
func (k *HDKeypad) Press(row string, option int) (v float64, done bool) {
	i := hdPadRowAt(row)
	if i <= 0 || option < 0 || option >= len(k.names[i]) || k.names[i][option] == "" {
		return 0, false
	}
	k.refused = ""
	switch key := k.names[i][option]; row {
	case hdPadUnits:
		return k.enter(k.units[option].exp)
	case hdPadEdit:
		if key == hdPadDefault {
			return *k.of.Default, true
		}
		if k.digits != "" {
			k.digits = k.digits[:len(k.digits)-1]
		} else {
			k.neg = false
		}
	default:
		k.key(key)
	}
	k.typed = k.digits
	if k.neg {
		k.typed = "−" + k.digits
	}
	return 0, false
}

// key types a figure, the point or the sign.
// TRLC-LINKS: REQ-DSO-409
func (k *HDKeypad) key(key string) {
	figures, point := 0, false
	for _, r := range k.digits {
		if r == '.' {
			point = true
		} else {
			figures++
		}
	}
	switch {
	case key == hdPadSign:
		k.neg = !k.neg
	case key == hdPadPoint:
		switch {
		case point:
			k.refused = "It has a point"
		case k.digits == "":
			k.digits = "0."
		default:
			k.digits += key
		}
	case k.digits == "0":
		k.digits = key
	case figures == hdPadMost:
		k.refused = "9 figures at most"
	default:
		k.digits += key
	}
}

// enter ends the number with a unit of 10^exp.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-409
func (k *HDKeypad) enter(exp int) (v float64, done bool) {
	if k.digits == "" {
		k.refused = "Type a number first"
		return 0, false
	}
	b := append(make([]byte, 0, 24), k.digits...)
	v, err := strconv.ParseFloat(string(strconv.AppendInt(append(b, 'e'), int64(exp), 10)), 64)
	if err != nil {
		k.refused = "Type a number first"
		return 0, false
	}
	if k.neg && v != 0 {
		v = -v
	}
	switch {
	case v < k.of.Min-math.Abs(k.of.Min)*hdPadSlack:
		k.refused = "Too small"
		return 0, false
	case v > k.of.Max+math.Abs(k.of.Max)*hdPadSlack:
		k.refused = "Too large"
		return 0, false
	}
	return min(max(v, k.of.Min), k.of.Max), true
}

// Fill makes d the keypad's drawer. It keeps d's rows and allocates nothing
// once they are there.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func (k *HDKeypad) Fill(d *touchui.Drawer) {
	rows := d.Rows[:0]
	for i, row := range hdPadRows {
		rows = append(rows, touchui.Control{Row: row, Kind: touchui.Action, Options: k.names[i]})
	}
	show := &rows[0]
	show.Kind, show.Label, show.Value, show.Off = touchui.Text, k.typed, k.of.Was, k.refused
	*d = touchui.Drawer{
		ID: HDKeypadDrawer, Title: k.of.Title, Badge: k.of.Badge, Colour: k.of.Colour, Sub: true, Page: 1, Pages: 1, Rows: rows,
	}
}

// hdPadRows are the keypad's rows from the top.
var hdPadRows = [touchui.DrawerRows]string{hdPadShow, hdPad789, hdPad456, hdPad123, hdPad0, hdPadUnits, hdPadEdit}

// hdPadRowAt is a row's place in the keypad, -1 none.
// TRLC-LINKS: REQ-DSO-409
func hdPadRowAt(row string) int {
	for i := range hdPadRows {
		if hdPadRows[i] == row {
			return i
		}
	}
	return -1
}

// ---- the drawing ----

// keypadRow draws one row of the keypad.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-409
func (d *HD) keypadRow(w *hdDrawerRow) {
	if w.ct.Row == hdPadShow {
		d.keypadShow(w)
		return
	}
	n := min(len(w.ct.Options), touchui.MostPicks)
	var l hdWordLook
	if n > 0 {
		l = d.wordLook(w.ct.Options[:n], (w.x1-w.x0)/n-10, 1)
	}
	for k := range n {
		x0, x1 := w.column(k, n)
		b := image.Rect(x0, w.y+2, x1, w.y+touchui.DrawerRowH-2)
		s, ink := w.ct.Options[k], d.c(hdFg)
		x, y := (b.Min.X+b.Max.X)/2, (b.Min.Y+b.Max.Y)/2
		hdSeen("button", b.Min.X, b.Min.Y, b.Dx(), b.Dy())
		switch {
		case s == "": // it cannot be used here: the sign of a scale
			d.boxed(b, d.c(hdHair))
			s, ink = hdPadSign, d.c(hdOffInk)
			if w.ct.Row == hdPadEdit {
				s = hdPadDefault
			}
		case w.ct.Row == hdPadEdit:
			d.boxed(b, d.c(hdHair))
		default:
			d.rect(b, d.c(hdAction))
		}
		switch w.ct.Row {
		case hdPadUnits: // the keys that end it
			d.boxed(b, d.c(hdChosen))
			d.boxed(b.Inset(1), d.c(hdChosen))
			l.write(x, y, b.Dx()-6, ink, s)
		case hdPadEdit:
			if s == hdPadDelete {
				d.icon("delete", x-hdIconW/2, y-8, ink)
				continue
			}
			l.write(x, y, b.Dx()-6, ink, s)
		default:
			d.mid(x, d.middle(hdNum18, y), b.Dx()-4, hdNum18, ink, s)
		}
	}
}

// keypadShow draws what is typed between what it was and what it may be.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-409
func (d *HD) keypadShow(w *hdDrawerRow) {
	const in = 6
	ct := w.ct
	b := image.Rect(w.x0, w.y, w.x1, w.y+touchui.DrawerRowH-1)
	d.rect(b, d.c(hdPlotBg))
	hdSeen("display", b.Min.X, b.Min.Y, b.Dx(), b.Dy())
	x, room := w.x0+in, w.x1-w.x0-2*in
	limits := w.dim
	if ct.Off != "" {
		limits = d.c(hdErrText)
		d.oneLine(x, w.y+10, room, hdSans10B, limits, ct.Off)
	} else {
		t := append(d.buf[:0], "Was "...)
		d.oneLine(x, w.y+10, room, hdSans10, w.dim, bstr(appendHDValue(t, &ct.Value, max(ct.Value.Digits, 1))))
	}
	end := x
	if ct.Label != "" {
		end = d.text(x, d.middle(hdNum18, w.y+30), room-4, hdNum18, d.c(hdFg), ct.Label)
	}
	fillRect(d.sf, end+2, w.y+21, 2, 18, d.c(hdFg))
	hdSeen("cursor", end+2, w.y+21, 2, 18)
	if len(ct.Options) > 0 {
		d.oneLine(x, w.y+49, room, hdSans10, limits, ct.Options[0])
	}
}
