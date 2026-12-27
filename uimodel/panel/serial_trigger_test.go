// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
)

// The serial trigger is the TRIG tab's fifth Type; it decodes with the BUS
// tab's bus (one bus, set once, any of the decoders), the BUS tab's Match
// bytes row and the pickers set its match, and Serial refuses without a bus.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-212
func TestSerialTriggerType(t *testing.T) {
	c, eng, _ := newC(t)
	if res := c.SheetSet("trig.type", nil, "Serial"); res.OK || !strings.Contains(res.Error, "decode is off") || eng.stats.SerialMode != 0 {
		t.Fatalf("Serial with decode off: %+v", res)
	}
	c.SheetSet("bus.protocol", nil, "UART")
	if res := c.SheetSet("trig.type", nil, "Serial"); !res.OK || eng.stats.SerialMode == 0 || eng.stats.TrigType != 0 {
		t.Fatalf("Serial not armed: %+v mode %d type %d", res, eng.stats.SerialMode, eng.stats.TrigType)
	}
	if p := eng.SerialConfig(); p.Proto != 1 || len(p.Bytes) != 0 || p.Addr != -1 || p.RW != 2 {
		t.Fatalf("armed params %+v", p)
	}
	if rowText(c, "trig.type") != "Serial" || rowText(c, "bus.match") != "any byte" || rowText(c, "bus.trigger_on") != "On" {
		t.Fatalf("rows: type %q match %q on %q", rowText(c, "trig.type"), rowText(c, "bus.match"), rowText(c, "bus.trigger_on"))
	}
	if rowByID["trig.edge"].relevant(c.snap()) {
		t.Fatal("Source/slope in use while Serial uses the BUS lines")
	}
	c.SheetSet("bus.match", nil, "48 69")
	if p := eng.SerialConfig(); !reflect.DeepEqual(p.Bytes, []int{0x48, 0x69}) {
		t.Fatalf("match %+v", p)
	}
	c.SheetSet("bus.match", nil, "any byte")
	if p := eng.SerialConfig(); len(p.Bytes) != 0 || rowText(c, "bus.match") != "any byte" {
		t.Fatalf("cleared match %+v", p)
	}
	c.SheetSet("bus.protocol", nil, "I2C") // the bus is shared: the trigger follows
	c.SheetSet("bus.i2c_address", nil, "0x50")
	if p := eng.SerialConfig(); p.Proto != 2 || p.Addr != 0x50 || c.decChA == c.decChB {
		t.Fatalf("I2C: %+v roles %d/%d", p, c.decChA, c.decChB)
	}
	c.SheetSet("bus.protocol", nil, "SPI") // the I2C address is kept for when the bus is I2C again
	if p := eng.SerialConfig(); p.Proto != 3 || p.Addr != 0x50 || p.ChA != c.decChA || p.ChB != c.decChB {
		t.Fatalf("SPI: %+v (decode roles %d/%d)", p, c.decChA, c.decChB)
	}
	if r := rowModel(c.snap(), rowByID["bus.i2c_address"]); r.Text != "0x50" || r.Available {
		t.Fatalf("the I2C address on SPI: %+v", r)
	}
	// Every bus has a matcher (the packet and line FPGA images): the trigger
	// follows a Manchester bus, decoded as BUS decodes it (IEEE, MSB first),
	// and a CAN bus at its bit rate.
	c.SheetSet("bus.protocol", nil, "Manch")
	if p := eng.SerialConfig(); eng.stats.SerialMode == 0 || p.Proto != 4 || !p.MSB || !p.IEEE || p.HaveThr {
		t.Fatalf("Manchester: mode %d %+v", eng.stats.SerialMode, p)
	}
	c.SheetSet("bus.protocol", nil, "CAN")
	c.mu.Lock()
	c.decBaud = 500000
	c.mu.Unlock()
	c.syncSerialBus()
	if p := eng.SerialConfig(); eng.stats.SerialMode == 0 || p.Proto != 6 || p.Baud != 500000 || !p.MSB {
		t.Fatalf("CAN: mode %d %+v", eng.stats.SerialMode, p)
	}
	c.SheetSet("bus.protocol", nil, "Off") // no bus: disarmed
	if eng.stats.SerialMode != 0 {
		t.Fatal("decode off left the serial trigger armed")
	}
	c.SheetSet("bus.protocol", nil, "UART")
	c.SheetSet("trig.type", nil, "Serial")
	c.SheetSet("trig.type", nil, "Edge")
	if eng.stats.SerialMode != 0 || eng.stats.TrigType != 0 {
		t.Fatalf("Serial -> Edge: mode %d type %d", eng.stats.SerialMode, eng.stats.TrigType)
	}
}

