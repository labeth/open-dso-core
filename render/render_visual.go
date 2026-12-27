// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/labeth/open-dso-core/decode"
)

// kindData is the kind of a decoded span that carries a unit.
const kindData = "data"

// kindFrameError is the kind of a unit read wrong.
const kindFrameError = "frame-error"

// BUS's Visual view on the LCD: the frame's decode drawn as what it carries,
// the capture on its own (what fell between captures is not known, so
// nothing is carried from one to the next): a MIDI piano with the capture's
// pushes and releases above their keys, DMX's levels, an LED strip's colours,
// PS/2's key presses, and a reading for the buses with one (an IR button, a
// caliper, a Wiegand card, PWM's duty, the DCF77 time, steps), LIN's and
// CAN's frames by identifier, a terminal's text.

// visChColours colour MIDI's sixteen channels in the skin shown.
var visChColours [16]Color

// visualColours are visChColours in the skin shown (setSkin): darker on a
// light ground.
// TRLC-LINKS: REQ-DSO-281, REQ-DSO-322
func visualColours() {
	for i, c := range visChBase {
		if skin.light {
			c = blend(c, RGB(0, 0, 0), 6)
		}
		visChColours[i] = picture(c)
	}
}

// visChBase colour MIDI's sixteen channels (the web's colours).
var visChBase = [16]Color{
	rgb(79, 195, 247), rgb(255, 183, 77), rgb(129, 199, 132), rgb(229, 115, 115), rgb(186, 104, 200), rgb(255, 241, 118),
	rgb(77, 182, 172), rgb(240, 98, 146), rgb(149, 117, 205), rgb(161, 136, 127), rgb(174, 213, 129), rgb(100, 181, 246),
	rgb(255, 138, 101), rgb(144, 164, 174), rgb(220, 231, 117), rgb(121, 134, 203),
}

// The pictures' text starts at column visX; their lines are visRowH apart.
const visX, visRowH = 14, 17

// visSay says why there is no picture, on the area's middle.
// TRLC-LINKS: REQ-DSO-281
func visSay(sf Canvas, a visArea, text string) {
	UIText(sf, a.x0+visX, textY(fSans, a.y0, a.h), fitText(text, a.w-2*visX, fSans), cDim, fSans)
}

// visArea is the picture's rectangle and the capture's samples and their interval.
type visArea struct {
	x0, y0, w, h, n int
	dt              float64
}

// visDrawBus draws the decode's picture; it gives the title and a line beside it.
// TRLC-LINKS: REQ-DSO-281
func visDrawBus(sf Canvas, a visArea, res decode.Result) (string, string) {
	p := res.Proto
	switch {
	case p == "midi":
		return "MIDI keyboard", visDrawMIDI(sf, a, res.Spans)
	case p == "dmx512":
		return "DMX512 levels", visDrawDMX(sf, a, res.Spans)
	case p == "ws281x":
		return "LED strip", visDrawLEDs(sf, a, res.Spans)
	case p == "ps2":
		return "PS/2 keys", visDrawPS2(sf, a, res.Spans)
	case strings.HasPrefix(p, "ir"):
		return "IR remote", visBigLast(sf, a, res.Spans, visIRReading)
	case p == "caliper":
		return "Caliper reading", visBigLast(sf, a, res.Spans, visCaliperReading)
	case p == "wiegand":
		return "Wiegand card", visBigLast(sf, a, res.Spans, visWiegandReading)
	case p == "pwm":
		return "PWM duty", visBigLast(sf, a, res.Spans, visPWMReading)
	case p == "dcf77":
		return "DCF77 clock", visBigLast(sf, a, res.Spans, visDCFReading)
	case p == "quad" || p == "stepper":
		return map[bool]string{true: "Encoder", false: "Stepper"}[p == "quad"] + " steps", visBigLast(sf, a, res.Spans, visStepReading)
	case p == "lin" || p == "canfd" || p == "can":
		return strings.ToUpper(p[:3]) + " frames", visDrawFrames(sf, a, res.Spans, p == "lin")
	case p == "uart":
		drawShellTerminal(sf, a, res.Spans)
		return "Terminal", "this capture's text"
	}
	visSay(sf, a, "No picture for this bus: Packets lists it.")
	return strings.ToUpper(p), ""
}

