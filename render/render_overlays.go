// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"fmt"
	"math"
	"sync"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// drawXY plots C1 (x) against C2 (y) — the Lissajous view (parity with the web
// X-Y mode). Codes 0..255 map across the graticule (x) and up it (y); a stride
// keeps dense records cheap.
// TRLC-LINKS: REQ-DSO-021
func drawXY(sf Canvas, p plotArea, f *sample.Frame, hud HUD) {
	valid := frameValid(f)
	captions := !hud.UI.Layout.HideViewCaptions
	xa, ya := hud.chanPair(hud.XYCh)
	if len(f.Codes8(ya)) < valid || len(f.Codes8(xa)) < valid {
		if captions {
			DrawText(sf, 10, p.y0+10, "X-Y needs CH"+itoa(max(xa, ya)+1), colDim, 1)
		}
		return
	}
	c1 := coupledDisplay(f.Codes8(xa)[:valid], hud.Ch[xa].Cpl)
	c2 := coupledDisplay(f.Codes8(ya)[:valid], hud.Ch[ya].Cpl)
	step := 1
	if valid > 4000 {
		step = valid / 4000
	}
	// a code's column and row from a table: two floating-point steps a
	// point were most of an X-Y picture on this ARM
	rows := p.codeRows(1)
	var cols [256]int16
	for c := range cols {
		cols[c] = int16(float64(c) * float64(p.w-1) / 255.0)
	}
	px, py := -1, -1
	for i := 0; i < valid; i += step {
		x, y := int(cols[c1[i]]), int(rows[c2[i]])
		if px >= 0 {
			drawLine(sf, px, py, x, y, colMath)
		}
		px, py = x, y
	}
	if captions {
		DrawText(sf, 10, p.y0+10, "X:"+chanName(xa)+"  Y:"+chanName(ya), colDim, 1)
	}
}

// mathScale is the math trace's displayed units per division. Products use
// four times the product of the channel scales, in V²/div; sums use C1 V/div.
// TRLC-LINKS: REQ-DSO-021
func mathScale(hud HUD) float64 {
	ca, cb := hud.chanPair(hud.MathCh)
	a := hud.Ch[ca].VdivV * math.Max(hud.Ch[ca].Probe, 1)
	b := hud.Ch[cb].VdivV * math.Max(hud.Ch[cb].Probe, 1)
	if a <= 0 {
		a = 1
	}
	if b <= 0 {
		b = 1
	}
	if hud.MathMode == 4 {
		return 4 * a * b
	}
	return a
}

// mathCodes combines calibrated input voltages, not offset display codes.
// The math trace has its own zero at screen centre.
// TRLC-LINKS: REQ-DSO-021
func mathCodes(c1, c2 []uint8, hud HUD, cpd float64) []uint8 {
	m := make([]uint8, min(len(c1), len(c2)))
	mathCodesRawInto(m, c1, c2, hud, cpd, dsp.CoupleDC, 0, dsp.CoupleDC, 0)
	return m
}