// No match bytes is any byte: arming on an I2C address alone keeps the address
// and the direction, from the rows, the match editor's CLR and OK, a restart or
// a recalled setup, and an AUTO that was cancelled.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214
func TestSerialTriggerArmsOnTheAddressAlone(t *testing.T) {
	rig := func() (*Controller, *fakeEng) {
		c, eng, _ := newC(t)
		c.SheetSet("bus.protocol", nil, "I2C")
		c.SheetSet("bus.i2c_address", nil, "0x50")
		return c, eng
	}
	kept := func(how string, eng *fakeEng) {
		t.Helper()
		p := eng.SerialConfig()
		if eng.stats.SerialMode == 0 || p.Addr != 0x50 || len(p.Bytes) != 0 || len(p.Pattern) != 0 {
			t.Errorf("%s: armed %d on %+v, want address 0x50 and any byte", how, eng.stats.SerialMode, p)
		}
	}
	c, eng := rig()
	if res := c.SheetSet("bus.trigger_on", nil, "On"); !res.OK {
		t.Fatal(res.Error)
	}
	kept("Trigger on it", eng)
	saved := c.SettingsView()
	entry := c.autoEntryNow()

	c, eng = rig()
	c.SheetSet("trig.type", nil, "Serial")
	kept("Type Serial", eng)

	c, eng = rig()
	c.openMatchSub()
	c.mu.Lock()
	c.kb.toks, c.kb.cur = nil, 0 // CLR
	c.mu.Unlock()
	if err := c.matchOK(); err != nil {
		t.Fatal(err)
	}
	kept("the match editor", eng)

	c, eng, _ = newC(t)
	c.ApplySettingsView(saved)
	kept("a recalled setup", eng)

	c, eng = rig()
	c.restoreAuto(entry, true)
	kept("a cancelled AUTO", eng)
}

// Auto fills in the bus it found, and the serial trigger arms on those
// settings as they stand.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214, REQ-DSO-222
func TestSerialTriggerArmsOnWhatAutoFilledIn(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	r.show(uartFrame([]string{"Hi\r\n"}, 115200, 200e-6, 200e-9, 20000))
	c.SheetSet("bus.protocol", nil, "Auto")
	if !strings.Contains(c.View().Notice, "AUTO: UART 115200") {
		t.Fatalf("notice %q", c.View().Notice)
	}
	if res := c.SheetSet("trig.type", nil, "Serial"); !res.OK || c.decProto != framecalc.ProtoUART || r.eng.stats.SerialMode == 0 ||
		r.eng.SerialConfig().Baud != 115200 {
		t.Fatalf("Auto + Serial: %+v proto %d %+v", res, c.decProto, r.eng.SerialConfig())
	}
}

// An engine without the serial trigger has no Serial type.
// TRLC-LINKS: REQ-DSO-013
func TestSerialTriggerAbsent(t *testing.T) {
	_, base, fe := newC(t)
	c := newCtl(plainEng{base}, fe, testTdivs, 500e-6, t.Logf)
	c.SheetSet("bus.protocol", nil, "UART")
	if res := c.SheetSet("trig.type", nil, "Serial"); res.OK || !strings.Contains(res.Error, "no serial trigger") {
		t.Fatalf("Serial without a serial trigger: %+v", res)
	}
	if rowText(c, "bus.match") != "any byte" {
		t.Fatal("match row")
	}
}

