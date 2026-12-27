// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The match editor is a full-screen keyboard for the serial trigger's match,
// opened from the BUS tab's Match bytes row (F1 Edit bytes, or Adjust push).
// Adjust moves the key highlight, Position the insertion cursor; F1 cancels,
// F2 changes the key set, F3 (or the Adjust push) types the highlighted key,
// F4 deletes, F5 commits: like the byte picker it sets the match and arms the
// serial trigger, and says so when the trigger cannot be armed (decode off).
// The Special set's CLR clears the pattern. S/DIV and Menu On/Off leave it as
// they leave any sheet sub-mode, discarding the edit.
// Its tokens are the web's "trigger on match" syntax: hex units, "??" any
// unit, "A?" nibble wildcards and ERR for a decoder error.

// Key sets.
const (
	kbHex = iota
	kbText
	kbSpecial
	kbSets
)

// kbMaxTokens is the longest pattern (the sequence trigger's limit).
const kbMaxTokens = 32

// kbSetNames label the key sets.
var kbSetNames = [kbSets]string{"Hex", "Text", "Special"}

// Special keys that are actions rather than tokens.
const (
	kbKeyLeft  = "<"
	kbKeyRight = ">"
	kbKeyClear = "CLR"
)

// kbGrid is a key set's keys, row by row; the special tokens are those the
// receivers of the engine's protocol proto send (0: every one).
// TRLC-LINKS: REQ-DSO-013
func kbGrid(set, proto int) [][]string {
	switch set {
	case kbText:
		var rows [][]string
		for r := range 6 {
			var row []string
			for k := range 16 {
				if c := 0x20 + r*16 + k; c < 0x7f {
					row = append(row, string(rune(c)))
				}
			}
			rows = append(rows, row)
		}
		return rows
	case kbSpecial:
		return [][]string{
			append([]string{"??"}, kbTokens(proto)...),
			{"CR", "LF", "NUL"},
			{kbKeyLeft, kbKeyRight, kbKeyClear},
		}
	}
	return [][]string{
		{"0", "1", "2", "3", "4", "5"},
		{"6", "7", "8", "9", "A", "B"},
		{"C", "D", "E", "F", "?", "??"},
	}
}

// kbTokens are the tokens beside a unit's value that a match on the engine's
// protocol proto takes (0: no bus is decoded, every one).
// TRLC-LINKS: REQ-DSO-013
func kbTokens(proto int) []string {
	var out []string
	for _, t := range []string{"ERR", "SOF", "CMD", "STS"} {
		_, pat, _ := compileTokens([]string{t}, 0xff)
		if t == "STS" && proto != engine.SerMIDI && proto != 0 {
			continue // any bus takes it, a byte of 80 and up; only MIDI has a name for it
		}
		if engine.SerialRefusal(engine.SerialParams{Proto: proto, Pattern: pat}) == "" {
			out = append(out, t)
		}
	}
	return out
}

// matchEditor is the editor's state (guarded by Controller.mu).
type matchEditor struct {
	open     bool
	proto    int // the engine's protocol the match is for, 0 none
	set      int
	row, col int
	toks     []string // pattern tokens, web syntax
	cur      int      // insertion point, 0..len(toks)
	typing   bool     // the token left of cur is a hex token still being typed
	msg      string
}

// MatchEditorView is the render snapshot of the editor.
// TRLC-LINKS: REQ-DSO-013
type MatchEditorView struct {
	Open     bool
	Set      string
	Keys     [][]string
	Row, Col int
	Toks     []string
	Cur      int
	Typing   bool
	Proto    string
	Msg      string
}

// tokensOf renders a trigger's match as editor tokens: a unit wider than a byte
// as its bytes, a UART's or Manchester's of more than 8 bits in all its digits.
// TRLC-LINKS: REQ-DSO-013
func tokensOf(p engine.SerialParams) []string {
	p = engine.SplitUnits(p)
	unit := engine.TokenMask(p)
	if len(p.Pattern) == 0 {
		if len(p.Bytes) == 0 {
			return nil
		}
		out := make([]string, len(p.Bytes))
		for i, b := range p.Bytes {
			out[i] = hexUnit(b)
		}
		return out
	}
	out := make([]string, 0, len(p.Pattern))
	for _, e := range p.Pattern {
		switch {
		case e.Kind == 4:
			out = append(out, "ERR")
		case e.Kind == 1:
			out = append(out, "SOF")
		case e.Mask&engine.MILCommand != 0 && e.Value&engine.MILCommand != 0:
			out = append(out, "CMD")
		case e.Mask == unit:
			out = append(out, hexUnit(e.Value&unit))
		case unit > 0xff && e.Mask&unit != 0:
			out = append(out, wideTok(e.Value, e.Mask, unit))
		case e.Mask&0xff == 0x80 && e.Value&0x80 != 0:
			out = append(out, "STS")
		case e.Mask&0xff == 0:
			out = append(out, "??")
		case e.Mask&0xff == 0xf0:
			out = append(out, hexTok[e.Value>>4&0xf][1:]+"?")
		case e.Mask&0xff == 0x0f:
			out = append(out, "?"+hexTok[e.Value&0xf][1:])
		default:
			out = append(out, hexTok[e.Value&0xff])
		}
	}
	return out
}

