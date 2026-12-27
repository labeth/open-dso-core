// ENGMODEL-OWNER-UNIT: FU-DSO-ANALYSIS

package analysis

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/decode"
)

// captures decodes windows of a long UART stream at moving offsets, as a
// free-running trigger sees it: each capture holds the same messages at
// other times, with one more or one fewer of them, and fragments at its edges.
// TRLC-LINKS: REQ-DSO-214
func captures(t *testing.T, msgs [][]byte, repeat, n, count int) [][]Packet {
	t.Helper()
	const spb = 8
	var all [][]byte
	for range repeat {
		all = append(all, msgs...)
	}
	w := uartMsgs(all, spb, 40, 25, 40)
	ct := 1.0 / (spb * 115200.0)
	var out [][]Packet
	for c := range count {
		off := (c * 7919 * spb) % (len(w) - n)
		r := decode.UART(w[off:off+n], ct, decode.UARTCfg{Baud: 115200})
		out = append(out, Packets(r, n))
	}
	return out
}

// rowText is the rows as text, the selected one marked.
// TRLC-LINKS: REQ-DSO-214
func rowText(l *PacketList) string {
	var b strings.Builder
	for i, p := range l.Rows() {
		if i == l.Selected() {
			b.WriteString(">")
		}
		b.WriteString(string(p.Bytes) + "|")
	}
	return b.String()
}

// TestPacketListIsOfTheCapture: every capture of a bus whose messages take turns
// is listed as it is, its complete and its cut packets in its order at its places;
// the selection follows its message through them and comes back to it.
// TRLC-LINKS: REQ-DSO-214
func TestPacketListIsOfTheCapture(t *testing.T) {
	msgs := [][]byte{[]byte("temp=21.5C"), []byte("hum=40%"), []byte("OK")}
	var l PacketList
	if l.Selected() != -1 || l.Len() != 0 || l.Rows() != nil {
		t.Fatalf("zero list: selected %d, %d rows", l.Selected(), l.Len())
	}
	first := map[string]bool{}
	for i, ps := range captures(t, msgs, 40, 2600, 40) {
		before := l.Rows()
		was := slices.Clone(before)
		l.Update(ps)
		for k := range before { // a view may still be made from them
			if !SamePacket(&before[k], &was[k]) {
				t.Fatalf("capture %d changed the rows given out before", i)
			}
		}
		var want []Packet
		for _, p := range ps {
			if listed(&p) {
				want = append(want, p)
			}
		}
		if l.Len() != len(want) {
			t.Fatalf("capture %d: %d rows of %d packets: %s", i, l.Len(), len(want), rowText(&l))
		}
		has := false
		for k := range want {
			if !SamePacket(&l.Rows()[k], &want[k]) {
				t.Fatalf("capture %d, row %d: %+v, the capture has %+v", i, k, l.Rows()[k], want[k])
			}
			has = has || want[k].Complete && string(want[k].Bytes) == "hum=40%"
		}
		if l.Update(ps) {
			t.Errorf("capture %d again reported a change", i)
		}
		first[string(l.Rows()[l.firstWhole()].Bytes)] = true
		if i == 0 {
			for k, p := range l.Rows() {
				if string(p.Bytes) == "hum=40%" {
					l.Select(k)
				}
			}
			if !has {
				t.Fatal("the first capture has no message to select")
			}
			continue
		}
		if has && string(l.Rows()[l.Selected()].Bytes) != "hum=40%" {
			t.Errorf("capture %d: the selection left its message: %s", i, rowText(&l))
		}
	}
	if len(first) != len(msgs) {
		t.Errorf("the captures begin with %v", first)
	}
	l.Reset()
	if l.Len() != 0 || l.Selected() != -1 {
		t.Errorf("after Reset: %d rows, selected %d", l.Len(), l.Selected())
	}
}

// TestPacketListSelectAndFind: Select clamps, FindMatch steps match to match
// in both directions without wrapping, and flagged bytes never match. The selection
// goes to the copy of its message nearest its place.
// TRLC-LINKS: REQ-DSO-214
func TestPacketListSelectAndFind(t *testing.T) {
	mk := func(i0 int, s string, bad int) Packet {
		p := Packet{I0: i0, I1: i0 + 10*len(s), Bytes: []byte(s), ByteErr: make([]bool, len(s)), Complete: true}
		if bad >= 0 {
			p.ByteErr[bad] = true
		}
		return p
	}
	ps := []Packet{
		mk(0, "Hi U\x55\xaa", -1), mk(100, "status", -1), mk(200, "x\x55\xaay", -1),
		mk(300, "status", -1), mk(400, "z\x55\xaa", 1), mk(500, "\x55\xaa!", -1),
	}
	var l PacketList
	if !l.Update(ps) || l.Selected() != 0 {
		t.Fatalf("first rows: selected %d", l.Selected())
	}
	l.Select(99)
	if l.Selected() != 5 {
		t.Errorf("Select(99) = %d, want the last row", l.Selected())
	}
	l.Select(-4)
	if l.Selected() != 0 {
		t.Errorf("Select(-4) = %d, want the first row", l.Selected())
	}
	m := []byte{0x55, 0xAA}
	steps := []struct{ from, dir, want int }{
		{-1, 1, 0}, {0, 1, 2}, {2, 1, 5}, {5, 1, -1}, // row 4's 55 is flagged: no match
		{6, -1, 5}, {5, -1, 2}, {0, -1, -1}, {3, 0, 5}, {2, 0, 2}, {-9, 1, 0}, {99, -1, 5},
	}
	for _, s := range steps {
		if got := l.FindMatch(m, s.from, s.dir); got != s.want {
			t.Errorf("FindMatch(55 AA, %d, %d) = %d, want %d", s.from, s.dir, got, s.want)
		}
	}
	if l.FindMatch(nil, 0, 1) != -1 || l.FindMatch([]byte("not there"), -1, 1) != -1 {
		t.Error("an empty or absent pattern matched")
	}
	if MatchIndex(ps[2], m) != 1 || MatchIndex(ps[4], m) != -1 || MatchIndex(ps[0], []byte("Hi U\x55\xaa!")) != -1 {
		t.Error("MatchIndex")
	}
	// the next capture holds "status" twice at other places: the second one, row 3,
	// is followed to the one nearest its place
	l.Select(3)
	l.Update([]Packet{
		mk(5, "x\x55\xaay", -1), mk(105, "status", -1),
		{I0: 150, Bytes: []byte("status")},
		mk(205, "Hi U\x55\xaa", -1), mk(305, "\x55\xaa!", -1), mk(405, "status", -1),
	})
	if l.Selected() != 1 && l.Selected() != 5 { // both are two rows away; the cut copy does not count
		t.Errorf("the selection is on row %d", l.Selected())
	}
	var empty PacketList
	if empty.FindMatch(m, -1, 1) != -1 {
		t.Error("an empty list found something")
	}
	empty.Select(3)
	if empty.Selected() != -1 {
		t.Error("an empty list selected a row")
	}
}

