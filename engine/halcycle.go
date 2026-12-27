// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/labeth/open-dso-core/faults"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// The HAL cycle's default pacing.
const (
	defaultHALWaitSlice = 50 * time.Millisecond
	defaultIdleWait     = 50 * time.Millisecond
)

// HALConfig wires a loop that drives a board through the HAL alone.
type HALConfig struct {
	Board      hal.Board
	Instrument *instrument.Model
	// WaitSlice is how long one wait blocks before the loop serves its
	// commit point again (a FORCE press waits at most this long); default
	// 50 ms.
	WaitSlice time.Duration
	// IdleWait is the pause while stopped, or after a failed arm, before
	// the loop looks for work again; default 50 ms.
	IdleWait time.Duration
	// Publish hears every published frame on the owner goroutine, after
	// the instrument and the loop's consumer can see it; nil: none.
	Publish func(*sample.Frame)
	// Mask is the mask test run on every frame read (a board without mask
	// hardware tests in software); nil: none.
	Mask *FrameMask
	// Bode is the frequency-response sweep measured on every capture read
	// (not a stopped record shown again); nil: none.
	Bode *Bode
	// Hold keeps the first capture until it closes: the state is still being
	// restored, and a capture of the settings before it is nobody's. Posted
	// work is served meanwhile. nil: none.
	Hold <-chan struct{}
	// OnBeat hears every beat of the owner's heartbeat (Beats), on the owner;
	// nil: none.
	OnBeat func()
	Logf   func(format string, a ...any)
}

// HALCycle is the owner's cycle of a board whose settings are all HAL
// terms, driven by an instrument model: it runs posted LONG work with the
// acquisition stopped, commits a changed state in the HAL's order
// (FrontEnd.Set, Planner.Plan, Acquirer.Configure, Trigger.Program), reads
// one window per enabled channel (a window a channel on a board that reads
// one channel a window) and publishes every frame read. A refused commit
// goes back to the last state the board took and is reported to the
// instrument's listeners; a single shot stops the run once its frame is
// published. The board holds off itself and sweeps AUTO, or the loop
// forces AUTO's capture after the board's wait (hal.AutoWaiter).
type HALCycle struct {
	cfg  HALConfig
	b    hal.Board
	inst *instrument.Model

	seq      uint64                // the last published frame's sequence number
	gen      uint64                // the generation committed last
	cur      instrument.State      // the state committed last
	good     instrument.State      // the state last committed without a refusal
	need     instrument.RecordNeed // the leased record need committed last
	ext      []extent              // each channel's learned extent (learn)
	placed   []bool                // the channels whose extent places the trigger committed
	replace  bool                  // a placing extent moved: the trigger is placed again
	avg      average               // the average of a board that runs none (halaverage.go)
	stopped  stoppedRecord         // the stopped record shown whole (halstopped.go)
	settle   settling              // the captures made while the input settled (halsettle.go)
	turns    turns                 // a tool's turns at whole records (halturns.go)
	plan     hal.Plan              // the plan committed last
	edges    edgeCarry             // the edge windows read last, carried to the frames between reads (haldetail.go)
	moments  momentCarry           // the means and RMS read last, as those (halmoments.go)
	from     hal.RecordID          // the record every read must be of (halstopped.go); zero: the newest
	lastRaw  time.Time             // when a live picture was last read as samples (liveEnvelope)
	eresLen  int                   // the boxcar a board that filters nothing gets in software (haleres.go)
	noPeak   string                // why the peak detect chosen is not in effect (sayPeak), said once
	peakAt   time.Time             // when the board is asked again whether it is (peakAgain)
	peakTrig string                // what was said of the trigger in peak detect (sayPeakNote)
	thinned  string                // the mode said to work on a thinned record (sayThinned)
	basis    basisMemo
	match    matchMove   // where the last serial trigger's point was moved to (placeTrigger)
	gate     *Liveness   // AUTO's rule for a protocol or zone trigger the board runs; nil: none (Liveness)
	gates    [2]Liveness // the protocol trigger's, the zones'
	pubAt    time.Time   // when the newest frame was published

	quietAcq bool          // the board shares its core with the display (halpace.go)
	quiet    quietGate     // held while the owner reads a record, on such a board
	pace     atomic.Int64  // the display's pace, ns (SetDisplayPace)
	taken    atomic.Uint64 // the newest frame the display took (DisplayTook)
	took     chan struct{} // holds a notice after a DisplayTook

	snd       halSound    // the audio stream on the board's stream (halsound.go)
	dec       halDecoded  // the decoded stream on the board's stream (haldecoded.go)
	roll      halRoll     // the roll view on the board's stream (halroll.go)
	sess      hal.Session // the board's own stream sessions (halsession.go); nil: none
	sessOn    bool        // a session held the acquisition at the last pass
	sessShown bool        // the stopped record shown is the one a session ended on
	img       halImages   // the FPGA image the trigger runs on (halimages.go)
	ser       halSerial   // the serial request's measured rates (halserial.go)
	mem       recordMem   // the long records' memory (halslots.go)
	fault     commitFault // the commits that failed in a row (commitState)
	running   bool

	counter   hal.Counter
	counterAt time.Time
	beats     atomic.Uint64 // the heartbeat (Beats)
	out       outage        // the captures that fail one after the other (haloutage.go)
	times     passTimes     // this pass's stage times (Done)
	// the instrument's wanted state of generation gen, cloned once a
	// generation (wanted): the owner looks at it several times a pass
	want struct {
		s   instrument.State
		gen uint64
		ok  bool
	}
	// the protocol trigger's match counter when the capture was armed
	symbolsAt struct {
		n  uint64
		ok bool
	}

	mu       sync.Mutex
	latest   *sample.Frame // the newest published frame
	consumed *sample.Frame // the one the consumer took last, held for it until it takes the next
	latestAt time.Time     // when it was published (SincePublish)
	fresh    bool          // published since the last Consume
	news     chan struct{} // holds a notice while a published frame waits (Published)
}

var _ Cycle = (*HALCycle)(nil)

// NewHALLoop builds the owner loop of cfg's board over its HAL cycle.
// TRLC-LINKS: REQ-DSO-001, REQ-DSO-008
func NewHALLoop(cfg HALConfig) (*Loop, *HALCycle) {
	if cfg.WaitSlice <= 0 {
		cfg.WaitSlice = defaultHALWaitSlice
	}
	if cfg.IdleWait <= 0 {
		cfg.IdleWait = defaultIdleWait
	}
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}
	n := cfg.Board.Profile().Channels
	c := &HALCycle{
		cfg: cfg, b: cfg.Board, inst: cfg.Instrument, good: cfg.Instrument.State(),
		ext: make([]extent, n), placed: make([]bool, n), quietAcq: cfg.Board.Profile().Budget.QuietAcquire,
		news: make(chan struct{}, 1), took: make(chan struct{}, 1),
	}
	c.mem.open(cfg.Board.Profile().Budget, cfg.Logf)
	if cfg.Mask != nil {
		cfg.Mask.SetFrontEnd(cfg.Board.FrontEnd())
	}
	if ctr, ok := cfg.Board.Counter(); ok && ctr != nil {
		c.counter = ctr
		cfg.Instrument.SetHardwareCounter(-1, sample.Counters{})
	}
	cfg.Instrument.SetBand(cfg.Board.Profile().StatusBand)
	if im, ok := cfg.Board.Images(); ok {
		cfg.Instrument.SetImage(im.Current().Name)
	}
	return NewLoop(LoopConfig{
		Acquirer:  cfg.Board.Acquirer(),
		Cycle:     c,
		WaitSlice: cfg.WaitSlice,
		OnPanic: func(r any, stack []byte) {
			faults.Count("engine", r)
			cfg.Logf("engine: PANIC (wedged, parked): %v\n%s", r, stack)
		},
	}), c
}

