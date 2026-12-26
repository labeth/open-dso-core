// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math"
	"strconv"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel"
)

// The measurements chosen for the picture (Readouts = On) stand in rows of
// their own beside Scope's standing readings, on the plot's side of them, and
// go where those go: over no trace, and where no row is free of one the plot
// gives its rows up. Vpp and frequency are the standing readings, so those two
// are not written twice; a channel that is off has none.

// chosenGap is the room between two chosen measurements in a row.
const chosenGap = 14

// chosenName is the name MEASURE has for parameter id, and its unit; "" for
// one the standing readings tell, or that there is not.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-217
func chosenName(id string) (name, unit string) {
	switch id {
	case "period":
		return "Period", "s"
	case "duty":
		return "Duty", "%"
	case "rise":
		return "Rise", "s"
	case "fall":
		return "Fall", "s"
	case "pwid":
		return "+Width", "s"
	case "nwid":
		return "−Width", "s"
	case "ampl":
		return "Vampl", "V"
	case "max":
		return "Vmax", "V"
	case "min":
		return "Vmin", "V"
	case "top":
		return "Vtop", "V"
	case "base":
		return "Vbase", "V"
	case "mean":
		return "Vmean", "V"
	case "rms":
		return "Vrms", "V"
	case "acrms":
		return "ACrms", "V"
	case "ovsh":
		return "Overshoot", "%"
	case "prsh":
		return "Preshoot", "%"
	}
	return "", ""
}

// chosenOf is item it ("1:rise") as a measurement of channel ch to write in the
// chosen rows; false for another channel's and for one that has no place there.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-217
func chosenOf(it string, ch int) (id, name, unit string, ok bool) {
	if len(it) < 3 || int(it[0]) != '1'+ch || it[1] != ':' {
		return "", "", "", false
	}
	id = it[2:]
	name, unit = chosenName(id)
	return id, name, unit, name != ""
}

// chosenFlow places the chosen measurements one after the other in rows w
// columns wide. Each has a cell as wide as its widest value: one that changes
// moves nothing beside it.
type chosenFlow struct {
	w, valW int
	n       int // the cells placed
	x, row  int
	ch      int
}

// newChosenFlow is an empty flow of rows w columns wide.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-332
func newChosenFlow(w int) chosenFlow {
	return chosenFlow{w: w, valW: max(UIWidth(">−8.88 mV", fSansB), UIWidth(chosenNoLevels, fSansB))}
}

// chosenNoLevels is the widest word in place of a value.
const chosenNoLevels = "— " + measure.WhyNoLevels

// next places the cell of a measurement of channel ch named name in row row:
// the channel's name at column chX (-1: it stands before the cell to the
// left), the measurement's at x.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-332
func (w *chosenFlow) next(ch int, name string) (row, chX, x int) {
	cell, chW := UIWidth(name, fSans)+5+w.valW, UIWidth(chanLongName(ch), fSansB)+8
	at, named, need := w.x, w.n == 0 || ch != w.ch, cell
	if w.n > 0 {
		at += chosenGap
	}
	if named {
		need += chW
	}
	if w.n > 0 && at+need > w.w { // a row begins with its channel
		w.row++
		at, named = 0, true
	}
	chX = -1
	if named {
		chX = at
		at += chW
	}
	w.n++
	w.ch, w.x = ch, at+cell
	return w.row, chX, at
}

// chosenRows is how many rows of w columns the chosen measurements take, 0
// when none is to be shown.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-332
func chosenRows(hud HUD, w int) int {
	if !hud.ShowMeas || len(hud.MeasItems) == 0 {
		return 0
	}
	flow := newChosenFlow(w)
	for ch := range hud.numChans() {
		if !hud.shown(ch) {
			continue
		}
		for _, it := range hud.MeasItems {
			if _, name, _, ok := chosenOf(it, ch); ok {
				flow.next(ch, name)
			}
		}
	}
	if flow.n == 0 {
		return 0
	}
	return flow.row + 1
}

