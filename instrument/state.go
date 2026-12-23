// Package instrument is the instrument state every controller of a scope
// writes and the owner loop commits: the settings in volts and seconds, a
// generation that moves with every change, the run state the acquisition
// reports back, and the requests (a forced trigger, LONG work) that wait
// for the owner. The front panel's UI model, SCPI, the web server and the
// settings file all stage through one Model; only the owner loop reads it
// to program the board (ADR-HAL-INSTRUMENT-STATE).
// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT
package instrument

import (
	"slices"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/prototrig"
)

// State is the instrument's settings.
//
// Run control is Running, Sweep and Single (ADR-RUN-CONTROL): Sweep is the
// trigger mode, AUTO or NORMAL; Single is a single shot armed, which waits
// in that mode and stops the run after its triggered frame. A controller
// that writes Sweep = hal.Single arms a shot (Change keeps that meaning).
//
// Trigger holds every trigger type's configuration and the type that runs
// (ADR-TRIGGER-STATE): the owner programs the running type's stages, the
// others wait as they were left.
type State struct {
	Channels []hal.Channel // at the probe tip
	TimeDivS float64
	DelayS   float64 // the screen centre's time after the trigger
	Depth    int     // samples per channel; 0: chosen by the scope
	Mode     hal.AcqMode
	Averages int // the average's frame count (Mode Average)
	EresLen  int // the high-resolution filter's length (Mode HighRes)
	// Precision is Mode HighRes from the board's precision words (a
	// hardware filter at PrecisionRateHz), not the boxcar of EresLen; the
	// rate is kept whatever the mode, as the user set it (0: the board's).
	Precision       bool
	PrecisionRateHz float64
	ETS             bool
	Trigger         Trigger
	// LevelSet says the trigger level was set: until then a board may keep
	// the level it powered up with (the SDS1000CML+'s boot comparator),
	// which Trigger's level does not name.
	LevelSet bool
	// Qual is the UI model's pulse, slope and video settings: levels as
	// fractions of the source's swing, which the owner places on the swing
	// it learns from the records, for a type whose configuration says so
	// (TrigConfig.Placed).
	Qual    TrigQual
	Sweep   hal.Sweep
	Single  bool
	Running bool
	// SerialMode arms the serial trigger (1) on Serial's bus and match in
	// place of the trigger type; 0: off.
	SerialMode int
	Serial     prototrig.SerialParams
	// ZoneMode arms the zone trigger (ZoneTrigger) on Zones: the running
	// trigger then fires only where the zones say; ZoneOff leaves Zones
	// installed, untested.
	ZoneMode int
	Zones    []Zone
	// Uses is, a channel, what reads it besides the screen, in the words the
	// screen says it with ("bus decode", "measured", "math"), "" for nothing:
	// a channel something reads is captured while it is off (Channel.On says
	// only whether it is shown). The user interface keeps it; it is no
	// setting and is saved nowhere. The trigger's own lines are not in it
	// (engine.StateRequest adds them).
	Uses []string `json:"-"`
	// CaptureGen moves whenever something changes that a capture is made
	// with, a run or a shot started among it, and not when a run is stopped. The model gives it (whatever a writer puts
	// there), every frame carries its capture's (sample.Frame.CaptureGen),
	// and Stats the wanted state's: a frame with another one was captured
	// before the last change. It is no setting: Equal leaves it out.
	CaptureGen uint64 `json:"-"`
}

// Clone is s with its own Channels and trigger stages.
// TRLC-LINKS: REQ-DSO-008
func (s State) Clone() State {
	s.Channels = append([]hal.Channel(nil), s.Channels...)
	s.Trigger = s.Trigger.Clone()
	s.Serial.Bytes = slices.Clone(s.Serial.Bytes)
	s.Serial.Pattern = slices.Clone(s.Serial.Pattern)
	s.Zones = slices.Clone(s.Zones)
	s.Uses = slices.Clone(s.Uses)
	return s
}

// Equal reports whether s and o are the same settings.
// TRLC-LINKS: REQ-DSO-008
func (s State) Equal(o State) bool {
	if len(s.Channels) != len(o.Channels) {
		return false
	}
	for i := range s.Channels {
		if s.Channels[i] != o.Channels[i] {
			return false
		}
	}
	return s.TimeDivS == o.TimeDivS && s.DelayS == o.DelayS && s.Depth == o.Depth && s.Mode == o.Mode &&
		s.Averages == o.Averages && s.EresLen == o.EresLen && s.Precision == o.Precision &&
		s.PrecisionRateHz == o.PrecisionRateHz && s.ETS == o.ETS &&
		s.Trigger.Equal(o.Trigger) && s.LevelSet == o.LevelSet && s.Qual == o.Qual && s.Sweep == o.Sweep && s.Single == o.Single && s.Running == o.Running &&
		s.SerialMode == o.SerialMode && s.Serial.Equal(&o.Serial) && s.ZoneMode == o.ZoneMode && slices.Equal(s.Zones, o.Zones) && slices.Equal(s.Uses, o.Uses)
}

// sameCapture reports that a capture made in state o is one of state s: they
// differ in no more than a run stopped or what a read channel is read for.
// TRLC-LINKS: REQ-DSO-008
func (s State) sameCapture(o State) bool {
	if o.Running && !s.Running || o.Single && !s.Single {
		return false // a run or a shot started: what is shown is of the one before
	}
	for ch := range s.Channels {
		if s.reads(ch) != o.reads(ch) {
			return false
		}
	}
	o.Running, o.Single, o.Uses = s.Running, s.Single, s.Uses
	return s.Equal(o)
}

// reads reports a channel something besides the screen reads.
// TRLC-LINKS: REQ-DSO-008
func (s State) reads(ch int) bool { return ch < len(s.Uses) && s.Uses[ch] != "" }

// Request is what the planner is asked for in state s: the channels that
// are on, the timebase, the depth and the mode.
// TRLC-LINKS: REQ-DSO-008
func (s State) Request() hal.Request {
	var on []int
	for c, ch := range s.Channels {
		if ch.On {
			on = append(on, c)
		}
	}
	return hal.Request{Channels: on, TimePerDivS: s.TimeDivS, DelayS: s.DelayS, Depth: s.Depth, Mode: s.Mode, ETS: s.ETS}
}

// TriggerSpec is the running trigger type of state s in the HAL's terms,
// at the sweep the board runs.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func (s State) TriggerSpec() hal.TriggerSpec { return s.Trigger.Spec(s.BoardSweep()) }

// BoardSweep is the sweep the board runs: a single shot armed in NORMAL is
// the board's single sweep; one armed in AUTO free-runs until a triggered
// frame ends it. A state written whole with Sweep Single (not through a
// Model) runs the single sweep.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func (s State) BoardSweep() hal.Sweep {
	if s.Single && s.Sweep == hal.NormalSweep {
		return hal.Single
	}
	return s.Sweep
}

// RunState is the acquisition's run state.
type RunState int

// The run states.
const (
	Armed     RunState = iota // waiting for the first trigger
	Ready                     // armed, a trigger is due
	AutoRun                   // running without a trigger
	Triggered                 // triggered
	Stopped
	Rolling
)

// String is the state as SCPI spells it.
// TRLC-LINKS: REQ-DSO-024
func (r RunState) String() string {
	switch r {
	case Armed:
		return "Arm"
	case Ready:
		return "Ready"
	case AutoRun:
		return "Auto"
	case Triggered:
		return "Trig'd"
	case Stopped:
		return "Stop"
	case Rolling:
		return "Roll"
	}
	return "Stop"
}
