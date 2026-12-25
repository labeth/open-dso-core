// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEWEB

package scopeweb_test

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/scopeweb"
	"github.com/labeth/open-dso-core/webserver"
	"github.com/labeth/open-dso-core/webserver/wire"
)

// heldFrame is oneFrame with the fan-out's Hold; out counts the holds.
type heldFrame struct {
	oneFrame
	out *int
}

func (h heldFrame) Hold(want func(*sample.Frame) bool) (*sample.Frame, func()) {
	if !want(h.f) {
		return nil, nil
	}
	*h.out++
	return h.f, func() { *h.out-- }
}

func (h heldFrame) HoldNext(want func(*sample.Frame) bool, _ time.Duration) (*sample.Frame, func()) {
	return h.Hold(want)
}

// longScope is a scope that shows f, its records lent or copied.
func longScope(t *testing.T, f *sample.Frame, cpl [2]int, out *int) http.Handler {
	t.Helper()
	st := instrument.State{TimeDivS: 1e-6, DelayS: 1e-6}
	for range 2 {
		st.Channels = append(st.Channels, hal.Channel{On: true, VoltsDiv: 1, Probe: 1, Impedance: 1e6})
	}
	var src scopeweb.FrameSource = oneFrame{f}
	if out != nil {
		src = heldFrame{oneFrame{f}, out}
	}
	sc := scopeweb.New(scopeweb.Config{Board: halfake.New(halfake.Config{}), Instrument: instrument.New(st, nil), Frames: src, Scales: pinScales{cpl: cpl}})
	return webserver.New(sc).Handler()
}

// split is a frame reply's header and its payload.
func split(t *testing.T, b []byte) (h wire.FrameHeader, payload []byte) {
	t.Helper()
	if len(b) < 8 {
		t.Fatalf("a reply of %d bytes", len(b))
	}
	n := int(binary.LittleEndian.Uint32(b[4:]))
	if err := json.Unmarshal(b[8:8+n], &h); err != nil {
		t.Fatal(err)
	}
	return h, b[(8+n+7)&^7:]
}

// agree says that two measurements agree to a hundredth of a code.
func agree(a, b *measure.Result) bool {
	if a == nil || b == nil {
		return a == b
	}
	for _, v := range [][2]float64{{a.Vpp, b.Vpp}, {a.Vmax, b.Vmax}, {a.Vmin, b.Vmin}, {a.Vmean, b.Vmean}, {a.Vrms, b.Vrms}, {a.Freq * 1e-9, b.Freq * 1e-9}} {
		if math.Abs(v[0]-v[1]) > 2e-4 {
			return false
		}
	}
	return a.HasTiming == b.HasTiming
}

// A long record sent from where it lies has the bytes of a copied one, under
// every coupling, of codes and of precision words, for the page's poll and
// the raw feed; and it is given back.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164
func TestALentRecordHasTheCopiedOnesBytes(t *testing.T) {
	const n = 1<<16 + 1003 // not a whole number of pieces
	for _, words := range []string{"precision", "codes"} {
		edit := func(*sample.Frame) {}
		if words == "precision" {
			edit = nil
		}
		f := pinFrame(n, edit)
		for _, cpl := range [][2]int{{0, 0}, {1, 0}, {2, 1}} {
			for _, q := range []string{"full=1&cols=2048", "raw=1"} {
				t.Run(fmt.Sprintf("%s/%v/%s", words, cpl, q), func(t *testing.T) {
					out := 0
					var got [2][]byte
					for i, o := range []*int{nil, &out} {
						rec := httptest.NewRecorder()
						longScope(t, f, cpl, o).ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/frame.bin?"+q, nil))
						got[i] = rec.Body.Bytes()
						if o != nil && rec.Header().Get("Content-Length") != strconv.Itoa(len(got[i])) {
							t.Errorf("Content-Length %s of %d bytes", rec.Header().Get("Content-Length"), len(got[i]))
						}
					}
					ch, cp := split(t, got[0])
					lh, lp := split(t, got[1])
					if !bytes.Equal(cp, lp) {
						t.Errorf("the payloads differ (%d and %d bytes)", len(cp), len(lp))
					}
					for i := range ch.Traces {
						if !agree(ch.Traces[i].Meas, lh.Traces[i].Meas) {
							t.Errorf("channel %d measures %+v, copied %+v", i+1, lh.Traces[i].Meas, ch.Traces[i].Meas)
						}
						ch.Traces[i].Meas, lh.Traces[i].Meas = nil, nil
					}
					if a, b := fmt.Sprintf("%+v", ch), fmt.Sprintf("%+v", lh); a != b {
						t.Errorf("header %s\ncopied %s", b, a)
					}
					if out != 0 {
						t.Errorf("%d records are still held", out)
					}
				})
			}
		}
	}
}

// stalled is a page that takes the reply's start and then nothing more until
// it is let go.
type stalled struct {
	*httptest.ResponseRecorder
	began chan struct{}
	goOn  chan struct{}
	once  bool
}

func (s *stalled) Write(b []byte) (int, error) {
	if !s.once {
		s.once = true
		close(s.began)
		<-s.goOn
	}
	return s.ResponseRecorder.Write(b)
}

