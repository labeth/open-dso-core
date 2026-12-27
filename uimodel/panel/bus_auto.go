// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
)

// AUTO in BUS (REQ-DSO-223) frames the bus for reading instead of fitting a
// waveform: it forgets the bus decoded, fits the vertical as autoset does
// (the swing on screen, the threshold midway), detects the bus again and
// fills in the decoder settings, puts the trigger on the start of a frame
// and the timebase where whole messages show with every bit resolved. The
// FPGA decides every trigger (ADR-SERIAL-HARDWARE-TRIGGER): the frame start
// is a hardware matcher's, or for UART the end of an idle gap the hardware
// pulse qualifier measures. BUS entry's detection sets the same trigger.

// How a detection frames the bus it finds (Controller.busFrameNext).
const (
	busFrameEntry = 1 // BUS's own detection: the frame-start trigger
	busFrameAuto  = 2 // AUTO in BUS: the trigger near the left, a whole message on screen too
)

// imageWait bounds the wait for the general image after a protocol trigger
// ends (a load takes a few seconds).
const imageWait = 10 * time.Second

// busSearchTdiv is the timebase AUTO in BUS searches from, Default setup's,
// whatever it was before: from a slower one a fast bus's record is averaged,
// and what AUTO found hung on where the knob stood. Slower buses are looked
// for after (findSlowBus).
const busSearchTdiv = 500e-6

// busTrigPos is where AUTO in BUS puts the trigger: near the left, so the
// message that starts there fills the screen.
const busTrigPos = 0.1

// busAuto is the AUTO key in BUS. A second press while it runs cancels it,
// as a second AUTO cancels an autoset.
// TRLC-LINKS: REQ-DSO-223
func (c *Controller) busAuto() {
	if c.frameFn == nil {
		c.autoset()
		return
	}
	from := c.markChanges()
	c.mu.Lock()
	if c.autosetBusy {
		if c.autosetStop != nil {
			close(c.autosetStop)
			c.autosetStop = nil
		}
		c.mu.Unlock()
		c.dropSearch()
		return
	}
	stop := make(chan struct{})
	c.autosetBusy, c.autosetStop, c.autosetMsg = true, stop, "AUTO: framing the bus - a key or setting ends it"
	c.autosetRun++
	c.autoDry = false
	c.autosetFrom = from
	c.searchAnew()
	sync := c.detectSync
	c.mu.Unlock()
	c.pushLEDs()
	if sync {
		defer c.lend()()
		c.runBusAuto(stop)
		return
	}
	c.work(func() { c.runBusAuto(stop) })
}

// runBusAuto forgets the bus, fits the vertical, detects the bus and frames
// it (frameBus).
// TRLC-LINKS: REQ-DSO-223
func (c *Controller) runBusAuto(stop chan struct{}) {
	defer c.endAutoset(stop)
	c.endBusRaw() // the bus decoded before wants no records now (holdBusLease)
	c.endEyeRaw()
	// A UART framed before left the qualifier image loaded: the sweep and the
	// detection run on it (an edge there is as on the general image), and the
	// idle qualifier the UART is framed with needs it again, so neither load
	// of about four seconds happens. Released once the bus is framed.
	if h, ok := c.eng.(interface{ HoldQualifyImage(bool) }); ok {
		h.HoldQualifyImage(true)
		c.qualHeld.Store(true)
		defer func() {
			c.qualHeld.Store(false)
			h.HoldQualifyImage(false)
		}()
	}
	c.syncStream(true) // a stream ends: the fit sweeps live captures
	// The search running gives way (searchDropped) and puts the timebase
	// back: the entry is the scope's, not a timebase that search stepped to
	// (20ms/div, where a UART is no more than averaged bursts).
	if !c.awaitDetection(stop) {
		c.cancelledAuto(stop, c.autoEntryNow())
		return
	}
	entry, framed := c.autoEntryNow(), false
	defer func() { c.offerAutoUndo(entry, framed) }()
	defer c.autoSuspend(entry)()
	defer c.failed(func() {
		c.autoSearch.Store(false)
		_ = c.takeBusFrame() // the frame-start trigger was this search's to set
		c.mu.Lock()
		c.ui.busDetecting = false
		c.mu.Unlock()
		c.restoreAuto(entry, true)
	})
	c.autoClearMatch(entry)
	c.forgetBus()
	// A bus is read from its own captures: an average of captures that do
	// not repeat, ERES's and Precision's filtering smooth its edges away (the
	// sweep saw "CH1 swings only 0.4 div" and no bus was found)
	switch c.eng.Snapshot().AcqMode {
	case engine.AcqAverage, engine.AcqEres, engine.AcqPrecision:
		_ = c.setAcqMode(engine.AcqNormal)
	}
	// and at DC: AC coupling moves a line's level with its duty, off the
	// rails the slicer finds (a 10 MHz SPI clock's bursts, AC-coupled behind
	// a 10x probe set as 1x, sliced at 0.7 div and lost one AUTO in three),
	// and GND shows no line at all
	if c.fe != nil {
		for ch := range c.nch {
			if c.fe.Coupling(ch) != dsp.CoupleDC {
				_ = c.setCoupling(ch, dsp.CoupleDC)
			}
		}
	}
	c.autoShow(&entry)
	if _, ok := c.autosetSweep(stop, goalBus); !ok {
		c.endedAuto(stop, entry)
		c.noSignalBus(stop)
		return
	}
	select {
	case <-stop:
		c.cancelledAuto(stop, entry)
		return
	default:
	}
	// The search starts on a screen of many messages: the autoset's few cycles
	// of the fastest edge rate held part of an ARINC 429 word, and the search
	// found no bus.
	c.setTdivNearest(busSearchTdiv)
	// The trigger near the left, where AUTO leaves it: a frame starts at the
	// trigger, and the slow look's screen holds it whole only after it (an
	// IR Denon pair's 133 ms at 20ms/div, the trigger left at 57% of the
	// screen, was found one AUTO in six)
	_ = c.setTrigPos(busTrigPos)
	c.mu.Lock()
	c.autosetMsg = "AUTO: finding the bus - a key or setting ends it"
	c.ui.busDetecting = true
	c.busFrameNext = busFrameAuto
	c.mu.Unlock()
	c.pushLEDs()
	c.syncDecodeView(true)
	c.autoSearch.Store(true)
	end := c.detect(entry.proto)
	c.autoSearch.Store(false)
	switch end {
	case detectNone:
		c.endedAuto(stop, entry)
	case detectTaken:
		c.takenAuto(entry)
	case detectDropped:
		c.droppedAuto(entry)
	case detectFound:
		c.mu.Lock()
		var lines [maxChans]bool
		lines[c.chOf(c.decChA)] = true
		lines[c.chOf(c.decChB)] = lines[c.chOf(c.decChB)] || framecalc.TwoLine(c.decProto)
		c.mu.Unlock()
		c.autoShowOnly(entry, lines)
		c.offAsBefore(entry)
		c.zoomOut()
		c.cancelledAuto(stop, entry) // a press during the search or the framing after it
		framed = !closed(stop)
	}
}