// The match editor: hex digits pair into bytes, ? makes a nibble wildcard,
// the text keys insert characters, the special keys insert ?? and ERR, and
// OK arms exactly what the web's syntax would. Adjust moves the key,
// Position the cursor; S/DIV and Menu On/Off discard (a full-screen keyboard
// over the BUS tab).
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214
func TestMatchEditor(t *testing.T) {
	c, eng, _ := newC(t)
	c.SheetSet("bus.protocol", nil, "UART")
	c.SheetSet("bus.match", nil, "55")
	c.SheetSet("trig.type", nil, "Serial")
	press(t, c, "utility")
	goRow(t, c, "bus.match")
	pickKey(t, c, "Edit bytes")
	m := c.MatchEditor()
	if !m.Open || len(m.Toks) != 1 || m.Toks[0] != "55" || m.Cur != 1 || c.PanelStatus().Mode != "editor" {
		t.Fatalf("editor opened as %+v", m)
	}
	key := func(row, col int) { // highlight a key with Adjust and type it
		t.Helper()
		g := kbGrid(c.kb.set, c.kb.proto)
		want := 0
		for r := range row {
			want += len(g[r])
		}
		want += col
		cur := 0
		for r := range c.kb.row {
			cur += len(g[r])
		}
		cur += c.kb.col
		turn(c, "adjust", want-cur)
		if c.kb.row != row || c.kb.col != col {
			t.Fatalf("Adjust reached %d/%d, want %d/%d", c.kb.row, c.kb.col, row, col)
		}
		press(t, c, "adjustpush")
	}
	key(1, 4) // A
	key(0, 0) // 0 -> "A0"
	key(1, 4) // A
	key(2, 4) // ? -> "A?"
	key(2, 5) // ??
	tdiv := eng.Snapshot().TdivS
	turn(c, "horizpos", -1) // the cursor back one
	turn(c, "horizpos", 1)
	if eng.Snapshot().TdivS != tdiv || c.MatchEditor().Cur != 4 {
		t.Fatalf("Position moved the timebase or lost the cursor: %d", c.MatchEditor().Cur)
	}
	pickKey(t, c, "Keys") // Text
	key(2, 8)             // 'H' (0x48)
	pickKey(t, c, "Keys") // Special
	key(0, 1)             // ERR
	turn(c, "horizpos", -1)
	pickKey(t, c, "Delete") // drops 'H' before the cursor
	if m := c.MatchEditor(); strings.Join(m.Toks, " ") != "55 A0 A? ?? ERR" || m.Cur != 4 {
		t.Fatalf("tokens %v cursor %d", m.Toks, m.Cur)
	}
	pickKey(t, c, "OK")
	want := []engine.PatternElem{
		{Kind: 2, Value: 0x55, Mask: 0xff},
		{Kind: 2, Value: 0xa0, Mask: 0xff},
		{Kind: 2, Value: 0xa0, Mask: 0xf0},
		{Kind: 2, Mask: 0},
		{Kind: 4},
	}
	if p := eng.SerialConfig(); !reflect.DeepEqual(p.Pattern, want) || len(p.Bytes) != 0 {
		t.Fatalf("armed %+v, want %+v", p, want)
	}
	if st := c.PanelStatus(); c.MatchEditor().Open || st.Mode != "sheet" || st.Sheet.Row.ID != "bus.match" {
		t.Fatal("OK did not return to the Match bytes row")
	}
	pickKey(t, c, "Edit bytes") // reopen: the armed pattern loads back
	pickKey(t, c, "Delete")
	turn(c, "tdiv", 1) // S/DIV: another tab, the edit discarded
	if c.MatchEditor().Open || len(eng.SerialConfig().Pattern) != 5 {
		t.Fatalf("leaving the tab applied or kept the editor: %+v", eng.SerialConfig())
	}
	if b, p, _ := compileTokens([]string{"48", "69", "5"}, 0xff); len(p) != 0 || !reflect.DeepEqual(b, []int{0x48, 0x69, 0x05}) {
		t.Fatalf("plain hex compiled to %v %v", b, p)
	}
}

