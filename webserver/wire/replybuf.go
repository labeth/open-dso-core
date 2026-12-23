// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package wire

import "sync"

// ReplyBuf is the storage a scope builds a FrameReply in, so a
// frame request allocates none: borrowed with BorrowReplyBuf, set as the
// reply's Buf, and handed back by the reply's Release once it is read.
type ReplyBuf struct {
	Codes    [4][]int16  // C1, C2, VC1, VC2, or an envelope's four arrays
	Words    [2][]uint16 // Q1, Q2
	Coupled  [4][]uint8  // C1, C2, VC1, VC2 under the coupling display transform
	Held     [][2]int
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