// takenAuto is AUTO in BUS ended by a protocol set while it searched: that
// one stays, with the bus rows set with it, and the rest is as before.
// TRLC-LINKS: REQ-DSO-223
func (c *Controller) takenAuto(e autoEntry) {
	for id := range e.rows {
		if strings.HasPrefix(id, "bus.") {
			delete(e.rows, id)
		}
	}
	c.mu.Lock()
	e.proto, e.mode = c.decProto, c.decMode
	e.eye, e.eyeKey, e.eyeVotes = c.spiEye, c.spiEyeKey, c.spiEyeVotes
	c.mu.Unlock()
	e.hasMatch = false
	e.allOff = false // the channels stay on: the protocol set reads them
	c.restoreAuto(e, true)
}

// forgetBus is AUTO in BUS forgetting the bus decoded before: a serial
// trigger on it ends (its match stays for the bus found next), and an SPI
// bus found next samples its data at the middle of the eye measured on it
// (Data delay Auto): a delay kept from before, or Default setup's 0 ns, sat
// on the 104 MHz flash's data edges (margin -4 ns) and its bytes read wrong.
// TRLC-LINKS: REQ-DSO-223, REQ-DSO-230
func (c *Controller) forgetBus() {
	c.mu.Lock()
	c.decProto, c.decMode = framecalc.ProtoOff, decModeView
	c.decGen++
	c.auto = autoWatch{}
	c.decDelayAuto, c.spiEye, c.spiEyeKey, c.spiEyeVotes = true, decode.SPIEye{}, spiEyeK{}, decode.SPIEyeVotes{}
	c.mu.Unlock()
	// the clock rate is measured again too: a rate set for another bus
	// framed the next one by the wrong gap
	if se := c.serialTrig(); se != nil && se.SerialConfig().SPIClockHz != 0 {
		_ = c.setSPIClock(0)
	}
}

// busAutoNoticeFor is how long the notice says what AUTO in BUS did: the
// frame-start trigger it arms can load an FPGA image for seconds after, and
// the notice outlasts that.
const busAutoNoticeFor = 8 * time.Second

// noSignalBus ends an AUTO in BUS whose sweep found no signal to fit (not
// one cancelled): no bus is searched for, and BUS and the notice say so
// instead of showing decode off as if AUTO had not run.
// TRLC-LINKS: REQ-DSO-223
func (c *Controller) noSignalBus(stop chan struct{}) {
	select {
	case <-stop:
		return // cancelled: cancelledAuto said so
	default:
	}
	looked := c.channelsLooked()
	c.mu.Lock()
	proto, why := c.decProto, "no signal on "+looked
	if c.autoDry {
		why = "no captures come"
	}
	c.mu.Unlock()
	note := c.noBusNote(why + " - no bus to find, decode stays " + decodeStays(proto))
	c.mu.Lock()
	c.ui.busFailed = c.decProto == framecalc.ProtoOff
	c.ui.busNote, c.ui.busFound = note, false
	c.toastLocked("AUTO: "+note, busAutoNoticeFor)
	c.mu.Unlock()
	c.publish()
}

// autoDecodeBus is BUS's own detection, run only when asked (the BUS tab's
// Auto-detect, the Adjust push in BUS with no decode): Auto, then the
// frame-start trigger.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func (c *Controller) autoDecodeBus() {
	c.mu.Lock()
	if !c.ui.busDetecting {
		c.busFrameNext = busFrameEntry
	}
	c.mu.Unlock()
	c.autoDecode()
}

// takeBusFrame reports, once, how the detection under way frames the bus.
// TRLC-LINKS: REQ-DSO-223
func (c *Controller) takeBusFrame() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	f := c.busFrameNext
	c.busFrameNext = 0
	return f
}

// busMsgs is what a decode of the bus shows of its messages: the longest
// complete one (at least the longest its protocol allows where that is
// known, decode.MessageMaxS), the shortest idle between two, and for UART the longest time
// the line stays high inside one (the stop bit, the idle between its
// characters and a character's high bits), all in seconds (0: not seen).
type busMsgs struct {
	longest, idle, highRun float64
	// lead is how far into a message its frame-start trigger fires (a
	// frame start and the unit after it: USB PD's SOP and header), the
	// longest of the complete messages' (0: at its start)
	lead float64
	// startW is the width a pulse on the trigger line (the decoder's first
	// line) at level startHigh must outlast to be a frame's start: the idle
	// before a message, or a break that opens it, longer than any other run
	// at that level; startLead is how far into its message the pulse ends,
	// where a pulse trigger fires (startPulse). startW 0: none seen.
	startW, startLead float64
	startHigh         bool
	// featureS is the bus's shortest feature, which a slower look must
	// still resolve (0: no slower look)
	featureS float64
	// mid is the middle of each line's swing on the record measured, in volts;
	// has says which lines moved
	mid [maxChans]float64
	has [maxChans]bool
}

// middles notes the middle of each line's swing on f, the record the bus was
// read on: the sweep's slow captures averaged a fast bus's bursts, and the
// level at the middle of those stood at a quarter of the line's swing.
// TRLC-LINKS: REQ-DSO-223
func (m *busMsgs) middles(c *Controller, f *sample.Frame) {
	st := c.eng.Snapshot()
	for ch, r := range c.measureFrame(f, &st) {
		if m.has[ch] = has(r); m.has[ch] {
			m.mid[ch] = (r.Vmax + r.Vmin) / 2
		}
	}
}

