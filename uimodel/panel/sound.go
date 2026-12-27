// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/sound"
	"github.com/labeth/open-dso-core/uimodel"
)

// SOUND (ADR-SOUND) on the scope's side: the settings the LCD, the web page
// and the phone share, and the service that reads the audio stream for what
// runs on the instrument itself: the LCD's SOUND view (tuner, meters, the
// readout pages, the cycle trace), the V/oct table, the drift log, the
// gate-armed envelope capture and the edge marks the FPGA puts in the
// stream. It reads only while something needs it, so an idle SOUND costs
// nothing; the web page and the phone analyse their own copy of the stream
// in the browser.

// SoundSettings is uimodel.SoundSettings.
type SoundSettings = uimodel.SoundSettings

// The LCD's readout pages, the Adjust knob's order.
const (
	soundPageMod = iota
	soundPageADSR
	soundPageAB
	soundPageHarm
	soundPageVOct
	numSoundPages
)

// soundPageNames name the pages.
var soundPageNames = [numSoundPages]string{"MODULATION", "ENVELOPE", "A/B", "HARMONICS", "V/OCT"}

// defaultSoundSettings are the power-on choices.
// TRLC-LINKS: REQ-DSO-273
func defaultSoundSettings() SoundSettings {
	return SoundSettings{A4: 440, Ref: "dbu", Cycles: 2, Gate: -1, GateV: 0.1, PreS: 1, PostS: 4}
}

// cleanSoundSettings bounds every field on a scope of nch channels.
// TRLC-LINKS: REQ-DSO-273
func cleanSoundSettings(s SoundSettings, nch int) SoundSettings {
	if !(s.A4 >= 400 && s.A4 <= 480) {
		s.A4 = 440
	}
	s.Ch, s.ABIn = chMod(s.Ch, nch), chMod(s.ABIn, nch)
	if sound.PresetByID(s.Ref).ID != s.Ref {
		s.Ref = "dbu"
	}
	if s.Range != "bass" && s.Range != soundRangeHigh {
		s.Range = ""
	}
	s.Page = ((s.Page % numSoundPages) + numSoundPages) % numSoundPages
	if s.Cycles != 1 && s.Cycles != 4 {
		s.Cycles = 2
	}
	if s.Gate < -1 || s.Gate >= max(min(nch, maxChans), 2) {
		s.Gate = -1
	}
	if !(s.GateV >= -50 && s.GateV <= 50) {
		s.GateV = 0.1
	}
	s.PreS, s.PostS = engine.SoundTakeTimes(s.PreS, s.PostS)
	s.PreS, s.PostS = math.Round(s.PreS*1000)/1000, math.Round(s.PostS*1000)/1000
	return s
}

// soundRangeHigh is the SOUND range that shows the treble.
const soundRangeHigh = "high"

// soundEngine is the engine's audio stream (engine/sound_stream.go).
type soundEngine interface {
	LeaseSound(time.Duration)
	SoundInfo() engine.SoundInfo
	SoundLatest(n int, q1, q2 []uint16) engine.SoundBlock
	SoundRead(from uint64, maxN int, q1, q2 []uint16) engine.SoundBlock
	SetSoundMarks(engine.SoundMarkConfig)
	SoundMarksSince(from uint64) []engine.SoundMark
}

// ADSR capture states.
const (
	adsrIdle      = "idle"
	adsrArmed     = "armed"
	adsrCapturing = "capturing"
	adsrDone      = "done"
)

// adsrMaxS bounds a capture (the ring holds 17 s).
const adsrMaxS = 15.0

// soundCycleKeep is how many cycles the trace keeps for its persistence.
const soundCycleKeep = 6

// stripSeconds is the pitch strip's span.
const stripSeconds = 10.0

// voctMax bounds the V/oct table: the automatic points come every time the
// CV steps and holds (a sequencer looping all night), and every report
// copies and fits the table.
const voctMax = 128

// addVOct appends a V/oct point, the oldest going past voctMax (s.mu held).
// TRLC-LINKS: REQ-DSO-267
func (s *soundSvc) addVOct(p sound.VOctPoint) {
	s.voct = append(s.voct, p)
	if n := len(s.voct); n > voctMax {
		s.voct = append(s.voct[:0], s.voct[n-voctMax:]...)
	}
}

// soundTick is the service's period.
const soundTick = 125 * time.Millisecond

// SoundLevel is one channel's meter reading.
type SoundLevel struct {
	OK      bool    `json:"ok"`
	Vpp     float64 `json:"vpp"`
	RMS     float64 `json:"rms"`
	Peak    float64 `json:"peak"`
	DC      float64 `json:"dc"`
	CrestDB float64 `json:"crest_db"`
	DB      float64 `json:"db"`      // RMS against the reference
	PeakDB  float64 `json:"peak_db"` // the peak's sine-RMS equivalent against it
	Clip    bool    `json:"clip"`
}

// stripPoint is one pitch-strip reading.
type stripPoint struct {
	t, cents float64
	ok       bool
}

