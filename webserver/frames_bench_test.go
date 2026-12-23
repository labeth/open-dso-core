// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/webserver"
	"github.com/labeth/open-dso-core/webserver/webtest"
	"github.com/labeth/open-dso-core/webserver/wire"
)

// benchScope is a zero-allocation Scope implementation over prebuilt frames
// so benchmarks isolate the webserver + wire frame path.
type benchScope struct {
	*webtest.Fake
	frames benchFrames
}

// Frames returns the prebuilt benchFrames source.
// TRLC-LINKS: REQ-DSO-163
func (s *benchScope) Frames() webserver.Frames { return &s.frames }

// benchFrames serves prebuilt frames with a Quiet lock: a two-channel 8-bit
// scope's reply, or with sample set every channel's stored words; and its
// record raw.
type benchFrames struct {
	mu      sync.RWMutex
	sample  bool
	reply   wire.FrameReply
	raw     wire.FrameReply // the raw shape's header
	codes   [2][]uint8      // and its record
	sf      *sample.Frame
	m1, m2  *measure.Result
	leases  int
	lastEnd bool
}

// TRLC-LINKS: REQ-DSO-163
func (b *benchFrames) QuietRLock() { b.mu.RLock() }

// TRLC-LINKS: REQ-DSO-163
func (b *benchFrames) QuietRUnlock() { b.mu.RUnlock() }

// TRLC-LINKS: REQ-DSO-163
func (b *benchFrames) Wait(uint64, time.Duration) {}

// TRLC-LINKS: REQ-DSO-163
func (b *benchFrames) Lease(n webserver.Need) bool {
	b.leases++
	b.lastEnd = n.Hold == 0
	return true
}

// TRLC-LINKS: REQ-DSO-163
func (b *benchFrames) Frame(q webserver.FrameQuery, dst *wire.Frame) {
	switch {
	case q.Since == b.sf.Seq:
		dst.Header = wire.FrameHeader{Seq: b.sf.Seq, Unchanged: true, EdgeX: -1, TriggerAt: -1}
		return
	case q.Raw:
		dst.FromRecord(b.raw, b.codes, [2][]uint16{})
		return
	case !b.sample:
		dst.FromReply(b.reply)
		return
	}
	dst.FromSample(b.sf)
	n := b.sf.Len()
	h := &dst.Header
	h.Cols, h.Depth, h.EdgeX = n, n, b.sf.TriggerAt
	h.ColSpanS, h.DtS = float64(n)*b.sf.SampleS, b.sf.SampleS
	h.EdgeFrac, h.WinFrac = 0.5, 0.5
	h.MeasSeq = b.sf.Seq
	dst.Traces[0].Coupling, dst.Traces[0].Meas = "DC", b.m1
	dst.Traces[1].Coupling, dst.Traces[1].Meas = "AC", b.m2
}

// newBenchScope constructs a benchScope with n samples per channel, served
// as a reply or, sampled, as the frame's stored words.
// TRLC-LINKS: REQ-DSO-163
func newBenchScope(n int, sampled, precision bool) *benchScope {
	m1 := &measure.Result{
		Vpp: 3.3, Vmax: 1.65, Vmin: -1.65, Vmean: 0.001, Vrms: 1.16, VrmsAC: 1.16,
		Vtop: 1.6, Vbase: -1.6, Vampl: 3.2, Freq: 1000, Period: 1e-3, Duty: 50,
		RiseS: 1e-8, FallS: 1e-8, PosWidthS: 5e-4, NegWidthS: 5e-4, HasTiming: true,
	}
	m2 := &measure.Result{Vpp: 1.2, Vmax: 0.6, Vmin: -0.6, Vrms: 0.42, VrmsAC: 0.42}
	c1, c2 := make([]int16, 800), make([]int16, 800)
	for i := range 800 {
		c1[i] = int16(128 + (i % 60))
		c2[i] = int16(128 - (i % 60))
	}
	raw := [2][]uint8{make([]uint8, n), make([]uint8, n)}
	for i := range n {
		raw[0][i], raw[1][i] = byte(i), byte(n+i)
	}
	sf := &sample.Frame{
		Content: sample.RawFullRate, Flags: sample.Ordered | sample.Interp,
		SampleS: 2e-9, CaptureS: 2e-9, AcqDecim: 1, Depth: n, WinPoints: n / 2,
		TriggerAt: float64(n) / 2, TrigKind: sample.HardwareNode, Seq: 42,
		Status:    sample.Status{Triggered: true, Coherent: true},
		Snapshot:  sample.Settings{TdivS: 1e-6, DisplayedS: 1e-6},
		SourcePtp: 120,
	}
	if precision {
		sf.Flags |= sample.Precision
	}
	for ch := range 2 {
		u8 := make([]uint8, n)
		p16 := make([]uint16, n)
		for i := range n {
			v := uint8((i*5 + ch*41) & 0xff)
			u8[i] = v
			p16[i] = uint16(v)<<8 | uint16(i&0xff)
		}
		sf.Traces = append(sf.Traces, sample.Trace{
			Ch: ch, Format: sample.CodeFormat{Bits: 8, Storage: sample.U8, Max: 255, Mid: 128},
			Codes8: u8, Precision: p16, PrecisionFrac: 8, Valid: n,
			Scale: sample.Scale{Zero: 128, PerCode: 0.04, OffsetV: 0}, CodesPerDiv: 25,
		})
	}
	return &benchScope{
		Fake: webtest.NewFake(true),
		frames: benchFrames{
			reply: wire.FrameReply{
				Seq: 42, Cols: 800, EdgeX: 400, TdivS: 1e-6, DisplayedS: 1e-6, ColSpanS: 1e-5,
				DtS: 1.25e-8, EdgeFrac: 0.5, WinFrac: 1, Vpc1: 0.04, Vpc2: 0.04,
				Interp: true, Trigd: true, Coherent: true, Ptp: 120, TriggerKind: "hardware-edge",
				C1: c1, C2: c2, M1: m1, M2: m2, MeasSeq: 42,
			},
			raw: wire.FrameReply{
				Seq: 42, Cols: n, EdgeX: float64(n) / 2, SampleS: 2e-9,
				ColSpanS: float64(n) * 2e-9, TdivS: 1e-6, DisplayedS: 1e-6,
				EdgeFrac: -1, WinFrac: 1, Vpc1: 0.04, Vpc2: 0.04,
			},
			codes:  raw,
			sample: sampled,
			sf:     sf, m1: m1, m2: m2,
		},
	}
}

