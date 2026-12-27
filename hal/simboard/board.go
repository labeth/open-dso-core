// Package simboard is a simulated board: every HAL facet over a scope's
// profile and a signal generator (package siggen), so the whole product
// (engine, UI model, renderer, web server, decoders, measurements) runs
// against it without hardware. It is what the browser demo runs on.
//
// It is not a hardware model. Records are sampled from the generator on
// demand, in the profile's code format, at the profile's sample rate and
// record depth: the front end is numbers (a V/div ladder, offset, coupling,
// probe, bandwidth limit, invert), the trigger is software (edge and pulse
// width on the sampled signal, with hysteresis and holdoff, and a decoded
// bus's match as a scope's hardware receiver finds it), and an
// acquisition takes the signal's own time, so a slow timebase waits as a
// scope does. Everything else is absent with a reason, as the HAL's
// absent-capability rules ask.
//
// Time is the board's clock since New: the generator's t is that clock, so
// a frame taken now shows the signal now. The trigger point is placed on a
// record sample, so a periodic signal stands still on the screen.
package simboard

import (
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/keytable"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/siggen"
)

// Config shapes the board. Profile is required; every other field may be
// zero.
type Config struct {
	// Profile is the scope being simulated, already resolved for Identity.
	Profile  hal.Profile
	Identity hal.Identity
	// Signals is the generator the inputs sample; nil: a bank of one input
	// per channel, each at 0 V.
	Signals *siggen.Bank
	// CodesPerDiv is a division's height in stored words; 0: the format's
	// span over the screen's divisions.
	CodesPerDiv float64
	// LevelStepsPerDiv and OffsetStepsPerDiv are how finely the trigger
	// level and the offset step (one knob detent); 0: one code.
	LevelStepsPerDiv, OffsetStepsPerDiv float64
	// EdgeOvershoot is the front end's step response at its bandwidth: a
	// second-order low-pass whose step overshoots by this fraction (a
	// scope's ringing on a fast edge); 0: a single pole, no overshoot.
	EdgeOvershoot float64
	// LevelStepV is the trigger level's step in volts at the BNC where the
	// scope's level is a DAC's code (a fixed step whatever the V/div, so a
	// knob detent's codes follow the V/div as on the scope); 0: the
	// LevelStepsPerDiv grid.
	LevelStepV float64
	// Roll makes the board roll at the profile's roll timebases; nil: it
	// takes records there.
	Roll *Roll
	// Ladder is the V/div ladder at 1x; nil: 1-2-5 from 2 mV to 10 V.
	Ladder []float64
	// Depth is the record depth the planner chooses when the request leaves
	// it to the scope (0: 4096), never more than the profile's.
	Depth int
	// RecordScreens is how many screens a live record spans at a timebase
	// the record decimates, at the depth the planner chooses (a scope
	// measures and decodes its whole record, not the screen alone); 0 or 1:
	// the screen. A request's own depth (a lease, a memory depth) reads the
	// screen alone, as finely as it asks.
	RecordScreens float64
	// RecordDepth is the deepest record the board samples, a request's
	// included, in place of the profile's record and raw-access depths
	// (0: the profile's): a scope whose raw reads go deeper than its
	// readout window (a full-rate capture memory) states that depth, and
	// one whose memory is deeper than a browser samples bounds it.
	RecordDepth int
	// Decimation is how the scope's fabric reduces the samples of a record
	// its memory does not hold at the converters' rate; nil: every nth sample
	// stands for the rest.
	Decimation *Decimation
	// FrameInterval is the least time between two records (a scope's
	// re-arm and readout time); 0: the profile's target frame rate, or a
	// 30th of a second.
	FrameInterval time.Duration
	// Stored is the stores' content at start: store name ("settings",
	// "setups") to key to value. Persist hears every Put, so a host can keep
	// the stores across a restart (a browser's local storage).
	Stored  map[string]map[string][]byte
	Persist func(store, key string, val []byte)
	// OnPresent hears every picture the display presents, as RGBA rows;
	// the slice is the board's and is reused, so the callee copies it.
	OnPresent func(rgba []byte, w, h int)
	// OnLamps hears the lit lamps each time they change.
	OnLamps func(on []string)
	// Turn, if set, is called by the acquisition before it waits for a record
	// and by the display after a picture, no lock held: a host with one thread
	// for everything (a browser's worker) takes its own events in it, which
	// would else wait until neither has anything to do.
	Turn func()
	// KeyTable is the panel's key table: the events the bench's hand
	// makes are the ones the real panel makes (keytable); empty: the
	// profile's keys and knobs, a key pressed and released.
	KeyTable keytable.Table
}