// mathCodesRawInto computes calibrated math codes into m, folding optional
// display coupling (cplA/shiftA, cplB/shiftB) into the 256-entry voltage LUTs
// so drawMath avoids O(N) CoupleDisplay copies.
// TRLC-LINKS: REQ-DSO-021
func mathCodesRawInto(m, c1, c2 []uint8, hud HUD, cpd float64, cplA, shiftA, cplB, shiftB int) {
	n := len(m)
	if n == 0 {
		return
	}
	scale := mathScale(hud) / cpd
	ca, cb := hud.chanPair(hud.MathCh)
	ka, kb := &hud.Ch[ca], &hud.Ch[cb]
	v1 := ka.VdivV * float64(max(ka.Zoom, 1)) / cpd * math.Max(ka.Probe, 1)
	v2 := kb.VdivV * float64(max(kb.Zoom, 1)) / cpd * math.Max(kb.Probe, 1)
	if v1 <= 0 {
		v1 = 1 / cpd
	}
	if v2 <= 0 {
		v2 = 1 / cpd
	}
	off1, off2 := ka.OffV*math.Max(ka.Probe, 1), kb.OffV*math.Max(kb.Probe, 1)
	if ka.Cpl != 0 {
		off1 = 0
	}
	if kb.Cpl != 0 {
		off2 = 0
	}
	// Each input's volts per code, tabled once (with optional coupling folded in);
	// the mode chosen outside the sample loop.
	var va, vb [256]float64
	for c := range va {
		a, b := c, c
		switch cplA {
		case dsp.CoupleAC:
			a = min(max(c+shiftA, 0), 255)
		case dsp.CoupleGND:
			a = 128
		}
		switch cplB {
		case dsp.CoupleAC:
			b = min(max(c+shiftB, 0), 255)
		case dsp.CoupleGND:
			b = 128
		}
		va[c] = (float64(a)-sample.Mid8)*v1 - off1
		vb[c] = (float64(b)-sample.Mid8)*v2 - off2
	}
	c1, c2 = c1[:n], c2[:n]
	_ = m[n-1]
	_ = c2[n-1]
	// Inline rounding is bit-exact to uint8(math.Round(max(0, min(255, x))))
	// for every float64 (including NaN, ±Inf, half-integers, and 0.5-ulp).
	switch hud.MathMode {
	case 1:
		for i, a := range c1 {
			x := sample.Mid8 + (va[a]+vb[c2[i]])/scale
			if x >= 255 {
				m[i] = 255
			} else if x >= 0.5 {
				m[i] = uint8(x + 0.5)
			} else {
				m[i] = 0
			}
		}
	case 2:
		for i, a := range c1 {
			x := sample.Mid8 + (va[a]-vb[c2[i]])/scale
			if x >= 255 {
				m[i] = 255
			} else if x >= 0.5 {
				m[i] = uint8(x + 0.5)
			} else {
				m[i] = 0
			}
		}
	case 3:
		for i, a := range c1 {
			x := sample.Mid8 + (vb[c2[i]]-va[a])/scale
			if x >= 255 {
				m[i] = 255
			} else if x >= 0.5 {
				m[i] = uint8(x + 0.5)
			} else {
				m[i] = 0
			}
		}
	case 4:
		for i, a := range c1 {
			x := sample.Mid8 + (va[a]*vb[c2[i]])/scale
			if x >= 255 {
				m[i] = 255
			} else if x >= 0.5 {
				m[i] = uint8(x + 0.5)
			} else {
				m[i] = 0
			}
		}
	default:
		x := sample.Mid8 + 0/scale
		var v0 uint8
		if x >= 255 {
			v0 = 255
		} else if x >= 0.5 {
			v0 = uint8(x + 0.5)
		}
		if v0 == 0 {
			clear(m)
		} else {
			for i := range m {
				m[i] = v0
			}
		}
	}
}

var mathBufPool sync.Pool

// getMathBuf borrows a reusable []uint8 scratch buffer of length n for drawMath.
// TRLC-LINKS: REQ-DSO-021
func getMathBuf(n int) *[]uint8 {
	if p, ok := mathBufPool.Get().(*[]uint8); ok {
		if cap(*p) >= n {
			*p = (*p)[:n]
			return p
		}
	}
	b := make([]uint8, n)
	return &b
}

// putMathBuf returns a drawMath scratch buffer to the pool unless oversized.
// TRLC-LINKS: REQ-DSO-021
func putMathBuf(p *[]uint8) {
	if cap(*p) <= 1<<20 {
		mathBufPool.Put(p)
	}
}

type mathDenseKey struct {
	seq        uint64
	valid      int
	ca, cb     int
	mode       int
	vdivA      uint64
	zoomA      int
	probeA     uint64
	offA       uint64
	cplA       int
	shiftA     int
	vdivB      uint64
	zoomB      int
	probeB     uint64
	offB       uint64
	cplB       int
	shiftB     int
	cpd        uint64
	left       uint64
	win, ncols int
	ptr1, ptr2 *uint8
	probe1     [8]uint8
	probe2     [8]uint8
}

// mathDenseCache caches the per-column extremes of the dense math trace across
// HUD redraws of the same frame so mathCodes is not recomputed every frame.
var mathDenseCache struct {
	sync.Mutex
	key  mathDenseKey
	cols denseCols
}

// drawDenseColsSolid draws precomputed dense columns in a single solid colour.
// TRLC-LINKS: REQ-DSO-021
func drawDenseColsSolid(sf Canvas, p plotArea, cols *denseCols, col Color) {
	rows := p.codeRows(1)
	sc := getSpanScratch()
	defer spanScratchPool.Put(sc)
	top, bot := &sc.top, &sc.bot
	w := min(p.w, MaxW)
	last := p.m.H - 1
	mn, mx, end := cols.mn[:w], cols.mx[:w], cols.last[:w]
	prevY := -1
	for x := range w {
		yTop, yBot := int(rows[mx[x]]), int(rows[mn[x]])
		if prevY >= 0 {
			yTop, yBot = min(yTop, prevY), max(yBot, prevY)
		}
		yTop, yBot = max(yTop, 0), min(yBot, last)
		top[x], bot[x] = int16(yTop), int16(yBot) //nolint:gosec // clamped to plot rows 0..last
		prevY = int(rows[end[x]])
	}
	if p.thick {
		for x := range w {
			bot[x] = min(bot[x]+1, int16(last)) //nolint:gosec // last is a plot row
		}
	}
	fillSpansSolid(sf, top[:w], bot[:w], col)
}