// ---- MIDI ----

// visMIDIEvent is a push or a release in the capture: its channel and note,
// and its sample index.
type visMIDIEvent struct {
	on       bool
	ch, note int
	i        int
}

// visMIDIEvents reads the capture's note messages from its bytes (running
// status kept; realtime bytes between them skipped).
// TRLC-LINKS: REQ-DSO-281
func visMIDIEvents(spans []decode.Span) []visMIDIEvent {
	var out []visMIDIEvent
	run, need := 0, 0
	var data []int
	for _, sp := range spans {
		if sp.Kind != kindData {
			continue
		}
		b := sp.Val & 0xff
		switch {
		case b >= 0xf8:
			continue
		case b >= 0x80:
			run, data = b, data[:0]
			need = map[int]int{0x8: 2, 0x9: 2, 0xa: 2, 0xb: 2, 0xc: 1, 0xd: 1, 0xe: 2}[b>>4]
			if b >= 0xf0 {
				need = 0
			}
			continue
		}
		if need == 0 {
			continue
		}
		data = append(data, b)
		if len(data) < need {
			continue
		}
		if k := run >> 4; k == 0x9 || k == 0x8 {
			out = append(out, visMIDIEvent{on: k == 0x9 && data[1] > 0, ch: run & 0xf, note: data[0], i: sp.I0})
		}
		data = data[:0]
	}
	return out
}

// visDrawMIDI draws an 88-key piano, the capture's pushes (filled, pointing
// at the key) and releases (hollow) above their keys, each as high as it is
// long before the capture's end, the keys pushed and not released in it lit.
// TRLC-LINKS: REQ-DSO-281
func visDrawMIDI(sf Canvas, a visArea, spans []decode.Span) string {
	ev := visMIDIEvents(spans)
	const lo, hi = 21, 108
	black := func(n int) bool { m := n % 12; return m == 1 || m == 3 || m == 6 || m == 8 || m == 10 }
	whites := 0
	for n := lo; n <= hi; n++ {
		if !black(n) {
			whites++
		}
	}
	ww := float64(a.w) / float64(whites)
	keyX := func(n int) (int, int, bool) {
		wi := 0
		for k := lo; k < n; k++ {
			if !black(k) {
				wi++
			}
		}
		if black(n) {
			return int(float64(wi)*ww - ww*0.31), max(2, int(ww*0.62)), true
		}
		return int(float64(wi) * ww), max(2, int(ww)), false
	}
	kbH := min(a.h/3, int(ww*5.5))
	names := 0 // the octaves' names, in a row under the keys
	if kbH >= 40 {
		names = 16
	}
	keyTop := a.y0 + a.h - names - kbH
	lit := map[int]int{}
	for _, e := range ev {
		if e.on {
			lit[e.note] = e.ch
		} else {
			delete(lit, e.note)
		}
	}
	// the time scale: the capture's end at the keys, its start at the top
	span, top := float64(a.n)*a.dt, a.y0+8
	if !(span > 0) {
		span = 1 // a record without samples or their interval: no time scale to read
	}
	hgt := keyTop - 8 - top
	for k := range 5 {
		y := keyTop - 8 - k*hgt/4
		hline(sf, 0, a.w-1, y, cGridMaj)
		if k > 0 && hgt >= 4*16 {
			UIText(sf, 4, y+1, string(appendQ(nil, span*float64(k)/4, "s", 3, true))+" before", cRuler, fAxis)
		}
	}
	for _, e := range ev {
		if e.note < lo || e.note > hi {
			continue
		}
		x, w, _ := keyX(e.note)
		cx := x + w/2
		age := float64(a.n-e.i) * a.dt
		y := keyTop - 8 - int(age/span*float64(hgt))
		c := visChColours[e.ch&15]
		for yy := y; yy < keyTop; yy += 2 {
			sf.SetPixel(cx, yy, c) // its lane down to the key
		}
		if e.on {
			for d := range 5 {
				hline(sf, cx-4+d, cx+4-d, y-3+d, c)
			}
		} else {
			strokeRect(sf, cx-3, y-3, 7, 7, c)
		}
	}
	// the keys: white, then black over them; pressed ones in their channel's colour
	fillRect(sf, 0, keyTop, a.w, kbH, picture(rgb(42, 42, 42)))
	for n := lo; n <= hi; n++ {
		if black(n) {
			continue
		}
		x, w, _ := keyX(n)
		c := picture(rgb(243, 241, 234))
		if ch, ok := lit[n]; ok {
			c = visChColours[ch&15]
		}
		fillRect(sf, x+1, keyTop, w-1, kbH-1, c)
		if n%12 == 0 && names > 0 {
			name := "C" + strconv.Itoa(n/12-1)
			nw := UIWidth(name, fAxis)
			if own != nil {
				nw = fitOwn(name, fAxis, nw).w // as drawn: some typefaces' names are wider than a key
			}
			UIText(sf, min(x+1, a.x0+a.w-nw), keyTop+kbH, name, cRuler, fAxis)
		}
	}
	for n := lo; n <= hi; n++ {
		if !black(n) {
			continue
		}
		x, w, _ := keyX(n)
		c := rgb(20, 20, 24)
		if ch, ok := lit[n]; ok {
			c = visChColours[ch&15]
		}
		fillRect(sf, x, keyTop, w, kbH*62/100, c)
	}
	pushes, releases := 0, 0
	for _, e := range ev {
		if e.on {
			pushes++
		} else {
			releases++
		}
	}
	if len(ev) == 0 {
		UITextMid(sf, a.w/2, top+hgt*3/8-8, "This capture holds no push or release.", cDim, fSans)
	}
	return fmt.Sprintf("this capture: %d pushed (filled), %d released (hollow)", pushes, releases)
}

