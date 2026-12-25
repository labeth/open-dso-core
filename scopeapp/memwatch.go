// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"bufio"
	"bytes"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// The memory watch. Go's soft limit bounds what the collector lets the heap
// grow to; it knows nothing of what the kernel has left, and an allocation the
// kernel refuses ends the process. So the free memory is read twice a second:
// under memLow the garbage goes back to the kernel at once, and until it is
// over memEnough again the web server refuses what can wait.
const (
	memEvery  = 500 * time.Millisecond
	memLow    = 8 << 20
	memEnough = 12 << 20
	// memRest is the least time between two collections of the watch: one
	// takes a good part of a second of the scope's core.
	memRest = 3 * time.Second
)

// memWatch is the watch's state.
type memWatch struct {
	free   func() (uint64, bool) // the kernel's free memory; false: not known
	giveUp func()                // hands the garbage back to the kernel
	low    atomic.Bool
	last   time.Time // of the newest giveUp
}

// newMemWatch is a watch of this computer's memory.
// TRLC-LINKS: REQ-DSO-295
func newMemWatch() *memWatch {
	return &memWatch{free: kernelFree, giveUp: debug.FreeOSMemory}
}

// Short reports the scope short of memory. ANY.
// TRLC-LINKS: REQ-DSO-295
func (m *memWatch) Short() bool { return m.low.Load() }

// look reads the free memory once, at now.
// TRLC-LINKS: REQ-DSO-295
func (m *memWatch) look(now time.Time) {
	free, ok := m.free()
	switch {
	case !ok || free >= memEnough:
		m.low.Store(false)
	case free < memLow:
		m.low.Store(true)
	}
	if m.low.Load() && now.Sub(m.last) >= memRest {
		m.giveUp()
		m.last = now
	}
}

// Run looks every memEvery until stop.
// TRLC-LINKS: REQ-DSO-295
func (m *memWatch) Run(stop <-chan struct{}) {
	t := time.NewTicker(memEvery)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case now := <-t.C:
			m.look(now)
		}
	}
}

// kernelFree is what this computer's kernel has left (memFree of
// /proc/meminfo).
// TRLC-LINKS: REQ-DSO-295
func kernelFree() (uint64, bool) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, false
	}
	return memFree(b)
}

// memFree is the memory of a meminfo that can be had at once: what is free,
// and the page cache of files nobody has mapped, which a saved file leaves
// behind. The mapped pages are the programs' own code and the shared ones have
// no file to go back to: neither counts. A field that is missing is 0.
// TRLC-LINKS: REQ-DSO-295
func memFree(b []byte) (uint64, bool) {
	kb := map[string]uint64{}
	for sc := bufio.NewScanner(bytes.NewReader(b)); sc.Scan(); {
		k, v, _ := strings.Cut(sc.Text(), ":")
		if n, err := strconv.ParseUint(strings.TrimSpace(strings.TrimSuffix(v, "kB")), 10, 64); err == nil {
			kb[k] = n
		}
	}
	free, ok := kb["MemFree"]
	if cache, held := kb["Cached"], kb["Mapped"]+kb["Shmem"]; cache > held {
		free += cache - held
	}
	return free << 10, ok
}

// diskFaults is how many pages of its memory the program has waited for the
// disk for so far: a kernel short of memory drops the program's own code, which
// lies in its file, and reads it back when it runs next.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func diskFaults() uint64 {
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) != nil {
		return 0
	}
	return uint64(max(u.Majflt, 0)) //nolint:gosec // G115: not negative
}