// Consume hands the newest published frame to the cycle's one consumer
// (an engine fan-out); fresh is false when nothing was published since the
// last call. A published frame never changes until the consumer takes the
// next.
// TRLC-LINKS: REQ-DSO-007
func (c *HALCycle) Consume() (*sample.Frame, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	fresh := c.fresh
	c.fresh = false
	if c.consumed != nil && c.consumed != c.latest {
		c.consumed.Store.Drop()
	}
	c.consumed = c.latest
	if fresh && !c.latest.NoView {
		c.inst.ViewGiven(int(ViewWeb)) // one a newer frame replaced gave the page nothing
	}
	return c.latest, fresh
}

// Published receives once a frame was published since it last did: the
// consumer waits on it instead of polling Consume (fanout.Notifier).
// TRLC-LINKS: REQ-DSO-007, REQ-DSO-020
func (c *HALCycle) Published() <-chan struct{} { return c.news }

// Open hands the board the heartbeat its LONG work beats between steps
// (hal.BeatBoard) and attaches the cycle to the board's own stream
// sessions.
// TRLC-LINKS: REQ-DSO-001, REQ-DSO-018, REQ-DSO-294
func (c *HALCycle) Open() {
	hal.HandBeat(c.b, c.Beat)
	c.openSessions()
}

// Close ends the audio stream, the decoded stream, the roll view and a
// board session still running.
// TRLC-LINKS: REQ-DSO-001, REQ-DSO-265
func (c *HALCycle) Close() {
	c.mem.live(nil)
	c.livePlan()
	if c.snd.running {
		c.soundStop()
	}
	if c.dec.active {
		c.decodedEnd(errors.New("the scope stopped"))
	}
	if c.roll.running {
		c.rollStop()
	}
	if c.sess != nil {
		c.sess.Close()
	}
}

// Serve is the board's sessions' requests, then its housekeeping (the
// panel plane's staged words), as the SDS1000CML+'s own owner served its
// decoded requests first. Every commit point beats the heartbeat.
// TRLC-LINKS: REQ-DSO-001, REQ-DSO-008, REQ-DSO-294
func (c *HALCycle) Serve() {
	c.Beat()
	c.serveSessions()
	c.b.Platform().Service()
	c.readCounter(time.Now())
}

// Claim runs posted LONG work with the acquisition stopped; the pass goes
// on to commit the whole state again.
// TRLC-LINKS: REQ-DSO-008
func (c *HALCycle) Claim(ctx context.Context) bool {
	c.inst.SetBusy("") // set again around a read and its processing
	work := c.inst.TakeWork()
	if len(work) == 0 {
		if c.sessionStep(ctx) || c.decodedStep(ctx) || c.soundStep(ctx) {
			c.out.good() // no capture is due
			return true
		}
		return c.rollStep(ctx) // its blocks are the captures (rollDrain)
	}
	defer c.out.leaveOut(time.Now())
	if c.snd.running {
		c.soundStop()
	}
	if c.roll.running {
		c.rollStop()
	}
	if c.dec.running {
		c.decodedHalt() // started again after the work, after a gap
	}
	c.stopArmed()
	for _, w := range work {
		w(ctx)
		c.Beat()
	}
	c.gen = 0
	return c.sessionStep(ctx) || c.decodedStep(ctx) // a stream goes on (or starts) after the work
}

// Plan commits a changed state and plans a capture while running.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-1001
func (c *HALCycle) Plan(ctx context.Context) (Capture, bool) {
	if c.held(ctx) {
		return Capture{}, false
	}
	c.boardFault()
	s, gen := c.wanted()
	settled := c.stopUnsettled(s)
	if settled {
		s, gen = c.cur, c.gen // the stop waits for one capture more
	} else if c.peakAgain() {
		c.gen = 0 // committed again, for the peak detect
	}
	// a stop alone: a setting committed with it shows the record again
	committed, stopAlone := false, c.running && c.stopOnly(s)
	need, again := c.recordNeed(), c.img.again.Swap(false)
	if gen == c.gen && need != c.need && !c.replace && !again && c.turnPlanned(s, need) {
		c.stopArmed()
	} else if gen != c.gen || need != c.need || c.replace || again || settled && gen == 0 {
		c.stopArmed()
		c.need, c.replace = need, false
		c.commitState(s, gen)
		committed = true
	}
	// the trigger's image, between acquisitions, unless a session or the
	// roll view keeps its own, or the stopped record is in the board
	from := time.Now()
	if !c.sessionHoldsImage() && !c.rollHoldsImage() && !c.recordHoldsImage(c.running) && c.loadDueImage(ctx) {
		c.out.leaveOut(from)
		c.commitState(s, gen)
		committed = true
	}
	if c.fault.n > 0 || c.running && c.img.lost {
		c.stopArmed()
		c.idle(ctx) // no image to capture on yet, or the board has not taken the state: nothing is captured in part of it
		return Capture{}, false
	}
	if !c.running {
		c.out.good()
		c.stopArmed()
		if cp, ok := c.stoppedPlan(committed, stopAlone); ok {
			return cp, true
		}
		if committed && !stopAlone && c.roll.shown {
			c.rollPublish() // the view again, at the setting made since
		}
		c.idle(ctx)
		return Capture{}, false
	}
	c.sessShown = false // the run captures: a session's record is no longer shown
	if c.rollWanted() {
		return Capture{}, false // the next pass rolls (halroll.go)
	}
	if c.checkConverters(ctx) { // a recovery loaded the image again
		if c.commitState(s, gen); c.fault.n > 0 {
			return Capture{}, false // the next pass tries again
		}
	}
	c.livePlan()
	c.armSymbols()
	cp := Capture{Normal: true, Norm: c.cur.Sweep != hal.Auto, Settled: settled || c.cur.Single}
	cp.Pre, cp.Fill = c.recordTimes()
	if aw, ok := c.b.Acquirer().(hal.AutoWaiter); ok {
		cp.AutoWait = aw.AutoWait() // the board does not sweep AUTO: the loop forces
		// the whole record, though its part before the trigger is there, with room for a busy core
		cp.ForcedMost = forcedRoom + time.Duration(2*float64(c.plan.Depth)*c.plan.SampleS*float64(time.Second))
	}
	return cp, true
}

// boardFault tells the user of a part of the scope the board goes on without
// (hal.FaultNoter), and takes the front end's settings as they are for those
// asked for, which it did not get.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-1001
func (c *HALCycle) boardFault() {
	fn, ok := c.b.Acquirer().(hal.FaultNoter)
	if !ok {
		return
	}
	err := fn.TakeFault()
	if err == nil {
		return
	}
	c.cfg.Logf("engine: %v", err)
	c.inst.Refused(err)
	s := c.cur.Clone()
	for ch := range s.Channels {
		had := c.b.FrontEnd().Get(ch)
		s.Channels[ch].VoltsDiv, s.Channels[ch].OffsetV, s.Channels[ch].BWLimit = had.VoltsDiv, had.OffsetV, had.BWLimit
	}
	c.cur, c.good = s, s
	c.inst.Applied(s, c.gen) // unless something was set meanwhile: that is tried
	c.want.ok = false
	c.gen = 0
}