// TRLC-LINKS: REQ-DSO-021
func drawMath(sf Canvas, p plotArea, f *sample.Frame, hud HUD, win int, xc, posFrac float64) {
	valid := frameValid(f)
	ca, cb := hud.chanPair(hud.MathCh)
	if valid <= 0 || len(f.Codes8(ca)) < valid || len(f.Codes8(cb)) < valid {
		return
	}
	raw1, raw2 := f.Codes8(ca)[:valid], f.Codes8(cb)[:valid]
	ka, kb := &hud.Ch[ca], &hud.Ch[cb]
	cplA, cplB := ka.Cpl, kb.Cpl
	shiftA, shiftB := 0, 0
	if cplA == dsp.CoupleAC {
		shiftA = dcShiftCached(traceID{seq: f.Seq, ch: 1 + ca}, raw1)
	}
	if cplB == dsp.CoupleAC {
		shiftB = dcShiftCached(traceID{seq: f.Seq, ch: 1 + cb}, raw2)
	}
	w := min(win, valid)
	pf := posFrac
	if !(pf >= 0 && pf <= 1) {
		pf = 0.5
	}
	left := xc - float64(w)*pf
	interp := f.Flags.Has(sample.Interp)
	// Restrict math evaluation to the visible sample range when zoomed into a
	// deep record, keeping full-record semantics whenever the range would clamp.
	s0, s1 := 0, valid
	if w < valid {
		lo := max(0, floorInt(left)-1)
		hi := min(valid, floorInt(left+float64(w))+2)
		if hi-lo >= w && (lo > 0 || hi < valid) {
			s0, s1 = lo, hi
		}
	}
	if f.Seq != 0 && !interp && float64(w) > 1.5*float64(p.w) {
		ncols := min(max(p.w, 1), MaxW)
		key := mathDenseKey{
			seq: f.Seq, valid: valid, ca: ca, cb: cb, mode: hud.MathMode,
			vdivA: math.Float64bits(ka.VdivV), zoomA: ka.Zoom, probeA: math.Float64bits(ka.Probe), offA: math.Float64bits(ka.OffV), cplA: cplA, shiftA: shiftA,
			vdivB: math.Float64bits(kb.VdivV), zoomB: kb.Zoom, probeB: math.Float64bits(kb.Probe), offB: math.Float64bits(kb.OffV), cplB: cplB, shiftB: shiftB,
			cpd: math.Float64bits(p.cpd), left: math.Float64bits(left), win: w, ncols: ncols,
			ptr1: &raw1[0], ptr2: &raw2[0],
		}
		for i := range key.probe1 {
			idx := i * (valid - 1) / (len(key.probe1) - 1)
			key.probe1[i], key.probe2[i] = raw1[idx], raw2[idx]
		}
		mathDenseCache.Lock()
		if mathDenseCache.key == key {
			drawDenseColsSolid(sf, p, &mathDenseCache.cols, colMath)
			mathDenseCache.Unlock()
		} else {
			mathDenseCache.Unlock()
			buf := getMathBuf(s1 - s0)
			mathCodesRawInto(*buf, raw1[s0:s1], raw2[s0:s1], hud, p.cpd, cplA, shiftA, cplB, shiftB)
			cols, pooled := denseColumns(traceID{}, *buf, left-float64(s0), w, ncols)
			putMathBuf(buf)
			mathDenseCache.Lock()
			mathDenseCache.cols.grow(ncols)
			copy(mathDenseCache.cols.mn[:ncols], cols.mn[:ncols])
			copy(mathDenseCache.cols.mx[:ncols], cols.mx[:ncols])
			copy(mathDenseCache.cols.last[:ncols], cols.last[:ncols])
			mathDenseCache.key = key
			if pooled {
				denseColsPool.Put(cols)
			}
			drawDenseColsSolid(sf, p, &mathDenseCache.cols, colMath)
			mathDenseCache.Unlock()
		}
	} else {
		buf := getMathBuf(s1 - s0)
		mathCodesRawInto(*buf, raw1[s0:s1], raw2[s0:s1], hud, p.cpd, cplA, shiftA, cplB, shiftB)
		drawTraceID(sf, p, traceID{}, *buf, w, xc-float64(s0), interp, colMath, pf)
		putMathBuf(buf)
	}
	unit := "V/div"
	if hud.MathMode == 4 {
		unit = "V^2/div"
	}
	DrawText(sf, 300, 12, "M "+fmt.Sprintf("%.3g %s", mathScale(hud), unit), colMath, 1)
}

