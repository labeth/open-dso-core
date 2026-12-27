// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver_test

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/webserver"
	"github.com/labeth/open-dso-core/webserver/webtest"
)

// decoding is a scope whose pages decode its stream.
type decoding struct{ webserver.Scope }

// takesFrames takes a page's frames and does nothing with them.
type takesFrames struct{ webserver.ClientDecode }

// TRLC-LINKS: REQ-DSO-240
func (decoding) ClientDecode() (webserver.ClientDecode, bool) { return takesFrames{}, true }

// TRLC-LINKS: REQ-DSO-240
func (takesFrames) PostFrames([]byte) error { return nil }

// silent is a body of which nothing comes until its connection ends.
type silent struct{ room int }

// TRLC-LINKS: REQ-DSO-240
func (s *silent) Read(p []byte) (int, error) { s.room = len(p); return 0, io.ErrUnexpectedEOF }

// A body takes storage as it comes, not as its announced length says: a
// silent peer that announces 4 MB costs a few KB.
// TRLC-LINKS: REQ-DSO-240
func TestAnAnnouncedBodyTakesNoStorage(t *testing.T) {
	h := webserver.New(decoding{webtest.NewFake(false)}).Handler()
	body := &silent{}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/stream/frames.bin", body)
	r.ContentLength = 4 << 20
	h.ServeHTTP(httptest.NewRecorder(), r)
	if body.room == 0 || body.room > 128<<10 {
		t.Errorf("%d bytes of storage wait for a body of which nothing has come", body.room)
	}
}

// A request whose body stops coming is given up.
// TRLC-LINKS: REQ-DSO-161
func TestASilentBodyIsGivenUp(t *testing.T) {
	srv := httptest.NewServer(webserver.New(decoding{webtest.NewFake(false)}).Handler())
	defer srv.Close()
	d := net.Dialer{Timeout: 20 * time.Second}
	c, err := d.DialContext(t.Context(), "tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if _, err := io.WriteString(c, "POST /api/stream/frames.bin HTTP/1.1\r\nHost: x\r\nContent-Length: 4000000\r\n\r\nab"); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(40 * time.Second))
	if _, err := io.ReadAll(c); err != nil {
		t.Errorf("after 40 s the scope still waits for the body: %v", err)
	}
}

// A request with a body may still wait for its answer longer than its body was
// given: the connection's reads have no deadline once the body has come.
// TRLC-LINKS: REQ-DSO-161
func TestARequestOutlivesItsBody(t *testing.T) {
	srv := httptest.NewServer(webserver.New(webtest.NewFake(false)).Handler())
	defer srv.Close()
	d := net.Dialer{Timeout: 20 * time.Second}
	c, err := d.DialContext(t.Context(), "tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	in := bufio.NewReader(c)
	for i := range 2 {
		if i > 0 {
			time.Sleep(11 * time.Second) // idle for longer than a body may stall
		}
		if _, err := io.WriteString(c, "POST /api/set HTTP/1.1\r\nHost: x\r\nContent-Length: 35\r\n\r\n{\"control\":\"memdepth\",\"value\":4096}"); err != nil {
			t.Fatal(err)
		}
		_ = c.SetReadDeadline(time.Now().Add(30 * time.Second))
		resp, err := http.ReadResponse(in, nil)
		if err != nil {
			t.Fatalf("request %d on the connection: %v", i+1, err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}
}

// heldWriter is a client that takes nothing of a reply until let go.
type heldWriter struct {
	http.ResponseWriter
	at     atomic.Int64 // the write deadline as last set, 0: none
	writes chan struct{}
	letGo  chan struct{}
}

// TRLC-LINKS: REQ-DSO-163
func (s *heldWriter) SetWriteDeadline(t time.Time) error {
	at := int64(0)
	if !t.IsZero() {
		at = t.UnixNano()
	}
	s.at.Store(at)
	return nil
}

// TRLC-LINKS: REQ-DSO-163
func (s *heldWriter) Write(b []byte) (int, error) {
	s.writes <- struct{}{}
	<-s.letGo
	return s.ResponseWriter.Write(b)
}

// slowly runs a request of a client that takes nothing yet.
// TRLC-LINKS: REQ-DSO-163
func slowly(t *testing.T, h http.Handler, method, path, body string) (w *heldWriter, end func()) {
	t.Helper()
	w = &heldWriter{ResponseWriter: httptest.NewRecorder(), writes: make(chan struct{}, 100), letGo: make(chan struct{})}
	var wg sync.WaitGroup
	wg.Go(func() {
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body)))
	})
	return w, func() { close(w.letGo); wg.Wait() }
}

// Every reply is written within a time, which still stands when the handler
// returns: net/http writes the last of it only then.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-163
func TestTheEndOfAReplyIsBoundedToo(t *testing.T) {
	h := webserver.New(webtest.NewFake(false)).Handler()
	for _, path := range []string{"/api/frame.bin?full=1", "/api/status", "/api/stream/lines.bin", "/api/screen.png", "/api/stream/lines"} {
		w, end := slowly(t, h, http.MethodGet, path, "")
		<-w.writes
		if w.at.Load() == 0 {
			t.Errorf("%s: written without a deadline", path)
		}
		end()
		if w.at.Load() == 0 {
			t.Errorf("%s: the deadline is gone before the reply is flushed", path)
		}
	}
}

// One megabyte of transcript is held at a time, whoever asks and however
// slowly they read.
// TRLC-LINKS: REQ-DSO-018
func TestOneTranscriptReplyAtATime(t *testing.T) {
	h := webserver.New(webtest.NewFake(false)).Handler()
	one, end := slowly(t, h, http.MethodGet, "/api/stream/lines.bin", "")
	<-one.writes
	two, endTwo := slowly(t, h, http.MethodGet, "/api/stream/lines.bin", "")
	select {
	case <-two.writes:
		t.Error("two transcripts are held at once")
		end()
	case <-time.After(200 * time.Millisecond):
		end()
		<-two.writes
	}
	endTwo()
}

// A page that does not take the answer to its change of SOUND's settings holds
// up no other page's.
// TRLC-LINKS: REQ-DSO-274
func TestAStalledPageHoldsNoOthersSoundSettings(t *testing.T) {
	h := webserver.New(webtest.NewFake(false)).Handler()
	const change = `{"settings":{}}`
	one, end := slowly(t, h, http.MethodPost, "/api/sound", change)
	defer end()
	<-one.writes
	two, endTwo := slowly(t, h, http.MethodPost, "/api/sound", change)
	select {
	case <-two.writes:
	case <-time.After(20 * time.Second):
		t.Fatal("the second page waits for the first one's reply to be taken")
	}
	endTwo()
}
