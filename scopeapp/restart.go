// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/instrument"
)

// The scope's words on itself (instrument.Stats.Notice).
const (
	noticeFailing = "No new captures: the capture hardware does not answer"
	noticeStands  = "No new captures: the scope is held up"
	noticeRestart = "The scope restarted: its captures had stopped"
	// noticeRestartFor is how long the restart is told after the start.
	noticeRestartFor = 20 * time.Second
)

// The times of a capture that does not come. The notice comes after
// noticeAfter of failures, or a stand of the loop for standsAfter; its long work
// but a read, which beats with every piece, has worksAfter and its own
// indicator till then. After failMost of failures the
// scope is not healthy: only a new process brings the board up again.
const (
	noticeAfter = 1500 * time.Millisecond
	standsAfter = 2 * time.Second
	worksAfter  = 4 * time.Second
	failMost    = 5 * time.Second
)

// errCapturesStopped ends a scope the supervisor stops while captures fail.
var errCapturesStopped = errors.New("captures failed")

// restartNote is the run state a scope that ends for a fault leaves to the
// next one, beside the health token: in memory, so that it needs no disk and a
// power cycle forgets it.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func restartNote(token string) string { return token + ".restart" }

// The run states a note tells.
const (
	noteRunning = "running"
	noteStopped = "stopped"
	noteSingle  = "single"
)

// leaveNote writes the note of a scope that ends with st for cause.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func leaveNote(token string, st instrument.Stats, cause error) error {
	run := noteStopped
	switch {
	case st.Running && st.Single:
		run = noteSingle
	case st.Running:
		run = noteRunning
	}
	return os.WriteFile(restartNote(token), fmt.Appendf(nil, "%s\n%v\n", run, cause), 0o600)
}

// takeNote is the note the last scope left, once: its run state and why it
// ended. "" without one.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func takeNote(token string) (run, why string) {
	if token == "" {
		return "", ""
	}
	b, err := os.ReadFile(restartNote(token))
	if err != nil {
		return "", ""
	}
	_ = os.Remove(restartNote(token))
	run, why, _ = strings.Cut(strings.TrimSpace(string(b)), "\n")
	return run, why
}

// resume gives the scope the run state of the one that ended for a fault, and
// has it say so. Called with the setup restored, before the first capture.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func resume(env *Env, w *tokenWriter) {
	run, why := takeNote(w.path)
	if run == "" || env.Model == nil {
		return
	}
	env.Logf("start: again after a fault (%s); the scope was %s", why, run)
	switch run {
	case noteStopped:
		env.Model.SetRunning(false)
	case noteSingle:
		env.Model.SetSingle()
	}
	w.mu.Lock()
	w.restarted = time.Now()
	w.mu.Unlock()
}

// untilFailed is ctx, ended with the board's error once failed gives one.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func untilFailed(ctx context.Context, failed <-chan error) (context.Context, func()) {
	run, cancel := context.WithCancelCause(ctx)
	if failed != nil {
		go func() {
			select {
			case err := <-failed:
				cancel(fmt.Errorf("%w: %w", errCapturesStopped, err))
			case <-run.Done():
			}
		}()
	}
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
	if !failed {
		if !st.CaptureFault && (w.h.wedged == nil || !w.h.wedged()) {
			return nil
		}
		err = errCapturesStopped
	}
	if e := leaveNote(w.path, st, err); e != nil {
		w.logf("health: the restart's note: %v", e)
	}
	if failed {
		return err
	}
	return nil
}
