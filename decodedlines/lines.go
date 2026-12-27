// Package decodedlines builds the decoded-stream hexdump transcript from
// decoded events (ADR-PANEL-DECODED-STREAM, ADR-STREAM-LINES-IN-WORKER). A
// scope's isolated acquisition worker can build it from the events it drains
// and the UI process append the finished lines, so both use this one
// implementation.
// ENGMODEL-OWNER-UNIT: FU-DSO-DECODEDLINES
package decodedlines

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/bits"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Line is one hexdump line: up to sixteen units of one frame.
type Line struct {
	Sample uint64 // first unit's sample ordinal
	Vals   [16]uint32
	N      uint8
	Errs   uint16 // slot is a decode error, not a unit
	Naks   uint16 // I2C: the byte was not acknowledged
	Note   string // I2C address, USB PID, loss
}

// Counters are the transcript's running totals.
type Counters struct {
	Events, Units, Lost, Errors uint64
	Ends                        uint64 // frames that ended well
	Health
}

// Health is how a reader kept up with the source's queue.
type Health struct {
	FifoHigh uint32        // the most events one look found waiting
	Gap      time.Duration // the longest time between two looks
	Bursts   uint32        // the losses, those within lossBurst of each other as one
	Last     [LossBursts]LossBurst
}

// LossBurst is events lost close together: when the first was, from the
// stream's first event on, and how many.
type LossBurst struct {
	At   time.Duration
	Lost uint64
}

// LossBursts is how many of the newest bursts Health keeps, the oldest first.
const LossBursts = 8

// lossBurst is how near a loss follows another to be of its burst.
const lossBurst = time.Second

// lose counts n events lost at, from the stream's first event on.
// TRLC-LINKS: REQ-DSO-018
func (h *Health) lose(at time.Duration, n uint64) {
	held := min(h.Bursts, LossBursts)
	if held > 0 && at-h.Last[held-1].At < lossBurst {
		h.Last[held-1].Lost += n
		return
	}
	h.Bursts++
	if held == LossBursts {
		copy(h.Last[:], h.Last[1:])
		held--
	}
	h.Last[held] = LossBurst{At: at, Lost: n}
}

// Look notes a look at the source's queue that found n events, gap after the
// look before it.
// TRLC-LINKS: REQ-DSO-018
func (h *Health) Look(n int, gap time.Duration) {
	h.FifoHigh = max(h.FifoHigh, uint32(max(n, 0))) //nolint:gosec // a queue's length, a few thousand
	h.Gap = max(h.Gap, gap)
}

// Checked is what the errors were found among, and its name: the frames seen
// of a bus whose check closes a frame (SENT, CAN, USB, FlexRay), else the
// units seen, good and bad.
// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) Checked() (uint64, string) {
	switch t.proto {
	case 5, 6, 9, 10:
		return t.Ends + t.Errors, "frames"
	case 7, 8:
		return t.Units + t.Errors, "words"
	}
	return t.Units + t.Errors, "units"
}

// StreamMode is how a stream runs as its source says it (mode), once lost
// events are missing from it: no longer gap-free.
// TRLC-LINKS: REQ-DSO-018
func StreamMode(mode string, lost uint64) string {
	if rest, ok := strings.CutPrefix(mode, "gap-free"); ok && lost > 0 {
		return "with gaps" + rest
	}
	return mode
}

// Transcript is the line history, oldest dropped first, with absolute line
// indices that survive the ring's wrap.
type Transcript struct {
	proto              int
	perLine, hexDigits int
	ascii              bool
	capacity           int
	lines              []Line // ring once full
	head               int    // ring start
	dropped            int    // lines overwritten: the first absolute index held
	cur                Line
	first              uint64
	haveFirst          bool
	Counters
	trig, recFirst, recLast uint64
	marked                  bool
	triggerHint             bool // a trigger or retained-record event arrived
	// Cut counts errors within the record's history at the stream's start,
	// before the FPGA's trigger is live (Add).
	Cut       uint64
	lineUnits int64  // units pushed into lines, from rateFrom on: past 2^31 in hours of a fast bus
	rateFrom  uint64 // where Rate counts from: first, or the line after missed ones
}

