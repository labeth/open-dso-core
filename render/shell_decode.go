// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"github.com/labeth/open-dso-core/sample"
)

// drawShellDecode is the decode strip in the frame's plot
// (design-system.md: Bus draws 20 px hex pills under the trace): each
// decoded unit a pill across its span, its text inside when it fits, the
// selected packet's pills lit, a fault in the danger colour, the matches
// ticked above.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-214
func drawShellDecode(sf Canvas, p plotArea, f *sample.Frame, hud HUD, win int, xc, posFrac float64) {
	if hud.DecProto == 0 || f == nil {
		return
	}
	if !(posFrac >= 0 && posFrac <= 1) {
		posFrac = 0.5
	}
	res := decodeFrame(f, hud)
	top := p.m.decodeStripTop() + 8
	h := 20
	if !res.OK {
		name := protoNames[hud.DecProto%len(protoNames)]
		UIText(sf, 8, textY(fSans, top, h), fitText(name+": "+res.Error, p.w-16, fSans), cDangerFg, fSans)
		return
	}
	left := xc - float64(win)*posFrac
	sx := func(s float64) int { return int((s - left) * float64(p.w) / float64(win)) }
	encl := enclosingSpans(res.Spans)
	var sel0, sel1 int = -1, -1
	b := hud.UI.Bus
	if b != nil {
		for _, m := range b.Marks {
			if m.Sel {
				sel0, sel1 = m.I0, m.I1
			}
		}
	}
	for i, s := range res.Spans {
		if encl[i] || s.Kind == "gap" {
			continue
		}
		x0, x1 := sx(float64(s.I0)), sx(float64(s.I1))
		if x1 < 0 || x0 >= p.w {
			continue
		}
		x0, x1 = max(x0+1, 0), min(x1-1, p.w-1)
		if x1 < x0+1 {
			x1 = x0 + 1
		}
		bg, fg, pillInk := cPill, cPillFg, &pillInks
		if sel0 >= 0 && s.I0 >= sel0 && s.I1 <= sel1 {
			bg, fg = cPillSel, cPillSelFg
			pillInk = &pillSelInks
		}
		switch s.Kind {
		case "nak", "frame-error", "parity-error":
			fg = pillInk[0]
		case "start", "stop", "ack":
			fg = pillInk[1]
		case "addr", "rw":
			fg = pillInk[2]
		}
		fillRect(sf, x0, top, x1-x0+1, h, bg)
		if s.Text != "" && UIWidth(s.Text, fMono)+4 <= x1-x0+1 {
			UITextMid(sf, (x0+x1+1)/2, textY(fMono, top, h), s.Text, fg, fMono)
		}
	}
	if b == nil {
		return
	}
	for _, m := range b.Marks {
		if !m.Match {
			continue
		}
		if x := sx(float64(m.I0)); x >= 0 && x < p.w {
			fillTri(sf, max(x, 3), top-6, 3, cTrig)
		}
	}
}

// The pills' colours: their grounds, the bytes on them, and a fault, a
// framing bit and an address on either.
var (
	cPill, cPillSel, cPillFg, cPillSelFg Color
	pillInks, pillSelInks                [3]Color
)

// pillFloor is the contrast an ink on a selected pill keeps.
const pillFloor = 4.5

// pillColours are the decode lane's colours in the skin shown (setSkin).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func pillColours() {
	cPill, cPillSel, cPillFg, cPillSelFg = tok("pill"), tok("pill-sel"), tok("pill-fg"), tok("pill-sel-fg")
	pillInks = [3]Color{cDangerFg, cRun, cTrig}
	pillSelInks = pillInks
	if skin.n == 0 { // the first skin's picture is the reference: its inks as they are, 4.1:1 the least
		return
	}
	for i := range pillSelInks {
		for k := 0; k < 8 && contrast(pillSelInks[i], cPillSel) < pillFloor; k++ {
			pillSelInks[i] = blend(pillInks[i], cPillSelFg, uint32(2*k+1))
		}
	}
}
