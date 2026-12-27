// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/streamwire"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// Stream is the scope-side decoded stream (ADR-PANEL-DECODED-STREAM).
type Stream interface {
	Start(p engine.SerialParams, trig engine.StreamTrigger, value int, label string) error
	Stop()
	Active() bool
	Snapshot() streamwire.View
	Refuse(reason string)
	Lines(from, limit int) streamwire.LinesPage
	LinesBinary(from int, dst []byte) int
}

// AutoSource is a decode of the frame on screen and its sample time: a
// detection (detectOnScreen), or the decoder settings' decode
// (decodeOnScreen); ok when it read a bus.
type AutoSource func() (decode.Result, float64, bool)

// decode-stream menu choices
const (
	decModeView   = 0
	decModeStream = 1
)

var decTrigKinds = [...]engine.StreamTrigger{engine.StreamManual, engine.StreamOnValue, engine.StreamOnError}

// SetDecodeStream wires the decoded stream.
// TRLC-LINKS: REQ-DSO-018
func (c *Controller) SetDecodeStream(s Stream) {
	c.mu.Lock()
	c.stream = s
	c.mu.Unlock()
}

// streamDecodeWait is how long a stream's start reads the frames that come for
// one its bus decodes in, after the frame on screen and a search found none.
const streamDecodeWait = 1500 * time.Millisecond

// startStream streams the bus the decoder settings name, as they stand (typed
// in, or filled in by Auto): no detection runs. What the hardware decoder
// needs beyond them (the threshold, an SPI clock rate, SENT's tick) is read
// off a decode of the frame on screen with those settings, else of a sampled
// record (the live envelope is too coarse at slow timebases: a 115200 Bd
// UART at 500us/div). Starting can load an FPGA image, so it runs off the
// panel goroutine. A stream still running (the stop setting changed, or the
// bus) ends first; a start superseded meanwhile gives way to the newer one.
// The levels are read once two captures agree on them (settledDecode).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-222, REQ-DSO-228
func (c *Controller) startStream() {
	c.mu.Lock()
	c.streamQuiet = quietStream{}
	c.mu.Unlock()
	c.runStream(false)
}

// stopHoldingImage ends the stream s and keeps the FPGA image it runs on loaded
// for the one that follows.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (c *Controller) stopHoldingImage(s Stream, wanted func() bool) {
	if h, ok := c.eng.(interface {
		HoldDecodedImage(ctx context.Context) error
	}); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		if err := h.HoldDecodedImage(ctx); err != nil {
			c.logf("panel: stream: hold the decoded image: %v", err)
		}
		cancel()
	}
	stopWait(s, wanted)
}

// runStream is startStream. again: the stream under way read nothing, and
// starts again on levels read afresh (checkStream) - on the ones it had where
// the captures hold nothing of the bus either: it may be waiting for a rare
// message.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-222, REQ-DSO-228
func (c *Controller) runStream(again bool) {
	c.mu.Lock()
	s, trig, value := c.stream, c.decTrig, c.decValue
	c.streamList, c.streamTop = false, -1 // a new stream shows its live tail
	c.streamGen++
	gen := c.streamGen
	refused := c.streamRefused
	c.streamRefused = ""
	if s != nil && refused == "" {
		c.streamStarts++
		c.streamBegins = gen
	}
	c.mu.Unlock()
	if s == nil {
		return
	}
	if refused != "" {
		stopWait(s, nil)
		s.Refuse(refused)
		return
	}
	current := func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.streamGen == gen && !c.ending()
	}
	queued := time.Now()
	c.offPanel(func() {
		defer c.streamBegun(gen)
		t0 := time.Now()
		if d := t0.Sub(queued); d > 50*time.Millisecond {
			c.logf("panel: stream: waited %v to start", d.Round(time.Millisecond))
		}
		// a stream that read nothing is no proof of the capture it took its
		// levels from: what comes now is
		was := s.Snapshot()
		after, fresh := uint64(0), again || was.Units == 0 && (was.State == streamwire.Streaming || was.State == streamwire.Stopped)
		if fresh {
			after = c.frameSeq()
		}
		read := func(ok func(*sample.Frame) bool) (decode.Result, float64, bool) {
			st := c.eng.Snapshot()
			return c.decodeOnScreenIf(func(f *sample.Frame) bool {
				return searchable(f) && (after == 0 || f.Seq > after) && !otherCapture(&st, f) && ok(f)
			})
		}
		if s.Active() { // started again: the image it runs on stays for the next
			c.stopHoldingImage(s, current)
		}
		front := streamFront(c.snap())
		if !c.streaming() || !current() {
			return // it would wait for memory, and the scope capture, with Stream off or stopped
		}
		if err := streamRoom(s); err != nil {
			c.awaitStream(s, err.Error(), false)
			return
		}
		l := c.streamDecode(fresh, read, current)
		res, sampleS, ok := l.res, l.sampleS, l.ok
		sv := c.snap()
		name := sv.busName()
		c.logf("panel: stream: %s read in %v", name, time.Since(t0).Round(time.Millisecond))
		if !c.streaming() || !current() {
			return // Stream went off, or decode did, or a newer start runs
		}
		p, err := engine.ParamsFromDecode(c.serialBus(engine.SerialParams{Addr: -1, RW: 2}), res, sampleS)
		c.mu.Lock()
		if again && !ok {
			p, err = c.streamP, nil
		}
		c.streamP, c.streamQuiet.unseen = p, again && !ok
		c.streamQuiet.front, c.streamQuiet.moved, c.streamQuiet.health = front, "", streamHealth{}
		c.mu.Unlock()
		if !ok && !again {
			if (l.moved || l.came < streamFrames) && c.eng.Snapshot().Running {
				// a scope just restarted, or one that waits for its trigger: that
				// the bus is not there is not known
				c.awaitLevels(s, name, l)
				return
			}
			s.Refuse(c.noLevelsNote(name, l.at))
			return
		}
		if err != nil {
			s.Refuse(err.Error())
			return
		}
		// A stream still starting or ending (Stream turned off and on again
		// quickly) ends first: Start is refused while one is starting, and that
		// one then stops as the Off asked, leaving Stream On with none running.
		tStop := time.Now()
		stopWait(s, current)
		if d := time.Since(tStop); d > 50*time.Millisecond {
			c.logf("panel: stream: the stream before took %v to end", d.Round(time.Millisecond))
		}
		if !c.streaming() || !current() {
			return
		}
		t1 := time.Now()
		rate := sv.decBaud
		if p.Proto == engine.SerPWM {
			rate = p.Baud // the measured frequency decides the stream's image
		}
		err = c.startOnLevels(s, p, decTrigKinds[trig%3], value, name, streamImageNote(c.hw, sv.decProto, rate, c.eng.Snapshot().Image), current)
		c.logf("panel: stream: started in %v", time.Since(t1).Round(time.Millisecond))
		c.haltedStart(s)
		switch {
		case hal.Passes(err): // short of memory since it was looked at
			if c.streaming() && current() {
				c.awaitStream(s, err.Error(), false)
			}
		case err != nil:
			c.logf("panel: stream: %v", err)
		}
	})
}

