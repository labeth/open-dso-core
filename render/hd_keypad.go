// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The keypad types a value exactly. It is a drawer like any other: its keys are
// rows of buttons, so touchui.TargetsOf has their places and a recogniser needs
// nothing new. Who opens it keeps an HDKeypad, gives every tap on "pick:N.M" to
// Press with the row's id, and fills the drawer with Fill. Press makes another
// keypad, so that one goroutine can type while another draws.
//
// The unit keys are Enter: 2, ., 5, mV sets 2.5 mV. A number outside the limits
// is refused: it stays as typed, what is wrong stands above it, and the limits
// below it are in the error colour until the next key.
//
// The hex keypad types an address, or the bytes that a trigger waits for, in
// pairs: "?" is any figure, Set ends it.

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
	hdPadCDEF  = HDKeypadRow + ".cdef"
	hdPad89AB  = HDKeypadRow + ".89ab"
	hdPad4567  = HDKeypadRow + ".4567"
	hdPad0123  = HDKeypadRow + ".0123"
)

// The words of the two keys below the units, and the sign's.
const (
	hdPadDelete  = "Delete"
	HDPadDefault = "Default"
	hdPadSet     = "Set"
	hdPadSign    = "±"
	hdPadPoint   = "."
	hdPadAnyFig  = "?"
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
	"V":     {{"mV", -3}, {"V", 0}},
	"A":     {{"mA", -3}, {"A", 0}},
	"s":     {{"ns", -9}, {"µs", -6}, {"ms", -3}, {"s", 0}},
	"Hz":    {{"Hz", 0}, {"kHz", 3}, {"MHz", 6}},
	"bit/s": {{"bit/s", 0}, {"kbit/s", 3}, {"Mbit/s", 6}},
	"":      {{"Enter", 0}},
}

// HDKeypadOf is what a keypad types: the drawer's head, the value as it was,
// and what it may be. Default is the word of the key that goes back to the
// row's own value, "" where there is none.
//
// Hex over 0 is a hex keypad of so many figures: a number, or with Bytes the
// bytes to match. Text is then the value as it was.
type HDKeypadOf struct {
	Title, Badge, Colour string
	Was                  touchui.Value
	Min, Max             float64
	Default              string
	Hex                  int
	Bytes                bool
	Text                 string
}

// HDTyped is what a key ended: with Done V is typed, in the value's own unit
// and within its limits, or for bytes Text; with Default the row's own value is
// asked for.
type HDTyped struct {
	Done, Default bool
	V             float64
	Text          string
}

// HDKeypad is a number being typed. Its zero value is not one: NewHDKeypad.
type HDKeypad struct {
	of      HDKeypadOf
	units   []hdPadUnit
	digits  string // the number typed, without its sign
	neg     bool
	typed   string // both, as shown
	refused string
	rows    *[touchui.DrawerRows]string
	names   [][]string // the options of its rows, made once
}

// NewHDKeypad opens a keypad with nothing typed.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-409
func NewHDKeypad(of HDKeypadOf) *HDKeypad {
	k := &HDKeypad{of: of, rows: &hdPadRows, units: hdPadKeys[of.Was.Unit]}
	if of.Hex > 0 {
		k.rows = &hdHexRows
		wild, limits := "", "0 to "+hdHexText(of.Max, of.Hex)
		if of.Bytes {
			wild, limits = hdPadAnyFig, "? is any figure"
		}
		k.names = [][]string{
			{limits},
			{"C", "D", "E", "F"},
			{"8", "9", "A", "B"},
			{"4", "5", "6", "7"},
			{"0", "1", "2", "3"},
			{wild, hdPadDelete},
			{of.Default, hdPadSet},
		}
		return k
	}
	if k.units == nil {
		k.units = []hdPadUnit{{of.Was.Unit, 0}}
	}
	lim := func(x float64) string {
		return HDValueText(&touchui.Value{V: x, Unit: of.Was.Unit, Digits: hdLimitDigits(x)})
	}
	units := make([]string, len(k.units))
	for i, u := range k.units {
		units[i] = u.word
	}
	sign := ""
	if of.Min < 0 {
		sign = hdPadSign
	}
	k.names = [][]string{
		{lim(of.Min) + " to " + lim(of.Max)},
		{"7", "8", "9"},
		{"4", "5", "6"},
		{"1", "2", "3"},
		{hdPadPoint, "0", sign},
		units,
		{hdPadDelete, of.Default},
	}
	return k
}

