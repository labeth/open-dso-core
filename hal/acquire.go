package hal

import (
	"context"
	"time"
)

// Request is what the user asked for, in instrument terms.
type Request struct {
	Channels    []int
	TimePerDivS float64
	DelayS      float64 // horizontal position: the screen centre's time after the trigger
	Depth       int     // samples per channel; 0: auto
	Mode        AcqMode
	PrecisionHz float64 // with HighRes: samples of the board's own precision words at this rate, whatever the timebase; 0: a filter over the record
	// Peaks, with RollMode: the roll view is wanted as each interval's extremes
	// (peak detect); a board that has only samples to roll plans those, and its
	// plan's Content says so.
	Peaks       bool
	PretrigFrac float64 // fraction of the record before the trigger
	// PretrigRoom is acquired samples the record holds before the trigger
	// beyond PretrigFrac's share (bounded by the record): room for a
	// trigger point placed back in software, such as a protocol match's
	// start the hardware fires at the end of.
	PretrigRoom int
	Segments    int // 0 or 1: one record
	Need        []Feature
	// ScreenSamples, when not 0, is all a reader of the record reads: about
	// that many samples a screen (a bus search's quick look). A board whose
	// record is deeper than that may record fewer, decimated further, so
	// the record is captured and read sooner; one that does not keeps its
	// record. 0: the board's record.
	ScreenSamples int
	// Trigger is the trigger committed with this plan: the owner plans
	// before it programs it, and a board whose plan depends on what the
	// trigger reads must not ask another's. nil: the plan is not (yet)
	// being committed. The plan does not keep it.
	Trigger *TriggerSpec
}

// Feature names a core consumer and the content it accepts, so the engine
// refuses it with the reason instead of feeding it the wrong kind.
type Feature struct {
	Name     string     // "eye", "superres", "measure", ...
	Accepts  ContentSet // content kinds it is correct on
	MinDepth int        // samples per channel below which it refuses
}

// AcqMode is the acquisition mode.
type AcqMode int

// The acquisition modes.
const (
	Normal AcqMode = iota
	PeakDetect
	Average
	HighRes
	RollMode
	Stream // gap-free; needs a Streamer
)

// Plan is what the board will do for a Request, in portable terms.
type Plan struct {
	Request    Request // what the plan was made for: Configure stages its channels and delay
	Mode       AcqMode
	Content    ContentSet // what Readout can deliver from records of this plan
	SampleS    float64    // acquisition sample interval
	Depth      int        // acquired samples per channel
	AcqDecim   int        // hardware decimation before storage; 1 = full rate
	Pick       bool       // decimate by picking one sample per bucket, not by filtering
	Segments   int
	WinSamples int // acquired samples spanning the screen's divisions
	// IndexStep is the samples between the places this plan's trigger index
	// can name, 0 for Profile.TriggerIndex's: a mode of twice the rate has
	// twice the samples in a record word.
	IndexStep int
	Precision PrecisionSpec
	Note      string // why the plan differs from the request, for the user
	// Instead is why the plan is not the way of capture asked for, which the board
	// cannot run now (no memory for its stream) but may again later: the user is
	// told, and the planner asked again while this one runs. nil: it is.
	Instead *Refusal
}

// PrecisionSpec is a finer conditioned word stream the board computes beside
// its codes (the SDS1000CML+'s Q8.8 precision filter on decimated records).
// The zero value is none.
type PrecisionSpec struct {
	RateHz     float64 // output rate of the precision words
	Guard      int     // boundary samples the filter cannot condition
	PassbandHz float64
}

// Planner turns requests into plans. A feature in Request.Need the plan
// cannot serve is a *Refusal.
type Planner interface {
	Plan(r Request) (Plan, error) // ANY: pure, no hardware access
}

// Acquirer runs acquisitions into the board's record memory.
type Acquirer interface {
	// Configure stages plan p; the trigger is staged only by Trigger.Program.
	// What is staged stays staged across arms: a plain re-arm commits it
	// again without another Configure, and a Configure of the plan already
	// staged changes nothing (the next Arm is no commit arm for it), so an
	// owner may configure at every pass or only on a change. COMMIT.
	Configure(p Plan) error
	// Arm commits the staged FrontEnd, Plan and Trigger to the hardware, in
	// that order, and starts an acquisition. The board tells the two kinds
	// of arm apart from its own state: a commit arm (something staged differs
	// from what is applied, or the first arm after Stop or bring-up) runs
	// whatever a settings change needs (a start delay, a pending converter
	// calibration); the plain per-frame re-arm does not. OWNER.
	Arm() error
	// Wait blocks until a record is ready (nil), the timeout passes
	// (ErrTimeout) or ctx ends. A ready record is already halted and valid:
	// a board whose hardware needs a stop request before readout makes it
	// inside Wait, so Readout may run as soon as Wait returns. A zero
	// timeout polls once, so an owner can serve its commit points and
	// AUTO's forced trigger between polls; on ErrTimeout the Status still
	// says whether the hardware has triggered (a triggered record only
	// fills its post-trigger part, which AUTO must not force). OWNER.
	Wait(ctx context.Context, timeout time.Duration) (Status, error)
	Force() error // OWNER: the AUTO sweep's forced trigger
	// Stop is the user's STOP: no further acquisition until the next Arm,
	// which the board treats as a commit arm. A stored record stays
	// readable. OWNER.
	Stop() error
	State() AcqState // ANY
}

// FaultNoter is an Acquirer that captures on without a part of the scope that
// does not answer, on what it has.
type FaultNoter interface {
	// TakeFault is what the user is to be told of such a part, once; nil when
	// there is nothing new. The front end's settings are then those it has
	// (FrontEnd.Get), whatever was asked for. OWNER.
	TakeFault() error
}

// RateNoter is an Acquirer that says what holds a record of one channel at
// the rate of more: the board combines its converters on a channel shown
// alone, unless something else needs them.
type RateNoter interface {
	// RateNote is what holds the staged plan and trigger back, in a word or
	// two ("bus trigger"); "" when nothing does. OWNER.
	RateNote() string
}

// PeakNoter is an Acquirer whose trigger in peak detect does not see all that its
// records show.
type PeakNoter interface {
	// PeakNote is what the user is to know of it, a sentence without its stop
	// ("short glitches are drawn but do not trigger"); "" when the trigger
	// sees it all, and for a plan of no extremes. It may be known only once
	// a capture is armed. OWNER.
	PeakNote() string
}

// SettledArmer is an Acquirer whose input takes a while to settle after a relay,
// a gain or an offset moved. Arm does not wait for it, so that the picture
// follows a knob: a record that holds samples of the settling says so
// (Status.Unsettled) and is only drawn. A capture that is kept (a SINGLE's, a
// STOP's) is armed with ArmSettled.
type SettledArmer interface {
	// ArmSettled is Arm once the input has settled after what it writes. OWNER.
	ArmSettled() error
}

// AutoWaiter is an Acquirer whose hardware does not sweep AUTO itself:
// the owner forces a capture armed in AUTO that has not triggered once
// AutoWait has passed since its arm (Force between the polls of Wait).
// An Acquirer without it sweeps AUTO from the trigger's Sweep.
type AutoWaiter interface {
	// AutoWait is how long a capture armed with the staged plan and
	// trigger waits for a trigger before AUTO forces it. OWNER.
	AutoWait() time.Duration
}

// AcqState is where the acquisition is.
type AcqState int

// The acquisition states.
const (
	Idle    AcqState = iota // nothing armed; a stored record may be read
	Armed                   // waiting for a trigger
	Ready                   // a record is halted and may be read
	Reading                 // Readout is running
)