// ---- DMX, LEDs, PS/2, text ----

// visDrawDMX draws the levels of the capture's longest packet (one the
// record's end cuts short holds fewer slots) as 512 bars, 32 a row,
// the row's first slot before it.
// TRLC-LINKS: REQ-DSO-281
func visDrawDMX(sf Canvas, a visArea, spans []decode.Span) string {
	var pkt, cur []int // the start code and the slots, -1 one read wrong
	in := false
	keep := func() {
		if !in || len(cur) < 2 {
			return
		}
		// the levels' own packet before one of another start code (RDM, text)
		if levels, had := cur[0] == 0, len(pkt) > 0 && pkt[0] == 0; levels != had && len(pkt) > 0 {
			if levels {
				pkt = cur
			}
			return
		}
		if len(cur) >= len(pkt) {
			pkt = cur
		}
	}
	for _, sp := range spans {
		if sp.Kind == "sof" {
			keep()
			cur, in = nil, true
			continue
		}
		switch {
		case in && sp.Kind == kindData:
			cur = append(cur, sp.Val&0xff)
		case in && sp.Kind == kindFrameError: // its place stays, without a level
			cur = append(cur, -1)
		}
	}
	keep()
	if len(pkt) < 2 {
		visSay(sf, a, "No whole packet in this capture.")
		return ""
	}
	if pkt[0] != 0 {
		visSay(sf, a, "No levels: a packet of another start code.")
		if pkt[0] < 0 {
			return fmt.Sprintf("start code not read · %d slots", len(pkt)-1)
		}
		return fmt.Sprintf("start code %02X · %d slots", pkt[0], len(pkt)-1)
	}
	bad := 0
	x0 := UIWidth("481", fAxis) + 8
	cw, ch := (a.w-x0)/32, a.h/16
	for i := range 512 {
		x, y := x0+(i%32)*cw, a.y0+(i/32)*ch
		bg := rgb(8, 11, 15)
		if i+1 < len(pkt) {
			bg = rgb(16, 24, 32)
		}
		fillRect(sf, x+1, y+1, cw-2, ch-2, bg)
		if i+1 < len(pkt) {
			switch v := pkt[i+1]; {
			case v < 0:
				bad++
				fillRect(sf, x+1, y+1, cw-2, 2, cDangerFg)
			case v > 0:
				bh := (ch - 2) * v / 255
				fillRect(sf, x+1, y+ch-1-bh, cw-2, bh, picture(rgb(uint8(60+v*7/10), uint8(120+v/4), uint8(230-v/2)))) //nolint:gosec // v is a DMX level (Val&0xff): each channel stays in 0..255
			}
		}
		if i%32 == 0 && ch >= 16 {
			UITextRight(sf, x0-4, y+(ch-16)/2, strconv.Itoa(i+1), cRuler, fAxis)
		}
	}
	said := fmt.Sprintf("start code 00 · %d slots", len(pkt)-1)
	if bad > 0 {
		said += fmt.Sprintf(", %d read wrong", bad)
	}
	return said
}