// hexUnit is a unit in two hex digits, or all it takes.
// TRLC-LINKS: REQ-DSO-013
func hexUnit(v int) string {
	if v <= 0xff {
		return hexTok[v&0xff]
	}
	return fmt.Sprintf("%X", v)
}

// wideTok is a value within a unit of more than 8 bits as a token: a digit of
// each four bits of the unit, ? where the mask lacks some of them.
// TRLC-LINKS: REQ-DSO-013
func wideTok(v, mask, unit int) string {
	b := []byte(fmt.Sprintf("%0*X", len(strconv.FormatInt(int64(unit), 16)), v&mask&unit))
	for i := range b {
		if all := unit >> (4 * (len(b) - 1 - i)) & 0xf; mask>>(4*(len(b)-1-i))&all != all {
			b[i] = '?'
		}
	}
	return string(b)
}

// hexTok is each byte as a match token: two upper-case hex digits.
var hexTok = func() (t [256]string) {
	for b := range t {
		t[b] = fmt.Sprintf("%02X", b)
	}
	return t
}()

// midiStatus is the STS token: a unit with its top bit set, a MIDI status
// byte (a message's start).
var midiStatus = engine.PatternElem{Kind: 2, Value: 0x80, Mask: 0x80}

// compileTokens turns editor tokens into the trigger's match, as the web's
// stParsePattern does: plain hex stays a byte list; any wildcard or error
// makes a token pattern. A UART's or Manchester's unit has up to four digits.
// unit covers a token's bits (engine.TokenMask): a digit that is not typed is 0.
// TRLC-LINKS: REQ-DSO-013
func compileTokens(toks []string, unit int) (bytes []int, pattern []engine.PatternElem, err error) {
	plain := true
	for _, t := range toks {
		switch t {
		case "ERR", "SOF", "CMD", "STS": // an error; a frame's start; a MIL-1553 command word; a MIDI status byte
			e := map[string]engine.PatternElem{
				"ERR": {Kind: 4}, "SOF": {Kind: 1},
				"CMD": {Kind: 2, Value: engine.MILCommand, Mask: engine.MILCommand}, "STS": midiStatus,
			}[t]
			pattern = append(pattern, e)
			plain = false
			continue
		}
		if len(t) < 1 || len(t) > 4 {
			return nil, nil, fmt.Errorf("bad token %q", t)
		}
		v, perr := strconv.ParseUint(strings.ReplaceAll(t, "?", "0"), 16, 16)
		if perr != nil {
			return nil, nil, fmt.Errorf("bad token %q", t)
		}
		if int(v)&^unit != 0 {
			return nil, nil, fmt.Errorf("%s is more than a unit of this bus holds (%X)", t, unit)
		}
		mask := 0 // the bits of its digits
		for _, d := range t {
			mask <<= 4
			if d != '?' {
				mask |= 0xf
			}
		}
		if mask != 0 {
			mask = (mask | ^(1<<(4*len(t)) - 1)) & unit
		}
		if strings.Contains(t, "?") {
			plain = false
		}
		pattern = append(pattern, engine.PatternElem{Kind: 2, Value: int(v), Mask: mask})
	}
	if plain {
		for _, e := range pattern {
			bytes = append(bytes, e.Value)
		}
		return bytes, nil, nil
	}
	return nil, pattern, nil
}

