// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"net/http"
	"strconv"
	"sync/atomic"
	"time"
)

// Epoch is the single-active-client token. Each page load calls /api/claim,
// which bumps it; every request of the page carries its claimed epoch and is
// refused (409) once a newer client has claimed (owned, hFrameBin). So
// a second browser "steals" the device and the first stops polling — the
// device serves at most ONE live client, bounding the CPU that competes with
// the acquisition. Epoch 0 (unclaimed: SCPI, curl, tests) is never refused.
// It starts at the server's start time, so a page claimed before a restart
// (its scripts the old build's) holds an epoch this run never issued and is
// refused once a page claims in this run.
type Epoch struct {
	cur   atomic.Uint64
	start uint64
}

// NewEpoch starts the epoch at the current time.
// TRLC-LINKS: REQ-DSO-161
func NewEpoch() *Epoch {
	e := &Epoch{start: uint64(time.Now().UnixMilli())}
	e.cur.Store(e.start)
	return e
}

// Current is the epoch last issued (the start before any claim).
// TRLC-LINKS: REQ-DSO-161
func (e *Epoch) Current() uint64 { return e.cur.Load() }

// ServeClaim issues a fresh epoch. The page calls it once on load; opening a
// second browser bumps the epoch and takes over.
// TRLC-LINKS: REQ-DSO-161
func (e *Epoch) ServeClaim(w http.ResponseWriter, _ *http.Request) {
	n := e.cur.Add(1)
	w.Header().Set("Content-Type", "application/json")
	// The encoder's text for the map, written directly.
	// A write to a client that went away has no one to report to.
	var buf [40]byte
	b := append(buf[:0], `{"epoch":`...)
	b = strconv.AppendUint(b, n, 10)
	b = append(b, "}\n"...)
	_, _ = w.Write(b)
}

// Superseded reports whether a request's ?epoch is not the active client's
// once a browser has claimed in this run: an older one (a newer browser has
// claimed) or one from before a restart. epoch 0 / absent (SCPI, curl,
// tests) is exempt, and so is every page until a claim in this run.
// TRLC-LINKS: REQ-DSO-161
func (e *Epoch) Superseded(r *http.Request) bool {
	return e.supersededValue(r.URL.Query().Get("epoch"))
}

// EpochHeader names the epoch of the page that sends a request, on every request
// of the page but those that carry it as ?epoch. A decoded capture's own ?epoch
// is another count, so a change is never judged by the query alone.
const EpochHeader = "X-Dso-Epoch"

// owned is h for the active page: a request of a superseded page is refused
// (409) whatever it asks, as its frames are, so nothing it still has open (a
// key, a control, a page's timer) works the scope of another. SCPI, tools and
// the phone remote, which works beside the page and claims nothing, name no
// epoch and are served.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-162
func (e *Epoch) owned(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// a page that goes says so by a beacon, which carries no header
		if e.supersededValue(r.Header.Get(EpochHeader)) || r.URL.Path == "/api/stream/page" && e.Superseded(r) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set(EpochHeader, "superseded") // which 409 it is
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"ok":false,"err":"another browser took control of the scope"}` + "\n"))
			return
		}
		h.ServeHTTP(w, r)
	})
}

// supersededValue reports whether a parsed ?epoch query value is superseded.
// TRLC-LINKS: REQ-DSO-161
func (e *Epoch) supersededValue(q string) bool {
	if q == "" {
		return false
	}
	n, err := strconv.ParseUint(q, 10, 64)
	if err != nil || n == 0 {
		return false
	}
	cur := e.cur.Load()
	return cur != e.start && n != cur
}
