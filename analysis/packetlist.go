// ENGMODEL-OWNER-UNIT: FU-DSO-ANALYSIS

package analysis

import (
	"encoding/binary"
	"slices"
)

// maxKnown bounds the messages a PacketList remembers (a bus that counts or
// timestamps makes a new message every capture).
const maxKnown = 4096

// PacketList is the BUS workspace's packet list: the packets of a capture,
// held still while the same messages repeat (REQ-DSO-214). A running
// scope captures 20 times a second, and each capture holds the messages at
// other times, one more or one fewer of them, or another part of a repeating
// cycle; replacing the rows every time would make them jump.
//
// Update therefore remembers every message seen since Reset and replaces the
// rows only for a capture that holds a message never seen, or that shows more
// distinct messages than the rows do (so the list settles on the fullest view
// and then holds). A capture that begins with the listed messages and holds
// more of them only adds rows below, so none jumps: a message sent over and
// over is listed as often as a capture holds it. The selection follows the message the user selected, by
// content, through replacements, and returns to it when a later capture lists
// it again.
//
// The packets the record cuts stand among the rows in their places, as they
// are not Complete. They are another piece of a message at every capture, so
// they never replace the rows, and a capture with no complete packet leaves
// the list alone. The zero value is an empty list.
// TRLC-LINKS: REQ-DSO-214
type PacketList struct {
	rows    []Packet
	keys    []string            // content key per row
	whole   []string            // those of the complete packets
	shown   int                 // distinct messages in the rows
	known   map[string]struct{} // every message seen since Reset
	sel     int
	selKey  string // the message the selection follows
	hasSel  bool
	selMemo selMemo
}

// Update offers the packets of a new capture (Packets' result) and reports whether it replaced the rows: for a
// message never seen, or a fuller view of the known ones. A capture without a
// complete packet leaves the list alone.
// TRLC-LINKS: REQ-DSO-214
func (l *PacketList) Update(ps []Packet) (changed bool) {
	keys, distinct := completeKeys(ps)
	if len(keys) == 0 {
		return false
	}
	grows := len(keys) > len(l.whole) && slices.Equal(keys[:len(l.whole)], l.whole)
	if len(l.rows) > 0 && distinct <= l.shown && !grows {
		fresh := false
		for _, k := range keys {
			if _, ok := l.known[k]; !ok {
				fresh = true
				break
			}
		}
		if !fresh {
			return false
		}
	}
	l.set(ps, keys, distinct)
	return true
}

// Replace takes the packets of ps as the rows, none when no packet is complete, unconditionally, as
// when the scope stops and the list must show the capture on screen; the
// selection follows its message. It reports whether the rows changed.
// TRLC-LINKS: REQ-DSO-214
func (l *PacketList) Replace(ps []Packet) (changed bool) {
	keys, distinct := completeKeys(ps)
	if len(keys) == 0 && len(l.rows) == 0 || len(keys) > 0 && samePackets(l.rows, l.keys, ps) {
		return false
	}
	at, had := Packet{}, l.hasSel && l.sel < len(l.rows)
	if had {
		at = l.rows[l.sel]
	}
	l.set(ps, keys, distinct)
	if had { // another part of the same record: the packet itself, not one like it
		if i := slices.IndexFunc(l.rows, func(p Packet) bool { return p.I0 == at.I0 && p.I1 == at.I1 }); i >= 0 && l.keys[i] == l.selKey {
			l.sel = i
		}
	}
	return true
}

// Reset empties the list and forgets the messages it has seen, as a decode
// or timebase change must.
// TRLC-LINKS: REQ-DSO-214
func (l *PacketList) Reset() { *l = PacketList{} }

// Renew empties the list as Reset does and keeps the message selected: the
// captures after it show another stretch of the same bus (a run started, a
// record that is shorter).
// TRLC-LINKS: REQ-DSO-214
func (l *PacketList) Renew() { *l = PacketList{sel: l.sel, selKey: l.selKey, hasSel: l.hasSel} }

