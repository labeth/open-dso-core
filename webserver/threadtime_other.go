// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

//go:build !linux

package webserver

import "time"

// started is when the program began.
var started = time.Now()

// threadTime is the time gone: no thread's processor time is known here.
// TRLC-LINKS: REQ-DSO-163
func threadTime() time.Duration { return time.Since(started) }