// discardWriter is a minimal http.ResponseWriter that avoids ResponseRecorder
// buffer growth allocations during server-side benchmarks.
type discardWriter struct {
	h      http.Header
	status int
	n      int
}

// TRLC-LINKS: REQ-DSO-163
func (d *discardWriter) Header() http.Header { return d.h }

// TRLC-LINKS: REQ-DSO-163
func (d *discardWriter) WriteHeader(code int) { d.status = code }

// TRLC-LINKS: REQ-DSO-163
func (d *discardWriter) Write(p []byte) (int, error) {
	d.n += len(p)
	return len(p), nil
}

// reset clears per-request state while reusing the header map.
// TRLC-LINKS: REQ-DSO-163
func (d *discardWriter) reset() {
	clear(d.h)
	d.status, d.n = 0, 0
}

// TestFrameRouteBytesPinned pins the exact response bytes of /api/frame.bin
// for a reply, a raw record, stored codes, precision words and an unchanged
// frame by length and SHA-256 digest, and as the encoder gives them.
// TRLC-LINKS: REQ-DSO-163
func TestFrameRouteBytesPinned(t *testing.T) {
	for _, tc := range []struct {
		name               string
		sampled, precision bool
		path               string
		q                  webserver.FrameQuery
		wantLen            int
		wantSHA            string
	}{
		{name: "reply", path: "/api/frame.bin?since=0&cols=800&full=1&waitms=0", q: webserver.FrameQuery{Cols: 800, Full: true}, wantLen: 2952, wantSHA: "4fc8775e4bea81c6c39ff1ccda48b7b90a5234c01d17fe7346bc64b4110d77ad"},
		{name: "raw", path: "/api/frame.bin?raw=1&since=0&waitms=0", q: webserver.FrameQuery{Cols: 800, Raw: true}, wantLen: 1200, wantSHA: "1bcf8eed8e1c5148698273c9134fefed3982dacb471ef9423aa628bb4076e365"},
		{
			name: "codes", sampled: true, path: "/api/frame.bin?since=0&cols=800&full=1&waitms=0", q: webserver.FrameQuery{Cols: 800, Full: true},
			wantLen: 2040, wantSHA: "5dacb215a7c9ecc92c7f3536d0381dbb26533b90ceb1087d21a611ca03c20e9d",
		},
		{
			name: "precision", sampled: true, precision: true, path: "/api/frame.bin?since=0&cols=800&full=1&waitms=0", q: webserver.FrameQuery{Cols: 800, Full: true},
			wantLen: 2592, wantSHA: "b85a06cbefb9db0644f2542fecd69a4b2c6d2309ecb8aee2de2e988e57905007",
		},
		{
			name: "unchanged", path: "/api/frame.bin?since=42&cols=800&waitms=0", q: webserver.FrameQuery{Since: 42, Cols: 800},
			wantLen: 216, wantSHA: "31cba302287cf137484b7388ed46e2f284c73ce33682858cf0feb685d63a0e99",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc := newBenchScope(256, tc.sampled, tc.precision)
			h := webserver.New(sc).Handler()
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, tc.path, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d", rec.Code)
			}
			got := rec.Body.Bytes()
			sum := sha256.Sum256(got)
			gotSHA := hex.EncodeToString(sum[:])
			if len(got) != tc.wantLen || gotSHA != tc.wantSHA {
				t.Fatalf("golden pin mismatch: len=%d (want %d), sha256=%s (want %s)", len(got), tc.wantLen, gotSHA, tc.wantSHA)
			}
			if want := encoded(t, sc, tc.q); !bytes.Equal(got, want) {
				t.Fatalf("route vs encoder mismatch: len %d vs %d", len(got), len(want))
			}
		})
	}
}

