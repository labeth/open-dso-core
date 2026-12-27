// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/pprof"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/labeth/open-dso-core/faults"
	"github.com/labeth/open-dso-core/instrument"
)

// Server serves the page, its assets and the API over a Scope. A reply is
// built under the scope's locks and written after they are released (never
// a lock held over I/O).
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-162, REQ-DSO-163, REQ-DSO-164
type Server struct {
	sc Scope

	// claims is the single-active-client epoch (/api/claim): a scope serves
	// one live page, bounding the CPU that competes with its acquisition.
	claims *Epoch

	// recordBusy is a /api/record.bin under way: one at a time, as each holds
	// a whole record (two channels of up to half a million samples).
	recordBusy atomic.Bool
	// soundSet is held while a page changes SOUND's settings.
	soundSet sync.Mutex

	pace  framePace            // of /api/frame.bin
	clock func() time.Duration // what a raw reply costs is read off it (WithReplyClock)

	// frameRequests are the frame requests open now, about one a page.
	frameRequests atomic.Int32
	// long is held by the one reply that sends a long record (serveLong);
	// longServed and longRefused count them.
	long                    chan struct{}
	lines                   chan struct{} // held by the one /api/stream/lines.bin reply under way
	longServed, longRefused atomic.Uint64

	// panics counts the requests that ended in a panic, lastPanic says what
	// the newest was (counted).
	panics    atomic.Uint64
	lastPanic atomic.Pointer[string]

	// memShort says the scope is short of memory (WithMemoryShort; nil: it
	// is never); memRefused counts what was refused for it.
	memShort   func() bool
	memRefused atomic.Uint64
	records    func() any // the long records' slots, for /debug/memory; nil: none

	pprof bool
	proof func() (PanelProof, error) // the panel's page read back (WithPanelProof)

	falseTrigs func() []instrument.FalseTrigger // WithFalseTriggers
}

// Option configures a Server.
type Option func(*Server)

// WithPprof serves the runtime profiles at /debug/pprof/ (a lab device's
// live CPU and heap profiling).
// TRLC-LINKS: REQ-DSO-161
func WithPprof() Option { return func(s *Server) { s.pprof = true } }