// forcedRoom is the time a forced capture has beside its record's.
const forcedRoom = 10 * time.Second

// Watch aborts a waiting capture when the state or the leased record need
// changed or LONG work was posted; a STOP alone lets a capture that is about to
// finish do so on a board that shows its stopped record whole (halstopped.go).
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func (c *HALCycle) Watch(bool) Interrupt {
	c.out.waiting(time.Now())
	c.sayPeakNote()
	if c.sessionActive() {
		return Leave // a board session took the acquisition
	}
	if c.decodedWanted() {
		return Abort // a decoded stream starts or stops
	}
	if gen := c.inst.Generation(); gen != c.gen || c.inst.HasWork() || c.recordNeed() != c.need || c.replace {
		if gen != c.gen && c.watchStop() {
			return Finish
		}
		return Abort
	}
	return Continue
}

// captureFailed logs a capture that failed at step what: the first ones of a
// stretch and then one in a hundred, for a dead board fails twenty a second.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-294
func (c *HALCycle) captureFailed(step failStep, what string, err error) {
	if n := c.out.fail(step, time.Now()); n <= 5 || n%100 == 0 {
		c.cfg.Logf("%s: %v", what, err)
	}
}

// ArmFailed logs the failure and pauses before the next pass. A plan the board
// refuses to arm (the memory for its stream is gone) is made again there; one
// refused for what passes by itself (another image was loaded since the plan) is
// logged only when the next is too.
// TRLC-LINKS: REQ-DSO-008
func (c *HALCycle) ArmFailed(err error) {
	if !hal.Passes(err) || c.out.n.Load() > 0 {
		c.captureFailed(failArm, "arm", err)
	} else {
		c.out.fail(failArm, time.Now())
	}
	if _, refused := hal.AsRefusal(err); refused {
		c.gen = 0 // the board cannot run what it planned any more: it plans again
	}
	time.Sleep(c.cfg.IdleWait)
}

// Fault logs a failed wait or halt and pauses before the next pass, as after a
// failed arm: a board whose wait fails at once would else keep the one core the
// display and the web share with it. The loop's end is no fault; a deadline is
// one, a board's own: the loop's context has none.
// TRLC-LINKS: REQ-DSO-008
func (c *HALCycle) Fault(err, haltErr error) {
	if err != nil && !errors.Is(err, context.Canceled) {
		c.captureFailed(failWait, "wait", err)
	}
	if haltErr != nil {
		c.cfg.Logf("stop: %v", haltErr)
	}
	if errors.Is(err, context.Canceled) {
		return // the loop ends
	}
	time.Sleep(c.cfg.IdleWait)
}

// Frame reads the screen window of every enabled channel of the ready
// record into one frame (the board's own main window when its readout
// places none) and reports the run state it was captured in; a stopped
// pass, or a capture a STOP landed in, shows the record whole
// (halstopped.go).
// TRLC-LINKS: REQ-DSO-001, REQ-DSO-1003
func (c *HALCycle) Frame(ctx context.Context, cp Capture, a Armed) (*sample.Frame, Verdict, bool) {
	c.times = passTimes{arm: a.ArmAt, armed: a.ArmedAt, ready: time.Now()}
	if cp.Replay {
		c.times.arm, c.times.armed = c.times.ready, c.times.ready
		return c.stoppedFrame(ctx)
	}
	c.noteSymbols(c.times.ready.Sub(a.ArmedAt))
	st := a.Status
	if !st.Triggered || st.Forced {
		c.inst.SetRun(instrument.AutoRun) // a hardware trigger is said once its record was checked (sayTrigger)
	}
	on := c.cur.Request().Channels
	if len(on) == 0 {
		_ = c.b.Acquirer().Stop()
		return nil, Verdict{}, false
	}
	if c.passUnsettled(st) {
		return nil, Verdict{}, false
	}
	if s, _ := c.wanted(); c.keepsRecords() && c.stops(s) {
		c.stopped.due = true // the STOP landed in this capture: it shows whole
		c.stopped.at = c.settings(st.Record)
		c.stopped.at.unsettled = st.Unsettled
		f, v, ok := c.stoppedFrame(ctx)
		c.sayTrigger(st, f == nil || f.Status.Triggered)
		return f, v, ok
	}
	w, envelope := hal.Window{Role: hal.Main}, false
	if sr, ok := c.recordReader(); ok {
		var err error
		q := hal.ScreenRequest{PosFrac: c.posFrac(), PreRoom: c.preRoom()}
		envelope = c.liveEnvelope(sr, q, len(on))
		q.Envelope = envelope
		if w, err = sr.ScreenWindow(q); err != nil {
			c.captureFailed(failRead, "readout", err)
			_ = c.b.Acquirer().Stop()
			return nil, Verdict{}, false
		}
	}
	release := c.quietRead()
	defer c.quiet.end() // a fault in the read: the display waits for the gate, not for ever
	reading := time.Now()
	f, err := c.read(ctx, w)
	unread := errors.Is(err, errNoSlot) && !envelope
	if unread {
		// every slot is held: this picture is the envelope, and the reader
		// that wants samples waits for a later one
		if sr, ok := c.recordReader(); ok {
			if w, err = sr.ScreenWindow(hal.ScreenRequest{PosFrac: c.posFrac(), PreRoom: c.preRoom(), Envelope: true}); err == nil {
				envelope = true
				f, err = c.read(ctx, w)
			}
		}
	}
	f, err = c.readAgain(ctx, w, f, err)
	if err != nil {
		release()
		c.captureFailed(failRead, "readout", err)
		_ = c.b.Acquirer().Stop()
		return nil, Verdict{}, false
	}
	c.out.good()
	c.times.read = time.Now()
	if !envelope {
		c.lastRaw = c.times.read
	}
	f.Status.Unsettled = st.Unsettled
	c.stopped.due = c.keepsRecords()
	c.stopped.at = c.settings(f.Status.Record)
	c.stopped.at.unsettled = st.Unsettled
	c.snd.last = f
	c.mem.live(f)
	// A FORCE press the wait had no time to take is this frame's: shown
	// even in NORMAL. AUTO's own forced trigger is no user's: its frame
	// passes AUTO's gate like any untriggered one.
	pressed := c.inst.TakeForce() // of a record that triggered: taken, and it stays the trigger's
	user := a.UserForced || pressed && !st.Triggered
	forced := st.Forced || user
	c.details(ctx, f, w, st.Triggered && !forced)
	c.times.detail = time.Now()
	release()
	c.Beat() // the record is read; its processing is a step of its own
	c.condition(f)
	c.Beat()
	if !st.Unsettled {
		c.learn(f)
		c.learnSerial(f, st.Triggered && !forced)
	}
	c.Beat()
	placed := c.placeTrigger(f, false, forced)
	c.stopped.at.checked, c.stopped.at.noEdge = true, !placed
	c.sayTrigger(st, placed)
	user = user || pressed && !placed // no edge there after all: shown for the press
	v := Verdict{Qualified: st.Triggered && !forced && placed, Complete: true, UserForced: user}
	if st.Unsettled { // drawn, and nothing more
		v.Complete = false
		c.times.proc = time.Now()
		c.turnTaken(f, c.times.proc.Sub(reading), unread)
		return f, v, true
	}
	if c.avg.on && !f.Store.Held() && !user { // a lease's long record on a scope with little memory, and FORCE's capture, are shown as they are
		sortPairs(f)
		c.avg.take(f, c.cur.CaptureGen, v.Qualified, c.cur.Single || cp.Norm, c.turns.live && c.turns.in, c.times.read)
		v.Complete = c.avg.k >= c.avg.n
	}
	if v.Qualified && c.gate != nil {
		c.gate.Reset()
	}
	if c.cfg.Mask != nil {
		_, v.MaskStop = c.cfg.Mask.Test(f, c.posFrac(), c.cur.Mode == hal.Average, c.maskBasis())
	}
	if b := c.cfg.Bode; b != nil && b.Armed() {
		b.Mu.Lock()
		b.Inverted = c.inverted
		b.Mu.Unlock()
		b.Frame(sample.View8Frame(f), c.voltsDiv, c.cur.Mode == hal.PeakDetect)
	}
	c.times.proc = time.Now()
	c.turnTaken(f, c.times.proc.Sub(reading), unread)
	return f, v, true
}