// Board is the simulated board. Its methods are safe for concurrent use.
type Board struct {
	cfg     Config
	profile hal.Profile
	sig     *siggen.Bank
	t0      time.Time
	cpd     float64 // codes per division

	mu       sync.Mutex
	staged   setup
	applied  setup
	stopped  bool
	state    hal.AcqState
	roll     rollState   // the roll stream
	acq      acquisition // the acquisition in flight
	rec      record      // the stored record
	recSeq   uint32
	lastTrig float64 // signal time of the last trigger (holdoff)
	onTouch  func(ev hal.InputEvent, at time.Time)
	pageAt   float64       // the page's time of its last touch report, ms
	pageLag  time.Duration // the least time a report took from the page
	lastDone time.Time
	pace     time.Duration
	backl    float64
	lamps    []string
	sound    bool
	selfCals int
	waits    int // records completed, for Diag
	forced   int

	rep      *replay // the record replayed (nil: the generator on every input)
	events   chan hal.InputEvent
	keys     keytable.Table // the panel's key table
	sel      int            // the channel the panel's shared controls act on (1-based; 0: the first)
	settings *KV
	setups   *KV
	screen   screen
}

// setup is what a commit stages: the channels, the plan and the trigger.
type setup struct {
	channels []hal.Channel
	plan     hal.Plan
	trigger  hal.TriggerSpec
}

// clone is s with its own channels.
// TRLC-LINKS: REQ-DSO-1001
func (s setup) clone() setup {
	s.channels = slices.Clone(s.channels)
	return s
}

// absent is the simulated board's reason for each optional part it lacks.
var absent = map[string]string{
	"streamer":    "the simulated board has no gap-free stream: it samples records only",
	"images":      "the simulated board has one fixed trigger engine in software",
	"stacker":     "the simulated board has no hardware stacker",
	"segments":    "the simulated board keeps one record",
	"logic-probe": "the simulated board has no digital input",
	"generator":   "the simulated board drives no signal source; its inputs come from the demo's generator",
}

// swNodes are the trigger nodes the software trigger runs: edges, pulse
// widths and the protocol trigger, a receiver of every bus the core
// decodes (bustrigger.go).
var swNodes = map[hal.TrigNode]hal.NodeCaps{
	hal.NodeEdge:     {Slopes: []hal.Slope{hal.Rising, hal.Falling, hal.Either}},
	hal.NodePulse:    {Slopes: []hal.Slope{hal.Rising, hal.Falling}, QualOps: []hal.QualOp{hal.Shorter, hal.Longer, hal.Inside, hal.Outside}, MinS: 1e-9, MaxS: 10},
	hal.NodeProtocol: {},
}

// defaultLadder is 1-2-5 from 2 mV to 10 V a division.
var defaultLadder = []float64{0.002, 0.005, 0.01, 0.02, 0.05, 0.1, 0.2, 0.5, 1, 2, 5, 10}