// setMatchTokens sets the serial trigger's match (nil = any byte), keeping
// the bus and whether it is armed.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214
func (c *Controller) setMatchTokens(toks []string) error {
	se := c.serialTrig()
	if se == nil {
		return errors.New("no serial trigger in this engine")
	}
	if len(toks) > kbMaxTokens {
		return fmt.Errorf("%d units: %d at most", len(toks), kbMaxTokens)
	}
	p := c.serialBus(se.SerialConfig())
	var err error
	if p.Bytes, p.Pattern, err = compileTokens(toks, engine.TokenMask(p)); err != nil {
		return err
	}
	if why := engine.SerialRefusal(p); why != "" && c.canArmSerial() {
		return errors.New(why)
	}
	if !engine.WholeUnits(p) {
		return errors.New("these bytes make no whole word of this bus: type every byte of it, ?? for any")
	}
	se.SetSerialParams(p)
	return nil
}

// openMatchSub opens the editor on the armed match (the sheet's sub-mode).
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-212
func (c *Controller) openMatchSub() {
	var toks []string
	if se := c.serialTrig(); se != nil {
		toks = tokensOf(se.SerialConfig())
	}
	c.mu.Lock()
	c.ui.edit = false
	proto := 0
	if serialProto(c.decProto) {
		proto = c.decProto - 1 // the engine's numbering is the panel's less one
	}
	c.kb = matchEditor{open: true, proto: proto, toks: toks, cur: len(toks)}
	c.ui.sub = subMatch
	c.mu.Unlock()
}

// MatchEditor is the editor's render snapshot.
// TRLC-LINKS: REQ-DSO-013
func (c *Controller) MatchEditor() MatchEditorView {
	c.mu.Lock()
	k := c.kb
	k.open = k.open && c.ui.open && c.ui.sub == subMatch
	if !k.open {
		c.mu.Unlock()
		return MatchEditorView{}
	}
	k.toks = append([]string(nil), k.toks...)
	c.mu.Unlock()
	proto := ""
	if se := c.serialTrig(); se != nil {
		if p := se.SerialConfig().Proto; serialProto(p + 1) {
			proto = protoName(p + 1) // the engine's numbering is the panel's less one
		}
	}
	return MatchEditorView{
		Open: true, Set: kbSetNames[k.set], Keys: kbGrid(k.set, k.proto), Row: k.row, Col: k.col,
		Toks: k.toks, Cur: k.cur, Typing: k.typing, Proto: proto, Msg: k.msg,
	}
}

// matchKeys are the editor's F-keys: cancel, key set, type, delete, commit
// (F1 cancels and F5 commits in every review, editor and picker).
// TRLC-LINKS: REQ-DSO-013
func (c *Controller) matchKeys() []fkey {
	c.mu.Lock()
	k := c.kb
	c.mu.Unlock()
	key := "-"
	if g := kbGrid(k.set, k.proto); k.row < len(g) && k.col < len(g[k.row]) {
		key = g[k.row][k.col]
	}
	if key == " " {
		key = "space"
	}
	return []fkey{
		{label: labelCancel, value: "keep the match", run: func() error { c.matchCancel(); c.toast(matchCancelled, noticeFor); return nil }},
		{label: "Keys", value: kbSetNames[k.set], run: func() error { c.matchCycleSet(); return nil }},
		{label: "Type", value: key, run: func() error { c.matchTypeKey(); return nil }},
		{label: "Delete", value: "<", run: func() error { c.matchDelete(); return nil }},
		{label: "OK", value: choose(c.canArmSerial(), "trigger on them", "not armed"), run: c.matchOK},
	}
}

// matchCancelled is the notice of a match editor left without a change.
const matchCancelled = "Edit cancelled: the match is as it was"

// canArmSerial reports whether the decoder's bus is one the serial trigger
// can be armed on (armSerial).
// TRLC-LINKS: REQ-DSO-013
func (c *Controller) canArmSerial() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return serialProto(c.decProto)
}

// matchMoveKey moves the key highlight n keys through the grid, row by row.
// TRLC-LINKS: REQ-DSO-013
func (c *Controller) matchMoveKey(n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := &c.kb
	g := kbGrid(k.set, k.proto)
	total, idx := 0, 0
	for r, row := range g {
		if r == k.row {
			idx = total + min(k.col, len(row)-1)
		}
		total += len(row)
	}
	idx = ((idx+n)%total + total) % total
	for r, row := range g {
		if idx < len(row) {
			k.row, k.col = r, idx
			return
		}
		idx -= len(row)
	}
}

// matchMoveCursor moves the insertion cursor.
// TRLC-LINKS: REQ-DSO-013
func (c *Controller) matchMoveCursor(dir int) {
	c.mu.Lock()
	c.kb.cur = max(0, min(len(c.kb.toks), c.kb.cur+dir))
	c.kb.typing = false
	c.mu.Unlock()
}

