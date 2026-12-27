// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"context"
	"net/http"
	"runtime"
	"runtime/debug"
	"strconv"
	"sync"
	"time"

	"github.com/labeth/open-dso-core/faults"
	"github.com/labeth/open-dso-core/webserver/wire"
)

const (
	// longPiece is what a long record is sent in: one piece of it is all a
	// reply holds.
	longPiece = 64 << 10
	// longWait is how long a request waits for another's long record to be
	// sent before it is told of no news; the page asks again.
	longWait = 4 * time.Second
	// samplesAgain is how long a tool's request waits for a record before it
	// asks the scope once more.
	samplesAgain = 500 * time.Millisecond
	// longPieceTime bounds one piece's write to a slow page.
	longPieceTime = 5 * time.Second
	// pageFrames is the frame requests one page keeps open: its picture and
	// a tool's raw feed.
	pageFrames = 2
)

// longPieces lends the pieces' buffers.
var longPieces = sync.Pool{New: func() any { b := make([]byte, 0, longPiece); return &b }}

// serveLong answers a frame request with a record too long to copy: its words
// are read a piece at a time from the scope's own frame, and the bytes are
// AppendFrame's. One is sent at a time, as each may keep a record alive.
// TRLC-LINKS: REQ-DSO-163
func (s *Server) serveLong(w http.ResponseWriter, r *http.Request, fr Frames, lf LongFrames, p frameParams) {
	hdr := w.Header()
	hdr["Content-Type"], hdr["Cache-Control"] = hdrOctetStream, hdrNoStore
	wait := time.NewTimer(longWait)
	defer wait.Stop()
	select {
	case s.long <- struct{}{}:
		defer func() { <-s.long }()
	case <-r.Context().Done():
		return
	case <-wait.C:
		s.longRefused.Add(1)
		WriteWithin(w, noNews(p.since), longPieceTime)
		return
	}
	quiet := quietly(fr)
	bp, _ := longPieces.Get().(*[]byte)
	defer longPieces.Put(bp)
	f, _ := frameStore.Get().(*wire.Frame)
	defer func() {
		f.Reset() // the lent words are not the store's to keep
		frameStore.Put(f)
	}()
	var (
		head    []byte
		payload int
		err     error
		release func()
		lent    bool
	)
	quiet(func() {
		f.Reset()
		if release, lent = lf.Lend(p.query(), f); lent {
			head, payload, err = wire.AppendHead(nil, f)
		}
	})
	if lent {
		defer release()
	}
	if !lent || err != nil {
		p.short = !lent // the newest is another one by now
		head, payload = encodeFrameQuiet(nil, fr, p), 0
	}
	s.longServed.Add(1)
	hdr.Set("Content-Length", strconv.Itoa(len(head)+payload))
	sendPieces(w, f, head, payload, *bp, quiet)
}

// noNews is the reply that no frame came after since.
// TRLC-LINKS: REQ-DSO-163
func noNews(since uint64) []byte {
	f := wire.Frame{Header: wire.FrameHeader{Seq: since, Unchanged: true, EdgeX: -1, TriggerAt: -1}}
	buf, _ := wire.AppendFrame(nil, &f) // a header alone: no words to disagree
	return buf
}

// quietly runs a function under fr's quiet lock, when it has one.
// TRLC-LINKS: REQ-DSO-163
func quietly(fr Frames) func(fn func()) {
	return func(fn func()) {
		if q, ok := fr.(Quiet); ok {
			q.QuietRLock()
			defer q.QuietRUnlock()
		}
		fn()
	}
}

// sendPieces writes head and f's payload, a piece at a time in buf's storage.
// TRLC-LINKS: REQ-DSO-163
func sendPieces(w http.ResponseWriter, f *wire.Frame, head []byte, payload int, buf []byte, quiet func(func())) {
	if payload <= longPiece { // one write, not two
		quiet(func() { head = f.AppendPayload(head, 0, payload) })
		writeWithin(w, head, longPieceTime)
		return
	}
	if !writeWithin(w, head, longPieceTime) {
		return
	}
	for at := 0; at < payload; at += longPiece {
		var b []byte
		quiet(func() { b = f.AppendPayload(buf[:0], at, longPiece) })
		if !writeWithin(w, b, longPieceTime) {
			return // net/http ends the connection of a reply cut short
		}
	}
}

// serveSamples answers a tool's request for a full-rate record (raw=1 and
// lease=raw): at the raw feed's pace it asks the scope for one, which may give
// it a turn of its own (SampleFrames), and sends it from where it lies. Pictures
// between turns are no answer; none in p.waitms is no news.
// TRLC-LINKS: REQ-DSO-163
func (s *Server) serveSamples(w http.ResponseWriter, r *http.Request, fr Frames, sf SampleFrames, p frameParams) {
	hdr := w.Header()
	hdr["Content-Type"], hdr["Cache-Control"] = hdrOctetStream, hdrNoStore
	left := s.pace.wait(r.Context(), rawFeed, time.Duration(p.waitms)*time.Millisecond)
	if r.Context().Err() != nil { // no turn for a page that is gone
		WriteWithin(w, noNews(p.since), longPieceTime)
		return
	}
	f, _ := frameStore.Get().(*wire.Frame)
	defer func() {
		f.Reset() // the lent words are not the store's to keep
		frameStore.Put(f)
	}()
	f.Reset()
	var (
		release func()
		ok      bool
	)
	// asked for now, as the record is this request's, and again when none came:
	// one read may have missed it. A request still waiting its turn asks for no
	// second.
	for end := time.Now().Add(left); !ok && left > 0; left = time.Until(end) {
		fr.Lease(Need{Kind: NeedRaw, Hold: 3 * time.Second})
		release, ok = sf.LendSamples(p.query(), min(left, samplesAgain), f)
	}
	if !ok {
		WriteWithin(w, noNews(p.since), longPieceTime)
		return
	}
	defer release()
	defer s.pace.charge(s.clock)()
	quiet := quietly(fr)
	var (
		head    []byte
		payload int
		err     error
	)
	quiet(func() { head, payload, err = wire.AppendHead(nil, f) })
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if payload > longPiece { // one long record is sent at a time (serveLong)
		select {
		case s.long <- struct{}{}:
			defer func() { <-s.long }()
			s.longServed.Add(1)
		default:
			s.longRefused.Add(1)
			WriteWithin(w, noNews(p.since), longPieceTime)
			return
		}
	}
	hdr.Set("Content-Length", strconv.Itoa(len(head)+payload))
	bp, _ := longPieces.Get().(*[]byte)
	defer longPieces.Put(bp)
	sendPieces(w, f, head, payload, *bp, quiet)
}

