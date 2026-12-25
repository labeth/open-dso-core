// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"syscall"
	"time"
	"unsafe"
)

// clockThreadCPU is Linux's CLOCK_THREAD_CPUTIME_ID.
const clockThreadCPU = 3

// threadTime is the processor time the calling thread has used.
// TRLC-LINKS: REQ-DSO-163
func threadTime() time.Duration {
	var ts syscall.Timespec
	if _, _, no := syscall.RawSyscall(syscall.SYS_CLOCK_GETTIME, clockThreadCPU, uintptr(unsafe.Pointer(&ts)), 0); no != 0 { //nolint:gosec // G103: the call fills ts
		return 0
	}
	return time.Duration(ts.Nano())
}