// soundSvc is the scope's SOUND service.
type soundSvc struct {
	c *Controller

	mu   sync.Mutex
	set  SoundSettings
	info engine.SoundInfo
	tick uint64 // service ticks run: the tuner and the meters take turns

	// Who wants it, until when: the LCD's view sets lcd, a web or phone page
	// wants the shared readouts (api) or the edge marks (marks).
	apiUntil   time.Time
	marksUntil time.Time
	lcd        bool

	// Who holds the acquisition. The audio stream takes the whole fabric, so
	// the last one to act wins: lcdWS says the LCD's workspace is SOUND (its
	// menu open or not), pageUntil that a web or phone page shows SOUND,
	// webUntil and phoneUntil that such a page holds the stream now (both may:
	// they share it), and lcdTook that
	// the LCD took the acquisition back with a key, which refuses the pages'
	// leases until one of them takes the scope again.
	lcdWS      bool
	pageUntil  time.Time
	webUntil   time.Time
	phoneUntil time.Time
	lcdTook    bool

	tuner   sound.Tuner
	hz      float64
	clarity float64
	strip   []stripPoint
	phase   float64 // the strobe's position, 0..1
	lastT   float64
	levels  [2]SoundLevel
	cv      float64 // the CV channel's mean (V/oct)
	fs      float64

	mod     sound.Modulation
	lfo     sound.LFO
	sb      sound.Sidebands
	ab      sound.AB
	harm    sound.HarmonicReport
	heavyAt time.Time
	sbAt    time.Time
	cycles  [][]float64 // newest last, volts
	cycle   sound.Cycle
	// the readouts: the median of the last cycles, refreshed twice a second
	// (each cycle's own figures jump from cycle to cycle)
	cycleHist    []sound.Cycle
	cycleShown   sound.Cycle
	cycleShownAt time.Time
	cycleAt      uint64 // the mark of the newest cycle drawn
	cycleWhy     string
	pane         soundPaneTraces // the cycles as the pane draws them
	look         soundLook       // what the volts kept were read through
	markLvl      int             // the level (code) asked for the cycle marks, -1 none
	markDown     bool            // the edge asked for them falls at the input: the channel is inverted
	markCh       int             // their channel and hysteresis (codes)
	markHyst     int

	adsr     string
	adsrWhy  string
	armedAt  uint64
	gateOn   uint64
	gateOff  uint64
	hasOff   bool
	adsrPeak float64
	armFloor float64 // the quietest level seen while armed: the source's own floor
	quietFor float64
	adsrRes  sound.ADSR
	adsrEnv  []float64
	adsrEFs  float64
	adsrFrom uint64

	voct  []sound.VOctPoint
	auto  sound.VOctAuto
	drift sound.Drift

	q1, q2 []uint16
	x      []float64
	t0     time.Time

	tv     soundTakeView // the take shown (sound_take.go)
	pushed bool          // the take settings reached the engine once
}

// newSoundSvc makes the service with the power-on settings.
// TRLC-LINKS: REQ-DSO-273
func newSoundSvc(c *Controller) *soundSvc {
	return &soundSvc{c: c, set: defaultSoundSettings(), adsr: adsrIdle, markLvl: -1, t0: time.Now()}
}

// engine is the controller's engine as an audio stream (nil without one).
// TRLC-LINKS: REQ-DSO-265
func (s *soundSvc) engine() soundEngine {
	e, _ := s.c.eng.(soundEngine)
	return e
}

// Settings returns SOUND's settings.
// TRLC-LINKS: REQ-DSO-273
func (s *soundSvc) Settings() SoundSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.set
}

// update changes the settings through fn (bounded after).
// TRLC-LINKS: REQ-DSO-273
func (s *soundSvc) update(fn func(*SoundSettings)) SoundSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.set
	fn(&s.set)
	s.set = cleanSoundSettings(s.set, s.c.nch)
	if s.set.Ch != old.Ch || s.set.Range != old.Range || s.set.Slow != old.Slow {
		s.tuner = sound.Tuner{Slow: s.set.Slow}
		s.strip, s.hz = nil, 0
		s.cycles, s.cycleHist, s.cycleShown = nil, nil, sound.Cycle{} // their figures are of the old signal
	}
	if s.set.Drift && !old.Drift {
		s.drift = sound.Drift{}
	}
	if s.set != old {
		s.tv.read = soundTakeRead{} // a take stands still: its readouts are of the old settings
	}
	s.pushTakeSettings(s.set)
	return s.set
}

// want marks a page's use of the shared readouts (api) or the edge marks
// for d.
// TRLC-LINKS: REQ-DSO-274
func (s *soundSvc) want(api, marks bool, d time.Duration) {
	s.mu.Lock()
	until := time.Now().Add(d)
	if api {
		s.apiUntil = until
	}
	if marks {
		s.marksUntil = until
	}
	s.mu.Unlock()
}

// setLCD says whether the LCD shows the SOUND view (on: drawn, its menu
// closed) and whether SOUND is its workspace (ws).
// TRLC-LINKS: REQ-DSO-273, REQ-DSO-276
func (s *soundSvc) setLCD(on, ws bool) {
	s.mu.Lock()
	s.lcd, s.lcdWS = on, ws
	s.mu.Unlock()
}

// needed reports whether anything uses the service now, and whether the
// readouts are wanted (beyond the background jobs). A page's wants count only
// while the pages may hold the stream; the envelope capture, the V/oct points and
// the drift log only while SOUND shows somewhere, or one left waiting would keep
// the scope from capturing in every workspace (s.mu held).
// TRLC-LINKS: REQ-DSO-273, REQ-DSO-276, REQ-DSO-277
func (s *soundSvc) needed(now time.Time) (anyNeeded, readouts bool) {
	remote := s.remoteOKLocked()
	shown := s.lcdWS || now.Before(s.pageUntil)
	readouts = s.lcd || remote && now.Before(s.apiUntil)
	anyNeeded = readouts || remote && now.Before(s.marksUntil) ||
		remote && shown && (s.set.VOctAuto || s.set.Drift || s.armedLocked())
	return anyNeeded, readouts
}

// soundShown reports whether SOUND shows on the LCD or a page: what keeps
// the drift log running (step ends it otherwise).
// TRLC-LINKS: REQ-DSO-273
func (s *soundSvc) soundShown() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lcdWS || time.Now().Before(s.pageUntil)
}

// remoteOKLocked reports whether a page may hold the stream: the LCD has not
// taken the acquisition back, or the LCD shows SOUND itself (the stream runs
// for it anyway). s.mu held.
// TRLC-LINKS: REQ-DSO-277
func (s *soundSvc) remoteOKLocked() bool { return !s.lcdTook || s.lcdWS }

// soundPageFor is how long a page's SOUND request counts as the page
// showing SOUND (it polls a few times a second).
const soundPageFor = 3 * time.Second

// SoundPausedText is what a page shows while the LCD holds the acquisition.
const SoundPausedText = "paused: the scope is in use"

// soundRemoteNotice is the LCD's notice while a web page holds the
// acquisition (the captures wait: the scope looks broken without it), and
// soundPhoneNotice while the phone does. AUTO takes the scope back and then
// frames the signal; any other key takes it back too.
const (
	soundRemoteNotice = "A web page is on SOUND and is using the scope. Press AUTO to take it back."
	soundPhoneNotice  = "A phone is on SOUND and is using the scope. Press AUTO to take it back."
	soundBothNotice   = "A web page and a phone are on SOUND and are using the scope. Press AUTO to take it back."
)