// New makes a transcript for a serial-registry protocol holding capacity
// lines.
// TRLC-LINKS: REQ-DSO-018
func New(proto, capacity int) *Transcript {
	t := &Transcript{capacity: max(capacity, 1)}
	t.lines = make([]Line, 0, t.capacity) // allocated once: growth would copy megabytes mid-stream
	t.Reset(proto)
	return t
}

// Reset empties the transcript for a new stream of proto, keeping its
// storage: the worker reuses one transcript and allocates nothing while
// streaming.
// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) Reset(proto int) {
	lines, capacity := t.lines[:0], t.capacity
	*t = Transcript{proto: proto, perLine: 16, hexDigits: 2, ascii: true, capacity: capacity, lines: lines}
	switch proto {
	case 5: // SENT nibbles
		t.hexDigits, t.ascii = 1, false
	case 7: // MIL-1553 words
		t.perLine, t.hexDigits, t.ascii = 8, 4, false
	case 8: // ARINC 429 words
		t.perLine, t.hexDigits, t.ascii = 4, 8, false
	case 29, 30: // MDIO registers, Wiegand fields: 16 bits
		t.perLine, t.hexDigits, t.ascii = 8, 4, false
	case 26: // S/PDIF samples: 24 bits
		t.perLine, t.hexDigits, t.ascii = 4, 6, false
	case 28, 49: // SWD data words, cJTAG scans: 32 bits
		t.perLine, t.hexDigits, t.ascii = 4, 8, false
	case 52: // IR multi addresses and commands: 16 bits
		t.perLine, t.hexDigits, t.ascii = 8, 4, false
	case 31, 32, 35: // an encoder's or a stepper's steps (their direction), Oregon nibbles
		t.hexDigits, t.ascii = 1, false
	}
}

// HistorySamples is a stream record's history in samples: the FPGA's decoded
// streams (the FPGA's events: the first ten protocols and MIDI) record half
// of the full-rate record, 262144 words of two samples, before their trigger
// can fire (engine decodedStreamConfig, the web's decoded capture).
const HistorySamples = 524288

// startNotes are the start-of-frame names a software-decoded stream's
// EventStart carries (its Value indexes them, 0 none): the decoders' "sof"
// texts.
var startNotes = []string{
	"", "LDR", "REP", "SIRC", "RC5", "RC6", "RST", "START", "SOF", "BRK", "B", "SOP", "SOP'",
	"SOP\"", "SOP'D", "SOP\"D", "HRST", "CRST", "MATSUSH", "KASEIKYO", "SAMSUNG", "DENON", "SAMSG32", "JVC", "NEC16", "NEC42",
}

// canNote names a CAN frame's identity (the end event's value): its
// identifier in hex, X before an extended one, " FD" after an FD frame's,
// " RTR" after a remote frame's.
// TRLC-LINKS: REQ-DSO-018
func canNote(v uint32) string {
	n := strconv.FormatUint(uint64(v&0x1fffffff), 16)
	if v&(1<<29) != 0 {
		n = "X" + n
	}
	if v&(1<<30) != 0 {
		n += " FD"
	}
	if v&(1<<31) != 0 {
		n += " RTR"
	}
	return strings.ToUpper(n)
}

// StartNoteCode is the EventStart Value naming a start of frame text (0 for
// none, or one the transcript does not name).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func StartNoteCode(text string) uint32 {
	for i, s := range startNotes {
		if i > 0 && s == text {
			return uint32(i)
		}
	}
	return 0
}

// StartNoteCodeBytes is StartNoteCode of a text as bytes (a web page's
// posted frames), without making a string of it.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func StartNoteCodeBytes(text []byte) uint32 {
	for i, s := range startNotes {
		if i > 0 && s == string(text) {
			return uint32(i)
		}
	}
	return 0
}

