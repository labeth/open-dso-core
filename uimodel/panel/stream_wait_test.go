// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/decodedlines"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/streamview"
	"github.com/labeth/open-dso-core/streamwire"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// shortSource is a scope's decoded stream that is refused while the scope is
// short of memory. As on the scope, its begin and its end stop the captures.
type shortSource struct {
	eng    Engine
	short  atomic.Bool
	begun  atomic.Int64
	killed atomic.Pointer[error] // ends a stream that runs
}

// TRLC-LINKS: REQ-DSO-018
func (s *shortSource) StreamRoom() error {
	if s.short.Load() {
		return hal.RefuseNow("stream", "a stream needs 11 MB of memory, and the scope has 8 MB to spare")
	}
	return nil
}

// TRLC-LINKS: REQ-DSO-018
func (s *shortSource) BeginDecodedStream(context.Context, engine.SerialParams, engine.StreamTrigger, int) (streamview.ID, error) {
	if err := s.StreamRoom(); err != nil {
		return streamview.ID{}, err
	}
	s.eng.SetRunning(false)
	s.begun.Add(1)
	return streamview.ID{Epoch: 1, Record: 1}, nil
}

// TRLC-LINKS: REQ-DSO-018
func (s *shortSource) ReadDecodedBatchInto(context.Context, streamview.ID, []decodedlines.Event) (int, error) {
	return 0, nil
}

// TRLC-LINKS: REQ-DSO-018
func (s *shortSource) DecodedCaptureStatus(context.Context, streamview.ID) (streamview.Status, error) {
	return streamview.Status{}, nil
}

// TRLC-LINKS: REQ-DSO-018
func (s *shortSource) FreezeDecodedStream(context.Context, streamview.ID) (streamview.Status, bool, error) {
	return streamview.Status{}, false, nil
}

// TRLC-LINKS: REQ-DSO-018
func (s *shortSource) EndDecodedCapture(context.Context, streamview.ID) error {
	s.eng.SetRunning(false)
	return nil
}

// TRLC-LINKS: REQ-DSO-018
func (s *shortSource) ReadDecodedLines(context.Context, streamview.ID, int, bool) (decodedlines.Batch, bool, error) {
	if err := s.killed.Load(); err != nil {
		return decodedlines.Batch{}, true, *err
	}
	return decodedlines.Batch{}, true, nil
}

// waits checks that the stream is refused, says why, and waits.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func waits(t *testing.T, c *Controller, why string) {
	t.Helper()
	v, _ := c.StreamStatus()
	if v.State != streamwire.Failed || !v.Waits || !strings.Contains(v.Err, why) || !strings.HasSuffix(v.Err, streamWaits) {
		t.Fatalf("the stream is %+v, want refused with %q and waiting", v, why)
	}
}

// showStream puts BUS on its Stream view as a restored setup does.
// TRLC-LINKS: REQ-DSO-228
func showStream(c *Controller) {
	c.mu.Lock()
	c.ui.ws, c.ui.busStream = wsview.Bus, true
	c.mu.Unlock()
	c.syncStreamView()
}

