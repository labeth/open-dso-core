// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"

	"github.com/labeth/open-dso-core/faults"
	"github.com/labeth/open-dso-core/webserver/wire"
)

// APIVersion is the API's version as /api/caps and /api/status name it.
const APIVersion = 2

// CapsSource is optional on a Scope: its capabilities document. A scope
// without it serves no /api/caps (404) and its status carries no caps_gen:
// the page then stays as it starts, before a scope's caps are read.
type CapsSource interface {
	// Caps is the document now. The server fills API and the wire formats
	// it speaks.
	Caps() wire.Caps
	// CapsGen is Caps().Gen, cheap enough for every status poll.
	CapsGen() uint64
}

// frameStore lends the server's wire frames, reused across requests.
var frameStore = sync.Pool{New: func() any { return new(wire.Frame) }}

// appendEdited builds one frame, passes it through edit and appends it to dst.
// TRLC-LINKS: REQ-DSO-163
func appendEdited(dst []byte, fr Frames, q FrameQuery, edit func(*wire.Frame)) []byte {
	return appendFilled(dst, q.Since, func(f *wire.Frame) {
		fr.Frame(q, f)
		edit(f)
	})
}

// appendFilled appends the frame that fill gives to dst, for a page that
// holds frame since.
// TRLC-LINKS: REQ-DSO-163
func appendFilled(dst []byte, since uint64, fill func(*wire.Frame)) []byte {
	f, _ := frameStore.Get().(*wire.Frame)
	defer frameStore.Put(f)
	f.Reset()
	fill(f)
	origLen := len(dst)
	buf, err := wire.AppendFrame(dst, f)
	if err != nil { // a scope's inconsistent frame: served as no news, never as misread words
		f.Reset()
		f.Header = wire.FrameHeader{Seq: since, Unchanged: true, EdgeX: -1, TriggerAt: -1}
		buf, _ = wire.AppendFrame(dst[:origLen], f)
	}
	return buf
}

// hCaps serves the capabilities document.
// TRLC-LINKS: REQ-DSO-164
func (s *Server) hCaps(w http.ResponseWriter, r *http.Request) {
	cs, ok := s.sc.(CapsSource)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	c := cs.Caps()
	c.API = APIVersion
	c.Wire.Frame = []int{2} // "DSF2" (wire.FrameMagic2)
	if len(c.Wire.Record) == 0 {
		c.Wire.Record = []int{1}
	}
	if len(c.Wire.Sound) == 0 {
		c.Wire.Sound = []int{1}
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, c)
}

// writeStatus writes the status document, with "api", "run_id" (another one
// names an app started since: what a page held of the last one is gone),
// "frame_ms" (the time between two pictures, which all pages share) and
// "caps_gen" first
// (and handler_panics, last_panic once a request ended in a panic, and
// program_faults, last_fault once a goroutine did) when the
// scope serves caps (its own document must not carry those keys):
// the page re-reads /api/caps when caps_gen moves. A scope without caps gets
// its document encoded exactly as it is.
// TRLC-LINKS: REQ-DSO-164
func (s *Server) writeStatus(w http.ResponseWriter, st any) {
	cs, ok := s.sc.(CapsSource)
	if !ok {
		WriteJSON(w, st)
		return
	}
	b, err := json.Marshal(st)
	if err != nil || len(b) < 2 || b[0] != '{' {
		WriteJSON(w, st)
		return
	}
	var out bytes.Buffer
	out.Grow(len(b) + 90)
	out.WriteString(`{"api":`)
	out.WriteString(strconv.Itoa(APIVersion))
	out.WriteString(`,"run_id":`)
	out.WriteString(strconv.FormatUint(s.claims.start, 10))
	out.WriteString(`,"frame_ms":`) // between the pictures all pages share
	out.WriteString(strconv.FormatInt(s.pace.now().Milliseconds(), 10))
	out.WriteString(`,"caps_gen":`)
	out.WriteString(strconv.FormatUint(cs.CapsGen(), 10))
	if n, what := faults.Seen(); n > 0 { // of the program's own goroutines
		b, _ := json.Marshal(what) // a string always encodes
		out.WriteString(`,"program_faults":`)
		out.WriteString(strconv.FormatUint(n, 10))
		out.WriteString(`,"last_fault":`)
		out.Write(b)
	}
	if n := s.panics.Load(); n > 0 {
		out.WriteString(`,"handler_panics":`)
		out.WriteString(strconv.FormatUint(n, 10))
		if what := s.lastPanic.Load(); what != nil {
			b, _ := json.Marshal(*what) // a string always encodes
			out.WriteString(`,"last_panic":`)
			out.Write(b)
		}
	}
	if len(b) > 2 {
		out.WriteByte(',')
	}
	out.Write(b[1:])
	out.WriteByte('\n')
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(out.Bytes())
}
