// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/labeth/open-dso-core/analysis"
	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// BUS (REQ-DSO-214): entering it with decode off finds the bus and decodes
// it; the pane lists the complete packets as a fixed-column hex dump with a
// separate string box, those of the capture on screen. Adjust
// selects a packet, its push picks bytes to trigger on; Position moves the
// trigger, and its push switches it to jumping match to match (pushed again,
// back to the trigger); the S/DIV push zooms onto the selected packet. BUS again shows the eye diagram (REQ-DSO-215).

// Eye grid size: 2 UI across 384 columns (2 px each, 768 px), the plot's
// height in 2 px rows; the eye is fed at least eyeFeedSPU samples per UI
// (every sample of a fast bus: the edges' timing figures need them, and the
// web's eye folds them all) and at most eyeMaxFed samples a capture (the
// fold costs about 1 ms per 1000 samples on the device's core).
const (
	eyeCols    = 384
	eyeFeedSPU = 256
	eyeMaxFed  = 16384
	// eyeRestartOff captures in a row off the folded bit period restart the
	// eye: the bus's rate changed.
	eyeRestartOff = 3
)

// eyeRows is the eye grid's height: half the rows the screen has for it.
// TRLC-LINKS: REQ-DSO-214
func eyeRows(screenH int) int { return (screenH - 148) / 2 }

// busDecoding reports a bus being decoded (decode not off).
// TRLC-LINKS: REQ-DSO-214
func busDecoding(s *sv) bool { return s.decProto != framecalc.ProtoOff }

// busListKey is what the packet list belongs to: a change starts it over.
// SPI's data delay counts as set: Auto's, re-measured on every full-rate
// record, moved by a fraction of a nanosecond and started the list over and
// ended BUS's full-rate lease mid-read (a 10 MHz bus at 10us/div decoded
// only the frames that happened to be full-rate).
// TRLC-LINKS: REQ-DSO-214
func busListKey(s *sv) string {
	var buf [internMax]byte
	b := appendInts(buf[:0], s.decProto, s.decBaud, s.decChA, s.decChB, b2ic(s.decCPOL), b2ic(s.decCPHA), b2ic(s.decLSB),
		s.decLayerAddr, s.decLayerDir, b2ic(s.decInv), s.decDataBaud)
	b = append(strconv.AppendFloat(b, s.st.TdivS, 'g', -1, 64), ' ')
	if s.decDelayAuto {
		b = append(b, "auto"...)
	} else {
		b = strconv.AppendFloat(b, s.decDelayNs, 'g', -1, 64)
	}
	b = append(append(b, ' '), s.decLayer...)
	return intern(append(append(b, ' '), s.decParity...))
}

// appendInts appends the numbers, a space after each.
// TRLC-LINKS: REQ-DSO-214
func appendInts(b []byte, ns ...int) []byte {
	for _, n := range ns {
		b = append(strconv.AppendInt(b, int64(n), 10), ' ')
	}
	return b
}

// busFrame decodes the frame and offers its packets to the held list.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) busFrame(a *anaState, s *sv, f *sample.Frame) {
	was := a.busKey
	c.decodeBus(a, s, f)
	if a.busKey != was {
		a.busAt = s.now
	}
}

// decodeBus is busFrame's decode.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) decodeBus(a *anaState, s *sv, f *sample.Frame) {
	other := a.listProto != s.decProto
	if other { // another protocol: none of these are its packets
		a.list.Reset()
		a.live, a.listKey, a.listProto = nil, "", s.decProto
	}
	if s.decProto == framecalc.ProtoOff {
		a.res, a.resOK, a.live, a.rawKey = decode.Result{}, false, nil, ""
		a.busKey = a.key
		c.endBusRaw()
		return
	}
	keep, was := !other && c.keepsBus(a, s, f), a.res
	a.busFor = c.busFocus(a, a.g, s, keyOf(f))
	a.busOf[0], a.busOf[1] = framecalc.Captured(f)
	a.res, a.recTdivS = framecalc.DecodeAt(f, decodeParamsOf(s), a.busFor), f.Snapshot.TdivS
	c.busRawFrames(a, s, f)
	if keep && !a.res.OK {
		a.res = was
		return
	}
	before := a.busKey
	a.resOK, a.busKey, a.busG = a.res.OK, a.key, a.g
	a.busClip = clippedLines(s, f)
	c.noteSPIEye(s, f)
	c.noteBusFound(s, &a.res)
	touch := c.hd.Load() != nil
	stale := staleFrame(s, f) // the touch layout keeps the rows before, marked as old, until one of the settings now is shown
	if k := busListKey(s); !stale && k != a.listKey {
		a.list.Reset()
		a.listKey = k
	}
	if !a.resOK {
		a.live = nil
		if touch {
			a.oldBus(before, s)
		} else {
			a.list.Update(nil)
		}
		return
	}
	a.live = layerPackets(s, a.res.Proto, anaPackets(a.res, a.g.valid))
	switch {
	case touch && stale:
		if len(a.list.Rows()) > 0 {
			a.busKey = before
		}
	case touch && len(a.live) == 0 && s.st.Running:
		a.oldBus(before, s)
	default:
		a.list.Update(a.live) // the lane's packets
	}
}

// busFocus is what a decode of the record on screen (k, of geometry g) has to hold when it
// cannot take all of it: the window, the cursors, and on a stopped scope the
// packet selected (c.amu held).
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) busFocus(a *anaState, g geom, s *sv, k frameKey) framecalc.Focus {
	left, n := windowOf(g, s)
	win := float64(n)
	if c.hd.Load() != nil { // the touch layout has a window of its own
		from, to := math.Float64frombits(c.hdWindow[0].Load()), math.Float64frombits(c.hdWindow[1].Load())
		if to > from {
			left, win = from*float64(g.valid), (to-from)*float64(g.valid)
		}
	}
	at := framecalc.Focus{I0: clampInt(int(left), 0, g.valid), I1: clampInt(int(left+win), 0, g.valid)}
	if s.curOn {
		at.Marks[0], at.Marks[1] = max(0, int(left+s.curX[0]*win)), max(0, int(left+s.curX[1]*win))
	}
	if rows := a.list.Rows(); !s.st.Running && a.busKey == k && len(rows) > 0 {
		at.Marks[2] = rows[a.list.Selected()].I0
	}
	return at
}

// partly says which stretch of the record the packets are of, "" all of it
// (c.amu held).
// TRLC-LINKS: REQ-DSO-214
func (a *anaState) partly() string {
	main, trig := a.mainPart()
	if main.Upto <= main.From {
		return ""
	}
	return join(si(float64(main.Upto-main.From)*a.busG.sampleS, "s"), " around the view", choose(trig, " and the trigger", ""),
		"; the record is ", si(float64(a.busG.valid)*a.busG.sampleS, "s"))
}

// mainPart is the stretch about the view, of the ones the packets are of, and
// whether the trigger lies in another; empty when they are of all the record
// (c.amu held).
// TRLC-LINKS: REQ-DSO-214
func (a *anaState) mainPart() (main decode.Part, trig bool) {
	parts := a.res.Parts
	if len(parts) == 0 {
		return main, false
	}
	mid := (a.busFor.I0 + a.busFor.I1) / 2
	main = parts[0]
	for _, p := range parts {
		if mid >= p.From && mid < p.Upto {
			main = p
		}
	}
	if t := int(a.busG.edgeX); a.busG.edgeX >= 0 {
		trig = t < main.From || t >= main.Upto
	}
	return main, trig
}

// coversShort is covers for a list with little room: "40 us of 4.19 ms", or
// "whole record" (c.amu held).
// TRLC-LINKS: REQ-DSO-214
func (a *anaState) coversShort() string {
	n, of := a.busG.valid, a.busOf[1]-a.busOf[0]
	if main, _ := a.mainPart(); main.Upto > main.From {
		of = main.Upto - main.From
	}
	dur := func(samples int) string { return si(float64(samples)*a.busG.sampleS, "s") }
	switch {
	case of > 0 && of < n:
		return join(dur(of), " of ", dur(n))
	case a.covers() != "":
		return "whole record"
	}
	return ""
}

// covers is partly for the lists: they say what they are of also when that is
// all of a record of which the screen shows less ("" the screen shows it all;
// c.amu held).
// TRLC-LINKS: REQ-DSO-214
func (a *anaState) covers() string {
	n, of := a.busG.valid, a.busOf[1]-a.busOf[0]
	dur := func(samples int) string { return si(float64(samples)*a.busG.sampleS, "s") }
	switch part := a.partly(); {
	case part != "":
		return part
	case of > 0 && of < n:
		return join("the longest stretch without a gap, ", dur(of), "; the record is ", dur(n))
	case n > 0 && a.busFor.I1-a.busFor.I0 < n*9/10:
		return join("all ", dur(n), " of the record")
	}
	return ""
}

// busHits counts the rows the match tokens hit: the rows and a frame's
// packets are replaced whole, never changed in place, so the count holds
// for the same rows and tokens (the caption asks at every display tick).
type busHits struct {
	rows    *Packet
	n, hits int
	want    string // busWant.key
	have    bool
}

// busWant is what the serial trigger waits for, as the packet list looks for
// it: the match tokens and, on I2C, the address (-1 any) and the direction (0
// write, 1 read, 2 either).
type busWant struct {
	toks     []string
	addr, rw int
}

// wanted is the serial trigger's condition on the decoded bus.
// TRLC-LINKS: REQ-DSO-214
func wanted(s *sv) busWant {
	w := busWant{toks: matchTokens(s), addr: -1, rw: 2}
	if s.hasSerial && s.decProto == framecalc.ProtoI2C {
		w.addr, w.rw = s.serial.Addr, s.serial.RW
	}
	return w
}

// any reports whether there is something to look for.
// TRLC-LINKS: REQ-DSO-214
func (w busWant) any() bool { return len(w.toks) > 0 || w.addr >= 0 || w.rw != 2 }

// key tells one condition from another.
// TRLC-LINKS: REQ-DSO-214
func (w busWant) key() string {
	if w.addr < 0 && w.rw == 2 {
		return join1(w.toks)
	}
	return w.words()
}

// words are the condition as it is read: "0x50 write 55 AA", "55 AA".
// TRLC-LINKS: REQ-DSO-214
func (w busWant) words() string {
	said := ""
	if w.addr >= 0 {
		said = "0x" + hex2(byte(w.addr)) //nolint:gosec // G115: an address of 7 bits
	}
	if w.rw != 2 {
		said = strings.TrimSpace(join(said, choose(w.rw == 1, " read", " write")))
	}
	switch {
	case said == "":
		return matchWords(w.toks)
	case len(w.toks) == 0:
		return said
	}
	return join(said, " ", matchWords(w.toks))
}

// holds reports whether packet p meets the condition.
// TRLC-LINKS: REQ-DSO-214
func (w busWant) holds(p Packet) bool {
	if w.addr >= 0 && (!p.HasAddr || p.Addr != w.addr) || w.rw != 2 && (!p.HasAddr || p.Read != (w.rw == 1)) {
		return false
	}
	return len(w.toks) == 0 && w.any() || tokMatch(w.toks, p)
}

// matchHits is how many of rows meet the trigger's condition (c.amu).
// TRLC-LINKS: REQ-DSO-214
func (a *anaState) matchHits(rows []Packet, w busWant) int {
	var first *Packet
	if len(rows) > 0 {
		first = &rows[0]
	}
	key := w.key()
	if h := a.hits; h.have && h.rows == first && h.n == len(rows) && h.want == key {
		return h.hits
	}
	n := 0
	for i := range rows {
		if w.holds(rows[i]) {
			n++
		}
	}
	a.hits = busHits{rows: first, n: len(rows), hits: n, want: key, have: true}
	return n
}

// busMarks are the strip's packet marks for a frame's packets, the
// selected one and the trigger's condition, built once for them; gen numbers each
// build.
type busMarks struct {
	live   *Packet
	n, sel int
	want   string // busWant.key
	marks  []wsview.PacketMark
	gen    uint64
	have   bool
}

// marksGen numbers the strip's mark builds (wsview.BusPane.MarksGen).
var marksGen atomic.Uint64

// packetMarks are the strip's marks of live: the selected packet (liveSel)
// boxed, those meeting the trigger's condition ticked (c.amu). The slice is shared
// and must not be changed.
// TRLC-LINKS: REQ-DSO-214
func (a *anaState) packetMarks(live []Packet, liveSel int, w busWant) ([]wsview.PacketMark, uint64) {
	var first *Packet
	if len(live) > 0 {
		first = &live[0]
	}
	key := w.key()
	if m := a.marks; m.have && m.live == first && m.n == len(live) && m.sel == liveSel && m.want == key {
		return m.marks, m.gen
	}
	var marks []wsview.PacketMark
	at := listedAt(a.list.Rows(), live)
	for i, q := range live {
		n := i + 1 // with no whole one the list has the pieces
		if at != nil {
			n = at[i] + 1
		}
		marks = append(marks, wsview.PacketMark{
			Num: n, Bad: slices.Contains(q.ByteErr, true),
			I0: q.I0, I1: q.I1, Sel: i == liveSel, Match: w.holds(q),
			Text: q.Note, Err: q.Bad(),
		})
	}
	a.marks = busMarks{live: first, n: len(live), sel: liveSel, want: key, marks: marks, gen: marksGen.Add(1), have: true}
	return marks, a.marks.gen
}

// listedAt is the row each of a capture's packets is listed at (-1: none), nil
// for an empty list. The rows are of the same capture, or, in the touch layout,
// of one before, marked as old: then none of these is among them.
// TRLC-LINKS: REQ-DSO-214
func listedAt(rows, live []Packet) []int {
	if len(rows) == 0 {
		return nil
	}
	at := make([]int, len(live))
	for i := range live {
		at[i] = placeIn(rows, &live[i])
	}
	return at
}

// placeIn is the place of packet p of a record in ps, which are in time order, -1
// when it is not among them.
// TRLC-LINKS: REQ-DSO-214
func placeIn(ps []Packet, p *Packet) int {
	for i := sort.Search(len(ps), func(i int) bool { return ps[i].I0 >= p.I0 }); i < len(ps) && ps[i].I0 == p.I0; i++ {
		if analysis.SamePacket(&ps[i], p) {
			return i
		}
	}
	return -1
}

// selectedLive is the selected packet's index among the frame's packets
// (-1 when the frame does not hold it), for the strip's box and the zoom.
// TRLC-LINKS: REQ-DSO-214
func selectedLive(a *anaState, partial bool, sel int) int {
	rows := a.list.Rows()
	if partial || sel < 0 || sel >= len(rows) {
		return sel // the rows are the frame's own fragments, or there are none
	}
	return placeIn(a.live, &rows[sel])
}

// tokMatch reports whether a packet holds the match tokens (55, A?, ??, ERR).
// SOF is the packet's start: the units after it open the packet. CMD is a
// MIL-1553 message's command word, its first (two bytes); it opens the packet.
// TRLC-LINKS: REQ-DSO-214
func tokMatch(toks []string, p Packet) bool {
	if len(toks) > 0 && (toks[0] == "SOF" || toks[0] == "CMD") {
		return tokMatchOpening(toks, p)
	}
	n := len(toks)
	if n == 0 || n > len(p.Bytes) {
		return false
	}
	for i := 0; i+n <= len(p.Bytes); i++ {
		if tokMatchAt(toks, p, i) {
			return true
		}
	}
	return false
}

// tokMatchOpening is tokMatch for tokens that open on SOF or CMD: the units
// after the opening, from the packet's start.
// TRLC-LINKS: REQ-DSO-214
func tokMatchOpening(toks []string, p Packet) bool {
	skip := 0
	if toks[0] == "CMD" {
		if !p.HasAddr || len(p.Bytes) < 2 {
			return false
		}
		skip = 2
	}
	if len(toks) == 1 {
		return len(p.Bytes) > 0
	}
	q := p
	q.Bytes = p.Bytes[skip:]
	if len(p.ByteErr) > skip {
		q.ByteErr = p.ByteErr[skip:]
	} else {
		q.ByteErr = nil
	}
	return tokMatchAt(toks[1:], q, 0)
}

// tokMatchAt reports whether the match tokens hold at byte i of a packet.
// TRLC-LINKS: REQ-DSO-214
func tokMatchAt(toks []string, p Packet, i int) bool {
	n := len(toks)
	if n == 0 || i+n > len(p.Bytes) {
		return false
	}
	for j := range n {
		bad := i+j < len(p.ByteErr) && p.ByteErr[i+j]
		if !tokByte(toks[j], p.Bytes[i+j], bad) {
			return false
		}
	}
	return true
}

// tokByte reports whether one match token holds a byte (bad: decoded with
// an error): ERR, STS (a MIDI status byte) or two hex digits, ? any.
// TRLC-LINKS: REQ-DSO-214
func tokByte(t string, b byte, bad bool) bool {
	if t == "ERR" {
		return bad
	}
	if bad {
		return false
	}
	if t == "STS" {
		return b >= 0x80
	}
	const d = "0123456789ABCDEF" // hex2's digits, without its string
	return len(t) == 2 && (t[0] == '?' || t[0] == d[b>>4]) && (t[1] == '?' || t[1] == d[b&15])
}

// clippedLines are the lines the bus is read on that stand at the converter's
// end in f ("CH1", "CH1 and CH2", "" none): what is read there may be wrong.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-214
func clippedLines(s *sv, f *sample.Frame) string {
	lines := []int{s.decChA, s.decChB}
	if !busTwoLines(s.decProto) {
		lines = lines[:1]
	}
	said := ""
	for _, ch := range lines {
		if ch < 0 || ch >= len(f.Traces) {
			continue
		}
		if low, high := measure.TraceClips(&f.Traces[ch], framecalc.Valid(f)); low || high {
			said = join(said, choose(said == "", "", " and "), "CH", itoa(ch+1))
		}
	}
	return said
}

// busTwoLines reports a protocol that is read on two lines.
// TRLC-LINKS: REQ-DSO-214
func busTwoLines(proto int) bool {
	return framecalc.TwoLine(proto) || proto == framecalc.ProtoI2C || proto == framecalc.ProtoSPI
}

// busRows are the listed packets, those the record cuts among them, or only
// the fragments (partial) when nothing on the record is complete (a packet
// longer than the screen).
// TRLC-LINKS: REQ-DSO-214
func busRows(a *anaState) (rows []Packet, partial bool) {
	if r := a.list.Rows(); len(r) > 0 {
		return r, false
	}
	return a.live, len(a.live) > 0
}

// busAcquiring is the list's word while it waits with the plot.
const busAcquiring = "Acquiring"

// busWaits reports a running scope whose last capture is of another time per
// division than the one set: the plot shows no picture of it any more and
// says it is acquiring, for as long as the first capture takes, so what was
// read in that capture is not on screen either. After any other change the
// old picture stays until the next, and its packets with it.
// TRLC-LINKS: REQ-DSO-214
func busWaits(s *sv, a *anaState) bool {
	if a.recTdivS > 0 && a.listProto != s.decProto && s.decProto != framecalc.ProtoOff {
		return true // what was read of it was read as another protocol
	}
	return s.st.Running && a.recTdivS > 0 && s.st.TdivS > 0 && math.Abs(a.recTdivS-s.st.TdivS) > 1e-3*s.st.TdivS
}

