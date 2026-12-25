// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/webserver/wire"
)

// ticking is a scope with a new frame every 10 ms until stop, its measurements
// new every 200 ms.
type ticking struct {
	from time.Time
	stop time.Duration
}

// seq is the newest frame's.
// TRLC-LINKS: REQ-DSO-163
func (f ticking) seq() uint64 {
	return uint64(min(time.Since(f.from), f.stop)/(10*time.Millisecond)) + 1
}

// TRLC-LINKS: REQ-DSO-163
func (f ticking) Wait(since uint64, most time.Duration) {
	for end := time.Now().Add(most); f.seq() == since && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
}

// TRLC-LINKS: REQ-DSO-163
func (f ticking) Frame(q FrameQuery, dst *wire.Frame) {
	seq := f.seq()
	if seq == q.Since {
		dst.Header = wire.FrameHeader{Seq: seq, Unchanged: true}
		return
	}
	dst.Header = wire.FrameHeader{Seq: seq, MeasSeq: seq - seq%20 + 1}
	dst.Traces = append(dst.Traces[:0], wire.FrameTrace{TraceHeader: wire.TraceHeader{Fmt: wire.CodeFormat{Storage: "u8"}, Meas: &measure.Result{}}})
}

// TRLC-LINKS: REQ-DSO-163
func (ticking) Lease(Need) bool { return false }

// streamed is the frames of a stream's reply.
// TRLC-LINKS: REQ-DSO-163
func streamed(t *testing.T, b []byte) (hs []wire.FrameHeader) {
	t.Helper()
	for len(b) > 0 {
		if len(b) < framePrefix {
			t.Fatalf("%d bytes left over", len(b))
		}
		n := int(binary.LittleEndian.Uint32(b))
		if len(b) < framePrefix+n {
			t.Fatalf("a frame of %d bytes in %d", n, len(b)-framePrefix)
		}
		f, err := wire.DecodeFrame(b[framePrefix:][:n])
		if err != nil {
			t.Fatal(err)
		}
		hs = append(hs, f.Header)
		b = b[framePrefix+n:]
	}
	return hs
}

// One reply brings the frames of the time asked for, each once and at the
// feed's pace, the measurements when they are new; it ends early, saying so,
// when no frame comes, and without a word when another page takes over.
// TRLC-LINKS: REQ-DSO-163
func TestAReplyBringsTheFramesOfASecond(t *testing.T) {
	ask := func(t *testing.T, s *Server, f Frames, epoch string) ([]wire.FrameHeader, time.Duration) {
		t.Helper()
		s.pace.wait(t.Context(), pictureFeed, time.Second) // the first frame's turn, as hFrameBin
		rec, t0 := httptest.NewRecorder(), time.Now()
		s.serveFrames(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/frame.bin", nil), f, frameParams{stream: time.Second, waitms: 300, epoch: epoch})
		return streamed(t, rec.Body.Bytes()), time.Since(t0)
	}
	synctest.Test(t, func(t *testing.T) {
		s := &Server{claims: NewEpoch()}
		s.SetFramePace(50*time.Millisecond, true)
		hs, took := ask(t, s, ticking{time.Now(), time.Hour}, "")
		if len(hs) < 20 || len(hs) > 22 || took < time.Second || took > 1100*time.Millisecond {
			t.Errorf("%d frames in %v, want 21 in a second", len(hs), took)
		}
		var last, meas uint64
		sets := 0
		for _, h := range hs {
			if h.Seq <= last || h.Unchanged {
				t.Errorf("frame %d after %d, unchanged %v", h.Seq, last, h.Unchanged)
			}
			if with := h.Traces[0].Meas != nil; with != (h.MeasSeq != meas) {
				t.Errorf("frame %d: measurements of %d sent %v, the last were of %d", h.Seq, h.MeasSeq, with, meas)
			} else if with {
				sets++
			}
			last, meas = h.Seq, h.MeasSeq
		}
		if sets < 5 || sets > 7 {
			t.Errorf("%d sets of measurements, want one each 200 ms", sets)
		}
		hs, took = ask(t, s, ticking{time.Now(), 100 * time.Millisecond}, "")
		if n := len(hs); n < 2 || !hs[n-1].Unchanged || took > 700*time.Millisecond {
			t.Errorf("a scope that stops: %d frames in %v, the last %+v", n, took, hs[n-1])
		}
		time.AfterFunc(300*time.Millisecond, func() { s.claims.cur.Add(1) })
		if hs, took = ask(t, s, ticking{time.Now(), time.Hour}, "1"); took > 400*time.Millisecond || hs[len(hs)-1].Unchanged {
			t.Errorf("a page that lost its claim got %d frames in %v", len(hs), took)
		}
		// a reply held whole until the handler returns (the demo in a browser)
		rec := httptest.NewRecorder()
		s.serveFrames(struct{ http.ResponseWriter }{rec}, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/frame.bin", nil), ticking{time.Now(), time.Hour}, frameParams{stream: time.Second, waitms: 300})
		if n := len(streamed(t, rec.Body.Bytes())); n != 1 {
			t.Errorf("a reply that cannot be flushed brings %d frames, want 1", n)
		}
	})
}