// startOnLevels starts stream s. ARINC 429's slicer levels are learned from a
// sampled record a moment after the settings name it: a stream started right after
// BUS entry waits for them.
// TRLC-LINKS: REQ-DSO-018
func (c *Controller) startOnLevels(s Stream, p engine.SerialParams, trig engine.StreamTrigger, value int, name, note string, current func() bool) error {
	err := startNoted(s, p, trig, value, name, note)
	for end := time.Now().Add(levelsWait); errors.Is(err, engine.ErrLevelsLearning) && time.Now().Before(end) && c.streaming() && current(); {
		time.Sleep(250 * time.Millisecond)
		err = s.Start(p, trig, value, name)
	}
	return err
}

// startNoted starts stream s, with a note of the image it takes where the stream
// has a place for one.
// TRLC-LINKS: REQ-DSO-018
func startNoted(s Stream, p engine.SerialParams, trig engine.StreamTrigger, value int, name, note string) error {
	if sn, ok := s.(interface {
		StartNoted(engine.SerialParams, engine.StreamTrigger, int, string, string) error
	}); ok {
		return sn.StartNoted(p, trig, value, name, note)
	}
	return s.Start(p, trig, value, name)
}

// streamBegun ends start gen of the stream, begun or not.
// TRLC-LINKS: REQ-DSO-018
func (c *Controller) streamBegun(gen int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.streamStarts--
	if c.streamBegins == gen { // no later start, and no Stop
		c.streamBegins = 0
	}
}

// RefuseStream has the next start of the stream refused with why, whoever asks for
// it; "" ends that. A scope that comes back stopped because its captures failed
// twice does not start the stream of its setup by itself: Run does.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-295
func (c *Controller) RefuseStream(why string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.streamRefused = why
}

// streamFrames is how many captures show that a bus is not on the lines.
const streamFrames = 3

// streamWaitEvery is how often a stream that waits is looked at.
const streamWaitEvery = time.Second

// streamRoom is why the scope has no memory for stream s now, nil where the
// stream does not say.
// TRLC-LINKS: REQ-DSO-018
func streamRoom(s Stream) error {
	if r, ok := s.(interface{ Room() error }); ok {
		return r.Room()
	}
	return nil
}

// awaitStream refuses stream s for reason, which passes by itself: checkStream
// starts it then, frames once captures come. The scope captures meanwhile, after
// a restart too, which found it stopped as a streaming scope is.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (c *Controller) awaitStream(s Stream, reason string, frames bool) {
	c.logf("panel: stream: %s", reason)
	seq := uint64(0)
	if frames {
		seq = c.frameSeq() + streamFrames
	}
	c.mu.Lock()
	c.streamWaitSeq = seq
	c.mu.Unlock()
	if !c.eng.Snapshot().Running { // before it is said to wait: a stop from then on ends the wait
		c.eng.SetRunning(true)
	}
	if w, ok := s.(interface{ Wait(reason string) }); ok {
		w.Wait(reason + streamWaits)
	} else {
		s.Refuse(reason)
	}
}

// streamWaits ends the reason of a stream that waits.
const streamWaits = "; it starts by itself when it can"

// streamRuns reports a stream that runs, starts, or waits to: Run/Stop stops
// it.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-212
func (c *Controller) streamRuns() bool {
	if c.streamHolds() {
		return true
	}
	c.mu.Lock()
	s := c.stream
	c.mu.Unlock()
	return s != nil && s.Snapshot().Waits
}

// streamHolds reports that BUS's stream has the captures, or takes them in a
// moment: one that reads the levels it starts on is neither active nor waiting,
// for seconds.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-212
func (c *Controller) streamHolds() bool {
	if !c.streaming() {
		return false
	}
	c.mu.Lock()
	s, starts := c.stream, c.streamBegins != 0
	c.mu.Unlock()
	return starts || s.Active()
}

