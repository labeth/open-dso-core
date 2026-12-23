// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEWEB

package scopeweb_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/scopeweb"
	"github.com/labeth/open-dso-core/webserver"
)

// oneFrame is a fan-out that holds one frame.
type oneFrame struct{ f *sample.Frame }

func (o oneFrame) WithFrame(fn func(*sample.Frame))          { fn(o.f) }
func (o oneFrame) WaitNext(uint64, time.Duration) (_ uint64) { return o.f.Seq }

// pinScales are a scope's own scales with software couplings and inversion.
type pinScales struct {
	cpl [2]int
	inv [2]bool
}

func (pinScales) Scales() (off, vpc [2]float64) {
	return [2]float64{0.1, -0.25}, [2]float64{0.04, 0.02}
}
func (s pinScales) Coupling(ch int) int           { return s.cpl[ch] }
func (pinScales) Probe(int) float64               { return 1 }
func (s pinScales) Inverted() [2]bool             { return s.inv }
func (pinScales) Position() (float64, bool, bool) { return 0.3, false, false }

// pinFrame is a two-channel 8-bit frame of n samples: a square on C1, a sine
// on C2, off the record's middle.
func pinFrame(n int, edit func(*sample.Frame)) *sample.Frame {
	f := &sample.Frame{
		Content: sample.RawFullRate, Flags: sample.Ordered, SampleS: 2e-9, CaptureS: 2e-9, AcqDecim: 1, Depth: n,
		WinPoints: n / 2, TriggerAt: float64(n)*0.4 + 0.37, TrigKind: sample.HardwareNode, TrigNode: "edge", Seq: 42,
		Status:    sample.Status{Triggered: true, Coherent: true},
		Snapshot:  sample.Settings{TdivS: 1e-6, DisplayedS: 1e-6},
		Cond:      sample.Conditioning{Filter: "fir<20M>", Guard: 4, BandwidthHz: 2e7, PassbandHz: 1.8e7, NoiseGain: 0.5},
		SourcePtp: 120,
	}
	for ch := range 2 {
		c, q := make([]uint8, n), make([]uint16, n)
		for i := range n {
			v := 90 + 60*float64((i/97)&1)
			if ch == 1 {
				v = 140 + 70*math.Sin(float64(i)/53)
			}
			q[i] = uint16(v * 256)
			c[i] = uint8(v)
		}
		f.Traces = append(f.Traces, sample.Trace{
			Ch: ch, Format: sample.CodeFormat{Bits: 8, Storage: sample.U8, Max: 255, Mid: 128}, Codes8: c, Valid: n,
			Scale: sample.Scale{Zero: 128, PerCode: 0.04}, CodesPerDiv: 25,
		})
		if edit == nil {
			f.Traces[ch].Precision, f.Traces[ch].PrecisionFrac = q, 8
		}
	}
	if edit != nil {
		edit(f)
	}
	return f
}

// pinCase is one request of one frame and the digest of its reply.
type pinCase struct {
	name, query string
	f           *sample.Frame
	scales      scopeweb.Scales
	sha         string // of the reply as the scope served it before its storage was reused
}

func pinCases() []pinCase {
	deep := func(*sample.Frame) {}
	native := func(f *sample.Frame) { f.Flags |= sample.Interp; f.Depth = 0 }
	envelope := func(f *sample.Frame) {
		f.Flags |= sample.Envelope
		f.Content = sample.PeakPairs
		for ch := range f.Traces {
			t := &f.Traces[ch]
			t.Min8, t.Max8 = t.Codes8[:700], t.Codes8[300:1000]
		}
	}
	peaks := func(f *sample.Frame) { // a live envelope with the page's zoom, partly held
		f.Content, f.CaptureS = sample.PeakPairs, 1e-9
		f.Match = &sample.Match{EndS: 3.5e-6}
		held := make([]bool, f.Len())
		for i := range 50 {
			held[10+i], held[200+2*i] = true, true
		}
		for ch := range f.Traces {
			f.Traces[ch].Held = held
		}
		f.Details = []sample.Detail{{Role: sample.RoleView(int(engine.ViewWeb)), From: 100, To: 900, Frame: pinFrame(640, deep)}}
	}
	ac, gnd := pinScales{cpl: [2]int{1, 0}}, pinScales{cpl: [2]int{2, 1}, inv: [2]bool{true, true}}
	return []pinCase{
		{"native", "since=1&full=1", pinFrame(4000, native), pinScales{}, "793da2d9d11983d8"},
		{"native ac", "since=1&full=1", pinFrame(4000, native), ac, "0a88c05ed70395fd"},
		{"native, the frames' scales", "since=1&full=1", pinFrame(3000, native), nil, "175a30604ee72f2e"},
		{"short, not full", "since=1", pinFrame(300, deep), pinScales{}, "8624b965d417ad3a"},
		{"deep", "since=1&full=1", pinFrame(20480, deep), pinScales{}, "5c7ae03da1dc00a4"},
		{"deep gnd ac inverted", "since=1&full=1", pinFrame(6144, deep), gnd, "77a17ae25f7de3aa"},
		{"precision", "since=1&full=1", pinFrame(20480, nil), pinScales{}, "53ded95c43db3066"},
		{"precision ac", "since=1&full=1", pinFrame(6144, nil), ac, "68d6c4559576f27f"},
		{"precision gnd ac inverted", "since=1&full=1", pinFrame(6144, nil), gnd, "dfe00591edd5713a"},
		{"envelope", "since=1&full=1", pinFrame(2048, envelope), pinScales{}, "bba9c1d5fea48172"},
		{"peaks, held, zoomed", "since=1&full=1", pinFrame(2048, peaks), ac, "e3bacf20ad533254"},
		{"raw", "since=1&raw=1", pinFrame(6144, deep), pinScales{}, "06fd2961eba3197d"},
		{"raw precision", "since=1&raw=1", pinFrame(6144, nil), nil, "2a0a8f9b85890ad3"},
		{"raw envelope", "since=1&raw=1", pinFrame(2048, envelope), pinScales{}, "d5541ca63f56539c"},
		{"empty", "since=1&full=1", pinFrame(0, deep), pinScales{}, "1a2d08084225da6c"},
		{"raw empty", "since=1&raw=1", pinFrame(0, deep), pinScales{}, "66c4d175eb48aa60"},
		{"unchanged", "since=42&full=1", pinFrame(64, deep), pinScales{}, "b6fd4b98fdfcd5dd"},
		{"raw unchanged", "since=42&raw=1", pinFrame(64, deep), pinScales{}, "0d0f0a538ac52591"},
	}
}