// encoded is sc's frame for q as the encoder lays it out.
// TRLC-LINKS: REQ-DSO-163
func encoded(t *testing.T, sc *benchScope, q webserver.FrameQuery) []byte {
	t.Helper()
	var f wire.Frame
	sc.frames.Frame(q, &f)
	b, err := wire.EncodeFrame2(&f)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// slowCopyWriter delays mid-write to verify pooled frame buffers are never
// recycled before a slow reader's Write finishes.
type slowCopyWriter struct {
	h     http.Header
	code  int
	buf   bytes.Buffer
	delay time.Duration
}

// TRLC-LINKS: REQ-DSO-163
func (w *slowCopyWriter) Header() http.Header { return w.h }

// TRLC-LINKS: REQ-DSO-163
func (w *slowCopyWriter) WriteHeader(code int) { w.code = code }

// TRLC-LINKS: REQ-DSO-163
func (w *slowCopyWriter) Write(p []byte) (int, error) {
	half := len(p) / 2
	w.buf.Write(p[:half])
	time.Sleep(w.delay)
	w.buf.Write(p[half:])
	return len(p), nil
}

// TestFrameRouteConcurrentSlowReaders hammers /api/frame.bin concurrently with
// slow and fast writers across the shapes under -race to verify buffer
// pool ownership safety.
// TRLC-LINKS: REQ-DSO-163
func TestFrameRouteConcurrentSlowReaders(t *testing.T) {
	sc := newBenchScope(2048, true, false)
	h := webserver.New(sc).Handler()
	paths := []struct {
		url  string
		want []byte
	}{
		{"/api/frame.bin?since=0&cols=800&full=1", encoded(t, sc, webserver.FrameQuery{Cols: 800, Full: true})},
		{"/api/frame.bin?raw=1&since=0", encoded(t, sc, webserver.FrameQuery{Raw: true})},
		{"/api/frame.bin?since=42", encoded(t, sc, webserver.FrameQuery{Since: 42})},
	}

	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 10 {
				tc := paths[(id+i)%len(paths)]
				req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, tc.url, nil)
				if id%2 == 0 {
					w := &slowCopyWriter{h: make(http.Header), delay: 2 * time.Millisecond}
					h.ServeHTTP(w, req)
					if !bytes.Equal(w.buf.Bytes(), tc.want) {
						t.Errorf("slow reader %d iter %d (%s): corrupted body", id, i, tc.url)
						return
					}
				} else {
					rec := httptest.NewRecorder()
					h.ServeHTTP(rec, req)
					if !bytes.Equal(rec.Body.Bytes(), tc.want) {
						t.Errorf("fast reader %d iter %d (%s): corrupted body", id, i, tc.url)
						return
					}
				}
			}
		}(g)
	}
	wg.Wait()
}

// TestFrameRouteHTTPTransfer exercises /api/frame.bin over a real HTTP/1.1
// server so wire framing and Content-Length behavior are verified end-to-end.
// TRLC-LINKS: REQ-DSO-163
func TestFrameRouteHTTPTransfer(t *testing.T) {
	sc := newBenchScope(2048, true, false)
	srv := httptest.NewServer(webserver.New(sc).Handler())
	defer srv.Close()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/api/frame.bin?since=0&cols=800&full=1", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	want := encoded(t, sc, webserver.FrameQuery{Cols: 800, Full: true})
	if !bytes.Equal(body, want) {
		t.Fatalf("http body mismatch: %d vs %d bytes", len(body), len(want))
	}
	if resp.ContentLength != int64(len(want)) {
		t.Fatalf("Content-Length = %d, want %d", resp.ContentLength, len(want))
	}
	if len(resp.TransferEncoding) != 0 {
		t.Fatalf("unexpected Transfer-Encoding %v (want non-chunked)", resp.TransferEncoding)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/octet-stream" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q", cc)
	}
}

