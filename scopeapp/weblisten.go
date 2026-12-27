// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/labeth/open-dso-core/faults"
	"github.com/labeth/open-dso-core/webserver"
)

const (
	// webHeaderTimeout bounds a request's header only: the frame route parks a
	// request up to 2 s (its long poll), so a global write timeout would kill
	// every parked request; slow peers are bounded per response inside the
	// handler (SetWriteDeadline), and a body that stops coming by the web
	// server.
	webHeaderTimeout = 10 * time.Second
	// webIdleTimeout is how long a connection may stay without a request: a
	// page that is open asks at least once in this.
	webIdleTimeout = 2 * time.Minute
	// webConnsMost is the connections at once. A browser keeps up to six; one
	// costs the scope some 40 KB, so all of them stay below 3 MB of its 125.
	webConnsMost = 64
)

// newWebServer is the HTTP server of h at listen.
// TRLC-LINKS: REQ-DSO-295
func newWebServer(listen string, h http.Handler) *http.Server {
	return &http.Server{
		Addr: listen, Handler: h, ReadHeaderTimeout: webHeaderTimeout, IdleTimeout: webIdleTimeout,
		ConnState: (&webConns{idle: map[net.Conn]time.Time{}}).state,
	}
}

// serveWeb serves srv at its address and, where that can be had, at the second
// one also: one server, so that one page owns the scope and the connections
// are bounded over both. served holds the second address while it is served.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-295
func serveWeb(keep faults.Keeper, srv *http.Server, also string, served *atomic.Pointer[string], logf func(string, ...any)) {
	failed := func(err error) bool { return err != nil && !errors.Is(err, http.ErrServerClosed) }
	if also != "" {
		ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", also)
		if err != nil {
			logf("web ui not at %s, only at %s: %v", also, srv.Addr, err)
		} else {
			served.Store(&also)
			keep.Go("the web server's second port", func() {
				defer served.Store(nil)
				logf("web ui listening on %s too", also)
				if err := srv.Serve(ln); failed(err) {
					logf("web server at %s: %v", also, err)
				}
			})
		}
	}
	// Only a listening server compresses its assets ahead: a host
	// that serves the handler itself (a service worker) forwards no
	// Accept-Encoding, so they would never be served compressed.
	keep.Go("the page's compression", webserver.Precompress)
	keep.Go("the web server", func() {
		logf("web ui listening on %s", srv.Addr)
		if err := srv.ListenAndServe(); failed(err) {
			logf("web server: %v", err)
		}
	})
}

// webConns keeps a server to webConnsMost connections (http.Server.ConnState).
type webConns struct {
	mu   sync.Mutex
	open int
	idle map[net.Conn]time.Time // those without a request, and since when
}

// state takes a connection's new state. One too many takes the place of the one
// longest without a request, so that connections left open keep no page out;
// with every one of them at work, or not heard from yet, it is closed itself.
// TRLC-LINKS: REQ-DSO-295
func (w *webConns) state(c net.Conn, s http.ConnState) {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch s {
	case http.StateNew:
		w.open++
		if w.open <= webConnsMost {
			return
		}
		shut, since := c, time.Time{}
		for i, t := range w.idle {
			if shut == c || t.Before(since) {
				shut, since = i, t
			}
		}
		delete(w.idle, shut)
		_ = shut.Close()
	case http.StateIdle:
		w.idle[c] = time.Now()
	case http.StateActive:
		delete(w.idle, c)
	case http.StateClosed, http.StateHijacked:
		delete(w.idle, c)
		w.open--
	}
}