// server is the case's scope over its one frame.
func (c pinCase) server(tb testing.TB) http.Handler {
	tb.Helper()
	b := halfake.New(halfake.Config{})
	st := instrument.State{TimeDivS: 1e-6, DelayS: 1e-6}
	for range 2 {
		st.Channels = append(st.Channels, hal.Channel{On: true, VoltsDiv: 1, Probe: 1, Impedance: 1e6})
	}
	st.Channels[1].Invert = true
	return webserver.New(scopeweb.New(scopeweb.Config{Board: b, Instrument: instrument.New(st, nil), Frames: oneFrame{c.f}, Scales: c.scales})).Handler()
}

// get is the reply's body.
func (c pinCase) get(tb testing.TB, h http.Handler, v string) []byte {
	tb.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(tb.Context(), http.MethodGet, "/api/frame.bin?cols=2048&"+c.query+v, nil))
	if rec.Code != http.StatusOK {
		tb.Fatalf("%s: %d", c.name, rec.Code)
	}
	return rec.Body.Bytes()
}

// The reply bytes of a two-channel scope, in both frame wires, are those it
// served before the frame path reused its storage; whatever frame that
// storage held last, and with requests for other frames under way. (Pinned
// anew since for the widths of a period's own cycles, four cases, and
// for the limits of an edge too few samples lie on, seven: nothing else in
// them moved.)
// TRLC-LINKS: REQ-DSO-163
func TestFrameBytesPinned(t *testing.T) {
	cases := pinCases()
	var wg sync.WaitGroup
	for w := range 4 {
		wg.Go(func() {
			for i := range 3 * len(cases) {
				c := cases[(i*(2*w+1)+w)%len(cases)]
				h := c.server(t)
				v1, v2 := c.get(t, h, ""), c.get(t, h, "&v=2")
				sum := sha256.Sum256(append(bytes.Clone(v1), v2...))
				if got := hex.EncodeToString(sum[:8]); got != c.sha {
					t.Errorf("%q: sha %q, want %q (v1 %d bytes, v2 %d bytes)", c.name, got, c.sha, len(v1), len(v2))
				}
			}
		})
	}
	wg.Wait()
}

// discard is a response writer that keeps nothing.
type discard struct{ h http.Header }

func (d discard) Header() http.Header         { return d.h }
func (d discard) Write(p []byte) (int, error) { return len(p), nil }
func (d discard) WriteHeader(int)             {}

// A frame request allocates only the server's few header values, whatever the
// frame: nothing of a frame's size.
// TRLC-LINKS: REQ-DSO-163
func TestFrameRouteAllocs(t *testing.T) {
	if raceBuild {
		t.Skip("the race detector drops pooled storage at random")
	}
	for _, c := range pinCases() {
		for _, v := range []string{"", "&v=2"} {
			h := c.server(t)
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/frame.bin?cols=2048&"+c.query+v, nil)
			w := discard{http.Header{}}
			if n := testing.AllocsPerRun(50, func() { clear(w.h); h.ServeHTTP(w, req) }); n > 5 {
				t.Errorf("%s%s: %v allocations a request", c.name, v, n)
			}
		}
	}
}

// BenchmarkFrameRoute is one frame request of a two-channel scope, from the
// fan-out's frame to the write.
// TRLC-LINKS: REQ-DSO-163
func BenchmarkFrameRoute(b *testing.B) {
	for _, c := range pinCases() {
		for _, v := range []string{"", "&v=2"} {
			b.Run(c.name+v, func(b *testing.B) {
				h := c.server(b)
				req := httptest.NewRequestWithContext(b.Context(), http.MethodGet, "/api/frame.bin?cols=2048&"+c.query+v, nil)
				w := discard{http.Header{}}
				h.ServeHTTP(w, req)
				b.ReportAllocs()
				for b.Loop() {
					clear(w.h)
					h.ServeHTTP(w, req)
				}
			})
		}
	}
}