// TestFrameRouteQueryEdgeCases verifies URL-escaped queries, duplicate query
// keys (first wins), and malformed view/cols/epoch parameters.
// TRLC-LINKS: REQ-DSO-163
func TestFrameRouteQueryEdgeCases(t *testing.T) {
	f := webtest.NewFake(false)
	s := webserver.New(f)
	h := s.Handler()
	// Escaped commas in view= must still renew the view lease.
	rec := serve(t, h, http.MethodGet, "/api/frame.bin?view=0.1%2C0.2%2C1200&cols=100&cols=999", "")
	if rec.Code != http.StatusOK || f.Lease(webserver.NeedView) != 2*time.Second {
		t.Fatalf("escaped view: code=%d lease=%v", rec.Code, f.Lease(webserver.NeedView))
	}
	// Non-finite view= must clear the view lease, not pass NaN.
	rec = serve(t, h, http.MethodGet, "/api/frame.bin?view=NaN,0.2,1200&cols=64", "")
	if rec.Code != http.StatusOK || f.Lease(webserver.NeedView) != 0 {
		t.Fatalf("NaN view: code=%d lease=%v", rec.Code, f.Lease(webserver.NeedView))
	}
	// Duplicate cols= keeps first occurrence (100, not 200).
	rec = serve(t, h, http.MethodGet, "/api/frame.bin?cols=100&cols=200", "")
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"cols":100`)) {
		t.Fatalf("duplicate cols: code=%d body=%q", rec.Code, rec.Body.Bytes()[:min(200, rec.Body.Len())])
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkFrameRouteReply(b *testing.B) {
	sc := newBenchScope(2048, false, false)
	h := webserver.New(sc).Handler()
	req := httptest.NewRequestWithContext(b.Context(), http.MethodGet, "/api/frame.bin?since=0&cols=800&full=1&waitms=0&epoch=0", nil)
	w := &discardWriter{h: make(http.Header, 8)}
	b.ReportAllocs()
	for b.Loop() {
		w.reset()
		h.ServeHTTP(w, req)
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkFrameRouteRaw(b *testing.B) {
	sc := newBenchScope(20480, false, false)
	h := webserver.New(sc).Handler()
	req := httptest.NewRequestWithContext(b.Context(), http.MethodGet, "/api/frame.bin?raw=1&lease=spectrum&since=0&waitms=0", nil)
	w := &discardWriter{h: make(http.Header, 8)}
	b.ReportAllocs()
	for b.Loop() {
		w.reset()
		h.ServeHTTP(w, req)
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkFrameRouteCodes(b *testing.B) {
	sc := newBenchScope(20480, true, false)
	h := webserver.New(sc).Handler()
	req := httptest.NewRequestWithContext(b.Context(), http.MethodGet, "/api/frame.bin?since=0&cols=800&full=1&waitms=0&epoch=0&view=0.1,0.9,800", nil)
	w := &discardWriter{h: make(http.Header, 8)}
	b.ReportAllocs()
	for b.Loop() {
		w.reset()
		h.ServeHTTP(w, req)
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkFrameRoutePrecision(b *testing.B) {
	sc := newBenchScope(20480, true, true)
	h := webserver.New(sc).Handler()
	req := httptest.NewRequestWithContext(b.Context(), http.MethodGet, "/api/frame.bin?since=0&cols=800&full=1&waitms=0&epoch=0", nil)
	w := &discardWriter{h: make(http.Header, 8)}
	b.ReportAllocs()
	for b.Loop() {
		w.reset()
		h.ServeHTTP(w, req)
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkFrameRouteUnchanged(b *testing.B) {
	sc := newBenchScope(2048, true, false)
	h := webserver.New(sc).Handler()
	req := httptest.NewRequestWithContext(b.Context(), http.MethodGet, "/api/frame.bin?since=42&cols=800&full=1&waitms=0&epoch=0", nil)
	w := &discardWriter{h: make(http.Header, 8)}
	b.ReportAllocs()
	for b.Loop() {
		w.reset()
		h.ServeHTTP(w, req)
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkFrameRouteFake(b *testing.B) {
	h := webserver.New(webtest.NewFake(false)).Handler()
	req := httptest.NewRequestWithContext(b.Context(), http.MethodGet, "/api/frame.bin?since=0&cols=800&full=1&waitms=0", nil)
	w := &discardWriter{h: make(http.Header, 8)}
	b.ReportAllocs()
	for b.Loop() {
		w.reset()
		h.ServeHTTP(w, req)
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkFrameRouteWide(b *testing.B) {
	h := webserver.New(webtest.NewWide()).Handler()
	req := httptest.NewRequestWithContext(b.Context(), http.MethodGet, "/api/frame.bin?since=0&cols=800&full=1&waitms=0", nil)
	w := &discardWriter{h: make(http.Header, 8)}
	b.ReportAllocs()
	for b.Loop() {
		w.reset()
		h.ServeHTTP(w, req)
	}
}