// The match editor offers, and takes, only the tokens the receivers of the bus
// send; the touch layout's error key and a typed match are refused in the same
// words.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-413
func TestMatchTokensOfTheBus(t *testing.T) {
	c, eng, _ := newC(t)
	for _, x := range []struct {
		row, keys string
		refused   []string
	}{
		{"UART", "?? ERR", []string{"SOF", "SOF 12", "CMD"}},
		{"I2C", "?? SOF", []string{"ERR", "12 ERR"}},
		{"1553", "?? ERR CMD", []string{"SOF"}},
		{"MIDI", "?? ERR STS", []string{"SOF 90"}},
		{"CAN", "?? ERR SOF", []string{"CMD"}},
		{"LIN", "?? SOF", []string{"ERR", "12 SOF"}},
	} {
		if r := c.SheetSet("bus.protocol", nil, x.row); !r.OK {
			t.Fatalf("%s: %+v", x.row, r)
		}
		c.openMatchSub()
		if got := strings.Join(kbGrid(kbSpecial, c.kb.proto)[0], " "); got != x.keys {
			t.Errorf("%s offers %q, want %q", x.row, got, x.keys)
		}
		c.matchCancel()
		if r := c.SheetSet("bus.match", nil, "12 34"); !r.OK {
			t.Fatalf("%s: %+v", x.row, r)
		}
		for _, m := range x.refused {
			if r := c.SheetSet("bus.match", nil, m); r.OK || !strings.Contains(r.Error, strings.Fields(m)[len(strings.Fields(m))-1]) && !strings.Contains(r.Error, "SOF") {
				t.Errorf("%s takes the match %q: %+v", x.row, m, r)
			}
		}
		if p := eng.SerialConfig(); len(p.Pattern) != 0 || len(p.Bytes) == 0 {
			t.Errorf("%s: a match refused replaced the one before it: %+v", x.row, p)
		}
	}
	c.SheetSet("bus.protocol", nil, "I2C")
	if err := c.setMatch(hdMatch{proto: c.snap().decProto, addr: -1, rw: 2, err: true}); err == nil || !strings.Contains(err.Error(), "ERR") {
		t.Errorf("the touch layout's error key on I2C: %v", err)
	}
}