// haltStream is Stop while BUS shows its stream: the stream ends, one that
// starts gives up, and one still waiting ends.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-212, REQ-DSO-228
func (c *Controller) haltStream() {
	c.mu.Lock()
	s, starts := c.stream, c.streamBegins != 0
	if starts {
		c.streamGen++ // the start under way sees another one is asked for
		c.streamBegins, c.streamHalted = 0, c.streamGen
	}
	c.mu.Unlock()
	if s.Active() {
		c.stopStream()
		return
	}
	switch {
	case s.Snapshot().Waits:
		c.endWait(s)
	case starts:
		s.Refuse("stopped before it began")
	default:
		return
	}
	c.eng.SetRunning(false)
}

// haltedStart ends a stream whose start came through while Stop was pressed.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-212
func (c *Controller) haltedStart(s Stream) {
	c.mu.Lock()
	halted := c.streamHalted != 0 && c.streamGen == c.streamHalted
	c.mu.Unlock()
	if halted {
		s.Stop()
	}
}

// endWait has stream s wait no more: the scope was stopped by hand.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (c *Controller) endWait(s Stream) {
	if v := s.Snapshot(); v.Waits {
		s.Refuse(strings.TrimSuffix(v.Err, streamWaits))
	}
}

// checkWaiting starts a stream that waits (streamwire.View.Waits) once what it
// waits for is there, looking every streamWaitEvery. One that was refused after it
// had begun waits from here on: its begin and its end stopped the captures, which
// is no stop by hand.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (c *Controller) checkWaiting(s Stream) {
	c.mu.Lock()
	starts := c.streamStarts > 0
	c.mu.Unlock()
	if starts {
		return // it says itself how it went
	}
	if v := s.Snapshot(); !v.Waits || !strings.HasSuffix(v.Err, streamWaits) {
		if v.Waits {
			c.awaitStream(s, v.Err, false)
		}
		return
	}
	c.mu.Lock()
	seq, due := c.streamWaitSeq, time.Since(c.streamWaitAt) >= streamWaitEvery
	if due {
		c.streamWaitAt = time.Now()
	}
	c.mu.Unlock()
	if due && !c.eng.Snapshot().Running {
		c.endWait(s) // the page or SCPI stopped the scope, or took a single shot
		return
	}
	if !due || seq > 0 && c.frameSeq() < seq || streamRoom(s) != nil {
		return
	}
	c.logf("panel: stream: what it waited for is there")
	c.startStream()
}

// levelSource decodes the frame on screen with the decoder settings, if ok
// accepts it.
type levelSource func(ok func(*sample.Frame) bool) (decode.Result, float64, bool)

// streamDecode is the decode a stream's levels are read from: of the capture
// on screen (fresh: of the next ones), else of a sampled record, else of one
// of the captures that come in streamDecodeWait, once its levels have settled;
// and where the time/div set shows none of the bus, of captures at one that does
// (lookForLevels).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-222, REQ-DSO-228
func (c *Controller) streamDecode(fresh bool, from levelSource, current func() bool) (l levelLook) {
	if fresh {
		c.eng.SetRunning(true)
	}
	read := func() (decode.Result, float64, bool) { return from(func(*sample.Frame) bool { return true }) }
	had := c.frameSeq()
	l.res, l.sampleS, l.ok = read()
	if !current() { // stopped while it looked: the scope stays stopped
		return l
	}
	if !l.ok && !c.eng.Snapshot().Running { // a stopped stream's record decodes with other settings
		c.eng.SetRunning(true)
	}
	if !l.ok && c.showsBus(c.snap()) {
		all := func(*sample.Frame, bool) bool { return true }
		d := c.detectWith(true, false, all, read, decimatedWait)
		l.res, l.sampleS, l.ok = d.res, d.sampleS, d.found
		// the frame on screen may hold none of a sparse bus's frames (AUTO's
		// liveness frame between an SD card's commands): the next ones, a
		// moment longer, before another time/div is looked at
		for end := time.Now().Add(streamDecodeWait); !l.ok && time.Now().Before(end) && c.streaming() && current(); {
			seq := c.frameSeq()
			for next := time.Now().Add(400 * time.Millisecond); c.frameSeq() == seq && time.Now().Before(next) && current(); {
				time.Sleep(20 * time.Millisecond)
			}
			l.res, l.sampleS, l.ok = read()
		}
	}
	if l.ok {
		l.res, l.sampleS = c.settledDecode(l.res, l.sampleS, read, current)
		return l
	}
	came := c.frameSeq() - had
	if l.untrig = c.waitingForTrigger(c.snap()); c.frameFn == nil || l.untrig {
		l.came = came
		return l
	}
	l = c.lookForLevels(from, current)
	if len(l.at) == 0 {
		l.came = came
	}
	return l
}

// streamSettle is the least time between the two captures a stream's levels
// are read from: a scope just started, or its offset just set, captures while
// the analog path still moves. A clock line was 42 codes high in the first
// capture of a restarted SDS1000CML+ and in place 0.2 s later; the threshold
// read off that capture lay above the line, and the stream read nothing for
// as long as it ran. streamSettleMax bounds the wait, streamFresh that for one
// capture, streamCodes is how far two thresholds of a settled line lie apart at
// most.
const (
	streamSettle = 150 * time.Millisecond
	streamCodes  = 4
)