// Count is the lines held; Base the absolute index of the oldest; Next the
// index the next line will get.
// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) Count() int { return len(t.lines) }

// Base is the absolute index of the oldest line held.
// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) Base() int { return t.dropped }

// Next is the absolute index the next completed line will get.
// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) Next() int { return t.dropped + len(t.lines) }

// At is the line at position i from the oldest held (0 <= i < Count).
// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) At(i int) *Line { return &t.lines[(t.head+i)%len(t.lines)] }

// TakeTriggerHint reports and clears a trigger or retained-record event.
// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) TakeTriggerHint() bool {
	h := t.triggerHint
	t.triggerHint = false
	return h
}

// Add folds decoded events into lines.
// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) Add(events []Event) {
	for _, e := range events {
		t.Events++
		if e.Kind == EventLoss && e.Sample == 0 && t.haveFirst { // its place is not known: after what is here
			e.Sample = t.first
			if n := len(t.lines); n > 0 {
				e.Sample = max(e.Sample, t.At(n-1).Sample)
			}
		}
		if e.Kind != EventLoss || e.Sample != 0 {
			t.begin(e.Sample)
		}
		switch e.Kind {
		case EventStart:
			t.Flush()
			if name, ok := usbPIDs[e.Value&0xff]; t.proto == 9 && ok { // USB: the packet's PID
				t.cur.Sample, t.cur.Note = e.Sample, name
			}
			if t.proto > 10 && e.Value > 0 && int(e.Value) < len(startNotes) { // a software stream's start of frame
				t.cur.Sample, t.cur.Note = e.Sample, startNotes[e.Value]
			}
		case EventData:
			t.Units++
			// I2C DATA metadata rides in Count: bit 0 address byte, bit 1 NACK.
			if t.proto == 2 && e.Count&1 != 0 { // address: a new line, noted
				t.Flush()
				rw := "W"
				if e.Value&1 != 0 {
					rw = "R"
				}
				t.cur.Sample, t.cur.Note = e.Sample, fmt.Sprintf("@%02X%s", (e.Value>>1)&0x7f, rw)
				if e.Count&2 != 0 {
					t.cur.Note += "!"
				}
				continue
			}
			if t.proto == 2 && e.Count&2 != 0 {
				t.cur.Naks |= 1 << t.cur.N
			}
			t.slot(e.Sample, e.Value, false)
		case EventEnd:
			// CAN: the frame's end carries its identity {remote, FD, extended,
			// identifier[28:0]} (can_trigger.v); its line is noted with it, as
			// USB's packet with its PID
			if t.proto == 6 && t.cur.Note == "" {
				t.cur.Note = canNote(e.Value)
				if t.cur.N == 0 {
					t.cur.Sample = e.Sample
				}
			}
			t.Ends++
			t.Flush()
		case EventError:
			if t.proto <= 10 || t.proto == 13 {
				if e.Sample < t.first+HistorySamples {
					// The FPGA's trigger is live only once the record's
					// history is in, so an error before then cannot stop the
					// stream: a receiver started inside a character reads it
					// as an error, and on a busy line re-syncs over a few
					// more before its first good frame. The stream's first
					// event comes after the arm, so its first HistorySamples
					// hold that whole window.
					t.Cut++
					continue
				}
			}
			t.Errors++
			// An error closing a unit-less packet (an I2C address, a USB
			// token) marks its note; a software stream's frame start names
			// the frame, and its errors stay in their slots.
			if t.proto <= 10 && t.cur.N == 0 && t.cur.Note != "" {
				t.cur.Note += "!"
				t.Flush()
				continue
			}
			t.slot(e.Sample, 0, true)
		case EventTrigger, EventRetained:
			t.triggerHint = true
		case EventLoss:
			t.Lost += uint64(e.Count)
			t.lose(time.Duration(max(e.Sample, t.first)-t.first)*2, uint64(e.Count)) //nolint:gosec // 2 ns samples of a stream of hours
			t.Flush()
			t.cur.Sample, t.cur.Note = e.Sample, fmt.Sprintf("LOST %d", e.Count)
			t.Flush()
		}
	}
}

