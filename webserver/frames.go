// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/labeth/open-dso-core/webserver/wire"
)

// screenCols is the frame's column count when a page names none.
const screenCols = 800

// frameWireBufMax bounds the reply buffers kept: a scope of 64 MB sends at
// most about 90 KB a frame (two channels of 20480 precision words), and one
// huge record must not pin its size.
const frameWireBufMax = 512 << 10

// frameWireBufs lends each /api/frame.bin request its reply buffer: taken
// after the wait, given back when the write has returned, so no two requests
// share one and a parked request holds none.
var frameWireBufs = sync.Pool{New: func() any { return new([]byte) }}

var (
	hdrOctetStream = []string{"application/octet-stream"}
	hdrNoStore     = []string{"no-store"}
	hdrFrames      = []string{"application/x-dso-frames"} // several, each after its length
)

// frameParams holds the query parameters parsed once per /api/frame.bin request.
type frameParams struct {
	epoch  string
	lease  string
	view   string
	meas   bool // the page shows a mean or an RMS
	since  uint64
	cols   int
	waitms int
	stream time.Duration // how long one reply may bring frame after frame; 0: it brings one
	end    bool
	full   bool
	raw    bool
	short  bool // FrameQuery.Short: the server's, not in the query
}

// frameKeys are the query's keys.
var frameKeys = [...]string{"since", "cols", "full", "waitms", "epoch", "view", "raw", "lease", "end", "stream", "meas"}

// parseFrameParams reads the /api/frame.bin query in one pass, by net/url's
// rules (the first of a repeated key counts, a pair with a bad escape or a
// semicolon is dropped) without its map.
// TRLC-LINKS: REQ-DSO-163
func parseFrameParams(rawQuery string) frameParams {
	p := frameParams{cols: screenCols}
	var seen [len(frameKeys)]bool
	for rest := rawQuery; rest != ""; {
		var pair string
		pair, rest, _ = strings.Cut(rest, "&")
		if strings.Contains(pair, ";") {
			continue
		}
		k, v, _ := strings.Cut(pair, "=")
		k, errK := url.QueryUnescape(k) // the string itself when it has no escape
		v, errV := url.QueryUnescape(v)
		if errK != nil || errV != nil {
			continue
		}
		i := slices.Index(frameKeys[:], k)
		if i < 0 || seen[i] {
			continue
		}
		seen[i] = true
		switch k {
		case "epoch":
			p.epoch = v
		case "lease":
			p.lease = v
		case "end":
			p.end = v == "1"
		case "view":
			p.view = v
		case "since":
			if n, err := strconv.ParseUint(v, 10, 64); err == nil {
				p.since = n
			}
		case "cols":
			if n, err := strconv.Atoi(v); err == nil {
				p.cols = n
			}
		case "full":
			p.full = v == "1"
		case "waitms":
			if n, err := strconv.Atoi(v); err == nil {
				p.waitms = n
			}
		case "raw":
			p.raw = v == "1"
		case "meas":
			p.meas = v == "1"
		case "stream":
			if n, err := strconv.Atoi(v); err == nil {
				p.stream = min(max(time.Duration(n)*time.Millisecond, 0), streamMost)
			}
		}
	}
	p.cols = min(max(p.cols, 64), 4096)
	p.waitms = min(max(p.waitms, 0), 2000)
	return p
}

// parseViewWindow parses "a,b,cols" (view= query parameter) without fmt.Sscanf.
// TRLC-LINKS: REQ-DSO-163
func parseViewWindow(v string) (ViewWindow, bool) {
	sa, rest, ok := strings.Cut(v, ",")
	if !ok {
		return ViewWindow{}, false
	}
	sb, sc, ok := strings.Cut(rest, ",")
	if !ok {
		return ViewWindow{}, false
	}
	a, errA := strconv.ParseFloat(sa, 64)
	b, errB := strconv.ParseFloat(sb, 64)
	cols, errC := strconv.Atoi(sc)
	if errA != nil || errB != nil || errC != nil ||
		math.IsNaN(a) || math.IsInf(a, 0) || math.IsNaN(b) || math.IsInf(b, 0) {
		return ViewWindow{}, false
	}
	return ViewWindow{A: a, B: b, Cols: cols}, true
}

// encodeFrameQuiet serializes a frame into dst under fr's Quiet read-lock when
// present, so the CPU burst pauses during load-sensitive acquisition windows.
// TRLC-LINKS: REQ-DSO-163
func encodeFrameQuiet(dst []byte, fr Frames, p frameParams) []byte {
	return encodeQuiet(dst, fr, p, func(f *wire.Frame) { fr.Frame(p.query(), f) })
}

// encodeQuiet is encodeFrameQuiet of the frame that fill gives.
// TRLC-LINKS: REQ-DSO-163
func encodeQuiet(dst []byte, fr Frames, p frameParams, fill func(*wire.Frame)) []byte {
	if q, ok := fr.(Quiet); ok {
		q.QuietRLock()
		defer q.QuietRUnlock()
	}
	return appendFilled(dst, p.since, fill)
}

// query is what the request asks of the scope's frames.
// TRLC-LINKS: REQ-DSO-163
func (p frameParams) query() FrameQuery {
	return FrameQuery{Since: p.since, Cols: p.cols, Full: p.full, Raw: p.raw, Short: p.short}
}