var streamSettleMax, streamFresh = 2 * time.Second, freshWait // a loaded PC's tests wait longer

// settledDecode is the decode (res at sampleS, read off the capture on
// screen) once one of a capture streamSettle later slices the lines at the
// same level. The captures of a stopped scope, and of one waiting for a
// trigger, do not come: it is the one there is.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-222
func (c *Controller) settledDecode(res decode.Result, sampleS float64, read AutoSource, current func() bool) (decode.Result, float64) {
	for end := time.Now().Add(streamSettleMax); time.Now().Before(end) && c.eng.Snapshot().Running; {
		time.Sleep(streamSettle)
		// the second capture published since is taken after it: the next one
		// may have waited in the pipeline as long as the lines moved
		for seq, last := c.frameSeq(), time.Now().Add(streamFresh); c.frameSeq() < seq+2; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(last) || !current() {
				return res, sampleS
			}
		}
		r, dt, ok := read()
		if !ok {
			continue // a capture between two messages
		}
		same := math.Abs(r.Thr-res.Thr) <= streamCodes
		if res, sampleS = r, dt; same {
			break
		}
	}
	return res, sampleS
}

// quietStream is what checkStream knows of a stream that has read nothing.
type quietStream struct {
	tries  int  // how often its levels were read again
	unseen bool // the captures of the last time held nothing of the bus

	front   string    // the lines' settings its levels were read at
	moved   string    // others seen since, and
	movedAt time.Time // when: a knob still turning is waited for
	health  streamHealth
	why     string // why its levels were read again while it read
}

// streamHealthEvery is how often a stream's counts are looked at, and
// streamMoveRest how long its lines' settings rest before its levels are
// read again.
const (
	streamHealthEvery = 3 * time.Second
	streamMoveRest    = 700 * time.Millisecond
)

// streamHealth follows a stream's counts.
type streamHealth struct {
	at          time.Duration // the stream's time at the last look
	units, errs uint64        // its counts then
	good        bool          // it read well before
}

// lost reports, every streamHealthEvery, a stream that read well and no
// longer does: most of its units are errors, or none come though the line has
// edges. A bus at rest is no fault, and one that never read well is wrong in
// its settings, not its levels.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (h *streamHealth) lost(units, errs uint64, edges bool, at time.Duration) bool {
	if at-h.at < streamHealthEvery {
		return false
	}
	n, bad := units-h.units, errs-h.errs
	h.at, h.units, h.errs = at, units, errs
	switch {
	case n == 0:
		return h.good && edges
	case n >= 8 && 2*bad > n:
		return h.good
	}
	h.good = h.good || 4*bad < n
	return false
}

// streamFront is what a stream's levels stand on: the front end of its lines.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func streamFront(s *sv) string {
	chs := []int{s.decChA}
	if framecalc.TwoLine(s.decProto) {
		chs = append(chs, s.decChB)
	}
	var out strings.Builder
	for _, ch := range chs {
		if ch >= 0 && ch < maxChans {
			fmt.Fprintf(&out, "%d:%g:%g:%d:%v ", ch, s.vert[ch].vdiv, s.offV[ch], s.cpl[ch], s.inv[ch])
		}
	}
	return out.String()
}

// streamQuietAfter is how long a stream reads nothing before its levels are
// read again, a time for each try: a capture between the tries is a moment
// the stream does not see.
var streamQuietAfter = [...]time.Duration{3 * time.Second, 10 * time.Second, 30 * time.Second}

// checkStream reads the levels of a stream again that runs and has read not
// one unit - the levels moved since it started, or were read too early - or
// that read and lost them (streamMoved). A line the hardware counter finds
// still is waited for instead. A stream set to stop on an error that the
// change of a line's V/div or offset itself ended (its relays switch, and what
// the decoder reads then is no bus) starts again too; one that ended on the
// bus's own error keeps its record, whatever is changed to look at it. The
// panel goroutine calls it every tick.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (c *Controller) checkStream() {
	if !c.streaming() {
		return
	}
	c.mu.Lock()
	if c.streamStarts > 0 { // one is starting: what the stream shows is of the one before
		c.mu.Unlock()
		return
	}
	s, q, chs := c.stream, c.streamQuiet, [2]int{c.decChA, c.decChB}
	two, onError := framecalc.TwoLine(c.decProto), decTrigKinds[mod3(c.decTrig)] == engine.StreamOnError
	c.mu.Unlock()
	v := s.Snapshot()
	if v.State == streamwire.Failed && v.Waits {
		c.checkWaiting(s)
		return
	}
	ended := v.State == streamwire.Triggered && onError
	if v.State != streamwire.Streaming && !ended || q.front == "" {
		return
	}
	k := c.eng.Snapshot().Counter
	counted := k != nil && k.Valid && (k.Source == chs[0] || two && k.Source == chs[1])
	if why := c.streamMoved(&v, counted && k.FreqHz > 0); why != "" {
		c.logf("panel: stream: %s: its levels are read again", why)
		c.runStream(true)
		return
	}
	if ended || v.Units > 0 || q.tries >= len(streamQuietAfter) || v.Elapsed < streamQuietAfter[q.tries] || counted && !(k.FreqHz > 0) {
		return
	}
	c.mu.Lock()
	c.streamQuiet.tries++
	c.mu.Unlock()
	c.logf("panel: stream: no unit in %v: its levels are read again", v.Elapsed.Round(time.Millisecond))
	c.runStream(true)
}