// levelOnBus puts the trigger level at the middle of the line the trigger
// watches.
// TRLC-LINKS: REQ-DSO-223
func (c *Controller) levelOnBus(m busMsgs) {
	if src := c.chOf(c.eng.Snapshot().TrigSource); m.has[src] {
		c.lv.SetTrigLevel(c.shownV(src, m.mid[src]), src)
	}
}

// measureMsgs measures the bus's messages on a sampled record decoded with
// the decoder settings: the frame on screen, else a decimated record.
// TRLC-LINKS: REQ-DSO-223
func (c *Controller) measureMsgs() busMsgs {
	// The frame on screen when it is of the timebase set: a search's last
	// step can leave one of another timebase on screen, too coarse to show
	// the idle between messages; one of the timebase set is waited for, and
	// the frame on screen read when none comes.
	set := c.snap().st.TdivSet()
	current := func(f *sample.Frame) bool {
		return searchable(f) && (f.Snapshot.TdivS == 0 || set <= 0 || math.Abs(f.Snapshot.TdivS-set) <= 1e-3*set)
	}
	kept := new(sample.Frame) // the record decoded, for its trigger line's idle (startPulse)
	defer func() { kept.Release() }()
	decodeIf := func(ok func(*sample.Frame) bool) (decode.Result, float64, bool) {
		if c.frameFn == nil {
			return decode.Result{}, 0, false
		}
		f := c.frameCopy(ok)
		if f == nil {
			return decode.Result{}, 0, false
		}
		res := framecalc.Decode(f, decodeParamsOf(c.snap()))
		kept.Release() // the look before it
		kept = f
		return res, f.SampleS, res.OK && len(res.Bytes) > 0
	}
	res, sampleS, ok := decodeIf(current)
	if !ok {
		all := func(f *sample.Frame, _ bool) bool { return current(f) }
		l := c.detectWith(true, false, all, func() (decode.Result, float64, bool) { return decodeIf(searchable) }, decimatedWait)
		res, sampleS, ok = l.res, l.sampleS, l.found
	}
	if !ok {
		res, sampleS, ok = decodeIf(searchable)
	}
	if !ok || !(sampleS > 0) || len(kept.Traces) == 0 {
		return busMsgs{}
	}
	valid := framecalc.Valid(kept)
	m := msgsOf(res, sampleS, valid)
	m.startPulse(framecalc.Channel(kept, c.snap().decChA, valid), anaPackets(res, valid), sampleS)
	m.middles(c, kept)
	return m
}

// msgsOf measures the messages of a decode of a record of valid samples
// sampleS apart (measureMsgs).
// TRLC-LINKS: REQ-DSO-223
func msgsOf(res decode.Result, sampleS float64, valid int) busMsgs {
	var m busMsgs
	if res.OK {
		m.longest = decode.MessageMaxS(res) // whether or not a whole one fell on the record
	}
	ps := anaPackets(res, valid)
	sofUnit := sofThenUnit(framecalc.ProtoOf(res.Proto))
	for i, p := range ps {
		if p.Complete {
			m.longest = max(m.longest, float64(p.I1-p.I0)*sampleS)
			if sofUnit {
				m.lead = max(m.lead, float64(triggerAt(res.Spans, p)-p.I0)*sampleS)
			}
		}
		// SWD's line reset, a packet of its own (its ones from wherever the
		// record opens), and the transfer after it are one message: the
		// frame-start trigger fires ahead of the reset
		if res.Proto == "swd" && i+1 < len(ps) && ps[i+1].Complete && opensWith(res.Spans, p, "LINERESET") {
			m.longest = max(m.longest, float64(ps[i+1].I1-p.I0)*sampleS)
		}
		if i > 0 {
			if g := float64(p.I0-ps[i-1].I1) * sampleS; g > 0 && (m.idle == 0 || g < m.idle) {
				m.idle = g
			}
		}
	}
	if res.Proto == protoUART && res.Baud > 0 {
		bit := 1 / float64(res.Baud)
		gap := 0.0 // the longest idle between two characters of one message
		pi, prevEnd, prevPkt := 0, -1, -1
		for _, sp := range res.Spans {
			if sp.Kind != "data" {
				continue
			}
			for pi < len(ps) && ps[pi].I1 < sp.I0 {
				pi++
			}
			// a complete message's: one the record cuts may open with
			// characters misframed from its middle, run on through the idle
			// into the next message, and that idle read as inside one
			if pi == prevPkt && prevEnd >= 0 && pi < len(ps) && ps[pi].Complete {
				gap = max(gap, float64(sp.I0-prevEnd)*sampleS)
			}
			prevEnd, prevPkt = sp.I1, pi
		}
		// a character's eight data bits and stop bit can all be high
		m.highRun = gap + 10*bit
	}
	return m
}

// startPulse finds the pulse that starts the bus's messages on the
// trigger line's samples codes, sampleS apart (busMsgs.startW, startLead,
// startHigh), against the decode's packets ps: at each level, the run at a
// packet's start (the idle before it, or a break that opens it) and every
// other run the record holds whole. A level whose runs at
// packet starts (some of them: a message of several packets starts at its
// first) outlast every other run at it by half again starts the messages:
// a pulse longer than midway between ends only at a message's start. The
// level whose pulse ends nearest the start wins. A record's first and last
// runs, cut by its ends, are no other run: their length is not known.
// TRLC-LINKS: REQ-DSO-223
func (m *busMsgs) startPulse(codes []uint8, ps []Packet, sampleS float64) {
	if len(codes) < 2 || len(ps) == 0 || !(sampleS > 0) {
		return
	}
	var h [256]int
	for _, v := range codes {
		h[v]++
	}
	lo, hi := codePercentile(&h, len(codes), 0.002), codePercentile(&h, len(codes), 0.998)
	if hi-lo < smallSwingSeen {
		return
	}
	q := (hi - lo) / 4
	var runs []lineRun
	state, start := int(codes[0]) > (lo+hi)/2, 0
	for i, v := range codes {
		if (!state && int(v) >= hi-q) || (state && int(v) <= lo+q) {
			runs = append(runs, lineRun{start, i, state})
			state, start = !state, i
		}
	}
	runs = append(runs, lineRun{start, len(codes), state})
	var best [2]startRun
	for k, high := range []bool{false, true} {
		best[k] = startRunAt(runs, ps, len(codes), high, sampleS)
	}
	k := -1
	switch {
	case best[0].ok && best[1].ok:
		k = b2ic(best[1].lead <= best[0].lead)
	case best[0].ok:
		k = 0
	case best[1].ok:
		k = 1
	}
	if k < 0 {
		return
	}
	m.startW, m.startLead, m.startHigh = best[k].w, best[k].lead, k == 1
}