// drawRefs overlays the saved reference waveforms (REF A/B) as dim traces for
// comparison against the live trace (parity with the web REF A/B). A reference
// is the screen as saved, one point per column, so it is drawn across the
// plot and aligns while the timebase is unchanged. Its codes are re-read at
// the live V/div and offset, so it keeps the volts it was saved at. A is the
// info tint and B dim, distinct from the live channels and the purple math.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-138
func drawRefs(sf Canvas, p plotArea, hud HUD) {
	cols := [2]Color{colInfo, colDim}
	for i := range 2 {
		if !hud.RefShow[i] {
			continue
		}
		for ch, r := range hud.Ref[i] {
			if len(r) == 0 || ch > 0 && ch >= hud.NumChans {
				continue
			}
			lc := &hud.Ch[ch]
			liveV, liveOff, liveProbe := lc.VdivV*float64(max(lc.Zoom, 1)), lc.OffV, max(lc.Probe, 1)
			codes := r
			if v := hud.RefVdiv[i][ch]; v > 0 && liveV > 0 {
				// its volts at the tip, through the probe it was stored with,
				// as the live input's through the probe on it now
				k := max(hud.RefProbe[i][ch], 1) / liveProbe
				codes = rescaleRef(r, v*k, hud.RefOff[i][ch]*k, liveV, liveOff, p.cpd)
			}
			drawTraceID(sf, p, traceID{}, codes, len(codes), float64(len(codes))/2, false, cols[i], .5, lc.Zoom)
		}
	}
}

// rescaleRef re-expresses codes saved at one analog V/div and offset at
// another: a code reads (code-Mid8)*vdiv/cpd - off volts. Off-range clips.
// TRLC-LINKS: REQ-DSO-021
func rescaleRef(r []uint8, vdiv, off, toVdiv, toOff, cpd float64) []uint8 {
	k, b := vdiv/toVdiv, (toOff-off)*cpd/toVdiv
	out := make([]uint8, len(r))
	for x, v := range r {
		out[x] = uint8(math.Round(math.Max(0, math.Min(255, sample.Mid8+(float64(v)-sample.Mid8)*k+b))))
	}
	return out
}

// decodeColor maps a decode span kind to a display colour.
// TRLC-LINKS: REQ-DSO-021
func decodeColor(kind string) Color {
	switch kind {
	case "start", "stop", "ack":
		return colOK
	case "addr", "rw":
		return colTrig
	case "nak", "frame-error", "parity-error":
		return colStale
	case "gap":
		return colDim
	default: // data
		return colInfo
	}
}

// protoNames are the strip's protocol labels (1, Auto, is a detection the
// panel resolves to a protocol: never drawn).
var protoNames = []string{
	"", "", "UART", "I2C", "SPI", "MANCH", "SENT", "CAN", "1553", "ARINC", "USB", "FLEXR",
	"LIN", "DMX", "MIDI", "MODBUS", "1WIRE", "WS281X", "DHT", "CEC", "J1850", "NEC", "SIRC", "RC5", "RC6", "DALI",
	"USBPD", "SPDIF", "PS2", "SWD", "MDIO", "WIEG", "QUAD", "STEP", "PWM", "RC", "OOK", "MILLER", "MORSE", "DCF77",
	"EM4100", "EM4305", "T55XX", "SWIM", "SDQ", "PJON", "DSI", "QI", "SD", "PDI", "CJTAG", "MAPLE", "CALIP", "IR",
}