// readAgain reads w again while its read, which gave f and err, fails and may
// yet do: the record is still in the board, and a SINGLE's event may not come
// again.
// TRLC-LINKS: REQ-DSO-001, REQ-DSO-1003
func (c *HALCycle) readAgain(ctx context.Context, w hal.Window, f *sample.Frame, err error) (*sample.Frame, error) {
	for try := 1; err != nil && !errors.Is(err, errNoSlot) && try < stoppedTries && ctx.Err() == nil; try++ {
		if _, no := hal.AsRefusal(err); no {
			break
		}
		c.captureFailed(failRead, "readout", err)
		c.Beat()
		f, err = c.read(ctx, w)
	}
	return f, err
}

// sayTrigger says what the hardware trigger of the capture just read, whose
// status is st, came to: triggered when it stands, and when its record shows no
// edge there what a capture without one is, waiting or AUTO's free run.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func (c *HALCycle) sayTrigger(st hal.Status, stands bool) {
	switch {
	case !st.Triggered || st.Forced:
	case stands:
		c.inst.SetRun(instrument.Triggered)
	case c.cur.Sweep == hal.Auto && !c.cur.Single:
		c.inst.SetRun(instrument.AutoRun)
	default:
		c.inst.SetRun(instrument.Armed)
	}
}

// The live picture of a board that reads it reduced (RawAccess.WholeMost)
// while the frequency response or the average needs its samples.
const (
	// samplesAlways is the samples, over every channel, up to which each
	// live picture is read as samples for them.
	samplesAlways = 1_000_000
	// samplesEvery is the least time from one longer picture's read as
	// samples for the response to the next: the envelopes between keep the
	// picture live.
	samplesEvery = 500 * time.Millisecond
)

// reduces reports a board that reads its live picture reduced and its long
// stopped records as envelopes (RawAccess.WholeMost).
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-1003
func (c *HALCycle) reduces() bool {
	_, ok := c.recordReader()
	return ok && c.b.Profile().RawAccess.WholeMost > 0
}

// liveEnvelope reports that this pass reads the screen window q, of n
// channels, as a peak envelope: unless a lease or the filter needs the
// samples. A lease gets samples in every pass, however long the window: its
// holders (a bus search, the spectrum, the bus list) read the newest frame,
// more than once, and take an envelope between for the record's own. The
// software average and the precision mode need samples too, as does the
// frequency response on a board that reads its picture reduced (reduces); a window of more than
// samplesAlways (on a board with little memory slotMin) comes as samples to the
// response once in samplesEvery, and its average is that of its envelopes,
// whose memory the record does not set.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-012, REQ-DSO-1003
func (c *HALCycle) liveEnvelope(sr hal.ScreenReader, q hal.ScreenRequest, n int) bool {
	if c.need != (instrument.RecordNeed{}) || c.eresLen > 1 {
		return false
	}
	bode := c.cfg.Bode != nil && c.cfg.Bode.Armed()
	fine := c.avg.on || c.cur.Mode == hal.HighRes // the average, or the precision words
	if !fine && (!bode || !c.reduces()) {
		return true
	}
	q.Envelope = false
	w, err := sr.ScreenWindow(q)
	if err != nil {
		return false // Frame's own request reports it
	}
	span := w.Span
	if span <= 0 {
		span = int64(c.plan.WinSamples)
	}
	most := int64(samplesAlways)
	if c.mem.store != nil {
		most = slotMin
	}
	if span*int64(n) <= most {
		return false
	}
	return fine || time.Since(c.lastRaw) < samplesEvery
}

// sortPairs puts an envelope's pairs as (min, max): the average of a value
// is then of minima or of maxima, not of whichever came first.
// TRLC-LINKS: REQ-DSO-012
func sortPairs(f *sample.Frame) {
	if f.Content != sample.PeakPairs || !f.Flags.Has(sample.Ordered) {
		return
	}
	for i := range f.Traces {
		t := &f.Traces[i]
		for k := 0; k+1 < len(t.Codes16); k += 2 {
			t.Codes16[k], t.Codes16[k+1] = min(t.Codes16[k], t.Codes16[k+1]), max(t.Codes16[k], t.Codes16[k+1])
		}
		for k := 0; k+1 < len(t.Codes8); k += 2 {
			t.Codes8[k], t.Codes8[k+1] = min(t.Codes8[k], t.Codes8[k+1]), max(t.Codes8[k], t.Codes8[k+1])
		}
	}
	f.Flags.Set(sample.Ordered, false)
}

// read reads window w of every enabled channel of the stored record into
// one frame: one window a channel on a board that reads one channel a
// window.
// TRLC-LINKS: REQ-DSO-001, REQ-DSO-1003
func (c *HALCycle) read(ctx context.Context, w hal.Window) (*sample.Frame, error) {
	on := c.cur.Request().Channels
	var ws []hal.Window
	if lim := c.b.Readout().Limits(); lim.ChannelsPerWindow == 1 {
		for _, ch := range on {
			x := w
			x.Channels = []int{ch}
			ws = append(ws, x)
		}
	} else {
		w.Channels = on
		ws = []hal.Window{w}
	}
	fs := make([]*sample.Frame, len(ws))
	for i := range fs {
		fs[i] = &sample.Frame{}
	}
	c.inst.SetBusy("reading") // the loading indicator of a long read (a progress the board reports)
	if err := c.b.Readout().Read(ctx, hal.ReadRequest{Record: c.from, Windows: ws, Store: c.mem.store}, fs, c.reading); err != nil {
		for _, f := range fs {
			f.Store.Drop()
		}
		c.inst.SetBusy("")
		return nil, err
	}
	c.inst.SetBusy("processing") // until the pass is done
	f := fs[0]
	for _, g := range fs[1:] {
		f.Traces = append(f.Traces, g.Traces...)
	}
	stampProbes(f, c.cur)
	placeChannels(f, len(c.cur.Channels))
	if w.Points > 0 && f.Store.Held() { // reduced in the slot it was read into: a few points of it are left
		g := &sample.Frame{}
		g.CopyFrom(f)
		f.Store.Drop()
		f = g
	}
	return f, nil
}

// stampProbes states in f's traces the probe factors of the settings s they
// were captured with.
// TRLC-LINKS: REQ-DSO-015
func stampProbes(f *sample.Frame, s instrument.State) {
	for i := range f.Traces {
		if t := &f.Traces[i]; t.Ch >= 0 && t.Ch < len(s.Channels) {
			t.Probe = s.Channels[t.Ch].Probe
		}
	}
}

// reading is a long read's service between its pieces: the board's
// housekeeping, and the heartbeat, for a piece read is progress.
// TRLC-LINKS: REQ-DSO-001, REQ-DSO-294
func (c *HALCycle) reading() {
	c.Beat()
	c.b.Platform().Service()
}

