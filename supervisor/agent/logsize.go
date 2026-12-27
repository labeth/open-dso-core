// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERVISOR-AGENT

package agent

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

const (
	// memoryLimit is the agent's soft memory limit: the rest of the
	// instrument's memory is the app's.
	memoryLimit = 16 << 20
	// logMost is how long the log grows while the agent runs; the boot script
	// keeps the same length, but looks only when it starts the agent.
	logMost = 1 << 20
	// logLook is the time between two looks at it.
	logLook = time.Minute
)

// keepLogShort shortens the log the agent and its app write to until Stop.
// TRLC-LINKS: REQ-DSO-115
func (a *Agent) keepLogShort() {
	t := time.NewTicker(logLook)
	defer t.Stop()
	for {
		select {
		case <-a.stopped:
			return
		case <-t.C:
			if err := shortenLog(os.Stdout, filepath.Join(a.cfg.LogDir(), "agent.log")); err != nil {
				a.log.Printf("log: %v", err)
			}
		}
	}
}

// shortenLog moves the log at path to path.1 and empties it once it is over
// logMost, when out writes to it. It is copied, not renamed: the running app
// has the file open, and appends (the boot script opened it so) to what is
// left. What is written between the copy and the emptying is lost. A stick too
// full for the copy gets none: the log is emptied all the same, as that makes
// room, and the error is returned.
// TRLC-LINKS: REQ-DSO-115
func shortenLog(out *os.File, path string) error {
	at, err := os.Stat(path)
	if err != nil || at.Size() <= logMost {
		return nil // no log there: nothing grows
	}
	if fi, err := out.Stat(); err != nil || !os.SameFile(fi, at) {
		return nil // a log somebody else keeps
	}
	src, err := os.Open(path) //nolint:gosec // G304: the agent's own log
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }() // read-only
	err = copyLog(path+".1", src)
	if err != nil {
		_ = os.Remove(path + ".1") // a part of a log is of no use, and takes room
	}
	return errors.Join(err, os.Truncate(path, 0))
}

// TRLC-LINKS: REQ-DSO-115
func copyLog(path string, src io.Reader) error {
	dst, err := os.Create(path) //nolint:gosec // G304: beside the agent's own log
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	return errors.Join(err, dst.Close())
}