// busShown are the listed packets and the capture's own (live) as they are
// on screen: none while the plot waits for a capture (busWaits), and none of
// a protocol set before.
// TRLC-LINKS: REQ-DSO-214
func busShown(s *sv, a *anaState) (rows, live []Packet, partial bool) {
	if busWaits(s, a) || a.listProto != s.decProto { // or not decoded yet as the protocol now set
		return nil, nil, false
	}
	rows, partial = busRows(a)
	return rows, a.live, partial
}

// busSelected is the selected row (-1 none).
// TRLC-LINKS: REQ-DSO-214
func busSelected(a *anaState, rows []Packet, partial bool) int {
	if len(rows) == 0 {
		return -1
	}
	if partial {
		return clampInt(a.cutSel, 0, len(rows)-1)
	}
	return clampInt(a.list.Selected(), 0, len(rows)-1)
}

// selectRow selects row i of the n listed, the nearest one there is: one of
// the kept packets, or of the capture's cut ones where those are listed (c.amu).
// TRLC-LINKS: REQ-DSO-214
func (a *anaState) selectRow(i, n int, partial bool) {
	i = clampInt(i, 0, n-1)
	if partial {
		a.cutSel = i
		return
	}
	a.list.Select(i)
}

// busAdjust moves the selection by dir packets.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-213
func (c *Controller) busAdjust(dir int) {
	s := c.snap()
	c.amu.Lock()
	if !busDecoding(s) {
		c.amu.Unlock()
		c.toast("No bus decoded: push Adjust to try again", 1500*time.Millisecond)
		return
	}
	rows, _, partial := busShown(s, &c.ana)
	if len(rows) == 0 {
		c.amu.Unlock()
		c.toast("No packets on screen", 1500*time.Millisecond)
		return
	}
	sel := busSelected(&c.ana, rows, partial)
	c.ana.selectRow(sel+dir, len(rows), partial)
	p := rows[clampInt(sel+dir, 0, len(rows)-1)]
	g := c.ana.g
	c.amu.Unlock()
	if s.zoom > 1 {
		c.panToPacket(g, p)
	}
}

// busNextMatch is Position < > in BUS: the next or previous packet that meets
// the trigger's condition.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-213
func (c *Controller) busNextMatch(dir, steps int) {
	s := c.snap()
	want := wanted(s)
	c.amu.Lock()
	if !busDecoding(s) {
		c.amu.Unlock()
		c.toast("No bus decoded: push Adjust to try again", 1500*time.Millisecond)
		return
	}
	if !want.any() {
		c.amu.Unlock()
		c.toast("No match bytes yet: push Adjust to pick them from a packet", 1800*time.Millisecond)
		return
	}
	rows, _, partial := busShown(s, &c.ana)
	sel := busSelected(&c.ana, rows, partial)
	hit := -1
	for j := sel + dir; j >= 0 && j < len(rows) && steps > 0; j += dir {
		if want.holds(rows[j]) {
			hit = j
			steps--
		}
	}
	if hit >= 0 {
		c.ana.selectRow(hit, len(rows), partial)
		p, g := rows[hit], c.ana.g
		c.amu.Unlock()
		if s.zoom > 1 {
			c.panToPacket(g, p)
		}
		return
	}
	part := c.ana.partly() != ""
	c.amu.Unlock()
	where := "below"
	if dir < 0 {
		where = "above"
	}
	c.toast("No more packets with "+want.words()+" "+where+choose(part, " in the part decoded: move the view for more", ""), 1500*time.Millisecond)
}

// busToTrigger is Position leaving BUS's next match: the packet list back
// to the trigger's packet and a zoom window back on the trigger (the
// trigger position stays where it was set).
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) busToTrigger(s *sv) {
	if s.zoom > 1 {
		_ = c.setZoomOff(0) // cannot fail
	}
	c.amu.Lock()
	c.ana.list.SelectFirst()
	c.ana.cutSel = 0
	c.amu.Unlock()
}

// panToPacket centres the zoom window on a packet.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) panToPacket(g geom, p Packet) {
	if g.valid <= 0 {
		return
	}
	xc := g.edgeX
	if xc < 0 {
		xc = float64(g.valid) / 2
	}
	_ = c.setZoomOff((float64(p.I0+p.I1)/2 - xc) / float64(g.valid)) // cannot fail
}

// busZoom is the S/DIV push in BUS Packets: zoom onto the selected packet (a
// free-running scope stops so it holds still); again: zoom off.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) busZoom() {
	s := c.snap()
	if s.zoom > 1 {
		_ = c.setZoom(1) // 1x is always offered
		c.toast("Zoom off", 900*time.Millisecond)
		return
	}
	c.amu.Lock()
	rows, _, partial := busShown(s, &c.ana)
	sel := busSelected(&c.ana, rows, partial)
	g := c.ana.g
	var p Packet
	idx := -1
	if sel >= 0 {
		idx = selectedLive(&c.ana, partial, sel)
		if idx >= 0 && idx < len(c.ana.live) {
			p = c.ana.live[idx]
		} else {
			idx = -1
		}
	}
	c.amu.Unlock()
	if idx < 0 {
		c.zoomToggle()
		return
	}
	win := g.winCols
	if win <= 0 || win > g.valid {
		win = g.valid
	}
	dur := float64(max(p.I1-p.I0, 1))
	z := 1
	for _, zz := range zoomFactors[1:] {
		if dur <= 0.8*float64(win)*g.screen(s).Stretch()/float64(zz) {
			z = zz
		}
	}
	if z == 1 {
		c.toast("This packet already fills the screen - use a faster time/div", 1800*time.Millisecond)
		return
	}
	msg := ""
	if s.st.Running && s.st.SerialMode == 0 {
		_ = c.setRun(1) // cannot fail
		msg = " (stopped - Run/Stop continues)"
	}
	_ = c.setZoom(z) // z is one of the offered zooms
	c.panToPacket(g, p)
	c.toast(fmt.Sprintf("Zoom %dx on packet %d%s", z, sel+1, msg), 1600*time.Millisecond)
}

// zoomToggle is the S/DIV push: zoom on (the last factor, 10x the first
// time) around the trigger, or off.
// TRLC-LINKS: REQ-DSO-213
func (c *Controller) zoomToggle() {
	s := c.snap()
	if s.zoom > 1 {
		_ = c.setZoom(1) // 1x is always offered
		c.toast("Zoom off", 900*time.Millisecond)
		return
	}
	z := s.ui.zoomLast
	if z <= 1 {
		z = 10
	}
	_ = c.setZoom(z)    // z is one of the offered zooms
	_ = c.setZoomOff(0) // cannot fail
	c.toast(fmt.Sprintf("Zoom %dx (S/DIV sets the factor)", z), 1400*time.Millisecond)
}

// ---- detection ----

// resultProto is the decoder a detection names (0: none).
// TRLC-LINKS: REQ-DSO-214
func resultProto(res decode.Result) int {
	if !res.OK {
		return 0
	}
	return framecalc.ProtoOf(res.Proto)
}

// fillIn writes a detected bus into the decoder settings, as if entered by
// hand: protocol, lines, rate, SPI mode and bit order. A stream running on the
// bus before ends: it decoded another. It reports whether the result named a
// bus.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-222
func (c *Controller) fillIn(res decode.Result) bool {
	p := resultProto(res)
	if p == 0 {
		return false
	}
	c.mu.Lock()
	if p == framecalc.ProtoSPI && c.decProto != framecalc.ProtoSPI {
		// a new SPI bus samples its data at the middle of the eye measured on
		// it, as AUTO in BUS does (forgetBus): a fixed delay kept from before,
		// or Default setup's 0 ns, sat on a fast bus's data edges
		c.decDelayAuto, c.spiEye, c.spiEyeKey, c.spiEyeVotes = true, decode.SPIEye{}, spiEyeK{}, decode.SPIEyeVotes{}
	}
	c.decProto = p
	c.decGen++
	c.decChA, c.decChB = c.chOf(res.Roles.ChA), c.chOf(res.Roles.ChB)
	if c.decChB == c.decChA {
		c.decChB = c.chOf(c.decChA + 1)
	}
	if res.Baud > 0 {
		c.decBaud = res.Baud
		if rateProto(p) {
			c.decBaud = standardRate(res.Baud)
		}
	}
	if p == framecalc.ProtoSPI {
		c.decCPOL, c.decCPHA, c.decLSB = res.Roles.CPOL, res.Roles.CPHA, !res.Roles.MSB
	}
	c.decParity, c.decInv, c.decBits = res.Parity, res.Inverted, res.FrameBits
	c.decDataBaud = 0 // the decoder finds it
	c.busFound = busFoundIn(p, c.decBaud, c.decChA, c.decInv, &res)
	if res.Baud <= 0 && !rateProto(p) && p != framecalc.ProtoUART {
		c.decBaud = defaultRate(p) // the hardware matcher's rate
	}
	c.auto = autoWatch{filled: true, guess: p == framecalc.ProtoSPI && res.Roles.ModeGuess, good: c.now()}
	stream := c.decMode == decModeStream
	if stream {
		c.decMode = decModeView
	}
	c.mu.Unlock()
	c.syncDecodeView(true)
	c.syncSerialBus()
	if stream {
		c.leaveStream()
	}
	return true
}

// detectOnScreen runs the detection on the frame on screen. Not for use
// inside OnFrame.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-222
func (c *Controller) detectOnScreen() (decode.Result, float64, bool) {
	if c.frameFn == nil {
		return decode.Result{}, 0, false
	}
	f := c.frameCopy(searchable)
	if f == nil {
		return decode.Result{}, 0, false
	}
	defer f.Release()
	f = framecalc.Thin(f, c.leasedSamples(f))
	var res decode.Result
	pair := c.busPair(f)
	res = c.detectIn(f, pair)
	return res, f.SampleS, res.OK && res.Proto != "" && res.Proto != "off"
}

// leasedSamples is the samples a screen of f the record needs leased now
// ask for (instrument.RecordNeed), as the engine asks the board for them:
// a decimated look's search reads no more than that of a deeper record
// (framecalc.Thin). 0 (all of it) while a full-rate record is asked for,
// or none is.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-010
func (c *Controller) leasedSamples(f *sample.Frame) int {
	e, ok := c.eng.(interface{ RecordNeed() instrument.RecordNeed })
	if !ok {
		return 0
	}
	n := e.RecordNeed()
	if n.FullRate {
		return 0
	}
	want := n.Samples
	if span := float64(f.WinPoints) * f.SampleS; n.SampleS > 0 && span > 0 {
		want = max(want, int(math.Ceil(span/n.SampleS)))
	}
	return want
}

// searchable reports a frame a bus search or a decode can read: samples in
// time order, enough of them.
// TRLC-LINKS: REQ-DSO-214
func searchable(f *sample.Frame) bool {
	return f != nil && !f.Flags.Has(sample.Envelope) && (f.Content != sample.PeakPairs || f.Flags.Has(sample.Ordered)) && f.Codes8Len() >= 32
}

// frameCopy is the frame on screen, kept (sample.Frame.KeepFor), when ok accepts it (nil
// otherwise), for long work: a bus search or a decode of the record run on
// the snapshot itself would hold the fan-out's read lock meanwhile, and with
// it the next snapshot and every reader after it (the LCD, the web page's
// status) froze for as long as the search took (over a minute on a busy line
// on the scope's ARM). Not for use inside OnFrame.
// TRLC-LINKS: REQ-DSO-020, REQ-DSO-214
func (c *Controller) frameCopy(ok func(*sample.Frame) bool) *sample.Frame {
	var cp *sample.Frame
	c.frameFn(func(f *sample.Frame) {
		if ok(f) {
			cp = new(sample.Frame)
			cp.KeepFor(f, sample.HeldBySearch)
		}
	})
	return cp
}

// decodeOnScreen decodes the frame on screen with the decoder settings. Not
// for use inside OnFrame.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func (c *Controller) decodeOnScreen() (decode.Result, float64, bool) {
	return c.decodeOnScreenIf(searchable)
}

// decodeOnScreenIf is decodeOnScreen of a frame ok accepts.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func (c *Controller) decodeOnScreenIf(ok func(*sample.Frame) bool) (decode.Result, float64, bool) {
	if c.frameFn == nil {
		return decode.Result{}, 0, false
	}
	p := decodeParamsOf(c.snap())
	f := c.frameCopy(ok)
	if f == nil {
		return decode.Result{}, 0, false
	}
	defer f.Release()
	res := framecalc.Decode(f, p)
	return res, f.SampleS, readsBus(res)
}

// readableFeature is the points per bus feature the timebase step aims for:
// framecalc.MinEnvelopeFeature with room for the serial trigger's wider
// window (12.5 divisions instead of 10).
const readableFeature = 5.0

// readableTimebase steps the timebase to the slowest that reads the bus live
// when the current one cannot. The live readout is an envelope of
// the hardware's envelope points over the screen (a quarter more while a serial trigger
// is armed), and a bus feature under framecalc.MinEnvelopeFeature of its points
// aliases (an I2C bus at 500us/div lists packets of no bytes). sampleS is the
// decoded frame's sample interval. within, when above 0, steps to the slowest
// timebase up to it that reads the bus even when the current one does (a bus
// found on a short record shows more of itself there). arming: a serial
// trigger is armed next, so its window counts though none is armed yet (AUTO
// arms the frame start after this: 9600 Bd Modbus passed at 5ms/div on 10
// divisions and its live view, on 12.5, could not decode it). It returns
// what the notice adds ("" when the timebase stays).
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) readableTimebase(res decode.Result, sampleS, within float64, arming bool) string {
	feature := decode.EnvelopeFeatureSamples(res) * sampleS
	if !(feature > 0) || len(c.tdivs) == 0 {
		return ""
	}
	s := c.snap()
	window := 10.0
	if s.st.SerialMode != 0 || arming {
		window = 12.5
	}
	envPoints := float64(c.hw.EnvelopePoints())
	points := func(tdiv float64) float64 { return feature / (window * tdiv / envPoints) }
	// the timebase asked for: one set while a stream ran applies when it ends
	if within <= 0 && points(s.st.TdivSet()) >= framecalc.MinEnvelopeFeature {
		return ""
	}
	best := -1
	for i, t := range c.tdivs {
		if points(t) >= readableFeature && (best < 0 || t > c.tdivs[best]) && (within <= 0 || t <= within*1.001) {
			best = i
		}
	}
	switch {
	case best < 0 && within > 0, best >= 0 && within > 0 && c.tdivs[best] == s.st.TdivSet():
		return ""
	case best < 0:
		best = 0
	}
	if c.setTdivIdx(best) != nil {
		return ""
	}
	return ", " + si(c.tdivs[best], "s") + "/div to read it"
}

// look is one phase of a bus search: auto's result, the decoded frame's
// sample interval, whether it named a bus and, for a decimated record,
// whether the record resolves every edge it holds (resolved).
// TRLC-LINKS: REQ-DSO-214
type look struct {
	res      decode.Result
	sampleS  float64
	found    bool
	resolved bool
	runs     [maxChans]int     // a decimated record's shortest run between edges per channel (decode.ShortestRun)
	envRun   [maxChans]float64 // the live envelope's bound on each channel's edge spacing where busy, seconds (decode.EnvelopeRun; 0: none)
	envBusy  [maxChans]float64 // the share of the envelope's buckets each channel swings across
	envSeen  bool              // a live envelope of the timebase was read
}

// detectOn waits for a sampled frame of the timebase on screen and runs auto
// (Auto on the frame on screen) on it. It asks first for a decimated record -
// a few thousand filtered samples a screen, read in tens of milliseconds - and
// keeps what auto finds there when it stands (decimatedStands); else a
// full-rate record (bounded by detectWait, falling back to the frame on
// screen at the end) when that is short and can show more: a megasample at
// 200us/div, seconds to read, made BUS take 8 s to name a UART, and the
// search at the full-rate timebase reads a short record instead
// (findAtFullRate). It returns the result, the decoded frame's sample
// interval, whether a bus was found and the decimated record's look.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) detectOn(auto AutoSource) (decode.Result, float64, bool, look) {
	// A frame spanning the screen of the timebase set, not one still in
	// flight from a faster one before: AUTO's search at 500us/div read its
	// sweep's 5us/div frame (54 us, one SWD transfer cut) and named SPI, one
	// search in ten.
	// Nor one of a far slower timebase still on screen: its envelope's
	// buckets, ten times coarser, bound no edges (AUTO's search at 5ms/div
	// weighed an I2C bus's "SPI" reading against the entry's 50ms/div
	// envelope and kept it, one search in three).
	set := c.snap().st.TdivSet()
	all := func(f *sample.Frame, _ bool) bool {
		return set <= 0 || !(f.SampleS > 0) || float64(f.Len())*f.SampleS >= 5*set && (f.Snapshot.TdivS == 0 || f.Snapshot.TdivS <= slowerFrame*set)
	}
	dec := c.detectWith(true, false, all, auto, decimatedWait)
	res, sampleS, found := dec.res, dec.sampleS, dec.found
	if c.weighEnvelope(&dec, all) {
		return res, sampleS, true, dec
	}
	// A short screen fits the sample lease's budget undecimated: that record
	// was the full-rate one already, and reading it again finds nothing new.
	if full := c.fullRateS(); full > 0 && sampleS > 0 && sampleS <= 1.25*full {
		return res, sampleS, found, dec
	}
	// A record that resolves its every edge shows at the full rate what it
	// showed (a UART's bits at 10us/div); a long one costs more than the
	// search at the full-rate timebase.
	if w := c.windowTdiv(); dec.resolved || (w > 0 && c.snap().st.TdivSet() > w*1.001) {
		return res, sampleS, false, dec
	}
	// the full-rate record, not a decimated one still in flight
	full := c.fullRateS()
	raw := func(f *sample.Frame, decimated bool) bool { return decimated || full <= 0 || f.SampleS <= 1.25*full }
	l := c.detectWith(false, false, raw, auto, detectWait)
	return l.res, l.sampleS, l.found, dec
}

// slowerFrame is how much slower than the timebase set a frame's own may be
// for a look at the timebase to read it: the ladder's next step is 2.5 times
// slower at most, a screen left from a timebase a decade slower is not.
const slowerFrame = 4.0

// protoUART is the decoders' name for UART (decode.Result.Proto).
const protoUART = "uart"

// decimatedWait bounds the wait for a decimated record: a scope waiting for
// a trigger captures none.
const decimatedWait = 1500 * time.Millisecond