// drawDecode runs the protocol decoder on the frame and draws the decoded byte
// spans in a strip under the plot (decodeStrip: the plot ends above it, as
// the web's decode lane). Only in Y-T; the span sample indices map to screen x through the
// same trace window. In BUS the selected packet is boxed with its list
// number and the packets holding the match bytes are ticked.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-214
func drawDecode(sf Canvas, p plotArea, f *sample.Frame, hud HUD, win int, xc, posFrac float64) {
	if hud.DecProto == 0 || f == nil {
		return
	}
	if !(posFrac >= 0 && posFrac <= 1) { // same normalization as drawTrace/drawZoneMask:
		posFrac = 0.5 // an invalid fraction must not shift the strip off the trace
	}
	res := decodeFrame(f, hud)
	name := protoNames[hud.DecProto%len(protoNames)]
	// Decode lane: a dark band that sits ABOVE the bottom Vpp/freq readout row
	// (drawn later by drawHUD at H-9), so the two never overwrite each other.
	yLbl, yTxt, yBar := p.m.decodeStripTop()+2, p.m.H-26, p.m.H-14 // label / byte hex / span bars, top→bottom
	fillRect(sf, 0, yLbl-2, p.w, 27, colBoxBg)
	if !res.OK {
		DrawText(sf, 10, yLbl, name+": "+res.Error, colStale, 1)
		return
	}
	label := name
	unit := "bytes"
	switch res.Proto {
	case "mil1553", "arinc429", "manchester":
		unit = "words"
	case "sent":
		unit = "nibbles"
	}
	head := fmt.Sprintf("%s  %d %s", label, len(res.Bytes), unit)
	DrawText(sf, 10, yLbl, head, colDim, 1)
	headEnd := 10 + TextWidth(head, 1) + 6 // the label row's marks start right of it
	// Map a sample index to screen x via the same window the trace uses.
	left := xc - float64(win)*posFrac
	fW, fWin := float64(p.w), float64(win)
	sx := func(s float64) int { return int((s - left) * fW / fWin) }
	lastEnd, lastLen := -1<<30, 0 // the last label drawn
	// A bus layer's notes caption the packets in the byte row instead of
	// their bytes (the bars stay): one transaction read as a whole.
	captions := hud.UI.Bus != nil && layerNotes(hud.UI.Bus.Marks)
	// Restrict enclosing-span detection and drawing to the index window
	// covering spans visible on screen (±64 neighbours for enclosingSpans).
	visMin, visMax := len(res.Spans), -1
	for i := range res.Spans {
		s := &res.Spans[i]
		if sx(float64(s.I1)) >= 0 && sx(float64(s.I0)) < p.w {
			if i < visMin {
				visMin = i
			}
			visMax = i
		}
	}
	if visMin <= visMax {
		w0 := max(0, visMin-64)
		w1 := min(len(res.Spans), visMax+65)
		nw := w1 - w0
		var enclBuf [256]bool
		var encl []bool
		if nw <= len(enclBuf) {
			encl = enclBuf[:nw]
		} else {
			encl = make([]bool, nw)
		}
		// A span enclosing others (a caliper's reading over its bytes, Wiegand's
		// length over its facility and card) is written in the label row above
		// them, its parts in the byte row: both read.
		fillEnclosingSpans(res.Spans[w0:w1], encl)
		sumEnd := headEnd
		for i := visMin; i <= visMax; i++ {
			s := &res.Spans[i]
			if !encl[i-w0] || s.Text == "" {
				continue
			}
			x0 := sx(float64(s.I0))
			if tx := max(x0+1, sumEnd); x0 < p.w && tx+len(s.Text)*6 <= p.w && tx < sx(float64(s.I1)) {
				DrawText(sf, tx, yLbl, s.Text, decodeColor(s.Kind), 1)
				sumEnd = tx + len(s.Text)*6 + 6
			}
		}
		for i := visMin; i <= visMax; i++ {
			s := &res.Spans[i]
			x0, x1 := sx(float64(s.I0)), sx(float64(s.I1))
			if x1 < 0 || x0 >= p.w {
				continue // off-screen
			}
			col := decodeColor(s.Kind)
			if x1 < x0+2 {
				x1 = x0 + 2
			}
			if bx0, bx1 := max(x0, 0), min(x1, p.w-1); bx0 <= bx1 { // span bar
				fillRect(sf, bx0, yBar, bx1-bx0+1, 2, col)
			}
			// Byte text, but only if it fits before the next span — otherwise a
			// dense stream turns the strip into unreadable mush; the coloured bars
			// remain. Next to a multi-character label keep three blank columns
			// (one between a label's own characters), so back-to-back bytes do not
			// read as one number ("4869205555AA"); a label that then no longer
			// fits its span is skipped.
			nextX0 := p.w
			if i+1 < len(res.Spans) {
				nextX0 = sx(float64(res.Spans[i+1].I0))
			}
			if encl[i-w0] {
				continue // its label went in the label row; its bar is drawn
			}
			gap := 0
			if len(s.Text) > 1 || lastLen > 1 {
				gap = 2
			}
			tx := max(x0+1, lastEnd+gap)
			if end := tx + len(s.Text)*6; !captions && x0 >= 0 && s.Text != "" && end <= p.w && end <= nextX0 {
				DrawText(sf, tx, yTxt, s.Text, col, 1)
				lastEnd, lastLen = end, len(s.Text)
			}
		}
	}
	// BUS: the selected packet boxed (with its list number), the matches ticked
	if b := hud.UI.Bus; b != nil {
		if captions {
			drawLayerCaptions(sf, p, b.Marks, sx, yTxt)
		}
		for _, m := range b.Marks {
			x0, x1 := sx(float64(m.I0)), sx(float64(m.I1))
			if x1 < 0 || x0 >= p.w {
				continue
			}
			x1 = max(x1, x0+2)
			// the tick and the number in the strip's label row: above it
			// they would hide the trace's bottom
			if tx := max(2, x0); m.Match && tx-3 >= headEnd {
				fillTri(sf, tx, yLbl, 3, colTrig)
			}
			if m.Sel {
				strokeRect(sf, x0-2, yLbl+7, x1-x0+5, 20, colTrig)
				lab := fmt.Sprintf("#%d", b.SelNum)
				lw := TextWidth(lab, 1) + 4
				lx := min(max(x0+6, headEnd), p.w-lw-2)
				fillRect(sf, lx, yLbl-1, lw, 9, colBoxBg)
				DrawText(sf, lx+2, yLbl, lab, colTrig, 1)
			}
		}
	}
}

