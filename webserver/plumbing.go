// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"sync"
	"time"
)

// PageCSP is the strict same-origin CSP of the pages. Script and connect are
// 'self' only (no inline script — every module is an external same-origin
// classic script). style keeps 'unsafe-inline' for the display:none hooks.
// img allows data: for the canvas PNG export. Media and the manifest fall
// back to 'self'.
const PageCSP = "default-src 'self'; script-src 'self'; connect-src 'self'; " +
	"style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
	"object-src 'none'; base-uri 'none'"

// WriteBadJSON answers a request whose body is not the JSON it takes.
// TRLC-LINKS: REQ-DSO-162
func WriteBadJSON(w http.ResponseWriter) {
	WriteJSON(w, map[string]any{"ok": false, "err": "bad json"})
}

// jsonWithin bounds the writing of a JSON reply.
const jsonWithin = 20 * time.Second

// WriteJSON writes v as the JSON reply, within jsonWithin.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-162, REQ-DSO-163, REQ-DSO-164
func WriteJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	endWritesIn(w, jsonWithin)
	_ = json.NewEncoder(w).Encode(v) // a client that went away has no one to report to
}

// unwrapWriteDeadliner finds a SetWriteDeadline implementation through any
// http.ResponseWriter Unwrap chain, avoiding ResponseController's error
// allocations on writers without deadlines (test and WASM recorders).
// TRLC-LINKS: REQ-DSO-163
func unwrapWriteDeadliner(w http.ResponseWriter) (interface{ SetWriteDeadline(time.Time) error }, bool) {
	for w != nil {
		if wd, ok := w.(interface{ SetWriteDeadline(time.Time) error }); ok {
			return wd, true
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return nil, false
		}
		w = u.Unwrap()
	}
	return nil, false
}

// endWritesIn has what is written of the reply from now on fail once d is
// over. The server sets no global timeouts (the long-polls depend on that), so
// a half-open peer must not hold the goroutine for minutes. The deadline stays:
// net/http writes the reply's last 4 KB, or all of a small one, only after the
// handler has returned, and takes the deadline off itself before it reads the
// connection's next request. A writer without deadlines (a test recorder)
// writes unbounded.
// TRLC-LINKS: REQ-DSO-163
func endWritesIn(w http.ResponseWriter, d time.Duration) {
	if wd, ok := unwrapWriteDeadliner(w); ok {
		_ = wd.SetWriteDeadline(time.Now().Add(d))
	}
}

// WriteWithin writes b, which with the rest of the reply has d to go
// (endWritesIn); a failed write has no one to report to.
// TRLC-LINKS: REQ-DSO-163
func WriteWithin(w http.ResponseWriter, b []byte, d time.Duration) { writeWithin(w, b, d) }

// writeWithin is WriteWithin; false: the write failed.
// TRLC-LINKS: REQ-DSO-163
func writeWithin(w http.ResponseWriter, b []byte, d time.Duration) bool {
	endWritesIn(w, d)
	_, err := w.Write(b) //nolint:gosec // G705: a frame, sent as application/octet-stream, never as a page
	return err == nil
}

// DecodeSmall decodes the first JSON value of a body of at most 4 KB, as
// the stream decoder did, read whole into a pooled buffer: a body that is one
// value (all of them, in practice) is unmarshalled without a decoder and its
// buffers; one with more after it still decodes its first value.
// TRLC-LINKS: REQ-DSO-162
func DecodeSmall(body io.Reader, v any) error {
	buf, ok := smallBodies.Get().(*[4 << 10]byte)
	if !ok {
		buf = new([4 << 10]byte)
	}
	defer smallBodies.Put(buf)
	n, err := io.ReadFull(body, buf[:])
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return err
	}
	if json.Unmarshal(buf[:n], v) == nil {
		return nil
	}
	return json.NewDecoder(bytes.NewReader(buf[:n])).Decode(v)
}

// smallBodies lends the 4 KB request buffers.
var smallBodies = sync.Pool{New: func() any { return new([4 << 10]byte) }}

// ReadBody reads r to its end into dst (grown once to n when the length is
// known and at most limit).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func ReadBody(r io.Reader, dst []byte, n, limit int64) ([]byte, error) {
	if n > 0 && n <= limit {
		dst = slices.Grow(dst, int(n)+1)
	}
	for {
		if len(dst) == cap(dst) {
			dst = slices.Grow(dst, 64<<10)
		}
		k, err := r.Read(dst[len(dst):cap(dst)])
		dst = dst[:len(dst)+k]
		if err == io.EOF {
			return dst, nil
		}
		if err != nil {
			return dst, err
		}
	}
}