// placeChannels puts frame f's traces in channel order, one a channel of
// the n the scope has: the frame's readers take trace i as channel i. A
// channel off, which the board did not read, gets a flat trace at the
// format's centre, as long as the others, that nothing shows; beside a record
// of a slot's length, a trace without samples (sample.Trace.Absent).
// TRLC-LINKS: REQ-DSO-001, REQ-DSO-1003
func placeChannels(f *sample.Frame, n int) {
	if len(f.Traces) == 0 || len(f.Traces) >= n {
		return
	}
	have := f.Traces
	placed := make([]sample.Trace, n)
	got := make([]bool, n)
	for _, t := range have {
		if t.Ch >= 0 && t.Ch < n && !got[t.Ch] {
			placed[t.Ch], got[t.Ch] = t, true
		}
	}
	tmpl := have[0]
	for ch := range placed {
		if got[ch] {
			continue
		}
		t := sample.Trace{Ch: ch, Format: tmpl.Format, PrecisionFrac: tmpl.PrecisionFrac, Valid: tmpl.Valid, Scale: tmpl.Scale, CodesPerDiv: tmpl.CodesPerDiv, Held: tmpl.Held, Unread: true}
		mid := tmpl.Format.Mid
		if tmpl.Valid > slotMin/2 && len(tmpl.Min8) == 0 {
			placed[ch] = t
			continue
		}
		if tmpl.Format.Storage == sample.U16 {
			t.Codes16 = slices.Repeat([]uint16{uint16(mid)}, len(tmpl.Codes16)) //nolint:gosec // G115: a code of the format
		}
		if len(tmpl.Codes8) > 0 {
			t.Codes8 = slices.Repeat([]uint8{tmpl.Format.Code8(mid)}, len(tmpl.Codes8))
		}
		if len(tmpl.Min8) > 0 {
			t.Min8 = slices.Repeat([]uint8{tmpl.Format.Code8(mid)}, len(tmpl.Min8))
			t.Max8 = slices.Clone(t.Min8)
		}
		placed[ch] = t
	}
	f.Traces = placed
}

// posFrac is the trigger's place across the screen in the committed
// state: the screen centre sits DelayS after it.
// TRLC-LINKS: REQ-DSO-014
func (c *HALCycle) posFrac() float64 { return posFracOf(c.cur, divsH(c.b.Profile())) }

// posFracOf is the trigger's place across a screen of divs divisions in
// state s.
// TRLC-LINKS: REQ-DSO-014
func posFracOf(s instrument.State, divs int) float64 {
	if !(s.TimeDivS > 0) {
		return .5
	}
	return .5 - s.DelayS/(float64(divs)*s.TimeDivS)
}

// serialRoom is the samples a record planned as plan holds before the
// trigger beyond the screen's share, for state s's serial trigger: the
// FPGA's matcher fires at the match's end, so the record holds the match
// (its units, at most half the record) before it; 0 without a serial
// trigger.
// TRLC-LINKS: REQ-DSO-013
func serialRoom(s instrument.State, plan hal.Plan) int {
	if s.SerialMode == 0 || s.Serial.Proto <= 0 || !(plan.SampleS > 0) || plan.WinSamples <= 0 {
		return 0
	}
	unit := SerialUnitSamples(s.Serial, plan.SampleS, float64(s.Serial.SPIClockHz))
	if unit <= 0 {
		return 0
	}
	return min(max(1, len(PatternOf(s.Serial)))*unit, max(plan.Depth/2, 0))
}

// serialWindowRoom is the samples the screen's window reads before the
// screen's share for state s's serial trigger: the match and two units
// more, at least a sixteenth of the screen, at most two screens (a quarter
// screen when a unit is not known); the record's start bounds it, and the
// window keeps its length after the trigger then.
// TRLC-LINKS: REQ-DSO-013
func serialWindowRoom(s instrument.State, plan hal.Plan) int {
	screen := plan.WinSamples
	unit := SerialUnitSamples(s.Serial, plan.SampleS, float64(s.Serial.SPIClockHz))
	if unit <= 0 {
		return screen / 4
	}
	return min(2*screen, max(screen/16, (max(1, len(PatternOf(s.Serial)))+2)*unit))
}

// preRoom is the samples the screen's window reads before the screen's
// share: the room the record holds for the serial trigger running on the
// board, a video line's sync before the line the qualifier fired on.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-011
func (c *HALCycle) preRoom() int {
	switch {
	case c.cur.SerialMode != 0 && c.gate == &c.gates[0] && c.plan.SampleS > 0 && c.plan.WinSamples > 0:
		return serialWindowRoom(c.cur, c.plan)
	case c.cur.SerialMode == 0 && c.cur.Trigger.Type == instrument.TrigVideo && c.plan.SampleS > 0:
		return int(videoSyncS / c.plan.SampleS)
	}
	return 0
}

// videoSyncS is a video line sync's width, read before the line.
const videoSyncS = 8e-6

// Liveness is AUTO's rule for the captures a protocol or zone trigger the
// board runs did not qualify (the board's AUTO forced them): held, but one
// goes through every fallback holds or once AutoLiveMax has passed since
// the last publish, so an AUTO display never freezes on a bus that does
// not match. Every other trigger, and one running free, shows each frame, but
// for a short while after one that is averaged (average.holds).
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-013, REQ-DSO-014
func (c *HALCycle) Liveness() bool {
	if c.avg.holds(time.Now()) {
		return false
	}
	if c.gate == nil {
		return true
	}
	fallback := SerialFallback
	if c.gate == &c.gates[1] {
		fallback = ZoneFallback
	}
	return c.gate.Due(fallback, func() time.Time { return c.pubAt }, time.Now)
}

// Publish numbers a shown frame (Frame.Seq, from 1: a consumer waits for
// the frame after the one it holds) and hands it to the instrument, the
// cycle's consumer and the Publish hook.
// TRLC-LINKS: REQ-DSO-007, REQ-DSO-020
func (c *HALCycle) Publish(f *sample.Frame, v Verdict, publish bool) {
	c.inst.CountFrame(publish, publish && v.Qualified && c.cur.SerialMode != 0, time.Now())
	if !publish {
		return
	}
	c.seq++
	f.Seq, f.CaptureGen, f.ScaleGen = c.seq, c.cur.CaptureGen, c.cur.ScaleGen
	c.pubAt = time.Now()
	l := f
	if f.Store.Held() {
		g := *f
		g.Store = f.Store.Share(sample.HeldByCapture)
		l = &g
	}
	c.mu.Lock()
	if c.latest != nil && c.latest != c.consumed {
		c.latest.Store.Drop() // no consumer took it
	}
	c.latest, c.fresh, c.latestAt = l, true, c.pubAt
	c.mu.Unlock()
	select {
	case c.news <- struct{}{}:
	default: // the consumer has not taken the last notice yet: it finds this frame
	}
	c.inst.Published(f)
	if c.cfg.Publish != nil {
		c.cfg.Publish(f)
	}
}

// Done ends the pass's loading indicator and states its stage times.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-127, REQ-DSO-168
func (c *HALCycle) Done(doneAt time.Time, prevPace time.Duration) {
	c.mem.live(nil)
	c.inst.SetBusy("")
	c.inst.SetFrameStages(c.times.stages(doneAt, prevPace))
}

// Pacing is the display's share of a core the board shares with it
// (halpace.go); the board holds off itself.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-168
func (c *HALCycle) Pacing() (holdoff, display time.Duration) { return 0, time.Duration(c.pace.Load()) }

