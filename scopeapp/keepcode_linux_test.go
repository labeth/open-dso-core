// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal/halfake"
)

// All of the program stays in memory, step after step without a gap, and what
// the system does not lock is told.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func TestTheWholeProgramStaysInMemory(t *testing.T) {
	b, err := mapProgram()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = syscall.Munmap(b) }()
	if len(b) < 1<<20 || string(b[:4]) != "\x7fELF" {
		t.Fatalf("%d bytes of the program are mapped", len(b))
	}
	next := 0
	kept, err := keepPages(b, nil, func(p []byte) error {
		if &p[0] != &b[next] {
			t.Errorf("a gap at %d", next)
		}
		next += len(p)
		return nil
	})
	if err != nil || kept != len(b) || next != len(b) {
		t.Errorf("%d of %d kept: %v", kept, len(b), err)
	}
	calls := 0
	kept, err = keepPages(b, nil, func([]byte) error {
		if calls++; calls > 2 {
			return errors.New("no more")
		}
		return nil
	})
	if err == nil || kept != 2*keepStep {
		t.Errorf("refused after two steps: %d, %v", kept, err)
	}
}

// What is mapped of the program counts, and only that: not its debug data nor
// another file.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func TestTheProgramIsWhatIsMappedOfIt(t *testing.T) {
	maps := strings.Join([]string{
		"00010000-008ac000 r-xp 00000000 08:01 7  /usb/slots/B/app",
		"008b0000-012a9000 r--p 008a0000 08:01 7  /usb/slots/B/app",
		"012b0000-014d4000 rw-p 012a0000 08:01 7  /usb/slots/B/app",
		"014d4000-03519000 rw-p 00000000 00:00 0 ",
		"b6f00000-b6f20000 r-xp 09000000 08:01 9  /lib/ld.so",
	}, "\n")
	if n := programExtent([]byte(maps), "/usb/slots/B/app"); n != 0x14c4000 {
		t.Errorf("%#x bytes", n)
	}
}

// A scope with little memory locks its program as it runs, and says so.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func TestAScopeWithLittleMemoryKeepsItsProgram(t *testing.T) {
	defer debug.SetMemoryLimit(debug.SetMemoryLimit(-1))
	said := make(chan string, 1)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, halfake.New(halfake.Config{Channels: 2}), Options{
			Product: "test", Defaults: defaults, MemoryLimit: 1 << 30,
			Logf: func(format string, a ...any) {
				if s := fmt.Sprintf(format, a...); strings.HasPrefix(s, "memory: ") {
					select {
					case said <- s:
					default:
					}
				}
			},
		})
	}()
	select {
	case s := <-said:
		if strings.Contains(s, "may be dropped") { // this system lets a user lock less than the program
			var most syscall.Rlimit
			if err := syscall.Getrlimit(8, &most); err != nil || most.Cur > 64<<20 { // RLIMIT_MEMLOCK
				t.Errorf("said %q with %d bytes allowed", s, most.Cur)
			}
			t.Log(s)
		} else if !strings.Contains(s, "MB stay in memory") {
			t.Errorf("said %q", s)
		}
	case <-time.After(60 * time.Second):
		t.Error("the program is not kept in memory")
	}
	cancel()
	if err := <-done; err != nil {
		t.Error(err)
	}
}
