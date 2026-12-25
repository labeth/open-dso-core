// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

//go:build !linux

package scopeapp

import "time"

// diskFaults is 0: only a scope's own system counts them.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func diskFaults() uint64 { return 0 }

// cpuTime is 0: only a scope's own system counts it.
// TRLC-LINKS: REQ-DSO-294
func cpuTime() time.Duration { return 0 }