// visDrawLEDs draws the capture's last latched frame's LEDs (GRB) in their colours.
// TRLC-LINKS: REQ-DSO-281
func visDrawLEDs(sf Canvas, a visArea, spans []decode.Span) string {
	var frame, cur []int
	for _, sp := range spans {
		switch {
		case sp.Kind == "sof":
			cur = nil
		case sp.Kind == kindData:
			cur = append(cur, sp.Val&0xff)
		case sp.Kind == "rw" && sp.Text == "RST" && len(cur) >= 3:
			frame, cur = cur, nil
		}
	}
	if len(frame) < 3 {
		visSay(sf, a, "No frame latched in this capture (one ends with its reset).")
		return ""
	}
	leds := len(frame) / 3
	per := min(leds, max(8, a.w/40))
	d := min(a.w/per, a.h/((leds+per-1)/per))
	if d < 8 { // a long strip: as many as fit at the least size, the rest said
		d = 8
		per = max(1, a.w/d)
		leds = min(leds, per*max(1, a.h/d))
	}
	for i := range leds {
		g, r, b := frame[3*i], frame[3*i+1], frame[3*i+2]
		x, y := (i%per)*d, a.y0+(i/per)*d
		fillRect(sf, x+3, y+3, d-6, d-6, rgb(uint8(r), uint8(g), uint8(b))) //nolint:gosec // the frame holds bytes (Val&0xff)
		strokeRect(sf, x+2, y+2, d-4, d-4, cGridMaj)
	}
	return fmt.Sprintf("%d LEDs (GRB)", len(frame)/3)
}

// visDrawPS2 lists the capture's key presses and releases (the scan codes,
// an extended key E0-prefixed), the newest last.
// TRLC-LINKS: REQ-DSO-281
func visDrawPS2(sf Canvas, a visArea, spans []decode.Span) string {
	var lines []string
	ext, brk := false, false
	for _, sp := range spans {
		if sp.Kind != kindData || strings.HasPrefix(sp.Text, "H") {
			continue
		}
		b := sp.Val & 0xff
		switch b {
		case 0xe0:
			ext = true
			continue
		case 0xf0:
			brk = true
			continue
		}
		code := fmt.Sprintf("%02X", b)
		if ext {
			code = "E0 " + code
		}
		lines = append(lines, map[bool]string{true: "released ", false: "pressed  "}[brk]+code)
		ext, brk = false, false
	}
	if len(lines) == 0 {
		visSay(sf, a, "No key in this capture.")
		return ""
	}
	rows, events := max(1, a.h/visRowH), len(lines)
	if len(lines) > rows {
		lines = lines[len(lines)-rows:]
	}
	for i, l := range lines {
		UIText(sf, visX, a.y0+i*visRowH, l, cFg, fMono)
	}
	return fmt.Sprintf("this capture: %d key events (a key held across the gaps is not known)", events)
}