// TestPacketListContent: the content key tells messages apart by address,
// direction, fault and flagged bytes, not by position.
// TRLC-LINKS: REQ-DSO-214
func TestPacketListContent(t *testing.T) {
	base := Packet{
		I0: 10, I1: 90, Bytes: []byte{1, 2}, ByteErr: []bool{false, false}, Addr: 0x24, HasAddr: true,
		Complete: true,
	}
	moved := base
	moved.I0, moved.I1 = 500, 580
	if contentKey(base) != contentKey(moved) {
		t.Error("a moved message reads as another")
	}
	for name, p := range map[string]Packet{
		"address":   func() Packet { q := base; q.Addr = 0x25; return q }(),
		"direction": func() Packet { q := base; q.Read = true; return q }(),
		"no addr":   func() Packet { q := base; q.HasAddr = false; return q }(),
		"fault":     func() Packet { q := base; q.Err = FaultNAK; return q }(),
		"flag":      func() Packet { q := base; q.ByteErr = []bool{false, true}; return q }(),
		"bytes": func() Packet {
			q := base
			q.Bytes, q.ByteErr = []byte{1, 2, 0}, []bool{false, false, false}
			return q
		}(),
	} {
		if contentKey(p) == contentKey(base) {
			t.Errorf("%s: the same content key", name)
		}
	}
	// 16 flags: the error bitmap spans two bytes
	long := Packet{Bytes: make([]byte, 16), ByteErr: make([]bool, 16)}
	k0 := contentKey(long)
	long.ByteErr[15] = true
	if contentKey(long) == k0 {
		t.Error("a flag on byte 16 is not in the key")
	}
}

// BenchmarkPacketListUpdate: captures of 200 messages in turn.
// TRLC-LINKS: REQ-DSO-214
func BenchmarkPacketListUpdate(b *testing.B) {
	var ps []Packet
	for i := range 200 {
		s := fmt.Sprintf("message %d", i%20)
		ps = append(ps, Packet{I0: i * 100, I1: i*100 + 90, Bytes: []byte(s), ByteErr: make([]bool, len(s)), Complete: true})
	}
	var l PacketList
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		l.Update(ps[i%2:])
	}
}

// The packets the record cuts stand in the list at its ends, not complete. The
// selection opens on a complete packet, and a capture of pieces only has no rows:
// the pane lists the pieces as such.
// TRLC-LINKS: REQ-DSO-214
func TestPacketListShowsCutPackets(t *testing.T) {
	pk := func(i0 int, whole bool, b ...byte) Packet {
		return Packet{I0: i0, I1: i0 + 9, Bytes: b, ByteErr: make([]bool, len(b)), Complete: whole}
	}
	said := func(l *PacketList) string {
		var s strings.Builder
		for _, p := range l.Rows() {
			fmt.Fprintf(&s, "%d:%v%X ", p.I0, p.Complete, p.Bytes)
		}
		return s.String()
	}
	var l PacketList
	l.Update([]Packet{pk(0, false, 9, 8), pk(20, true, 1, 2), pk(40, true, 1, 2), pk(60, false, 1)})
	if said(&l) != "0:false0908 20:true0102 40:true0102 60:false01 " || l.Selected() != 1 {
		t.Fatalf("listed %q, selected %d", said(&l), l.Selected())
	}
	l.Select(2)
	if !l.Update([]Packet{pk(3, false, 7), pk(25, true, 1, 2), pk(45, true, 1, 2)}) || said(&l) != "3:false07 25:true0102 45:true0102 " || l.Selected() != 2 {
		t.Fatalf("the next capture: %q, selected %d", said(&l), l.Selected())
	}
	if !l.Update([]Packet{pk(3, false, 7)}) || l.Len() != 0 || l.Update(nil) {
		t.Fatalf("a capture of pieces: %q", said(&l))
	}
}
