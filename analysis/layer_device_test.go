// ENGMODEL-OWNER-UNIT: FU-DSO-ANALYSIS

package analysis

import (
	"slices"
	"testing"
)

// TestLayersOnDeviceTraffic: what a programmer, a flash driver and a trace
// port really send reads as what it is: an AVR's fuses are no chip erase, a
// flash in four-byte mode shows its whole address, an ITM's global timestamps
// take none of the trace after them, and a TPIU burst keeps what came before
// its last synchronization. TestJSLayerParity holds the browser to the same.
// TRLC-LINKS: REQ-DSO-242, REQ-DSO-244
func TestLayersOnDeviceTraffic(t *testing.T) {
	type tx struct {
		b    []byte
		note string // "!" before it: flagged
	}
	sync := []byte{0xff, 0xff, 0xff, 0x7f}
	text := func(s string) []byte {
		items := []tpiuItem{{id: 1}}
		for _, c := range []byte(s) {
			items = append(items, tpiuItem{b: 1}, tpiuItem{b: c})
		}
		return tpiuFrame(items)
	}
	hello, world := text("HELLOWO"), text("RLD!RLD")
	for name, c := range map[string]struct {
		id, bus string
		txs     []tx
	}{
		"avr": {"avrisp", "spi", []tx{
			{[]byte{0xac, 0x80, 0, 0}, "CHIP ERASE"},
			{[]byte{0xac, 0xa0, 0, 0x62}, "WRITE FUSE = 62"},
			{[]byte{0xac, 0xa8, 0, 0xd9}, "WRITE HIGH FUSE = D9"},
			{[]byte{0xac, 0xa4, 0, 0xff}, "WRITE EXT FUSE = FF"},
			{[]byte{0xac, 0xe0, 0, 0xfc}, "WRITE LOCK = FC"},
			{[]byte{0x20, 0x12, 0x34, 0}, "READ FLASH L 0x1234"},
			{[]byte{0x28, 0x01, 0x23, 0}, "READ FLASH H 0x123"},
			{[]byte{0x40, 0, 0x3f, 0xab}, "LOAD PAGE L 0x3F = AB"},
			{[]byte{0x4c, 0, 0x20, 0}, "WRITE PAGE AT 0x020"},
			{[]byte{0x4c, 0x3f, 0xc0, 0}, "WRITE PAGE AT 0x3FC0"},
			{[]byte{0xc0, 1, 0x05, 0x77}, "WRITE EEPROM 0x105 = 77"},
			{[]byte{0xf0, 0, 0, 0}, "POLL READY"},
		}},
		"flash": {"spiflash", "spi", []tx{
			{[]byte{0x03, 0x00, 0x12, 0x34, 0x56}, "READ 0x001234, 1 byte"},
			{[]byte{0x13, 0x00, 0x12, 0x34, 0x56, 0, 0}, "READ4B 0x00123456, 2 bytes"},
			{[]byte{0x12, 0x01, 0x12, 0x34, 0x00, 1, 2}, "PP4B 0x01123400, 2 bytes: 01 02"},
			{[]byte{0xb7}, "EN4B"},
			{[]byte{0x03, 0x00, 0x12, 0x34, 0x56}, "READ 0x00123456"},
			{[]byte{0x03, 0xf0, 0x12, 0x34, 0x56, 0, 0}, "READ 0xF0123456, 2 bytes"},
			{[]byte{0x20, 0xf1, 0x00, 0x10, 0x00}, "SE 4K 0xF1001000"},
			{[]byte{0x5a, 0, 0, 0x10, 0, 1, 2}, "RDSFDP 0x000010, 2 bytes"},
			{[]byte{0xe9}, "EX4B"},
			{[]byte{0x20, 0x00, 0x10, 0x00}, "SE 4K 0x001000"},
			{[]byte{0x50}, "VSRWREN"},
			{[]byte{0x32, 0, 0x10, 0, 1, 2, 3}, "QPP 0x001000, 12 bytes on four lines"},
		}},
		"itm": {"arm_itm", "uart", []tx{
			{[]byte{0x01, 0x41, 0x94, 0x81, 0x02, 0x01, 0x42}, "ITM ch0 'A' GTS 257 ch0 'B'"},
			{[]byte{0x94, 0x81, 0x82, 0x03, 0x01, 0x43}, "ITM GTS 49409 ch0 'C'"},
			{[]byte{0x94, 0xff, 0xff, 0xff, 0x7f, 0x01, 0x43}, "ITM GTS 67108863 ch0 'C'"},
			{[]byte{0xb4, 0x82, 0x80, 0x80, 0x00, 0x01, 0x44}, "ITM GTS HIGH 2 ch0 'D'"},
			{[]byte{0x01, 0x41, 0x94, 0x81}, "!ITM ch0 'A' GTS (cut)"},
		}},
		"tpiu": {"arm_tpiu", "uart", []tx{
			{slices.Concat(sync, hello, sync, world), "TPIU ITM ch0 'HELLOWORLD!RLD'"},
			{slices.Concat(hello, sync, world), "TPIU ITM ch0 'HELLOWORLD!RLD'"},
			{slices.Concat(hello[11:], hello, sync, world), "!TPIU ITM ch0 'HELLOWORLD!RLD' (frame cut)"},
			{slices.Concat(sync, hello[:9], sync, world), "!TPIU ITM ch0 'RLD!RLD' (frame cut)"},
		}},
	} {
		var ps []Packet
		for _, x := range c.txs {
			ps = append(ps, Packet{Bytes: x.b, Complete: true})
		}
		for i, p := range ApplyLayer(c.id, c.bus, ps, LayerArgs{Addr: -1}) {
			got := p.Note
			if p.NoteErr {
				got = "!" + got
			}
			if got != c.txs[i].note {
				t.Errorf("%s, % X: %q, want %q", name, c.txs[i].b, got, c.txs[i].note)
			}
		}
	}
}
