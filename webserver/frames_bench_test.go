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

// benchFrames serves prebuilt v1, raw, and v2 frames with a Quiet lock.
type benchFrames struct {
	mu      sync.RWMutex
	reply   wire.FrameReply
	raw     wire.RawFrame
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
func (b *benchFrames) Frame(q webserver.FrameQuery) wire.FrameReply {
	if q.Since == b.reply.Seq {
		return wire.FrameReply{Seq: b.reply.Seq, Unchanged: true, EdgeX: -1}
	}
	return b.reply
}

// TRLC-LINKS: REQ-DSO-163
func (b *benchFrames) RawFrame(since uint64) wire.RawFrame {
	if since == b.raw.Header.Seq {
		return wire.RawFrame{Header: wire.FrameReply{Seq: b.raw.Header.Seq, Unchanged: true, EdgeX: -1}, Unchanged: true}
	}
	return b.raw
}

// TRLC-LINKS: REQ-DSO-163
func (b *benchFrames) FrameV2(q webserver.FrameQueryV2, dst *wire.Frame) {
	if q.Since == b.sf.Seq {
		dst.Header = wire.FrameHeader{Seq: b.sf.Seq, Unchanged: true, EdgeX: -1, TriggerAt: -1}
		return
	}
	dst.FromSample(b.sf)
	n := b.sf.Len()
	h := &dst.Header
	h.Raw = q.Raw
	h.Cols, h.Depth, h.EdgeX = n, n, b.sf.TriggerAt
	h.ColSpanS, h.DtS = float64(n)*b.sf.SampleS, b.sf.SampleS
	h.EdgeFrac, h.WinFrac = 0.5, 0.5
	h.MeasSeq = b.sf.Seq
	dst.Traces[0].Coupling, dst.Traces[0].Meas = "DC", b.m1
	dst.Traces[1].Coupling, dst.Traces[1].Meas = "AC", b.m2
}

// newBenchScope constructs a benchScope with n samples per channel.
// TRLC-LINKS: REQ-DSO-163
func newBenchScope(n int, precision bool) *benchScope {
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
	rawPay := make([]byte, 2*n)
	for i := range rawPay {
		rawPay[i] = byte(i)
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
			raw: wire.RawFrame{
				Header: wire.FrameReply{
					Seq: 42, Cols: n, EdgeX: float64(n) / 2, SampleS: 2e-9,
					ColSpanS: float64(n) * 2e-9, TdivS: 1e-6, DisplayedS: 1e-6,
					EdgeFrac: -1, WinFrac: 1, Vpc1: 0.04, Vpc2: 0.04,
				},
				Payload: rawPay,
			},
			sf: sf, m1: m1, m2: m2,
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
// across v1 native, v1 raw, v2 codes, v2 precision, and v2 unchanged against
// golden lengths and SHA-256 digests recorded from the reference encoder.
// TRLC-LINKS: REQ-DSO-163
func TestFrameRouteBytesPinned(t *testing.T) {
	for _, tc := range []struct {
		name      string
		precision bool
		path      string
		wantLen   int
		wantSHA   string
		wantBytes func(sc *benchScope) []byte
	}{
		{
			name:    "v1_native",
			path:    "/api/frame.bin?since=0&cols=800&full=1&waitms=0",
			wantLen: 2532,
			wantSHA: "8bf8b77627c4dcf007b54e2ef056c6b507b7e163ed539f7cb247d592fa028449",
			wantBytes: func(sc *benchScope) []byte {
				return wire.EncodeBinFrame(sc.frames.reply)
			},
		},
		{
			name:    "v1_unchanged",
			path:    "/api/frame.bin?since=42&cols=800&waitms=0",
			wantLen: 237,
			wantSHA: "1116ef80d8c87edc7721b95f62d8d528c1a60a3c36e5eb3e6477f58a341355fa",
			wantBytes: func(*benchScope) []byte {
				return wire.EncodeBinFrame(wire.FrameReply{Seq: 42, Unchanged: true, EdgeX: -1})
			},
		},
		{
			name:    "v1_raw",
			path:    "/api/frame.bin?raw=1&since=0&waitms=0",
			wantLen: 778,
			wantSHA: "4436b2ccc83bde9392d0a92425baad63b9f7a27d6e64070262f810a35cc0bf0c",
			wantBytes: func(sc *benchScope) []byte {
				return wire.EncodeRawFrame(sc.frames.raw)
			},
		},
		{
			name:    "v2_codes",
			path:    "/api/frame.bin?since=0&cols=800&full=1&waitms=0&v=2",
			wantLen: 2040,
			wantSHA: "5dacb215a7c9ecc92c7f3536d0381dbb26533b90ceb1087d21a611ca03c20e9d",
			wantBytes: func(sc *benchScope) []byte {
				var f wire.Frame
				sc.frames.FrameV2(webserver.FrameQueryV2{FrameQuery: webserver.FrameQuery{Cols: 800, Full: true}}, &f)
				b, _ := wire.EncodeFrame2(&f)
				return b
			},
		},
		{
			name:      "v2_precision",
			precision: true,
			path:      "/api/frame.bin?since=0&cols=800&full=1&waitms=0&v=2",
			wantLen:   2592,
			wantSHA:   "b85a06cbefb9db0644f2542fecd69a4b2c6d2309ecb8aee2de2e988e57905007",
			wantBytes: func(sc *benchScope) []byte {
				var f wire.Frame
				sc.frames.FrameV2(webserver.FrameQueryV2{FrameQuery: webserver.FrameQuery{Cols: 800, Full: true}}, &f)
				b, _ := wire.EncodeFrame2(&f)
				return b
			},
		},
		{
			name:    "v2_unchanged",
			path:    "/api/frame.bin?since=42&cols=800&waitms=0&v=2",
			wantLen: 216,
			wantSHA: "31cba302287cf137484b7388ed46e2f284c73ce33682858cf0feb685d63a0e99",
			wantBytes: func(sc *benchScope) []byte {
				var f wire.Frame
				sc.frames.FrameV2(webserver.FrameQueryV2{FrameQuery: webserver.FrameQuery{Since: 42, Cols: 800}}, &f)
				b, _ := wire.EncodeFrame2(&f)
				return b
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc := newBenchScope(256, tc.precision)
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
			want := tc.wantBytes(sc)
			if !bytes.Equal(got, want) {
				t.Fatalf("route vs encoder mismatch: len %d vs %d", len(got), len(want))
			}
		})
	}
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
// slow and fast writers across v1/v2/raw shapes under -race to verify buffer
// pool ownership safety.
// TRLC-LINKS: REQ-DSO-163
func TestFrameRouteConcurrentSlowReaders(t *testing.T) {
	sc := newBenchScope(2048, false)
	h := webserver.New(sc).Handler()
	wantV1 := wire.EncodeBinFrame(sc.frames.reply)
	wantRaw := wire.EncodeRawFrame(sc.frames.raw)
	var f wire.Frame
	sc.frames.FrameV2(webserver.FrameQueryV2{FrameQuery: webserver.FrameQuery{Cols: 800, Full: true}}, &f)
	wantV2, err := wire.EncodeFrame2(&f)
	if err != nil {
		t.Fatal(err)
	}

	paths := []struct {
		url  string
		want []byte
	}{
		{"/api/frame.bin?since=0&cols=800&full=1", wantV1},
		{"/api/frame.bin?since=0&cols=800&full=1&v=2", wantV2},
		{"/api/frame.bin?raw=1&since=0", wantRaw},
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
	sc := newBenchScope(2048, false)
	srv := httptest.NewServer(webserver.New(sc).Handler())
	defer srv.Close()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/api/frame.bin?since=0&cols=800&full=1&v=2", http.NoBody)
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
	var f wire.Frame
	sc.frames.FrameV2(webserver.FrameQueryV2{FrameQuery: webserver.FrameQuery{Cols: 800, Full: true}}, &f)
	want, _ := wire.EncodeFrame2(&f)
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
func BenchmarkFrameRouteV1Native(b *testing.B) {
	sc := newBenchScope(2048, false)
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
func BenchmarkFrameRouteV1Raw(b *testing.B) {
	sc := newBenchScope(20480, false)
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
func BenchmarkFrameRouteV2Codes(b *testing.B) {
	sc := newBenchScope(20480, false)
	h := webserver.New(sc).Handler()
	req := httptest.NewRequestWithContext(b.Context(), http.MethodGet, "/api/frame.bin?since=0&cols=800&full=1&waitms=0&v=2&epoch=0&view=0.1,0.9,800", nil)
	w := &discardWriter{h: make(http.Header, 8)}
	b.ReportAllocs()
	for b.Loop() {
		w.reset()
		h.ServeHTTP(w, req)
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkFrameRouteV2Precision(b *testing.B) {
	sc := newBenchScope(20480, true)
	h := webserver.New(sc).Handler()
	req := httptest.NewRequestWithContext(b.Context(), http.MethodGet, "/api/frame.bin?since=0&cols=800&full=1&waitms=0&v=2&epoch=0", nil)
	w := &discardWriter{h: make(http.Header, 8)}
	b.ReportAllocs()
	for b.Loop() {
		w.reset()
		h.ServeHTTP(w, req)
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkFrameRouteV2Unchanged(b *testing.B) {
	sc := newBenchScope(2048, false)
	h := webserver.New(sc).Handler()
	req := httptest.NewRequestWithContext(b.Context(), http.MethodGet, "/api/frame.bin?since=42&cols=800&full=1&waitms=0&v=2&epoch=0", nil)
	w := &discardWriter{h: make(http.Header, 8)}
	b.ReportAllocs()
	for b.Loop() {
		w.reset()
		h.ServeHTTP(w, req)
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkFrameRouteFakeV1(b *testing.B) {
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
func BenchmarkFrameRouteWideV2(b *testing.B) {
	h := webserver.New(webtest.NewWide()).Handler()
	req := httptest.NewRequestWithContext(b.Context(), http.MethodGet, "/api/frame.bin?since=0&cols=800&full=1&waitms=0&v=2", nil)
	w := &discardWriter{h: make(http.Header, 8)}
	b.ReportAllocs()
	for b.Loop() {
		w.reset()
		h.ServeHTTP(w, req)
	}
}
