// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"strings"

	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/uimodel/touchui"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The keypad: a tap on a number in a drawer opens it, with the head of that
// drawer, and its unit keys set the number. Its arrow leaves the number as it
// was; both ways lead back to the drawer, with the number on Adjust.

// hdPadDef is the drawer of the keypad. It is not one of hdDrawerDefs: nothing
// but a number opens it.
var hdPadDef = hdDrawerDef{id: render.HDKeypadDrawer, sub: true, pages: []string{""}}

// hdHexFigures are the rows that are typed as hex figures, and how many.
var hdHexFigures = map[string]int{rowI2CAddr: 2, rowLayerAddr: 2, "bus.stream_value": 5}

// hdMatchFigures is how many figures of a match can be typed: eight bytes.
const hdMatchFigures = 16

// typedIn is the unit and the range that row r is typed in, and what turns such
// a number into the row's own: the delay is typed as it is shown, in seconds.
// So is the place of the zoom's window. The range is empty while the scope has no time/div.
// TRLC-LINKS: REQ-DSO-409, REQ-DSO-418
func (r *row) typedIn(s *sv, recordS float64) (unit string, lo, hi float64, toRow func(float64) float64) {
	lo, hi = r.lim(s)
	switch r.id {
	case hdRowTrigPos:
	case hdRowZoomPos:
		return hdUnitS, lo / 100 * recordS, hi / 100 * recordS, func(v float64) float64 { return 100 * v / recordS }
	default:
		return r.unitFor(s), lo, hi, func(v float64) float64 { return v }
	}
	screen := 10 * s.st.TdivSet()
	return hdUnitS, (.5 - hi/100) * screen, (.5 - lo/100) * screen, func(v float64) float64 { return 100 * (.5 - v/screen) }
}

// openPad opens the keypad on the number of row r, which control ct shows.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-409
func (h *HD) openPad(r *row, ct *touchui.Control) {
	of := render.HDKeypadOf{Was: ct.Value, Hex: hdHexFigures[r.id]}
	unit := ""
	h.with(func(f *hdFill) { unit, of.Min, of.Max, _ = r.typedIn(f.s, f.recordS()) })
	if ct.Value.Unit != unit || !(of.Max > of.Min) { // shown as another number than the row's
		h.give(ct.Row, ct.Label)
		return
	}
	if r.def != nil {
		of.Default = render.HDPadDefault
	}
	if of.Hex > 0 && of.Min < 0 {
		of.Min, of.Default = 0, "Any"
	}
	if len(ct.Options) > 0 {
		of.Text = ct.Options[0]
	}
	if r.id == rowCursA || r.id == rowCursB {
		h.chooseCursor(b2ic(r.id == rowCursB))
	}
	h.showPad(r, ct.Label, of)
}

// openBytes opens the keypad on the bytes that the bus trigger waits for.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-409
func (h *HD) openBytes(r *row) {
	if r == nil || r.kind != wsview.Bytes {
		return
	}
	of := render.HDKeypadOf{Hex: hdMatchFigures, Bytes: true, Default: "Any byte"}
	h.with(func(f *hdFill) { of.Text = f.matchWord() })
	h.showPad(r, "Bytes to match", of)
}

// showPad puts the keypad on the screen, over the open drawer.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-409
func (h *HD) showPad(r *row, title string, of render.HDKeypadOf) {
	d := &h.look().Drawer
	of.Title, of.Badge, of.Colour = title, d.Badge, d.Colour
	h.into(render.HDKeypadDrawer)
	h.u.Pad, h.padRow = render.NewHDKeypad(of), r
}

// typeKey is a tap on button k of the keypad's row.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407, REQ-DSO-409
func (h *HD) typeKey(row string, k int) {
	if h.u.Pad == nil {
		return
	}
	for i := range h.v.Drawer.Rows {
		if ct := &h.v.Drawer.Rows[i]; ct.Row == row && k < len(ct.Options) && ct.Options[k] == "" {
			h.refuse(hdRowName(h.padRow.id), choose(strings.HasSuffix(row, ".0"), "Has no sign", "This key is not for it"))
			return
		}
	}
	pad, typed := h.u.Pad.Press(row, k)
	h.u.Pad = pad
	r := h.padRow
	if !typed.Done && !typed.Default {
		return
	}
	h.closeDrawer()
	why := ""
	var toRow func(float64) float64
	h.with(func(f *hdFill) {
		if why = f.whyOff(r); r.kind == wsview.Number {
			_, _, _, toRow = r.typedIn(f.s, f.recordS())
		}
	})
	if why != "" { // the scope changed while it was typed
		h.refuse(hdRowName(r.id), why)
		return
	}
	x := hdChange{name: hdRowName(r.id), row: r}
	switch {
	case typed.Default:
		x.run = func() error { return r.def(h.c) }
	case r.kind == wsview.Bytes:
		x.run = func() error { return h.c.setMatchTokens(strings.Fields(typed.Text)) }
	default:
		x.run = func() error { return r.setN(h.c, toRow(typed.V)) }
	}
	h.change(x)
	if typed.Default || r.kind == wsview.Bytes {
		return
	}
	set, unit := math.NaN(), ""
	h.with(func(f *hdFill) { v := f.setting(r); set, unit = v.V, v.Unit })
	if math.Abs(set-typed.V) > hdPadNear*math.Abs(typed.V) && h.u.notice.kind == HDChange { // the scope has steps, and took the nearest
		h.say(HDChange, x.name, join(qty(set, unit, hdDigitsSet), " is the step nearest to ", qty(typed.V, unit, hdDigitsSet)))
	}
}

// hdPadNear is how far from the typed number the one that was set may be, as a
// part of it, before the notice says that it is another.
const hdPadNear = .02