// streamMoved is why the stream v shows no longer stands on its levels, ""
// while it does: its lines' settings changed and rest, or it read well and
// lost the bus (edges: the counter still finds the line moving).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (c *Controller) streamMoved(v *streamwire.View, edges bool) string {
	front, now := streamFront(c.snap()), time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	q := &c.streamQuiet
	why := ""
	switch {
	case front == q.front && v.State == streamwire.Triggered:
		q.front, q.moved = "", "" // the bus's own error: its record stays
	case front == q.front:
		q.moved = ""
		if q.health.lost(v.Units, v.Errors, edges, v.Elapsed) {
			why = "The bus was lost"
		}
	case front != q.moved:
		q.moved, q.movedAt = front, now
	case now.Sub(q.movedAt) >= streamMoveRest:
		why = "A line's V/div or offset changed"
	}
	if why != "" {
		q.front, q.moved, q.tries, q.why = front, "", 0, why
	}
	return why
}

// streamWhyShown is how long a stream started again says why.
const streamWhyShown = 10 * time.Second

// noteQuiet says in v why a stream under way shows nothing, once it has had
// the time to.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (c *Controller) noteQuiet(v *streamwire.View) {
	if v.State != streamwire.Streaming || v.Note != "" {
		return
	}
	c.mu.Lock()
	q := c.streamQuiet
	name := protoName(c.decProto)
	c.mu.Unlock()
	if v.Units > 0 {
		if q.why != "" && v.Elapsed < streamWhyShown {
			v.Note = q.why + ": levels read again"
		}
		return
	}
	switch {
	case q.unseen:
		v.Note = "The captures show no " + name + " either: the stream waits for the bus"
	case q.tries > 0:
		v.Note = "The captures decode, the stream reads nothing: levels read again"
	case v.Elapsed >= 2*time.Second:
		v.Note = "Nothing read yet: the levels are checked in a moment"
	}
}

// streamImageNote says why a stream of proto at rate baud takes seconds to
// start when the loaded FPGA image (loaded, as the engine names it) has no
// receiver for it: AUTO in BUS frames a UART on the qualifier image's idle
// qualifier, and its stream needs the general image's UART receiver (a load
// of about four seconds); a bus decoded gap-free in software streams on the
// stream image. "" when the image in use streams it.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func streamImageNote(hw Hardware, proto, baud int, loaded string) string {
	want := "general"
	soft := ""
	switch {
	case proto == framecalc.ProtoManchester || proto == framecalc.ProtoUSB:
		want = "line"
	case proto == framecalc.ProtoSENT || proto == framecalc.ProtoCAN || proto == framecalc.ProtoMIL1553 ||
		proto == framecalc.ProtoARINC429 || proto == framecalc.ProtoFlexRay:
		want = "packet"
	case proto > framecalc.ProtoFlexRay && proto != framecalc.ProtoMIDI:
		want = "qualify" // the symbol trigger, its records decoded in software
		if soft = hw.StreamMode(proto-1, baud, proto == framecalc.ProtoOneWire && framecalc.OneWireOverdrive(baud)); soft == "gap-free" {
			want = "stream"
		}
	}
	if loaded == "" || loaded == want {
		return ""
	}
	if soft == "gap-free" {
		return fmt.Sprintf("loading the stream FPGA image, about 1 s: %s is decoded gap-free from its continuous stream", protoName(proto))
	}
	name := map[string]string{"qualify": "qualifier"}[loaded]
	if name == "" {
		name = loaded
	}
	return fmt.Sprintf("loading the %s FPGA image, about 1 s: the %s image has no %s receiver", want, name, protoName(proto))
}

// streamModeText says how the bus streams (ADR-STREAM-SOFT-DECODE): the
// running stream's own words when it has them (a captures stream's share of
// signal time read), else what the protocol at its rate gets.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func streamModeText(s *sv) string {
	if s.streamMode != "" {
		return s.streamMode
	}
	switch s.hw.StreamMode(s.decProto-1, s.decBaud, s.decProto == framecalc.ProtoOneWire && framecalc.OneWireOverdrive(s.decBaud)) {
	case "gap-free":
		return "gap-free, software decode of the continuous stream"
	case "captures":
		return "captures, not gap-free (back-to-back records)"
	}
	return "gap-free, the FPGA's decoded events"
}

// streamValueMax is the widest unit a stream stops on: an S/PDIF sample's 24
// bits (an ARINC 429 data field is 19, a MIL-1553, MDIO or Wiegand unit 16,
// the others 8; an SWD data word stops on its low 24). Wider, the sheet's
// range check (a relative tolerance of 1e-9) would let -1 in.
const streamValueMax = 0xFFFFFF

// levelsWait bounds a stream's wait for the ARINC 429 levels.
const levelsWait = 5 * time.Second

// stopStream ends a running stream by hand; its record goes to the display.
// TRLC-LINKS: REQ-DSO-018
func (c *Controller) stopStream() {
	c.mu.Lock()
	s := c.stream
	c.mu.Unlock()
	if s != nil && s.Active() {
		c.offPanel(s.Stop)
	}
}