// chosenRow is the top row of the chosen measurements' line i on the page.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-332
func chosenRow(hud HUD, g shellGeo, i int) int {
	if g.read == readTop {
		return readRow(hud, g) + shStatusH*(1+i)
	}
	return readRow(hud, g) - shStatusH*(g.chosen-i)
}

// drawChosen writes the chosen measurements, in the order chosen within each
// channel.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-217, REQ-DSO-311, REQ-DSO-332
func drawChosen(sf Canvas, f *sample.Frame, hud HUD, g shellGeo, over *overText) {
	const h = shStatusH - 1
	x0 := g.gx + readEnd
	flow := newChosenFlow(g.gw - 2*readEnd)
	var buf [48]byte
	for ch := range hud.numChans() {
		if !hud.shown(ch) {
			continue
		}
		col := readingColour(hud, ch)
		var m *measure.Result
		measured := false
		for _, it := range hud.MeasItems {
			id, name, unit, ok := chosenOf(it, ch)
			if !ok {
				continue
			}
			if !measured && hud.reads(f) { // else dashes, as the standing readings'
				if m = g.meas[ch]; m == nil {
					m = chanMeasure(f, hud, ch)
				}
			}
			measured = true
			row, chX, x := flow.next(ch, name)
			y0 := chosenRow(hud, g, row)
			y := textY(fSansB, y0, h)
			if chX >= 0 {
				uiTextOver(sf, over, x0+chX, y, chanLongName(ch), col, fSansB)
			}
			x = uiTextOver(sf, over, x0+x, textY(fSans, y0, h), name, col, fSans) + 5
			uiTextOver(sf, over, x, y, bstr(appendChosen(buf[:0], m, id, unit, chosenLeast(f, hud, ch, unit), chosenScale(hud, ch, unit))), col, fSansB)
		}
	}
}

// chosenScale is the scale a figure of channel ch in unit is read at: volts
// (at the tip) or seconds a division, 0 for the others.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
func chosenScale(hud HUD, ch int, unit string) float64 {
	switch unit {
	case "V":
		return hud.Ch[ch].VdivV * hal.ProbeFactor(hud.Ch[ch].Probe)
	case "s":
		return hud.TdivS
	}
	return 0
}

// chosenLeast is the least a figure in unit resolves, as MEASURE's: a 256th of
// a converter code, a millionth of a division of time.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
func chosenLeast(f *sample.Frame, hud HUD, ch int, unit string) float64 {
	switch unit {
	case "V":
		if f != nil {
			return chosenScale(hud, ch, unit) / codesPerDiv(f) / 256
		}
	case "s":
		return 1e-6 * hud.TdivS
	}
	return 1e-3
}

// appendChosen appends m's parameter id as MEASURE writes it: with the mark of
// a value that only bounds the signal's own, and a dash with the reason where
// the record does not tell it.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
func appendChosen(b []byte, m *measure.Result, id, unit string, least, scale float64) []byte {
	bound, why := m.BoundOf(id)
	v := m.Value(id)
	switch {
	case bound == measure.NoValue:
		return append(append(b, "— "...), why...)
	case why == measure.WhyTooFast:
		v = m.LimitS(id)
	}
	v = uimodel.Resolved(v, least)
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return append(b, "—"...)
	}
	b = append(b, bound.Mark()...)
	if unit == "%" {
		if v < 0 {
			b, v = append(b, "−"...), -v
		}
		return append(strconv.AppendFloat(b, v, 'f', 1, 64), '%')
	}
	if v == 0 {
		b = append(b, "0.00 "...)
		for _, p := range siPrefixes {
			if scale >= p.scale*0.9995 {
				b = append(b, p.p...)
				break
			}
		}
		return append(b, unit...)
	}
	return appendQ(b, v, unit, 3, false)
}