// visDrawFrames lists the capture's frames by identifier (LIN's protected
// identifier's six bits, CAN's identifier): each one's newest bytes and how
// many came.
// TRLC-LINKS: REQ-DSO-281
func visDrawFrames(sf Canvas, a visArea, spans []decode.Span, lin bool) string {
	type fr struct {
		bytes []int
		n     int
	}
	ids := map[int]*fr{}
	var order []int
	id, bytes, open := -1, []int(nil), false
	done := func() {
		if open && id >= 0 {
			f := ids[id]
			if f == nil {
				f = &fr{}
				ids[id] = f
				order = append(order, id)
			}
			f.bytes, f.n = bytes, f.n+1
		}
		id, bytes, open = -1, nil, false
	}
	for _, sp := range spans {
		switch {
		case sp.Kind == "sof":
			done()
			open = true
		case !open:
		case lin && strings.HasPrefix(sp.Text, "ID"):
			if id = sp.Val & 0x3f; sp.Kind != kindData {
				id, open = -1, false // read wrong: whose frame it is, nobody knows
			}
		case lin && strings.HasPrefix(strings.TrimPrefix(sp.Text, "!"), "CK"):
			if sp.Kind != kindData {
				id = -1 // its checksum failed
			}
			done()
		case !lin && sp.Kind == "id":
			id = sp.Val
		case sp.Kind == kindData:
			bytes = append(bytes, sp.Val&0xff)
		case sp.Kind == "frame-error" || sp.Kind == "crc-error" || sp.Kind == "parity-error":
			id = -1
		}
	}
	done()
	if len(order) == 0 {
		visSay(sf, a, "No whole frame in this capture.")
		return ""
	}
	digits := 3 // of the longest identifier, so the bytes stand in one column
	for _, k := range order {
		digits = max(digits, len(strconv.FormatInt(int64(k), 16)))
	}
	cw := UIWidth("0", fMono)
	bx := a.x0 + visX + (digits+2)*cw
	for i, k := range order {
		y := a.y0 + i*visRowH
		if y+visRowH > a.y0+a.h {
			break
		}
		f := ids[k]
		hex := make([]string, len(f.bytes))
		for j, b := range f.bytes {
			hex[j] = fmt.Sprintf("%02X", b)
		}
		count := fmt.Sprintf("×%d", f.n)
		cx := UITextRight(sf, a.x0+a.w-visX, y, count, cDim, fMono)
		// the bytes that fit before the count (CAN FD carries 64), the rest counted
		room := (cx - cw - bx) / cw
		text := strings.Join(hex, " ")
		if len(text) > room {
			fit := max(0, (room-5)/3)
			text = strings.Join(hex[:min(fit, len(hex))], " ")
			if more := fmt.Sprintf("+%d", len(hex)-fit); len(text)+1+len(more) <= room {
				text = strings.TrimSpace(text + " " + more)
			} else {
				text = ""
			}
		}
		UIText(sf, a.x0+visX, y, fmt.Sprintf("%0*X", digits, k), cAccent, fMonoB)
		UIText(sf, bx, y, text, cFg, fMono)
	}
	return fmt.Sprintf("this capture: %d identifier%s", len(order), map[bool]string{true: "", false: "s"}[len(order) == 1])
}

// ---- readings ----

// visBigLast writes the capture's newest reading large (read from its spans
// by reading: its text and the line under it; ok false none).
// TRLC-LINKS: REQ-DSO-281
func visBigLast(sf Canvas, a visArea, spans []decode.Span, reading func([]decode.Span) (string, string, bool)) string {
	big, small, ok := reading(spans)
	if !ok {
		visSay(sf, a, "No whole reading in this capture.")
		return ""
	}
	k := max(1, min(5, (a.w-2*visX)/max(1, UIWidth(big, fSansB)), a.h/(2*uiFace(fSansB).Height())))
	h := k * uiFace(fSansB).Height()
	y := a.y0 + max(0, (a.h-h-visRowH)/2)
	uiTextBig(sf, a.x0+(a.w-k*UIWidth(big, fSansB))/2, y, big, cFg, fSansB, k)
	UITextMid(sf, a.x0+a.w/2, y+h, upperFirstText(small), cDim, fSans)
	return "this capture's newest"
}

// visLastWhole is the reading of the capture's last frame (from its start to the
// next) that has one and holds no error: never of two, nor of one read wrong.
// TRLC-LINKS: REQ-DSO-281
func visLastWhole(spans []decode.Span, reading func([]decode.Span) (string, string, bool)) (big, small string, ok bool) {
	for end := len(spans); end > 0; {
		from := end - 1
		for from > 0 && spans[from].Kind != "sof" {
			from--
		}
		frame := spans[from:end]
		end = from
		if slices.ContainsFunc(frame, func(s decode.Span) bool { return strings.HasSuffix(s.Kind, "-error") }) {
			continue
		}
		if big, small, ok = reading(frame); ok {
			return big, small, true
		}
	}
	return "", "", false
}

