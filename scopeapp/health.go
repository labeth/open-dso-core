// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/labeth/open-dso-core/instrument"
)

// health is what the health writer reads: the instrument's counters and a
// heartbeat that moves while the owner loop runs.
type health struct {
	snap   func() instrument.Stats
	beats  func() uint64
	wedged func() bool // the owner loop panicked and parked; nil: not told
}

// stepMost is the longest the owner may go without a beat and still count as
// alive. Its long work beats between its steps, but a step shares one core
// with the display, the page and a bus search: steps that take under a second
// alone stood for up to 6.7 s on a unit, against the supervisor's 3 s. A loop
// still for longer hangs: its token stops, and the supervisor's own time
// follows.
const stepMost = 10 * time.Second

// stallNoted is the least stand of the owner's beat, or delay of the token's
// writer, the log tells of: which of the two it was says what starved.
const stallNoted = 1500 * time.Millisecond

// pulse is the owner's heartbeat as last seen to move.
type pulse struct {
	last uint64
	at   time.Time
}

// alive reports an owner that goes on, or is within a long step: its beat
// moved in the last stepMost. One that never beat is not alive.
// TRLC-LINKS: REQ-DSO-294
func (p *pulse) alive(beats uint64, now time.Time) bool {
	if beats != p.last {
		p.last, p.at = beats, now
	}
	return p.last != 0 && now.Sub(p.at) < stepMost
}

// tokenEvery is the time between two tokens; tokenLate is how old the last one
// may be before the owner writes one itself (beaten).
const (
	tokenEvery = 450 * time.Millisecond
	tokenLate  = time.Second
)

// tokenWriter writes the supervisor's health token at path while the owner
// loop is alive (pulse). The token says what the app attests: "diag" once it
// runs (the fabric verified, the engine alive), "frames" after three coherent
// frames. An engine that panicked stops it at once, one that hangs after
// stepMost, so the supervisor rolls the app back. The agent reads the line as
// it is (its format is the app-supervisor contract).
type tokenWriter struct {
	path string
	h    health
	logf func(string, ...any)
	mark func(string)

	wrote atomic.Int64 // when the last token was written, Unix ns; 0: none

	mu   sync.Mutex
	p    pulse
	mode string
	seen time.Time // when the writer last ran
	from uint64    // diskFaults at the last beat seen
	read uint64    // and when the writer last ran
}

// run writes the token until stop.
// TRLC-LINKS: REQ-DSO-294
func (w *tokenWriter) run(stop <-chan struct{}) {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
		w.mu.Lock()
		now := time.Now()
		if late := now.Sub(w.seen); !w.seen.IsZero() && late >= stallNoted {
			w.logf("health: the token's writer waited %v for the core; meanwhile the program read %d pages from the disk", late.Round(time.Millisecond), diskFaults()-w.read)
		}
		w.seen, w.read = now, diskFaults()
		w.write(now)
		w.mu.Unlock()
	}
}

// beaten hears the owner's heartbeat, on the owner: when the last token is
// late, the writer does not get the core (an FPGA image is shifted at
// real-time priority, on the only one), and the owner, which has it, writes
// one. The first token is the writer's.
// TRLC-LINKS: REQ-DSO-294
func (w *tokenWriter) beaten() {
	last := w.wrote.Load()
	if last == 0 {
		return
	}
	now := time.Now()
	if d := now.UnixNano() - last; d >= 0 && d < int64(tokenLate) || !w.mu.TryLock() {
		return
	}
	defer w.mu.Unlock()
	w.write(now)
}

// write writes the token when it is due. Called with mu held.
// TRLC-LINKS: REQ-DSO-294
func (w *tokenWriter) write(now time.Time) {
	s := w.h.snap()
	if s.Wedged || w.h.wedged != nil && w.h.wedged() {
		return
	}
	want := "diag"
	if s.Coherent >= 3 && s.Frames >= 3 {
		want = "frames"
	}
	if want != w.mode {
		w.mode = want
		if want == "frames" {
			w.logf("health: %d coherent frames — health token attests FRAMES", s.Coherent)
			w.mark("frames")
		} else {
			w.logf("health: DIAG HEARTBEAT — fabric verified and engine alive, no coherent frames yet; token tagged mode=diag")
		}
	}
	beats := w.h.beats()
	if beats != w.p.last {
		faults := diskFaults()
		if still := now.Sub(w.p.at); w.p.last != 0 && still >= stallNoted {
			free, _ := kernelFree()
			w.logf("health: the capture loop's heartbeat stood still for %v; meanwhile the program read %d pages from the disk; %.1f MB of memory are free",
				still.Round(time.Millisecond), faults-w.from, float64(free)/(1<<20))
		}
		w.from = faults
	}
	if d := now.UnixNano() - w.wrote.Load(); !w.p.alive(beats, now) || d >= 0 && d < int64(tokenEvery) {
		return
	}
	tok := fmt.Sprintf("mode=%s frames=%d beats=%d coherent=%d published=%d ts=%d\n",
		w.mode, s.Frames, beats, s.Coherent, s.Published, now.UnixNano())
	tmp := w.path + ".tmp"
	if err := os.WriteFile(tmp, []byte(tok), 0o644); err == nil { //nolint:gosec // G306: the supervisor reads the token
		if os.Rename(tmp, w.path) == nil {
			w.wrote.Store(now.UnixNano())
		}
	}
}
