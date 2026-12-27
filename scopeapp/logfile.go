// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/labeth/open-dso-core/faults"
)

const (
	// LogMost is how long a scope's log grows before it starts anew; the one
	// before it is kept beside it, so the disk holds twice this at most.
	LogMost = 4 << 20
	// logRoom is the text that waits for a slow disk; what comes beyond it is
	// dropped and counted.
	logRoom = 64 << 10
)

// Log writes a scope's log lines from a goroutine of its own: who logs never
// waits for the disk. ANY.
type Log struct {
	out   io.Writer
	path  string // of the file out appends to; "": not one this may shorten
	most  int64
	wake  chan struct{}
	mu    sync.Mutex
	wait  []byte
	lost  int
	busy  bool // the goroutine writes what it took
	spare []byte
}

// NewLog is a log on out, one of this process's open files, shortened at most
// bytes when it is a file that is appended to; most 0: never, for a process that
// writes to another's log.
// TRLC-LINKS: REQ-DSO-295
func NewLog(out *os.File, most int64) *Log {
	l := newLog(out, most)
	if most > 0 {
		l.path = appended(out)
	}
	faults.Keeper{}.Go("the log", func() { faults.Keeper{}.Again("the log", nil, l.run) }) // its own faults go to the standard error
	return l
}

// newLog is a log on out that nothing writes yet.
// TRLC-LINKS: REQ-DSO-295
func newLog(out io.Writer, most int64) *Log {
	return &Log{out: out, most: most, wake: make(chan struct{}, 1)}
}

// appended is the path of the regular file out appends to, "" for any other:
// one written at an offset would keep its length when it is emptied.
// TRLC-LINKS: REQ-DSO-295
func appended(out *os.File) string {
	fd := strconv.FormatUint(uint64(out.Fd()), 10)
	fi, err := out.Stat()
	info, ierr := os.ReadFile("/proc/self/fdinfo/" + fd) //nolint:gosec // G304: this process's own descriptor
	if err != nil || ierr != nil || !fi.Mode().IsRegular() {
		return ""
	}
	_, flags, _ := strings.Cut(string(info), "flags:")
	bits, err := strconv.ParseInt(strings.TrimSpace(strings.SplitN(flags, "\n", 2)[0]), 8, 64)
	if err != nil || bits&int64(os.O_APPEND) == 0 {
		return ""
	}
	path, err := os.Readlink("/proc/self/fd/" + fd)
	if err != nil {
		return ""
	}
	return path
}

// Printf adds a line, or drops it when the disk has been slow for long.
// TRLC-LINKS: REQ-DSO-295
func (l *Log) Printf(format string, a ...any) { l.add(logRoom, format, a...) }

// Must adds a line however many wait: why the program ends, its last.
// TRLC-LINKS: REQ-DSO-295
func (l *Log) Must(format string, a ...any) { l.add(math.MaxInt, format, a...) }

// add adds a line while less than room waits.
// TRLC-LINKS: REQ-DSO-295
func (l *Log) add(room int, format string, a ...any) {
	l.mu.Lock()
	if len(l.wait) < room {
		l.wait = append(fmt.Appendf(l.wait, format, a...), '\n')
	} else {
		l.lost++
	}
	l.mu.Unlock()
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// run writes the lines as they come.
// TRLC-LINKS: REQ-DSO-295
func (l *Log) run() {
	for range l.wake {
		for l.write() {
		}
	}
}

// write writes what waits; false when nothing did.
// TRLC-LINKS: REQ-DSO-295
func (l *Log) write() bool {
	l.mu.Lock()
	b, lost := l.wait, l.lost
	if len(b) == 0 {
		l.mu.Unlock()
		return false
	}
	l.wait, l.spare, l.lost, l.busy = l.spare[:0], nil, 0, true
	l.mu.Unlock()
	defer func() { // after a fault too: Flush would wait for a write that has ended
		l.mu.Lock()
		l.spare, l.busy = b, false
		l.mu.Unlock()
	}()
	if lost > 0 {
		b = fmt.Appendf(b, "log: %d lines dropped here: the disk is slow\n", lost)
	}
	_, _ = l.out.Write(b) // a full or missing disk: the scope goes on without its log
	if l.path != "" {
		_ = shortenLog(l.path, l.most)
	}
	return true
}

// Flush waits, most at most, until all that was logged is written: before the
// process ends.
// TRLC-LINKS: REQ-DSO-295
func (l *Log) Flush(most time.Duration) {
	for end := time.Now().Add(most); time.Now().Before(end); time.Sleep(time.Millisecond) {
		l.mu.Lock()
		done := len(l.wait) == 0 && !l.busy
		l.mu.Unlock()
		if done {
			return
		}
	}
}

// shortenLog moves the log at path to path.1 and empties it once it is longer
// than most. It is copied, not renamed: the agent that started the scope has
// the file open too and appends to what is left.
// TRLC-LINKS: REQ-DSO-295
func shortenLog(path string, most int64) error {
	at, err := os.Stat(path)
	if err != nil || at.Size() <= most {
		return err
	}
	src, err := os.Open(path) //nolint:gosec // G304: this process's own log
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }() // read-only
	if at.Size() > 2*most {            // an old log of any length: its end
		if _, err := src.Seek(-most, io.SeekEnd); err != nil {
			return err
		}
	}
	dst, err := os.Create(path + ".1") //nolint:gosec // G304: beside it
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if terr := os.Truncate(path, 0); err == nil { // also when no copy could be kept: the disk is not filled
		err = terr
	}
	return err
}