// remoteLease records a page showing SOUND and, unless the LCD took the
// acquisition back, runs lease (the page's hold on the stream) and reports
// true; who is "phone" for the phone remote. The lease runs under the lock,
// so an LCD key between the check and the lease cannot be overtaken by it.
// TRLC-LINKS: REQ-DSO-277
func (s *soundSvc) remoteLease(who string, lease func()) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.pageUntil = now.Add(soundPageFor)
	if !s.remoteOKLocked() {
		return false
	}
	if who == "phone" {
		s.phoneUntil = now.Add(soundPageFor)
	} else {
		s.webUntil = now.Add(soundPageFor)
	}
	if lease != nil {
		lease()
	}
	return true
}

// remoteNotice is the LCD's notice while a page holds the stream and the
// LCD shows another workspace ("" none): its captures wait.
// TRLC-LINKS: REQ-DSO-277
func (s *soundSvc) remoteNotice(now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	web, phone := now.Before(s.webUntil), now.Before(s.phoneUntil)
	switch {
	case s.lcdWS || !web && !phone:
		return ""
	case web && phone:
		return soundBothNotice
	case phone:
		return soundPhoneNotice
	}
	return soundRemoteNotice
}

// lcdTake gives the acquisition to the LCD: the pages' leases are refused
// until a page takes the scope again, and outside SOUND a lease running now
// ends at once, so the LCD's next capture (an AUTO's first) gets the fabric
// instead of searching a stream for a signal. inSound says the LCD's
// workspace is SOUND: its own stream runs on.
// TRLC-LINKS: REQ-DSO-277
func (s *soundSvc) lcdTake(inSound bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lcdWS, s.lcdTook = inSound, true
	s.webUntil, s.phoneUntil = time.Time{}, time.Time{}
	if inSound {
		return
	}
	s.dropArmLocked("cancelled: the scope was used")
	if e, ok := s.c.eng.(interface{ LeaseSound(time.Duration) }); ok {
		e.LeaseSound(0)
	}
}

// takeScope is a page taking the scope back from the LCD: its leases hold
// again until the LCD's next key.
// TRLC-LINKS: REQ-DSO-277
func (s *soundSvc) takeScope() {
	s.mu.Lock()
	s.lcdTook = false
	s.mu.Unlock()
}

// run ticks the service until stop.
// TRLC-LINKS: REQ-DSO-273
func (s *soundSvc) run(stop <-chan struct{}) {
	t := time.NewTicker(soundTick)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case now := <-t.C:
			s.step(now)
		}
	}
}

// soundPaneTraces is the cycle traces converted for the pane, kept until a
// new cycle comes.
type soundPaneTraces struct {
	n      int      // cycles converted
	newest *float64 // the newest cycle's first sample
	traces [][]float32
	lo, hi float64
}

// step is one tick: lease the stream while needed, read it and update what
// is in use.
// TRLC-LINKS: REQ-DSO-273
func (s *soundSvc) step(now time.Time) {
	e := s.engine()
	s.mu.Lock()
	if !s.lcdWS && !now.Before(s.pageUntil) {
		// SOUND left on the LCD and on every page: the drift log ends (its
		// points stay), and an envelope capture that waits, or it would hold the
		// stream from every workspace.
		s.set.Drift = false
		s.dropArmLocked("cancelled: SOUND was left")
	}
	if e == nil {
		s.mu.Unlock()
		return
	}
	use, readouts := s.needed(now)
	set := s.set
	if use {
		// Under the lock: an LCD key taking the acquisition back between
		// the check and the lease would be overtaken by it.
		e.LeaseSound(3 * time.Second)
	}
	s.mu.Unlock()
	if !use {
		// Nothing uses the service: its stream copies (a four-second window
		// in volts, 2 MB) go until it is used again.
		s.x, s.q1, s.q2 = nil, nil, nil
		return
	}
	if !s.pushed {
		s.pushed = true
		s.pushTakeSettings(set)
	}
	info := e.SoundInfo()
	look := s.lookNow()
	s.mu.Lock()
	if look != s.look {
		if look.on != s.look.on {
			s.dropOffLocked(look.on)
		}
		s.look = look
		s.cycles, s.cycleHist, s.cycleShown = nil, nil, sound.Cycle{} // as they looked before
	}
	s.info = info
	s.fs = info.RateHz
	tk := s.syncTake(s.taker())
	s.mu.Unlock()
	if tk != nil {
		// A take shown: the readouts read its window; the marks and the
		// envelope capture wait for the live stream.
		s.stepTake(e, set, now, readouts)
		if info.Active {
			s.manageTakeGate(e, set)
		}
		return
	}
	if !info.Active || info.Next == 0 {
		return
	}
	s.manageTakeGate(e, set)
	t := now.Sub(s.t0).Seconds()
	// The tuner and the meters read on alternate ticks, each four times a
	// second: both every tick, with the LCD's SOUND view, kept the core busy
	// enough that a Listening page's replies came late and its audio ran dry.
	s.tick++
	if s.tick%2 == 1 && (readouts || set.VOctAuto || set.Drift) {
		s.readTuner(e, set, t)
	}
	if s.tick%2 == 0 && readouts {
		s.readLevels(e, set)
	}
	s.runADSR(e, set)
	s.manageMarks(e, set, now)
	if readouts {
		s.readPage(e, set, now)
		s.readCycle(e, set)
	}
}

// soundLook is what turns the stream's codes into the volts shown, beside the
// scales the stream states itself, and which channels are on.
type soundLook struct {
	on     [2]bool
	probe  [2]float64
	invert [2]bool
}

// lookNow is the look of now.
// TRLC-LINKS: REQ-DSO-265
func (s *soundSvc) lookNow() soundLook {
	l := soundLook{probe: [2]float64{1, 1}}
	for ch := range l.probe {
		if s.c.fe != nil {
			l.probe[ch] = s.c.fe.ProbeFactor(ch)
		}
		l.on[ch], l.invert[ch] = s.c.TraceOn(ch), s.c.upsideDown(ch)
	}
	return l
}

