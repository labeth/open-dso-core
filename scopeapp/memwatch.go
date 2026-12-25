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
	"time"

	"github.com/labeth/open-dso-core/sample"
)

// The memory watch. Go's soft limit bounds what the collector lets the heap
// grow to; it knows nothing of what the kernel has left, and an allocation the
// kernel refuses ends the process. So the free memory is read twice a second:
// under memLow the garbage goes back to the kernel at once, and where that does
// not help, the web server refuses what can wait until it is over memEnough.
const (
	memEvery  = 500 * time.Millisecond
	memLow    = 8 << 20
	memEnough = 12 << 20
	// memRest is the least time between two collections of the watch: one
	// takes a good part of a second of the scope's core.
	memRest = 3 * time.Second
	// leanRest is how long after the last collection the scope keeps less
	// memory: what it gave up would be asked for again at once.
	leanRest = 30 * time.Second
)

// memWatch is the watch's state.
type memWatch struct {
	free   func() (uint64, bool) // the kernel's free memory; false: not known
	giveUp func()                // hands the garbage back to the kernel
	lean   func(on bool)         // has the scope keep less memory; nil: nothing to give
	low    atomic.Bool
	last   time.Time // of the newest giveUp
}

// newMemWatch is a watch of this computer's memory; records, the long records'
// memory (nil: none), gives some up when it runs low.
// TRLC-LINKS: REQ-DSO-295
func newMemWatch(records *sample.Slots) *memWatch {
	m := &memWatch{free: kernelFree, giveUp: debug.FreeOSMemory}
	if records != nil {
		m.lean = records.Lean
	}
	return m
}

// Short reports the scope short of memory. ANY.
// TRLC-LINKS: REQ-DSO-295
func (m *memWatch) Short() bool { return m.low.Load() }

// look reads the free memory once, at now.
// TRLC-LINKS: REQ-DSO-295
func (m *memWatch) look(now time.Time) {
	free, ok := m.free()
	if ok && now.Sub(m.last) >= memRest && (free < memLow || m.low.Load() && free < memEnough) {
		if m.lean != nil {
			m.lean(true)
		}
		m.giveUp() // first: garbage is no reason to refuse anything
		m.last = now
		free, ok = m.free()
	}
	switch {
	case !ok || free >= memEnough:
		m.low.Store(false)
		if m.lean != nil && now.Sub(m.last) >= leanRest {
			m.lean(false)
		}
	case free < memLow:
		m.low.Store(true)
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