// Rows are the listed packets in capture order. The slice is the list's own:
// it stays the same while the list holds still, and must not be modified.
// TRLC-LINKS: REQ-DSO-214
func (l *PacketList) Rows() []Packet { return l.rows }

// SelectFirst selects the first complete packet.
// TRLC-LINKS: REQ-DSO-214
func (l *PacketList) SelectFirst() { l.Select(l.firstWhole()) }

// firstWhole is the first complete packet's row, 0 when there is none.
// TRLC-LINKS: REQ-DSO-214
func (l *PacketList) firstWhole() int {
	return max(0, slices.IndexFunc(l.rows, func(p Packet) bool { return p.Complete }))
}

// Select selects row i, clamped to the rows; the selection then follows that
// row's message.
// TRLC-LINKS: REQ-DSO-214
func (l *PacketList) Select(i int) {
	if len(l.rows) == 0 {
		return
	}
	l.sel = clampInt(i, 0, len(l.rows)-1)
	l.selKey, l.hasSel = l.keys[l.sel], true
}

// Selected is the selected row, -1 when the list is empty. A new list
// selects its first complete packet.
// TRLC-LINKS: REQ-DSO-214
func (l *PacketList) Selected() int {
	if len(l.rows) == 0 {
		return -1
	}
	return clampInt(l.sel, 0, len(l.rows)-1)
}

// SelectedIn finds the selected row's message in the packets of a live
// capture: the packet with the same content, complete or cut as it is, whose
// place among such packets is nearest the selected row's (the list holds still
// while the capture moves on). It returns its index in ps, -1 when the
// capture does not hold the message.
// TRLC-LINKS: REQ-DSO-214
func (l *PacketList) SelectedIn(ps []Packet) int {
	s := l.Selected()
	if s < 0 {
		return -1
	}
	want := l.keys[s]
	// A capture's packets are replaced whole, never changed in place: the
	// answer holds for the same packets, row and message (the display asks
	// at every tick).
	var first *Packet
	if len(ps) > 0 {
		first = &ps[0]
	}
	if m := l.selMemo; m.ok && m.ps == first && m.n == len(ps) && m.sel == s && m.want == want {
		return m.res
	}
	place := 0
	for i := range s {
		if l.rows[i].Complete == l.rows[s].Complete {
			place++
		}
	}
	best := nearestMessage(ps, want, l.rows[s].Complete, place)
	l.selMemo = selMemo{ps: first, n: len(ps), sel: s, want: want, res: best, ok: true}
	return best
}

// selMemo is SelectedIn's last answer and what it was for.
type selMemo struct {
	ps     *Packet
	n, sel int
	want   string
	res    int
	ok     bool
}

// nearestMessage is the packet of ps, whole or cut, with row key want whose
// place among the whole or the cut ones is nearest s, -1 none.
// TRLC-LINKS: REQ-DSO-214
func nearestMessage(ps []Packet, want string, whole bool, s int) int {
	best, bestD, c := -1, 0, 0
	var buf [256]byte
	for i := range ps {
		p := &ps[i]
		if p.Complete != whole {
			continue
		}
		if string(appendRowKey(buf[:0], p)) == want {
			if d := abs(c - s); best < 0 || d < bestD {
				best, bestD = i, d
			}
		}
		c++
	}
	return best
}