// lineRun is a run of a line's samples at one level: samples i0 … i1-1.
type lineRun struct {
	i0, i1 int
	high   bool
}

// startRun is the pulse at one level that starts the messages: its width
// threshold and how far past a message's start it ends; ok false: none.
type startRun struct {
	w, lead float64
	ok      bool
}

// startRunAt is startPulse's search at one level (high) of the line's runs
// over a record of n samples sampleS apart, against the decode's packets ps.
// TRLC-LINKS: REQ-DSO-223
func startRunAt(runs []lineRun, ps []Packet, n int, high bool, sampleS float64) startRun {
	// a packet's start run: the longest at the level from the end of the
	// packet before (the record's start for the first) to its own start
	// (a preamble may lie between the idle and the packet: Qi's ones, USB
	// PD's, MDIO's clocks)
	starts := map[int]int{} // run index → the packet it starts
	first := 0              // the first run that may reach past the packet before (the packets in order)
	for j, p := range ps {
		if p.I0 <= 0 {
			continue
		}
		slack := max(2, (p.I1-p.I0)/100)
		from := 0
		if j > 0 {
			from = ps[j-1].I1 - slack
		}
		for first < len(runs) && runs[first].i1 <= from {
			first++
		}
		at := -1
		for i := first; i < len(runs); i++ {
			r := runs[i]
			if r.i0 > p.I0+slack {
				break
			}
			if r.high == high && r.i1 > from && (at < 0 || r.i1-r.i0 > runs[at].i1-runs[at].i0) {
				at = i
			}
		}
		if _, dup := starts[at]; at >= 0 && !dup {
			starts[at] = j
		}
	}
	other := 0
	for i, r := range runs {
		if _, isStart := starts[i]; r.high == high && !isStart && r.i0 > 0 && r.i1 < n {
			other = max(other, r.i1-r.i0)
		}
	}
	least, lead := 0, 0
	for i, j := range starts {
		r := runs[i]
		if r.i1 >= n || float64(r.i1-r.i0) <= 1.5*float64(other) {
			continue // its end not in the record, or no longer than another run
		}
		if least == 0 || r.i1-r.i0 < least {
			least = r.i1 - r.i0
		}
		lead = max(lead, r.i1-ps[j].I0)
	}
	if least == 0 || other == 0 {
		return startRun{}
	}
	return startRun{w: float64(other+least) / 2 * sampleS, lead: float64(max(lead, 0)) * sampleS, ok: true}
}

// sofThenUnit reports a bus whose frame-start trigger is a frame start and
// the unit after it (sofPattern).
// TRLC-LINKS: REQ-DSO-223
func sofThenUnit(proto int) bool {
	_, pat, _, ok := sofPattern(proto)
	return ok && len(pat) == 2 && pat[0].Kind == 1
}

// triggerAt is where a frame-start trigger of a frame start and a unit
// fires in packet p: the end of the first unit after its first frame-start
// span ("sof", or a sync: "start"), p's start when it holds none.
// TRLC-LINKS: REQ-DSO-223
func triggerAt(spans []decode.Span, p Packet) int {
	sof := false
	for _, s := range spans {
		if s.I0 < p.I0 || s.Kind == "gap" {
			continue
		}
		if s.I0 > p.I1 {
			break
		}
		if s.Kind == "sof" || s.Kind == "start" {
			sof = true
			continue
		}
		if sof {
			return min(s.I1, p.I1)
		}
	}
	return p.I0
}

// opensWith reports packet p's first span reading text.
// TRLC-LINKS: REQ-DSO-223
func opensWith(spans []decode.Span, p Packet, text string) bool {
	for _, s := range spans {
		if s.I0 >= p.I0 && s.Kind != "gap" {
			return s.Text == text
		}
	}
	return false
}

// uartIdle is the idle-gap width the pulse qualifier triggers after: midway
// between the longest high time inside a message and the shortest idle
// between two; 0 when the record shows no such gap (a stream with no pauses).
// TRLC-LINKS: REQ-DSO-223
func uartIdle(m busMsgs) float64 {
	if !(m.highRun > 0) || !(m.idle > 1.5*m.highRun) {
		return 0
	}
	return (m.highRun + m.idle) / 2
}

// sofPattern is the frame-start match a protocol's hardware matcher takes,
// with what it names; ok false when the bus has none (UART). I2C's own
// matcher fires on the address byte after every START with an empty match;
// ARINC 429's words are frames each; a MIL-1553 message opens with a command
// word; the others' decoders report the start of a frame, so a frame's first
// unit after it.
// TRLC-LINKS: REQ-DSO-223
func sofPattern(proto int) (bytes []int, pattern []engine.PatternElem, name string, ok bool) {
	anyUnit := engine.PatternElem{Kind: 2}
	switch proto {
	case framecalc.ProtoI2C:
		return nil, nil, "I2C START (address byte)", true
	case framecalc.ProtoARINC429:
		return nil, []engine.PatternElem{anyUnit}, "ARINC word", true
	case framecalc.ProtoMIL1553:
		return nil, []engine.PatternElem{{Kind: 2, Value: engine.MILCommand, Mask: engine.MILCommand}}, "1553 command word", true
	case framecalc.ProtoSPI, framecalc.ProtoManchester, framecalc.ProtoSENT, framecalc.ProtoCAN, framecalc.ProtoUSB, framecalc.ProtoFlexRay:
		return nil, []engine.PatternElem{{Kind: 1}, anyUnit}, protoName(proto) + " frame start", true
	case framecalc.ProtoMIDI: // a status byte opens a message: the UART receiver's unit match
		return nil, []engine.PatternElem{midiStatus}, "MIDI status byte", true
	}
	if proto > framecalc.ProtoFlexRay && proto < framecalc.NumProtos { // a break, a reset, a leader: the frame start
		return nil, []engine.PatternElem{{Kind: 1}, anyUnit}, protoName(proto) + " frame start", true
	}
	return nil, nil, "", false
}

