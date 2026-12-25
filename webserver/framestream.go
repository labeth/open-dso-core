// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"encoding/binary"
	"net/http"
	"time"

	"github.com/labeth/open-dso-core/webserver/wire"
)

const (
	// streamMost is the longest one reply brings frames (stream=ms): what a
	// page on a slow link can lag behind, and how soon it is asked again what
	// it shows (its zoom, its claim).
	streamMost = 2 * time.Second
	// framePrefix goes before each frame of such a reply: its length, a
	// little-endian uint32, and four zeros.
	framePrefix = 8
)

// serveFrames answers a page's request with the frames of the next p.stream,
// each at the feed's pace, in one reply. On a scope's one core a request a
// frame costs a third of the frame. The reply ends early when there is no news
// for p.waitms (its last frame says so), another page takes over, a long record
// comes, or the reply cannot be flushed frame by frame (the demo in a browser): the next request answers those as any does. A frame whose
// measurements are the ones already sent comes without them.
// TRLC-LINKS: REQ-DSO-163
func (s *Server) serveFrames(w http.ResponseWriter, r *http.Request, fr Frames, p frameParams) {
	hdr := w.Header()
	hdr["Content-Type"], hdr["Cache-Control"] = hdrFrames, hdrNoStore
	bp, _ := frameWireBufs.Get().(*[]byte)
	defer frameWireBufs.Put(bp)
	lf, lends := fr.(LongFrames)
	flush := http.NewResponseController(w).Flush
	most := time.Duration(p.waitms) * time.Millisecond
	var sent measSent
	for end := time.Now().Add(p.stream); ; {
		buf, seq := s.nextFrame(append((*bp)[:0], make([]byte, framePrefix)...), fr, p, &sent)
		binary.LittleEndian.PutUint32(buf, uint32(len(buf)-framePrefix)) //nolint:gosec // G115: a frame of some KB
		if cap(buf) <= frameWireBufMax {
			*bp = buf
		}
		if !writeWithin(w, buf, 5*time.Second) || seq == p.since || flush() != nil {
			return
		}
		p.since = seq
		if time.Now().After(end) {
			return
		}
		fr.Wait(p.since, s.pace.wait(r.Context(), pictureFeed, most))
		if r.Context().Err() != nil || s.claims.supersededValue(p.epoch) || lends && lf.Long(p.query()) {
			return
		}
	}
}

// measSent is which measurements a reply has brought last.
type measSent struct{ seq, edges uint64 }

// nextFrame appends the newest frame, under fr's quiet lock as
// encodeFrameQuiet, without the measurements in sent; seq is the frame's.
// TRLC-LINKS: REQ-DSO-163
func (s *Server) nextFrame(dst []byte, fr Frames, p frameParams, sent *measSent) (buf []byte, seq uint64) {
	if q, ok := fr.(Quiet); ok {
		q.QuietRLock()
		defer q.QuietRUnlock()
	}
	return appendEdited(dst, fr, p.query(), func(f *wire.Frame) {
		h := &f.Header
		seq = h.Seq
		if now := (measSent{h.MeasSeq, h.EdgeRead}); h.MeasSeq == 0 || now != *sent {
			*sent = now
			return
		}
		for i := range f.Traces {
			f.Traces[i].Meas = nil
		}
	}), seq
}
