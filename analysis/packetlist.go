// ENGMODEL-OWNER-UNIT: FU-DSO-ANALYSIS

package analysis

import (
	"bytes"
	"encoding/binary"
	"slices"
)

// PacketList is the BUS workspace's packet list: the packets of the capture on
// screen (REQ-DSO-214), those the record cuts among them, which are not Complete.
// The rows are always of the last capture offered, in its order and at its places,
// as the decode lane is: on a bus whose messages take turns a list held over from
// another capture says another order and other times than the lane. While the same
// messages come at the same places of the list, the rows read the same and only
// their places in the record move. The selection follows the message the user
// selected, by content, and returns to it when a later capture lists it again. A
// capture with no complete packet has no rows. The zero value is an empty list.
// TRLC-LINKS: REQ-DSO-214
type PacketList struct {
	rows   []Packet
	sel    int
	selKey []byte // the message the selection follows
	hasSel bool
}

// Update makes the rows the packets of ps, a capture's (Packets' result), none
// when no packet is complete, and reports whether they changed; the selection
// follows its message. The packets' bytes are the capture's own: they must not be
// changed afterwards.
// TRLC-LINKS: REQ-DSO-214
func (l *PacketList) Update(ps []Packet) (changed bool) {
	n, whole := 0, false
	for i := range ps {
		if listed(&ps[i]) {
			n++
		}
		whole = whole || ps[i].Complete
	}
	if !whole {
		changed = len(l.rows) > 0
		l.rows = nil
		return changed
	}
	if l.same(ps, n) {
		return false
	}
	var at Packet // the row selected
	if l.sel < len(l.rows) {
		at = l.rows[l.sel]
	}
	l.rows = make([]Packet, 0, n) // the old ones may still be being drawn
	for i := range ps {
		if listed(&ps[i]) {
			l.rows = append(l.rows, ps[i])
		}
	}
	l.follow(&at)
	return true
}

// same reports whether the rows are the n listed packets of ps, places included.
// TRLC-LINKS: REQ-DSO-214
func (l *PacketList) same(ps []Packet, n int) bool {
	if len(l.rows) != n {
		return false
	}
	i := 0
	for k := range ps {
		if !listed(&ps[k]) {
			continue
		}
		if !SamePacket(&l.rows[i], &ps[k]) || l.rows[i].Note != ps[k].Note || l.rows[i].NoteErr != ps[k].NoteErr {
			return false
		}
		i++
	}
	return true
}

// follow moves the selection onto the message it follows: the very packet at
// (another decode of the same record), else the copy nearest the old place. It
// keeps its place while the message is not listed.
// TRLC-LINKS: REQ-DSO-214
func (l *PacketList) follow(at *Packet) {
	if !l.hasSel {
		l.Select(l.firstWhole())
		return
	}
	best := -1
	var buf [256]byte
	for i := range l.rows {
		p := &l.rows[i]
		if !bytes.Equal(appendRowKey(buf[:0], p), l.selKey) {
			continue
		}
		if SamePacket(p, at) {
			best = i
			break
		}
		if best < 0 || abs(i-l.sel) < abs(best-l.sel) {
			best = i
		}
	}
	if best < 0 {
		best = l.sel
	}
	l.sel = clampInt(best, 0, len(l.rows)-1)
}

// SamePacket reports one packet of one record: the same place and content.
// TRLC-LINKS: REQ-DSO-214
func SamePacket(p, q *Packet) bool {
	return p.I0 == q.I0 && p.I1 == q.I1 && p.Complete == q.Complete && p.HasAddr == q.HasAddr && p.Addr == q.Addr &&
		p.Read == q.Read && p.Err == q.Err && slices.Equal(p.Bytes, q.Bytes) && slices.Equal(p.ByteErr, q.ByteErr)
}

// Reset empties the list and forgets the messages it has seen, as a decode
// or timebase change must.
// TRLC-LINKS: REQ-DSO-214
func (l *PacketList) Reset() { *l = PacketList{} }

// Rows are the listed packets in capture order. The slice is the list's own:
// it is replaced whole, never changed in place, and must not be modified.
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
	l.selKey, l.hasSel = appendRowKey(l.selKey[:0], &l.rows[l.sel]), true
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

// listed reports whether the list takes p: a complete packet, or one the
// record cuts of which it holds something to show.
// TRLC-LINKS: REQ-DSO-214
func listed(p *Packet) bool { return p.Complete || len(p.Bytes) > 0 || p.HasAddr }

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
// keys builds them in a buffer of its own.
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
