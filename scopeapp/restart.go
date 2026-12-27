// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/faults"
	"github.com/labeth/open-dso-core/instrument"
)

// The scope's words on itself (instrument.Stats.Notice).
const (
	noticeFailing = "No new captures: the capture hardware does not answer"
	noticeStands  = "No new captures: the scope is held up"
	noticeWedged  = "A fault in the scope's program stopped its captures: it starts again"
	noticeRestart = "The scope restarted: its captures had stopped"
	noticeGaveUp  = "Stopped: captures failed again after a restart. Change the setting, then Run"
	noticeTrigOff = "Bus trigger switched off: captures stopped twice with it on"
	// noticeRestartFor is how long the restart is told after the start.
	noticeRestartFor = 20 * time.Second
)

// The times of a capture that does not come. The notice comes after
// noticeAfter of failures, or a stand of the loop for standsAfter; its long work
// but a read, which beats with every piece, has worksAfter and its own
// indicator till then. After failMost of failures, failCount or more of them, the
// scope ends in order, its setup saved, for only a new process brings the board up
// again: the board did not end them itself. fineFor is how long captures must come for the restarts before to be forgotten.
const (
	noticeAfter = 1500 * time.Millisecond
	standsAfter = 2 * time.Second
	worksAfter  = 4 * time.Second
	failMost    = 10 * time.Second
	fineFor     = time.Minute

	failCount = 3
	// faultsMost restarts for a fault in a row, and the scope comes back stopped: a
	// setting it cannot capture at, or a dead board, would restart it for ever,
	// and the supervisor would take a good program for a bad one. A bus trigger that
	// is on is switched off instead, once, and the scope goes on.
	faultsMost = 2
)

// errCapturesStopped ends a scope the supervisor stops while captures fail.
var errCapturesStopped = errors.New("captures failed")

// restartNote is the run state a scope that ends for a fault leaves to the
// next one, beside the health token: where that is in memory it needs no disk,
// and a power cycle forgets it.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func restartNote(token string) string { return token + ".restart" }

// The run states a note tells.
const (
	noteRunning = "running"
	noteStopped = "stopped"
	noteSingle  = "single"
)

// leaveNote writes the note of a scope that ends with st for cause, after faults
// restarts for a fault in a row.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func leaveNote(token string, st instrument.Stats, faults int, cause error) error {
	run := noteStopped
	switch {
	case st.Running && st.Single:
		run = noteSingle
	case st.Running:
		run = noteRunning
	}
	return os.WriteFile(restartNote(token), fmt.Appendf(nil, "%s %d\n%v\n", run, faults, cause), 0o600)
}

// takeNote is the note the last scope left, once: its run state, the faults in a
// row it knew of, and why it ended. "" without one.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func takeNote(token string) (run string, faults int, why string) {
	if token == "" {
		return "", 0, ""
	}
	b, err := os.ReadFile(restartNote(token))
	if err != nil {
		return "", 0, ""
	}
	_ = os.Remove(restartNote(token))
	run, why, _ = strings.Cut(strings.TrimSpace(string(b)), "\n")
	run, count, _ := strings.Cut(run, " ")
	faults, _ = strconv.Atoi(count)
	return run, faults, why
}

// resume gives the scope the run state of the one that ended for a fault, or
// leaves it stopped after faultsMost of them in a row, and has it say so. Called
// before the setup is restored and before the first capture: a decoded stream of the
// setup runs the scope again, which stopped it as it streamed, and is refused after
// faultsMost. The func it gives is called with the setup restored: with a bus
// trigger on, the likeliest setting of a setup the scope cannot capture at (its FPGA
// image, its sampled records), faultsMost faults switch that off and leave the run
// state as it was.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func resume(env *Env, w *tokenWriter) (restored func()) {
	restored = func() {}
	run, faults, why := takeNote(w.path)
	if run == "" || env.Model == nil {
		return restored
	}
	faults++
	env.Logf("start: again after a fault (%s), %d in a row; the scope was %s", why, faults, run)
	switch {
	case faults >= faultsMost:
		env.Model.SetRunning(false)
		if env.UI != nil {
			env.UI.RefuseStream(noticeGaveUp)
		}
		restored = func() {
			if env.UI != nil {
				env.UI.RefuseStream("")
			}
			if faults == faultsMost && w.trigOffAfterFaults(env) {
				goOn(env.Model, run)
			}
		}
	case run == noteStopped:
		env.Model.SetRunning(false)
	case run == noteSingle:
		restored = env.Model.SetSingle
	}
	w.mu.Lock()
	w.restarted, w.faults = time.Now(), faults
	w.mu.Unlock()
	return restored
}

// goOn gives m the run state of a note.
// TRLC-LINKS: REQ-DSO-295
func goOn(m *instrument.Model, run string) {
	switch run {
	case noteRunning:
		m.SetRunning(true)
	case noteSingle:
		m.SetSingle()
	}
}

// trigOffAfterFaults switches the bus trigger off, and says whether it was on.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295, REQ-DSO-304
func (w *tokenWriter) trigOffAfterFaults(env *Env) bool {
	if env.Model.State().SerialMode == 0 {
		return false
	}
	env.Logf("start: the bus trigger is switched off, the captures failed with it on")
	env.Model.SetSerialMode(0)
	w.mu.Lock()
	w.trigOff = true
	w.mu.Unlock()
	return true
}

// untilFailed is ctx, ended with the first error the board or the other gives.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func untilFailed(ctx context.Context, board, other <-chan error) (context.Context, func()) {
	run, cancel := context.WithCancelCause(ctx)
	faults.Keeper{}.Go("the wait for the board", func() {
		var err error
		select {
		case err = <-board:
		case err = <-other:
		case <-run.Done():
			return
		}
		cancel(fmt.Errorf("%w: %w", errCapturesStopped, err))
	})
	return run, func() { cancel(nil) }
}

// ended says why the scope ends, leaves the note when the scope ends for a fault of its captures, and
// is the error it ends with: the board's; nil when it was asked to end.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func (w *tokenWriter) ended(ctx context.Context) error {
	err := context.Cause(ctx)
	w.logf("stop: %v", err)
	failed := errors.Is(err, errCapturesStopped)
	if w.path == "" || w.h.snap == nil {
		if failed {
			return err
		}
		return nil
	}
	st := w.h.snap()
	w.mu.Lock()
	faults, hangs := w.faults, w.withheld // stopped too, as a decoded stream leaves the scope
	w.mu.Unlock()
	if !failed {
		if !st.CaptureFault && !hangs && (w.h.wedged == nil || !w.h.wedged()) {
			return nil
		}
		err = errCapturesStopped
	}
	if e := leaveNote(w.path, st, faults, err); e != nil {
		w.logf("health: the restart's note: %v", e)
	}
	if failed {
		return err
	}
	return nil
}