// Beat advances the heartbeat: the loop calls it at every poll of a
// wait and every slice of a pacing hold, a board's LONG work between its
// steps (hal.BeatBoard), a board session's long step (its host's Beat).
// TRLC-LINKS: REQ-DSO-001, REQ-DSO-294
func (c *HALCycle) Beat() {
	c.beats.Add(1)
	if c.cfg.OnBeat != nil {
		c.cfg.OnBeat()
	}
}

// Beats is the heartbeat: the commit points served (one a pass, one a
// poll of a wait), the loop's beats and the beats of LONG work. It stands
// still while nothing progresses: a pass that hangs, a wait that never
// polls again, LONG work stuck inside a step. ANY.
// TRLC-LINKS: REQ-DSO-001, REQ-DSO-294
func (c *HALCycle) Beats() uint64 { return c.beats.Load() }

// Running reports the committed run.
// TRLC-LINKS: REQ-DSO-008
func (c *HALCycle) Running() bool { return c.running }

// SingleArmed reports a single shot running.
// TRLC-LINKS: REQ-DSO-011
func (c *HALCycle) SingleArmed() bool { return c.running && c.cur.Single }

// SingleGen counts the SINGLE presses: a capture whose record was ready
// before a press does not complete its shot.
// TRLC-LINKS: REQ-DSO-011
func (c *HALCycle) SingleGen() uint64 { return c.inst.Shots() }

// TakeForce takes the instrument's pending forced trigger, or the one that
// ends a capture a STOP landed in (halstopped.go).
// TRLC-LINKS: REQ-DSO-011
func (c *HALCycle) TakeForce() bool { return c.stopForceDue() || c.inst.TakeForce() }

// ForcePending looks at the instrument's pending forced trigger.
// TRLC-LINKS: REQ-DSO-011
func (c *HALCycle) ForcePending() bool { return c.inst.ForcePending() }

// StopOnFail stops the run on a mask failure with stop-on-fail; an armed
// single shot stays armed.
// TRLC-LINKS: REQ-DSO-014
func (c *HALCycle) StopOnFail() { c.stopRun(false) }

// SingleDone stops the run once the single shot's frame is published: the
// shot is spent.
// TRLC-LINKS: REQ-DSO-011
func (c *HALCycle) SingleDone(Verdict) { c.stopRun(true) }

// stopRun stops the acquisition and the run (OwnerStop: whatever else a
// controller changed meanwhile stays). A stop that is not the shot's own
// (a failed mask test) leaves an armed shot armed.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func (c *HALCycle) stopRun(spent bool) {
	_ = c.b.Acquirer().Stop()
	c.inst.OwnerStop(spent)
	c.want.ok = false // OwnerStop wrote the wanted state without a new generation
	for _, s := range []*instrument.State{&c.cur, &c.good} {
		s.Running = false
		if spent {
			s.Single = false
		}
	}
	c.running = false
}

// commitTries is how many commits of a state may fail before the board is
// taken to refuse it, commitPause the longest pause between two.
const (
	commitTries = 5
	commitPause = time.Second
)

// commitFault is a state the board has not taken for another reason than a
// refusal (a bus error): it is committed again after a pause that grows.
type commitFault struct {
	n    int       // the commits that failed in a row; 0: none
	gen  uint64    // the state's generation
	at   time.Time // not again before
	told bool      // the state was given up and the user told: the last good one is committed until the board takes it
}

// commitFailed notes a commit of generation gen that failed: the board and the
// state do not agree, so the next pass that is due commits again.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-1001
func (c *HALCycle) commitFailed(gen uint64, err error) {
	f := &c.fault
	f.n, f.gen, c.gen = f.n+1, gen, 0
	f.at = time.Now().Add(min(c.cfg.IdleWait<<min(f.n, 10), commitPause))
	if f.told {
		c.ArmFailed(err) // nothing can be captured until the board takes a state
		return
	}
	c.cfg.Logf("settings: %v (trying again)", err)
}

// commitState commits s, or on a refusal the last state the board took,
// and reports what was applied to the instrument. Any other error is the
// board's and not the setting's: s stays wanted and is committed again
// (commitFault), and is given up as if refused only after commitTries. A
// state the board did not take is never noted as applied.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-1001
func (c *HALCycle) commitState(s instrument.State, gen uint64) {
	f := &c.fault
	if f.n > 0 && f.gen == gen && time.Now().Before(f.at) {
		return
	}
	if f.gen != gen {
		*f = commitFault{} // another state: its own tries
	}
	applied, err := c.commit(s)
	if err != nil {
		if _, refused := hal.AsRefusal(err); !refused && f.n < commitTries-1 {
			c.commitFailed(gen, err)
			return
		}
		// The board refused: go back to the last state it took.
		if !f.told {
			c.cfg.Logf("settings refused: %v", err)
			c.inst.Refused(err)
		}
		if applied, err = c.commit(c.good); err != nil {
			c.inst.Applied(c.good, gen)
			c.want.ok = false
			f.told = true
			c.commitFailed(gen, err)
			return
		}
	}
	*f = commitFault{}
	if c.cfg.Mask != nil && applied.Running && !c.cur.Running && !applied.Single {
		c.cfg.Mask.ResumeRun() // RUN releases a stop-on-fail latch; a SINGLE leaves it shown
	}
	if !applied.Trigger.Equal(c.cur.Trigger) || applied.TimeDivS != c.cur.TimeDivS || applied.Mode != c.cur.Mode {
		c.inst.ClearNoiseTriggers()
	}
	if applied.SerialMode != 0 && c.cur.SerialMode == 0 {
		c.inst.ResetSerialMatches() // the serial trigger armed anew
	}
	if c.counter != nil && (c.gen == 0 || applied.Trigger.Source() != c.cur.Trigger.Source()) {
		c.counterAt = time.Time{}
		c.inst.SetHardwareCounter(-1, sample.Counters{})
	}
	c.cur, c.good, c.gen = applied, applied, gen
	c.running = applied.Running
	c.settle.last = false // the record there was is of the setting before
	c.sayPeak()
	c.inst.Applied(applied, gen)
	c.want.ok = false // Applied wrote the wanted state without a new generation
	c.inst.SetRun(instrument.Armed)
}

// commit stages s on the board in the order the HAL requires and returns
// what the board applied (snapped values).
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-1001
func (c *HALCycle) commit(s instrument.State) (instrument.State, error) {
	s = s.Clone()
	for ch := range s.Channels {
		got, err := c.b.FrontEnd().Set(ch, s.Channels[ch])
		if err != nil {
			return s, err
		}
		s.Channels[ch] = got
	}
	req, plan, err := c.stage(s)
	if _, refused := hal.AsRefusal(err); refused && c.need != (instrument.RecordNeed{}) {
		// what a reader asks of the records is no setting: the scope captures without
		c.cfg.Logf("settings: %v (without what a reader of the records asks)", err)
		need := c.need
		c.need = instrument.RecordNeed{}
		req, plan, err = c.stage(s)
		c.need = need
	}
	if err != nil {
		return s, err
	}
	c.plan = plan
	c.sayThinned(s, req)
	err = c.programTrigger(s)
	note := hiddenUse(s)
	if rn, ok := c.b.Acquirer().(hal.RateNoter); ok && note == "" {
		note = rn.RateNote()
	}
	c.inst.SetRateNote(note)
	return s, err
}

