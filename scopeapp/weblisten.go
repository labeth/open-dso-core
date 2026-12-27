// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"net"
	"net/http"
	"sync"
	"time"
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