// matchCycleSet steps the key set (Hex, Text, Special).
// TRLC-LINKS: REQ-DSO-013
func (c *Controller) matchCycleSet() {
	c.mu.Lock()
	c.kb.set = (c.kb.set + 1) % kbSets
	c.kb.row, c.kb.col, c.kb.typing, c.kb.msg = 0, 0, false, ""
	c.mu.Unlock()
}

// matchTypeKey types the highlighted key at the cursor.
// TRLC-LINKS: REQ-DSO-013
func (c *Controller) matchTypeKey() {
	c.mu.Lock()
	k := &c.kb
	k.msg = ""
	if g := kbGrid(k.set, k.proto); k.row < len(g) && k.col < len(g[k.row]) {
		k.press(g[k.row][k.col])
	}
	c.mu.Unlock()
}

// matchDelete deletes the token before the cursor.
// TRLC-LINKS: REQ-DSO-013
func (c *Controller) matchDelete() {
	c.mu.Lock()
	k := &c.kb
	if k.cur > 0 {
		k.toks = append(k.toks[:k.cur-1], k.toks[k.cur:]...)
		k.cur--
	}
	k.typing, k.msg = false, ""
	c.mu.Unlock()
}

// matchOK sets the match, arms the serial trigger on it as the byte picker
// does, and returns to the sheet. With no bus to arm it on the match is kept
// and the notice says it is not armed.
// TRLC-LINKS: REQ-DSO-013
func (c *Controller) matchOK() error {
	c.mu.Lock()
	toks := append([]string(nil), c.kb.toks...)
	c.mu.Unlock()
	if err := c.chooseMatch(toks); err != nil {
		c.mu.Lock()
		c.kb.msg = err.Error() // the editor stays open with the reason
		c.mu.Unlock()
		return err
	}
	c.matchCancel()
	// The match as the trigger now holds it: a lone typed nibble is the
	// byte 0A, so the notice says 0A, not "A".
	if se := c.serialTrig(); se != nil {
		toks = tokensOf(se.SerialConfig())
	}
	text := matchWords(toks)
	if !c.canArmSerial() {
		c.toast("Match kept, not armed: "+text+" (no bus is decoded: set Protocol)", 2500*time.Millisecond)
		return nil
	}
	if err := c.armSerial(); err != nil {
		return err
	}
	c.toast("TRIG ON "+text, 1600*time.Millisecond)
	return nil
}

// matchCancel leaves the editor without applying.
// TRLC-LINKS: REQ-DSO-013
func (c *Controller) matchCancel() {
	c.mu.Lock()
	c.kb.open = false
	if c.ui.sub == subMatch {
		c.ui.sub = subNone
	}
	c.mu.Unlock()
}

// press types one key at the cursor.
// TRLC-LINKS: REQ-DSO-013
func (k *matchEditor) press(key string) {
	insert := func(t string) bool {
		if len(k.toks) >= kbMaxTokens {
			k.msg = fmt.Sprintf("%d units max", kbMaxTokens)
			return false
		}
		k.toks = append(k.toks[:k.cur], append([]string{t}, k.toks[k.cur:]...)...)
		k.cur++
		return true
	}
	switch k.set {
	case kbText:
		insert(fmt.Sprintf("%02X", key[0]))
		k.typing = false
		return
	case kbSpecial:
		switch key {
		case kbKeyLeft:
			k.cur = max(0, k.cur-1)
		case kbKeyRight:
			k.cur = min(len(k.toks), k.cur+1)
		case kbKeyClear:
			k.toks, k.cur = nil, 0
		case "CR":
			insert("0D")
		case "LF":
			insert("0A")
		case "NUL":
			insert("00")
		default: // ??, ERR, SOF, CMD and STS are tokens as they are
			insert(key)
		}
		k.typing = false
		return
	}
	// Hex: two digits make a unit; a ? digit is a nibble wildcard.
	if key == "??" {
		insert("??")
		k.typing = false
		return
	}
	if k.typing && k.cur > 0 && len(k.toks[k.cur-1]) == 1 {
		k.toks[k.cur-1] += key
		k.typing = false
		return
	}
	k.typing = insert(key)
}

// ---- the byte picker ----

// pickBytes is how many decoded bytes the picker offers.
const pickBytes = 256