// stage plans state s with the record need c.need and configures the board for it.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-010, REQ-DSO-1001
func (c *HALCycle) stage(s instrument.State) (hal.Request, hal.Plan, error) {
	req := c.request(s)
	req.Trigger = new(s.WantedSpec()) // planned before it is programmed: not the one wanted by then
	plan, err := c.b.Planner().Plan(req)
	if err != nil {
		return req, plan, err
	}
	if room := serialRoom(s, plan); room > 0 {
		// a serial trigger fires at its match's end: the record holds the
		// match before it, where the board takes such room
		req.PretrigRoom = room
		if p, err := c.b.Planner().Plan(req); err == nil {
			plan = p
		}
	}
	return req, plan, c.b.Acquirer().Configure(plan)
}

// peakWhy is why the board's record of request r, asked for in peak detect,
// would hold picked samples and no extremes: the board's own reason, or a
// plain one where its plan only shows it. "" where peak detect is true, which
// it is as well where every sample is recorded.
// TRLC-LINKS: REQ-DSO-012
func (c *HALCycle) peakWhy(r hal.Request) string {
	const picks = "not available at this time/div: one sample of many is kept"
	p, err := c.b.Planner().Plan(r)
	var no *hal.Refusal
	switch {
	case errors.As(err, &no) && no.Feature == hal.ModeRefusal:
		return no.Reason
	case err == nil && p.Instead != nil:
		return p.Instead.Reason
	case err == nil && p.AcqDecim > 1 && p.Content.Has(sample.RawDecimated):
		return picks
	}
	return ""
}

// unpeaked is the request r with a normal record in place of a peak detect the
// board does not do at this timebase (sayPeak says it).
// TRLC-LINKS: REQ-DSO-012
func (c *HALCycle) unpeaked(r hal.Request) hal.Request {
	if r.Mode == hal.PeakDetect && c.peakWhy(r) != "" {
		r.Mode = hal.Normal
	}
	return r
}

// sayPeak keeps the instrument told why peak detect is not to be had at the
// committed state, chosen or not: the choice shows it, and no readout calls
// picked samples extremes. A chosen one that comes to be so is said once.
// TRLC-LINKS: REQ-DSO-012
func (c *HALCycle) sayPeak() {
	why := c.peakWhy(c.peakRequest())
	c.inst.SetPeakWhy(why, c.cur.TimeDivS)
	if c.cur.Mode != hal.PeakDetect {
		why = ""
	}
	if why != "" && c.noPeak == "" {
		c.inst.Refused(hal.Refuse("peak detect", why))
	}
	c.noPeak = why
}

// sayPeakNote keeps the instrument told what the trigger does not see in peak
// detect, which a board may know only once a capture is armed, and says it once
// each time peak detect is switched on.
// TRLC-LINKS: REQ-DSO-012
func (c *HALCycle) sayPeakNote() {
	n, ok := c.b.Acquirer().(hal.PeakNoter)
	if !ok {
		return
	}
	note := n.PeakNote()
	c.inst.SetPeakNote(note)
	switch {
	case c.cur.Mode != hal.PeakDetect:
		c.peakTrig = ""
	case note != "" && note != c.peakTrig:
		c.peakTrig = note
		c.inst.Refused(hal.Refuse("trigger in peak detect", note))
	}
}

// peakRequest is the committed state's request in peak detect.
// TRLC-LINKS: REQ-DSO-012
func (c *HALCycle) peakRequest() hal.Request {
	r := c.cur.Request()
	r.Mode, r.Trigger = hal.PeakDetect, new(c.cur.WantedSpec())
	if c.rolls() {
		r.Mode, r.Peaks = hal.RollMode, true
	}
	return r
}

// peakAgainEvery is how often a peak detect that is not to be had is asked for.
const peakAgainEvery = time.Second

// peakAgain reports that the peak detect chosen, which the board did not have
// when the state was committed, is to be had now: the memory for it is back.
// TRLC-LINKS: REQ-DSO-012
func (c *HALCycle) peakAgain() bool {
	if c.noPeak == "" || !c.running || c.rolls() || time.Now().Before(c.peakAt) {
		return false
	}
	c.peakAt = time.Now().Add(peakAgainEvery)
	return c.peakWhy(c.peakRequest()) == ""
}

// sayThinned says it, once each time the average or the enhanced resolution is
// switched on, when the board takes a coarser record for it than the timebase's
// own, and of the precision, when the live picture is an envelope (liveEnvelope).
// TRLC-LINKS: REQ-DSO-012, REQ-DSO-295, REQ-DSO-1001
func (c *HALCycle) sayThinned(s instrument.State, req hal.Request) {
	name := ""
	switch {
	case c.mem.store != nil && s.Mode == hal.HighRes && s.Precision && s.Running && c.plan.WinSamples*len(req.Channels) > slotMin:
		if c.thinned != "precision" {
			c.thinned = "precision"
			c.inst.Refused(hal.Refuse("precision of the running picture", "the screen's samples do not fit the memory: it is drawn of their extremes; a faster time/div or a lower rate has the filter"))
		}
		return
	case c.mem.store == nil || req.ScreenSamples == 0:
	case c.avg.on:
		name = "average"
	case c.eresLen > 1 && s.Running && !s.Single:
		name = "enhanced resolution"
	}
	if name == "" {
		if !c.avg.on && c.eresLen <= 1 {
			c.thinned = ""
		}
		return
	}
	req.ScreenSamples, req.Trigger = 0, nil
	if own, err := c.b.Planner().Plan(req); err != nil || own.AcqDecim >= c.plan.AcqDecim || c.thinned == name {
		return
	}
	c.thinned = name
	c.inst.Refused(hal.Refuse(name+" of the whole record", fmt.Sprintf("it does not fit the memory: works on %d samples a screen", c.plan.WinSamples)))
}

// busRateNote is what a channel that is off is sampled for, in
// hal.RateNoter's words: a bus trigger that decodes two lines.
const busRateNote = "bus trigger"

// hiddenUse is busRateNote when a channel that is off is sampled in state s
// (State.Sampled), else "".
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-013, REQ-DSO-300
func hiddenUse(s instrument.State) string {
	for ch := range s.Channels {
		if !s.Channels[ch].On && s.Sampled(ch) {
			return busRateNote
		}
	}
	return ""
}

