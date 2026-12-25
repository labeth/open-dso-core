// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"syscall"
	"time"
)

// diskFaults is how many pages of its memory the program has waited for the
// disk for so far: a kernel short of memory drops the program's own code, which
// lies in its file, and reads it back when it runs next.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func diskFaults() uint64 {
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) != nil {
		return 0
	}
	return uint64(max(u.Majflt, 0))
}

// cpuTime is how long this program has run on the core so far.
// TRLC-LINKS: REQ-DSO-294
func cpuTime() time.Duration {
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) != nil {
		return 0
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}
