// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The zoom's mark on an edge: from 10 % to 90 % of the swing, and the time
// between. It stands there when the selected channel's cell has the rise or the
// fall, and tells of the edge it stands on: the cell tells of the record's
// first.

// hdEdgeID is the mark's value.
const hdEdgeID = "zoom.edge"

// hdEdge is an edge of a trace: the samples and the codes where it passes 10 %
// and 90 % of the swing, the first of them first.
type hdEdge struct {
	ok     bool
	rising bool
	at     [2]float64
	code   [2]float64
}

// hdEdgeSeen is the edge found last, and in what.
type hdEdgeSeen struct {
	key  hdChanKey
	ch   int
	a, b int
	edge hdEdge
}

// edgeMark fills the mark on the edge nearest to the middle of the zoom.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-404
func (h *hdFill) edgeMark() {
	v, ch := h.v, h.v.Selected
	if !v.State.Zoom || v.State.Focus || v.State.Print || h.f == nil || ch >= h.s.nch || !v.State.On[ch] || h.s.cpl[ch] == dsp.CoupleGND {
		return
	}
	rise, fall := false, false
	for i := range v.Channels[ch].Readings {
		if r := &v.Channels[ch].Readings[i]; r.Why == "" {
			rise = rise || strings.HasSuffix(r.ID, ".rise")
			fall = fall || strings.HasSuffix(r.ID, ".fall")
		}
	}
	if !rise && !fall {
		return
	}
	d := h.channel(ch)
	n := h.g.valid
	sig := h.f.Codes8(ch)
	if !d.ok || d.partial || d.clipped || n <= 0 || len(sig) < n || !(h.g.sampleS > 0) {
		return
	}
	a, b := clampInt(int(v.Zoomed[0]*float64(n)), 0, n), clampInt(int(v.Zoomed[1]*float64(n)+1), 0, n)
	c := &h.u.cache.edge
	if c.key != d.key || d.key.frame == (frameKey{}) || c.ch != ch || c.a != a || c.b != b {
		lo, hi := hdSwing(sig[:n])
		*c = hdEdgeSeen{key: d.key, ch: ch, a: a, b: b, edge: hdFindEdge(sig[a:b], lo, hi)}
	}
	e := &c.edge
	inv := h.s.hasInv && h.s.inv[ch]
	if up := e.rising != inv; !e.ok || up && !rise || !up && !fall {
		return
	}
	shift := 0.
	if h.s.cpl[ch] == dsp.CoupleAC {
		shift = float64(dsp.DCShift(sig[:n]))
	}
	z := float64(max(h.s.vert[ch].zoom, 1)) / frameCodesPerDiv(h.f, h.s, ch)
	if inv {
		z = -z
	}
	place := func(i int) [2]float64 {
		return [2]float64{h.part(float64(a) + e.at[i] + .5), (e.code[i] + shift - sample.Mid8) * z}
	}
	v.Marks = append(v.Marks, touchui.Mark{
		Text: choose(e.rising != inv, "This rise", "This fall"), Value: h.measured(hdEdgeID, (e.at[1]-e.at[0])*h.g.sampleS, hdUnitS, 3, ""),
		Colour: hdChanTokens[ch], From: place(0), To: place(1),
	})
}

// hdSwing are the codes of a record's two levels: the fullest code of its lower
// and of its upper half, as package measure has base and top.
// TRLC-LINKS: REQ-DSO-403
func hdSwing(sig []uint8) (lo, hi float64) {
	var hist [256]int
	for _, c := range sig {
		hist[c]++
	}
	mn, mx := dsp.MinMax8(sig)
	mid := (int(mn) + int(mx)) / 2
	a, b := int(mn), int(mx)
	for c := int(mn); c <= int(mx); c++ {
		if c <= mid && hist[c] > hist[a] {
			a = c
		}
		if c > mid && hist[c] >= hist[b] {
			b = c
		}
	}
	return float64(a), float64(b)
}

// hdFindEdge finds the edge of sig, between levels lo and hi, that is nearest to
// its middle and whole in it.
// TRLC-LINKS: REQ-DSO-403
func hdFindEdge(sig []uint8, lo, hi float64) (best hdEdge) {
	if hi-lo < hdFlatCodes {
		return best
	}
	l10, l90 := lo+.1*(hi-lo), lo+.9*(hi-lo)
	cross := func(i int, level float64) float64 { // between samples i-1 and i
		p, q := float64(sig[i-1]), float64(sig[i])
		return float64(i-1) + (level-p)/(q-p)
	}
	state, from := 0, 0. // -1 it was low last, 1 high; where it left that level
	most := float64(len(sig))
	for i, c := range sig {
		v := float64(c)
		if i == 0 {
			state = b2ic(v >= l90) - b2ic(v <= l10)
			continue
		}
		p := float64(sig[i-1])
		if p <= l10 && v > l10 {
			from = cross(i, l10)
		}
		if p >= l90 && v < l90 {
			from = cross(i, l90)
		}
		var e hdEdge
		switch {
		case v >= l90 && p < l90:
			if state == -1 {
				e = hdEdge{ok: true, rising: true, at: [2]float64{from, cross(i, l90)}, code: [2]float64{l10, l90}}
			}
			state = 1
		case v <= l10 && p > l10:
			if state == 1 {
				e = hdEdge{ok: true, at: [2]float64{from, cross(i, l10)}, code: [2]float64{l90, l10}}
			}
			state = -1
		}
		if e.ok {
			off := (e.at[0]+e.at[1])/2 - float64(len(sig))/2
			if off = max(off, -off); off < most {
				best, most = e, off
			}
		}
	}
	return best
}