// New returns the board, ready to be brought up.
// TRLC-LINKS: REQ-DSO-1001
func New(cfg Config) (*Board, error) {
	p := cfg.Profile
	if p.Channels < 1 {
		return nil, fmt.Errorf("simboard: the profile has %d channels", p.Channels)
	}
	if err := p.Format.Validate(); err != nil {
		return nil, fmt.Errorf("simboard: %w", err)
	}
	if err := cfg.Decimation.check(); err != nil {
		return nil, err
	}
	if p.Display.DivsH == 0 {
		p.Display.DivsH = 10
	}
	if p.Display.DivsV == 0 {
		p.Display.DivsV = 8
	}
	if p.Display.W == 0 || p.Display.H == 0 {
		p.Display.W, p.Display.H = 800, 480
	}
	if p.Display.Format == 0 {
		p.Display.Format = hal.RGB565
	}
	if len(p.Rates) == 0 {
		p.Rates = []hal.Rate{{SamplesPerS: 1e9, MaxChannels: p.Channels}}
	}
	if cfg.RecordDepth > 0 {
		p.MaxDepth, p.RawAccess.MaxDepth = cfg.RecordDepth, cfg.RecordDepth
	}
	if p.MaxDepth == 0 {
		p.MaxDepth = 1 << 16
	}
	if p.Content == 0 {
		p.Content = sample.ContentSetOf(sample.RawFullRate, sample.RawDecimated, sample.PeakPairs)
	}
	// The core draws the traces: a scope's hardware renderer is not
	// simulated.
	p.Display.HWRenderer, p.Display.Area = false, hal.Rect{}
	p.Triggers = softwareCaps(p.Triggers)
	// The scope's own reasons stand for the parts it lacks; the board's
	// reasons name what the simulation lacks beyond them. The counter is
	// simulated where the scope has one.
	p.Absent = maps.Clone(p.Absent)
	if p.Absent == nil {
		p.Absent = map[string]string{}
	}
	for part, why := range absent {
		if part == "streamer" && cfg.Roll != nil {
			delete(p.Absent, part)
		} else if p.Absent[part] == "" {
			p.Absent[part] = why
		}
	}
	if p.RawAccess.WholeMost > 0 {
		delete(p.Absent, hal.PartScreenWindow) // Readout places it
	} else if p.Absent[hal.PartScreenWindow] == "" {
		p.Absent[hal.PartScreenWindow] = "the simulated board reads its whole main window"
	}
	p.Options = 0
	if p.Absent["counter"] == "" {
		delete(p.Absent, "counter")
		p.Options = hal.OptCounter
	}
	if cfg.Identity.Model == "" {
		cfg.Identity = hal.Identity{Vendor: "open-dso", Model: "simulated", Serial: "SIM0"}
	}
	p.Identity = cfg.Identity
	if cfg.Signals == nil {
		cfg.Signals = siggen.NewBank(p.Channels)
	}
	if len(cfg.Ladder) == 0 {
		cfg.Ladder = defaultLadder
	}
	if cfg.Depth <= 0 {
		cfg.Depth = 4096
	}
	cfg.Depth = min(cfg.Depth, p.MaxDepth)
	b := &Board{
		cfg: cfg, profile: p, sig: cfg.Signals, t0: time.Now(),
		cpd:      cfg.CodesPerDiv,
		events:   make(chan hal.InputEvent, 256),
		settings: newKV("settings", 0, cfg.Stored["settings"], cfg.Persist),
		setups:   newKV("setups", 0, cfg.Stored["setups"], cfg.Persist),
		backl:    1,
	}
	if b.cpd <= 0 {
		b.cpd = float64(p.Format.Max-p.Format.Min) / float64(p.Display.DivsV)
	}
	b.keys = cfg.KeyTable
	if b.keys.Empty() {
		b.keys = keytable.FromProfile(p.Inputs)
	}
	if err := b.keys.Validate(); err != nil {
		return nil, fmt.Errorf("simboard: key table: %w", err)
	}
	for range p.Channels {
		b.staged.channels = append(b.staged.channels, hal.Channel{On: true, VoltsDiv: 1, Probe: 1, Impedance: 1e6})
	}
	b.applied = b.staged.clone()
	b.screen.init(p.Display)
	return b, nil
}

// softwareCaps is caps narrowed to what the software trigger runs, on
// analog sources, one stage.
// TRLC-LINKS: REQ-DSO-1001
func softwareCaps(caps hal.TrigCaps) hal.TrigCaps {
	out := hal.TrigCaps{Nodes: map[hal.TrigNode]hal.NodeCaps{}, MaxStages: 1, Sources: []hal.SourceKind{hal.Analog}, MaxHoldoffS: caps.MaxHoldoffS}
	for n, c := range swNodes {
		if len(caps.Nodes) == 0 || caps.Has(n) {
			out.Nodes[n] = c
		}
	}
	return out
}

// Signals is the generator the inputs sample.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) Signals() *siggen.Bank { return b.sig }

// now is the board's clock: seconds since New, the generator's time.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) now() float64 { return time.Since(b.t0).Seconds() }

// Profile implements hal.Board.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) Profile() hal.Profile { return b.profile }

// Platform implements hal.Board.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) Platform() hal.Platform { return platform{b} }