// begin takes sample as the first one of the stream, once: the times count from
// it. A loss already listed whose place was not known stands there.
// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) begin(sample uint64) {
	if t.haveFirst {
		return
	}
	t.first, t.rateFrom, t.haveFirst = sample, sample, true
	for i := range t.lines {
		if t.lines[i].Sample == 0 {
			t.lines[i].Sample = sample
		}
	}
}

// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) slot(sample uint64, v uint32, isErr bool) {
	if t.cur.N == 0 && t.cur.Note == "" {
		t.cur.Sample = sample
	}
	if isErr {
		t.cur.Errs |= 1 << t.cur.N
	}
	t.cur.Vals[t.cur.N] = v
	t.cur.N++
	if int(t.cur.N) >= t.perLine {
		t.Flush()
	}
}

// Flush completes the line being built.
// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) Flush() {
	if t.cur.N == 0 && t.cur.Note == "" {
		return
	}
	t.push(t.cur)
	t.cur = Line{}
}

// Pending reports a line begun and not yet ended (its units, or its note).
// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) Pending() bool { return t.cur.N > 0 || t.cur.Note != "" }

// unitsOf is the good units line l holds, as Units counts them: an I2C line's
// address is one.
// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) unitsOf(l *Line) int64 {
	n := int64(l.N) - int64(bits.OnesCount16(l.Errs))
	if t.proto == 2 && strings.HasPrefix(l.Note, "@") {
		n++
	}
	return n
}

// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) push(l Line) {
	t.lineUnits += t.unitsOf(&l)
	if len(t.lines) < t.capacity {
		t.lines = append(t.lines, l)
	} else {
		t.lines[t.head] = l
		t.head = (t.head + 1) % len(t.lines)
		t.dropped++
	}
}

// Append adds a finished line built elsewhere (the worker) with its absolute
// index; a jump past Next drops the gap as missed lines, whose number it
// returns, and keeps indices aligned with the builder.
// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) Append(index int, l Line) (missed int) {
	if index < t.Next() {
		return 0 // already held
	}
	missed = index - t.Next()
	if len(t.lines) == 0 || index-t.Next() >= t.capacity { // start (again) at index
		t.lines, t.head, t.dropped = t.lines[:0], 0, index
	}
	for t.Next() < index { // keep absolute indices: mark the missed lines
		t.push(Line{Sample: l.Sample, Note: "GAP"})
	}
	if l.N > 0 || l.Sample != 0 { // not a loss whose place is not known
		t.begin(l.Sample)
	}
	if missed > 0 { // the units of those missed are not known
		t.lineUnits, t.rateFrom = 0, l.Sample
	}
	t.push(l)
	return missed
}

// SetCounters replaces the totals with a builder's.
// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) SetCounters(c Counters) { t.Counters = c }

// Mark records the trigger and the retained record's span (sample ordinals).
// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) Mark(trig, first, last uint64) {
	t.trig, t.recFirst, t.recLast, t.marked = trig, first, last, true
}

// TriggerLine is the held position of the last line starting at or before
// the trigger, or -1.
// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) TriggerLine() int {
	if !t.marked || len(t.lines) == 0 || t.At(0).Sample > t.trig {
		return -1
	}
	lo, hi := 0, len(t.lines)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if t.At(mid).Sample <= t.trig {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo
}