// The BUS workspace's picker: the decoded bytes of the listed packets, the
// selected packet's first byte highlighted, More and Fewer choose 1..4 bytes
// from it and F5 triggers on them (setting the match and the type Serial); the sheet's From screen
// picks the same way.
// TRLC-LINKS: REQ-DSO-214
func TestBytePickers(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	uart := func() { r.show(uartFrame([]string{"Hi!\r\n", "OK\r\n"}, 460800, 100e-6, 100e-9, 20000)) }
	uart()
	press(t, c, "f2", "adjustpush")
	uart()
	turn(c, "adjust", 1) // the second packet: "OK\r\n"
	press(t, c, "adjustpush")
	st := c.PanelStatus()
	if st.Mode != "picker" || st.Picker.Tokens[st.Picker.Cursor] != "4F" || st.FKeys[4].Value != "4F" || st.FKeys[2].Value != "4F 4B" {
		t.Fatalf("picker at %d of %v, keys %+v", st.Picker.Cursor, st.Picker.Tokens, st.FKeys)
	}
	turn(c, "horizpos", 1) // the first byte one on: 4B
	pickKey(t, c, "More")
	pickKey(t, c, "More")
	pickKey(t, c, "Trig on 3")
	if p := r.eng.SerialConfig(); !reflect.DeepEqual(p.Bytes, []int{0x4B, 0x0D, 0x0A}) || r.eng.stats.SerialMode == 0 {
		t.Fatalf("picked %+v mode %d", p, r.eng.stats.SerialMode)
	}
	if st := c.PanelStatus(); st.Mode != "workspace" || !strings.HasPrefix(c.View().Bus.Right, "TRIG ON 4B 0D 0A") {
		t.Fatalf("after the pick: %s %q", st.Mode, c.View().Bus.Right)
	}
	press(t, c, "adjustpush", "f1") // Cancel keeps the match
	if p := r.eng.SerialConfig(); len(p.Bytes) != 3 {
		t.Fatalf("cancel changed the match: %+v", p)
	}
	press(t, c, "utility")
	goRow(t, c, "bus.match")
	pickKey(t, c, "From screen")
	if st := c.PanelStatus(); st.Mode != "picker" || st.Picker.Tokens[st.Picker.Cursor] != "48" {
		t.Fatalf("sheet picker %+v", st.Picker)
	}
	pickKey(t, c, "More")
	pickKey(t, c, "Trig on 2")
	if p := r.eng.SerialConfig(); !reflect.DeepEqual(p.Bytes, []int{0x48, 0x69}) {
		t.Fatalf("sheet pick %+v", p)
	}
	if st := c.PanelStatus(); st.Mode != "sheet" || st.Sheet.Row.ID != "bus.match" {
		t.Fatalf("after the sheet pick: %s", st.Mode)
	}
}

// OK's notice names the match the trigger now holds: a lone typed nibble is
// the byte 0A, so "55 0A", not "55 A".
// TRLC-LINKS: REQ-DSO-013
func TestMatchEditorOKNamesTheArmedMatch(t *testing.T) {
	c, _, _ := newC(t)
	c.SheetSet("bus.protocol", nil, "UART")
	c.SheetSet("bus.match", nil, "55")
	c.SheetSet("trig.type", nil, "Serial")
	press(t, c, "utility")
	goRow(t, c, "bus.match")
	pickKey(t, c, "Edit bytes")
	c.mu.Lock()
	c.kb.toks, c.kb.cur = []string{"55", "A"}, 2
	c.mu.Unlock()
	pickKey(t, c, "OK")
	if n := c.View().Notice; n != "TRIG ON 55 0A" {
		t.Fatalf("OK's notice %q", n)
	}
}

// Bit order is SPI's row: an SPI bus read least significant bit first leaves
// the Manchester or CAN bus set next decoded and matched most significant bit
// first, as BUS decodes it.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-222
func TestSerialTriggerBitOrderIsSPIs(t *testing.T) {
	c, eng, _ := newC(t)
	c.SheetSet("bus.protocol", nil, "SPI")
	c.SheetSet("bus.bit_order", nil, "LSB first")
	c.SheetSet("trig.type", nil, "Serial")
	if p := eng.SerialConfig(); eng.stats.SerialMode == 0 || p.Proto != 3 || p.MSB {
		t.Fatalf("SPI LSB first: mode %d %+v", eng.stats.SerialMode, p)
	}
	for _, proto := range []string{"Manch", "CAN", "UART"} {
		c.SheetSet("bus.protocol", nil, proto)
		if p := eng.SerialConfig(); eng.stats.SerialMode == 0 || !p.MSB {
			t.Fatalf("%s after SPI LSB first: matched least significant bit first, BUS decodes it MSB first: %+v", proto, p)
		}
		c.SheetSet("bus.protocol", nil, "SPI")
		if p := eng.SerialConfig(); p.MSB {
			t.Fatalf("back on SPI: its LSB first lost %+v", p)
		}
	}
}