// pickPackets are the packets of rows the picker offers around packet at:
// whole ones, as many of pickBytes as there are, half of them before it.
// TRLC-LINKS: REQ-DSO-214
func pickPackets(rows [][]string, at int) (from, to int) {
	from, to = at, min(at+1, len(rows))
	n := 0
	for _, r := range rows[from:to] {
		n += len(r)
	}
	before := func(most int) {
		for from > 0 && n+len(rows[from-1]) <= most {
			from--
			n += len(rows[from])
		}
	}
	before(pickBytes / 2)
	for to < len(rows) && n+len(rows[to]) <= pickBytes {
		n += len(rows[to])
		to++
	}
	before(pickBytes)
	return from, to
}

// pickFrom builds the picker's bytes from the packets around packet startPkt,
// starting at it.
// TRLC-LINKS: REQ-DSO-214
func pickFrom(rows [][]string, starts []bool, startPkt int, proto string) pickState {
	p := pickState{unit: pickUnitOf(proto), proto: proto}
	from, to := pickPackets(rows, clampInt(startPkt, 0, max(0, len(rows)-1)))
	for i := from; i < to; i++ {
		toks := rows[i]
		if i == startPkt {
			p.start = len(p.toks)
		}
		for j, t := range toks {
			if len(p.toks) < pickBytes {
				p.toks = append(p.toks, wsview.PickTok{Text: t, Start: j == 0 && (i > 0 || starts[0])})
			}
		}
	}
	p.start = clampInt(p.start, 0, max(0, len(p.toks)-1))
	p.first = p.start
	return p
}

// pickUnitOf is the bytes one decoded unit of proto (a decode.Result's
// name) takes in the picker: the matcher takes a MIL-1553 word or an ARINC
// 429 field whole, so the picker offers whole units of them.
// TRLC-LINKS: REQ-DSO-214
func pickUnitOf(proto string) int {
	switch proto {
	case "mil1553":
		return 2
	case "arinc429", "spdif":
		return 3
	case "mdio", "wiegand", "irmp":
		return 2
	case "cjtag":
		return 4
	}
	return 1
}

// pickMax is the most units a pick takes.
const pickMax = 4

// packetOf is the extent of the packet that holds byte i.
// TRLC-LINKS: REQ-DSO-214
func (p *pickState) packetOf(i int) (from, to int) {
	from, to = i, i+1
	for from > 0 && !p.toks[from].Start {
		from--
	}
	for to < len(p.toks) && !p.toks[to].Start {
		to++
	}
	return from, to
}

// unitAt is the extent of the unit that holds byte i: an SWD transfer's data
// word is its last four bytes, behind the request and the acknowledge.
// TRLC-LINKS: REQ-DSO-214
func (p *pickState) unitAt(i int) (from, to int) {
	unit := max(p.unit, 1)
	if i < 0 || i >= len(p.toks) {
		return i, i + unit
	}
	a, b := p.packetOf(i)
	if p.proto == protoSWDName {
		if b-a == 6 && i >= a+2 {
			return a + 2, b
		}
		return i, i + 1
	}
	from = a + (i-a)/unit*unit
	return from, from + unit
}

// endOf is where n units from the highlighted one end.
// TRLC-LINKS: REQ-DSO-214
func (p *pickState) endOf(n int) int {
	at := p.start
	for range n {
		_, at = p.unitAt(at)
	}
	return at
}

// fits reports whether n units from the highlighted one can be picked: they
// are decoded, and the trigger can meet them. An ARINC 429 word, an S/PDIF
// sample and a cJTAG scan are frames of their own, and a scope's MIL-1553
// receiver takes one word: one of these. An SWD transfer is one frame, so its
// units are picked within it; a cJTAG scan of more than 32 bits has no bytes
// the trigger compares alone.
// TRLC-LINKS: REQ-DSO-214
func (p *pickState) fits(n int) bool {
	to := p.endOf(max(n, 0))
	if n < 1 || n > pickMax || to > len(p.toks) {
		return false
	}
	switch p.proto {
	case "arinc429", "spdif", "mil1553":
		return n == 1
	case protoCJTAGName:
		a, b := p.packetOf(p.start)
		return n == 1 && b-a == 4
	case protoSWDName:
		_, b := p.packetOf(p.start)
		return to <= b
	}
	return true
}

// The names of the buses whose units the picker reads from the packet.
const (
	protoSWDName   = "swd"
	protoCJTAGName = "cjtag"
)