// Rate is the units a second of signal time, from the first unit (after lines
// missed: from the next) to the newest line's first unit: wall-clock time since the start misses the
// capture that ran while the stream was being set up, and reads 11.6 k/s on
// a 8.8 k/s UART.
// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) Rate() (float64, bool) {
	if !t.haveFirst || len(t.lines) == 0 {
		return 0, false
	}
	l := t.At(len(t.lines) - 1)
	// The lines' own units, less the newest line's: a builder's counters
	// (SetCounters) also count units decoded ahead of the first line.
	units := t.lineUnits - t.unitsOf(l)
	if l.Sample <= t.rateFrom || units <= 0 {
		return 0, false
	}
	return float64(units) / (float64(l.Sample-t.rateFrom) * 2e-9), true
}

// Header names the columns, matching Format's layout.
// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) Header() string {
	w := t.perLine*(t.hexDigits+1) - 1
	h := fmt.Sprintf("  %11s %-6s %-*s", "t ms", "", w, "hex")
	if t.ascii {
		h += "  text"
	}
	return h
}

// Format renders held line i: markers, time, note, hex units, text. Times
// count from the trigger once there is one, else from the first event.
// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) Format(i int) string {
	l := t.At(i)
	g1, g2 := byte(' '), byte(' ')
	ms := (float64(l.Sample) - float64(t.first)) * 2e-6
	if t.marked {
		if i == t.TriggerLine() {
			g1 = '>'
		}
		if l.Sample >= t.recFirst && l.Sample < t.recLast {
			g2 = '|'
		}
		ms = (float64(l.Sample) - float64(t.trig)) * 2e-6
	}
	// Built in one buffer, without fmt: the stream view formats every line
	// it shows each frame.
	w := t.perLine*(t.hexDigits+1) - 1
	buf := make([]byte, 0, 24+len(l.Note)+w+2+int(l.N))
	buf = append(buf, g1, g2)
	num := strconv.AppendFloat(make([]byte, 0, 24), ms, 'f', 4, 64)
	if num[0] != '-' && num[0] != '+' {
		num = append([]byte{'+'}, num...)
	}
	for pad := 11 - len(num); pad > 0; pad-- {
		buf = append(buf, ' ')
	}
	buf = append(buf, num...)
	buf = append(buf, ' ')
	buf = append(buf, l.Note...)
	for pad := 6 - utf8.RuneCountInString(l.Note); pad > 0; pad-- {
		buf = append(buf, ' ')
	}
	buf = append(buf, ' ')
	hexStart := len(buf)
	for k := range l.N {
		if k > 0 {
			buf = append(buf, ' ')
		}
		if l.Errs&(1<<k) != 0 {
			for range t.hexDigits {
				buf = append(buf, '!')
			}
			continue
		}
		buf = appendHex(buf, l.Vals[k], t.hexDigits)
	}
	for pad := w - (len(buf) - hexStart); pad > 0; pad-- {
		buf = append(buf, ' ')
	}
	if t.ascii {
		buf = append(buf, ' ', ' ')
		for k := range l.N {
			switch b := l.Vals[k]; {
			case l.Errs&(1<<k) != 0:
				buf = append(buf, '!')
			case l.Naks&(1<<k) != 0:
				buf = append(buf, '~')
			case b >= 0x20 && b < 0x7f:
				buf = append(buf, byte(b))
			default:
				buf = append(buf, '.')
			}
		}
	}
	return string(buf)
}

// appendHex appends v in upper-case hex, zero-padded to digits (as %0*X).
// TRLC-LINKS: REQ-DSO-018
func appendHex(buf []byte, v uint32, digits int) []byte {
	const hexDigits = "0123456789ABCDEF"
	var tmp [8]byte
	n := 0
	for v != 0 || n == 0 {
		tmp[7-n] = hexDigits[v&15]
		v >>= 4
		n++
	}
	for ; digits > n; digits-- {
		buf = append(buf, '0')
	}
	return append(buf, tmp[8-n:]...)
}