// layerNotes reports packets a bus layer has noted.
// TRLC-LINKS: REQ-DSO-241
func layerNotes(ms []wsview.PacketMark) bool {
	for _, m := range ms {
		if m.Text != "" {
			return true
		}
	}
	return false
}

// drawLayerCaptions writes each packet's layer note in the strip's byte row
// from the packet's start to the next packet's (or the screen's end), cut to
// fit; a note with fewer than four characters of room is left out.
// TRLC-LINKS: REQ-DSO-241
func drawLayerCaptions(sf Canvas, p plotArea, ms []wsview.PacketMark, sx func(float64) int, y int) {
	for i, m := range ms {
		if m.Text == "" {
			continue
		}
		x0 := max(sx(float64(m.I0)), 0)
		lim := p.w - 2
		if i+1 < len(ms) {
			lim = min(lim, sx(float64(ms[i+1].I0))-4)
		}
		n := (lim - x0) / 6
		if x0 >= p.w || n < 4 {
			continue
		}
		col := colInfo
		if m.Err {
			col = colStale
		}
		DrawText(sf, x0, y, cutText(m.Text, n), col, 1)
	}
}

// fillTri draws a small filled triangle pointing down, its base at row y.
// TRLC-LINKS: REQ-DSO-214
func fillTri(sf Canvas, x, y, h int, c Color) {
	for dy := 0; dy <= h; dy++ {
		hline(sf, x-(h-dy), x+(h-dy), y+dy, c)
	}
}

// colMask is the mask/zone overlay colour — dim steel blue, under the traces.
var colMask = rgb(90, 120, 160)

// drawZoneMask overlays the installed zones (edge-anchored rectangles) and the
// mask envelope boundaries, mapped with the SAME window mapping as drawTrace
// (left = xc - win*posFrac; column j of the mask reads raw sample left+j), so
// LCD == web == engine test point. A frame sampled otherwise than the mask (a
// lease's full-rate record, the envelope after one, a zoom) of the mask's
// timebase reads the mask through trigger-relative time, as the engine tests
// it and the web draws it.
// TRLC-LINKS: REQ-DSO-021
func drawZoneMask(sf Canvas, p plotArea, f *sample.Frame, hud HUD, win int, xc, posFrac float64) {
	if !(posFrac >= 0 && posFrac <= 1) {
		posFrac = 0.5
	}
	left := xc - float64(win)*posFrac
	drawMaskBounds(sf, p, f, hud, win, left)
	// zone rectangles: dt (seconds from the edge) -> raw sample -> screen x
	if len(hud.Zones) > 0 && f.SampleS > 0 && f.TriggerAt >= 0 {
		for _, z := range hud.Zones {
			x0 := int((f.TriggerAt + z.DtLoS/f.SampleS - left) * float64(p.w) / float64(win))
			x1 := int((f.TriggerAt + z.DtHiS/f.SampleS - left) * float64(p.w) / float64(win))
			if x1 < x0 {
				x0, x1 = x1, x0
			}
			if x1 < 0 || x0 >= p.w {
				continue
			}
			x0, x1 = max(x0, 0), min(x1, p.w-1)
			y0 := p.sy(float64(z.CodeHi)) // higher code = higher on screen
			y1 := p.sy(float64(z.CodeLo))
			col := colOK // intersect: the frame must enter -> green
			if z.Avoid {
				col = colStale // avoid: the frame must miss -> red/orange
			}
			drawLine(sf, x0, y0, x1, y0, col)
			drawLine(sf, x0, y1, x1, y1, col)
			drawLine(sf, x0, y0, x0, y1, col)
			drawLine(sf, x1, y0, x1, y1, col)
		}
	}
}