// A decoded stream asked for while the scope is short of memory, from the
// Stream row, by a setup restored as the scope starts, or by the detection of a
// bus, is refused with the reason before anything is started, and starts by
// itself when the memory is back.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func TestAStreamShortOfMemoryWaitsForIt(t *testing.T) {
	const why = "a stream needs 11 MB of memory, and the scope has 8 MB to spare"
	for name, start := range map[string]func(*testing.T, *Controller){
		"the Stream row": func(t *testing.T, c *Controller) {
			t.Helper()
			set(t, c, "bus.stream", "On")
		},
		"a restored setup": func(_ *testing.T, c *Controller) {
			c.eng.SetRunning(false) // a scope that streamed comes back stopped
			showStream(c)
		},
	} {
		t.Run(name, func(t *testing.T) {
			c, _, _ := settleRig(t, 0)
			settledCodes(t, c)
			src := &shortSource{eng: c.eng}
			src.short.Store(true)
			s := streamview.New(src, t.Logf)
			t.Cleanup(s.Stop)
			c.SetDecodeStream(s)
			start(t, c)
			state := func(w streamwire.State) func() bool {
				return func() bool { c.checkStream(); return s.Snapshot().State == w }
			}
			if !waitFor(10*time.Second, state(streamwire.Failed)) {
				t.Fatalf("not refused: %+v", s.Snapshot())
			}
			waits(t, c, why)
			if !waitFor(5*time.Second, func() bool { return c.eng.Snapshot().Running }) {
				t.Error("the scope shows no captures while the stream waits")
			}
			for range 30 {
				time.Sleep(50 * time.Millisecond)
				c.checkStream()
			}
			waits(t, c, why)
			if n := src.begun.Load(); n != 0 {
				t.Fatalf("%d streams begun without the memory", n)
			}
			src.short.Store(false)
			if !waitFor(20*time.Second, state(streamwire.Streaming)) {
				t.Fatalf("the memory is back: %+v", s.Snapshot())
			}
			// short again while it runs, as the source says when it has to take
			// the memory anew
			src.short.Store(true)
			err := src.StreamRoom()
			src.killed.Store(&err)
			if !waitFor(10*time.Second, func() bool { c.checkStream(); return strings.HasSuffix(s.Snapshot().Err, streamWaits) }) {
				t.Fatalf("the stream that ran short does not wait: %+v, captures %v", s.Snapshot(), c.eng.Snapshot().Running)
			}
			waits(t, c, why)
			if !c.eng.Snapshot().Running {
				t.Error("the scope shows no captures while the stream that ran short waits")
			}
			src.killed.Store(nil)
			src.short.Store(false)
			if !waitFor(20*time.Second, state(streamwire.Streaming)) {
				t.Fatalf("after it ran short: %+v", s.Snapshot())
			}
		})
	}
	t.Run("a bus found", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := newViewRig(t)
			c, src := r.c, &shortSource{eng: r.c.eng}
			src.short.Store(true)
			s := streamview.New(src, t.Logf)
			c.SetDecodeStream(s)
			r.show(smallFrame())
			press(t, c, "f2", "adjustpush", "f2", "f2")
			r.show(uartFrame([]string{"Hi U\x55\xaa\r\n"}, 460800, 60e-6, 100e-9, 20000))
			press(t, c, "adjustpush")
			waits(t, c, why)
			src.short.Store(false)
			time.Sleep(2 * streamWaitEvery)
			c.checkStream()
			if v := s.Snapshot(); v.State != streamwire.Streaming {
				t.Errorf("the memory is back: %+v", v)
			}
			s.Stop()
		})
	})
}

// A stream that waits is given up by a stop, of the Run/Stop key, the panel's row, the
// page or SCPI: it starts no more by itself, and the captures stop. The key pressed
// again starts it.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-212
func TestAStopEndsTheWait(t *testing.T) {
	for name, stop := range map[string]func(*Controller){
		"the key":          func(c *Controller) { c.button(KeyRunStop); c.keyUp(KeyRunStop) },
		"the row":          func(c *Controller) { _ = c.setRun(1) }, // cannot fail
		"the page or SCPI": func(c *Controller) { c.eng.SetRunning(false) },
	} {
		t.Run(name, func(t *testing.T) {
			c, _, _ := settleRig(t, 0)
			settledCodes(t, c)
			src := &shortSource{eng: c.eng}
			src.short.Store(true)
			s := streamview.New(src, t.Logf)
			t.Cleanup(s.Stop)
			c.SetDecodeStream(s)
			showStream(c)
			if !waitFor(10*time.Second, func() bool { return s.Snapshot().Waits && c.eng.Snapshot().Running }) {
				t.Fatalf("not refused: %+v", s.Snapshot())
			}
			stop(c)
			if !waitFor(10*time.Second, func() bool { c.checkStream(); return !s.Snapshot().Waits }) {
				t.Fatal("it waits on")
			}
			src.short.Store(false)
			for range 30 {
				time.Sleep(50 * time.Millisecond)
				c.checkStream()
			}
			if v := s.Snapshot(); v.State != streamwire.Failed || v.Err == "" || src.begun.Load() != 0 || c.eng.Snapshot().Running {
				t.Errorf("after the stop: %+v, %d begun", v, src.begun.Load())
			}
		})
	}
}

// stoppedAtOnce is a stream whose scope is stopped the moment it says that it waits.
type stoppedAtOnce struct {
	*streamview.Controller
	stop func()
}

