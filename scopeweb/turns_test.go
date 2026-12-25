// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEWEB

package scopeweb_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/engine/fanout"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/simboard"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/scopeweb"
	"github.com/labeth/open-dso-core/webserver"
)

// toolLease gives a page's lease as records in turns.
type toolLease struct{ m *instrument.Model }

// TRLC-LINKS: REQ-DSO-163
func (l toolLease) Lease(n webserver.Need) bool {
	l.m.Lease("raw web", instrument.RecordNeed{FullRate: true, Turns: true}, n.Hold)
	return true
}

// The page's eye on a scope whose long records are dear to read: each of its
// requests is answered with a full-rate record, never a picture between, and
// the pictures between are most of what the scope publishes.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-010
func TestAToolsRequestsGetRecordsBetweenPictures(t *testing.T) {
	synctest.Test(t, toolsRequests)
}

// slowSamples is a simulated board whose read of a record's samples takes 95 ms,
// and of its envelope 50.
type slowSamples struct{ *simboard.Board }

// TRLC-LINKS: REQ-DSO-163
func (b slowSamples) Readout() hal.Readout {
	r := b.Board.Readout()
	sr, ok := r.(hal.ScreenReader)
	if !ok {
		return r
	}
	return slowSamplesReadout{r, sr}
}

type slowSamplesReadout struct {
	hal.Readout
	hal.ScreenReader
}

// TRLC-LINKS: REQ-DSO-163
func (r slowSamplesReadout) Read(ctx context.Context, q hal.ReadRequest, dst []*sample.Frame, yield func()) error {
	if w := q.Windows[0]; w.Role != hal.Main || w.Want == sample.PeakPairs {
		time.Sleep(50 * time.Millisecond)
	} else {
		time.Sleep(95 * time.Millisecond)
	}
	return r.Readout.Read(ctx, q, dst, yield)
}

// TRLC-LINKS: REQ-DSO-163, REQ-DSO-010
func toolsRequests(t *testing.T) {
	t.Helper()
	const screen = 100_000
	sim, err := simboard.New(simboard.Config{Depth: screen, CodesPerDiv: 7680, FrameInterval: time.Millisecond, Profile: hal.Profile{
		Channels: 2, Format: sample.CodeFormat{Bits: 12, Storage: sample.U16, Shift: 4, Min: 0x0800, Max: 0xF7F0, Mid: 0x8000},
		Rates: []hal.Rate{{SamplesPerS: 1e9, MaxChannels: 2}}, MaxDepth: screen,
		RawAccess: hal.RawAccess{WholeMost: 20_000},
		Display:   hal.DisplaySpec{W: 1024, H: 600, Format: hal.ARGB8888, DivsH: 10, DivsV: 8},
	}})
	if err != nil {
		t.Fatal(err)
	}
	b := slowSamples{sim}
	if _, err := b.Platform().BringUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	st := instrument.State{TimeDivS: screen * 1e-9 / 10, Running: true}
	for range 2 {
		st.Channels = append(st.Channels, hal.Channel{On: true, VoltsDiv: 1, Probe: 1, Impedance: 1e6})
	}
	inst := instrument.New(st, nil)
	loop, cyc := engine.NewHALLoop(engine.HALConfig{Board: b, Instrument: inst, IdleWait: time.Millisecond, WaitSlice: time.Millisecond})
	fo := fanout.NewFrames()
	ctx, cancel := context.WithCancel(t.Context())
	stop, done := make(chan struct{}), make(chan struct{})
	go func() { defer close(done); loop.Run(ctx) }()
	go fo.Run(cyc, stop)
	defer func() { cancel(); <-done; close(stop) }() // the bubble's goroutines end

	sc := scopeweb.New(scopeweb.Config{Board: b, Instrument: inst, Frames: fo, Parts: scopeweb.Parts{Leases: toolLease{inst}}})
	h := webserver.New(sc).Handler()
	since, records := "0", 0
	var first, last uint64
	for deadline := time.Now().Add(60 * time.Second); records < 3 && time.Now().Before(deadline); {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/frame.bin?waitms=2000&raw=1&lease=raw&since="+since, nil))
		hd, payload := split(t, rec.Body.Bytes())
		if hd.Unchanged {
			continue
		}
		since = strconv.FormatUint(hd.Seq, 10)
		if len(payload) < 2*screen { // no samples: pairs of a column each
			if records > 0 {
				t.Errorf("frame %d is no record", hd.Seq)
			}
			continue // the picture before the tool came
		}
		if records++; records == 1 {
			first = hd.Seq
		}
		last = hd.Seq
	}
	if records < 3 {
		t.Fatalf("%d records in a minute", records)
	}
	// 7 x 95 ms from a record to the next turn, a capture and its picture 150 ms
	if n := last - first; n < 5*2 {
		t.Errorf("%d pictures over 2 records: the scope's own did not go on between", n)
	}
}