// drawMaskBounds draws the mask envelope's boundary lines over the record
// window (win samples from left): column by column when the mask is the
// window, else through trigger-relative time.
// TRLC-LINKS: REQ-DSO-021
func drawMaskBounds(sf Canvas, p plotArea, f *sample.Frame, hud HUD, win int, left float64) {
	mw := hud.MaskWin
	if hud.MaskMode <= 0 || mw <= 0 || len(hud.MaskLo) != mw || len(hud.MaskHi) != mw || p.w <= 0 {
		return
	}
	rows := p.codeRows(1)
	switch m := sf.(type) {
	case *Image565:
		drawMaskBoundsPx(m.pix, m.s, m.w, m.h, p, f, hud, win, left, rows, pack565(colMask))
		return
	case *Image32:
		drawMaskBoundsPx(m.pix, m.s, m.w, m.h, p, f, hud, win, left, rows, m.native(colMask))
		return
	}
	lo, hi := hud.MaskLo, hud.MaskHi
	switch {
	case mw == win:
		q, rem := win/p.w, win%p.w
		j, acc := 0, 0
		for x := range p.w {
			sf.SetPixel(x, int(rows[lo[j]]), colMask)
			sf.SetPixel(x, int(rows[hi[j]]), colMask)
			j += q
			acc += rem
			if acc >= p.w {
				acc -= p.w
				j++
			}
		}
	case hud.MaskSampleS > 0 && f.SampleS > 0 && f.TriggerAt >= 0 && hud.MaskTdivS == f.Snapshot.TdivS:
		maskPos := hud.TrigPosFrac
		if !(maskPos >= 0 && maskPos <= 1) {
			maskPos = 0.5
		}
		fWin, fW := float64(win), float64(p.w)
		posOff := float64(mw) * maskPos
		for x := range p.w {
			s := left + float64(x)*fWin/fW
			j := int(math.Round((s-f.TriggerAt)*f.SampleS/hud.MaskSampleS + posOff))
			if j >= 0 && j < mw {
				sf.SetPixel(x, int(rows[lo[j]]), colMask)
				sf.SetPixel(x, int(rows[hi[j]]), colMask)
			}
		}
	}
}

// drawMaskBoundsPx plots the mask boundary pixels straight into pixel buffer
// px using the precomputed codeRows table (no virtual SetPixel or p.sy calls).
// TRLC-LINKS: REQ-DSO-021
func drawMaskBoundsPx[P pixel](px []P, stride, mwPx, mhPx int, p plotArea, f *sample.Frame, hud HUD, win int, left float64, rows *[256]int16, colP P) {
	mw := hud.MaskWin
	lo, hi := hud.MaskLo, hud.MaskHi
	uw, uh := uint(mwPx), uint(mhPx)
	switch {
	case mw == win:
		q, rem := win/p.w, win%p.w
		j, acc := 0, 0
		for x := range p.w {
			if uint(x) < uw {
				if y := int(rows[lo[j]]); uint(y) < uh {
					px[y*stride+x] = colP
				}
				if y := int(rows[hi[j]]); uint(y) < uh {
					px[y*stride+x] = colP
				}
			}
			j += q
			acc += rem
			if acc >= p.w {
				acc -= p.w
				j++
			}
		}
	case hud.MaskSampleS > 0 && f.SampleS > 0 && f.TriggerAt >= 0 && hud.MaskTdivS == f.Snapshot.TdivS:
		maskPos := hud.TrigPosFrac
		if !(maskPos >= 0 && maskPos <= 1) {
			maskPos = 0.5
		}
		fWin, fW := float64(win), float64(p.w)
		posOff := float64(mw) * maskPos
		for x := range p.w {
			s := left + float64(x)*fWin/fW
			j := int(math.Round((s-f.TriggerAt)*f.SampleS/hud.MaskSampleS + posOff))
			if j >= 0 && j < mw && uint(x) < uw {
				if y := int(rows[lo[j]]); uint(y) < uh {
					px[y*stride+x] = colP
				}
				if y := int(rows[hi[j]]); uint(y) < uh {
					px[y*stride+x] = colP
				}
			}
		}
	}
}