// decimatedFeature is the samples of a decimated record a bus's shortest
// feature must span for a detection on it to stand (a 115200 Bd UART at
// 200us/div spans 35); a faster bus is examined at the full rate.
// decimatedCheckedFeature is the bound for a bus found by its frames' checks
// (CAN's CRC-15, FlexRay's header CRC-11, Modbus's CRC-16, J1850's CRC-8,
// USB PD's CRC-32, the LIN and DHT checksums, Wiegand's parities; an SD
// card's CRC-7, PJON's CRC-8, Oregon's and Qi's checksums, the parities of
// the RFID tags, DCF77, PDI and SWIM, Maple's check byte) or by a
// handshake (1-Wire's reset and presence pulse), which a misread record does
// not pass: a 500 kbit/s CAN bus at 200us/div spans 7.8, a 1-Wire slot's 15
// us at 500us/div 6.1, a Wiegand pulse at 20ms/div 6.1.
const (
	decimatedFeature        = 8.0
	decimatedCheckedFeature = 6.0
)

// decimatedStands reports whether a bus found on a decimated record stands
// (decimatedFeature, decimatedCheckedFeature). A UART at a rate no UART uses
// does not: a faster bus the record aliases reads as one (1 Mbit/s
// Manchester sampled every 1 us: "UART 32917 8N1").
// TRLC-LINKS: REQ-DSO-214
func decimatedStands(res decode.Result) bool {
	fs := decode.FeatureSamples(res)
	switch {
	case checkedFind(res):
		return fs >= decimatedCheckedFeature
	case res.Proto == protoUART:
		return fs >= decimatedFeature && decode.StandardBaud(float64(res.Baud))
	}
	return fs >= decimatedFeature
}

// checkedFind reports a bus found by its frames' checks (CAN's CRC-15,
// FlexRay's header CRC-11, Modbus's CRC-16, J1850's CRC-8, USB PD's CRC-32,
// the LIN and DHT checksums, Wiegand's parities) or by a handshake (1-Wire's
// reset and presence pulse), which a misread record does not pass.
// TRLC-LINKS: REQ-DSO-214
func checkedFind(res decode.Result) bool {
	switch res.Proto {
	case "canfd", "flexray", "modbus", "j1850", "usbpd", "lin", "dht", "wiegand", "onewire", "sdcard", "pjdl", "ook",
		"em4100", "em4305", "maple", "dcf77", "qi", "pdi", "swim":
		return true
	}
	return false
}

// detectWith is one phase of detectOn: a decimated record (LeaseSampleView)
// or a full-rate one (LeaseDecodeView), within wait. The lease ends with the
// phase: a full-rate lease left running outranks the next phase's (the
// search at 200us/div waited 4 s for a megasample instead of a decimated
// record), and the live view comes back at once. stepped says accept takes
// only frames of a timebase the search stepped to, captured after it: no
// frame in flight need be waited out.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) detectWith(decimated, stepped bool, accept func(*sample.Frame, bool) bool, auto AutoSource, wait time.Duration) look {
	t0 := c.now()
	kind := "full-rate"
	if decimated {
		kind = "decimated"
	}
	waits := c.patientFor(wait)
	loadEnd := waits.end.Add(imageWait) // the longest an image load holds the wait
	// While running, a frame captured after the search began: the one on
	// screen, or one in flight, may predate a setting just changed (an ARINC
	// bus is not found in a frame from before its bandwidth limit).
	var start uint64
	if c.frameFn != nil && c.snap().st.Running {
		c.frameFn(func(f *sample.Frame) {
			if f != nil {
				start = f.Seq
			}
		})
	}
	fresh := func(f *sample.Frame) bool { return stepped || start == 0 || f.Seq >= start+2 }
	lease := func(d time.Duration) {
		if decimated {
			if e, ok := c.eng.(sampleViewLeaser); ok {
				e.LeaseSampleView(d)
			}
		} else {
			c.leaseRaw(rawForSearch, d)
		}
	}
	defer lease(0)
	var envRun, envBusy [maxChans]float64
	envSeen := false
	if decimated && !stepped { // the frame on screen, no wait (a find that needs one reads it, weighEnvelope)
		envRun, envBusy, envSeen = c.envelopeRuns(false, accept)
	}
	for {
		lease(3 * time.Second)
		got, usable, resolved := false, false, false
		var runs [maxChans]int
		if c.frameFn != nil {
			c.frameFn(func(f *sample.Frame) {
				usable = f != nil && !f.Flags.Has(sample.Envelope) && (f.Content != sample.PeakPairs || f.Flags.Has(sample.Ordered)) && f.Len() >= 32 && f.Codes8Len() >= f.Len()
				got = usable && f.Content != sample.PeakPairs && accept(f, decimated) && fresh(f)
				if lines := c.linesHeld(f); got && decimated && len(lines) > 0 {
					resolved = true
					for _, ch := range lines {
						runs[ch] = decode.ShortestRun(f.Codes8(ch)[:f.Len()])
						resolved = resolved && runsResolved(runs[ch])
					}
				}
			})
		}
		// No capture comes while an FPGA image loads (four seconds after DEFAULT
		// turned a pulse or serial trigger back to an edge), and the frame on
		// screen from before it is no sample of the bus now: the wait starts
		// after the load (a UART streamed before was found on an I2C bus).
		if !got && strings.HasPrefix(c.eng.Snapshot().Busy, "loading") {
			if d := time.Now().Add(wait); d.After(waits.end) {
				waits.end = minTime(d, loadEnd)
			}
		}
		if c.searchDropped() {
			return look{}
		}
		last := c.detectSync || waits.out()
		if got || (usable && last && !decimated) {
			t1 := c.now()
			res, sampleS, found := auto()
			// The search's steps in the log: where AUTO's seconds went.
			c.logf("panel: bus search: %s look at %s/div waited %v, searched %v: %s", kind, si(c.snap().st.TdivSet(), "s"),
				t1.Sub(t0).Round(time.Millisecond), c.now().Sub(t1).Round(time.Millisecond), choose(found, res.Proto, "nothing"))
			return look{res, sampleS, found, resolved, runs, envRun, envBusy, envSeen}
		}
		if last {
			c.logf("panel: bus search: %s look: no capture in %v", kind, c.now().Sub(t0).Round(time.Millisecond))
			return look{}
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// envWait is the least wait for the live envelope of a timebase the search
// stepped to (patience): its first capture there, tens of milliseconds.
const envWait = 400 * time.Millisecond

// envelopeRuns reads the live envelope of a timebase (decode.EnvelopeRun per
// channel: the bound on its busy runs, and the share of buckets it is busy
// in): the edges of a line faster than a decimated record's samples show
// there, and nowhere in the record. wait waits (envWait, and as many captures as
// a look does: patience) for the timebase's first envelope, a capture with no sample
// lease; else only the frame on screen is looked at. seen is false (and the
// figures zeros) when none is seen.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) envelopeRuns(wait bool, accept func(*sample.Frame, bool) bool) (runs, busy [maxChans]float64, seen bool) {
	if c.frameFn == nil {
		return runs, busy, false
	}
	waits := c.patientFor(envWait)
	for {
		c.frameFn(func(f *sample.Frame) {
			lines := c.linesHeld(f)
			if len(lines) == 0 || f.Content != sample.PeakPairs || !f.Flags.Has(sample.Ordered) || f.Len() < 64 || !accept(f, true) {
				return
			}
			seen = true
			for _, ch := range lines {
				runs[ch], busy[ch] = decode.EnvelopeRun(f.Codes8(ch)[:f.Len()], f.SampleS)
			}
		})
		if seen || !wait || c.detectSync || c.searchDropped() || waits.out() {
			return runs, busy, seen
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// linesHeld are the channels of busPair that f holds samples of: one that is off
// has none, and hides nothing.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) linesHeld(f *sample.Frame) []int {
	if f == nil {
		return nil
	}
	pair := c.busPair(f)
	return slices.DeleteFunc(pair[:], func(ch int) bool { return len(f.Codes8(ch)) < f.Len() })
}

// shortRunShare is the share of a find's shortest feature a run of its bus
// lines must stay under for shortRuns: the flash read as I2C held runs of 1
// or 2 samples on its data and 7 on its clock against a 14-sample half clock.
const shortRunShare = 0.75

// shortRuns reports a find on a decimated record with a line of its bus
// holding runs under shortRunShare of its shortest feature
// (decode.ShortestRun): a glitch, or a faster bus the record averaged.
// TRLC-LINKS: REQ-DSO-214
func shortRuns(l look) bool {
	fs := decode.FeatureSamples(l.res)
	for _, ch := range busLines(l.res) {
		if r := l.runs[ch]; r > 0 && float64(r) < shortRunShare*fs {
			return true
		}
	}
	return false
}

// clockFromRecord reports a bus whose decoder takes its clock from the
// record (SPI, I2C, and the debug and management pairs cJTAG, SWD and MDIO):
// a decimated record of a faster bus reads as one at a clock the record
// aliases (a 10 MHz SPI bus at 500us/div read as cJTAG one AUTO in twenty).
// TRLC-LINKS: REQ-DSO-214
func clockFromRecord(res decode.Result) bool {
	switch res.Proto {
	case "spi", "i2c", "cjtag", "swd", "mdio":
		return true
	}
	return false
}

// slowAlias reports a slow look's find (res, on a record sampled every
// sampleS) that is the alias of a faster find whose shortest feature was
// priorFeat seconds (0: none): a clocked bus (clockFromRecord) over
// aliasRatio times coarser.
// TRLC-LINKS: REQ-DSO-214
func slowAlias(res decode.Result, sampleS, priorFeat float64) bool {
	return priorFeat > 0 && clockFromRecord(res) && decode.FeatureSamples(res)*sampleS > aliasRatio*priorFeat
}

// aliasRatio is how much coarser than a faster find's shortest feature a
// slow look's clocked find may be before it is taken for that find's alias.
const aliasRatio = 4.0

// busLines are the channels a found bus uses: its line, and the second of a bus
// of two.
// TRLC-LINKS: REQ-DSO-214
func busLines(res decode.Result) []int {
	lines := []int{chMod(res.Roles.ChA, maxChans)}
	if framecalc.TwoLine(framecalc.ProtoOf(res.Proto)) {
		lines = append(lines, chMod(res.Roles.ChB, maxChans))
	}
	return lines
}

// weighEnvelope is whether a find on a decimated record stands once a line of
// its bus holds runs under its shortest feature (shortRuns), or its clock
// is the record's (clockFromRecord): weighed
// against the live envelope (envHides), read now when the look holds none.
// A find no envelope could be read for does not stand: the search goes on
// at the full rate (the 104 MHz flash read as I2C, with no envelope after
// AUTO's sweep). A checked find (checkedFind) stands without: no faster bus
// averaged passes its frames' checks, and a USB PD bus, its half bits a run
// or two under the feature now and then, went on to a full-rate record
// read as Manchester.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) weighEnvelope(l *look, accept func(*sample.Frame, bool) bool) bool {
	short := shortRuns(*l)
	if !stands(*l) || checkedFind(l.res) || (!short && !clockFromRecord(l.res)) {
		return stands(*l)
	}
	if !l.envSeen {
		l.envRun, l.envBusy, l.envSeen = c.envelopeRuns(true, accept)
	}
	// A bus taking its clock from the record (clockFromRecord) is weighed
	// where an envelope was read, with no short run in the record too: a
	// faster clock averaged reads as slow edges (a 400 kHz I2C bus at
	// 5ms/div read as SPI of a 223 us half clock); and stands as it did where
	// none was.
	if !short {
		return stands(*l)
	}
	return l.envSeen && stands(*l)
}

// stands reports whether a bus found on a decimated record stands: enough
// samples for its shortest feature (decimatedStands), and no line it uses
// showing faster edges in the record (hidesFaster) or, unless its frames'
// checks passed (checkedFind), the live envelope (envHides).
// TRLC-LINKS: REQ-DSO-214
func stands(l look) bool {
	return l.found && decimatedStands(l.res) && !hidesFaster(l) && (checkedFind(l.res) || !envHides(l))
}

// envHidesRatio is how much shorter than a found bus's shortest feature the
// live envelope's run (decode.EnvelopeRun) must be for the bus not to stand:
// a line of that bus changes no faster than its feature, so the mean spacing
// of its edges where busy is at least the feature (a 115200 Bd UART at
// 1ms/div: 9.7 us buckets, 8.7 us bits).
const envHidesRatio = 0.5

// envHides reports a bus found on a decimated record on a line the live
// envelope shows changing far faster than the bus's shortest feature: the
// record averaged a faster bus into one it is not (a 104 MHz SPI flash at
// 200us/div read as I2C, its data swinging fully in every 0.98 us bucket of
// a burst - edges 1.3 us apart at most - against the I2C's 3.6 us half
// clock).
// TRLC-LINKS: REQ-DSO-214
func envHides(l look) bool {
	feature := decode.FeatureSamples(l.res) * l.sampleS
	if !(feature > 0) {
		return false
	}
	for _, ch := range busLines(l.res) {
		if r := l.envRun[ch]; r > 0 && r < envHidesRatio*feature {
			return true
		}
	}
	return false
}

// minTime is the earlier of two times.
// TRLC-LINKS: REQ-DSO-214
func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// runsResolved reports whether a decimated record's channel resolves every
// edge it holds, from its shortest run (decode.ShortestRun): no run between
// two of them under twice decimatedFeature samples (or under three edges at
// all).
// TRLC-LINKS: REQ-DSO-214
func runsResolved(run int) bool {
	return run == 0 || run >= 2*decimatedFeature
}

// hidesFaster reports a UART found on a decimated record whose line holds
// runs well under its bit (or a cJTAG bus whose clock does): a faster bus the record reads in part (a 500
// kbit/s CAN frame at 500us/div filled in as "UART 113413 8N1": its 2 us
// bits ran 3 samples, the UART's 14). A UART's line never changes within a
// bit. Nor does a cJTAG probe's clock within half its period: USB's two lines
// at 5ms/div, a sample every five bits, read as one of 19 samples a period that
// changed from one sample to the next.
// TRLC-LINKS: REQ-DSO-214
func hidesFaster(l look) bool {
	share := 0.4 // of a bit
	switch l.res.Proto {
	case protoUART:
	case "cjtag":
		share = 0.25 // of a period
	default:
		return false
	}
	run := l.runs[chMod(l.res.Roles.ChA, maxChans)]
	return l.res.SPB > 0 && run > 0 && float64(run) < share*l.res.SPB
}

// findBus searches for a bus as BUS's auto-detect does: auto on a sampled
// frame and, when that record hid the bus, again at the slowest timebase
// sampled at the converters' full rate (findAtFullRate). A record hides a bus
// when it is decimated (a 10 Mbit/s FlexRay at 500us/div's 32 ns) or too
// short (Autoset's 10us/div holds about one UART byte). The timebase found
// there stays only while wanted (the caller still needs the bus: Auto still
// picked, a stream still asked for).
// One search runs at a time; a running scope with no channel on captures nothing
// to search (noChannel). It returns auto's result, the decoded frame's
// sample interval, whether a bus was found and the timebase it stepped to
// (0: none).
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) findBus(auto AutoSource, wanted func() bool) (decode.Result, float64, bool, float64) {
	c.searchMu.Lock()
	defer c.searchMu.Unlock()
	if noChannel(c.snap()) {
		return decode.Result{}, 0, false, 0
	}
	c.searchOwn = c.autoSearch.Load()
	if !c.snap().st.Running {
		return c.findStopped(auto)
	}
	entry := c.snap().st.TdivSet()
	defer c.failed(func() { c.setTdivNearest(entry) }) // no bus found, and the timebase as it was
	r, s, ok, at, dec := c.findConfirmed(auto, wanted)
	if ok && namedFirst(dec, r, s) && wanted() {
		c.setTdivNearest(entry)
		return dec.res, dec.sampleS, true, 0
	}
	// A universe the first look named too coarsely to stand, which the shorter
	// records held a part of, is looked for the same way (one AUTO in twelve
	// ended with no bus).
	named := !ok && dec.found && dec.res.Proto == "dmx512"
	if (named || ok && dmxRateUART(r)) && !c.waitingForTrigger(c.snap()) {
		if d, ds, found, stepped := c.findDMX(auto, wanted); found {
			return d, ds, true, stepped
		}
	}
	return r, s, ok, at
}

// stoppedPart is the samples of a stopped record's full-rate reading that are
// searched, about its trigger: some tenths of a second of it, not its megasample.
const stoppedPart = 1 << 16

// stoppedWait bounds each of the two readings of a stopped record.
const stoppedWait = 800 * time.Millisecond

// findStopped is findBus on a stopped scope, whose record is all there is to
// search: the record as a look reads it and, where the memory holds it finer than
// that, a part of it at its own rate. No other timebase is tried - none brings a
// capture, and each blanks the picture (AUTO's thirteen looks at them took half a
// minute).
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) findStopped(auto AutoSource) (decode.Result, float64, bool, float64) {
	all := func(*sample.Frame, bool) bool { return true }
	dec := c.detectWith(true, true, all, auto, stoppedWait)
	if c.weighEnvelope(&dec, all) {
		return dec.res, dec.sampleS, true, 0
	}
	full := c.fullRateS()
	if !c.searchDropped() && !(dec.sampleS > 0 && dec.sampleS <= 1.25*full) {
		finer := func(f *sample.Frame, _ bool) bool { return !(dec.sampleS > 0) || f.SampleS < 0.75*dec.sampleS }
		l := c.detectWith(false, true, finer, c.detectPart, stoppedWait)
		if l.found && (l.sampleS <= 1.25*full || stands(l)) {
			return l.res, l.sampleS, true, 0
		}
	}
	return decode.Result{}, 0, false, 0
}

// detectPart is detectOnScreen on stoppedPart samples about the trigger.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) detectPart() (decode.Result, float64, bool) {
	f := c.frameCopy(searchable)
	if f == nil {
		return decode.Result{}, 0, false
	}
	defer f.Release()
	res := c.detectIn(framecalc.Part(f, int(f.TriggerAt)-stoppedPart/2, stoppedPart), c.busPair(f))
	return res, f.SampleS, res.OK && res.Proto != "" && res.Proto != "off"
}

// What a name rests on, the weakest first.
const (
	evidenceChance = iota // SWD's transfers without two that hold (decode.SWDProven): one message in twelve of another bus's holds one
	evidenceGuess         // a byte or two, an SPI clock whose idle level no pause showed, two lines that turn by turns, or 24 clocks after a quiet
	evidenceFrames        // the bus's own structure
	evidenceChecks        // its frames' checks or a handshake (framedFind)
)

// evidence is what a find rests on.
// TRLC-LINKS: REQ-DSO-214
func evidence(res decode.Result) int {
	switch {
	case framedFind(res), decode.SWDIdentified(res):
		return evidenceChecks
	case res.Proto == "swd" && !decode.SWDProven(res):
		return evidenceChance
	case scantFind(res) || res.Proto == "quad" || res.Proto == "caliper" || res.Proto == "spi" && res.Roles.ModeGuess:
		return evidenceGuess
	}
	return evidenceFrames
}

