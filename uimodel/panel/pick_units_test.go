// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"slices"
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// The byte picker offers whole units of the buses whose matcher takes words:
// an ARINC 429 field is three of the BUS table's bytes, a MIL-1553 word two.
// "Trig on 2" on the ARINC words 00 AB CD / 01 23 45 offered "00 AB" (read as
// the field 0xAB: nothing triggered); an ARINC match is one whole word (each
// word is a frame of its own), and so is a MIL-1553 one: a scope's receiver
// takes one word, and two waited for ever.
// TRLC-LINKS: REQ-DSO-214
func TestPickerOffersWholeWords(t *testing.T) {
	c, _, _ := newC(t)
	c.mu.Lock()
	c.ui.pick = pickFrom([][]string{{"00", "AB", "CD"}, {"01", "23", "45"}}, []bool{true, true}, 0, "arinc429")
	c.mu.Unlock()
	keys := c.pickKeys(c.snap())
	if keys[4].value != "00 AB CD" || keys[4].dim || !keys[1].dim || !keys[2].dim {
		t.Fatalf("ARINC picker keys %q (dim %v), 2 words dim %v: one word only", keys[4].value, keys[4].dim, keys[2].dim)
	}
	c.pickMove(1)
	if keys := c.pickKeys(c.snap()); keys[4].value != "01 23 45" {
		t.Fatalf("Adjust moves a word: the pick %q, want 01 23 45", keys[4].value)
	}
	c.mu.Lock()
	c.ui.pick = pickFrom([][]string{{"A5", "5A"}, {"5A", "A5"}}, []bool{true, true}, 0, "mil1553")
	c.mu.Unlock()
	if keys := c.pickKeys(c.snap()); keys[4].value != "A5 5A" || !keys[2].dim {
		t.Fatalf("MIL-1553 picker keys %q %q", keys[4].value, keys[2].value)
	}
	if pickUnitOf("uart") != 1 {
		t.Fatal("a UART is picked byte by byte")
	}
	// an SWD transfer: its request, its acknowledge, its data word
	c.mu.Lock()
	c.ui.pick = pickFrom([][]string{{"A5", "01", "2B", "A0", "14", "77"}, {"81", "02"}}, []bool{true, true}, 0, "swd")
	c.mu.Unlock()
	var got []string
	for range 6 {
		keys := c.pickKeys(c.snap())
		got = append(got, keys[4].value)
		c.pickMove(1)
	}
	if want := []string{"A5", "01", "2B A0 14 77", "81", "02", "02"}; !slices.Equal(got, want) {
		t.Fatalf("SWD's units: %q, want %q", got, want)
	}
	c.mu.Lock()
	c.ui.pick.start, c.ui.pick.n = 0, 3
	c.mu.Unlock()
	if keys := c.pickKeys(c.snap()); keys[4].value != "A5 01 2B A0 14 77" || !keys[2].dim {
		t.Fatalf("a whole transfer: %q, one more dim %v", keys[4].value, keys[2].dim)
	}
	c.mu.Lock()
	c.ui.pick = pickFrom([][]string{{"01", "02", "03", "04", "05"}}, []bool{true}, 0, "cjtag")
	c.mu.Unlock()
	if keys := c.pickKeys(c.snap()); !keys[4].dim {
		t.Fatalf("a scan of 40 bits is offered as %q", keys[4].value)
	}
}

// The touch view's "Trigger on" key takes whole units of the packet, as many
// as the trigger can meet: SWD's four bytes A5 01 2B A0 armed a match that
// never fired.
// TRLC-LINKS: REQ-DSO-413
func TestTriggerOnTakesWholeUnits(t *testing.T) {
	for _, c := range []struct {
		proto string
		bytes []byte
		want  int
	}{
		{"uart", []byte{1, 2, 3, 4, 5}, 4},
		{"swd", []byte{0xA5, 1, 0x2B, 0xA0, 0x14, 0x77}, 2},
		{"swd", []byte{0xA5, 2}, 2},
		{"spdif", []byte{0x12, 0x34, 0x56, 0x78, 0x9A, 0xBC}, 3},
		{"mil1553", []byte{8, 0x21, 0x12, 0x34}, 2},
		{"cjtag", []byte{0x12, 0x34, 0x56, 0x78}, 4},
		{"cjtag", []byte{1, 2, 3, 4, 5}, 0},
		{"mdio", []byte{0x60, 0x82, 0x79, 0x6D}, 4},
		{"arinc429", []byte{0, 0xAB, 0xCD}, 3},
	} {
		p := Packet{Bytes: c.bytes}
		if m := hdMatchOf(c.proto, 0, &p); m.n != c.want {
			t.Errorf("%s % X: %d bytes, want %d", c.proto, c.bytes, m.n, c.want)
		}
	}
	bad := Packet{Bytes: []byte{0x60, 0x82, 0x79, 0x6D}, ByteErr: []bool{false, false, false, true}}
	if m := hdMatchOf("mdio", 0, &bad); m.n != 2 {
		t.Errorf("a word read half wrong: %d bytes", m.n)
	}
}