// wholeUnits is how many of a packet's first n bytes, of all it has, make a
// condition its trigger can meet: whole units, one of them where a packet of
// several units is several frames to the trigger (fits).
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-413
func wholeUnits(proto string, n, all int) int {
	unit := pickUnitOf(proto)
	switch proto {
	case "arinc429", "spdif", "mil1553":
		return choose(n >= unit, unit, 0)
	case protoCJTAGName:
		return choose(n == 4 && all == 4, 4, 0)
	case protoSWDName:
		return choose(all == 6 && n < 6, min(n, 2), n)
	}
	return n / unit * unit
}

// count is the units picked: 1 until More, as many as fit where it stands.
// TRLC-LINKS: REQ-DSO-214
func (p *pickState) count() int {
	n := max(p.n, 1)
	for n > 1 && !p.fits(n) {
		n--
	}
	return n
}

// text is the picked bytes ("48 65"), "-" when none can be.
// TRLC-LINKS: REQ-DSO-214
func (p *pickState) text(n int) string {
	if !p.fits(n) {
		return "-"
	}
	toks := make([]string, 0, p.endOf(n)-p.start)
	for _, t := range p.toks[p.start:p.endOf(n)] {
		toks = append(toks, t.Text)
	}
	return strings.Join(toks, " ")
}

// pickKeys are the picker's F-keys: cancel, one unit fewer or more (bytes,
// or the words of MIL-1553 and ARINC 429), and F5 to trigger on them.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) pickKeys(s *sv) []fkey {
	p := s.ui.pick
	n := p.count()
	step := func(d int) func() error {
		return func() error {
			if !p.fits(n + d) {
				return errors.New(choose(d > 0, "No more bytes to add here", "One is the fewest"))
			}
			c.mu.Lock()
			c.ui.pick.n = n + d
			c.mu.Unlock()
			return nil
		}
	}
	return []fkey{
		{label: labelCancel, value: "keep the match", run: func() error { c.pickBack(); return nil }},
		{label: "Fewer", value: p.text(n - 1), dim: !p.fits(n - 1), run: step(-1)},
		{label: "More", value: p.text(n + 1), dim: !p.fits(n + 1), run: step(1)},
		{},
		{label: fmt.Sprintf("Trig on %d", n), value: p.text(n), dim: !p.fits(n), run: func() error { return c.pickUse(n) }},
	}
}

// pickCancelled is the notice of a picker left without a trigger.
const pickCancelled = "Pick cancelled: the trigger is as it was"

// pickUseKey is the Adjust push in the picker: F5, trigger on the picked
// units; a refusal says why and the picker stays open.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) pickUseKey() {
	c.mu.Lock()
	n := c.ui.pick.count()
	c.mu.Unlock()
	if err := c.pickUse(n); err != nil {
		c.toast(err.Error(), 2000*time.Millisecond)
	}
}

// pickBack is F1 in the picker: close it unused, with a notice.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) pickBack() {
	c.pickCancel()
	c.toast(pickCancelled, noticeFor)
}

// pickMove moves the first byte by n units, back for n below 0.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) pickMove(n int) {
	c.mu.Lock()
	p := &c.ui.pick
	for range max(n, -n) {
		from, to := p.unitAt(p.start)
		at := to
		if n < 0 {
			at = max(from-1, 0)
		}
		if at >= len(p.toks) {
			break
		}
		if at, _ = p.unitAt(at); at == p.start {
			break // the first one: no more turns to take
		}
		p.start = at
	}
	c.mu.Unlock()
}

// pickCancel closes the picker without a change or a notice (the caller
// says what happened).
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) pickCancel() {
	c.mu.Lock()
	if c.ui.wpick {
		c.ui.wpick, c.ui.pick = false, pickState{}
	} else if c.ui.sub == subPick {
		c.ui.sub, c.ui.pick = subNone, pickState{}
	}
	c.mu.Unlock()
}

// pickUse triggers on n bytes from the highlighted one: it sets the match
// and switches the trigger to Serial.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) pickUse(n int) error {
	c.mu.Lock()
	p := c.ui.pick
	c.mu.Unlock()
	if p.endOf(n) > len(p.toks) {
		return errors.New("not enough bytes after the highlighted one")
	}
	if !p.fits(n) {
		return errors.New("the trigger cannot match these bytes")
	}
	var toks []string
	for _, t := range p.toks[p.start:p.endOf(n)] {
		toks = append(toks, t.Text)
	}
	if err := c.chooseMatch(toks); err != nil {
		return err
	}
	c.pickCancel()
	if err := c.armSerial(); err != nil {
		return err
	}
	c.toast("TRIG ON "+matchWords(toks), 1600*time.Millisecond)
	return nil
}