// defaultMatch reports a match the frame-start trigger may replace: none,
// or one a frame-start trigger set (SOF then any unit, one any unit, or a
// MIL-1553 command word). Bytes a user picked or typed stay, a typed SOF
// with more after it too.
// TRLC-LINKS: REQ-DSO-223
func defaultMatch(p engine.SerialParams) bool {
	anyUnit := func(e engine.PatternElem) bool { return e.Kind == 2 && e.Mask == 0 }
	cmd := engine.PatternElem{Kind: 2, Value: engine.MILCommand, Mask: engine.MILCommand}
	switch {
	case len(p.Bytes) > 0:
		return false
	case len(p.Pattern) == 0:
		return true
	case len(p.Pattern) == 2:
		return p.Pattern[0].Kind == 1 && anyUnit(p.Pattern[1])
	}
	return len(p.Pattern) == 1 && (anyUnit(p.Pattern[0]) || p.Pattern[0] == cmd || p.Pattern[0] == midiStatus)
}

// frameTrigger puts the hardware trigger on the start of the bus's frames
// and says what it chose ("TRIG: I2C START (address byte)"). A match the user
// set wins: the serial trigger arms on it. A bus with no frame-start matcher
// and no idle gap keeps the trigger it has.
// TRLC-LINKS: REQ-DSO-223, REQ-DSO-013
func (c *Controller) frameTrigger(m busMsgs) string {
	note, _, _ := c.frameTriggerAt(m)
	return note
}

// frameTriggerAt is frameTrigger, and, when the trigger it chose is a pulse
// on the line (own), how far into a message it fires (lead): the frame-start
// trigger's own lead is m.lead. A board
// whose protocol trigger cannot take the bus's frame start (a scope's
// receivers that match a few protocols' own conditions, not the core's
// frame starts) is told so at once; the bus is then framed by an idle
// trigger on its first line, the hardware pulse qualifier on its idle level
// firing where an idle longer than any inside a message ends, or by an
// edge on that line when the record shows no such idle.
// TRLC-LINKS: REQ-DSO-223, REQ-DSO-013
func (c *Controller) frameTriggerAt(m busMsgs) (note string, lead float64, own bool) {
	s := c.snap()
	msg, refused, armed := c.serialFrameStart(s)
	if armed {
		return msg, 0, false
	}
	if c.searchDropped() {
		return "", 0, false
	}
	if s.decProto == framecalc.ProtoUART {
		if w := uartIdle(m); w > 0 {
			c.idleTrigger(s.decChA, w, !s.decInv)
			return fmt.Sprintf("TRIG: UART first byte (idle > %s)", si(w, "s")), 0, true
		}
		if refused == "" {
			c.edgeOnBus(s)
			if m.idle == 0 { // one message, or part of one: nothing says how long they are apart
				return "TRIG: edge (no pause between UART messages seen on this record)", 0, false
			}
			return "TRIG: edge (no idle between UART messages to start on)", 0, false
		}
	}
	if refused == "" {
		c.edgeOnBus(s)
		return "TRIG: edge (no frame-start trigger for " + protoName(s.decProto) + ")", 0, false
	}
	// a screen of one message shows no pulse that starts the next: a
	// slower one does (an SD card's command and response in a screen of
	// half their period)
	if m.startW == 0 && m.featureS > 0 {
		if g := c.measureSlower(m, m.featureS, func(g busMsgs) bool { return g.startW > 0 }); g.startW > 0 {
			m.startW, m.startLead, m.startHigh = g.startW, g.startLead, g.startHigh
		}
		if c.searchDropped() {
			return "", 0, false
		}
	}
	if w := m.startW; w > 0 {
		c.idleTrigger(s.decChA, w, m.startHigh)
		level := map[bool]string{false: "low", true: "high"}[m.startHigh]
		return fmt.Sprintf("TRIG: %s frame start (%s > %s; the board's trigger has no %s receiver)", protoName(s.decProto), level, si(w, "s"), protoName(s.decProto)), m.startLead, true
	}
	c.edgeTrigger(s.decChA)
	return "TRIG: edge (the board's trigger has no " + protoName(s.decProto) + " receiver, and the bus no pulse to start on)", 0, true
}

// serialFrameStart arms the serial trigger on the bus's frame start (or the
// user's match) where the bus has a frame-start matcher: armed when it is
// the trigger, with the note; refused is the board's reason when it cannot
// take the frame start AUTO chose ("" when it takes it, or nothing was
// armed).
// TRLC-LINKS: REQ-DSO-223, REQ-DSO-013
func (c *Controller) serialFrameStart(s *sv) (note, refused string, armed bool) {
	se := c.serialTrig()
	if se == nil {
		return "", "", false
	}
	p := se.SerialConfig()
	user := !defaultMatch(p) && (s.decProto != framecalc.ProtoUART || s.decLayer != layerSBUS || !sbusStart(p))
	was := c.eng.Snapshot()
	msg, ok := c.serialFrameTrigger(s, p)
	if !ok {
		return "", "", false
	}
	if user {
		return msg, "", true
	}
	refused = c.serialRefusal()
	if c.searchDropped() { // the board's word did not come: the trigger from before
		se.SetSerialParams(p)
		se.SetSerialMode(was.SerialMode)
		c.eng.SetTrigType(was.TrigType)
		return "", "", false
	}
	if refused == "" {
		return msg, "", true
	}
	return "", refused, false
}

// serialVerdictWait bounds the wait for the board's word on a serial
// trigger armed (instrument.Stats.SerialBackend): the commit that programs
// it, and the records its levels are learned from (a line just switched on;
// seconds where records come slowly).
const serialVerdictWait = 10 * time.Second