// hdHexText is x as n hex figures or more.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-409
func hdHexText(x float64, n int) string {
	t := strings.ToUpper(strconv.FormatInt(int64(x), 16))
	return "0x" + strings.Repeat("0", max(n-len(t), 0)) + t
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

// Press is a tap on button option, from 0, of the keypad's row: the keypad after
// it, and what it ended.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-409
func (k *HDKeypad) Press(row string, option int) (*HDKeypad, HDTyped) {
	i := slices.Index(k.rows[:], row)
	if i <= 0 || option < 0 || option >= len(k.names[i]) || k.names[i][option] == "" {
		return k, HDTyped{}
	}
	key, n := k.names[i][option], *k
	k = &n
	k.refused = ""
	switch {
	case row == hdPadUnits:
		return k, k.enter(k.units[option].exp)
	case row == hdPadEdit && k.of.Hex > 0 && key == hdPadSet:
		return k, k.set()
	case row == hdPadEdit && key != hdPadDelete:
		return k, HDTyped{Default: true}
	case key == hdPadDelete:
		if k.digits != "" {
			k.digits = k.digits[:len(k.digits)-1]
		} else {
			k.neg = false
		}
	case k.of.Hex == 0:
		k.key(key)
	case len(k.digits) >= k.of.Hex:
		k.refused = strconv.Itoa(k.of.Hex) + " figures at most"
	default:
		k.digits += key
	}
	k.typed = k.digits
	switch {
	case k.of.Bytes:
		k.typed = hdPairs(k.digits)
	case k.neg:
		k.typed = "−" + k.digits
	}
	return k, HDTyped{}
}

// hdPairs is a row of hex figures as bytes: "55A" is "55 A".
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-409
func hdPairs(t string) string {
	b := make([]byte, 0, 3*len(t)/2+1)
	for i := range len(t) {
		if i > 0 && i%2 == 0 {
			b = append(b, ' ')
		}
		b = append(b, t[i])
	}
	return string(b)
}

// set ends a hex number, or the bytes.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-409
func (k *HDKeypad) set() HDTyped {
	switch {
	case k.digits == "":
		k.refused = "Type a figure first"
	case k.of.Bytes && len(k.digits)%2 != 0:
		k.refused = "A byte has two figures"
	case k.of.Bytes:
		return HDTyped{Done: true, Text: k.typed}
	default:
		v, err := strconv.ParseUint(k.digits, 16, 32)
		if err == nil && float64(v) >= k.of.Min && float64(v) <= k.of.Max {
			return HDTyped{Done: true, V: float64(v)}
		}
		k.refused = "Too large"
	}
	return HDTyped{}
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
func (k *HDKeypad) enter(exp int) HDTyped {
	if k.digits == "" {
		k.refused = "Type a number first"
		return HDTyped{}
	}
	b := append(make([]byte, 0, 24), k.digits...)
	v, err := strconv.ParseFloat(string(strconv.AppendInt(append(b, 'e'), int64(exp), 10)), 64)
	if err != nil {
		k.refused = "Type a number first"
		return HDTyped{}
	}
	if k.neg && v != 0 {
		v = -v
	}
	switch {
	case v < k.of.Min-math.Abs(k.of.Min)*hdPadSlack:
		k.refused = "Too small"
		return HDTyped{}
	case v > k.of.Max+math.Abs(k.of.Max)*hdPadSlack:
		k.refused = "Too large"
		return HDTyped{}
	}
	return HDTyped{Done: true, V: min(max(v, k.of.Min), k.of.Max)}
}

// Fill makes d the keypad's drawer. It keeps d's rows and allocates nothing
// once they are there.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func (k *HDKeypad) Fill(d *touchui.Drawer) {
	rows := d.Rows[:0]
	for i, row := range k.rows {
		rows = append(rows, touchui.Control{Row: row, Kind: touchui.Action, Options: k.names[i], Px: hdPadRowH})
	}
	show := &rows[0]
	show.Kind, show.Label, show.Value, show.Off = touchui.Text, k.typed, k.of.Was, k.refused
	show.Px = hdPadShowH
	show.Value.Why = k.of.Text // a value that no number says
	*d = touchui.Drawer{
		ID: HDKeypadDrawer, Title: k.of.Title, Badge: k.of.Badge, Colour: k.of.Colour, Sub: true, Page: 1, Pages: 1, Rows: rows,
	}
}

// The keypad's rows give up two pixels each for what is typed: a drawer's seven
// rows together.
const (
	hdPadRowH  = touchui.DrawerRowH - 2
	hdPadShowH = touchui.DrawerRowH + 6*2
)

// hdPadRows are the keypad's rows from the top.
var hdPadRows = [touchui.DrawerRows]string{hdPadShow, hdPad789, hdPad456, hdPad123, hdPad0, hdPadUnits, hdPadEdit}

// hdHexRows are the hex keypad's.
var hdHexRows = [touchui.DrawerRows]string{hdPadShow, hdPadCDEF, hdPad89AB, hdPad4567, hdPad0123, HDKeypadRow + ".any", hdPadEdit}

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
		box, _ := touchui.ButtonAt(w.b, w.ct, 0)
		l = d.wordLook(w.ct.Options[:n], box.Dx()-6, 1)
	}
	for k := range n {
		b, _ := touchui.ButtonAt(w.b, w.ct, k)
		s, ink := w.ct.Options[k], d.c(hdFg)
		x, y := (b.Min.X+b.Max.X)/2, (b.Min.Y+b.Max.Y)/2
		hdSeen("button", b.Min.X, b.Min.Y, b.Dx(), b.Dy())
		switch {
		case s == "": // it cannot be used here: the sign of a scale
			d.boxed(b, d.c(hdHair))
			ink = d.c(hdOffInk)
			switch w.ct.Row {
			case hdPadEdit:
				s = HDPadDefault
			case hdPad0:
				s = hdPadSign
			default:
				s = hdPadAnyFig
			}
		case w.ct.Row == hdPadEdit && s != hdPadSet, s == hdPadDelete:
			d.boxed(b, d.c(hdHair))
		default:
			d.rect(b, d.c(hdAction))
		}
		switch {
		case s == hdPadDelete:
			d.icon("delete", x-hdIconW/2, y-8, ink)
		case w.ct.Row == hdPadUnits, s == hdPadSet: // the keys that end it
			d.boxed(b, d.c(hdChosen))
			d.boxed(b.Inset(1), d.c(hdChosen))
			if f := hdSans14B; d.width(f, s) <= b.Dx()-8 { // the last thing that is pressed: large
				d.mid(x, d.middle(f, y), b.Dx()-6, f, ink, s)
				continue
			}
			if f := hdSans12B; d.width(f, s) <= b.Dx()-8 {
				d.mid(x, d.middle(f, y), b.Dx()-6, f, ink, s)
				continue
			}
			l.write(x, y, b.Dx()-6, ink, s)
		case w.ct.Row == hdPadEdit:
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
	b := image.Rect(w.x0, w.y, w.x1, w.b.Max.Y-1)
	d.rect(b, d.c(hdPlotBg))
	hdSeen("display", b.Min.X, b.Min.Y, b.Dx(), b.Dy())
	x, room := w.x0+in, w.x1-w.x0-2*in
	limits := w.dim
	if ct.Off != "" {
		limits = d.c(hdErrText)
		d.oneLine(x, w.y+10, room, hdSans10B, limits, ct.Off)
	} else {
		t := append(d.buf[:0], "Was "...)
		if ct.Value.Why != "" {
			t = append(t, ct.Value.Why...)
		} else {
			t = appendHDValue(t, &ct.Value, max(ct.Value.Digits, 1))
		}
		d.oneLine(x, w.y+10, room, hdSans10, w.dim, bstr(t))
	}
	end := x
	if ct.Label != "" {
		p, f := d.hdPen, hdNum18
		for _, f = range [4]hdFace{hdNum18, hdNum14, hdNum12, hdSans10} { // eight bytes are long
			if p.width(f, ct.Label) <= room-4 {
				break
			}
		}
		if f == hdSans10 {
			p.words = &hdWordFaces[hdCondensed]
		}
		end = p.text(x, p.middle(f, w.y+36), room-4, f, d.c(hdFg), ct.Label)
	}
	fillRect(d.sf, end+2, w.y+27, 2, 18, d.c(hdFg))
	hdSeen("cursor", end+2, w.y+27, 2, 18)
	if len(ct.Options) > 0 {
		d.oneLine(x, w.b.Max.Y-13, room, hdSans10, limits, ct.Options[0])
	}
}