// stopWait ends a stream for live captures or another stream (its record is
// not shown: End, where the stream has it) and waits (bounded) for its end:
// one still starting ends at its first read. wanted, when given, says that this
// end still holds: a stream that a newer start has begun is not its to stop.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func stopWait(s Stream, wanted func() bool) {
	stop := s.Stop
	if e, ok := s.(interface{ End() }); ok {
		stop = e.End
	}
	for end := time.Now().Add(30 * time.Second); s.Active() && time.Now().Before(end) && (wanted == nil || wanted()); {
		stop()
		time.Sleep(50 * time.Millisecond)
	}
}

// leaveStream ends stream mode's stream and resumes live captures, off the
// panel goroutine while a stream runs (endStream).
// TRLC-LINKS: REQ-DSO-018
func (c *Controller) leaveStream() {
	c.mu.Lock()
	s, gen := c.stream, c.streamGen
	c.mu.Unlock()
	if s == nil || !s.Active() {
		c.endStream(gen)
		return
	}
	c.offPanel(func() { c.endStream(gen) })
}

// endStream ends stream mode's stream, start gen's (streamGen), and resumes live
// captures; a newer start ends the one before it itself. The engine
// ends a stream stopped, its record on the display, so RUN waits for that
// end: a RUN before it leaves the scope stopped (the packets frozen on the
// stream's record after the Stream view, "Trigger on it" or DEFAULT SETUP
// from a stream).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (c *Controller) endStream(gen int) {
	c.mu.Lock()
	s := c.stream
	c.mu.Unlock()
	if s != nil {
		stopWait(s, func() bool {
			c.mu.Lock()
			defer c.mu.Unlock()
			return c.streamGen == gen
		})
	}
	if !c.streaming() { // Stream on again meanwhile: its own start stops the scope
		c.eng.SetRunning(true)
	}
}

// streaming reports a stream wanted: BUS's Stream view (or the BUS sheet's
// Stream row) on with a bus to stream.
// TRLC-LINKS: REQ-DSO-018
func (c *Controller) streaming() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return serialProto(c.decProto) && c.decMode == decModeStream && c.stream != nil
}

// streamOn is streaming for a state read.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func streamOn(s *sv) bool {
	return serialProto(s.decProto) && s.decMode == decModeStream && s.hasStream
}

// syncStreamView keeps the stream with BUS's Stream view: shown with a bus
// to stream and no detection or AUTO under way, the stream runs with the BUS
// sheet's settings and stop; else none does. Called on every change of those
// (the view, the workspace, the bus, a detection or AUTO ending).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (c *Controller) syncStreamView() { c.syncStream(false) }

// syncStream is syncStreamView; wait ends a stream before it returns (AUTO
// sweeps on live captures).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (c *Controller) syncStream(wait bool) {
	c.mu.Lock()
	want := c.ui.ws == wsview.Bus && c.ui.busStream && serialProto(c.decProto) && c.stream != nil &&
		!c.ui.busDetecting && !c.autosetBusy
	was, gen := c.decMode == decModeStream, c.streamGen
	c.decMode = decModeView
	if want {
		c.decMode = decModeStream
	}
	c.mu.Unlock()
	switch {
	case want && !was:
		c.startStream()
	case !want && was && wait:
		c.endStream(gen)
	case !want && was:
		c.leaveStream()
	}
}

// showBusView puts BUS on its Stream view (stream) or, from it, on its
// packets: the BUS sheet's Stream row, set on the LCD, the web page or the
// phone, starts and ends the stream as the view does.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (c *Controller) showBusView(stream bool) {
	c.mu.Lock()
	if stream && c.ui.ws != wsview.Bus {
		c.enterWSLocked(wsview.Bus)
	}
	if stream != c.ui.busStream {
		c.ui.adj2 = false
	}
	if stream {
		c.ui.busEye, c.ui.busVisual = false, false // BUS shows one view
		c.closePickLocked()
	}
	c.ui.busStream = stream
	c.mu.Unlock()
	c.endEyeRaw()
	c.syncStreamView()
}

// streamStopsTurn is Adjust in BUS Stream: what stops the stream (Run/Stop by
// hand, the Stream value, a decode error); a stream under way starts
// again with it.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (c *Controller) streamStopsTurn(dir int) {
	c.mu.Lock()
	c.decTrig = mod3(c.decTrig + dir)
	t := c.decTrig
	c.mu.Unlock()
	c.toast("Stream stops "+streamStopText(t, c.snap().decValue), 1400*time.Millisecond)
	if c.streaming() {
		c.startStream()
	}
}

// streamStopText says what stops a stream: trig is decTrig.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func streamStopText(trig, value int) string {
	switch mod3(trig) {
	case 1:
		return "on the value " + hexText(float64(value))
	case 2:
		return "on a decode error"
	}
	return "by hand"
}

// streamAdjustPush is the Adjust push in BUS Stream: with no bus, detect it
// (the stream then starts); else stop the stream, or start it again.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (c *Controller) streamAdjustPush() {
	s := c.snap()
	switch {
	case s.ui.busDetecting:
	case !s.hasStream:
		c.toast("BUS Stream is unavailable: "+s.absentWhy(featStream), 2500*time.Millisecond)
	case !busDecoding(s):
		c.autoDecodeBus()
	case !serialProto(s.decProto):
		c.toast("No hardware stream for "+protoName(s.decProto), 1600*time.Millisecond)
	case !streamOn(s):
	case s.streamStopped:
		c.startStream()
	default:
		c.haltStream()
	}
}