// Wait has the stream wait, and the scope stopped.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (s stoppedAtOnce) Wait(why string) { s.Controller.Wait(why); s.stop() }

// A stop the moment the stream says that it waits stands: the captures it starts for
// the wait are started before it.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func TestAStopAsTheWaitBegins(t *testing.T) {
	c, _, _ := settleRig(t, 0)
	c.eng.SetRunning(false) // as a stream leaves it
	src := &shortSource{eng: c.eng}
	src.short.Store(true)
	in := streamview.New(src, t.Logf)
	t.Cleanup(in.Stop)
	s := stoppedAtOnce{in, func() { c.button(KeyRunStop); c.keyUp(KeyRunStop) }}
	c.mu.Lock()
	c.stream, c.decProto, c.decMode = s, framecalc.ProtoUART, decModeStream
	c.mu.Unlock()
	c.awaitStream(s, src.StreamRoom().Error(), false)
	if v := s.Snapshot(); v.Waits || c.eng.Snapshot().Running {
		t.Errorf("stopped: running %v, %+v", c.eng.Snapshot().Running, v)
	}
}

// The touch scope's Run/Stop ends the wait too, and starts the stream when pressed
// again.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-401
func TestTheTouchScopesStopEndsTheWait(t *testing.T) {
	r := newHDHand(t)
	c, src := r.c, &shortSource{eng: r.c.eng}
	src.short.Store(true)
	s := streamview.New(src, t.Logf)
	t.Cleanup(s.Stop)
	c.SetDecodeStream(s)
	c.mu.Lock()
	c.decProto, c.decMode = framecalc.ProtoUART, decModeStream
	c.mu.Unlock()
	c.awaitStream(s, src.StreamRoom().Error(), false)
	r.key(KeyRunStop)
	if v := s.Snapshot(); v.Waits || c.eng.Snapshot().Running || src.begun.Load() != 0 {
		t.Fatalf("Run/Stop: %+v, running %v", v, c.eng.Snapshot().Running)
	}
	r.key(KeyRunStop)
	if !waitFor(10*time.Second, func() bool { return s.Snapshot().Waits && c.eng.Snapshot().Running }) {
		t.Errorf("Run/Stop again: %+v", s.Snapshot())
	}
}

// The stream of a setup is not started by itself where the scope came back
// stopped because its captures failed twice: it says so, and Run starts it.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-295
func TestAStreamRefusedAtTheStart(t *testing.T) {
	c, _, _ := settleRig(t, 0)
	settledCodes(t, c)
	src := &shortSource{eng: c.eng}
	s := streamview.New(src, t.Logf)
	t.Cleanup(s.Stop)
	c.SetDecodeStream(s)
	c.RefuseStream("captures failed")
	showStream(c)
	c.RefuseStream("")
	if v := s.Snapshot(); v.State != streamwire.Failed || v.Err != "captures failed" || v.Waits {
		t.Fatalf("%+v", v)
	}
	if err := c.setRun(0); err != nil {
		t.Fatal(err)
	}
	if !waitFor(20*time.Second, func() bool { return s.Snapshot().State == streamwire.Streaming }) {
		t.Errorf("Run: %+v", s.Snapshot())
	}
}

// A scope that comes back after its worker was lost brings no captures for
// some seconds: the stream of its setup is not given up as a bus that is not
// there, but starts when captures come. (On the scope it stood at FAIL, "no
// Manch decoded on screen".)
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-136, REQ-DSO-228
func TestARestoredStreamWaitsForCaptures(t *testing.T) {
	c, _, _ := settleRig(t, 0)
	settledCodes(t, c)
	live := c.frameFn
	var come atomic.Bool
	c.SetFrameSource(func(fn func(*sample.Frame)) {
		if come.Load() {
			live(fn)
			return
		}
		fn(nil)
	})
	src := &shortSource{eng: c.eng}
	s := streamview.New(src, t.Logf)
	t.Cleanup(s.Stop)
	c.SetDecodeStream(s)
	showStream(c)
	if !waitFor(30*time.Second, func() bool { c.checkStream(); return s.Snapshot().State == streamwire.Failed }) {
		t.Fatalf("not refused: %+v", s.Snapshot())
	}
	waits(t, c, "Waiting for a capture")
	come.Store(true)
	if !waitFor(30*time.Second, func() bool { c.checkStream(); return s.Snapshot().State == streamwire.Streaming }) {
		t.Fatalf("captures come: %+v", s.Snapshot())
	}
}