// dropOffLocked forgets the figures of the channels that are off: the stream that
// starts again without one reads nothing for some seconds, and they would stand on
// as if they were read (s.mu held).
// TRLC-LINKS: REQ-DSO-266, REQ-DSO-267
func (s *soundSvc) dropOffLocked(on [2]bool) {
	tuned := s.set.Ch
	for ch := range on {
		if on[ch] {
			continue
		}
		s.levels[ch], s.ab = SoundLevel{}, sound.AB{}
		if ch != tuned {
			s.cv = 0
			continue
		}
		s.tuner, s.hz, s.clarity = sound.Tuner{Slow: s.set.Slow}, 0, 0
		s.mod, s.lfo, s.sb, s.harm = sound.Modulation{}, sound.LFO{}, sound.Sidebands{}, sound.HarmonicReport{}
	}
	s.heavyAt, s.sbAt = time.Time{}, time.Time{} // the pages are read again with the next samples
}

// volts converts block b's channel ch to the volts shown: at the tip, an
// inverted channel's turned over.
// TRLC-LINKS: REQ-DSO-265, REQ-DSO-020
func (s *soundSvc) volts(b engine.SoundBlock, ch int, dst []float64) []float64 {
	dst = s.tipVolts(b, ch, dst)
	if s.c.upsideDown(ch) {
		for i, v := range dst {
			dst[i] = 0 - v // no negative zero
		}
	}
	return dst
}

// tipVolts converts block b's channel ch to volts at the tip, piece by piece
// over its scales.
// TRLC-LINKS: REQ-DSO-265
func (s *soundSvc) tipVolts(b engine.SoundBlock, ch int, dst []float64) []float64 {
	q := b.Lane(ch)
	dst = dst[:0]
	probe := 1.0
	if s.c.fe != nil {
		probe = s.c.fe.ProbeFactor(ch)
	}
	// No scale yet reads codes about mid-scale as volts a code.
	k, vpc, off := -1, 1/256.0*256, 0.0
	for i := 0; i < len(q); {
		ord := b.First + uint64(i)
		for k+1 < len(b.Scales) && (k < 0 || b.Scales[k+1].From <= ord) {
			k++
			vpc, off = b.Scales[k].ChanVolts(ch)
			vpc, off = vpc*probe, off*probe
		}
		// the samples up to the next scale's first, at this one
		end := len(q)
		if k+1 < len(b.Scales) {
			if d := b.Scales[k+1].From - b.First; d < uint64(len(q)) {
				end = int(d) //nolint:gosec // G115: d < len(q)
			}
		}
		// vpc/256 is exact (a power of two), so the product rounds as
		// (v-32768)*vpc/256 did, without a division a sample
		per := vpc / 256
		at := len(dst)
		dst = slices.Grow(dst, end-i)[:at+end-i]
		out := dst[at:]
		for j, v := range q[i:end] {
			out[j] = (float64(v)-32768)*per - off
		}
		i = end
	}
	return dst
}

// latest is the newest n samples of channel ch in volts (and the block), none of
// a channel that is off, though the stream may still hold some.
// TRLC-LINKS: REQ-DSO-265
func (s *soundSvc) latest(e soundEngine, n, ch int) ([]float64, engine.SoundBlock) {
	if ch < len(s.look.on) && !s.look.on[ch] {
		return nil, engine.SoundBlock{}
	}
	if x, b, ok := s.takeLatest(n, ch); ok {
		return x, b
	}
	b := e.SoundLatest(n, s.q1, s.q2)
	s.q1, s.q2 = b.Q1, b.Q2
	s.x = s.volts(b, ch, s.x)
	// After a gap only what follows it is one signal.
	if k := len(b.Gaps); k > 0 {
		cut := int(b.Gaps[k-1] - b.First) //nolint:gosec // G115: a gap lies inside the block (its samples)
		return after(s.x, cut), b
	}
	return s.x, b
}

// after is x from sample cut on: none of a channel the stream does not carry (it
// is off), whose x is empty.
// TRLC-LINKS: REQ-DSO-265, REQ-DSO-300
func after(x []float64, cut int) []float64 { return x[min(max(cut, 0), len(x)):] }