// streamScrollJob is the Adjust push in BUS Stream: on, Adjust scrolls the
// transcript (a stopped stream's list opens on its trigger line); off, the
// transcript follows the newest lines again.
// TRLC-LINKS: REQ-DSO-213, REQ-DSO-228
func (c *Controller) streamScrollJob(on bool) {
	s, stopped := c.streamStopped()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.streamTop = -1
	if !on || s == nil {
		return
	}
	if v := s.Snapshot(); stopped {
		c.streamList = true
		if v.TriggerLine >= 0 {
			c.streamTop = v.Gone + max(0, v.TriggerLine-streamListRows/2)
		}
	}
}

// setDecProto sets the decoder (framecalc.ProtoOff..ProtoFlexRay); Auto
// detects the bus and fills the settings in (autoDecode). Another protocol
// ends a stream (BUS's Stream view then streams the new bus); a bit-rate
// protocol starts at its usual rate; clock and data stay on different
// channels; an armed serial trigger follows the bus.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214, REQ-DSO-222
func (c *Controller) setDecProto(p int) error { return c.setDecoder(p, false) }

// setDecoder is setDecProto; keepTrig leaves an armed serial trigger as it
// is, one on another bus than the decoder's that ends.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-300
func (c *Controller) setDecoder(p int, keepTrig bool) error {
	if p < framecalc.ProtoOff || p >= framecalc.NumProtos {
		return fmt.Errorf("no protocol %d", p)
	}
	if p == framecalc.ProtoAuto {
		c.autoDecode()
		return nil
	}
	c.mu.Lock()
	c.auto = autoWatch{} // set by hand
	prev := c.decProto
	c.decProto = p
	c.decGen++
	if framecalc.TwoLine(p) && (c.decChB == c.decChA || c.decChB != c.chOf(c.decChB)) { // the data line chosen stays
		c.decChB = c.chOf(c.decChA + 1)
	}
	if (rateProto(p) || p > framecalc.ProtoFlexRay) && p != prev {
		c.decBaud = defaultRate(p)
	}
	if seeds := func(p int) bool { return rateProto(p) || p > framecalc.ProtoFlexRay }; seeds(prev) && !baudProto(prev) && !seeds(p) { // another bus's rate, no UART's
		c.decBaud = 115200
	}
	if p != prev {
		// another bus: its framing and polarity are its own (a Modbus's even
		// parity is no UART's), so is its frames' length, and a layer of the old bus reads nothing here
		c.decParity, c.decInv, c.decDataBaud, c.decBits = "", false, 0, 0
		c.dropLayerLocked()
	}
	stop := p != prev && c.decMode == decModeStream
	if stop {
		c.decMode = decModeView
	}
	if p != framecalc.ProtoOff {
		c.ui.busFailed = false
	}
	c.mu.Unlock()
	c.syncDecodeView(p != framecalc.ProtoOff)
	if p == framecalc.ProtoOff && !keepTrig && c.eng.Snapshot().SerialMode != 0 {
		c.setTrigTypeIndex(c.eng.Snapshot(), 0)
		c.toast("Serial trigger off (no decode): Edge", 1800*time.Millisecond)
	}
	if !keepTrig {
		c.syncSerialBus()
	}
	if stop {
		c.leaveStream()
	}
	c.syncStreamView()
	return nil
}

// maxDecBaud is the fastest UART the decoder settings hold: the fast
// image's receiver on the samples reads 62.5 MBd, from a transmitter up to
// 2 % fast.
const maxDecBaud = 64_000_000

// setDecBaud sets the UART baud or the bit rate of a bit-rate protocol.
// TRLC-LINKS: REQ-DSO-018
func (c *Controller) setDecBaud(b int) error {
	if b < 50 || b > maxDecBaud {
		return fmt.Errorf("baud %d is outside 50..%d", b, maxDecBaud)
	}
	c.mu.Lock()
	c.decBaud = b
	c.auto = autoWatch{} // set by hand
	c.mu.Unlock()
	c.syncSerialBus()
	return nil
}

// otherRole is a role put on channel ch (it was on was) and the other
// role, which keeps its channel unless that is ch: then it takes the one
// this role left (on two channels, always the other one).
// TRLC-LINKS: REQ-DSO-018
func (c *Controller) otherRole(ch, was, other int) (int, int) {
	if other != ch {
		return ch, other
	}
	if was != ch {
		return ch, was
	}
	return ch, (ch + 1) % max(c.nch, 1)
}

// setDecRole puts a line on a channel: the first role (UART source, I2C SCL,
// SPI CLK) or the second (SDA, DATA); the other role moves to the other
// channel, so clock and data never share one.
// TRLC-LINKS: REQ-DSO-018
func (c *Controller) setDecRole(first bool, ch int) error {
	c.mu.Lock()
	c.auto = autoWatch{} // set by hand
	if first {
		c.decChA, c.decChB = c.otherRole(c.chOf(ch), c.decChA, c.decChB)
	} else {
		c.decChB, c.decChA = c.otherRole(c.chOf(ch), c.decChB, c.decChA)
	}
	c.mu.Unlock()
	c.syncSerialBus()
	return nil
}

// noStreamWhy is why a scope with no decoded stream has none to start: its
// BUS views decode each capture instead.
const noStreamWhy = "this scope has no decoded stream: BUS decodes its captures (Packets, Visual)"

