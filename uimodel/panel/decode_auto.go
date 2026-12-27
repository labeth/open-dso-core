// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
)

// Auto is no decoding mode (REQ-DSO-214): it detects the bus once and fills
// the protocol, its lines, rate, SPI mode and bit order into the decoder
// settings, which then decode the bus everywhere (the strip, BUS, Stream, the
// serial trigger, the web and the phone) as if typed in. A detection per
// capture flipped the protocol on a bad frame and cost CPU on every one. One
// thing it kept: when the bus it found stops decoding while captures keep
// coming (the probes moved to another bus), Auto detects again, once.

// autoLostAfter is how long the filled-in settings may decode nothing,
// while captures come, before Auto detects again; autoLostCaptures is how
// many such captures that takes at the least. One bad capture never does.
const (
	autoLostAfter    = 2 * time.Second
	autoLostCaptures = 3
)

// autoWatch is what Auto filled in and whether that still decodes (guarded
// by Controller.mu). The zero value is settings set by hand: never watched.
type autoWatch struct {
	filled bool      // the decoder settings are a detection's, no hand edit since
	guess  bool      // the SPI mode among them is one the record did not tell
	armed  bool      // they decoded the bus since: losing it detects again
	good   time.Time // the last capture they decoded
	tdiv   float64   // that capture's timebase
	bad    int       // captures since that decoded nothing
	seen   frameKey  // the capture judged last
}

// readsBus reports a decode that found the bus on the lines: units, or a
// packet longer than the record, whose bytes nothing places
// (decode.CutEdges) while its lines and levels are the bus's.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-222
func readsBus(res decode.Result) bool {
	return res.OK && (len(res.Bytes) > 0 || slices.ContainsFunc(res.Spans, func(s decode.Span) bool { return s.Kind == "gap" }))
}

// decodesBus reports a decode that read the bus: units, nearly all sound. A
// bus read with another's settings still yields units, with errors among
// them (a 115200 Bd line read at 460800 Bd: one unit in five a framing
// error); one error is a unit cut by the record's edge.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-222
func decodesBus(res decode.Result) bool {
	if !readsBus(res) {
		return false
	}
	bad := 0
	for _, sp := range res.Spans {
		if strings.HasSuffix(sp.Kind, "error") {
			if bad++; bad > 1 && 10*bad >= len(res.Bytes) {
				return false // more errors only confirm it
			}
		}
	}
	return true
}

// watchBus judges each new capture against the settings Auto filled in, and
// detects again once when they have decoded nothing for autoLostAfter (and
// autoLostCaptures captures) after decoding the bus. A capture the live
// envelope cannot resolve, or with no edges on either line, says nothing
// about the bus: a detection there would find nothing and leave the bus that
// comes next undetected. Nor does one at another timebase than the bus last
// decoded at: turned closer, a screen holds a few bits of one character, and
// a detection would take the timebase back. With no captures (stopped, or Normal with nothing
// triggering) nothing is judged. AUTO's sweep, whose scales and offsets are not
// the bus's, says nothing of it either, and the time it took is not counted: a
// detection started in it moved the timebase under it. It runs within OnFrame: the detection itself
// runs off it.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-222
func (c *Controller) watchBus(s *sv, f *sample.Frame) {
	k := keyOf(f)
	c.mu.Lock()
	w, busy := c.auto, c.ui.busDetecting
	streaming := c.decMode == decModeStream
	if c.autosetBusy && w.filled {
		c.auto.good, c.auto.bad, busy = c.now(), 0, true
	}
	c.mu.Unlock()
	if !w.filled || busy || streaming || s.decProto == framecalc.ProtoOff || !s.st.Running ||
		k == (frameKey{}) || k == w.seen || f.Flags.Has(sample.Envelope) || (f.Content == sample.PeakPairs && !f.Flags.Has(sample.Ordered)) {
		return
	}
	res := framecalc.Decode(f, decodeParamsOf(s))
	good := decodesBus(res)
	// says nothing of the bus: an envelope too coarse for it, or lines with no
	// edges (a probe off, a gap in the traffic)
	neutral := !good && (f.Content == sample.PeakPairs && f.Flags.Has(sample.Ordered) && !res.OK && strings.Contains(res.Error, "not resolved") || idleLines(f, decodedLines(s)) ||
		w.armed && f.Snapshot.TdivS > 0 && w.tdiv > 0 && math.Abs(f.Snapshot.TdivS-w.tdiv) > 1e-3*w.tdiv)
	now := c.now()
	c.mu.Lock()
	if !c.auto.filled || c.auto.seen == k || c.autosetBusy { // AUTO may have begun while the capture was decoded
		c.mu.Unlock()
		return
	}
	c.auto.seen = k
	switch {
	case good:
		c.auto.armed, c.auto.good, c.auto.tdiv, c.auto.bad = true, now, f.Snapshot.TdivS, 0
	case !neutral:
		c.auto.bad++
	}
	lost := c.auto.armed && c.auto.bad >= autoLostCaptures && now.Sub(c.auto.good) >= autoLostAfter
	if lost {
		c.auto.armed = false // once: the next detection, or a bus decoding again, re-arms it
		c.toastLocked("AUTO: "+protoName(s.decProto)+" stopped decoding - detecting the bus again", 2000*time.Millisecond)
	}
	c.mu.Unlock()
	if lost {
		c.job(c.autoDecode) // OnFrame's caller holds the frame source
	}
}

// decodedLines are the channels the bus decoded is on.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-222
func decodedLines(s *sv) []int {
	if framecalc.TwoLine(s.decProto) {
		return []int{s.decChA, s.decChB}
	}
	return []int{s.decChA}
}

// idleLines reports a capture with no edges on any of the lines.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-222
func idleLines(f *sample.Frame, lines []int) bool {
	valid := framecalc.Valid(f)
	return !slices.ContainsFunc(lines, func(ch int) bool { return decode.ShortestRun(framecalc.Channel(f, ch, valid)) != 0 })
}

// channelsLooked names the channels a search takes, and the one that is off.
// TRLC-LINKS: REQ-DSO-223
func (c *Controller) channelsLooked() string {
	on, _ := c.sampledNow()
	return channelsOf(on, c.nch, " or ")
}

// channelsOf names the channels of a scope with nch that a search takes, those
// that are on: "CH1 or CH2", "CH1 (CH2 is off)".
// TRLC-LINKS: REQ-DSO-223
func channelsOf(on [maxChans]bool, nch int, and string) string {
	switch {
	case nch > 2:
		return "the channels that are on"
	case nch == 2 && !on[1] && on[0]:
		return "CH1 (CH2 is off)"
	case nch == 2 && !on[0] && on[1]:
		return "CH2 (CH1 is off)"
	}
	return "CH1" + and + "CH2"
}
