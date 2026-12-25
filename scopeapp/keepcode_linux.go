// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"bufio"
	"bytes"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The program's code lies in its file, and a kernel short of memory drops what
// has not run for a while. The scope's file is on its USB disk: while that
// writes (a setting, the log), a page of it can take seconds to come back, and
// with one core everything the program does waits, the health token's writer
// too. So a scope with little memory keeps all of its program in memory.

const (
	// keepStep is how much is locked at a time: the program goes on between.
	keepStep = 256 << 10
	keepRest = 2 * time.Millisecond
)

// programExtent is how much of file exe, from its start, a /proc/self/maps has
// mapped: the code and data, not what a debugger would read after them.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func programExtent(maps []byte, exe string) (n int64) {
	for sc := bufio.NewScanner(bytes.NewReader(maps)); sc.Scan(); {
		f := strings.Fields(sc.Text())
		if len(f) < 6 || strings.Join(f[5:], " ") != exe {
			continue
		}
		lo, hi, _ := strings.Cut(f[0], "-")
		a, err1 := strconv.ParseInt(lo, 16, 64)
		b, err2 := strconv.ParseInt(hi, 16, 64)
		from, err3 := strconv.ParseInt(f[2], 16, 64)
		if err1 == nil && err2 == nil && err3 == nil {
			n = max(n, from+b-a)
		}
	}
	return n
}

// keepProgram reads the program into memory and has it stay there until stop;
// it says in the log how much stays. The file's pages are held once for every
// process that runs it (the acquisition worker too), and none is copied: what a
// process has written of its data is its own memory, which is not dropped.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func keepProgram(stop <-chan struct{}, logf func(string, ...any)) {
	b, err := mapProgram()
	if err != nil {
		logf("memory: the program may be dropped from memory: %v", err)
		return
	}
	defer func() { _ = syscall.Munmap(b) }() // it was mapped
	kept, err := keepPages(b, stop, syscall.Mlock)
	if err != nil {
		logf("memory: %.1f of the program's %.1f MB stay in memory, the rest may be dropped: %v", mb(kept), mb(len(b)), err)
	} else {
		logf("memory: the program's %.1f MB stay in memory", mb(kept))
	}
	<-stop
}

// mapProgram maps the program's file, as much of it as is in use.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func mapProgram() ([]byte, error) {
	maps, err := os.ReadFile("/proc/self/maps")
	if err != nil {
		return nil, err
	}
	exe, err := os.Readlink("/proc/self/exe")
	if err != nil {
		return nil, err
	}
	f, err := os.Open("/proc/self/exe")
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() // read-only
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return syscall.Mmap(int(f.Fd()), 0, int(min(programExtent(maps, exe), fi.Size())), syscall.PROT_READ, syscall.MAP_SHARED)
}

// mb is n bytes in MB.
// TRLC-LINKS: REQ-DSO-295
func mb(n int) float64 { return float64(n) / (1 << 20) }

// keepPages locks b a step at a time, and is how much it locked.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func keepPages(b []byte, stop <-chan struct{}, lock func([]byte) error) (kept int, err error) {
	for kept < len(b) {
		step := b[kept:min(kept+keepStep, len(b))]
		_ = syscall.Madvise(step, syscall.MADV_WILLNEED) // read in one go, where the lock reads page by page
		if err := lock(step); err != nil {
			return kept, err
		}
		kept += len(step)
		select {
		case <-stop:
			return kept, nil
		case <-time.After(keepRest):
		}
	}
	return kept, nil
}