// memory is /debug/memory's document: what the scope's process holds, for a
// bench that watches it during a replay. Sizes are in bytes.
type memory struct {
	HeapInUse     uint64  `json:"heap_in_use"`
	HeapAlloc     uint64  `json:"heap_alloc"`
	HeapSys       uint64  `json:"heap_sys"`
	HeapReleased  uint64  `json:"heap_released"`
	Sys           uint64  `json:"sys"`
	NextGC        uint64  `json:"next_gc"`
	Limit         int64   `json:"limit"` // the soft memory limit
	TotalAlloc    uint64  `json:"total_alloc"`
	NumGC         uint32  `json:"num_gc"`
	GCPauseMS     float64 `json:"gc_pause_total_ms"`
	Goroutines    int     `json:"goroutines"`
	FrameRequests int32   `json:"frame_requests"` // open now: about one a page
	HandlerPanics uint64  `json:"handler_panics"`
	ProgramFaults uint64  `json:"program_faults"` // of the program's own goroutines, which goes on
	LongServed    uint64  `json:"long_served"`
	LongRefused   uint64  `json:"long_refused"`
	Short         bool    `json:"short"`             // of memory: what can wait is refused
	MemoryRefused uint64  `json:"memory_refused"`    // requests refused for it
	Records       any     `json:"records,omitempty"` // the long records' slots (sample.SlotStats)
}

// hMemory serves the process's memory figures.
// TRLC-LINKS: REQ-DSO-161
func (s *Server) hMemory(w http.ResponseWriter, _ *http.Request) {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	w.Header().Set("Cache-Control", "no-store")
	kept, _ := faults.Seen()
	m := memory{
		HeapInUse: ms.HeapInuse, HeapAlloc: ms.HeapAlloc, HeapSys: ms.HeapSys, HeapReleased: ms.HeapReleased, Sys: ms.Sys,
		NextGC: ms.NextGC, Limit: debug.SetMemoryLimit(-1), TotalAlloc: ms.TotalAlloc,
		NumGC: ms.NumGC, GCPauseMS: float64(ms.PauseTotalNs) / 1e6, Goroutines: runtime.NumGoroutine(),
		FrameRequests: s.frameRequests.Load(), HandlerPanics: s.panics.Load(), ProgramFaults: kept, LongServed: s.longServed.Load(), LongRefused: s.longRefused.Load(),
		Short: s.short(), MemoryRefused: s.memRefused.Load(),
	}
	if s.records != nil {
		m.Records = s.records()
	}
	WriteJSON(w, m)
}

// WithRecordSlots has /debug/memory state the long records' slots.
// TRLC-LINKS: REQ-DSO-161
func WithRecordSlots(stats func() any) Option { return func(s *Server) { s.records = stats } }

// WithMemoryShort tells the server when the scope is short of memory: it then
// refuses what can wait (canWait) and frame requests beyond one page's.
// TRLC-LINKS: REQ-DSO-161
func WithMemoryShort(short func() bool) Option { return func(s *Server) { s.memShort = short } }

// short reports the scope short of memory.
// TRLC-LINKS: REQ-DSO-161
func (s *Server) short() bool { return s.memShort != nil && s.memShort() }

// refuseShort answers a request the scope has no memory for now.
// TRLC-LINKS: REQ-DSO-161
func (s *Server) refuseShort(w http.ResponseWriter) {
	s.memRefused.Add(1)
	w.Header().Set("Retry-After", "2")
	http.Error(w, "the scope is short of memory: ask again in a moment", http.StatusServiceUnavailable)
}

// The wait of a request that can wait: longer than two collections of the
// scope's memory watch are apart, so that a request is refused only for memory
// in use, never for garbage not collected yet.
const (
	shortWait = 4 * time.Second
	shortLook = 100 * time.Millisecond
)

// enoughSoon waits, shortWait at most, until the scope is not short of memory;
// false when it still is or the asker has gone.
// TRLC-LINKS: REQ-DSO-161
func (s *Server) enoughSoon(ctx context.Context) bool {
	for end := time.Now().Add(shortWait); s.short(); {
		if time.Now().After(end) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(shortLook):
		}
	}
	return true
}

// canWait is h for a picture or a record of megabytes, made for the request:
// while the scope is short of memory it waits (enoughSoon), and is refused
// when that does not end.
// TRLC-LINKS: REQ-DSO-161
func (s *Server) canWait(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.enoughSoon(r.Context()) {
			s.refuseShort(w)
			return
		}
		h(w, r)
	}
}