// Planner implements hal.Board.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) Planner() hal.Planner { return planner{b} }

// Acquirer implements hal.Board.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) Acquirer() hal.Acquirer { return acquirer{b} }

// Readout implements hal.Board; a scope whose profile limits the records it
// shows whole (RawAccess.WholeMost) places its screen window.
// TRLC-LINKS: REQ-DSO-1001, REQ-DSO-1003
func (b *Board) Readout() hal.Readout {
	if b.profile.RawAccess.WholeMost > 0 {
		return screenReadout{readout{b}}
	}
	return readout{b}
}

// Trigger implements hal.Board.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) Trigger() hal.Trigger { return trigger{b} }

// FrontEnd implements hal.Board.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) FrontEnd() hal.FrontEnd { return frontEnd{b} }

// Display implements hal.Board.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) Display() hal.Display { return display{b} }

// Input implements hal.Board.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) Input() hal.Input { return input{b} }

// Storage implements hal.Board.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) Storage() hal.Storage { return storage{b} }

var _ hal.CensusBoard = (*Board)(nil)

// Census implements hal.CensusBoard: every part is simulated.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) Census() hal.Census { return census{} }

// Streamer implements hal.Board: absent.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) Streamer() (hal.Streamer, bool) {
	if b.cfg.Roll == nil {
		return nil, false
	}
	return roller{b}, true
}

// Images implements hal.Board: absent.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) Images() (hal.Images, bool) { return nil, false }

// Stacker implements hal.Board: absent.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) Stacker() (hal.Stacker, bool) { return nil, false }

// Segments implements hal.Board: absent.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) Segments() (hal.Segments, bool) { return nil, false }

// Counter implements hal.Board: the trigger source's repetition rate, as
// the generator knows it; absent where the scope has no counter.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) Counter() (hal.Counter, bool) {
	if !b.profile.Options.Has(hal.OptCounter) {
		return nil, false
	}
	return counter{b}, true
}

// LogicProbe implements hal.Board: absent.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) LogicProbe() (hal.LogicProbe, bool) { return nil, false }

// Generator implements hal.Board: absent (the inputs' generator is the
// bench's, not a source the scope drives).
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) Generator() (hal.Generator, bool) { return nil, false }

// Extensions implements hal.Board: the bench's web routes (the generator,
// the front panel's keys and knobs, the screen).
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) Extensions() []hal.Extension { return []hal.Extension{b.bench()} }

// OnTouch has fn take the bench's touches, each with its time, in place of the
// event queue, whose events have none.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) OnTouch(fn func(ev hal.InputEvent, at time.Time)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.onTouch = fn
}

// otherPageMs is how far a page's clock goes back at another page, in ms: more
// than the reports of one request span.
const otherPageMs = 10000

// touchTime is when the page's clock stood at ms, on this one: the quickest
// report says how the two clocks differ. A clock that went back is another
// page's. 0: now.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) touchTime(ms float64) time.Time {
	now := time.Now()
	if ms <= 0 {
		return now
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	lag := now.Sub(b.t0) - time.Duration(ms*float64(time.Millisecond))
	if b.pageAt == 0 || ms < b.pageAt-otherPageMs || lag < b.pageLag {
		b.pageLag = lag
	}
	b.pageAt = ms
	return now.Add(b.pageLag - lag)
}

// turn gives the host its turn.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) turn() {
	if b.cfg.Turn != nil {
		b.cfg.Turn()
	}
}

// SetDisplayPace asks every record to take at least d from the last one (a
// display that shares one thread with the acquisition: in a browser the
// demo has one, so without it the acquisition takes every turn and the
// screen starves); 0: the board's own frame interval. It makes the board a
// scopeapp.PacedBoard.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) SetDisplayPace(d time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pace = d
}

// SetFrameInterval has records come at least d apart from now on, as those of
// a slower scope do (Config.FrameInterval).
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) SetFrameInterval(d time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.cfg.FrameInterval = d
}

// frameInterval is the least time between two records.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) frameInterval() time.Duration {
	d := b.cfg.FrameInterval
	if d <= 0 {
		fps := b.profile.Budget.TargetFPS
		if fps <= 0 {
			fps = 30
		}
		d = time.Second / time.Duration(fps)
	}
	return max(d, b.pace)
}
