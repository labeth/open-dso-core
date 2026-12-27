// ENGMODEL-OWNER-UNIT: FU-DSO-STREAMWIRE

package streamwire

import (
	"strconv"
	"time"

	"github.com/labeth/open-dso-core/decodedlines"
)

// State is where a decoded stream stands.
type State int

// The states of a stream.
const (
	Idle      State = iota // no stream
	Streaming              // lines are arriving
	Triggered              // the trigger fired; the record is on the display
	Stopped                // stopped by the operator
	Failed                 // the stream could not start or ended in a fault
	Starting               // the capture is being set up (an image load can take seconds)
)

// String names the state for the display.
// TRLC-LINKS: REQ-DSO-018
func (s State) String() string {
	return [...]string{"IDLE", "STREAM", "TRIG'D", "STOP", "FAIL", "START"}[s]
}

// View is a snapshot of the stream's state and counters: what the display
// and the web page show about it.
type View struct {
	State           State
	Label           string // protocol and settings
	Lines           int    // transcript lines held
	Gone            int    // the older lines dropped for them
	Events, Units   uint64
	Lost            uint64
	Errors          uint64
	Checked         uint64 // what the errors were found among: CheckedAs
	CheckedAs       string // "frames", "words" or "units"
	Health          decodedlines.Health
	UnitsPerSecond  float64
	Elapsed         time.Duration
	Err             string
	Waits           bool   // Failed for what passes by itself (Err): the panel starts the stream again then
	Note            string // while starting: why it takes seconds (an FPGA image to load)
	RecordAvailable bool
	TriggerLine     int // transcript line holding the trigger; -1 unknown
	// Mode says how the stream runs: gap-free from the FPGA's decoded events
	// or from software decode of the continuous stream, or captures with the
	// share of signal time read (the source's DecodedStreamMode).
	Mode string
}

// ErrorsText is the errors against what was seen: "3 of 10 frames", "0"
// without any.
// TRLC-LINKS: REQ-DSO-018
func (v View) ErrorsText() string {
	if v.Errors == 0 || v.Checked == 0 {
		return strconv.FormatUint(v.Errors, 10)
	}
	return strconv.FormatUint(v.Errors, 10) + " of " + strconv.FormatUint(v.Checked, 10) + " " + v.CheckedAs
}