// replaces reports that a later look's find r may take the place of an earlier
// one's: what it rests on is no weaker.
// TRLC-LINKS: REQ-DSO-214
func replaces(r, earlier decode.Result) bool { return evidence(r) >= evidence(earlier) }

// findConfirmed is a search for a bus whose find another capture confirms
// (confirmed, readElsewhere), or one more without the name that none did. dec is
// the first look's decimated record.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func (c *Controller) findConfirmed(auto AutoSource, wanted func() bool) (r decode.Result, s float64, ok bool, at float64, dec look) {
	entry := c.snap().st.TdivSet()
	refused := ""
	for range 2 {
		var finds []findAt
		src := func() (decode.Result, float64, bool) {
			res, sampleS, found := auto()
			if found && res.Proto == refused && evidence(res) < evidenceChecks {
				return decode.Result{}, sampleS, false
			}
			if found {
				finds = append(finds, findAt{look{res: res, sampleS: sampleS, found: true}, c.snap().st.TdivSet(), c.linesActive()})
			}
			return res, sampleS, found
		}
		var res decode.Result
		var sampleS float64
		var found bool
		res, sampleS, found, dec = c.detectOn(src)
		r, s, ok, at = c.findOn(src, wanted, res, sampleS, found, dec)
		if !ok {
			return r, s, ok, at, dec
		}
		holds, better := c.confirmed(r, s, activeAt(finds, r, s), src)
		if f, spi := spiInstead(r, &finds, func() { c.confirmed(r, s, activeAt(finds, r, s), src) }); spi {
			c.setTdivNearest(f.tdiv)
			return f.res, f.sampleS, true, choose(math.Abs(f.tdiv-entry) <= 1e-3*entry, 0, f.tdiv), dec
		}
		if holds || !wanted() {
			return r, s, ok, at, dec
		}
		if better.found {
			if set := c.snap().st.TdivSet(); c.holds(better, finds, src) {
				return better.res, better.sampleS, true, choose(set == entry, 0, set), dec
			}
		} else if f, same := readElsewhere(finds, look{res: r, sampleS: s, found: true}, c.snap().st.TdivSet()); same {
			c.setTdivNearest(f.tdiv)
			return f.res, f.sampleS, true, choose(f.tdiv == entry, 0, f.tdiv), dec
		}
		c.logf("panel: bus search: %s withdrawn: no other capture at %s/div reads as it", r.Proto, si(c.snap().st.TdivSet(), "s"))
		refused = r.Proto
		c.setTdivNearest(entry)
	}
	return decode.Result{}, 0, false, 0, look{}
}

// spiInstead is the best SPI find among a search's looks when they read as many
// or more captures of the lines as SPI as they read as the SWD find r, no
// target's identity in it: a transfer's one parity bit holds by chance in every
// other of an SPI bus's captures. more reads another capture while they are even.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func spiInstead(r decode.Result, finds *[]findAt, more func()) (best findAt, ok bool) {
	if r.Proto != "swd" || decode.SWDIdentified(r) {
		return best, false
	}
	for left := confirmLooks; ; left-- {
		swd, spi := 0, 0
		for _, f := range *finds {
			switch {
			case f.res.Proto == "swd" && evidence(f.res) >= evidenceFrames:
				swd++
			case f.res.Proto == "spi" && !scantFind(f.res):
				if spi++; len(f.res.Bytes) > len(best.res.Bytes) {
					best = f
				}
			}
		}
		if spi == 0 || spi != swd || left == 0 {
			return best, spi > 0 && spi >= swd
		}
		more()
	}
}

// holds is confirmed for the look l, one of a search's finds.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func (c *Controller) holds(l look, finds []findAt, auto AutoSource) bool {
	ok, _ := c.confirmed(l.res, l.sampleS, activeAt(finds, l.res, l.sampleS), auto)
	return ok
}

// findAt is a look's find and the timebase it was made at.
type findAt struct {
	look
	tdiv   float64
	active [maxChans]int // linesActive then
}

// linesActive counts the edges on each channel of the record on screen.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) linesActive() (n [maxChans]int) {
	c.frameFn(func(f *sample.Frame) {
		for ch := range n {
			if codes := f.Codes8(ch); len(codes) >= f.Len() {
				n[ch] = decode.EdgeCount(codes[:f.Len()])
			}
		}
	})
	return n
}

// activeAt is what the lines did on the record that a search's find r, sampled
// every sampleS, was made on.
// TRLC-LINKS: REQ-DSO-214
func activeAt(finds []findAt, r decode.Result, sampleS float64) (active [maxChans]int) {
	for _, f := range finds {
		if f.sampleS == sampleS && sameBus(f.look, look{res: r, sampleS: sampleS, found: true}) {
			active = f.active
		}
	}
	return active
}

// readElsewhere is the best resolved find of the bus l at a timebase other than
// tdiv, among a search's finds, that rests on frames: two timebases that read one
// bus with edges as far apart alias none, though l's screen is too short to hold
// a message each time (an SDS1000DL+'s full-rate record is 82 us, a third of an
// I2C message).
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func readElsewhere(finds []findAt, l look, tdiv float64) (best findAt, ok bool) {
	for _, f := range finds {
		if math.Abs(f.tdiv-tdiv) > 1e-3*tdiv && evidence(f.res) >= evidenceFrames && sameBus(f.look, l) && (!ok || f.sampleS < best.sampleS) {
			best, ok = f, true
		}
	}
	return best, ok
}

// confirmLooks is how many more captures may confirm a find.
const confirmLooks = 3

// confirmed reports that the find r, on a record sampled every sampleS at the
// timebase set, is a name to give: its frames' checks held, or another capture
// there reads as the same bus. Against frames read speak one capture that reads
// another bus on better evidence, or captures that hold as much as the find's on
// each of the bus's lines (active, by linesActive) and do not read as it: one with
// less may hold no whole message (a stepper that keeps its direction, a remote's
// burst, a bus that seldom sends). The other bus is better.
// What nothing in its frames tells from another signal (an SPI bus whose mode is
// a guess, two lines that turn by turns, SWD by chance, a caliper's 24 clocks, which
// carry no check) needs a capture that reads it again, and does not stand without
// one: two squares at 7 and 431 kHz read as SPI on one screen of 100 us, and never
// again, and an infrared remote's message once as a caliper's.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func (c *Controller) confirmed(r decode.Result, sampleS float64, active [maxChans]int, auto AutoSource) (holds bool, better look) {
	how := evidence(r)
	if how == evidenceChecks && r.Proto != "pdi" || c.waitingForTrigger(c.snap()) { // even lines pass PDI's one check, a parity bit a byte
		return true, look{}
	}
	set := c.snap().st.TdivSet()
	full := c.fullRateS()
	decimated := !(full > 0) || sampleS > 1.25*full
	// records as fine as the slow look's that found it (findSlowBus): the live view's
	// are coarser there, or roll, and none of them was taken
	if e, ok := c.eng.(searchViewLeaser); ok && decimated && set >= slowTdivs[0]*0.999 {
		e.LeaseSearchView(searchLease)
		defer e.LeaseSearchView(0)
	}
	against, came := 0, false
	seen := c.frameSeq()
	for range confirmLooks {
		after := seen
		accept := func(f *sample.Frame, _ bool) bool {
			return (f.Seq == 0 || f.Seq > after) && (f.Snapshot.TdivS == 0 || math.Abs(f.Snapshot.TdivS-set) <= 1e-3*set) &&
				f.SampleS <= 1.5*sampleS
		}
		asMuch := false
		l := c.detectWith(decimated, true, accept, func() (decode.Result, float64, bool) {
			c.frameFn(func(f *sample.Frame) {
				seen, came = max(seen, f.Seq), true
			})
			asMuch = true
			now := c.linesActive()
			for _, ch := range busLines(r) {
				asMuch = asMuch && 10*now[ch] >= 9*active[ch]
			}
			return auto()
		}, choose(decimated, decimatedWait, detectWait))
		if c.searchDropped() || l.found && sameBus(look{found: true, res: r, sampleS: sampleS}, l) {
			return true, look{}
		}
		if l.found && l.res.Proto != r.Proto && evidence(l.res) > how {
			return false, l // another bus, on better evidence (a PDI bus read as SPI once in a while)
		}
		if asMuch {
			against++
		}
		if !came {
			break // none comes
		}
	}
	second := how == evidenceChance || r.Proto == "quad" || r.Proto == "caliper" || r.Proto == "spi" && r.Roles.ModeGuess
	return !second && (!came || against < confirmLooks), look{}
}

// namedFirst reports that the bus the first look named stands over the find
// (res, on a record sampled every sampleS) of a shorter record: a bus told by
// its frames (checkedFind, a DMX512 break), read too coarsely to stand alone,
// where the shorter record holds a part of a frame and reads as the plain line
// it is built on - a DMX512 universe as a UART or SDQ, a PDI or SD card line as
// SPI - with edges as far apart, which shows the first record aliased none.
// TRLC-LINKS: REQ-DSO-214
func namedFirst(first look, res decode.Result, sampleS float64) bool {
	if !first.found || !framedFind(first.res) || framedFind(res) || envHides(first) {
		return false
	}
	return sameFeature(first.res, first.sampleS, res, sampleS)
}

// framedFind reports a bus told by its frames: their checks (checkedFind) or
// DMX512's break.
// TRLC-LINKS: REQ-DSO-214
func framedFind(res decode.Result) bool { return checkedFind(res) || res.Proto == "dmx512" }

// findOn is findBus after its first look, which read res (found: a bus) on a
// record sampled every sampleS, its decimated record's look dec.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) findOn(auto AutoSource, wanted func() bool, res decode.Result, sampleS float64, found bool, dec look) (decode.Result, float64, bool, float64) {
	entry := c.snap().st.TdivSet()
	at := 0.0 // the timebase the search stepped to
	// A UART of a byte or two, or at a rate no UART uses, on a short record is
	// as likely part of another bus's frame (a CAN frame at 5us/div read as
	// "UART 500000 8N1", USB at 2us/div as "UART 1500000 8N1", a FlexRay frame
	// failing its CRC as "UART 10002156 8N1"): the search looks on, and names
	// it only when it finds nothing else.
	// SPI or I2C on a record decimated below the full rate is looked for at
	// the full rate too: they take their clock from the record, and a faster
	// one averaged reads as slow edges no envelope always shows (a 400 kHz
	// I2C bus at 5ms/div read as SPI of a 223 us half clock, one AUTO in
	// three). The full rate's find replaces it; with none there it stands.
	full := c.fullRateS()
	scant := found && (scantFind(res) || clockFromRecord(res) && full > 0 && sampleS > 1.25*full)
	// a record resolving its edges is weighed against the live envelope (slowFirst)
	if !found && dec.resolved && !dec.envSeen {
		dec.envRun, dec.envBusy, dec.envSeen = c.envelopeRuns(true, func(*sample.Frame, bool) bool { return true })
	}
	// A record of the timebase on screen with no edges on either line (an IR
	// remote's 67 ms frame among its idle, at 500us/div), or one resolving
	// every edge it holds (a CEC bit of 2.4 ms), is looked for slower first:
	// the full-rate search reads seconds of the same idle. Not when the live
	// envelope shows a line busy faster than the record (a CAN or USB bus's
	// bursts, averaged away in the record).
	slowFirst := !found && dec.resolved && dec.envRun == [maxChans]float64{} && !c.waitingForTrigger(c.snap())
	if slowFirst { // nothing found yet to replace
		if r, s, ok, stepped, _ := c.findSlowBus(auto, wanted, "", 0); ok {
			return r, s, true, stepped
		}
	}
	// A UART of a few bytes at a rate UARTs use, on a record resolving its bits,
	// is a frame of a slow bus read in part as often (a LIN frame, a Modbus
	// message): it is looked for slower first, and stands when the slow look
	// finds it again. The full-rate records hold no more of a bus that slow (a
	// 19200 Bd LIN bus read 5 s of them before the slow look named it).
	slowDone := false
	if found && fewUART(res) && !scant && !c.waitingForTrigger(c.snap()) {
		kept := c.snap().st.TdivSet()
		r, s, ok, stepped, again := c.findSlowBus(auto, wanted, res.Proto, decode.FeatureSamples(res)*sampleS)
		if ok && replaces(r, res) {
			return r, s, true, stepped
		} else if ok {
			c.setTdivNearest(kept)
		}
		if again {
			return res, sampleS, true, at
		}
		slowDone = true
	}
	// a scope waiting for a trigger captures nothing at the full rate either
	if full, t := c.fullRateS(), c.fullRateTdiv(); full > 0 && t > 0 && (!found || scant || weakFind(res)) && !c.waitingForTrigger(c.snap()) {
		var first *look // the timebase on screen is the full-rate one: its decimated record is read
		if math.Abs(c.snap().st.TdivSet()-t) <= 1e-3*t {
			first = &dec
		}
		r, s, ok, stepped := c.findAtFullRate(full, t, first, auto, wanted)
		switch {
		case ok && !weakFind(r) && !partSPI(r):
			return r, s, true, stepped
		case ok && found && !scantFind(res) && sameBus(look{found: true, res: res, sampleS: sampleS}, look{found: true, res: r, sampleS: s}):
			c.setTdivNearest(entry) // the same bus, of which the short record holds less
			return res, sampleS, true, 0
		case ok && found && !replaces(r, res):
			c.setTdivNearest(entry)
		case ok:
			res, sampleS, found, at = r, s, true, stepped
		}
	}
	return c.findPast(auto, wanted, dec, res, sampleS, found, at, entry, slowFirst, slowDone)
}

// findPast is findOn past the full rate, whose find so far is res (found) at the
// timebase at: the timebases between it and the entry, the slower ones, and the
// one that resolves what the first look dec named.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) findPast(auto AutoSource, wanted func() bool, dec look, res decode.Result, sampleS float64, found bool, at, entry float64, slowFirst, slowDone bool) (decode.Result, float64, bool, float64) {
	// A message longer than the full-rate screen and too fine for the entry's
	// (a SWIM transaction of 700 us, a USB PD message's end) is whole on the
	// timebases between the two.
	if found && dmxRateUART(res) {
		return res, sampleS, true, at // no slower bus holds 4 us bits: findBus looks for DMX512's break
	}
	// So is a frame a few bytes at a fast UART's rate are a part of (a 500 kbit/s
	// CAN line on 100 us), which the whole full-rate record would show too, in
	// seconds.
	// A few bytes of SPI are as often an SWD transfer of 46 bits.
	if (!found || scantFind(res) || fewUART(res) && res.Baud >= partUARTRate || partSPI(res)) && !c.waitingForTrigger(c.snap()) {
		prior := "" // what a look named and the search did not keep is no find to look past
		if found {
			prior = res.Proto
		}
		kept := c.snap().st.TdivSet()
		if r, s, ok, stepped := c.findBetween(c.fullRateTdiv(), max(entry, betweenTdiv), prior, dec, auto, wanted); ok {
			if !found || replaces(r, res) {
				return r, s, true, stepped
			}
			c.setTdivNearest(kept)
		}
	}
	// A UART of a few bytes may be a frame of a slow bus built on one (a LIN
	// frame of 10 ms, a Modbus RTU message at 9600 Bd) that a record of
	// milliseconds holds a part of, and an SPI byte or two part of a PS/2
	// frame the full-rate record cut: the slow look names it when it finds
	// another bus there, and keeps the first find otherwise.
	if (!found && !slowFirst || weakFind(res)) && !slowDone && !c.waitingForTrigger(c.snap()) {
		prior, priorFeat := "", 0.0
		if found {
			prior, priorFeat = res.Proto, decode.FeatureSamples(res)*sampleS
		}
		kept := c.snap().st.TdivSet()
		if r, s, ok, stepped, _ := c.findSlowBus(auto, wanted, prior, priorFeat); ok {
			if !found || replaces(r, res) {
				return r, s, true, stepped
			}
			c.setTdivNearest(kept)
		}
	}
	// A bus the decimated record named but did not resolve (an I2C bus at
	// 200 kHz read at four samples a half bit, under decimatedFeature), and
	// that no other look found (the full-rate record a few bits of it), is
	// looked for where a decimated record resolves it: the slowest faster
	// timebase reading its shortest feature at decimatedFeature samples.
	if !found && dec.found && !c.waitingForTrigger(c.snap()) {
		if r, s, ok, stepped := c.findResolved(dec, auto, wanted); ok {
			return r, s, true, stepped
		}
	}
	return res, sampleS, found, at
}

// partUARTRate is the rate from which a UART of a few bytes is looked at again on the
// timebases between the full-rate one and the entry's: the slower ones resolve
// their frames in the entry's own record.
const partUARTRate = 100000

// partSPI reports an SPI find of so few bytes that it may be one SWD transfer.
// TRLC-LINKS: REQ-DSO-214
func partSPI(res decode.Result) bool { return res.Proto == "spi" && len(res.Bytes) < 8 }

// betweenTdiv is the timebase findBetween looks up to from a faster entry (a 500
// kbit/s CAN line, AUTO pressed at 5us/div).
const betweenTdiv = 1e-3

// findBetween looks for a bus on the timebases between the full-rate one
// (fast) and the entry's (slow), faster first, and keeps the first find that
// stands and is not the weak one made so far (prior) again; first is the search's
// first look.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) findBetween(fast, slow float64, prior string, first look, auto AutoSource, wanted func() bool) (decode.Result, float64, bool, float64) {
	if !(fast > 0) {
		return decode.Result{}, 0, false, 0
	}
	prev := c.snap().st.TdivSet()
	tds := slices.Clone(c.tdivs)
	slices.Sort(tds)
	var before look // the look before's
	for _, t := range tds {
		if t <= fast*1.001 || t >= slow*0.999 {
			continue
		}
		c.setTdivNearest(t)
		at := c.snap().st.TdivSet()
		accept := func(f *sample.Frame, _ bool) bool {
			return f.Snapshot.TdivS == 0 || math.Abs(f.Snapshot.TdivS-at) <= 1e-3*at
		}
		l := c.detectWith(true, true, accept, auto, decimatedWait)
		// Named by its frames' checks, or the same with the same edges on two
		// records sampled at two rates (a WS281x strip at 50 and 100us/div): no
		// alias, too few samples a feature or not. A line the live envelope
		// shows faster stands never.
		if l.found && l.res.Proto != prior && !weakFind(l.res) && wanted() &&
			(c.weighEnvelope(&l, accept) || (checkedFind(l.res) || sameBus(before, l) || sameBus(first, l)) && !envHides(l)) {
			return l.res, l.sampleS, true, at
		}
		before = l
	}
	c.setTdivNearest(prev)
	return decode.Result{}, 0, false, 0
}

// sameBus reports two looks that name the same bus with edges as far apart.
// TRLC-LINKS: REQ-DSO-214
func sameBus(a, b look) bool {
	return a.found && b.found && a.res.Proto == b.res.Proto && sameFeature(a.res, a.sampleS, b.res, b.sampleS)
}