// request is what the planner is asked for in state s: the state's own
// request, as deep as the leased record need asks (RecordNeed) within the
// board's record. A need the timebase cannot serve at the full rate gets
// the finest record the board holds. A need that is all its readers read
// (RecordNeed.Enough) asks a running scope's board for about that many
// samples a screen (ScreenSamples).
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-010
func (c *HALCycle) request(s instrument.State) hal.Request {
	r, avg := c.averaged(s.Request(), s.Averages)
	if !avg {
		c.avg.drop()
	}
	c.avg.on = avg
	r, c.eresLen = c.eresed(r, s)
	r.Trigger = new(s.WantedSpec())
	r = c.unpeaked(r)
	r.Trigger = nil
	r.PretrigFrac = min(1, max(0, posFracOf(s, divsH(c.b.Profile())))) // the record's share before the trigger is the screen's
	n := c.need
	if avg || c.eresLen > 1 && s.Running && !s.Single {
		r.ScreenSamples = c.modeSamples()
	}
	p := c.b.Profile()
	deepest := p.MaxDepth
	if p.RawAccess.MaxDepth > 0 && (deepest <= 0 || p.RawAccess.MaxDepth < deepest) {
		deepest = p.RawAccess.MaxDepth
	}
	if deepest <= 0 {
		return r
	}
	want := n.Samples
	if n.SampleS > 0 && s.TimeDivS > 0 {
		want = max(want, int(math.Ceil(s.TimeDivS*float64(divsH(p))/n.SampleS)))
	}
	if pl, err := c.b.Planner().Plan(r); n.FullRate && err == nil && pl.AcqDecim <= 1 {
		n.FullRate = false // the record is at the full rate already: it stays as deep
	}
	if n.FullRate {
		// the screen at the full rate and half a screen more, when the
		// deepest record holds it at the full rate; a timebase no record
		// holds at the full rate keeps its record (the eye and
		// super-resolution say which timebase serves them)
		full := r
		full.Depth = deepest
		if pl, err := c.b.Planner().Plan(full); err == nil && pl.AcqDecim <= 1 {
			want = max(want, pl.WinSamples*3/2)
		}
	}
	if want > r.Depth {
		deeper := r
		deeper.Depth = min(want, deepest)
		// A board whose decimated record holds fewer samples than its
		// deepest full-rate one refuses that depth at a slow timebase: the
		// request then asks for the record the timebase has.
		if _, err := c.b.Planner().Plan(deeper); err != nil {
			if pl, err := c.b.Planner().Plan(r); err == nil && pl.Depth > r.Depth {
				deeper.Depth = min(deeper.Depth, pl.Depth)
			} else {
				deeper = r
			}
		}
		r = deeper
	}
	// a single shot keeps the board's record, however little a lease reads
	// of it: SINGLE is what is looked at later
	if c.need.Enough && !c.need.FullRate && !s.Single && s.Running {
		r.ScreenSamples = max(want, r.ScreenSamples)
		if n.SampleS > 0 && s.TimeDivS > 0 {
			// a board decimates by powers of two until a screen fits the
			// count: twice it, so that none is sampled coarser than SampleS
			r.ScreenSamples = max(n.Samples, 2*want, r.ScreenSamples)
		}
	}
	return r
}

// modeScreen is the samples a screen that a running average or
// enhanced-resolution filter works on, on a board with little memory: a
// screen's detail many times over, and a sum or a filtering of them takes a
// small part of a picture's time.
const modeScreen = 16 << 10

// modeSamples is the ScreenSamples of a record that is averaged or filtered
// live: modeScreen on a board with little memory (Budget.RecordSlots), whose
// whole record would take too long and too much, else 0, the board's record.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-012, REQ-DSO-295
func (c *HALCycle) modeSamples() int {
	if c.mem.store == nil {
		return 0
	}
	return modeScreen
}

// divsH is the screen's horizontal divisions (10 when the profile leaves
// it out).
// TRLC-LINKS: REQ-DSO-008
func divsH(p hal.Profile) int {
	if p.Display.DivsH > 0 {
		return p.Display.DivsH
	}
	return 10
}

// stopArmed stops an armed acquisition.
// TRLC-LINKS: REQ-DSO-008
func (c *HALCycle) stopArmed() {
	if c.b.Acquirer().State() == hal.Armed {
		_ = c.b.Acquirer().Stop()
	}
}

// held waits up to IdleWait for HALConfig.Hold and reports that it still
// holds the captures.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-089
func (c *HALCycle) held(ctx context.Context) bool {
	if c.cfg.Hold == nil {
		return false
	}
	t := time.NewTimer(c.cfg.IdleWait)
	defer t.Stop()
	select {
	case <-c.cfg.Hold:
		c.cfg.Hold = nil
		return false
	case <-ctx.Done():
	case <-t.C:
	}
	return true
}

// idle waits IdleWait or until ctx ends.
// TRLC-LINKS: REQ-DSO-008
func (c *HALCycle) idle(ctx context.Context) {
	t := time.NewTimer(c.cfg.IdleWait)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// voltsDiv is the V/div at the probe tip of the range channel ch's codes are
// on in the committed state (1 past the scope's channels), as the frequency
// response compares gains.
// TRLC-LINKS: REQ-DSO-066
func (c *HALCycle) voltsDiv(ch int) float64 {
	if v := c.rangeV(ch); v > 0 {
		return v
	}
	return 1
}

// inverted reports that channel ch is shown inverted in the committed state.
// TRLC-LINKS: REQ-DSO-066
func (c *HALCycle) inverted(ch int) bool {
	return ch >= 0 && ch < len(c.cur.Channels) && c.cur.Channels[ch].Invert
}

// rangeV is the V/div at the probe tip of the analog range channel ch's codes
// are on in the committed state (hal.RangeV); 0 past the scope's channels.
// TRLC-LINKS: REQ-DSO-015
func (c *HALCycle) rangeV(ch int) float64 {
	if ch < 0 || ch >= len(c.cur.Channels) {
		return 0
	}
	return hal.RangeV(c.b.FrontEnd(), ch, c.cur.Channels[ch])
}

// passTimes are a pass's stage boundaries: its arm, the capture armed,
// the record ready, read, its detail windows read, its processing done.
type passTimes struct {
	arm, armed, ready, read, detail, proc time.Time
}

// stages is the pass's stage times, ending at doneAt; a stage the pass
// did not reach (a stopped record shown again: no arm, no wait) is 0.
// TRLC-LINKS: REQ-DSO-127
func (t passTimes) stages(doneAt time.Time, prevPace time.Duration) instrument.FrameStages {
	span := func(a, b time.Time) time.Duration {
		if a.IsZero() || b.IsZero() || b.Before(a) {
			return 0
		}
		return b.Sub(a)
	}
	read, detail, proc := t.read, t.detail, t.proc
	if read.IsZero() { // a stopped record shown again: its read is the pass
		read, detail = proc, proc
	}
	return instrument.FrameStages{
		Arm: span(t.arm, t.armed), Wait: span(t.armed, t.ready), Read: span(t.ready, read),
		Detail: span(read, detail), Proc: span(detail, proc), Post: span(proc, doneAt), PrevPace: prevPace,
	}
}

// noteSymbols states the protocol trigger's matches during the record
// just ready, from the board's match counter (-1: no counter, or no
// serial trigger armed), and how long it was armed.
// TRLC-LINKS: REQ-DSO-013
func (c *HALCycle) noteSymbols(armed time.Duration) {
	n := int64(-1)
	if c.symbolsAt.ok {
		if m, ok := c.b.Trigger().Matches(); ok {
			n = int64((m.Matches - c.symbolsAt.n) & 0xffff)
		}
	}
	c.inst.SetSymbolMatches(n, armed)
}

// armSymbols reads the protocol trigger's match counter before a capture
// with the serial trigger armed (noteSymbols).
// TRLC-LINKS: REQ-DSO-013
func (c *HALCycle) armSymbols() {
	c.symbolsAt.ok = false
	if c.cur.SerialMode == 0 {
		return
	}
	if m, ok := c.b.Trigger().Matches(); ok {
		c.symbolsAt.n, c.symbolsAt.ok = m.Matches, true
	}
}

// wanted is the instrument's wanted state and its generation, cloned once
// a generation: a generation moves with every controller's change, and the
// owner's own writes without one (Applied, OwnerStop) drop the copy. The
// state is shared: a caller clones it before changing it.
// TRLC-LINKS: REQ-DSO-008
func (c *HALCycle) wanted() (instrument.State, uint64) {
	if g := c.inst.Generation(); c.want.ok && g == c.want.gen {
		return c.want.s, g
	}
	s, g := c.inst.Wanted()
	c.want.s, c.want.gen, c.want.ok = s, g, true
	return s, g
}
