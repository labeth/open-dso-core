// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/labeth/open-dso-core/webserver/wire"
)

// screenCols is the frame's column count when a page names none.
const screenCols = 800

// frameWireBufCap is the initial pooled buffer size for /api/frame.bin replies.
// frameWireBufMax bounds pooled buffers so a single huge raw frame does not
// pin RAM on a 64 MB ARM device.
const (
	frameWireBufCap = 64 << 10
	frameWireBufMax = 512 << 10
)

// frameWireBufs lends per-request wire buffers for /api/frame.bin replies.
// Buffers are checked out only after Wait returns and returned only after
// WriteWithin finishes, so concurrent and slow readers never share a buffer.
var frameWireBufs = sync.Pool{New: func() any { b := make([]byte, 0, frameWireBufCap); return &b }}

var (
	hdrOctetStream = []string{"application/octet-stream"}
	hdrNoStore     = []string{"no-store"}
)

// V2Only is optional on Frames (with FramesV2): frames that wire v1 cannot
// carry (more than two channels, words wider than 8 bits). Every frame
// request is served in wire v2, whose magic tells a client which wire it
// reads, and caps list frame wire 2 only. A refusal would not do: the page
// asks its first frames before it has read caps, and a 409 on frame.bin is
// how the page learns that another page took the scope over.
type V2Only interface {
	V2Only()
}

// frameParams holds the query parameters parsed once per /api/frame.bin request.
type frameParams struct {
	epoch  string
	lease  string
	view   string
	since  uint64
	cols   int
	waitms int
	end    bool
	full   bool
	raw    bool
	v2     bool
}

// parseFrameParams parses all /api/frame.bin query parameters in one pass,
// avoiding url.Values map allocations for the common unescaped query case.
// TRLC-LINKS: REQ-DSO-163
func parseFrameParams(rawQuery string) frameParams {
	p := frameParams{cols: screenCols}
	if rawQuery == "" {
		return p
	}
	if strings.ContainsAny(rawQuery, "%+;") {
		q, _ := url.ParseQuery(rawQuery)
		p.epoch = q.Get("epoch")
		p.lease = q.Get("lease")
		p.end = q.Get("end") == "1"
		p.view = q.Get("view")
		p.since, _ = strconv.ParseUint(q.Get("since"), 10, 64)
		if c := q.Get("cols"); c != "" {
			if v, err := strconv.Atoi(c); err == nil {
				p.cols = v
			}
		}
		p.full = q.Get("full") == "1"
		p.waitms, _ = strconv.Atoi(q.Get("waitms"))
		p.raw = q.Get("raw") == "1"
		p.v2 = q.Get("v") == "2"
	} else {
		var seen uint16
		for rest := rawQuery; rest != ""; {
			var part string
			part, rest, _ = strings.Cut(rest, "&")
			if part == "" {
				continue
			}
			k, v, _ := strings.Cut(part, "=")
			switch k {
			case "epoch":
				if seen&(1<<0) == 0 {
					seen |= 1 << 0
					p.epoch = v
				}
			case "lease":
				if seen&(1<<1) == 0 {
					seen |= 1 << 1
					p.lease = v
				}
			case "end":
				if seen&(1<<2) == 0 {
					seen |= 1 << 2
					p.end = v == "1"
				}
			case "view":
				if seen&(1<<3) == 0 {
					seen |= 1 << 3
					p.view = v
				}
			case "since":
				if seen&(1<<4) == 0 {
					seen |= 1 << 4
					p.since, _ = strconv.ParseUint(v, 10, 64)
				}
			case "cols":
				if seen&(1<<5) == 0 {
					seen |= 1 << 5
					if c, err := strconv.Atoi(v); err == nil {
						p.cols = c
					}
				}
			case "full":
				if seen&(1<<6) == 0 {
					seen |= 1 << 6
					p.full = v == "1"
				}
			case "waitms":
				if seen&(1<<7) == 0 {
					seen |= 1 << 7
					p.waitms, _ = strconv.Atoi(v)
				}
			case "raw":
				if seen&(1<<8) == 0 {
					seen |= 1 << 8
					p.raw = v == "1"
				}
			case "v":
				if seen&(1<<9) == 0 {
					seen |= 1 << 9
					p.v2 = v == "2"
				}
			}
		}
	}
	if p.cols < 64 {
		p.cols = 64
	}
	if p.cols > 4096 {
		p.cols = 4096
	}
	if p.waitms < 0 {
		p.waitms = 0
	}
	if p.waitms > 2000 {
		p.waitms = 2000
	}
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
	if q, ok := fr.(Quiet); ok {
		q.QuietRLock()
		defer q.QuietRUnlock()
	}
	if v2, ok := wantV2(fr, p.v2); ok {
		return appendEncodeV2(dst, v2, FrameQueryV2{FrameQuery: FrameQuery{Since: p.since, Cols: p.cols, Full: p.full}, Raw: p.raw})
	}
	if p.raw {
		return wire.AppendRawFrame(dst, fr.RawFrame(p.since))
	}
	return wire.AppendBinFrame(dst, fr.Frame(FrameQuery{Since: p.since, Cols: p.cols, Full: p.full}))
}