// sameFeature reports two finds, on records sampled every aS and bS, whose
// shortest features last as long, within a factor of two.
// TRLC-LINKS: REQ-DSO-214
func sameFeature(a decode.Result, aS float64, b decode.Result, bS float64) bool {
	was, is := decode.FeatureSamples(a)*aS, decode.FeatureSamples(b)*bS
	return was > 0 && is > 0 && was <= 2*is && is <= 2*was
}

// dmxLooks is how many records a find at DMX512's rate is given to show the
// break between two universes (findDMX), one in two of which cut it.
const dmxLooks = 4

// findDMX looks for the break that tells a DMX512 universe (up to 23 ms) from a
// UART at its rate, on the slowest timebase whose search record still resolves
// its 4 us bits.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) findDMX(auto AutoSource, wanted func() bool) (decode.Result, float64, bool, float64) {
	prev := c.snap().st.TdivSet()
	const step = 1e-6 // the record's sample interval, at most
	at := 0.0
	for _, t := range c.tdivs {
		if c.searchSampleS(t) <= step*1.001 && t > at {
			at = t
		}
	}
	if at == 0 {
		return decode.Result{}, 0, false, 0
	}
	if e, ok := c.eng.(searchViewLeaser); ok {
		e.LeaseSearchView(searchLease)
		defer e.LeaseSearchView(0)
	}
	c.setTdivNearest(at)
	set := c.snap().st.TdivSet()
	var seen uint64
	for range dmxLooks {
		after := seen
		accept := func(f *sample.Frame, _ bool) bool {
			ok := (f.Snapshot.TdivS == 0 || math.Abs(f.Snapshot.TdivS-set) <= 1e-3*set) && (after == 0 || f.Seq > after) && f.SampleS <= 2*step
			if ok {
				seen = max(seen, f.Seq)
			}
			return ok
		}
		if l := c.detectWith(true, true, accept, auto, decimatedWait); l.found && l.res.Proto == "dmx512" && wanted() {
			return l.res, l.sampleS, true, set
		}
		if seen == after {
			break // no record came
		}
	}
	c.setTdivNearest(prev)
	return decode.Result{}, 0, false, 0
}

// findResolved looks for the bus a decimated look named but did not
// resolve on the slowest faster timebase whose record reads its shortest
// feature at decimatedFeature samples, and keeps it where it stands there.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-222
func (c *Controller) findResolved(dec look, auto AutoSource, wanted func() bool) (decode.Result, float64, bool, float64) {
	featureS := decode.FeatureSamples(dec.res) * dec.sampleS
	prev := c.snap().st.TdivSet()
	if !(featureS > 0) || !(prev > 0) {
		return decode.Result{}, 0, false, 0
	}
	tds := slices.Clone(c.tdivs)
	slices.Sort(tds)
	at := 0.0
	for _, t := range tds {
		if t < prev*0.999 && featureS/c.recordSampleS(t) >= decimatedFeature {
			at = t // the slowest so far
		}
	}
	if at == 0 {
		return decode.Result{}, 0, false, 0
	}
	c.setTdivNearest(at)
	set := c.snap().st.TdivSet()
	accept := func(f *sample.Frame, _ bool) bool {
		return f.Snapshot.TdivS == 0 || math.Abs(f.Snapshot.TdivS-set) <= 1e-3*set
	}
	if l := c.detectWith(true, true, accept, auto, decimatedWait); l.found && (l.res.Proto == dec.res.Proto || framedFind(l.res)) && decimatedStands(l.res) && wanted() {
		return l.res, l.sampleS, true, set
	}
	c.setTdivNearest(prev)
	return decode.Result{}, 0, false, 0
}

// fewUARTBytes is the bytes a UART find must hold for the search to end on
// it (fewUART): a record of 5 ms holds four bytes of a 9600 Bd Modbus
// message, read as "UART 9600 8E1"; one of 50 ms holds whole messages.
const fewUARTBytes = 16

// searchDropped reports a bus search that gives way to an AUTO running, not
// AUTO's own: BUS entry's search on a front end Default setup left unfitted
// found nothing in nine seconds, and AUTO waited for it before fitting the
// vertical - also when it began just after the press. Read by the search
// itself (under searchMu). The scope stopping drops every search.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func (c *Controller) searchDropped() bool {
	if c.ending() || c.searchDrop.Load() {
		return true
	}
	if c.searchOwn {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.autosetBusy
}

// weakFind reports a find the search looks on from, slower too: a UART of a
// few bytes (fewUART), a few bytes of SPI that may be I2C's (ackedSPI) or a
// scant find (scantFind).
// TRLC-LINKS: REQ-DSO-214
func weakFind(res decode.Result) bool {
	return fewUART(res) || ackedSPI(res) || scantFind(res) || twoDutyPWM(res) || dmxRateUART(res)
}

// ackedSPI reports an SPI find of under denseSPIBytes bytes with a 0 every ninth
// bit: the middle of an I2C transfer, its START and STOP off the record, reads
// as SPI, and those are its acknowledges. A longer record shows a START.
// TRLC-LINKS: REQ-DSO-214
func ackedSPI(res decode.Result) bool {
	const clocks, least = 9, 3 // a byte's and its acknowledge's; how many of them
	if res.Proto != "spi" || len(res.Bytes) >= denseSPIBytes {
		return false
	}
	var ones [clocks]int
	n := 0
	for _, b := range res.Bytes {
		for i := range 8 {
			at := i
			if res.Roles.MSB {
				at = 7 - i
			}
			ones[n%clocks] += b >> at & 1
			n++
		}
	}
	return n >= least*clocks && slices.Contains(ones[:], 0)
}

// dmxRateUART reports a UART find at DMX512's 250 kBd: a universe's slots
// read where the record holds no break (a 5 ms screen of an 11 ms
// universe, one in two), which a longer record names DMX512.
// TRLC-LINKS: REQ-DSO-214
func dmxRateUART(res decode.Result) bool {
	return res.Proto == protoUART && math.Abs(float64(res.Baud)-250000) <= 0.03*250000
}

// twoDutyPWM reports a PWM find of a slow period (a millisecond or more)
// whose pulses take at most two widths: a pulse-width coded bus read in
// part (a DCF77 minute's seconds, 100 and 200 ms pulses, sped up in a
// generator: "PWM 10% 20%" at 5ms/div), which the search looks for slower.
// TRLC-LINKS: REQ-DSO-214
func twoDutyPWM(res decode.Result) bool {
	if res.Proto != "pwm" || !res.OK || res.Baud <= 0 || res.Baud > 1000 {
		return false
	}
	var duties []float64
	for tok := range strings.FieldsSeq(res.Text) {
		v, err := strconv.ParseFloat(strings.TrimSuffix(tok, "%"), 64)
		if err != nil || !strings.HasSuffix(tok, "%") {
			continue
		}
		if !slices.ContainsFunc(duties, func(d float64) bool { return math.Abs(d-v) <= 2.5 }) {
			duties = append(duties, v)
		}
	}
	return len(duties) > 0 && len(duties) <= 2
}

// fewUART reports a UART find of under fewUARTBytes bytes.
// TRLC-LINKS: REQ-DSO-214
func fewUART(res decode.Result) bool {
	return res.Proto == protoUART && len(res.Bytes) < fewUARTBytes
}

// slowTdivs are the timebases a bus found nowhere faster is looked for at:
// the buses whose frames last tens of milliseconds (IR remotes, HDMI-CEC,
// DALI, Wiegand, a DHT reading, LIN and Modbus frames) show whole frames
// there, in the decimated record of a search (LeaseSearchView) whose samples
// still resolve their bits: every 2 us at 5ms/div, every 8 us at 20ms/div,
// every 20 us at 50ms/div - whose 500 ms hold a message of over 100 ms
// whole wherever the trigger fell in it (an IR Denon pair of 133 ms, its
// second frame triggered on in every 20ms/div record of a search, the
// captures' cadence locked to the pair's).
var slowTdivs = []float64{5e-3, 20e-3, 50e-3}

// findSlowBus is findBus's last look: the decimated record at each of
// slowTdivs, read as a search reads (LeaseSearchView: a deeper screen than
// the look on screen had, and whole records where the live view rolled).
// prior is the protocol of a weak find made faster ("" for none): found
// again here it does not count, and the look ends (again). priorFeat is
// that find's shortest feature in seconds (0 none): a bus taking its clock
// from the record (clockFromRecord) found here with a feature over
// aliasRatio times coarser is the record's alias of those faster edges (a
// 400 kHz I2C bus, found at the full rate, read at 20ms/div as "SPI" of a
// 223 us half clock). The timebase a bus is found at stays while wanted; with none
// found the timebase goes back.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) findSlowBus(auto AutoSource, wanted func() bool, prior string, priorFeat float64) (r decode.Result, sampleS float64, found bool, stepped float64, again bool) {
	prev := c.snap().st.TdivSet()
	e, searching := c.eng.(searchViewLeaser)
	if searching {
		e.LeaseSearchView(searchLease)
		defer e.LeaseSearchView(0)
	}
	// a Manchester line found faster may be a slower burst's middle (an
	// Oregon sensor's 100 ms message at 5 ms/div reads as Manchester or
	// RC-5), and a PWM line a DCF77 code's seconds without its minute
	// marker: held while the slowest look sees whether it is one (a slower
	// record reading the held find again, the burst cut there too, is
	// looked past)
	var held *look
	heldAt := 0.0
	// a bus named by its frames' checks at few samples a bit (a 1-Wire reset, its
	// presence and ROM command), should no look resolve one
	var named *look
	namedAt := 0.0
	var before look // the look before's
	keep := func(l look, at float64) (decode.Result, float64, bool, float64, bool) {
		if !wanted() {
			c.setTdivNearest(prev)
			return l.res, l.sampleS, true, 0, false
		}
		c.setTdivNearest(at)
		return l.res, l.sampleS, true, at, false
	}
	for i, t := range slowTdivs {
		if len(c.tdivs) == 0 || slices.Max(c.tdivs) < t*0.999 {
			continue
		}
		c.setTdivNearest(t)
		at := c.snap().st.TdivSet()
		var seen uint64 // the newest frame a look here was offered
		for range slowLooks(i) {
			if searching {
				e.LeaseSearchView(searchLease)
			}
			after := seen
			// a frame of the search's own screen, not one the live view or
			// the look on screen read at the timebase (four times coarser),
			// and newer than the look before read
			accept := func(f *sample.Frame, _ bool) bool {
				ok := (f.Snapshot.TdivS == 0 || math.Abs(f.Snapshot.TdivS-at) <= 1e-3*at) && (after == 0 || f.Seq > after) &&
					(!searching || f.SampleS <= 2*c.searchSampleS(at))
				if ok {
					seen = max(seen, f.Seq)
				}
				return ok
			}
			// a screen of slow frames takes its own time to capture
			l := c.detectWith(true, true, accept, auto, decimatedWait+time.Duration(20*at*float64(time.Second)))
			// the bus found faster, again - but for a find that may be a slower
			// burst's middle, held below while the slower looks see (an
			// Oregon burst read as Manchester at 5 ms/div, and again here)
			if l.found && decimatedStands(l.res) && l.res.Proto == prior && len(heldFor(l.res)) == 0 {
				c.setTdivNearest(prev)
				return decode.Result{}, 0, false, 0, true
			}
			if l.found && slowAlias(l.res, l.sampleS, priorFeat) {
				continue // the faster find's edges, aliased
			}
			if l.found && checkedFind(l.res) && !decimatedStands(l.res) && !envHides(l) && named == nil {
				named, namedAt = &l, at
			}
			// the slower bus the held find is a part of, on two looks alike, few
			// samples a bit or not (a T55xx tag on a record of 16384)
			if held != nil && partOf(*held, before, l) {
				return keep(l, at)
			}
			before = l
			if c.averagedBursts(l, at) {
				continue
			}
			if l.found && decimatedStands(l.res) {
				if held != nil && l.res.Proto == held.res.Proto {
					continue // the held find again, this record cutting the burst too: look on
				}
				if held != nil && !slices.Contains(heldFor(held.res), l.res.Proto) {
					return keep(*held, heldAt)
				}
				if held == nil && i < len(slowTdivs)-1 && len(heldFor(l.res)) > 0 {
					held, heldAt = &l, at
					break
				}
				return keep(l, at)
			}
		}
	}
	if held != nil {
		return keep(*held, heldAt)
	}
	if named != nil && prior == "" {
		return keep(*named, namedAt)
	}
	c.setTdivNearest(prev)
	return decode.Result{}, 0, false, 0, false
}

// averagedBursts reports a slow look l at the timebase at that took a faster bus's
// bursts, averaged, for a clock (fasterThan).
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func (c *Controller) averagedBursts(l look, at float64) bool {
	if !l.found || !decimatedStands(l.res) || !clockFromRecord(l.res) {
		return false
	}
	if e, ok := c.eng.(searchViewLeaser); ok {
		e.LeaseSearchView(0)
	}
	defer c.setTdivNearest(at)
	return c.fasterThan(l)
}

// fasterThan reports that a line of the clocked bus l, named on a slow record,
// changes far faster than that bus: on a screen of confirmFeatures of its
// features the edges are half of one apart or less, in a record or in the live
// envelope. The clock of such a find is the rate of a faster bus's messages: a
// 200 kHz I2C bus sent without a pause was named SPI at 20 ms/div, one clock a
// message. The time/div is left at the one looked at.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func (c *Controller) fasterThan(l look) bool {
	feature := decode.FeatureSamples(l.res) * l.sampleS
	if !(feature > 0) || len(c.tdivs) == 0 || !c.snap().st.Running {
		return false
	}
	c.setTdivNearest(feature * confirmFeatures / 10)
	set := c.snap().st.TdivSet()
	at := func(f *sample.Frame, _ bool) bool {
		return f.Snapshot.TdivS == 0 || math.Abs(f.Snapshot.TdivS-set) <= 1e-3*set
	}
	faster := false
	c.detectWith(true, true, at, func() (decode.Result, float64, bool) {
		c.frameFn(func(f *sample.Frame) {
			for _, ch := range busLines(l.res) {
				if f == nil || len(f.Codes8(ch)) < f.Len() {
					continue
				}
				run := decode.MedianRun(f.Codes8(ch)[:f.Len()]) * f.SampleS
				faster = faster || run > 0 && run < envHidesRatio*feature
			}
		})
		return decode.Result{}, 0, false
	}, decimatedWait)
	if faster {
		return true
	}
	l.envRun, l.envBusy, l.envSeen = c.envelopeRuns(true, at)
	return envHides(l)
}

// confirmFeatures is how many of a slow find's features the screen it is
// confirmed on holds (fasterThan).
const confirmFeatures = 20

// searchLease is the search's lease of whole records, taken anew at each look
// and given back after the last: it outlasts any look (patience).
const searchLease = 2 * time.Minute

// searchSampleS is the sample interval of the record a search reads at tdivS:
// SearchSamples over the screen, or the board's whole record where that holds
// fewer (an SDS1000DL+'s 16384: asked for more, its every slow look waited for a
// record that never came).
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) searchSampleS(tdivS float64) float64 {
	return max(10*tdivS/float64(max(c.hw.SearchSamples(), 1)), c.recordSampleS(tdivS))
}

// heldFor is the slower buses a find may be part of (findSlowBus): an
// Oregon burst's middle, an EM4100 tag's 64-bit frame or a Qi packet cut,
// reads as a Manchester line or RC-5, a DCF77 code's seconds as PWM, and a
// CEC message without its start bit as a UART of a few bytes; nil for none.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-256
func heldFor(res decode.Result) []string {
	switch res.Proto {
	case "manchester", "irrc5", "irrc6":
		return []string{"ook", "em4100", "qi"}
	case "pwm":
		return []string{"dcf77"}
	case protoUART:
		if fewUART(res) && oddSlowBaud(res.Baud) { // CEC's bits read as 1236 Bd, a T55xx tag's as 4883
			return []string{"cec", "t55xx"}
		}
	}
	return nil
}

// partOf reports that two looks alike (before, l) name a slower bus the held find
// may be a part of.
// TRLC-LINKS: REQ-DSO-214
func partOf(held, before, l look) bool {
	return slices.Contains(heldFor(held.res), l.res.Proto) && sameBus(before, l) && !envHides(l)
}

// oddSlowBaud reports a rate under 10 kBd more than a hundredth off every one a
// UART uses.
// TRLC-LINKS: REQ-DSO-214
func oddSlowBaud(baud int) bool {
	for _, b := range []float64{300, 600, 1200, 2400, 4800, 9600} {
		if math.Abs(float64(baud)/b-1) <= .01 {
			return false
		}
	}
	return baud < 10000
}

// slowLooks is how many records findSlowBus reads at the i-th of slowTdivs:
// two at the slower ones, where a bus that sends a frame now and then (an
// IR remote's 67 ms frame among repeat codes, a card read) can fall across
// the record's end on one record and whole in the next.
// TRLC-LINKS: REQ-DSO-214
func slowLooks(i int) int {
	if i > 0 {
		return 2
	}
	return 1
}