// visIRReading is the newest button: its address and command (A.. and C..).
// TRLC-LINKS: REQ-DSO-281
func visIRReading(spans []decode.Span) (string, string, bool) {
	return visLastWhole(spans, func(frame []decode.Span) (string, string, bool) {
		addr, cmd, name := "-", "", ""
		for _, sp := range frame {
			switch {
			case sp.Kind == "sof":
				name = sp.Text
			case sp.Kind == kindData && strings.HasPrefix(sp.Text, "A"):
				addr = sp.Text[1:]
			case sp.Kind == kindData && strings.HasPrefix(sp.Text, "C"):
				cmd = sp.Text[1:]
			}
		}
		return "A " + addr + "  C " + cmd, name, cmd != ""
	})
}

// visCaliperReading is the newest reading ("12.34mm").
// TRLC-LINKS: REQ-DSO-281
func visCaliperReading(spans []decode.Span) (string, string, bool) {
	for _, span := range slices.Backward(spans) {
		if span.Kind == "rw" && (strings.HasSuffix(span.Text, "mm") || strings.HasSuffix(span.Text, "in")) {
			return span.Text, "caliper", true
		}
	}
	return "", "", false
}

// visWiegandReading is the newest card: its number, facility and length. A frame
// of another length has no such fields: its bytes ("C4") are none.
// TRLC-LINKS: REQ-DSO-281
func visWiegandReading(spans []decode.Span) (string, string, bool) {
	return visLastWhole(spans, func(frame []decode.Span) (string, string, bool) {
		bits, fac, card := "", "", ""
		for _, sp := range frame {
			switch {
			case sp.Kind == "rw":
				if sp.Val != 26 && sp.Val != 34 {
					return "", "", false
				}
				bits = sp.Text
			case sp.Kind == kindData && strings.HasPrefix(sp.Text, "F"):
				fac = sp.Text[1:]
			case sp.Kind == kindData && strings.HasPrefix(sp.Text, "C"):
				card = sp.Text[1:]
			}
		}
		return "card " + card, bits + " · facility " + fac, card != "" && fac != ""
	})
}

// visPWMReading is the capture's mean duty and the periods it holds.
// TRLC-LINKS: REQ-DSO-281
func visPWMReading(spans []decode.Span) (string, string, bool) {
	sum, n := 0.0, 0
	for _, sp := range spans {
		var d float64
		if sp.Kind == kindData {
			if _, err := fmt.Sscanf(sp.Text, "%f%%", &d); err == nil {
				sum += d
				n++
			}
		}
	}
	if n == 0 {
		return "", "", false
	}
	return fmt.Sprintf("%.1f %%", sum/float64(n)), fmt.Sprintf("the mean of %d periods", n), true
}

// visDCFReading is the minute's time and date (BCD fields).
// TRLC-LINKS: REQ-DSO-281
func visDCFReading(spans []decode.Span) (string, string, bool) {
	return visLastWhole(spans, visDCFMinute)
}

// visDCFMinute is one minute's time and date, false without the hour and minute.
// TRLC-LINKS: REQ-DSO-281
func visDCFMinute(spans []decode.Span) (string, string, bool) {
	f := map[string]int{}
	for _, sp := range spans {
		if sp.Kind != kindData {
			continue
		}
		for _, k := range []string{"MIN", "HR", "DAY", "DOW", "MON", "YR"} {
			if strings.HasPrefix(sp.Text, k) {
				f[k] = (sp.Val>>4)*10 + sp.Val&0xf
			}
		}
	}
	mn, ok1 := f["MIN"]
	hr, ok2 := f["HR"]
	if !ok1 || !ok2 {
		return "", "", false
	}
	date := ""
	if d, ok := f["DAY"]; ok {
		date = fmt.Sprintf("%02d.%02d.20%02d", d, f["MON"], f["YR"])
	}
	return fmt.Sprintf("%02d:%02d", hr, mn), date, true
}

// visStepReading is the capture's steps: the newest count from its start and its direction.
// TRLC-LINKS: REQ-DSO-281
func visStepReading(spans []decode.Span) (string, string, bool) {
	for _, span := range slices.Backward(spans) {
		t := span.Text
		if span.Kind == kindData && len(t) > 1 && (t[0] == 'F' || t[0] == 'R') {
			return t[1:] + " steps", map[bool]string{true: "forward", false: "reverse"}[t[0] == 'F'] + " · counted from this capture's start", true
		}
	}
	return "", "", false
}
