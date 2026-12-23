// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"

	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// What the zoom has beside its bar and its overview (hd_plot.go): the head's
// words, and the mark on an edge.

// zoomWords appends what is zoomed: "Zoom 10× of 5.00 µs".
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-404
func (d *HD) zoomWords(b []byte) []byte {
	b = appendHDValue(append(b, "Zoom "...), &d.v.Factor, d.v.Factor.Digits)
	return appendHDValue(append(b, " of "...), &d.v.Time.Div, d.v.Time.Div.Digits)
}

// spans draws the marks that nobody can drag, between two places of a trace: a
// tick at each, a leader along time, and what is between them.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-411
func (d *HD) spans(on *hdPen, r image.Rectangle) {
	w := d.window()
	for i := range d.v.Marks {
		m := &d.v.Marks[i]
		if m.ID != "" || m.Axis != touchui.TimeAxis || m.From == m.To {
			continue
		}
		a, b := d.fr.TimeX(m.From[0], w), d.fr.TimeX(m.To[0], w)
		if a < r.Min.X || b >= r.Max.X || b <= a {
			continue
		}
		ya, yb := d.fr.LevelY(m.From[1]), d.fr.LevelY(m.To[1])
		const below, tick = 26, 5
		y := max(ya, yb) + below
		if y > d.fr.Plot.Max.Y-hdRulerH-tick-4 {
			y = min(ya, yb) - below
		}
		if y < r.Min.Y+tick+hdFlagL {
			continue
		}
		ink := d.c(hdFg)
		d.dashes(a, min(ya, y), a, max(ya, y), ink)
		d.dashes(b, min(yb, y), b, max(yb, y), ink)
		vline(d.sf, a, y-tick, y+tick, ink)
		vline(d.sf, b, y-tick, y+tick, ink)
		hline(d.sf, a, b, y, ink)
		l := d.look(hdNum12, ink)
		const most = 84
		word := d.width(hdSans10, m.Text)
		x := b + 8
		if x+word+6+most > r.Max.X-hdLevelL-8 {
			x = a - 8 - word - 6 - most
		}
		at := on.text(x, on.middle(hdSans10, y), word, hdSans10, d.c(hdDim), m.Text) + 6
		on.value(at, on.middle(hdNum12, y), most, &l, d.reading(&m.Value, most, &l))
	}
}