// findAtFullRate is findBus's search at the slowest full-rate timebase t
// (full the full rate's sample interval): its record decimated (first, when
// read already), a short full-rate record (windowTdiv), then its whole record
// at the full rate. The timebase the bus is found at stays while wanted, and
// is returned (0: the timebase went back); with no bus found it goes back.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) findAtFullRate(full, t float64, first *look, auto AutoSource, wanted func() bool) (decode.Result, float64, bool, float64) {
	prev := c.snap().st.TdivSet()
	at := func(t float64) func(*sample.Frame, bool) bool {
		return func(f *sample.Frame, decimated bool) bool {
			return (decimated || f.SampleS <= 1.25*full) && (f.Snapshot.TdivS == 0 || math.Abs(f.Snapshot.TdivS-t) <= 1e-3*t)
		}
	}
	keep := func(res decode.Result, sampleS, stepped float64) (decode.Result, float64, bool, float64) {
		if wanted() {
			if math.Abs(stepped-prev) <= 1e-3*stepped {
				stepped = 0 // the timebase on screen
			}
			return res, sampleS, true, stepped
		}
		c.setTdivNearest(prev)
		return res, sampleS, true, 0
	}
	// the whole record decimated: a slow bus, or one with long frames
	var dec look
	if first != nil {
		dec = *first
	} else {
		c.setTdivNearest(t)
		// A find with a line holding runs under its shortest feature is
		// weighed against the live envelope first, one capture more (the
		// 104 MHz flash read as I2C at 200us/div, its data's runs a sample or
		// two against a 14-sample half clock).
		if dec = c.detectWith(true, true, at(t), auto, decimatedWait); c.weighEnvelope(&dec, at(t)) {
			return keep(dec.res, dec.sampleS, t)
		}
	}
	// A bus the live envelope shows busy over much of the screen, faster than
	// the record resolves, is looked for on a shorter record still: the
	// 104 MHz flash's 2 ms screen holds hundreds of bursts, and its record at
	// windowTdiv took 8 s to read and process. The envelope is read for a
	// look that found nothing too (the flash's decimated record names no
	// bus: 16 s to find it on the window's record).
	if !dec.envSeen {
		dec.envRun, dec.envBusy, dec.envSeen = c.envelopeRuns(true, at(t))
	}
	var dense *look // a few SPI bytes on the dense record: kept, should the window's show nothing
	denseAt := 0.0
	if d := c.denseTdiv(); d > 0 && denseFast(dec) {
		c.setTdivNearest(d)
		if l := c.detectWith(false, true, at(d), auto, detectWait); l.found && !fewDenseSPI(l.res) {
			return keep(l.res, l.sampleS, d)
		} else if l.found {
			dense, denseAt = &l, d
		}
		c.setTdivNearest(t)
	}
	// A bus too fast for it is examined at the full rate on a short record
	// first: its frames are short, and the whole record takes seconds to
	// read.
	var cut *look // a find the short record may have cut a frame of: kept, should the whole record show nothing else
	if w := c.windowTdiv(); w > 0 && w < t {
		c.setTdivNearest(w)
		l := c.detectWith(false, true, at(w), auto, detectWait)
		switch {
		case l.found && namedFirst(dec, l.res, l.sampleS):
			// the whole record named the bus this short one holds a part of (a
			// 1 Mbit/s CAN line, few samples a bit): the few bytes do not count
			c.setTdivNearest(t)
			return keep(dec.res, dec.sampleS, t)
		case l.found && dense != nil && !replaces(l.res, dense.res):
			c.setTdivNearest(denseAt)
			return keep(dense.res, dense.sampleS, denseAt)
		case l.found && !usbPDRateManchester(l.res):
			return keep(l.res, l.sampleS, w)
		case l.found:
			cut = &l
		}
		c.setTdivNearest(t)
	}
	if dense != nil {
		c.setTdivNearest(denseAt)
		return keep(dense.res, dense.sampleS, denseAt)
	}
	// a sparse bus: no frame on the short record
	l := c.detectWith(false, true, at(t), auto, detectWait)
	if l.found && (cut == nil || replaces(l.res, cut.res)) {
		return keep(l.res, l.sampleS, t)
	}
	if cut != nil {
		c.setTdivNearest(c.windowTdiv())
		return keep(cut.res, cut.sampleS, c.windowTdiv())
	}
	c.setTdivNearest(prev)
	return l.res, l.sampleS, false, 0
}

// scantUART reports a UART detection of under scantBytes bytes or at a rate
// no UART uses.
// TRLC-LINKS: REQ-DSO-214
func scantUART(res decode.Result) bool {
	return res.Proto == protoUART && (len(res.Bytes) < scantBytes || !decode.StandardBaud(float64(res.Baud)))
}

// scantFind reports a first find to look on from: a scant UART, or an SPI or
// I2C bus of under scantBytes bytes (Autoset's 5us/div holds one byte of the
// bench's 200 kHz SPI: BUS stayed there listing a single byte, where the
// search at the full-rate timebase shows its messages), or a single PS/2
// frame (a caliper's 24-bit reading at 200us/div reads as one).
// TRLC-LINKS: REQ-DSO-214
func scantFind(res decode.Result) bool {
	return scantUART(res) || (res.Proto == "spi" || res.Proto == "i2c") && len(res.Bytes) < scantBytes ||
		res.Proto == "ps2" && frameStarts(res) <= 1 || slowManchester(res) || usbPDRateManchester(res)
}

// usbPDRateManchester reports a Manchester line at USB Power Delivery's
// 300 kbit/s (within 10 %): a short record that cuts a PD message's CRC
// reads its biphase mark code as plain Manchester (a scant find, and held
// in findAtFullRate while the whole record is read).
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-256
func usbPDRateManchester(res decode.Result) bool {
	return res.Proto == "manchester" && res.Baud >= 270000 && res.Baud <= 330000
}

// slowManchester reports a Manchester line under 10 kbit/s: a tag's or a
// sensor's code (EM4100 at RF/64 is 1.95 kbit/s, an Oregon burst 1 kbit/s)
// the slow look may show whole.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-256
func slowManchester(res decode.Result) bool {
	return res.Proto == "manchester" && res.Baud > 0 && res.Baud < 10000
}

// frameStarts is the frames a decode opened ("sof" spans).
// TRLC-LINKS: REQ-DSO-214
func frameStarts(res decode.Result) int {
	n := 0
	for _, s := range res.Spans {
		if s.Kind == "sof" {
			n++
		}
	}
	return n
}

// scantBytes is the bytes a UART found on the search's first record must
// hold to end the search.
const scantBytes = 4

// windowDivs is how much shorter than the slowest full-rate timebase's the
// record a fast bus is first looked for on is: a quarter (50us/div: 500 us,
// read in under a second against 2 ms in about four). A tenth held too few
// frames: a FlexRay bus sending a pair every 240 us, one failing its CRC, read
// as a 10 MBd UART on one record in six.
const windowDivs = 4

// denseDivs is how much shorter than the slowest full-rate timebase's the
// record a dense fast bus is first looked for on is (denseFast): a
// twentieth (10us/div: 100 us, 50 k samples). denseBusy is the share of
// the envelope's buckets a line must be busy in for it: the flash's 0.85 and
// MIL-1553's 0.7 at 200us/div, not a USB LS bus's 0.45, whose frames the
// short record holds too few of (one read as a UART).
const (
	denseDivs = 20
	denseBusy = 0.6
)

// denseFast reports a decimated look whose live envelope shows a line both
// faster than the record resolves (decode.EnvelopeRun) and busy in at least
// denseBusy of its buckets: a short full-rate record holds its frames.
// TRLC-LINKS: REQ-DSO-214
func denseFast(l look) bool {
	for ch := range l.envRun {
		if l.envRun[ch] > 0 && l.envBusy[ch] >= denseBusy {
			return true
		}
	}
	return false
}

// denseSPIBytes is the SPI bytes a find on the dense record must hold to end
// the search there: an SWD bus's 100 us read as "SPI, 14 bytes" (its frames
// are whole on the window's record), the 104 MHz flash's as hundreds.
const denseSPIBytes = 32

// fewDenseSPI reports an SPI find of under denseSPIBytes bytes.
// TRLC-LINKS: REQ-DSO-214
func fewDenseSPI(res decode.Result) bool {
	return res.Proto == "spi" && len(res.Bytes) < denseSPIBytes
}

// denseTdiv is the timebase of the record a dense fast bus is first looked
// for on: the slowest at most a denseDivs-th of the full-rate timebase (0
// for none).
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) denseTdiv() float64 {
	t := c.fullRateTdiv()
	best := 0.0
	for _, d := range c.tdivs {
		if d <= t/denseDivs*1.001 && d > best {
			best = d
		}
	}
	return best
}

// windowTdiv is the timebase of the short full-rate record a fast bus is
// first looked for on: the slowest at most a windowDivs-th of the full-rate
// timebase (0 for none).
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) windowTdiv() float64 {
	t := c.fullRateTdiv()
	best := 0.0
	for _, d := range c.tdivs {
		if d <= t/windowDivs*1.001 && d > best {
			best = d
		}
	}
	return best
}

// noBusNote is what a bus search that found nothing says: none says no bus
// was there, but a scope waiting for a trigger (Normal with the level off the
// signal) sends no new capture to search, and one in peak detect may record no
// samples.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) noBusNote(none string) string {
	s := c.snap()
	if noChannel(s) {
		return "no channel is on: switch the bus's lines on, then again"
	}
	if c.waitingForTrigger(s) { // the Run/Stop lamp's amber
		return "no new capture - the scope waits for a trigger: Auto or Force, then again"
	}
	peak := false
	if c.frameFn != nil {
		c.frameFn(func(f *sample.Frame) { peak = peakOnly(f, &s.st) })
	}
	if peak {
		return none + " (peak detect records extremes at this time/div, not samples: Normal, then again)"
	}
	if !s.st.Running && c.linesOutrun() {
		return "no bus: the line outruns this stopped record's samples - Run at a faster time/div"
	}
	if !s.st.Running {
		return "no bus in this stopped record - Run, or stop at another time/div"
	}
	return none
}

// outrunSamples is the run, in samples, under which half a line's runs make it
// one that the record's samples cannot follow: the decoders want three a bit.
const outrunSamples = 3

// linesOutrun reports a bus line on screen that changes faster than the
// record's samples show: its envelope swings in one bucket after another
// (decode.EnvelopeRun), or half the runs between its edges are shorter than
// outrunSamples. A burst whose samples average to a level shows neither.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) linesOutrun() bool {
	runs, _, _ := c.envelopeRuns(false, func(*sample.Frame, bool) bool { return true })
	out := slices.ContainsFunc(runs[:], func(r float64) bool { return r > 0 })
	if c.frameFn == nil || out {
		return out
	}
	c.frameFn(func(f *sample.Frame) {
		lines := c.linesHeld(f)
		if len(lines) == 0 || f.Content == sample.PeakPairs || f.Flags.Has(sample.Envelope) {
			return
		}
		for _, ch := range lines {
			run := decode.MedianRun(f.Codes8(ch)[:f.Len()])
			out = out || run > 0 && run < outrunSamples
		}
	})
	return out
}

// noChannel reports a running scope that samples no channel: it captures nothing.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-300
func noChannel(s *sv) bool { return s.st.Running && !slices.Contains(s.captured[:s.nch], true) }

// smallSwingCodes is the least swing (codes) the detection slices
// (decode's minimum amplitude); smallSwingSeen the least it calls a signal.
const (
	smallSwingCodes = 20
	smallSwingSeen  = 4
)

// smallSwing names a channel whose signal swings too little at its V/div for
// the detection to slice it (a 3.3 V bus through a 10x probe set as 1x, as
// Default setup leaves it): "" when none does. The search found no bus, but
// "check the connection" would send the owner the wrong way. After AUTO in
// BUS (auto), which fitted the vertical already, the advice is the probe
// factor or V/DIV: "AUTO brings it up" sent the owner back to the key just
// pressed (a 10x probe set as 1x).
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) smallSwing(auto bool) string {
	if c.frameFn == nil {
		return ""
	}
	note := ""
	c.frameFn(func(f *sample.Frame) {
		if f == nil || f.Len() <= 0 || averagedFlat(f) {
			return
		}
		for ch := range c.nch {
			codes := f.Codes8(ch)
			n := min(f.Len(), len(codes))
			if n == 0 {
				continue
			}
			var h [256]int
			for _, v := range codes[:n] {
				h[v]++
			}
			lo, hi := codePercentile(&h, n, 0.02), codePercentile(&h, n, 0.98)
			if sw := hi - lo; sw >= smallSwingSeen && sw < smallSwingCodes {
				fix := "AUTO (or V/DIV) brings it up"
				if auto {
					fix = "check its probe factor (1x, 10x) or V/DIV"
				}
				note = fmt.Sprintf("no bus found: CH%d swings only %.1f div - %s", ch+1, float64(sw)/traceCodesPerDiv(f, ch), fix)
				return
			}
		}
	})
	return note
}

// averagedFlat reports a record so slow that its samples are the averages of many
// (over a microsecond each): a fast signal of three divisions is a thread of
// half a one in it, whose swing says nothing of the signal's.
// TRLC-LINKS: REQ-DSO-214
func averagedFlat(f *sample.Frame) bool {
	return f.AcqDecim > 1 && f.Content != sample.PeakPairs && !f.Flags.Has(sample.Envelope) && f.SampleS > 1e-6
}

// codePercentile is the code below which a share q of a histogram's n counts lie.
// TRLC-LINKS: REQ-DSO-214
func codePercentile(h *[256]int, n int, q float64) int {
	want, acc := int(q*float64(n)), 0
	for v := range 256 {
		acc += h[v]
		if acc > want {
			return v
		}
	}
	return 255
}

// offPanel runs fn off the panel goroutine, or inline in tests: a bus search
// reads sampled frames, seconds at slow timebases.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) offPanel(fn func()) {
	c.mu.Lock()
	sync := c.detectSync
	c.mu.Unlock()
	if sync {
		fn()
		return
	}
	c.job(fn)
}

// foundBusNote sets up the bus a detection found (res, read at sampleS,
// stepped the timebase it stepped to, frame the frame-start trigger asked
// for) and says what it set: the timebase, a layer the packets prove, the
// frame-start trigger.
// TRLC-LINKS: REQ-DSO-223
func (c *Controller) foundBusNote(res decode.Result, sampleS, stepped float64, frame int) string {
	note := ""
	if c.snap().st.Running { // a stopped record stays as it is on screen
		note = c.readTimebase(res, sampleS, stepped, frame != 0)
	}
	if l := c.detectLayer(res, 0); l != "" { // a layer the packets prove
		note += "; layer " + l
	}
	if frame != 0 {
		note += "; " + c.frameBus(decode.EnvelopeFeatureSamples(res)*sampleS, frame == busFrameAuto, sessionOf(res, sampleS))
	}
	return note
}

// readTimebase steps to the timebase that reads a bus findBus found live
// (readableTimebase), and says where the timebase went: the step, or the
// full-rate timebase the search kept. arming: a serial trigger is armed next
// (AUTO's frame start), and its wider window counts already.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) readTimebase(res decode.Result, sampleS, stepped float64, arming bool) string {
	within := 0.0
	if t := c.fullRateTdiv(); stepped > 0 && stepped < t {
		within = t // found on the short full-rate record
	}
	if note := c.readableTimebase(res, sampleS, within, arming); note != "" || stepped == 0 {
		return note
	}
	return ", " + si(stepped, "s") + "/div to read it"
}

// searchStart puts a running scope on the timebase every search for a bus starts
// at, AUTO's (busSearchTdiv), and returns the one it was on: what a search names
// does not hang on where the knob stood. From 2 us/div or 50 ms/div the
// Auto-detect row named SPI what the AUTO key named I2C.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func (c *Controller) searchStart() (entry float64) {
	s := c.snap()
	entry = s.st.TdivSet()
	if s.st.Running && entry > 0 && len(c.tdivs) > 0 {
		c.setTdivNearest(busSearchTdiv)
	}
	return entry
}

// searchLeft puts the timebase back to entry after a search that found the bus,
// its shortest feature featureS seconds long, where it started, if entry shows
// enough of the bus: entryFeatures of them. It returns the timebase the search
// stepped to, 0 for entry.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) searchLeft(entry, stepped, featureS float64) float64 {
	const entryFeatures = 100
	now := c.snap().st.TdivSet()
	switch {
	case stepped > 0 || math.Abs(now-entry) <= 1e-3*entry:
		return stepped
	case 10*entry >= entryFeatures*featureS:
		c.setTdivNearest(entry)
		return 0
	}
	return now
}

// backToEntry puts the timebase back to the one the search began at when a
// shorter record named the bus, on a touch layout; readTimebase then steps on
// from there where the bus needs it. Which look names a bus is chance: a record
// that is not triggered on it opens anywhere in a message, and a UART of few
// bytes sends the search to a shorter one. So the same bus ended on one time/div
// or another. AUTO in BUS frames the bus itself.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-401
func (c *Controller) backToEntry(entry, stepped float64, frame int) bool {
	if !c.touchLayout() || frame == busFrameAuto || !(stepped > 0) || stepped >= entry*0.999 {
		return false
	}
	c.setTdivNearest(entry)
	return true
}

// fullRateS is the record's finest sample interval, the fastest timebase's
// (0 without a ladder).
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) fullRateS() float64 {
	if len(c.tdivs) == 0 {
		return 0
	}
	return c.recordSampleS(slices.Min(c.tdivs))
}

// fullRateTdiv is the slowest timebase whose record is sampled at the full
// rate (0 without a ladder).
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) fullRateTdiv() float64 { return fullRateTdiv(c.hw, c.tdivs) }

// uartFraming is how the UART's characters are read: "8N1", "8E1", "8O1", and
// S.BUS's own "8E2".
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-244
func uartFraming(parity, layer string) string {
	switch {
	case layer == layerSBUS:
		return "8E2"
	case parity == parityEven:
		return "8E1"
	case parity == parityOdd:
		return "8O1"
	}
	return "8N1"
}

// busName names a decoded bus: "UART 115200 8N1 on C1"; framing is a UART's
// (uartFraming).
// TRLC-LINKS: REQ-DSO-214
func busName(proto, baud, chA, chB int, cpol, cpha bool, framing string) string {
	switch proto {
	case framecalc.ProtoUART:
		return join("UART ", itoa(baud), " ", framing, " on C", itoa(chA+1))
	case framecalc.ProtoI2C:
		return join("I2C on C", itoa(chA+1), "/C", itoa(chB+1))
	case framecalc.ProtoSPI:
		return join("SPI mode ", itoa(b2ic(cpol)<<1|b2ic(cpha)), " on C", itoa(chA+1), "/C", itoa(chB+1))
	case framecalc.ProtoSENT:
		return join("SENT on C", itoa(chA+1))
	case framecalc.ProtoLIN, framecalc.ProtoModbus:
		return join(protoName(proto), " ", itoa(baud), " on C", itoa(chA+1))
	}
	if framecalc.TwoLine(proto) {
		return join(protoName(proto), " on C", itoa(chA+1), "/C", itoa(chB+1))
	}
	if proto > framecalc.ProtoFlexRay {
		return join(protoName(proto), " on C", itoa(chA+1))
	}
	if rateProto(proto) {
		return join(protoName(proto), " ", si(float64(baud), "bit/s"), " on C", itoa(chA+1))
	}
	return protoName(proto)
}

// busName names the bus decoded.
// TRLC-LINKS: REQ-DSO-214
func (s *sv) busName() string {
	return modeTold(busName(s.decProto, s.decBaud, s.decChA, s.decChB, s.decCPOL, s.decCPHA, uartFraming(s.decParity, s.decLayer)), s.modeGuess)
}

// modeTold is a bus's name, of an SPI bus whose mode Auto could not tell from
// the record (guess) with the mode the decoder runs on said to be none it found.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-222
func modeTold(name string, guess bool) string {
	mode, on, ok := strings.Cut(name, " on ")
	if n, spi := strings.CutPrefix(mode, "SPI mode "); guess && ok && spi {
		return join("SPI, mode not determined (read as mode ", n, "), on ", on)
	}
	return name
}

// autoDecode is Auto: it detects the bus once and fills in the decoder
// settings (fillIn), which then decode it. It runs when Protocol is set to
// Auto (the LCD, the web, the phone, a recalled setup that holds Auto), when
// F2 enters BUS with decode off, on the Adjust push when nothing was found,
// and once by itself when the bus it found stops decoding (watchBus). The
// engine first sends sampled frames (detection cannot read an envelope), so
// the search runs off the panel goroutine.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-222
func (c *Controller) autoDecode() {
	c.mu.Lock()
	if c.ui.busDetecting || c.autosetBusy { // AUTO's sweep owns the settings
		c.mu.Unlock()
		return
	}
	c.ui.busDetecting = true
	c.searchAnew()
	sync := c.detectSync
	c.mu.Unlock()
	c.syncDecodeView(true)
	if sync {
		defer c.lend()()
		c.runDetect()
		return
	}
	c.work(c.runDetect)
}