// While one page takes a long record, another is told of no news: two
// records are never kept for pages at once. The memory page counts it.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-161
func TestOneLongRecordIsSentAtATime(t *testing.T) {
	out := 0
	h := longScope(t, pinFrame(1<<17, nil), [2]int{}, &out)
	slow := &stalled{httptest.NewRecorder(), make(chan struct{}), make(chan struct{}), false}
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ServeHTTP(slow, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/frame.bin?full=1", nil))
	}()
	<-slow.began
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/frame.bin?full=1&since=7", nil))
	if hd, p := split(t, rec.Body.Bytes()); !hd.Unchanged || hd.Seq != 7 || len(p) != 0 {
		t.Errorf("the second page got %+v and %d bytes", hd, len(p))
	}
	close(slow.goOn)
	<-done
	if out != 0 {
		t.Errorf("%d records are still held", out)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/debug/memory", nil))
	var m struct {
		Heap     float64 `json:"heap_in_use"`
		Sys      float64 `json:"sys"`
		NextGC   float64 `json:"next_gc"`
		Requests int     `json:"frame_requests"`
		Served   int     `json:"long_served"`
		Refused  int     `json:"long_refused"`
	}
	b, _ := io.ReadAll(rec.Body)
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("%s: %v", b, err)
	}
	if m.Heap <= 0 || m.Sys <= 0 || m.NextGC <= 0 || m.Requests != 0 || m.Served != 1 || m.Refused != 1 {
		t.Errorf("memory %s", b)
	}
}

// arriving is a scope whose newest frame becomes next while a request waits
// for the acquisition to be over (Quiet): a Single's long record.
type arriving struct {
	oneFrame
	next *sample.Frame
	held int
}

func (a *arriving) QuietRLock()   { a.f = a.next }
func (a *arriving) QuietRUnlock() {}

func (a *arriving) WithFrame(fn func(*sample.Frame)) { a.oneFrame.WithFrame(fn) }

func (a *arriving) Hold(want func(*sample.Frame) bool) (*sample.Frame, func()) {
	if !want(a.f) {
		return nil, nil
	}
	a.held++
	return a.f, func() {}
}

func (a *arriving) HoldNext(want func(*sample.Frame) bool, _ time.Duration) (*sample.Frame, func()) {
	return a.Hold(want)
}

// A long record that comes while a request waits to be answered is lent as
// well, in the same reply: it was copied whole, as the wait for a Single's
// record always ends so.
// TRLC-LINKS: REQ-DSO-163
func TestALongRecordThatArrivesDuringTheWaitIsLent(t *testing.T) {
	const n = 1 << 17
	st := instrument.State{TimeDivS: 1e-6, DelayS: 1e-6}
	for range 2 {
		st.Channels = append(st.Channels, hal.Channel{On: true, VoltsDiv: 1, Probe: 1, Impedance: 1e6})
	}
	short, whole := pinFrame(2048, nil), pinFrame(n, nil)
	whole.Seq = short.Seq + 1
	src := &arriving{oneFrame: oneFrame{short}, next: whole}
	h := webserver.New(scopeweb.New(scopeweb.Config{Board: halfake.New(halfake.Config{}), Instrument: instrument.New(st, nil), Frames: src, Scales: pinScales{}, Quiet: src})).Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, fmt.Sprintf("/api/frame.bin?full=1&since=%d", short.Seq), nil))
	hd, p := split(t, rec.Body.Bytes())
	if hd.Unchanged || hd.Seq != whole.Seq || len(p) < 2*2*n {
		t.Errorf("frame %d, unchanged %v, %d bytes", hd.Seq, hd.Unchanged, len(p))
	}
	if src.held != 1 {
		t.Errorf("the record was lent %d times: it was copied", src.held)
	}
}

// cut is a page whose connection ends after the reply's first piece.
type cut struct {
	*httptest.ResponseRecorder
	left int
}

func (c *cut) Write(b []byte) (int, error) {
	if c.left--; c.left < 0 {
		return 0, io.ErrClosedPipe
	}
	return c.ResponseRecorder.Write(b)
}

// A long record cut short is given back, and the page that asks again for
// what follows the frame it holds gets it whole.
// TRLC-LINKS: REQ-DSO-163
func TestALongRecordCutShortIsSentAgain(t *testing.T) {
	out := 0
	h := longScope(t, pinFrame(1<<17, nil), [2]int{}, &out)
	ask := func(w http.ResponseWriter) {
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/frame.bin?full=1", nil))
	}
	ask(&cut{httptest.NewRecorder(), 2})
	if out != 0 {
		t.Fatalf("%d records are still held", out)
	}
	rec := httptest.NewRecorder()
	ask(rec)
	if hd, _ := split(t, rec.Body.Bytes()); hd.Unchanged || rec.Header().Get("Content-Length") != strconv.Itoa(rec.Body.Len()) {
		t.Errorf("unchanged %v, %d of %s bytes", hd.Unchanged, rec.Body.Len(), rec.Header().Get("Content-Length"))
	}
}