// readTuner reads the pitch of the tuned channel and feeds the strip, the
// strobe, the drift log and the V/oct table.
// TRLC-LINKS: REQ-DSO-267
func (s *soundSvc) readTuner(e soundEngine, set SoundSettings, t float64) {
	s.mu.Lock()
	prev, fs := s.hz, s.fs
	s.mu.Unlock()
	n := sound.TunerWindow(prev, fs)
	x, _ := s.latest(e, n, set.Ch)
	var p sound.Pitch
	if len(x) >= n/2 {
		p = sound.DetectPitch(x, fs, sound.PitchRange(set.Range))
	}
	cv := 0.0
	if set.VOctAuto || set.Page == soundPageVOct {
		y, _ := s.latest(e, int(0.1*fs), 1-set.Ch)
		cv = mean(y)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tuner.Slow = set.Slow
	s.hz = s.tuner.Add(p)
	s.clarity = p.Clarity
	s.cv = cv
	cents := 0.0
	if s.hz > 0 {
		cents = sound.NoteOf(s.hz, set.A4).Cents
		dt := t - s.lastT
		if dt > 0 && dt < 1 {
			// The strobe drifts a band a second for every 2 cents off.
			s.phase = math.Mod(s.phase+cents/2*dt+1, 1)
		}
	}
	s.lastT = t
	s.strip = append(s.strip, stripPoint{t: t, cents: cents, ok: s.hz > 0})
	for len(s.strip) > 0 && t-s.strip[0].t > stripSeconds {
		s.strip = s.strip[1:]
	}
	if set.Drift {
		s.drift.Add(t, s.hz)
	}
	if set.VOctAuto {
		if pt, ok := s.auto.Add(t, cv, s.hz); ok {
			s.addVOct(pt)
		}
	}
}

// mean is the average of x.
// TRLC-LINKS: REQ-DSO-266
func mean(x []float64) float64 {
	if len(x) == 0 {
		return 0
	}
	t := 0.0
	for _, v := range x {
		t += v
	}
	return t / float64(len(x))
}

// readLevels reads both meters over the last fifth of a second.
// TRLC-LINKS: REQ-DSO-266
func (s *soundSvc) readLevels(e soundEngine, set SoundSettings) {
	ref := sound.PresetByID(set.Ref).Vrms
	var lv [2]SoundLevel
	n := int(0.2 * s.fs)
	s.mu.Lock()
	if s.tv.tk != nil {
		n = int(math.Min(s.tv.span, 4*s.fs)) // a take: over its window (at most four seconds)
	}
	s.mu.Unlock()
	for ch := range 2 {
		x, b := s.latest(e, n, ch)
		if len(x) == 0 {
			continue
		}
		m := sound.Measure(x)
		q := b.Lane(ch)
		lv[ch] = SoundLevel{
			OK: true, Vpp: m.Vpp, RMS: m.RMS, Peak: m.Peak, DC: m.DC, CrestDB: m.CrestDB,
			DB: sound.DB(m.RMS, ref), PeakDB: sound.DB(m.Peak/math.Sqrt2, ref), Clip: sound.ClipCodes(q),
		}
	}
	s.mu.Lock()
	s.levels = lv
	s.mu.Unlock()
}

// soundModEvery is how often the modulation page reads its four-second
// window: once a window, each reading on new samples. Its demodulation is
// the heaviest analysis on the instrument (every two seconds it took a
// tenth of the core beside a Listening page) and a tremolo's figures move
// slowly.
const soundModEvery = 4 * time.Second

// soundModMinCodes is the least swing, in converter codes peak to peak, a
// tone's modulation is read on: a 10x probe after Default setup leaves a
// line-level tone three codes tall, and its demodulation read a 6 Hz sine
// vibrato of 20 cents as a 7.7 Hz saw of 23 cents (12 codes read it within
// a cent and a hundredth of a hertz).
const soundModMinCodes = 12

// swingCodes is the swing of q (Q8.8 converter words) in codes, peak to
// peak.
// TRLC-LINKS: REQ-DSO-269
func swingCodes(q []uint16) float64 {
	if len(q) == 0 {
		return 0
	}
	lo, hi := q[0], q[0]
	for _, v := range q {
		lo, hi = min(lo, v), max(hi, v)
	}
	return float64(hi-lo) / 256
}

// readPage runs the shown page's analysis: modulation every soundModEvery,
// the sidebands with it, A/B and harmonics twice a second.
// TRLC-LINKS: REQ-DSO-269, REQ-DSO-270, REQ-DSO-271
func (s *soundSvc) readPage(e soundEngine, set SoundSettings, now time.Time) {
	s.mu.Lock()
	hz, fs, at := s.hz, s.fs, s.heavyAt
	s.mu.Unlock()
	switch set.Page {
	case soundPageMod:
		if now.Sub(at) < soundModEvery {
			return
		}
		x, b := s.latest(e, int(4*fs), set.Ch)
		var m sound.Modulation
		var l sound.LFO
		q := b.Lane(set.Ch)
		if len(x) <= len(q) {
			q = q[len(q)-len(x):] // what follows the last gap, as x
		}
		if codes := swingCodes(q); hz > 0 && codes < soundModMinCodes {
			m.Why = fmt.Sprintf("the tone spans %.0f codes: AUTO fits the channel", codes)
		} else if hz > 0 {
			m = sound.AnalyzeModulation(sound.Demodulate(x, fs, hz, 1000))
		} else {
			l = sound.AnalyzeLFO(x, fs)
		}
		sb := s.sb
		if now.Sub(s.sbAt) >= soundModEvery && hz > 0 {
			sp := sound.AudioSpectrum(x, fs, 32768)
			sb = sound.AnalyzeSidebands(sp.DBV, sp.BinHz)
			s.sbAt = now
		}
		s.mu.Lock()
		s.mod, s.lfo, s.sb, s.heavyAt = m, l, sb, now
		s.mu.Unlock()
	case soundPageAB:
		if now.Sub(at) < 500*time.Millisecond {
			return
		}
		a, _ := s.latest(e, 16384, set.ABIn)
		a = append([]float64(nil), a...)
		b, _ := s.latest(e, 16384, abOut(set, s.c.nch))
		r := sound.CompareAB(a, b, fs, hz)
		s.mu.Lock()
		s.ab, s.heavyAt = r, now
		s.mu.Unlock()
	case soundPageHarm:
		if now.Sub(at) < 500*time.Millisecond {
			return
		}
		x, _ := s.latest(e, 16384, set.Ch)
		h := sound.Harmonics(sound.AudioSpectrum(x, fs, 16384), hz)
		s.mu.Lock()
		s.harm, s.heavyAt = h, now
		s.mu.Unlock()
	}
}

// codeOf is the 8-bit converter code the volts v shown sit at on channel ch
// (the newest scale), clamped to the converter's range.
// TRLC-LINKS: REQ-DSO-272, REQ-DSO-268
func (s *soundSvc) codeOf(b engine.SoundBlock, ch int, v float64) uint8 {
	if len(b.Scales) == 0 {
		return 128
	}
	vpc, off := b.Scales[len(b.Scales)-1].ChanVolts(ch)
	probe := 1.0
	if s.c.fe != nil {
		probe = s.c.fe.ProbeFactor(ch)
	}
	if !(vpc > 0) {
		return 128
	}
	c := 128 + (s.c.shownV(ch, v)/probe+off)/vpc
	return uint8(math.Max(2, math.Min(253, math.Round(c))))
}

// edges is the FPGA's mark at level and hyst of channel ch's edges as they are
// shown: of an inverted channel the other edge at its input.
// TRLC-LINKS: REQ-DSO-272, REQ-DSO-268, REQ-DSO-020
func (s *soundSvc) edges(ch int, level, hyst uint8, rising, falling bool) engine.SoundMarkConfig {
	if s.c.upsideDown(ch) {
		rising, falling = falling, rising
	}
	return engine.SoundMarkConfig{Ch: ch, Level: level, Hyst: hyst, Rising: rising, Falling: falling}
}

// rises reports that m is a rising edge as its channel is shown.
// TRLC-LINKS: REQ-DSO-272, REQ-DSO-268, REQ-DSO-020
func (s *soundSvc) rises(m engine.SoundMark) bool { return m.Rising != s.c.upsideDown(m.Ch) }

// manageMarks keeps the FPGA's marks where they are wanted: the envelope's
// gate while it is armed or capturing, else the tuned channel's mid level
// for the cycle trace (the level follows the signal's centre as an
// autoset places a trigger level).
// TRLC-LINKS: REQ-DSO-272, REQ-DSO-268
func (s *soundSvc) manageMarks(e soundEngine, set SoundSettings, now time.Time) {
	s.mu.Lock()
	state := s.adsr
	cycles := s.lcd || now.Before(s.marksUntil)
	s.mu.Unlock()
	switch {
	case state == adsrArmed || state == adsrCapturing:
		ch, lvl := set.Ch, 0.0
		x, b := s.latest(e, int(0.3*s.fs), set.Ch)
		if set.Gate >= 0 {
			ch = set.Gate
			_, b = s.latest(e, 1, ch)
			lvl = set.GateV
		} else {
			lvl = mean(x) + set.GateV
			if set.EnvCV {
				lvl = set.GateV
			}
		}
		e.SetSoundMarks(s.edges(ch, s.codeOf(b, ch, lvl), 2, true, set.Gate >= 0 || set.EnvCV))
		s.mu.Lock()
		s.markLvl = -1
		s.mu.Unlock()
	case cycles:
		x, b := s.latest(e, int(0.2*s.fs), set.Ch)
		if len(x) == 0 {
			return
		}
		m := sound.Measure(x)
		code := int(s.codeOf(b, set.Ch, (m.Min+m.Max)/2))
		lo, hi := int(s.codeOf(b, set.Ch, m.Min)), int(s.codeOf(b, set.Ch, m.Max))
		hyst := max(1, min(20, absI(hi-lo)/8))
		down := s.c.upsideDown(set.Ch)
		s.mu.Lock()
		// a signal grown smaller would never cross the hysteresis of the larger
		// one: a quarter of it apart is another
		moved := s.markLvl < 0 || set.Ch != s.markCh || down != s.markDown || absI(code-s.markLvl) > 2 || absI(hyst-s.markHyst) > max(1, s.markHyst/4)
		if moved {
			s.markLvl, s.markCh, s.markHyst, s.markDown = code, set.Ch, hyst, down
		}
		s.mu.Unlock()
		if moved {
			e.SetSoundMarks(s.edges(set.Ch, uint8(code), uint8(hyst), true, false)) //nolint:gosec // G115: code is a codeOf, 2..253, hyst 1..20
		}
	}
}

// absI is |v|.
// TRLC-LINKS: REQ-DSO-272
func absI(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// readCycle draws the newest marked cycle: the FPGA's mark placed on its
// crossing, then the cycles periods after it. With no mark, nothing is
// drawn (the trigger is the FPGA's alone).
// TRLC-LINKS: REQ-DSO-272
func (s *soundSvc) readCycle(e soundEngine, set SoundSettings) {
	s.mu.Lock()
	hz, fs, info, lvl := s.hz, s.fs, s.info, s.markLvl
	s.mu.Unlock()
	why := ""
	switch {
	case !info.Marks:
		why = "this FPGA image marks no edges in the stream"
	case hz <= 0:
		why = "no pitch to lock to"
	case lvl < 0:
		why = "waiting for the edge marks"
	}
	if why != "" {
		s.mu.Lock()
		s.cycleWhy = why
		s.mu.Unlock()
		return
	}
	per := fs / hz
	span := per * float64(set.Cycles)
	// The newest rising mark with its cycles all in.
	b := e.SoundLatest(int(math.Min(0.5*fs, 4*span+fs*0.05)), s.q1, s.q2)
	s.q1, s.q2 = b.Q1, b.Q2
	var mark *engine.SoundMark
	for _, m := range slices.Backward(b.Marks) {
		if s.rises(m) && m.Ch == set.Ch && float64(m.At)+span+8 < float64(b.First)+float64(b.N) && m.At >= b.First+8 {
			mark = &m
			break
		}
	}
	if mark == nil {
		s.mu.Lock()
		s.cycleWhy = "no edge marked yet"
		s.mu.Unlock()
		return
	}
	if mark.At == s.cycleAt {
		return
	}
	x := s.volts(b, set.Ch, s.x)
	s.x = x
	lvV := 0.0
	if len(b.Scales) > 0 {
		vpc, off := b.Scales[len(b.Scales)-1].ChanVolts(set.Ch)
		probe := 1.0
		if s.c.fe != nil {
			probe = s.c.fe.ProbeFactor(set.Ch)
		}
		lvV = s.c.shownV(set.Ch, (float64(lvl)-128)*vpc*probe-off*probe)
	}
	at, ok := sound.PlaceMark(x, int(mark.At-b.First), lvV, true) //nolint:gosec // G115: a mark of this block, within its samples
	if !ok {
		s.mu.Lock()
		s.cycleAt, s.cycleWhy = mark.At, "the marked edge has no crossing beside it"
		s.mu.Unlock()
		return
	}
	c := sound.ExtractCycles(x, fs, at, per, set.Cycles, 600)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cycleAt, s.cycleWhy = mark.At, ""
	if !c.OK {
		return
	}
	s.cycle = c
	s.cycles = append(s.cycles, c.Trace)
	if len(s.cycles) > soundCycleKeep {
		s.cycles = s.cycles[len(s.cycles)-soundCycleKeep:]
	}
	s.cycleHist = append(s.cycleHist, c)
	if len(s.cycleHist) > soundCycleKeep {
		s.cycleHist = s.cycleHist[len(s.cycleHist)-soundCycleKeep:]
	}
	if now := time.Now(); !s.cycleShown.OK || now.Sub(s.cycleShownAt) >= 500*time.Millisecond {
		s.cycleShown, s.cycleShownAt = cycleMedian(s.cycleHist), now
	}
}

// cycleMedian is the median of each of the cycles' figures.
// TRLC-LINKS: REQ-DSO-272
func cycleMedian(cs []sound.Cycle) sound.Cycle {
	if len(cs) == 0 {
		return sound.Cycle{}
	}
	med := func(f func(sound.Cycle) float64) float64 {
		v := make([]float64, 0, len(cs))
		for _, c := range cs {
			if x := f(c); !math.IsNaN(x) {
				v = append(v, x)
			}
		}
		if len(v) == 0 {
			return math.NaN()
		}
		slices.Sort(v)
		return v[len(v)/2]
	}
	out := cs[len(cs)-1]
	out.PeriodS = med(func(c sound.Cycle) float64 { return c.PeriodS })
	out.Vpp = med(func(c sound.Cycle) float64 { return c.Vpp })
	out.DutyPct = med(func(c sound.Cycle) float64 { return c.DutyPct })
	out.RiseS = med(func(c sound.Cycle) float64 { return c.RiseS })
	out.FallS = med(func(c sound.Cycle) float64 { return c.FallS })
	out.SlewVus = med(func(c sound.Cycle) float64 { return c.SlewVus })
	return out
}

// armedLocked reports an envelope capture waiting or under way (s.mu held).
// TRLC-LINKS: REQ-DSO-268
func (s *soundSvc) armedLocked() bool { return s.adsr == adsrArmed || s.adsr == adsrCapturing }

// dropArmLocked ends an envelope capture that waits or is under way (s.mu held).
// TRLC-LINKS: REQ-DSO-268, REQ-DSO-277
func (s *soundSvc) dropArmLocked(why string) {
	if s.armedLocked() {
		s.adsr, s.adsrWhy = adsrIdle, why
	}
}

// dropArm is dropArmLocked for Default Setup.
// TRLC-LINKS: REQ-DSO-268, REQ-DSO-136
func (s *soundSvc) dropArm() {
	s.mu.Lock()
	s.dropArmLocked("cancelled")
	s.mu.Unlock()
}

// arm starts (or cancels) a gate-armed envelope capture.
// TRLC-LINKS: REQ-DSO-268
func (s *soundSvc) arm(on bool) {
	e := s.engine()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !on {
		s.adsr, s.adsrWhy = adsrIdle, "cancelled"
		return
	}
	s.adsr, s.adsrWhy, s.hasOff, s.adsrPeak, s.quietFor = adsrArmed, "", false, 0, 0
	s.armFloor = math.Inf(1)
	s.adsrRes, s.adsrEnv = sound.ADSR{}, nil
	if e != nil {
		if s.remoteOKLocked() {
			e.LeaseSound(3 * time.Second)
		}
		// Marks count from a third of a second on: the gate's level and
		// channel reach the FPGA within a service tick and a drain step, and
		// marks of the cycle trace's level before them must not start it.
		in := e.SoundInfo()
		s.armedAt = in.Next + uint64(0.33*in.RateHz)
	}
}

// runADSR advances an armed capture on the FPGA's marks: the first rising
// mark after the arm starts it, a falling one (a gate) ends the gate, and
// the capture ends once the sound has died away or at the bound.
// TRLC-LINKS: REQ-DSO-268
func (s *soundSvc) runADSR(e soundEngine, set SoundSettings) {
	s.mu.Lock()
	state, armedAt, gateOn, fs := s.adsr, s.armedAt, s.gateOn, s.fs
	s.mu.Unlock()
	if state != adsrArmed && state != adsrCapturing {
		return
	}
	gateCh := set.Ch
	if set.Gate >= 0 {
		gateCh = set.Gate
	}
	info := e.SoundInfo()
	if state == adsrArmed {
		// The quietest level while armed is the source's floor, with a gate
		// channel and self-gated alike: self-gated, a repeating note over a
		// floor above 3 % of its peak ran every capture to the bound.
		if x, _ := s.latest(e, int(0.1*fs), set.Ch); len(x) > 0 && !set.EnvCV {
			pk := sound.Measure(x).Peak
			s.mu.Lock()
			s.armFloor = math.Min(s.armFloor, pk)
			s.mu.Unlock()
		}
		for _, m := range e.SoundMarksSince(armedAt) {
			if s.rises(m) && m.Ch == gateCh && m.At >= armedAt {
				s.mu.Lock()
				s.adsr, s.gateOn = adsrCapturing, m.At
				s.mu.Unlock()
				return
			}
		}
		return
	}
	// Capturing.
	if set.Gate >= 0 || set.EnvCV {
		marks := e.SoundMarksSince(gateOn)
		s.mu.Lock()
		if !s.hasOff {
			for _, m := range marks {
				if !s.rises(m) && m.Ch == gateCh && m.At > gateOn {
					s.gateOff, s.hasOff = m.At, true
					break
				}
			}
		}
		s.mu.Unlock()
	}
	// The sound's level over the last tenth of a second against the
	// capture's peak so far: quiet for half a second ends it.
	x, _ := s.latest(e, int(0.1*fs), set.Ch)
	l := sound.Measure(x)
	lvl := l.Peak
	if set.EnvCV {
		lvl = math.Abs(l.DC)
	}
	s.mu.Lock()
	s.adsrPeak = math.Max(s.adsrPeak, lvl)
	// Quiet is 3 % of the peak, or above the source's own floor (hum, a
	// DAC's ripple) where that is higher, up to a third of the peak.
	quiet := 0.03 * s.adsrPeak
	if !math.IsInf(s.armFloor, 1) {
		quiet = math.Min(0.3*s.adsrPeak, math.Max(quiet, 2*s.armFloor))
	}
	if lvl < quiet && (s.hasOff || set.Gate < 0 && !set.EnvCV) {
		s.quietFor += soundTick.Seconds()
	} else {
		s.quietFor = 0
	}
	length := float64(info.Next-gateOn) / fs
	done := s.quietFor >= 0.5 || length >= adsrMaxS
	s.mu.Unlock()
	if done {
		s.finishADSR(e, set)
	}
}

// finishADSR reads the capture from a tenth of a second before the gate and
// takes its envelope's reading.
// TRLC-LINKS: REQ-DSO-268
func (s *soundSvc) finishADSR(e soundEngine, set SoundSettings) {
	s.mu.Lock()
	gateOn, gateOff, hasOff, fs := s.gateOn, s.gateOff, s.hasOff, s.fs
	s.mu.Unlock()
	pre := uint64(0.1 * fs)
	from := gateOn - min(gateOn, pre)
	info := e.SoundInfo()
	b := e.SoundRead(from, int(min(info.Next-from, 1<<20)), s.q1, s.q2)
	s.q1, s.q2 = b.Q1, b.Q2
	if b.N == 0 || b.First > gateOn || slices.ContainsFunc(b.Gaps, func(at uint64) bool { return at > gateOn }) {
		s.mu.Lock()
		s.adsr, s.adsrWhy = adsrDone, "the stream broke off during the note: arm again"
		s.adsrRes, s.adsrEnv = sound.ADSR{Why: s.adsrWhy}, nil
		s.mu.Unlock()
		return
	}
	x := s.volts(b, set.Ch, nil)
	var env []float64
	var efs float64
	if set.EnvCV {
		env, efs = sound.BlockMeans(x, fs, 0.001)
	} else {
		env, efs = sound.Envelope(x, fs, 0.02, 0.001)
	}
	on, off := float64(gateOn-b.First)/fs, -1.0
	if hasOff {
		off = float64(gateOff-b.First) / fs
	}
	r := sound.AnalyzeADSR(env, efs, on, off)
	s.mu.Lock()
	s.adsr, s.adsrRes, s.adsrEnv, s.adsrEFs, s.adsrFrom = adsrDone, r, env, efs, b.First
	if !r.OK {
		s.adsrWhy = r.Why
	}
	s.mu.Unlock()
}

// voctCapture takes a V/oct point now (the Adjust push, or the page's
// button).
// TRLC-LINKS: REQ-DSO-267
func (s *soundSvc) voctCapture() error {
	s.mu.Lock()
	hz, fs, ch := s.hz, s.fs, s.set.Ch
	s.mu.Unlock()
	if !(hz > 0) {
		return errors.New("no pitch on the VCO's channel")
	}
	cv := 0.0
	if e := s.engine(); e != nil && fs > 0 {
		// the CV now, read here (the service reads it only for the V/oct
		// page and the automatic points)
		cv = mean(s.volts(e.SoundLatest(int(0.1*fs), nil, nil), 1-ch, nil))
	}
	s.mu.Lock()
	s.cv = cv
	s.addVOct(sound.VOctPoint{V: cv, Hz: hz})
	s.mu.Unlock()
	return nil
}

// action runs a SOUND action by name.
// TRLC-LINKS: REQ-DSO-267, REQ-DSO-268, REQ-DSO-274
func (s *soundSvc) action(name string) error {
	switch name {
	case "adsr_arm":
		s.arm(true)
	case "adsr_cancel":
		s.arm(false)
	case "voct_capture":
		return s.voctCapture()
	case "voct_undo":
		s.mu.Lock()
		if n := len(s.voct); n > 0 {
			s.voct = s.voct[:n-1]
		}
		s.mu.Unlock()
	case "voct_clear":
		s.mu.Lock()
		s.voct, s.auto = nil, sound.VOctAuto{}
		s.mu.Unlock()
	case "drift_clear":
		s.mu.Lock()
		s.drift = sound.Drift{}
		s.mu.Unlock()
	case "strip_clear":
		s.mu.Lock()
		s.strip = nil
		s.mu.Unlock()
	case "take_scope":
		s.takeScope()
	default:
		return fmt.Errorf("no SOUND action %q", name)
	}
	return nil
}

// SoundReport is what the shared readouts hold for the web page and the
// phone (the service's own state).
type SoundReport struct {
	Info     engine.SoundInfo   `json:"info"`
	Settings SoundSettings      `json:"settings"`
	Hz       float64            `json:"hz"`
	Note     string             `json:"note"`
	Cents    float64            `json:"cents"`
	Clarity  float64            `json:"clarity"`
	Levels   [2]SoundLevel      `json:"levels"`
	CV       float64            `json:"cv"`
	ADSR     string             `json:"adsr"`
	ADSRWhy  string             `json:"adsr_why,omitempty"`
	ADSRRes  sound.ADSR         `json:"adsr_res"`
	ADSREnv  []float64          `json:"adsr_env,omitempty"`
	ADSREFs  float64            `json:"adsr_env_fs"`
	VOct     []sound.VOctPoint  `json:"voct"`
	VOctFit  sound.VOctFit      `json:"voct_fit"`
	Drift    []sound.DriftPoint `json:"drift"`
	// Paused: the LCD took the acquisition back; the pages' leases are
	// refused until one takes the scope (the action "take_scope").
	Paused    bool   `json:"paused"`
	PausedWhy string `json:"paused_why,omitempty"`
	// The readout pages' figures, as the LCD's SOUND view last read them (a
	// page reads only while the LCD shows it).
	Mod  sound.Modulation     `json:"mod"`
	LFO  sound.LFO            `json:"lfo"`
	SB   sound.Sidebands      `json:"sidebands"`
	AB   sound.AB             `json:"ab"`
	Harm sound.HarmonicReport `json:"harm"`
}

// driftReportMax bounds the drift points a report carries: a page draws the
// log across its width, and two hours of it (7200 points) cost the scope a
// third of a megabyte of JSON a report.
const driftReportMax = 1000

// reduceDrift is every k-th point of the drift log, at most max of them,
// and always its newest.
// TRLC-LINKS: REQ-DSO-267
func reduceDrift(pts []sound.DriftPoint, maxPts int) []sound.DriftPoint {
	k := (len(pts) + maxPts - 1) / maxPts
	if k <= 1 {
		return append([]sound.DriftPoint(nil), pts...)
	}
	out := make([]sound.DriftPoint, 0, maxPts+1)
	for i := 0; i < len(pts); i += k {
		out = append(out, pts[i])
	}
	if out[len(out)-1] != pts[len(pts)-1] {
		out = append(out, pts[len(pts)-1])
	}
	return out
}

// Report snapshots the shared readouts; the envelope comes reduced to at
// most 2000 points and the drift log to about driftReportMax.
// TRLC-LINKS: REQ-DSO-274
func (s *soundSvc) Report() SoundReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := SoundReport{
		Info: s.info, Settings: s.set, Hz: s.hz, Clarity: s.clarity, Levels: s.levels, CV: s.cv,
		ADSR: s.adsr, ADSRWhy: s.adsrWhy, ADSRRes: s.adsrRes, ADSREFs: s.adsrEFs,
		VOct: append([]sound.VOctPoint(nil), s.voct...), Drift: reduceDrift(s.drift.Points, driftReportMax),
		Mod: s.mod, LFO: s.lfo, SB: s.sb, AB: s.ab, Harm: s.harm,
	}
	if !s.remoteOKLocked() {
		r.Paused, r.PausedWhy = true, SoundPausedText
	}
	if s.hz > 0 {
		n := sound.NoteOf(s.hz, s.set.A4)
		r.Note, r.Cents = n.String(), n.Cents
	}
	r.VOctFit = sound.FitVOct(s.voct, s.set.A4)
	if k := len(s.adsrEnv); k > 0 {
		step := max(1, (k+1999)/2000)
		for i := 0; i < k; i += step {
			r.ADSREnv = append(r.ADSREnv, s.adsrEnv[i])
		}
		r.ADSREFs = s.adsrEFs / float64(step)
	}
	return r
}

// abOut is the A/B comparison's output channel: the one after its input
// (the other of two).
// TRLC-LINKS: REQ-DSO-273
func abOut(s SoundSettings, nch int) int { return chMod(s.ABIn+1, nch) }