// detectWait bounds how long BUS's auto-detect waits for a sampled frame.
const detectWait = 6 * time.Second

// runDetect waits (bounded) for a sampled frame and detects the bus on it.
// The decode lease makes the engine read samples instead of the live
// peak-detect envelope; that read can take seconds at slow timebases, and an
// envelope is too coarse to find a bus there (a UART plain on screen at
// 500 us/div). Only when no sampled frame comes is
// the envelope tried. A record the timebase decimates hides a fast bus (a
// 10 Mbit/s FlexRay at 500 us/div's 32 ns): with none found there, the search
// runs again at the slowest timebase sampled at the converters' full rate,
// which stays when the bus is found there.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-222
func (c *Controller) runDetect() {
	c.mu.Lock()
	prev := c.decProto
	c.mu.Unlock()
	entry := c.snap().st.TdivSet()
	// A fault anywhere in the search puts the timebase back, before a setting
	// that waits for the search's end is made. AUTO puts its own back.
	defer c.failed(func() {
		if entry > 0 && c.snap().st.TdivSet() != entry {
			c.setTdivNearest(entry)
		}
		_ = c.takeBusFrame()
		c.mu.Lock()
		c.ui.busDetecting = false
		c.mu.Unlock()
	})
	c.detect(prev)
}

// detectEnd is how a search for a bus ended.
type detectEnd int

const (
	detectNone    detectEnd = iota // no bus
	detectFound                    // a bus, filled in
	detectDropped                  // stopped
	detectTaken                    // a protocol was set meanwhile, which stays
)

// decodeStays names protocol p in a notice that decoding stays as it was.
// TRLC-LINKS: REQ-DSO-214
func decodeStays(p int) string {
	if p == framecalc.ProtoOff {
		return "off"
	}
	return protoName(p)
}

// detect is runDetect; prev is the protocol that stays when no bus is found
// (AUTO in BUS has forgotten it for the search).
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-222, REQ-DSO-223
func (c *Controller) detect(prev int) detectEnd {
	c.mu.Lock()
	gen := c.decGen
	c.mu.Unlock()
	// A protocol set while the search ran (seconds at slow timebases) stands:
	// the search's lock, or its "decode stays off", must not undo a UART picked
	// on the phone meanwhile.
	mine := func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.decGen == gen && !c.searchDrop.Load()
	}
	entry := c.searchStart()
	res, sampleS, found, stepped := c.findBus(c.detectOnScreen, mine)
	if !mine() {
		auto := c.takeBusFrame() == busFrameAuto
		if !auto {
			c.setTdivNearest(entry)
		}
		c.mu.Lock()
		c.ui.busDetecting, c.ui.busFound = false, false
		switch {
		case c.searchDrop.Load():
			c.ui.busNote = "the search was stopped"
			if !auto { // AUTO says so itself, all of its settings back (cancelledAuto)
				c.toastLocked("AUTO: "+c.ui.busNote, autoNoticeFor)
			}
		case auto:
			c.ui.busNote = protoName(c.decProto) + " set during the search stays"
			c.toastLocked("AUTO: "+c.ui.busNote, busAutoNoticeFor)
		}
		c.mu.Unlock()
		c.syncStreamView()
		c.publish()
		return choose(c.searchDrop.Load(), detectDropped, detectTaken)
	}
	locked := found && c.fillIn(res)
	tdivNote, none := "", ""
	frame := c.takeBusFrame()
	if !locked && c.snap().st.Running {
		c.setTdivNearest(entry)
	}
	if locked {
		if stepped = c.searchLeft(entry, stepped, decode.FeatureSamples(res)*sampleS); c.backToEntry(entry, stepped, frame) {
			stepped = 0
		}
		tdivNote = c.foundBusNote(res, sampleS, stepped, frame)
	} else if small := c.smallSwing(frame == busFrameAuto); small != "" {
		none = c.noBusNote(small)
	} else { // the settings in use stay: a bus found again decodes with them
		none = c.noBusNote("no bus found on " + c.channelsLooked() + " - decode stays " + decodeStays(prev))
	}
	// AUTO in BUS says what it did for longer than BUS entry's detection: its
	// frame-start trigger may load an image after the search
	foundFor, noneFor := 2200*time.Millisecond, 2400*time.Millisecond
	if frame == busFrameAuto {
		foundFor, noneFor = busAutoNoticeFor, busAutoNoticeFor
	}
	c.mu.Lock()
	c.ui.busDetecting = false
	c.ui.busFailed = !locked && prev == framecalc.ProtoOff
	c.ui.busFound = locked
	if locked {
		c.ui.busNote = c.busNameLocked() + tdivNote
		c.toastLocked("AUTO: "+c.ui.busNote+", decode on", foundFor)
	} else {
		c.ui.busNote = none
		c.toastLocked("AUTO: "+none, noneFor)
	}
	c.mu.Unlock()
	if !locked && prev == framecalc.ProtoOff {
		c.syncDecodeView(false)
	}
	c.amu.Lock()
	c.ana.list.Reset()
	c.ana.listKey = ""
	c.amu.Unlock()
	c.syncStreamView() // BUS's Stream view streams the bus found
	c.publish()
	return choose(locked, detectFound, detectNone)
}

// ---- pickers ----

// packetToks are a packet's bytes as picker tokens.
// TRLC-LINKS: REQ-DSO-214
func packetToks(p Packet) []string {
	out := make([]string, len(p.Bytes))
	for i, b := range p.Bytes {
		if i < len(p.ByteErr) && p.ByteErr[i] {
			out[i] = "ERR"
		} else {
			out[i] = hex2(b)
		}
	}
	return out
}

// openPickWS is the Adjust push in BUS Packets: pick bytes of the listed
// packets, starting at the selected one.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) openPickWS() {
	s := c.snap()
	c.amu.Lock()
	rows, _, partial := busShown(s, &c.ana)
	sel := busSelected(&c.ana, rows, partial)
	var toks [][]string
	var starts []bool
	proto := c.ana.res.Proto
	for _, p := range rows {
		toks = append(toks, packetToks(p))
		starts = append(starts, true)
	}
	c.amu.Unlock()
	if len(rows) == 0 {
		c.toast("No packets on screen to pick from", 1600*time.Millisecond)
		return
	}
	c.mu.Lock()
	c.ui.pick = pickFrom(toks, starts, sel, proto)
	c.ui.wpick, c.ui.adj2 = true, false
	c.mu.Unlock()
}

// openPickSub is the BUS tab's "From screen": the bytes decoded on screen,
// starting at the first complete message.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) openPickSub() error {
	var res decode.Result
	s := c.snap()
	if s.decProto == framecalc.ProtoOff {
		return errors.New("no decoded bytes on screen: set Protocol first")
	}
	var valid int
	if c.frameFn != nil {
		if f := c.frameCopy(func(f *sample.Frame) bool { return f != nil && f.Codes8Len() > 0 }); f != nil {
			res = framecalc.Decode(f, decodeParamsOf(s))
			valid = framecalc.Valid(f)
			f.Release()
		}
	}
	ps := anaPackets(res, valid)
	if len(ps) == 0 {
		return errors.New("no decoded bytes on screen: set Protocol first")
	}
	var toks [][]string
	var starts []bool
	first := -1
	for i, p := range ps {
		toks = append(toks, packetToks(p))
		starts = append(starts, p.Complete || i > 0)
		if first < 0 && p.Complete {
			first = i
		}
	}
	c.mu.Lock()
	c.ui.edit = false
	c.ui.pick = pickFrom(toks, starts, max(first, 0), res.Proto)
	c.ui.sub = subPick
	c.mu.Unlock()
	return nil
}

// ---- the eye ----

// eyeConfig is what the eye folds: the data line and the decoder's bit
// time, or why there is no eye. measured is a bit time measured on this
// capture (the SPI or I2C clock), which differs from capture to capture in
// its last digits.
// TRLC-LINKS: REQ-DSO-215
func eyeConfig(s *sv, a *anaState) (ch int, bit float64, measured bool, why string) {
	ch, bit, why = eyeConfigOf(s, a)
	return ch, bit, s.decProto == framecalc.ProtoSPI || s.decProto == framecalc.ProtoI2C, why
}

// eyeConfigOf is eyeConfig's data line and bit time.
// TRLC-LINKS: REQ-DSO-215
func eyeConfigOf(s *sv, a *anaState) (ch int, bit float64, why string) {
	if !busDecoding(s) {
		return 0, 0, "No bus decoded: show Packets (" + viewWay(wsview.Bus, labelPackets) + "), then push Adjust to find it"
	}
	res := a.res
	if !res.OK {
		return 0, 0, res.Error
	}
	proto, baud, chA, chB := s.decProto, s.decBaud, s.decChA, s.decChB
	switch {
	case proto == framecalc.ProtoUART || rateProto(proto) || baudProto(proto) || proto == framecalc.ProtoDMX || proto == framecalc.ProtoMIDI:
		ch = chA
		if baud > 0 {
			bit = 1 / float64(baud)
		}
	case proto == framecalc.ProtoSPI || proto == framecalc.ProtoI2C:
		ch = chB
		bit = res.SPB * a.g.sampleS
		if !s.captured[s.chOf(chA)] {
			return 0, 0, fmt.Sprintf("The clock channel C%d is off", chA+1)
		}
	default:
		return 0, 0, "No bit period for " + protoName(proto)
	}
	if !(bit > 0) {
		return 0, 0, "No bit period yet"
	}
	if !s.captured[s.chOf(ch)] {
		return 0, 0, fmt.Sprintf("The data channel C%d is off", ch+1)
	}
	return s.chOf(ch), bit, ""
}

// eyeWhyText explains a capture the eye could not fold.
// TRLC-LINKS: REQ-DSO-215
func eyeWhyText(err string, ch int) string {
	switch err {
	case analysis.EyeNoRecord:
		return "No samples to fold"
	case analysis.EyeNoSwing:
		return fmt.Sprintf("No edges on C%d: is the bus idle?", ch+1)
	case analysis.EyeNoBitGrid:
		return "The edges do not fall on one bit period"
	case analysis.EyeTooFewSamples:
		return "Too few samples per bit: turn S/DIV clockwise or push Zoom"
	case analysis.EyeShortRecord:
		return "Under 2 UI on screen: turn S/DIV counter-clockwise"
	case analysis.EyeUIInconsistent:
		return "The bit period changed: press F2, then F5 to clear the eye"
	case analysis.EyeNoLock:
		return "No bit grid fits the bursts yet"
	}
	return "Folding the bit stream..."
}

// eyeK is what the folded eye depends on, compared as a value (floats by
// their bits).
type eyeK struct {
	ch, proto, cpl, chZoom, zoom, acq                         int
	bit, vdiv, rng, offV, probe, sampleS, zoomOff, tdiv, tpos uint64
	inv, set                                                  bool // set: false before the first
}

// eyeKeyOf is the eye's dependencies now, bit its bit time (0: measured).
// TRLC-LINKS: REQ-DSO-215
func eyeKeyOf(s *sv, f *sample.Frame, ch int, bit float64) eyeK {
	b := math.Float64bits
	return eyeK{
		ch: ch, proto: s.decProto, cpl: s.cpl[ch], chZoom: s.vert[ch].zoom, zoom: s.zoom, acq: s.st.AcqMode,
		bit: b(bit), vdiv: b(s.vert[ch].vdiv), rng: b(s.vert[ch].rng), offV: b(s.offV[ch]), probe: b(s.probe[ch]),
		sampleS: b(f.SampleS), zoomOff: b(s.zoomOff), tdiv: b(s.st.TdivS), tpos: b(s.st.TrigPosFrac), inv: s.inv[ch], set: true,
	}
}

// eyeFrame folds the screen's data line into the eye: decimated to about
// eyeFeedSPU samples per UI and at most eyeMaxFed samples a capture. It folds
// full-rate raw frames only (Frame.FullRate), and leases them as the web's eye
// does: the live envelope, a decimated record or a filtered acquisition
// between them would fold another picture (a 200us/div envelope has 17.6
// samples per 115200 Bd UI, the raw record 4340) and start the eye over on
// each change. Any other frame leaves the eye as it is: it holds what it
// folded.
// TRLC-LINKS: REQ-DSO-215
func (c *Controller) eyeFrame(a *anaState, s *sv, f *sample.Frame) {
	if f.Content != sample.RawFullRate {
		// Not even its decode counts: the bit time of an envelope too coarse to
		// decode would take the eye away.
		switch {
		case !busDecoding(s):
			_, _, _, a.eyeWhy = eyeConfig(s, a)
			a.eyeOK = false
		case !a.eyeOK && (a.eyeFed == (frameKey{}) || a.eyeRes.LastErr == ""): // nothing folded since the eye started
			c.leaseEyeRaw()
			a.eyeWhy = c.eyeWaitWhy(s)
		default:
			c.leaseEyeRaw()
		}
		return
	}
	ch, bit, measured, why := eyeConfig(s, a)
	if why != "" {
		a.eyeWhy, a.eyeOK = why, false
		return
	}
	c.leaseEyeRaw()
	// A clock period measured on each capture is no setting: the eye's own
	// check (the period within 2 % of the folded one) keeps it, and a bus
	// whose rate really changed restarts it below.
	keyBit := bit
	if measured {
		keyBit = 0
	}
	key := eyeKeyOf(s, f, ch, keyBit)
	if a.eye == nil {
		a.eye = anaNewEye(eyeCols, eyeRows(c.screenH()))
	}
	if key != a.eyeKey || a.eyeOff >= eyeRestartOff { // any change to the picture starts the eye over
		a.eye.Reset()
		a.eyeKey, a.eyeRes, a.eyeOK, a.eyeFed, a.eyeOff = key, EyeResult{}, false, frameKey{}, 0
	}
	a.eyeCh = ch
	if staleFrame(s, f) {
		return // folded at the scale and the trigger before
	}
	if seen(&a.eyeFed, keyOf(f)) {
		return // folded already
	}
	left, win := windowOf(a.g, s)
	stride := max(1, int(bit/f.SampleS/eyeFeedSPU))
	n := win / stride
	lo := int(math.Floor(left))
	if n > eyeMaxFed {
		lo += (n - eyeMaxFed) * stride / 2
		n = eyeMaxFed
	}
	codes := displayCodes(a, f, s, ch, lo, n, stride)
	before := a.eyeRes.Records
	a.eye.Feed(codes, f.SampleS*float64(stride), bit)
	r := a.eye.Result()
	// Result's grid is the eye's buffer: the view keeps a copy of its own,
	// new only when a capture was folded.
	if r.Records != before || a.eyeRes.Grid == nil {
		r.Grid = append([]uint32(nil), r.Grid...)
	} else {
		r.Grid = a.eyeRes.Grid
	}
	switch {
	case r.Records != before:
		a.eyeOff = 0
	case r.LastErr == analysis.EyeUIInconsistent:
		a.eyeOff++
	}
	a.eyeRes = r
	a.eyeOK = r.Records > 0
	a.eyeWhy = ""
	a.eyeAt, a.eyeRecS, a.eyeStride = c.now(), f.SampleS, stride
	if !a.eyeOK {
		a.eyeWhy = eyeWhyText(r.LastErr, ch)
	}
}

// eyeHeldAfter is how long the eye goes without a full-rate capture, while
// running, before it says it is held: a raw 200us/div record takes about 3 s.
const eyeHeldAfter = 6 * time.Second

// The raw lease holders (leaseRaw): each lease is its holder's own.
const (
	rawForEye      = "eye"
	rawForSearch   = "bus search"
	rawForSuperres = "super-res"
	rawForBus      = "bus decode"
)

// busRawFrames trades the frame rate for the decode in BUS: a live view too
// coarse for the bus - an envelope (framecalc.Unresolved) or a roll view
// with too few samples a bit (a 115200 Bd UART at 10ms/div) - leases records
// sampled finely enough for the bus's settings (no envelope, no roll),
// renewed by each frame while they stay. Records sampled at a quarter to an
// eighth of the bus's shortest feature, as its last decode measured it,
// keep the frames as fast as they can be (the UART at 10ms/div: a quarter
// of the full rate's words); the full rate where that is unknown or too
// coarse. A change of the
// settings ends the lease, so their own live view is tried first; a
// full-rate record too coarse as well ends it for those settings, and the
// faster timebase is hinted.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) busRawFrames(a *anaState, s *sv, f *sample.Frame) {
	key, bus := busListKey(s), busFeatureKey(s)
	// The bus's feature as a decode measures it on a frame that resolves it
	// (readableFeature samples, as an envelope holds the feature on one), the
	// shortest measured for these settings: an alias is slower than the bus,
	// never faster - a coarse envelope's decode of a 10 MHz SPI bus held 'OK'
	// a feature microseconds long, and BUS sampled its records 4 us apart.
	resolved := decode.FeatureSamples(a.res)
	if f.Content == sample.PeakPairs {
		resolved = decode.EnvelopeFeatureSamples(a.res) // a Wiegand pulse: its bit interval
	}
	if a.res.OK && f.SampleS > 0 && resolved >= readableFeature {
		if fs := decode.FeatureSamples(a.res) * f.SampleS; fs > 0 && (a.featKey != bus || fs < a.featS) {
			a.featKey, a.featS, a.featEnv = bus, fs, decode.EnvelopeFeatureSamples(a.res)*f.SampleS
		}
	}
	// A clocked bus decoded at a clock over twice as slow as its measured one
	// read an alias: a 10 MHz SPI bus's record at 1ms/div (32 ns, a
	// clock of 3.1 samples, filtered) "decoded" at a slower clock. Refused as
	// the decoder refuses a record too coarse, so the lease and the hint
	// follow as for one.
	if aliasedClock(a, bus, f) {
		a.res = decode.Result{Proto: a.res.Proto, Error: fmt.Sprintf("%.1f cols/clock; too few samples/bit", 2*a.featS/f.SampleS)}
	}
	a.busReads = ""
	if staleFrame(s, f) {
		// Captured at the time per division before: it says nothing of the
		// view set now. Judged, a 500 us/div envelope still in the pipeline
		// as BUS opened, a setup came back or the scope started leased whole
		// records at 50 us/div, where the live view decodes.
		if a.rawKey != key {
			a.rawKey = ""
			c.endBusRaw()
		}
		return
	}
	live := f.Content == sample.PeakPairs || s.st.Roll // a view the engine reads coarser than its record
	// Records sampled at a quarter of the feature, where the capture can
	// decimate that finely (busFinestDecimated); else the full rate.
	want := 0.0
	if a.featKey == bus && a.rawFull != key && a.featS/busSamplesPerFeature >= busFinestDecimated {
		want = a.featS / busSamplesPerFeature
	}
	// A sampled record judges the sampling it came with (one read under the
	// lease before can still arrive): one decimated past the timebase's own
	// record (the sampled lease's) too coarse asks for that record, the
	// timebase's own record too coarse ends the lease for these settings.
	_, decim := c.hw.Record(s.st.TdivS)
	own := uint32(1) << decim
	before := [3]string{a.rawKey, a.rawFull, a.rawNo}
	defer func() {
		// BUS's lease decisions in the log, as they change
		if now := [3]string{a.rawKey, a.rawFull, a.rawNo}; now != before {
			c.logf("panel: bus lease: sampled %v full-rate %v refused %v (frame %s a sample, decimation %d, live %v: %s) key %q was %q",
				a.rawKey == key, a.rawFull == key, a.rawNo == key, si(f.SampleS, "s"), uint32(f.AcqDecim), live, a.res.Error, key, before[0]) //nolint:gosec // G115: AcqDecim holds the fabric's 32-bit decimation word
		}
	}()
	switch {
	case a.rawNo == key:
		a.rawKey = ""
	case live && (framecalc.Unresolved(a.res) || tooFewSamples(a.res) || coarseFor(a, bus, f)):
		a.leaseBegun(key, f.SampleS, c.now())
		a.res.Error = decode.Names[a.res.Proto] + ": the live view is too coarse - reading sampled records (slower frames)"
	case !live && a.rawKey == key && tooFewSamples(a.res) && uint32(f.AcqDecim) > own: //nolint:gosec // G115: AcqDecim holds the fabric's 32-bit decimation word
		a.rawFull, want = key, 0 // sampled too coarsely: the full rate
	case !live && a.rawKey == key && tooFewSamples(a.res):
		a.rawKey, a.rawNo = "", key
	case a.rawKey != key, !live && a.leaseRetry(f, c.now()):
		a.rawKey = "" // other settings, or the live view is tried again
	}
	if live && a.res.OK {
		a.rawWait = 0
	}
	if a.rawKey == "" || !s.st.Running {
		c.endBusRaw()
		return
	}
	a.busReads = choose(!live && uint32(f.AcqDecim) > own, "sampled records", "full records") //nolint:gosec // G115: AcqDecim holds the fabric's 32-bit decimation word
	// The full rate where the timebase cannot record it is its own record,
	// asked for as sampled records: a raw lease read it whole and bucketed
	// (a 10 MHz SPI bus at 1ms/div: an envelope of 388k words every 17 s,
	// never judged), sampled records come as samples and are.
	if sampleS, decim := c.hw.Record(s.st.TdivS); want == 0 && decim != 0 {
		want = sampleS
	}
	c.holdBusLease(want)
}