// New is the web server over sc.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-162, REQ-DSO-163, REQ-DSO-164
func New(sc Scope, opts ...Option) *Server {
	s := &Server{sc: sc, claims: NewEpoch(), clock: threadTime, long: make(chan struct{}, 1), lines: make(chan struct{}, 1)}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Epoch is the server's single-client epoch.
// TRLC-LINKS: REQ-DSO-161
func (s *Server) Epoch() *Epoch { return s.claims }

// sameOrigin refuses a change (any method but GET, HEAD and OPTIONS) that a
// page of another site asks of the scope through the browser of someone on its
// network. SCPI tools, curl and scripts name no origin and are served.
// TRLC-LINKS: REQ-DSO-161
func sameOrigin(h http.Handler) http.Handler {
	return http.NewCrossOriginProtection().Handler(h)
}

// Handler routes the page, its assets, the API and the scope's own routes.
// TRLC-LINKS: REQ-DSO-161
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	for _, r := range s.sc.Extensions() {
		mux.Handle(r.Pattern, r.Handler)
	}
	mux.HandleFunc("/", s.hRoot)
	mux.HandleFunc("GET /remote", s.hRemote)
	mux.HandleFunc("GET /r", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/remote", http.StatusFound) })
	mux.HandleFunc("GET /remote/", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/remote", http.StatusFound) })
	mux.HandleFunc("/api/status", s.hStatus)
	mux.HandleFunc("/api/caps", s.hCaps)
	mux.HandleFunc("/api/frame.bin", s.hFrameBin)
	mux.HandleFunc("/api/set", s.setting(s.hSet))
	mux.HandleFunc("/api/panel", s.hPanel)
	mux.HandleFunc("/api/refs", s.hRefs)
	mux.HandleFunc("GET /api/panel/wait", s.hPanelWait)
	mux.HandleFunc("GET /api/sheets", s.hSheets)
	mux.HandleFunc("POST /api/sheets/set", s.hSheetsSet)
	mux.HandleFunc("POST /api/stream/page", s.hStreamPage)
	mux.HandleFunc("POST /api/sheets/action", s.hSheetsAction)
	mux.HandleFunc("GET /api/stream/lines", s.hStreamLines)
	mux.HandleFunc("GET /api/stream/lines.bin", s.hStreamLinesBin)
	mux.HandleFunc("GET /api/stream/window", s.hStreamWindow)
	mux.HandleFunc("GET /api/stream/words.bin", s.hStreamWords)
	mux.HandleFunc("POST /api/stream/frames.bin", s.hStreamFrames)
	mux.HandleFunc("GET /api/record.bin", s.canWait(s.hRecord))
	mux.HandleFunc("/api/drawers", s.hDrawers)
	mux.HandleFunc("/api/zones", s.setting(s.hZones))
	mux.HandleFunc("/api/serial", s.setting(s.hSerial))
	mux.HandleFunc("GET /api/serial/protocols", s.hSerialProtocols)
	mux.HandleFunc("/api/mask", s.setting(s.hMask))
	mux.HandleFunc("/api/maskfail", s.hMaskFail)
	mux.HandleFunc("/api/bode", s.hBode)
	mux.HandleFunc("POST /api/measure", s.hMeasure)
	mux.HandleFunc("POST /api/sound.bin", s.hSoundBin)
	mux.HandleFunc("GET /api/sound/take.bin", s.hSoundTakeBin)
	mux.HandleFunc("/api/sound", s.hSound)
	mux.HandleFunc("/api/screen.png", s.canWait(s.hScreen))
	mux.HandleFunc("POST /api/claim", s.claims.ServeClaim)
	mux.HandleFunc("/api/setup", s.setting(s.hSetup))
	mux.HandleFunc("GET /debug/memory", s.hMemory)
	mux.HandleFunc("GET /debug/log", hLog)
	if s.pprof {
		mux.HandleFunc("/debug/pprof/", pprof.Index)
		mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
		mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	}
	if s.proof != nil {
		mux.HandleFunc("GET /debug/panel.png", s.canWait(s.hPanelProof))
	}
	if s.falseTrigs != nil {
		mux.HandleFunc("GET /debug/triggers", s.hFalseTriggers)
	}
	// "/" catches the page plus every embedded .js/.css (served in hRoot).
	return s.counted(sameOrigin(bodiesWithin(s.claims.owned(s.pace.noteChanges(mux)))))
}

// setting is h for a route whose POST changes settings past the panel: the UI
// model's Auto or search for a bus ends first and its settings go back
// (UISettings), so that the change stands. One that did not end in time
// refuses the change and says so.
// TRLC-LINKS: REQ-DSO-162, REQ-DSO-212, REQ-DSO-223
func (s *Server) setting(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ui, ok := s.sc.UI(); ok && r.Method == http.MethodPost {
			if us, ok := ui.(UISettings); ok {
				if err := us.SettingComes(); err != nil {
					WriteJSON(w, map[string]any{"ok": false, "err": err.Error()})
					return
				}
			}
		}
		h(w, r)
	}
}

// counted is h with its panics counted and named in the status document
// (handler_panics, last_panic): net/http ends the one connection and writes
// the stack to the log, which nobody watches.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-164
func (s *Server) counted(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			p := recover()
			if p == nil {
				return
			}
			if err, ok := p.(error); !ok || !errors.Is(err, http.ErrAbortHandler) {
				what := fmt.Sprintf("%s: %v", r.URL.Path, p)
				s.lastPanic.Store(&what)
				s.panics.Add(1)
				faults.Request()
			}
			panic(p)
		}()
		h.ServeHTTP(w, r)
	})
}

// hStatus serves the scope's status document: everything the page polls
// once a second.
// TRLC-LINKS: REQ-DSO-164
func (s *Server) hStatus(w http.ResponseWriter, _ *http.Request) {
	s.writeStatus(w, s.sc.Status())
}

// hScreen returns a PNG of the device screen.
// TRLC-LINKS: REQ-DSO-161
func (s *Server) hScreen(w http.ResponseWriter, _ *http.Request) {
	sc, ok := s.sc.Screen()
	if !ok {
		http.Error(w, "no screen", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	WriteWithin(w, sc.PNG(), jsonWithin)
}

// hRoot serves the page at "/" (with the strict CSP) and every embedded
// asset by bare filename (.js/.css, the remote's manifest, icons and
// videos). It is the ServeMux catch-all; the /api/* routes are registered
// explicitly and never reach here.
// TRLC-LINKS: REQ-DSO-161
func (s *Server) hRoot(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(r.URL.Path, "/")
	if p == "" {
		w.Header().Set("Content-Security-Policy", PageCSP)
		ServeAsset(w, r, "ui.html")
		return
	}
	if StaticName(p) && ServeAsset(w, r, p) {
		return
	}
	http.NotFound(w, r)
}

// hRemote serves the phone remote (/remote; /r redirects here): its own
// small app on the sheet model API, with the same strict CSP as the page.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-220
func (s *Server) hRemote(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", PageCSP)
	ServeAsset(w, r, "remote.html")
}