// The picker opens on the packet chosen in a list of any length, with whole
// packets around it.
// TRLC-LINKS: REQ-DSO-214
func TestPickerOpensOnTheChosenPacket(t *testing.T) {
	r := newViewRig(t)
	const packets, long = 40, 10
	var msgs []string
	for i := range packets {
		msgs = append(msgs, string([]byte{byte(i), 1, 2, 3, 4, 5, 6, 7, 8, 9}))
	}
	r.show(uartFrame(msgs, 115200, 400e-6, 1e-6, 60000))
	set(t, r.c, "bus.protocol", "UART")
	set(t, r.c, "bus.baud", "115200")
	press(t, r.c, "f2")
	r.show(uartFrame(msgs, 115200, 400e-6, 1e-6, 60000))
	for _, at := range []int{0, 1, 34, packets - 1} {
		r.c.amu.Lock()
		rows := len(r.c.ana.list.Rows())
		r.c.ana.list.Select(at)
		r.c.amu.Unlock()
		if rows != packets {
			t.Fatalf("%d packets listed, want %d", rows, packets)
		}
		r.c.openPickWS()
		p := r.c.snap().ui.pick
		if got := p.text(2); got != hexTok[at]+" 01" {
			t.Errorf("packet %d chosen: the picker opens on %q", at+1, got)
		}
		if len(p.toks)%long != 0 || len(p.toks) < pickBytes-long || len(p.toks) > pickBytes {
			t.Errorf("packet %d chosen: %d bytes offered", at+1, len(p.toks))
		}
	}
}

// With nothing but packets the record cuts, Adjust goes through them and the
// picker opens on the one chosen, while captures go on.
// TRLC-LINKS: REQ-DSO-214
func TestCutPacketsAreChosen(t *testing.T) {
	r := newViewRig(t)
	set(t, r.c, "bus.protocol", "UART")
	set(t, r.c, "bus.baud", "115200")
	press(t, r.c, "f2")
	// the end of one message, a pause, the start of the next
	whole := uartFrame([]string{"ABCDEFGHIJKLMNOP"}, 115200, 1.5e-3, 1e-6, 8000)
	const from, n = 700, 3400
	cut := func() *sample.Frame {
		f := *whole
		f.WinPoints, f.TriggerAt = n, n/2
		f.Snapshot.TdivS = n * 1e-6 / 10
		f.Traces = []sample.Trace{{Codes8: whole.Traces[0].Codes8[from : from+n], Valid: n}, {Ch: 1, Codes8: whole.Traces[1].Codes8[from : from+n], Valid: n}}
		return &f
	}
	r.show(cut())
	r.c.amu.Lock()
	rows, _, partial := busShown(r.c.snap(), &r.c.ana)
	r.c.amu.Unlock()
	if len(rows) != 2 || !partial {
		t.Fatalf("%d packets, cut only: %v", len(rows), partial)
	}
	chosen := func() Packet {
		p, ok := r.c.selectedPacket()
		if !ok {
			t.Fatal("no packet chosen")
		}
		return p
	}
	r.c.busAdjust(1)
	if p := chosen(); p.I0 != rows[1].I0 {
		t.Fatalf("a turn on: the packet at %d is chosen, want the one at %d", p.I0, rows[1].I0)
	}
	r.c.openPickWS()
	if p := r.c.snap().ui.pick; p.toks[p.start].Text != hexTok[rows[1].Bytes[0]] {
		t.Errorf("the picker opens on %q, want % X", p.toks[p.start].Text, rows[1].Bytes)
	}
	r.c.busAdjust(-1)
	if p := chosen(); p.I0 != rows[0].I0 {
		t.Errorf("a turn back: the packet at %d is chosen, want the one at %d", p.I0, rows[0].I0)
	}
}

// The picker reads the packets and the name of their bus in one hold of the
// analysis: a capture analysed meanwhile (run under -race) changes neither.
// TRLC-LINKS: REQ-DSO-214
func TestPickerWhileCapturesAreRead(t *testing.T) {
	r := newViewRig(t)
	f := uartFrame([]string{"Hi", "Yo"}, 115200, 400e-6, 1e-6, 20000)
	set(t, r.c, "bus.protocol", "UART")
	set(t, r.c, "bus.baud", "115200")
	press(t, r.c, "f2")
	r.show(f)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 20 {
			r.c.amu.Lock()
			r.c.ana.res.Proto = "uart"
			r.c.amu.Unlock()
		}
	}()
	for range 20 {
		r.c.openPickWS()
	}
	<-done
	if p := r.c.snap().ui.pick; p.proto != "uart" {
		t.Errorf("the picker is of %q", p.proto)
	}
}
