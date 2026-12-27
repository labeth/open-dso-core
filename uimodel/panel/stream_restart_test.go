// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/streamwire"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// laggedStream is a stream that takes a time to start and to end, and reads
// nothing, as one whose FPGA image is loaded. A stop while it starts holds.
type laggedStream struct {
	viewStream
	starting, ending time.Duration

	at     time.Time
	begun  int
	units  uint64 // read so far: its levels hold for the next start
	halted bool
	noRoom bool
}

// TRLC-LINKS: REQ-DSO-018
func (s *laggedStream) Start(engine.SerialParams, engine.StreamTrigger, int, string) error {
	s.mu.Lock()
	if s.active {
		s.mu.Unlock()
		return errors.New("one is under way")
	}
	s.active, s.halted = true, false
	s.begun++
	s.mu.Unlock()
	time.Sleep(s.starting)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.halted {
		s.active, s.state = false, streamwire.Stopped
		return nil
	}
	s.at, s.state = time.Now(), streamwire.Streaming
	return nil
}

// TRLC-LINKS: REQ-DSO-018
func (s *laggedStream) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.active || s.halted {
		return
	}
	s.halted = true
	if s.state != streamwire.Streaming {
		return // its start sees it
	}
	time.AfterFunc(s.ending, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.active, s.state = false, streamwire.Stopped
	})
}

// TRLC-LINKS: REQ-DSO-018
func (s *laggedStream) Snapshot() streamwire.View {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := streamwire.View{State: s.state, Units: s.units, TriggerLine: -1}
	if s.active && !s.at.IsZero() {
		v.Elapsed = time.Since(s.at)
	}
	return v
}

// TRLC-LINKS: REQ-DSO-018
func (s *laggedStream) Room() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.noRoom {
		return hal.RefuseNow("stream", "no memory")
	}
	return nil
}

// slowRig is a UART on the screen with BUS's Stream on over s.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func slowRig(t *testing.T, s *laggedStream) *Controller {
	t.Helper()
	r := newViewRig(t)
	c := r.c
	c.mu.Lock()
	c.detectSync = false
	c.ui.ws, c.stream, c.decProto, c.decBaud = wsview.Bus, s, framecalc.ProtoUART, 460800
	c.mu.Unlock()
	show := func() { r.show(uartFrame([]string{"Hi U\x55\xaa\r\n"}, 460800, 60e-6, 100e-9, 20000)) }
	show()
	quit, done := make(chan struct{}), make(chan struct{})
	go func() { // the captures go on
		defer close(done)
		for {
			select {
			case <-quit:
				return
			case <-time.After(200 * time.Millisecond):
				show()
			}
		}
	}()
	t.Cleanup(func() { s.Stop(); time.Sleep(time.Minute); close(quit); <-done })
	return c
}

// Stream off and on again quickly leaves a stream running: the end of the one
// before does not stop the new one.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func TestANewStreamOutlivesTheEndOfTheOneBefore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &laggedStream{starting: 300 * time.Millisecond, ending: 101 * time.Millisecond, units: 1}
		c := slowRig(t, s)
		c.showBusView(true)
		time.Sleep(2 * time.Second)
		if !s.Active() {
			t.Fatal("no stream runs")
		}
		c.eng.SetRunning(false) // the stream holds the acquisition: no capture to settle on
		c.showBusView(false)
		time.Sleep(102 * time.Millisecond) // the one before has just ended
		c.showBusView(true)
		time.Sleep(2 * time.Second)
		if v := s.Snapshot(); v.State != streamwire.Streaming {
			t.Errorf("Stream is on, the stream %+v after %d starts", v, s.begun)
		}
	})
}

// A stream that reads nothing is started again once a time for each try, not at
// every look while the new start is under way.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func TestAQuietStreamIsStartedAgainOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &laggedStream{starting: 100 * time.Millisecond, ending: 200 * time.Millisecond}
		c := slowRig(t, s)
		c.showBusView(true)
		time.Sleep(40 * time.Second) // longer than each try's time
		s.mu.Lock()
		n := s.begun
		s.mu.Unlock()
		for range 25 { // a second of the panel's ticks
			c.checkStream()
			time.Sleep(40 * time.Millisecond)
		}
		c.mu.Lock()
		tries := c.streamQuiet.tries
		c.mu.Unlock()
		if s.mu.Lock(); s.begun != n+1 || tries != 1 {
			t.Errorf("%d starts and %d tries in a second, want one", s.begun-n, tries)
		}
		s.mu.Unlock()
	})
}

// A stop while a stream starts holds, though the start then finds no memory:
// the scope is not set running to wait for it.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-212
func TestAStopWhileAStreamStartsHolds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &laggedStream{ending: 200 * time.Millisecond}
		c := slowRig(t, s)
		c.showBusView(true)
		time.Sleep(10 * time.Second)
		s.mu.Lock()
		s.noRoom = true
		s.mu.Unlock()
		c.eng.SetRunning(false) // the stream holds the acquisition
		c.startStream()         // with another setting: the one before ends first
		time.Sleep(10 * time.Millisecond)
		if err := c.setRun(1); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Second)
		c.checkStream()
		if c.eng.Snapshot().Running {
			t.Error("stopped, the scope captures again by itself")
		}
	})
}