// usbPIDs names USB packet identifiers for the note column.
var usbPIDs = map[uint32]string{
	0xE1: "OUT", 0x69: "IN", 0xA5: "SOF", 0x2D: "SETUP", 0xC3: "DATA0", 0x4B: "DATA1",
	0x87: "DATA2", 0x0F: "MDATA", 0xD2: "ACK", 0x5A: "NAK", 0x1E: "STALL", 0x96: "NYET", 0x3C: "PRE",
}

// Wire format of a line batch (worker to GUI process), little-endian:
//
//	header: base u32, next u32, events u64, units u64, lost u64, errors u64,
//	        flags u8 (bit 0 trigger hint), count u16, ends u64, queue high u32,
//	        longest gap u64 (ns), bursts u32, LossBursts of at u64 (ns), lost u64
//	line:   index u32, sample u64, n u8 (bit 7: values are one byte each),
//	        errs u16, naks u16, note-len u8, note bytes, n values (u8 or u32)
//
// One-byte values make a 16-byte UART line 34 bytes instead of 82, so one
// worker packet carries about 1900 lines.
const batchHeader = batchHealth + 8 + 4 + 8 + 4 + LossBursts*16

// batchHealth is where the header's part after the line count starts.
const batchHealth = 4 + 4 + 8*4 + 1 + 2

// put writes the frames' ends and the health to b (get's layout).
// TRLC-LINKS: REQ-DSO-018
func (c *Counters) put(b []byte) {
	binary.LittleEndian.PutUint64(b[0:], c.Ends)
	binary.LittleEndian.PutUint32(b[8:], c.FifoHigh)
	binary.LittleEndian.PutUint64(b[12:], uint64(c.Gap)) //nolint:gosec // a time between looks, never negative
	binary.LittleEndian.PutUint32(b[20:], c.Bursts)
	for i, l := range c.Last {
		binary.LittleEndian.PutUint64(b[24+16*i:], uint64(l.At)) //nolint:gosec // from the stream's start on
		binary.LittleEndian.PutUint64(b[32+16*i:], l.Lost)
	}
}

// get reads what put wrote.
// TRLC-LINKS: REQ-DSO-018
func (c *Counters) get(b []byte) {
	c.Ends = binary.LittleEndian.Uint64(b[0:])
	c.FifoHigh = binary.LittleEndian.Uint32(b[8:])
	c.Gap = time.Duration(binary.LittleEndian.Uint64(b[12:])) //nolint:gosec // put's
	c.Bursts = binary.LittleEndian.Uint32(b[20:])
	for i := range c.Last {
		c.Last[i] = LossBurst{time.Duration(binary.LittleEndian.Uint64(b[24+16*i:])), binary.LittleEndian.Uint64(b[32+16*i:])} //nolint:gosec // put's
	}
}

// MaxLineBytes bounds one encoded line.
const MaxLineBytes = 4 + 8 + 1 + 2 + 2 + 1 + 255 + 16*4

// Batch is a decoded line batch.
type Batch struct {
	Base, Next  int
	Counters    Counters
	TriggerHint bool
	Indices     []int
	Lines       []Line
}