// putFrameWireBuf returns bp to frameWireBufs unless its buffer grew past the
// pool capacity bound.
// TRLC-LINKS: REQ-DSO-163
func putFrameWireBuf(bp *[]byte) {
	if cap(*bp) <= frameWireBufMax {
		*bp = (*bp)[:0]
		frameWireBufs.Put(bp)
	}
}

// hFrameBin is the long-poll binary frame endpoint: a small JSON header and
// the raw code payload (wire.AppendBinFrame / wire.AppendFrame2) — about 1 ms
// on a scope's ARM against 50-150 ms of reflective JSON over int16 arrays,
// which capped the browser at a few fps. With since= and waitms= the request
// parks (no locks held) until the scope publishes a newer frame, so delivery
// latency is one response write and the client needs no poll timer:
// request-when-ready IS the backpressure, and a slow client simply skips to
// the newest frame.
// TRLC-LINKS: REQ-DSO-163
func (s *Server) hFrameBin(w http.ResponseWriter, r *http.Request) {
	p := parseFrameParams(r.URL.RawQuery)
	if s.claims.supersededValue(p.epoch) {
		w.WriteHeader(http.StatusConflict) // 409 — a newer browser claimed the device
		return
	}
	s.frameAt.Store(time.Now().UnixNano())
	fr := s.sc.Frames()
	// A consumer that needs true samples renews a lease before waiting (a
	// closed analyzer lets it expire): lease=raw for full-rate samples (eye,
	// super-res), lease=spectrum for the frames a spectrum is taken of (FFT,
	// spectrogram: the display's SPECTRUM asks for the same), lease=samples for
	// evenly sampled ones, lease=search for the whole records BUS's search
	// reads at slow timebases (no roll). Live frames are otherwise time-ordered envelopes,
	// fast whatever is enabled.
	switch p.lease {
	case NeedRaw, NeedSpectrum, NeedSamples, NeedSearch:
		if p.end { // a consumer done with it: the live view back at once
			if fr.Lease(Need{Kind: p.lease}) {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		} else {
			fr.Lease(Need{Kind: p.lease, Hold: 3 * time.Second})
		}
	}
	// The page zoomed into a live envelope asks for its stretch at full detail
	// (view=a,b,cols: screen widths from the trigger and the canvas columns,
	// renewed with every poll); view=off ends it.
	if p.view != "" {
		if vw, ok := parseViewWindow(p.view); ok {
			fr.Lease(Need{Kind: NeedView, Hold: 2 * time.Second, View: vw})
		} else {
			fr.Lease(Need{Kind: NeedView})
		}
	}
	// Park even for since=0: the wait returns immediately once ANY frame has
	// published, and blocks when none has — otherwise a fresh page against an
	// idle scope hot-loops instant unchanged replies at the client's tick.
	if p.waitms > 0 {
		fr.Wait(p.since, time.Duration(p.waitms)*time.Millisecond)
	}
	bp, ok := frameWireBufs.Get().(*[]byte)
	if !ok {
		b := make([]byte, 0, frameWireBufCap)
		bp = &b
	}
	defer putFrameWireBuf(bp)
	// Serialize under the quiet READ-lock so this CPU burst pauses during the
	// scope's load-sensitive windows (an arm-settle and drain it would
	// otherwise corrupt on a single core). Held only for the ~ms of
	// serialization, not the network write.
	buf := encodeFrameQuiet((*bp)[:0], fr, p)
	*bp = buf
	hdr := w.Header()
	hdr["Content-Type"] = hdrOctetStream
	hdr["Cache-Control"] = hdrNoStore
	hdr.Set("Content-Length", strconv.Itoa(len(buf)))
	WriteWithin(w, buf, 5*time.Second)
}