// set installs the packets of ps as the rows (keys: the complete ones'),
// remembers their messages, and moves the selection onto the followed
// message (the copy nearest the old place), or keeps its place when the
// message is not listed.
// TRLC-LINKS: REQ-DSO-214
func (l *PacketList) set(ps []Packet, keys []string, distinct int) {
	cuts := 0
	rows, rowKeys := make([]Packet, 0, len(keys)+2), make([]string, 0, len(keys)+2)
	for _, p := range ps {
		if len(keys) > 0 && listed(&p) {
			if p.Complete {
				rowKeys = append(rowKeys, keys[len(rowKeys)-cuts])
			} else {
				rowKeys = append(rowKeys, string(appendRowKey(nil, &p)))
				cuts++
			}
			p.Bytes = append([]byte(nil), p.Bytes...)
			p.ByteErr = append([]bool(nil), p.ByteErr...)
			rows = append(rows, p)
		}
	}
	old := l.sel
	l.rows, l.keys, l.whole, l.shown = rows, rowKeys, keys, distinct
	if l.known == nil || len(l.known)+len(keys) > maxKnown {
		l.known = make(map[string]struct{}, len(keys))
	}
	for _, k := range keys {
		l.known[k] = struct{}{}
	}
	if len(rows) == 0 {
		return
	}
	if !l.hasSel {
		l.sel = l.firstWhole()
		l.selKey, l.hasSel = rowKeys[l.sel], true
		return
	}
	best := -1
	for i, k := range rowKeys {
		if k == l.selKey && (best < 0 || abs(i-old) < abs(best-old)) {
			best = i
		}
	}
	if best < 0 {
		best = old
	}
	l.sel = clampInt(best, 0, len(rows)-1)
}

// completeKeys are the content keys of the complete packets of ps, in order,
// and how many distinct messages they hold.
// TRLC-LINKS: REQ-DSO-214
func completeKeys(ps []Packet) ([]string, int) {
	keys := make([]string, 0, len(ps))
	seen := make(map[string]struct{}, len(ps))
	var buf []byte // one buffer for every key: a string each, no buffer each
	for i := range ps {
		if ps[i].Complete {
			buf = appendContentKey(buf[:0], &ps[i])
			k := string(buf)
			keys = append(keys, k)
			seen[k] = struct{}{}
		}
	}
	return keys, len(seen)
}

// listed reports whether the list takes p: a complete packet, or one the
// record cuts of which it holds something to show.
// TRLC-LINKS: REQ-DSO-214
func listed(p *Packet) bool { return p.Complete || len(p.Bytes) > 0 || p.HasAddr }

// samePackets reports whether rows, with their keys, equal the listed packets
// of ps, positions included.
// TRLC-LINKS: REQ-DSO-214
func samePackets(rows []Packet, keys []string, ps []Packet) bool {
	i := 0
	var buf []byte
	for k := range ps {
		p := &ps[k]
		if !listed(p) {
			continue
		}
		if i >= len(rows) || rows[i].I0 != p.I0 || rows[i].I1 != p.I1 {
			return false
		}
		// compared as bytes: no string a row
		if buf = appendRowKey(buf[:0], p); string(buf) != keys[i] {
			return false
		}
		i++
	}
	return i == len(rows)
}

// cutKey opens the row key of a packet the record cuts: what is left of a
// message is not that message. No content key begins with it.
const cutKey = 0xFF

// appendRowKey appends p's key as a row: its content, told apart when cut.
// TRLC-LINKS: REQ-DSO-214
func appendRowKey(b []byte, p *Packet) []byte {
	if !p.Complete {
		b = append(b, cutKey)
	}
	return appendContentKey(b, p)
}

// appendContentKey appends p's contentKey to b: a caller that only compares
// keys builds them in a buffer of its own (the display looks for the
// selected message in every packet of the record at each tick).
// TRLC-LINKS: REQ-DSO-214
func appendContentKey(b []byte, p *Packet) []byte {
	var flags byte
	if p.HasAddr {
		flags |= 1
	}
	if p.Read {
		flags |= 2
	}
	b = append(b, flags)
	if p.HasAddr {
		b = binary.AppendVarint(b, int64(p.Addr))
	}
	b = binary.AppendUvarint(b, uint64(len(p.Err)))
	b = append(b, p.Err...)
	b = binary.AppendUvarint(b, uint64(len(p.Bytes)))
	b = append(b, p.Bytes...)
	var bits byte
	for i := range p.Bytes {
		if i < len(p.ByteErr) && p.ByteErr[i] {
			bits |= 1 << (i % 8)
		}
		if i%8 == 7 || i == len(p.Bytes)-1 {
			b = append(b, bits)
			bits = 0
		}
	}
	return b
}