// setStreamMode starts (with the decoder settings) or stops the hardware
// decoded stream: BUS on its Stream view, or back on its packets.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-222, REQ-DSO-228
func (c *Controller) setStreamMode(on bool) error {
	c.mu.Lock()
	has := c.stream != nil
	bus := serialProto(c.decProto) && has
	inView := c.ui.busStream
	c.mu.Unlock()
	switch {
	case on && !has:
		return errors.New(noStreamWhy)
	case on && !bus:
		return errors.New("a stream needs a bus: set Protocol (Auto finds it)")
	case on:
		if err := c.streamCheck(); err != nil {
			return err
		}
		c.showBusView(on)
	case inView:
		c.showBusView(on)
	}
	return nil
}

// streamCheck is the stream's refusal of the decoder settings' bus before
// it starts, when it checks one ahead (a board whose stream is too slow
// for the bus).
// TRLC-LINKS: REQ-DSO-018
func (c *Controller) streamCheck() error {
	c.mu.Lock()
	ck, ok := c.stream.(interface {
		Check(engine.SerialParams) error
	})
	c.mu.Unlock()
	if !ok {
		return nil
	}
	return ck.Check(c.serialBus(engine.SerialParams{Addr: -1, RW: 2}))
}

// StreamMode reports the BUS sheet's Stream on, for the HUD.
// TRLC-LINKS: REQ-DSO-018
func (c *Controller) StreamMode() bool { return c.streaming() }

// StreamList reports whether a stopped stream shows its transcript list (not
// the record's waveform) and the list's first line, counted from the stream's
// first; -1 follows the newest.
// TRLC-LINKS: REQ-DSO-018
func (c *Controller) StreamList() (bool, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.streamList, c.streamTop
}

// streamStopped is the stream wanted (nil none) and whether it has ended
// (trigger, STOP or failure).
// TRLC-LINKS: REQ-DSO-018
func (c *Controller) streamStopped() (Stream, bool) {
	if !c.streaming() {
		return nil, false
	}
	c.mu.Lock()
	s := c.stream
	c.mu.Unlock()
	return s, !s.Active()
}

// toggleStreamList is Zoom on a stopped stream in BUS Stream (and the BUS
// sheet's Stream shows row): Wave <-> List. Opening the list centres the
// trigger line when there is one.
// TRLC-LINKS: REQ-DSO-018
func (c *Controller) toggleStreamList() {
	s, stopped := c.streamStopped()
	if !stopped {
		return
	}
	v := s.Snapshot()
	c.mu.Lock()
	c.streamList = !c.streamList
	if c.streamList {
		c.streamTop = -1
		if v.TriggerLine >= 0 {
			c.streamTop = v.Gone + max(0, v.TriggerLine-streamListRows/2)
		}
	}
	c.mu.Unlock()
}

// scrollStreamList moves the transcript by lines: a stream under way holds
// still where it is scrolled to (the newest lines go on below it) for as long
// as the transcript holds that line, a stopped stream's waveform opens its list.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func (c *Controller) scrollStreamList(lines int) {
	s, stopped := c.streamStopped()
	if s == nil {
		return
	}
	v := s.Snapshot()
	c.mu.Lock()
	defer c.mu.Unlock()
	if stopped {
		c.streamList = true
	}
	last := v.Gone + max(0, v.Lines-streamListRows)
	top := max(c.streamTop, v.Gone) // from the oldest line held where the one shown is gone
	if c.streamTop < 0 || top > last {
		top = last
	}
	c.streamTop = min(max(top+lines, v.Gone), last)
}

// StreamStatus reports the decoded stream for /api/status; ok is false
// outside stream mode.
// TRLC-LINKS: REQ-DSO-018
func (c *Controller) StreamStatus() (streamwire.View, bool) {
	c.mu.Lock() // streaming() and the stream, read under one lock
	on, s := serialProto(c.decProto) && c.decMode == decModeStream && c.stream != nil, c.stream
	c.mu.Unlock()
	if !on {
		return streamwire.View{}, false
	}
	v := s.Snapshot()
	c.noteQuiet(&v)
	return v, true
}

// StreamLines reads the decoded stream's transcript from absolute line from,
// for /api/stream/lines; ok is false without a stream.
// TRLC-LINKS: REQ-DSO-018
func (c *Controller) StreamLines(from, limit int) (streamwire.LinesPage, bool) {
	c.noteStreamRead()
	c.mu.Lock()
	s := c.stream
	c.mu.Unlock()
	if s == nil {
		return streamwire.LinesPage{}, false
	}
	return s.Lines(from, limit), true
}

// StreamWindow is the stream's newest rows transcript lines as the LCD's list
// writes them, for the web's BUS (/api/stream/window); ok is false without a
// stream.
// TRLC-LINKS: REQ-DSO-018
func (c *Controller) StreamWindow(rows int) (streamwire.Page, bool) {
	c.noteStreamRead()
	c.mu.Lock()
	s, ok := c.stream.(interface {
		Window(rows, line int) streamwire.Page
	})
	c.mu.Unlock()
	if !ok {
		return streamwire.Page{}, false
	}
	return s.Window(rows, -1), true
}

// StreamLinesBinary encodes the stream's transcript from absolute line from
// (decodedlines batch format); ok is false without a stream.
// TRLC-LINKS: REQ-DSO-018
func (c *Controller) StreamLinesBinary(from int, dst []byte) (int, bool) {
	c.noteStreamRead()
	c.mu.Lock()
	s := c.stream
	c.mu.Unlock()
	if s == nil {
		return 0, false
	}
	return s.LinesBinary(from, dst), true
}
