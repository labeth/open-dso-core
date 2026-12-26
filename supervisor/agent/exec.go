// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERVISOR-AGENT

package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/labeth/open-dso-core/supervisor/slots"
)

// maxOutput is the most of a command's output or of a log a reply carries.
// The agent shares the instrument's little memory with the app, and a reply
// is in it several times over as it is encoded; a longer file is read in
// pieces (the get RPC).
const maxOutput = 256 << 10

// outputWait is how long a command's output is waited for after its end.
const outputWait = 2 * time.Second

// tailBuffer keeps the last maxOutput bytes written to it, in twice that.
type tailBuffer struct {
	buf []byte
	cut int64 // bytes let go
}

// Write takes p; it never fails.
// TRLC-LINKS: REQ-DSO-115
func (b *tailBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if over := n - maxOutput; over > 0 {
		b.cut += int64(over)
		p = p[over:]
	}
	if len(b.buf)+len(p) > 2*maxOutput {
		b.trim(maxOutput - len(p))
	}
	b.buf = append(b.buf, p...)
	return n, nil
}

// trim keeps the last n bytes.
// TRLC-LINKS: REQ-DSO-115
func (b *tailBuffer) trim(n int) {
	if over := len(b.buf) - n; over > 0 {
		b.cut += int64(over)
		b.buf = b.buf[:copy(b.buf, b.buf[over:])]
	}
}

// Bytes is what was kept, headed by a line saying what was not.
// TRLC-LINKS: REQ-DSO-115
func (b *tailBuffer) Bytes() []byte {
	b.trim(maxOutput)
	if b.cut == 0 {
		return b.buf
	}
	return append(fmt.Appendf(nil, "[the first %d bytes are left out: read a long file with get]\n", b.cut), b.buf...)
}

// runArgv runs a command with a timeout, capturing combined output. It never
// runs on the bus; it is a plain userspace exec for remote orchestration.
// TRLC-LINKS: REQ-DSO-115
func runArgv(argv []string, dir string, timeout time.Duration) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // running the operator's command is the exec RPC's purpose
	cmd.Dir = dir
	var buf tailBuffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	// A child left in the background holds the output open: it is not waited
	// for longer than this once the command has ended or its time is up.
	cmd.WaitDelay = outputWait
	err := cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil // the command itself ended well
	}
	code := 0
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return buf.Bytes(), code, context.DeadlineExceeded
	}
	return buf.Bytes(), code, err
}

// RunShell runs a script through /bin/sh -c (busybox ash on the device),
// with a timeout, capturing combined output.
// TRLC-LINKS: REQ-DSO-115
func RunShell(script string, timeout time.Duration) ([]byte, error) {
	out, _, err := runArgv([]string{"/bin/sh", "-c", script}, "", timeout)
	return out, err
}

// tailFile returns the last n bytes of a file, maxOutput at most.
// TRLC-LINKS: REQ-DSO-115
func tailFile(path string, n int) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // the logs RPC reads the file the operator names, like its exec RPC could
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() // read-only: a close error loses nothing
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	n = min(n, maxOutput)
	off := int64(0)
	if fi.Size() > int64(n) {
		off = fi.Size() - int64(n)
	}
	// One read into a buffer of the tail's size: io.ReadAll grows from 512
	// bytes, copying the tail over and over.
	buf := make([]byte, fi.Size()-off)
	m, err := f.ReadAt(buf, off)
	if errors.Is(err, io.EOF) {
		err = nil // the file shrank since the stat
	}
	return buf[:m], err
}

// copyExecFile copies src to dst (0755) atomically and returns dst's sha256.
// TRLC-LINKS: REQ-DSO-119
func copyExecFile(src, dst string) (string, error) { return slots.CopyExecutable(src, dst) }