// EncodeLines writes held lines from absolute index from into dst until it is
// full, and reports the bytes used; the trigger hint is taken.
// TRLC-LINKS: REQ-DSO-018
func (t *Transcript) EncodeLines(from int, dst []byte) int {
	if len(dst) < batchHeader {
		return 0
	}
	from = min(max(from, t.Base()), t.Next())
	off, count := batchHeader, 0
	for i := from; i < t.Next(); i++ {
		l := t.At(i - t.dropped)
		note := l.Note
		if len(note) > 255 {
			note = note[:255]
		}
		width := 1
		for k := range l.N {
			if l.Vals[k] > 0xff {
				width = 4
				break
			}
		}
		need := 4 + 8 + 1 + 2 + 2 + 1 + len(note) + int(l.N)*width
		if off+need > len(dst) || count == 0xffff {
			break
		}
		binary.LittleEndian.PutUint32(dst[off:], uint32(i)) //nolint:gosec // the wire index is the line count mod 2^32, as the reader takes it
		binary.LittleEndian.PutUint64(dst[off+4:], l.Sample)
		dst[off+12] = l.N
		if width == 1 {
			dst[off+12] |= 0x80
		}
		binary.LittleEndian.PutUint16(dst[off+13:], l.Errs)
		binary.LittleEndian.PutUint16(dst[off+15:], l.Naks)
		dst[off+17] = byte(len(note) & 0xff) // the note is cut to 255 bytes above
		off += 18 + copy(dst[off+18:], note)
		for k := range l.N {
			if width == 1 {
				dst[off] = byte(l.Vals[k] & 0xff) // width 1: every value is under 0x100
				off++
			} else {
				binary.LittleEndian.PutUint32(dst[off:], l.Vals[k])
				off += 4
			}
		}
		count++
	}
	binary.LittleEndian.PutUint32(dst[0:], uint32(t.Base())) //nolint:gosec // line counts mod 2^32, as the reader takes them
	binary.LittleEndian.PutUint32(dst[4:], uint32(t.Next())) //nolint:gosec // as Base
	binary.LittleEndian.PutUint64(dst[8:], t.Events)
	binary.LittleEndian.PutUint64(dst[16:], t.Units)
	binary.LittleEndian.PutUint64(dst[24:], t.Lost)
	binary.LittleEndian.PutUint64(dst[32:], t.Errors)
	if t.TakeTriggerHint() {
		dst[40] = 1
	} else {
		dst[40] = 0
	}
	binary.LittleEndian.PutUint16(dst[41:], uint16(count))
	t.put(dst[batchHealth:])
	return off
}

// DecodeLines parses an EncodeLines batch.
// TRLC-LINKS: REQ-DSO-018
func DecodeLines(b []byte) (Batch, error) {
	var bt Batch
	if len(b) < batchHeader {
		return bt, errors.New("decodedlines: short batch")
	}
	bt.Base = int(binary.LittleEndian.Uint32(b[0:]))
	bt.Next = int(binary.LittleEndian.Uint32(b[4:]))
	bt.Counters = Counters{
		Events: binary.LittleEndian.Uint64(b[8:]), Units: binary.LittleEndian.Uint64(b[16:]),
		Lost: binary.LittleEndian.Uint64(b[24:]), Errors: binary.LittleEndian.Uint64(b[32:]),
	}
	bt.Counters.get(b[batchHealth:])
	bt.TriggerHint = b[40]&1 != 0
	count := int(binary.LittleEndian.Uint16(b[41:]))
	bt.Indices, bt.Lines = make([]int, 0, count), make([]Line, 0, count)
	off := batchHeader
	for c := range count {
		if off+18 > len(b) {
			return bt, fmt.Errorf("decodedlines: truncated line %d", c)
		}
		var l Line
		idx := int(binary.LittleEndian.Uint32(b[off:]))
		l.Sample = binary.LittleEndian.Uint64(b[off+4:])
		l.N = b[off+12] & 0x7f
		width := 4
		if b[off+12]&0x80 != 0 {
			width = 1
		}
		l.Errs = binary.LittleEndian.Uint16(b[off+13:])
		l.Naks = binary.LittleEndian.Uint16(b[off+15:])
		nl := int(b[off+17])
		off += 18
		if l.N > 16 || off+nl+int(l.N)*width > len(b) {
			return bt, fmt.Errorf("decodedlines: bad line %d", c)
		}
		if nl > 0 {
			l.Note = string(b[off : off+nl])
		}
		off += nl
		for k := range l.N {
			if width == 1 {
				l.Vals[k] = uint32(b[off])
				off++
			} else {
				l.Vals[k] = binary.LittleEndian.Uint32(b[off:])
				off += 4
			}
		}
		bt.Indices = append(bt.Indices, idx)
		bt.Lines = append(bt.Lines, l)
	}
	return bt, nil
}