// The match editor's title names the bus the match is for, every decoder's.
// TRLC-LINKS: REQ-DSO-013
func TestMatchEditorNamesTheBus(t *testing.T) {
	for _, proto := range []string{
		"UART", "I2C", "SPI", "Manch", "SENT", "CAN", "1553", "ARINC", "USB", "FlexRay",
		"LIN", "DMX512", "MIDI", "Modbus", "1-Wire", "WS281x", "DHT", "CEC", "J1850", "IR NEC", "IR Sony", "IR RC-5",
		"IR RC-6", "DALI", "USB PD", "S/PDIF", "PS/2", "SWD", "MDIO", "Wiegand",
	} {
		c, _, _ := newC(t)
		c.SheetSet("bus.protocol", nil, proto)
		c.SheetSet("trig.type", nil, "Serial")
		press(t, c, "utility")
		goRow(t, c, "bus.match")
		pickKey(t, c, "Edit bytes")
		if m := c.MatchEditor(); !m.Open || m.Proto != proto {
			t.Fatalf("the editor of a %s match is titled %q", proto, m.Proto)
		}
	}
}

// A match in units wider than a byte, as a page or SCPI sets it, stands in the
// editor whole, and OK arms the match that was set.
// TRLC-LINKS: REQ-DSO-013
func TestWideMatchSurvivesTheEditor(t *testing.T) {
	unit := func(v, m int) engine.PatternElem {
		return engine.PatternElem{Kind: engine.PatternData, Value: v, Mask: m}
	}
	for _, c := range []struct {
		proto, bits int
		bytes       []int
		pattern     []engine.PatternElem
		want        string
	}{
		{engine.SerMIL1553, 0, []int{0x1234, 0x5AA5}, nil, "12 34 5A A5"},
		{engine.SerMIL1553, 0, nil, []engine.PatternElem{unit(engine.MILCommand, engine.MILCommand), unit(0x12, 0xffff), unit(0, 0), unit(0x1204, 0xff0f)}, "CMD 00 12 ?? ?? 12 ?4"},
		{engine.SerARINC, 0, []int{0x5ABCD}, nil, "05 AB CD"},
		{engine.SerARINC, 0, nil, []engine.PatternElem{unit(0x5ABC0, 0x7fff0)}, "05 AB C?"},
		{engine.SerMDIO, 0, []int{0x7900}, nil, "79 00"},
		{engine.SerCJTAG, 0, []int{0x12345678}, nil, "12 34 56 78"},
		{engine.SerUART, 9, []int{0x1FF, 0x55}, nil, "1FF 55"},
		{engine.SerUART, 9, nil, []engine.PatternElem{unit(0x155, 0x1ff), unit(0x105, 0x10f), {Kind: engine.PatternError}}, "155 1?5 ERR"},
		{engine.SerUART, 9, nil, []engine.PatternElem{unit(0x55, 0x1ff), unit(0x55, 0xff), unit(0x100, 0x100)}, "55 ?55 1??"},
		{engine.SerUART, 8, []int{0x55, 0xAA}, nil, "55 AA"},
	} {
		p := engine.SerialParams{Proto: c.proto, Bits: c.bits, Bytes: c.bytes, Pattern: c.pattern}
		toks := tokensOf(p)
		if got := strings.Join(toks, " "); got != c.want {
			t.Errorf("protocol %d: the editor shows %q, want %q", c.proto, got, c.want)
			continue
		}
		q := p
		var err error
		if q.Bytes, q.Pattern, err = compileTokens(toks, engine.TokenMask(p)); err != nil {
			t.Fatal(err)
		}
		in := func(p engine.SerialParams) []engine.PatternElem {
			es := slices.Clone(engine.PatternOf(engine.JoinUnits(p)))
			for i := range es {
				if es[i].Mask != engine.MILCommand {
					es[i].Mask &= engine.UnitMask(p)
				}
			}
			return es
		}
		if a, b := in(p), in(q); !slices.Equal(a, b) {
			t.Errorf("protocol %d: %q arms %+v, was %+v", c.proto, toks, b, a)
		}
	}
}
