// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"fmt"
	"os"
	"runtime"
	"strings"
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
	// failing is how many captures failed one after the other, and for how long;
	// notice shows what the scope has to say of itself. nil: neither.
	failing func() (n int, long time.Duration)
	notice  func(text string, fault bool)
	// end ends the scope in order, for the supervisor to start it again: its
	// captures failed for failMost. One error is sent, and has room. nil: it goes on.
	end chan<- error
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
// stepMost, so the supervisor rolls the app back; captures that fail are no
// reason: the scope serves, and says so. The agent reads the line as
// it is (its format is the app-supervisor contract).
type tokenWriter struct {
	path string
	h    health
	logf func(string, ...any)
	mark func(string)

	wrote atomic.Int64 // when the last token was written, Unix ns; 0: none

	mu        sync.Mutex
	p         pulse
	mode      string
	seen      time.Time     // when the writer last ran
	from      uint64        // diskFaults at the last beat seen
	cpu       time.Duration // cpuTime then
	told      bool          // this stand's stack is in the log
	said      string        // the notice shown
	restarted time.Time     // when a scope that ended for a fault came back; zero: it did not
	faults    int           // the times it did so one after the other (resume)
	ending    bool          // end was called
	withheld  bool          // the loop stands still for stepMost: no token is written
	trigOff   bool          // resume switched the bus trigger off
	fine      time.Time     // since when captures come without a failure; zero: they do not
	fineAt    uint64        // the pictures there were then
	read      uint64        // and when the writer last ran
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
		w.pass(time.Now())
	}
}

// pass writes the token when it is due, and says when the writer came late. The
// lock is let go whatever happens in it: run begins again after a fault, and the
// scope's end needs the lock too (ended).
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-1101
func (w *tokenWriter) pass(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if late := now.Sub(w.seen); !w.seen.IsZero() && late >= stallNoted {
		w.logf("health: the token's writer waited %v for the core; meanwhile the program read %d pages from the disk", late.Round(time.Millisecond), diskFaults()-w.read)
	}
	w.seen, w.read = now, diskFaults()
	w.write(now)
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
	beats := w.h.beats()
	failing, dead := w.failing()
	if dead && !w.ending && w.h.end != nil {
		w.ending = true
		w.h.end <- fmt.Errorf("no capture for %v", failing.Round(time.Second))
	}
	w.tell(s, beats, failing, now)
	w.forgive(s, now)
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
	if beats != w.p.last {
		faults := diskFaults()
		if still := now.Sub(w.p.at); w.p.last != 0 && still >= stallNoted {
			free, _ := kernelFree()
			w.logf("health: the capture loop's heartbeat stood still for %v; meanwhile the program read %d pages from the disk; %.1f MB of memory are free; it ran for %v of them",
				still.Round(time.Millisecond), faults-w.from, float64(free)/(1<<20), (cpuTime() - w.cpu).Round(time.Millisecond))
		}
		w.from, w.cpu, w.told = faults, cpuTime(), false
	} else if w.p.last != 0 && now.Sub(w.p.at) >= stallNoted && !w.told {
		w.told = true
		w.logf("health: the capture loop stands still in:\n%s", loopStack())
	}
	alive := w.p.alive(beats, now)
	w.withheld = !alive && w.p.last != 0
	if d := now.UnixNano() - w.wrote.Load(); !alive || d >= 0 && d < int64(tokenEvery) {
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

// failing is how long captures have failed one after the other, zero for a single
// failure, and whether only a new process can help.
// TRLC-LINKS: REQ-DSO-294
func (w *tokenWriter) failing() (long time.Duration, dead bool) {
	if w.h.failing == nil {
		return 0, false
	}
	n, long := w.h.failing()
	if n < 2 {
		return 0, false
	}
	return long, n >= failCount && long >= failMost
}

// forgive forgets the restarts for faults once captures have come for fineFor.
// Called with mu held.
// TRLC-LINKS: REQ-DSO-294
func (w *tokenWriter) forgive(s instrument.Stats, now time.Time) {
	if w.faults == 0 {
		return
	}
	bad := !s.Running
	if w.h.failing != nil {
		n, _ := w.h.failing()
		bad = bad || n > 0
	}
	switch {
	case bad:
		w.fine = time.Time{}
	case w.fine.IsZero():
		w.fine, w.fineAt = now, s.Published
	case now.Sub(w.fine) >= fineFor && s.Published > w.fineAt:
		w.faults = 0
	}
}

// tell shows what the scope has to say of itself: captures that should come and
// do not, or that it has just started again. Called with mu held.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-304
func (w *tokenWriter) tell(s instrument.Stats, beats uint64, failing time.Duration, now time.Time) {
	if w.h.notice == nil {
		return
	}
	most := standsAfter
	if s.Busy != "" && s.Busy != "reading" {
		most = worksAfter
	}
	stands := w.p.last != 0 && beats == w.p.last && now.Sub(w.p.at) >= most
	wedged := w.h.wedged != nil && w.h.wedged()
	say, fault := "", false
	switch {
	case wedged:
		say, fault = noticeWedged, true // stopped too: it takes no setting any more
	case s.Running && failing >= noticeAfter:
		say, fault = noticeFailing, true
	case s.Running && stands:
		say, fault = noticeStands, true
	case w.faults >= faultsMost && !s.Running:
		say = noticeGaveUp // until the user runs it
	case w.trigOff && w.faults > 0 && s.SerialMode == 0:
		say = noticeTrigOff
	case !w.restarted.IsZero() && now.Sub(w.restarted) < noticeRestartFor:
		say = noticeRestart
	}
	if say != w.said {
		w.said = say
		w.h.notice(say, fault)
	}
}

// loopStack is where the capture loop's goroutine is: its state and the
// functions it is in, the innermost first.
// TRLC-LINKS: REQ-DSO-294
func loopStack() string {
	buf := make([]byte, 256<<10)
	for g := range strings.SplitSeq(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
		if strings.Contains(g, "engine.(*Loop).Run") {
			var b strings.Builder
			for n, l := range strings.Split(g, "\n") {
				if n < 40 && !strings.HasPrefix(l, "\t") { // the files' lines are left out
					b.WriteString("  " + l + "\n")
				}
			}
			return strings.TrimRight(b.String(), "\n")
		}
	}
	return "(not found)"
}