// tapSource is a decoded stream whose events the test hands out.
type tapSource struct {
	shortSource
	mu     sync.Mutex
	events []decodedlines.Event
}

// TRLC-LINKS: REQ-DSO-018
func (s *tapSource) ReadDecodedLines(context.Context, streamview.ID, int, bool) (decodedlines.Batch, bool, error) {
	return decodedlines.Batch{}, false, nil // events, no lines
}

// TRLC-LINKS: REQ-DSO-018
func (s *tapSource) ReadDecodedBatchInto(_ context.Context, _ streamview.ID, dst []decodedlines.Event) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := copy(dst, s.events)
	s.events = s.events[n:]
	return n, nil
}

// A list scrolled back to stands still while the stream goes on, also once the
// transcript is full and drops its oldest lines for the new ones; when the line
// it stood on is gone it shows the oldest held, and the page says how many
// older ones are gone.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func TestScrolledStreamStandsStill(t *testing.T) {
	const held = 16384 // the transcript's history
	c, _, _ := settleRig(t, 0)
	src := &tapSource{shortSource: shortSource{eng: c.eng}}
	s := streamview.New(src, t.Logf)
	t.Cleanup(s.Stop)
	c.SetDecodeStream(s)
	c.mu.Lock()
	c.decProto, c.decMode, c.streamTop = framecalc.ProtoUART, decModeStream, -1
	c.mu.Unlock()
	if err := s.Start(engine.SerialParams{Proto: engine.SerUART}, engine.StreamManual, 0, "UART"); err != nil {
		t.Fatal(err)
	}
	sent := 0
	feed := func(lines int) {
		t.Helper()
		ev := make([]decodedlines.Event, 0, 16*lines)
		for range 16 * lines {
			ev = append(ev, decodedlines.Event{Kind: decodedlines.EventData, Value: uint32(sent & 0xff), Sample: uint64(sent) * 4340, Protocol: 1})
			sent++
		}
		src.mu.Lock()
		src.events = ev
		src.mu.Unlock()
		if !waitFor(60*time.Second, func() bool { return s.Snapshot().Units == uint64(sent) }) {
			t.Fatalf("read %d of %d units", s.Snapshot().Units, sent)
		}
	}
	page := func() streamwire.Page {
		c.streamPage.Store(nil)
		var hud render.HUD
		c.FillStreamHUD(&hud)
		return hud.StreamPage
	}
	feed(held + 50)
	c.scrollStreamList(-200)
	was := page()
	if was.Top != held-streamListRows-200 || was.Total != held || was.Gone < 49 {
		t.Fatalf("scrolled back: line %d of %d, %d gone", was.Top, was.Total, was.Gone)
	}
	feed(30)
	if now := page(); now.Lines[0] != was.Lines[0] || now.Gone != was.Gone+30 {
		t.Errorf("30 lines later the top line is %q, was %q (%d gone, were %d)", now.Lines[0], was.Lines[0], now.Gone, was.Gone)
	}
	c.scrollStreamList(1)
	if now := page(); now.Lines[0] != was.Lines[1] {
		t.Errorf("a line down shows %q, want %q", now.Lines[0], was.Lines[1])
	}
	feed(held)
	if now := page(); now.Top != 0 || len(now.Lines) != streamListRows || now.Gone != sent/16-held {
		t.Errorf("the line gone: line %d, %d rows, %d gone", now.Top, len(now.Lines), now.Gone)
	}
	c.scrollStreamList(2)
	if now := page(); now.Top != 2 {
		t.Errorf("two lines down from the oldest: line %d", now.Top)
	}
}

// What a waiting stream says fits the display's line whole, that it starts by
// itself too.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func TestAWaitingStreamSaysSoInOneLine(t *testing.T) {
	const line = 100 // characters; the line cuts at some 110
	for _, l := range []levelLook{{}, {moved: true}, {untrig: true}} {
		if why := levelsWhy(l) + streamWaits; len(why) > line {
			t.Errorf("%d characters: %q", len(why), why)
		}
	}
}