// drawMaskHUD paints the mask pass/fail meter (top edge, under the liveness
// strip) whenever mask testing or the zone trigger is on, plus the panel's
// build/status line.
// TRLC-LINKS: REQ-DSO-021
func drawMaskHUD(sf Canvas, hud HUD) {
	if hud.MaskMode == 0 && hud.MaskMsg == "" && hud.ZoneMode == 0 {
		return
	}
	line := ""
	if hud.MaskMode > 0 {
		line = fmt.Sprintf("MASK pass %d  FAIL %d", hud.MaskPass, hud.MaskFail)
		if hud.MaskSkip > 0 {
			line += fmt.Sprintf("  skip %d", hud.MaskSkip)
		}
		if hud.MaskStopped {
			line += "  STOPPED"
		}
	}
	if hud.ZoneMode > 0 {
		if line != "" {
			line += "   "
		}
		line += fmt.Sprintf("ZONE x%d", len(hud.Zones))
		if hud.ZoneSkip > 0 {
			line += fmt.Sprintf(" (skip %d)", hud.ZoneSkip)
		}
	}
	if hud.MaskMsg != "" {
		if line != "" {
			line += "   "
		}
		line += hud.MaskMsg
	}
	col := colMask
	if hud.MaskFail > 0 || hud.MaskStopped {
		col = colStale // failures flash the meter red/orange
	}
	// Second row, right-aligned under the address: on the top row a status
	// over ~30 characters runs into the device URL. Under a
	// workspace pane it sits at the top of the plot instead.
	y := 14
	if t := hud.UI.Layout.PlotTop; t > 0 {
		y = t + 14
	}
	sm := metricsOf(sf)
	DrawTextRight(sf, min(sm.StatusSlotX, plotOf(sm, hud.UI.Layout).w-4), y, line, col, 1)
}

// enclosingSpans marks the spans that enclose a labelled other (longer,
// covering it): a reading or a length over the fields it sums up. Spans come
// in time order with an enclosing one among its parts' neighbours, so the 64
// each side are looked at.
// TRLC-LINKS: REQ-DSO-021
func enclosingSpans(sp []decode.Span) []bool {
	out := make([]bool, len(sp))
	fillEnclosingSpans(sp, out)
	return out
}

// fillEnclosingSpans fills out (len(out) >= len(sp), zeroed) with enclosing
// span flags, checking integer containment before string comparisons.
// TRLC-LINKS: REQ-DSO-021
func fillEnclosingSpans(sp []decode.Span, out []bool) {
	n := len(sp)
	for i := range sp {
		a := &sp[i]
		if a.Text == "" || a.Kind == "start" || a.Kind == "stop" || a.Kind == "sof" {
			continue // a frame's start marker is not a field it sums up
		}
		a0, a1 := a.I0, a.I1
		aLen := a1 - a0
		k0 := max(0, i-64)
		k1 := min(n, i+65)
		for k := k0; k < k1; k++ {
			if out[k] || k == i {
				continue
			}
			b := &sp[k]
			if b.I0 <= a0 && b.I1 >= a1 && b.I1-b.I0 > aLen && b.Kind != "start" && b.Kind != "stop" {
				out[k] = true
			}
		}
	}
}

// decodeFrame decodes the frame's protocol through the shared per-frame
// cache (framecalc.Decode), so the strip and the BUS packet list decode a
// frame once, all of its record: the strip's spans are the list's, in record
// sample indices, and the screen shows those it reaches.
// TRLC-LINKS: REQ-DSO-018
func decodeFrame(f *sample.Frame, hud HUD) decode.Result {
	return framecalc.Decode(f, decodeParams(hud))
}

// decodeParams are the HUD's decode settings: the panel's (framecalc.Params),
// so the strip shares the packet list's decode of the record and its bytes.
// TRLC-LINKS: REQ-DSO-018
func decodeParams(hud HUD) framecalc.DecodeParams {
	p := framecalc.Params(hud.DecProto, hud.DecBaud, hud.DecChA, hud.DecChB, hud.DecCPOL, hud.DecCPHA, hud.DecLSB, hud.DecFormat, hud.DecDelayNs, hud.DecParity)
	if hud.DecProto == framecalc.ProtoUART { // the framing detection or the S.BUS layer set, as the panel's
		p.Parity, p.Inverted = hud.DecParity, hud.DecInverted
	}
	return p
}