// staleFrame reports a frame captured before the last change of a running
// scope's settings: one still in the pipeline as they changed. It is shown,
// but nothing that starts over with the settings - the packet list, the
// bus's lease, the eye, the statistics, the repeat verdict, a master, a mask
// being built - takes it for a capture of theirs. An engine or a frame that
// states no generation is judged by its time per division, and one that does
// not say that either is the setting's.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-215, REQ-DSO-217, REQ-DSO-218
func staleFrame(s *sv, f *sample.Frame) bool { return staleIn(&s.st, f) }

// staleIn is staleFrame in the engine's snapshot st.
// TRLC-LINKS: REQ-DSO-214
func staleIn(st *instrument.Stats, f *sample.Frame) bool {
	if f.Status.Unsettled {
		return true
	}
	if st.CaptureGen > 0 && f.CaptureGen > 0 {
		return st.Running && otherCapture(st, f)
	}
	return otherTdiv(st, f)
}

// otherCapture reports a frame of other settings than the ones set, stopped
// or not, or one made while the input settled after them; one that states none
// is not judged.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-018
func otherCapture(st *instrument.Stats, f *sample.Frame) bool {
	return f.Status.Unsettled || st.CaptureGen > 0 && f.CaptureGen > 0 && f.CaptureGen != st.CaptureGen
}

// otherTdiv reports a frame at another time per division than the one set.
// TRLC-LINKS: REQ-DSO-214
func otherTdiv(st *instrument.Stats, f *sample.Frame) bool {
	at := f.Snapshot.TdivS
	return at > 0 && st.TdivS > 0 && math.Abs(at-st.TdivS) > 1e-3*st.TdivS
}

// A lease is proved again by the live view after leaseRetryFirst, then half as
// often each time it still is too coarse, at the least every leaseRetryMax.
const (
	leaseRetryFirst = 2 * time.Second
	leaseRetryMax   = time.Minute
)

// leaseBegun notes the live view, a point every pointS, too coarse for the
// bus at settings key.
// TRLC-LINKS: REQ-DSO-214
func (a *anaState) leaseBegun(key string, pointS float64, now time.Time) {
	if key != a.rawJudged {
		a.rawJudged, a.rawWait = key, 0
	}
	if a.rawKey != key {
		a.rawAt, a.rawWait = now, min(max(2*a.rawWait, leaseRetryFirst), leaseRetryMax)
	}
	a.rawKey, a.rawPointS = key, pointS
}

// leaseRetry reports a lease whose reason may be gone: due to be proved by
// the live view again, unless this sampled frame's own decode measures a bus
// the live view's points cannot resolve (then the live view would only blink
// the packets away).
// TRLC-LINKS: REQ-DSO-214
func (a *anaState) leaseRetry(f *sample.Frame, now time.Time) bool {
	if now.Sub(a.rawAt) < a.rawWait {
		return false
	}
	feature := decode.EnvelopeFeatureSamples(a.res) * f.SampleS
	return !a.res.OK || !(feature > 0) || feature >= readableFeature*a.rawPointS
}

// aliasedClock reports a clocked bus's decode (I2C, SPI: their decoders
// take the clock from the record) whose clock is over twice as slow as the
// shortest this bus's settings measured: the record aliases it.
// TRLC-LINKS: REQ-DSO-214
func aliasedClock(a *anaState, bus string, f *sample.Frame) bool {
	return a.res.OK && (a.res.Proto == "spi" || a.res.Proto == "i2c") && a.featKey == bus && a.featS > 0 && f.SampleS > 0 &&
		decode.FeatureSamples(a.res)*f.SampleS > 2*a.featS
}

// busFinestDecimated is the finest decimated sample, in seconds (/16 of the
// 2 ns full rate): finer wants take the full rate.
const busFinestDecimated = 32e-9

// busSamplesPerFeature is the samples a bus decode's sampled records take
// over the bus's shortest feature at the least (the decimation steps by two:
// up to twice as many): its decoders want three a bit, and the decimation
// filters the edges.
const busSamplesPerFeature = 4

// busFeatureKey is what a bus's measured feature belongs to: the protocol,
// its rate and lines.
// TRLC-LINKS: REQ-DSO-214
func busFeatureKey(s *sv) string {
	var buf [internMax]byte
	return intern(appendInts(buf[:0], s.decProto, s.decBaud, s.decChA, s.decChB, b2ic(s.decCPOL), b2ic(s.decCPHA)))
}

// holdBusLease renews BUS's lease for its decode: records sampled every
// sampleS at the coarsest (engine LeaseBusSamples), or full-rate ones
// (sampleS 0, LeaseRawFor), ending the other. AUTO reads its own records: a
// deep one still decoding as AUTO was pressed leased ten seconds more of
// them, and every look of the sweep and the search read a record of
// hundreds of thousands of samples (12 s for an AUTO of 5).
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func (c *Controller) holdBusLease(sampleS float64) {
	c.busLeaseMu.Lock()
	defer c.busLeaseMu.Unlock()
	if c.AutosetBusy() {
		c.endBusLeases()
		return
	}
	e, ok := c.eng.(busSampleLeaser)
	if sampleS > 0 && ok {
		if c.busRawHeld.Swap(false) {
			c.leaseRaw(rawForBus, 0)
		}
		c.busSampHeld.Store(true)
		e.LeaseBusSamples(sampleS, 10*time.Second)
		return
	}
	if ok && c.busSampHeld.Swap(false) {
		e.LeaseBusSamples(0, 0)
	}
	c.busRawHeld.Store(true)
	c.leaseRaw(rawForBus, 10*time.Second)
}

// coarseFor reports a live frame that did not decode and whose points are
// too far apart for the bus as its last decode measured it (under
// coarseFeature points in its shortest feature as an envelope holds it,
// featEnv), whatever the decoder said: a SENT frame at 2ms/div read "no
// SENT frame", not its resolution.
// TRLC-LINKS: REQ-DSO-214
func coarseFor(a *anaState, bus string, f *sample.Frame) bool {
	return !a.res.OK && a.featKey == bus && a.featEnv > 0 && f.SampleS > 0 && a.featEnv/f.SampleS < coarseFeature
}

// coarseFeature is the points of a live envelope in the bus's shortest
// feature under which a decode that fails reads sampled records instead:
// twice readableFeature, as the decoders that check their pulses' widths
// fail on a bucket's misplaced edges well over it (Sony SIRC at 20ms/div,
// 5.6 points a 600 us unit, decoded 5 frames in 8; PJON at 1ms/div).
const coarseFeature = 2 * readableFeature

// tooFewSamples reports a decode refused for too few samples a bit: the
// line codes' "n samples/bit; need >= m", the clocked buses' (I2C, SPI) "n
// cols/clock; too few samples/bit" - unrecognised, a 10 MHz SPI bus at
// 1ms/div read records too coarse for it on and on.
// TRLC-LINKS: REQ-DSO-214
func tooFewSamples(res decode.Result) bool {
	return !res.OK && (strings.Contains(res.Error, "samples/bit; need") || strings.Contains(res.Error, "too few samples/bit"))
}

// endBusRaw ends BUS's leases for the decode (busRawFrames): BUS left,
// decode off, or the bus's settings changed.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) endBusRaw() {
	c.busLeaseMu.Lock()
	defer c.busLeaseMu.Unlock()
	c.endBusLeases()
}

// endBusLeases is endBusRaw (c.busLeaseMu held).
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) endBusLeases() {
	if c.busRawHeld.Swap(false) {
		c.leaseRaw(rawForBus, 0)
	}
	if c.busSampHeld.Swap(false) {
		if e, ok := c.eng.(busSampleLeaser); ok {
			e.LeaseBusSamples(0, 0)
		}
	}
}

// leaseRaw asks the engine for full-rate raw live frames for d from now as
// holder, or ends holder's lease (d <= 0): ending the last abandons a raw
// read nobody wants any more (engine LeaseRawFor). An engine without named
// leases has the shared one.
// TRLC-LINKS: REQ-DSO-215, REQ-DSO-214
func (c *Controller) leaseRaw(holder string, d time.Duration) {
	if e, ok := c.eng.(interface{ LeaseRawFor(string, time.Duration) }); ok {
		e.LeaseRawFor(holder, d)
	} else if e, ok := c.eng.(interface{ LeaseDecodeView(time.Duration) }); ok {
		e.LeaseDecodeView(d)
	}
}

// leaseEyeRaw asks the engine for full-rate raw live frames for the eye while
// BUS shows it. It is renewed by each capture and each redraw of the eye: a
// deep raw record (3 s at 200us/div) outlasts a lease renewed per capture.
// TRLC-LINKS: REQ-DSO-215
func (c *Controller) leaseEyeRaw() {
	c.mu.Lock()
	on := c.ui.ws == wsview.Bus && c.ui.busEye && !c.autosetBusy // a frame analysed as the eye closed, or as AUTO began, renews nothing
	c.mu.Unlock()
	if !on {
		return
	}
	c.eyeLeased.Store(true)
	c.leaseRaw(rawForEye, 3*time.Second)
}

// endEyeRaw ends the eye's raw lease when the eye is left (F2 back to the
// packets, another workspace, a recalled setup): the raw read in flight for
// it is abandoned and the live capture resumes at once, as the packets want.
// TRLC-LINKS: REQ-DSO-215
func (c *Controller) endEyeRaw() {
	if c.eyeLeased.Swap(false) {
		c.leaseRaw(rawForEye, 0)
	}
}

// eyeWaitWhy is why the eye has no full-rate capture to fold: the timebase
// records decimated, the acquisition filters, or the next raw frame is on
// its way.
// TRLC-LINKS: REQ-DSO-215
func (c *Controller) eyeWaitWhy(s *sv) string {
	if fix := c.eyeRawFix(s); fix != "" {
		return "The eye folds full-rate captures: " + fix
	}
	return "Waiting for a full-rate capture..."
}

// eyeRawFix is the setting that keeps full-rate captures from the eye, as
// what to set ("" when none does).
// TRLC-LINKS: REQ-DSO-215
func (c *Controller) eyeRawFix(s *sv) string {
	switch s.st.AcqMode {
	case engine.AcqAverage, engine.AcqEres, engine.AcqPrecision:
		return "set ACQ to Normal"
	}
	if full := c.fullRateTdiv(); full > 0 && s.st.TdivS > full*1.001 {
		return "S/DIV " + si(full, "s") + " or faster"
	}
	return ""
}

// displayCodes is n samples of a channel from lo, every stride-th, as the
// LCD draws them at the scale of now (placed): the display coupling, the invert and the 2 and 5 mV
// detents' magnification (Q8.8 where the frame carries it). They are in a's
// room, good until the next capture.
// TRLC-LINKS: REQ-DSO-215
func displayCodes(a *anaState, f *sample.Frame, s *sv, ch, lo, n, stride int) []float64 {
	valid := framecalc.Valid(f)
	if len(f.Codes8(ch)) < valid || n <= 0 {
		return nil
	}
	sig := framecalc.Channel(f, ch, valid)
	cpl := s.cpl[ch]
	if cpl != dsp.CoupleDC {
		sig = dsp.CoupleDisplayInto(&a.couple, sig, cpl)
	}
	q := f.Precision(ch)
	fine := cpl == dsp.CoupleDC && len(q) >= valid
	z, up := placed(f, s, ch)
	cpd := s.cpdOf(ch) // as dispVoltsPerCode reads them
	z, up = z*cpd, up*cpd
	if s.inv[ch] {
		up = -up
	}
	out := slices.Grow(a.eyeIn[:0], n)
	for k := range n {
		i := lo + k*stride
		if i < 0 || i >= valid {
			continue
		}
		v := float64(sig[i])
		if fine {
			v = float64(q[i]) / 256
		}
		if s.inv[ch] {
			v = 255 - v
		}
		out = append(out, 128+(v-128)*z+up)
	}
	a.eyeIn = out
	return out
}

// dispVoltsPerCode is a channel's volts per displayed code at the tip.
// TRLC-LINKS: REQ-DSO-215
func dispVoltsPerCode(s *sv, ch int) float64 {
	ch = s.chOf(ch)
	return s.vert[ch].vdiv / s.cpdOf(ch) * s.probe[ch]
}

// eyeVolts are the volts of displayed code th on channel ch (displayCodes), as
// a voltage cursor there reads them: coupled, inverted or neither.
// TRLC-LINKS: REQ-DSO-215, REQ-DSO-217
func eyeVolts(s *sv, ch int, th float64) float64 {
	return cursorVoltAt(s, (4-(th-128)/s.cpdOf(ch))/8, ch)
}

// eyeClear is the Adjust push in the eye: start over, folding again from
// the next capture with the sample point at the eye's centre and the
// threshold on the crossing.
// TRLC-LINKS: REQ-DSO-215
func (c *Controller) eyeClear() {
	c.amu.Lock()
	if c.ana.eye != nil {
		c.ana.eye.Reset()
	}
	c.ana.eyeRes, c.ana.eyeOK, c.ana.eyeFed = EyeResult{}, false, frameKey{}
	c.amu.Unlock()
	c.mu.Lock()
	c.ui.eyeX, c.ui.eyeThSet = 0, false
	c.mu.Unlock()
	c.toast("Eye cleared: folding again; sample point centred, threshold on the crossing", 1600*time.Millisecond)
}

// eyeThreshold is the threshold cursor in displayed codes: set by Adjust,
// else the crossing level, else mid-swing.
// TRLC-LINKS: REQ-DSO-215
func eyeThreshold(u *uiState, r EyeResult) float64 {
	if u.eyeThSet {
		return u.eyeTh
	}
	if !(r.Hi > r.Lo) {
		return 128
	}
	if !math.IsNaN(r.Crossing) {
		return r.Lo + r.Crossing*(r.Hi-r.Lo)
	}
	return (r.Lo + r.Hi) / 2
}

// eyeRowOf is the grid row of a code (row 0 = the top of the window).
// TRLC-LINKS: REQ-DSO-215
func eyeRowOf(r EyeResult, code float64) int {
	return clampInt(int((eyeCodeHi-code)/(eyeCodeHi-eyeCodeLo)*float64(r.Rows)), 0, max(r.Rows-1, 0))
}

// eyeColOf is the grid column of a time in UI from the window's left edge.
// TRLC-LINKS: REQ-DSO-215
func eyeColOf(r EyeResult, ui float64) int {
	return clampInt(int(math.Round(ui/2*float64(r.Cols))), 0, max(r.Cols-1, 0))
}

// busPair is the two channels a bus search reads, in channel order: the
// search is a two-line one (decode.Autodetect). C1 and C2 on a two-channel
// scope; on more, the two channels switched on whose lines cross their
// mid-level most often (an idle or switched-off channel least), so a bus
// on C3 and C4 is found beside idle C1 and C2.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) busPair(f *sample.Frame) [2]int {
	if c.nch <= 2 || f == nil || f.Len() <= 0 {
		return [2]int{0, 1}
	}
	n := f.Len()
	type line struct{ ch, edges int }
	var lines []line
	for ch := range c.nch {
		if codes := f.Codes8(ch); len(codes) >= n {
			lines = append(lines, line{ch, lineEdges(codes[:n])})
		}
	}
	if len(lines) < 2 {
		if len(lines) == 1 && lines[0].ch > 0 {
			return [2]int{0, lines[0].ch}
		}
		return [2]int{0, 1}
	}
	slices.SortStableFunc(lines, func(a, b line) int { return b.edges - a.edges })
	return [2]int{min(lines[0].ch, lines[1].ch), max(lines[0].ch, lines[1].ch)}
}

// lineEdges counts the crossings of a line's mid-level with a hysteresis of
// a quarter of its swing; 0 for a line that swings less than a signal does
// (smallSwingSeen).
// TRLC-LINKS: REQ-DSO-214
func lineEdges(codes []uint8) int {
	var h [256]int
	for _, v := range codes {
		h[v]++
	}
	// the rails from the outer 0.2 %: a line busy a few percent of the
	// time (a caliper's frames, 2 ms in 30) keeps its other level on under
	// 2 % of the samples
	lo, hi := codePercentile(&h, len(codes), 0.002), codePercentile(&h, len(codes), 0.998)
	if hi-lo < smallSwingSeen {
		return 0
	}
	q := (hi - lo) / 4
	low, high := lo+q, hi-q
	edges, state := 0, int(codes[0]) > (lo+hi)/2
	for _, v := range codes {
		switch {
		case !state && int(v) >= high:
			state, edges = true, edges+1
		case state && int(v) <= low:
			state, edges = false, edges+1
		}
	}
	return edges
}
