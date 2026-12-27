package session

import (
	"context"
	"encoding/binary"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/webserver/wire"
)

// A damaged capture or session is refused, whatever it says; it neither ends the
// program nor fills its memory.
// TRLC-LINKS: REQ-DSO-295
func TestDamagedFilesAreRefused(t *testing.T) {
	for _, ch := range []int{-1, 1 << 30} {
		var f wire.Frame
		f.FromRecord(wire.FrameReply{Seq: 1, SampleS: 1e-9, Cols: 4}, [2][]uint8{{1, 2, 3, 4}, {1, 2, 3, 4}}, [2][]uint16{})
		b, err := wire.EncodeFrame(&f)
		if err != nil {
			t.Fatal(err)
		}
		n := binary.LittleEndian.Uint32(b[4:8])
		head := string(b[8 : 8+n])
		bad := strings.Replace(head, `"ch":1`, `"ch":`+strconv.Itoa(ch), 1)
		if bad == head {
			t.Fatalf("no channel in %s", head)
		}
		out := binary.LittleEndian.AppendUint32([]byte(string(b[:4])), uint32(len(bad)))
		out = append(append(out, bad...), b[8+n:]...)
		if _, err := frameOfWire(out); err == nil {
			t.Errorf("a trace of channel %d is read", ch)
		}
	}
	huge := append([]byte(string(wire.FrameMagic2[:])), 0xff, 0xff, 0xff, 0xff, '{', '}')
	if _, ok := headOf(huge); ok {
		t.Error("a header longer than its frame is read")
	}
	if _, err := Parse([]byte(`{"name":"x","relays":false,"steps":[null]}`)); err == nil || !strings.Contains(err.Error(), "step 1") {
		t.Errorf("a step of null: %v", err)
	}
	if r := (&Run{Sessions: []*Played{nil, {}}}).WithTolerances([]*Session{nil, {Name: "x"}}); len(r.Sessions) != 2 {
		t.Errorf("%d sessions", len(r.Sessions))
	}
	for _, tol := range []string{"abs:NaN", "rel:Inf", "ratio:NaN", "abs:-1"} {
		if _, err := ParseTolerance(tol); err == nil {
			t.Errorf("a tolerance of %s is taken", tol)
		}
	}
}

// A replay that is cancelled ends at once and says so.
// TRLC-LINKS: REQ-DSO-295
func TestACancelledReplayEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/frame.bin" {
			cancel()
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	var f wire.Frame
	f.FromRecord(wire.FrameReply{Seq: 1, SampleS: 1e-9, Cols: 4}, [2][]uint8{{1, 2, 3, 4}, {1, 2, 3, 4}}, [2][]uint16{})
	b, err := wire.EncodeFrame(&f)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, _, err = (&CaptureFile{Frame: b}).Replay(ctx, &Client{Base: srv.URL, HTTP: srv.Client()})
	if !errors.Is(err, context.Canceled) || time.Since(start) > replayWait/2 {
		t.Errorf("cancelled: %v after %v", err, time.Since(start))
	}
}