// hFrameBin is the long-poll binary frame endpoint: a small JSON header and
// the stored code words (wire.AppendFrame) — about 1 ms on a scope's ARM,
// where reflective JSON over the samples takes 50-150 ms and would cap the
// browser at a few fps. With since= and waitms= the request
// parks (no locks held) until the scope publishes a newer frame, so delivery
// latency is one response write and the client needs no poll timer: the frame
// pace (SetFramePace) and request-when-ready are the backpressure, and a slow
// client simply skips to the newest frame.
// TRLC-LINKS: REQ-DSO-163
func (s *Server) hFrameBin(w http.ResponseWriter, r *http.Request) {
	p := parseFrameParams(r.URL.RawQuery)
	if s.claims.supersededValue(p.epoch) {
		w.WriteHeader(http.StatusConflict) // 409 — a newer browser claimed the device
		return
	}
	open := s.frameRequests.Add(1)
	defer s.frameRequests.Add(-1)
	if open > pageFrames && s.short() {
		s.refuseShort(w)
		return
	}
	fr := s.sc.Frames()
	// A consumer that needs true samples renews a lease before waiting (a
	// closed analyzer lets it expire): lease=raw for full-rate samples (eye,
	// super-res), lease=spectrum for the frames a spectrum is taken of (FFT,
	// spectrogram: the display's SPECTRUM asks for the same), lease=samples for
	// evenly sampled ones, lease=search for the whole records BUS's search
	// reads at slow timebases (no roll). Live frames are otherwise time-ordered envelopes,
	// fast whatever is enabled.
	sf, turns := fr.(SampleFrames)
	turns = turns && sf.LendsSamples() && p.raw && p.lease == NeedRaw && p.waitms > 0 && !p.end
	switch p.lease {
	case NeedRaw, NeedSpectrum, NeedSamples, NeedSearch:
		if p.end { // a consumer done with it: the live view back at once
			if fr.Lease(Need{Kind: p.lease}) {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		} else if !turns { // serveSamples leases when the request's turn is due
			fr.Lease(Need{Kind: p.lease, Hold: 3 * time.Second})
		}
	}
	// The page zoomed into a live envelope asks for its stretch at full detail
	// (view=a,b,cols: screen widths from the trigger and the canvas columns,
	// renewed with every poll); view=off ends it.
	zoomed := false
	if p.view != "" {
		var vw ViewWindow
		if vw, zoomed = parseViewWindow(p.view); zoomed {
			fr.Lease(Need{Kind: NeedView, Hold: 2 * time.Second, View: vw})
		} else {
			fr.Lease(Need{Kind: NeedView})
		}
	}
	if p.meas { // a mean or an RMS on the page: they are read of the live records while asked for
		fr.Lease(Need{Kind: NeedMoments, Hold: 3 * time.Second})
	}
	feed := pictureFeed
	if p.raw {
		feed = rawFeed
		if p.lease != NeedSpectrum { // the page's own spectrum is no tool
			s.pace.collecting()
		}
	}
	// Park even for since=0: the wait returns immediately once ANY frame has
	// published, and blocks when none has — otherwise a fresh page against an
	// idle scope hot-loops instant unchanged replies at the client's tick.
	if turns {
		s.serveSamples(w, r, fr, sf, p)
		return
	}
	if p.waitms > 0 {
		most := time.Duration(p.waitms) * time.Millisecond
		most = s.pace.wait(r.Context(), feed, most)
		end := time.Now().Add(most)
		if vf, ok := fr.(ViewFrames); ok && zoomed && !p.raw {
			if fill, release := vf.ViewFrame(p.query(), most); fill != nil {
				bp, _ := frameWireBufs.Get().(*[]byte)
				buf := encodeQuiet((*bp)[:0], fr, p, fill)
				release()
				s.writeFrame(w, bp, buf)
				return
			}
		}
		fr.Wait(p.since, max(time.Until(end), 0))
	}
	lf, lends := fr.(LongFrames)
	if lends && lf.Long(p.query()) {
		s.serveLong(w, r, fr, lf, p)
		return
	}
	if p.raw {
		defer s.pace.charge(s.clock)()
	}
	p.short = lends
	if p.stream > 0 && !p.raw && p.waitms > 0 {
		s.serveFrames(w, r, fr, p)
		return
	}
	bp, _ := frameWireBufs.Get().(*[]byte)
	// Serialize under the quiet READ-lock so this CPU burst pauses during the
	// scope's load-sensitive windows (an arm-settle and drain it would
	// otherwise corrupt on a single core). Held only for the ~ms of
	// serialization, not the network write.
	buf := encodeFrameQuiet((*bp)[:0], fr, p)
	if lends && lf.Long(p.query()) {
		// a long record came while the quiet lock was waited for, as after
		// every Single: buf says no news of it
		*bp = buf
		frameWireBufs.Put(bp)
		s.serveLong(w, r, fr, lf, p)
		return
	}
	s.writeFrame(w, bp, buf)
}

// writeFrame sends the encoded frame buf, in storage bp lent.
// TRLC-LINKS: REQ-DSO-163
func (s *Server) writeFrame(w http.ResponseWriter, bp *[]byte, buf []byte) {
	hdr := w.Header()
	hdr["Content-Type"] = hdrOctetStream
	hdr["Cache-Control"] = hdrNoStore
	hdr.Set("Content-Length", strconv.Itoa(len(buf)))
	WriteWithin(w, buf, 5*time.Second)
	if cap(buf) <= frameWireBufMax {
		*bp = buf
		frameWireBufs.Put(bp)
	}
}