// serialRefusal is why the board cannot take the serial trigger just
// armed, "" when it takes it or the engine says nothing of it (an engine
// with no instrument state: its own matcher takes every bus). A wait (the
// levels still being learned, the frame start's FPGA image loading) is no
// refusal: it is waited out, or AUTO would name a bus the board has a
// receiver for as having none.
// TRLC-LINKS: REQ-DSO-223, REQ-DSO-013
func (c *Controller) serialRefusal() string {
	if _, ok := c.eng.(typeLister); !ok {
		return ""
	}
	waits := c.patientFor(serialVerdictWait)
	for {
		st := c.eng.Snapshot()
		why, refused := strings.CutPrefix(st.SerialBackend, "none: ")
		switch {
		case st.SerialMode == 0:
			return ""
		case st.SerialBackend == "hardware":
			return ""
		case refused && !engine.Waiting(why):
			return why
		case !st.Running, waits.out(), c.searchDropped(): // a stopped board gives its word once it runs
			return ""
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// edgeTrigger puts an edge trigger on decoder line ch, rising: a bus with
// no frame start the board can trigger on is captured where its line moves.
// TRLC-LINKS: REQ-DSO-223
func (c *Controller) edgeTrigger(ch int) {
	c.setTrigTypeIndex(c.eng.Snapshot(), 0)
	c.eng.SetTrigSource(c.chOf(ch))
	c.eng.SetTrigSlope(true)
}

// edgeOnBus moves a trigger that watches another channel to the bus's line:
// triggered on something else, the bus runs through the screen.
// TRLC-LINKS: REQ-DSO-223
func (c *Controller) edgeOnBus(s *sv) {
	src := c.chOf(s.st.TrigSource)
	if src == c.chOf(s.decChA) || (s.decProto == framecalc.ProtoI2C || s.decProto == framecalc.ProtoSPI) && src == c.chOf(s.decChB) {
		return
	}
	c.edgeTrigger(s.decChA)
}

// serialFrameTrigger is frameTrigger's serial trigger, from the match p set:
// S.BUS's frame header, the user's own match, or the bus's frame-start
// match. It returns false for a bus with no frame-start matcher.
// TRLC-LINKS: REQ-DSO-223, REQ-DSO-013
func (c *Controller) serialFrameTrigger(s *sv, p engine.SerialParams) (string, bool) {
	if s.decProto == framecalc.ProtoUART && s.decLayer == layerSBUS && (defaultMatch(p) || sbusStart(p)) {
		p.Bytes, p.Pattern = []int{sbusHeader}, nil
		c.armSerialWith(p)
		return "TRIG: S.BUS frame start (0F)", true
	}
	if !defaultMatch(p) {
		c.armSerialWith(p)
		return "TRIG: your match " + strings.Join(tokensOf(p), " "), true
	}
	bytes, pattern, name, ok := sofPattern(s.decProto)
	if !ok {
		return "", false
	}
	p.Bytes, p.Pattern = bytes, pattern
	if s.decProto == framecalc.ProtoI2C {
		p.Addr, p.RW = -1, 2
	}
	c.armSerialWith(p)
	return "TRIG: " + name, true
}

// armSerialWith arms the serial trigger on the decoded bus with p's match
// (an empty match too: I2C's any address).
// TRLC-LINKS: REQ-DSO-223, REQ-DSO-013
func (c *Controller) armSerialWith(p engine.SerialParams) {
	se := c.serialTrig()
	if se == nil {
		return
	}
	c.syncDecodeView(true)
	c.eng.SetTrigType(0) // the hardware edge paces captures
	se.SetSerialParams(c.serialBus(p))
	se.SetSerialMode(engine.SerialTrigger)
}

// idleTrigger is a frame start after an idle: the hardware pulse qualifier
// on decoder line ch's idle level (high, or low when high is false), firing
// where an idle longer than w ends - a UART's first start bit after the
// idle between two messages, another bus's first edge after its idle.
// TRLC-LINKS: REQ-DSO-223
func (c *Controller) idleTrigger(ch int, w float64, high bool) {
	// the type first: the source and the polarity are the running type's
	// (an instrument state keeps each type's own), so set before it they
	// were the edge's and the pulse qualifier watched the line it had before
	c.setTrigTypeIndex(c.eng.Snapshot(), 1)
	c.eng.SetTrigSource(c.chOf(ch))
	c.eng.SetTrigSlope(high != c.upsideDown(c.chOf(ch))) // a high pulse: the idle of a line idling high
	c.placePulse()
	_ = c.editPulse(func() {
		c.pulseLvl, c.pulseCond = 0.5, engine.CondGreater
		c.pulseMin, c.pulseMax = w/2*1e9, w*1e9
	}, true)
}

// messageTimebase is the fastest timebase at least tdiv on which a message
// of length msg fits after the trigger, while the live readout still
// resolves the bus's shortest feature (framecalc.MinEnvelopeFeature points)
// or, past that, a sampled record does (readableFeature samples): BUS then
// decodes its sampled records at a lower frame rate (busRawFrames; a sped-up
// DCF77 minute at 20ms/div). tdiv itself when none does.
// TRLC-LINKS: REQ-DSO-223
func (c *Controller) messageTimebase(msg, lead, featureS, tdiv float64) float64 {
	after := (1 - busTrigPos) * 10
	if !(msg > 0) || len(c.tdivs) == 0 || (lead == 0 && msg <= after*tdiv) {
		return tdiv
	}
	// the message after the trigger, and its lead before it on the
	// screen's left (the trigger at busTrigPos, or later: busTrigPosFor)
	fits := func(t float64) bool {
		pre := busTrigPosFor(lead, t) * 10 * t
		return lead*1.1 <= pre && pre+(msg-lead)*1.05 <= 10*t
	}
	if fits(tdiv) {
		return tdiv
	}
	window := 12.5 // the serial trigger's wider window
	tds := c.tdivs // the ladder, ascending as the engine lists it
	if !slices.IsSorted(tds) {
		tds = slices.Clone(tds)
		slices.Sort(tds)
	}
	for _, t := range tds {
		if t < tdiv*0.999 || !fits(t) {
			continue
		}
		if featureS > 0 && featureS/(window*t/float64(c.hw.EnvelopePoints())) < framecalc.MinEnvelopeFeature &&
			featureS/c.recordSampleS(t) < readableFeature {
			break
		}
		return t
	}
	return tdiv
}

// busTrigPosMax is the latest AUTO in BUS puts the trigger: half the
// screen, the message's lead before it.
const busTrigPosMax = 0.5

// busTrigPosFor is where AUTO in BUS puts the trigger on a timebase of
// tdiv for a bus whose frame-start trigger fires lead seconds into its
// message (msgsOf): near the left (busTrigPos), or as far right as the lead
// needs, up to half the screen.
// TRLC-LINKS: REQ-DSO-223
func busTrigPosFor(lead, tdiv float64) float64 {
	if !(lead > 0) || !(tdiv > 0) {
		return busTrigPos
	}
	return min(busTrigPosMax, max(busTrigPos, lead*1.1/(10*tdiv)))
}

// messageLooks is how many timebases up the ladder AUTO in BUS measures a
// message the screen held none of whole (measureSlower), and messageRecords
// the records it reads at each: a message falls across a record's end on one
// and whole on the next. Three steps: a message just under a step's screen
// after the trigger (the bench DCF77's 174 ms minute at 20ms/div, 180 ms
// past the trigger) is cut there as often as not, whole one step up. A
// fourth for a shallow memory, whose record is little more than its screen:
// a 333 us SPI message at 200 kHz, found at 5us/div on a 16k record, is
// whole first on 100us/div's.
const (
	messageLooks   = 4
	messageRecords = 3
)

// measureSlower measures the bus's messages on slower timebases when the
// screen held no whole one: an IR Denon pair of 90 ms on 10ms/div's 125 ms
// screen was whole only where the trigger happened to fall, and AUTO left
// the timebase on which its live view never read it. Up to messageLooks
// steps up the ladder while a sampled record there still resolves the
// bus's shortest feature (readableFeature samples), up to messageRecords
// new records at each; the timebase goes back
// after, messageTimebase choosing the fastest that shows the message. m
// when no step measures one. want, when set, asks for a record that also
// shows what the trigger is chosen by (a UART's idle between two messages,
// the pulse that starts a bus's messages); the first message measured stands
// when none does.
// TRLC-LINKS: REQ-DSO-223
func (c *Controller) measureSlower(m busMsgs, featureS float64, want func(busMsgs) bool) busMsgs {
	if len(c.tdivs) == 0 || !(featureS > 0) {
		return m
	}
	prev := c.snap().st.TdivSet()
	defer c.setTdivNearest(prev)
	// the search's records, whole and resolving the bus (findSlowBus): the
	// BUS view's sampled ones are a screen's budget (a sample every 261 us
	// at 5ms/div, under the bench DCF77's 300 us pulse)
	if e, ok := c.eng.(searchViewLeaser); ok {
		e.LeaseSearchView(searchLease * messageLooks)
		defer e.LeaseSearchView(0)
	}
	tds := slices.Clone(c.tdivs)
	slices.Sort(tds)
	looks := 0
	var first busMsgs           // a slower record's message, without the idle asked for
	looked := new(sample.Frame) // the record decoded last, held while it is read
	defer func() { looked.Release() }()
	for _, t := range tds {
		if c.searchDropped() {
			return m // the timebase is put back
		}
		if t <= prev*1.001 {
			continue
		}
		if looks == messageLooks || featureS/c.recordSampleS(t) < readableFeature {
			break
		}
		looks++
		c.setTdivNearest(t)
		at := c.snap().st.TdivSet()
		var seen uint64 // the newest record a look here read
		for range messageRecords {
			after := seen
			// a record of the timebase that resolves the bus, not the live
			// envelope or a screen's sampled record shown first (a DCF77
			// pulse read off them is nothing, and the look gave up in 50 ms,
			// one search in five)
			coarse := false // a sampled record of the timebase came and does not resolve the bus
			accept := func(f *sample.Frame, _ bool) bool {
				if f.Snapshot.TdivS != 0 && math.Abs(f.Snapshot.TdivS-at) > 1e-3*at || after != 0 && f.Seq <= after ||
					f.Flags.Has(sample.Envelope) || !(f.SampleS > 0) {
					return false
				}
				reads := featureS/f.SampleS >= readableFeature
				coarse = coarse || !reads
				return reads
			}
			valid := 0       // the decoded record's own, which its last message's cut is judged by
			var line []uint8 // its trigger line (startPulse)
			decodeAt := func() (decode.Result, float64, bool) {
				f := c.frameCopy(searchable)
				if f == nil {
					return decode.Result{}, 0, false
				}
				if !accept(f, true) {
					f.Release()
					return decode.Result{}, 0, false
				}
				looked.Release() // the look before it
				seen, looked = max(seen, f.Seq), f
				res := framecalc.Decode(f, decodeParamsOf(c.snap()))
				valid = framecalc.Valid(f)
				line = framecalc.Channel(f, c.snap().decChA, valid)
				return res, f.SampleS, res.OK && len(res.Bytes) > 0
			}
			// a screen of slow frames takes its own time to capture
			wait := decimatedWait + time.Duration(20*at*float64(time.Second))
			l := c.detectWith(true, true, accept, decodeAt, wait)
			if want != nil && seen == after && !coarse && wait < idleLookWait {
				// the bus is known to run (a message was measured): its next
				// record comes, however slowly the board serves them, and a
				// look given up on left the trigger to chance. Not where the
				// timebase's records came and are too coarse: they stay so
				// (a 921600 Bd UART without an idle waited four seconds more
				// at 500us/div in every AUTO).
				l = c.detectWith(true, true, accept, decodeAt, idleLookWait-wait)
			}
			var got busMsgs
			if l.found && l.sampleS > 0 {
				got = msgsOf(l.res, l.sampleS, valid)
			}
			if got.longest > 0 {
				got.startPulse(line, anaPackets(l.res, valid), l.sampleS)
				got.middles(c, looked)
			}
			looked.Release()
			if got.longest > 0 {
				if want == nil || want(got) {
					return got
				}
				if first.longest == 0 {
					first = got // the message, should no record show the idle
				}
			}
			if seen == after {
				if coarse {
					looks = messageLooks // slower records are coarser still
				}
				break // no new record came
			}
		}
	}
	if want != nil {
		c.logf("panel: bus auto: no slower record shows where the bus's messages start")
	}
	if m.longest == 0 && first.longest > 0 {
		return first
	}
	return m
}

// idleLookWait is the least a look for a UART's idle waits for its record
// (measureSlower).
const idleLookWait = 4 * time.Second

// sessionProtos are the buses whose later frames read only after the
// frame that opens their session: a cJTAG escape and its scans (the scan
// format), a SWIM command and its count, address and bytes (read or
// written), a 1-Wire reset and its ROM command (a Read ROM's eight bytes).
// A screen that cuts a session reads its opening alone as a whole message,
// so the session is measured on the record that found it.
var sessionProtos = map[string]bool{"cjtag": true, "swim": true, "onewire": true}

// sessionOf is the longest session of a session bus (sessionProtos) on
// the search's decode, its samples sampleS apart; the last one is left out,
// the record may cut it. 0 for another bus.
// TRLC-LINKS: REQ-DSO-223
func sessionOf(res decode.Result, sampleS float64) float64 {
	if !sessionProtos[res.Proto] || !res.OK || !(sampleS > 0) {
		return 0
	}
	ps := anaPackets(res, 0)
	longest := 0.0
	for i, p := range ps {
		if i < len(ps)-1 && p.Complete {
			longest = max(longest, float64(p.I1-p.I0)*sampleS)
		}
	}
	return longest
}

// frameBus finishes AUTO in BUS and BUS entry's detection once the bus is
// filled in: the frame-start trigger, and for AUTO the trigger near the left
// and a timebase that shows a whole message (session: a session bus's, as
// the search measured it). It returns what the notice adds.
// TRLC-LINKS: REQ-DSO-223
func (c *Controller) frameBus(featureS float64, auto bool, session float64) string {
	const stopped = "stopped before the trigger was set"
	m := c.measureMsgs()
	// A UART's frame start is the idle between its messages: a screen that
	// does not show it as longer than a message's own high times (no idle
	// between two messages where the trigger fell in one shorter than the
	// screen, or a record too coarse to tell the idle from a character's
	// stop bits) is read again slower, until one shows it, so the trigger
	// AUTO chooses does not hang on which record it measured (the idle
	// trigger one AUTO, the edge the next).
	var want func(busMsgs) bool
	if c.snap().decProto == framecalc.ProtoUART && uartIdle(m) == 0 {
		want = func(g busMsgs) bool { return uartIdle(g) > 0 }
	}
	if auto && (m.longest == 0 || want != nil) {
		m = c.measureSlower(m, featureS, want)
	}
	if auto {
		m.featureS = featureS
	}
	if c.searchDropped() { // no setting changes after the key that ended it
		return stopped
	}
	m.longest = max(m.longest, session)
	note, lead, own := c.frameTriggerAt(m)
	if c.searchDropped() {
		return choose(note != "", note, stopped)
	}
	c.levelOnBus(m)
	if own {
		m.lead = lead // a pulse on the line fires where it ends
	}
	if auto {
		td := c.eng.Snapshot().TdivSet()
		t := c.messageTimebase(m.longest, m.lead, featureS, td)
		_ = c.setTrigPos(busTrigPosFor(m.lead, t))
		// where AUTO's framing came from, in the log
		c.logf("panel: bus auto: longest message %s (%s before its trigger), feature %s: %s/div framed at %s/div",
			si(m.longest, "s"), si(m.lead, "s"), si(featureS, "s"), si(td, "s"), si(t, "s"))
		if math.Abs(t-td) > 1e-3*td {
			c.setTdivNearest(t)
			note += ", " + si(t, "s") + "/div for a whole message"
		}
	}
	return note
}

// edgeOnGeneralImage puts the trigger back to an edge and waits (bounded)
// for the general image: a pulse or serial trigger runs on the qualifier or a
// protocol image, and a sweep that measured there, or while the image went
// back, fitted the vertical wrong (an ARINC 429 bus then went unfound, a
// UART's trigger was left off the signal). An edge on a qualifier image held
// for AUTO in BUS (HoldQualifyImage) is as on the general image.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func (c *Controller) edgeOnGeneralImage() {
	if st := c.eng.Snapshot(); st.SerialMode != 0 || st.TrigType != 0 {
		c.setTrigTypeIndex(st, 0)
	}
	for end, settled := c.now().Add(imageWait), 0; settled < 2 && c.now().Before(end) && !c.detectSync && !c.searchDropped(); time.Sleep(100 * time.Millisecond) {
		st := c.eng.Snapshot()
		general := st.Image == "" || st.Image == "general" || (st.Image == "qualify" && c.qualHeld.Load())
		if general && !strings.HasPrefix(st.Busy, "loading") {
			settled++
		} else {
			settled = 0
		}
	}
}

// endAutoset ends an AUTO sweep: the rows it changed are kept for the remote
// that started it, the busy flag drops, and the sweep's sample lease ends.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) endAutoset(stop chan struct{}) {
	// the rows the sweep changed, for the remote that started it: kept with
	// its number before the busy flag drops, so a snapshot that shows the
	// sweep ended also lists them
	c.mu.Lock()
	run, from := c.autosetRun, c.autosetFrom
	c.mu.Unlock()
	changed, _ := c.changesSince(from)
	c.mu.Lock()
	c.autosetBusy = false
	if c.autosetStop == stop {
		c.autosetStop = nil
	}
	c.autosetDone, c.autosetChanged = run, changed
	c.mu.Unlock()
	// The sweep's sample lease ends with it: held on, the live view stayed
	// the filtered decimated capture (2.34 MHz at 5us/div) for 3 s after.
	if e, ok := c.eng.(sampleViewLeaser); ok {
		e.LeaseSampleView(0)
	}
	c.syncStreamView() // BUS's Stream view streams again, the bus as AUTO left it
	c.pushLEDs()
}
