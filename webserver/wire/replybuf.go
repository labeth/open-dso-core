// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package wire

import "sync"

// ReplyBuf is the storage a scope builds a FrameReply or RawFrame in, so a
// frame request allocates none: borrowed with BorrowReplyBuf, set as the
// reply's Buf, and handed back by the reply's Release once it is encoded.
type ReplyBuf struct {
	Codes    [4][]int16  // C1, C2, VC1, VC2, or an envelope's four arrays
	Words    [2][]uint16 // Q1, Q2
	Coupled  [4][]uint8  // C1, C2, VC1, VC2 under the coupling display transform
	Held     [][2]int
	Payload  []byte // a raw frame's
	MatchEnd float64
}

var replyBufs = sync.Pool{New: func() any { return new(ReplyBuf) }}

// BorrowReplyBuf lends the storage of one reply. A reply that is never
// released leaves it to the garbage collector.
// TRLC-LINKS: REQ-DSO-163
func BorrowReplyBuf() *ReplyBuf {
	b, _ := replyBufs.Get().(*ReplyBuf)
	return b
}

// Release hands the reply's borrowed storage back, once: neither the reply
// nor a copy of it may be read, or released, after it. A reply that owns its
// arrays has nothing to release.
// TRLC-LINKS: REQ-DSO-163
func (r *FrameReply) Release() {
	if r.Buf != nil {
		replyBufs.Put(r.Buf)
		*r = FrameReply{}
	}
}

// codes is array i at length n; the caller writes every element.
// TRLC-LINKS: REQ-DSO-163
func (b *ReplyBuf) codes(i, n int) []int16 {
	if cap(b.Codes[i]) < n {
		b.Codes[i] = make([]int16, n)
	}
	return b.Codes[i][:n]
}

// words is precision array i at length n; the caller writes every element.
// TRLC-LINKS: REQ-DSO-163
func (b *ReplyBuf) words(i, n int) []uint16 {
	if cap(b.Words[i]) < n {
		b.Words[i] = make([]uint16, n)
	}
	return b.Words[i][:n]
}
