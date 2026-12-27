// ENGMODEL-OWNER-UNIT: FU-DSO-ANALYSIS

package analysis

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/labeth/open-dso-core/decode"
)

// Packets: the decoded spans of one record grouped into the messages of the
// BUS workspace's packet list (REQ-DSO-214). Byte-stream buses (UART, SPI)
// group bytes that follow each other closely: an idle gap of 1.5 byte times
// ends a packet, and so does a UART break. I2C groups START to STOP (or a
// repeated START). The framed protocols take their own frames: a CAN frame
// from SOF to ACK, a SENT frame from its SYNC, a MIL-STD-1553 message from its
// command word, an ARINC 429 word, and a Manchester, FlexRay or USB frame.
//
// A packet is complete when the record holds all of it: a start marker or
// enough idle line before it, and an end marker, another packet or enough idle
// line after it. A packet cut by the record's edges is still returned, marked
// incomplete.

// Packet faults (Packet.Err).
const (
	FaultNAK = "NAK" // I2C: the address was not acknowledged; CAN: no node acknowledged
	// FaultNoDevice is a 1-Wire reset without a presence pulse after it.
	FaultNoDevice = "no device"
	FaultNoStop   = "no STOP" // I2C: the record ended inside the transaction
	FaultCRC      = "CRC"     // CAN, FlexRay or USB check sequence mismatch (CAN: or a stuffing violation)
	FaultPID      = "PID"     // USB: the PID check nibble does not match
	FaultStuff    = "stuff"   // USB: a bit-stuffing violation
	FaultCoding   = "coding"  // Manchester: a cell without its mid-cell transition
	FaultParity   = "parity"  // ARINC 429 or MIL-STD-1553 word parity
	// FaultRate is a CAN FD frame whose data field runs at a rate that no rate
	// tried reads.
	FaultRate   = "data rate"
	FaultLength = "length" // USB: a token or data packet too short for its CRC
)

// Packet is one message of a decoded bus.
//
// Bytes holds the payload: UART and SPI bytes, I2C data bytes (the address is
// in Addr), CAN data, SENT nibbles (one per byte, CRC nibble last), the
// FlexRay frame's bytes (header, payload and CRC), the USB bytes after the PID
// (CRC included), MIL-STD-1553 words and the ARINC 429 data field. Words
// wider than a byte are split most significant byte first: 16-bit 1553 words
// and wide UART or Manchester words into two bytes, the 19-bit ARINC data
// field into three. ByteErr flags the bytes the decoder marked bad (framing,
// parity, CRC); Err names a fault of the packet as a whole (the Fault
// constants).
//
// Addr is the I2C 7-bit address, the CAN identifier, the FlexRay frame ID,
// the USB PID, the ARINC 429 label, or the RT address of a 1553 command or
// status word. Read is an I2C read, a CAN remote frame or a 1553 transmit
// command.
// TRLC-LINKS: REQ-DSO-214
type Packet struct {
	I0, I1   int // first and last sample of the packet
	Bytes    []byte
	ByteErr  []bool
	Addr     int
	HasAddr  bool
	Read     bool
	Complete bool // not cut by the record's edges
	Err      string
	// Note is what the bus's layer (ApplyLayer) reads the packet as ("READ
	// 0x001000, 64 bytes"); NoteErr says the layer found it broken (a check
	// that fails, a command it does not know).
	Note    string
	NoteErr bool
}

// Bad reports an error anywhere in the packet: a fault of the whole (a CRC,
// an address no device answered), a byte with a framing or parity error or
// refused, or a transaction its layer found broken.
// TRLC-LINKS: REQ-DSO-214
func (p *Packet) Bad() bool { return p.Err != "" || p.NoteErr || slices.Contains(p.ByteErr, true) }

// Packets groups the spans of r into packets in record order. recordLen is
// the number of samples the decode ran on; with 0 the record is taken to end
// at the last span, so its last packet counts as cut. Of a record decoded in
// parts (Result.Parts) each part is a record of its own: a packet its ends cut
// is cut.
// TRLC-LINKS: REQ-DSO-214
func Packets(r decode.Result, recordLen int) []Packet {
	if len(r.Parts) == 0 {
		return packets(r, 0, recordLen, wordWidth(r))
	}
	var out []Packet
	spans, at, width := r.Spans, 0, wordWidth(r) // of all: a 9-bit bus has parts without a ninth bit set
	for _, p := range r.Parts {
		r.Spans, at = spans[at:p.Spans], p.Spans
		ps := packets(r, p.From, p.Upto, width)
		if out == nil {
			out = ps
		} else {
			out = append(out, ps...)
		}
	}
	return out
}

// packets is Packets of the samples from to recordLen, a word width bytes.
// TRLC-LINKS: REQ-DSO-214
func packets(r decode.Result, from, recordLen, width int) []Packet {
	if len(r.Spans) == 0 {
		return nil
	}
	if recordLen <= 0 {
		for _, sp := range r.Spans {
			recordLen = max(recordLen, sp.I0+1, sp.I1+1)
		}
	}
	recordLen = max(recordLen, 1)
	g := grouper{from: from, n: recordLen, bit: r.SPB, width: width}
	if !(g.bit > 0) || !finite(g.bit) {
		g.bit = 0
	}
	switch r.Proto {
	case "i2c":
		g.i2c(r.Spans)
	case "canfd":
		g.can(r.Spans)
	case "manchester", "flexray", protoUSBLS, protoMIL1553, protoARINC429, "sent":
		g.framed(r.Proto, r.Spans)
	case "lin", "dmx512", "midi", "modbus", protoOneWire, "ws281x", "dht", "cec", "j1850", "irnec", "irsirc", "irrc5",
		"irrc6", "dali", "usbpd", "spdif", "ps2", "swd", protoMDIO, "wiegand",
		"quad", "stepper", "pwm", "rcencode", "ook", "miller", "morse", "dcf77", "em4100", "em4305", "t55xx", "swim",
		"sdq", "pjdl", "dsi", "qi", protoSDCard, "pdi", "cjtag", "maple", "caliper", "irmp":
		g.opened(r.Proto, r.Spans)
	default: // uart, spi, and any byte stream to come
		g.gaps(r.Proto == protoUART, r.Spans)
	}
	return g.out
}

// Listed are the packets of a capture the packet list shows: the whole ones,
// or, with none whole, the ones the record's edges cut.
// TRLC-LINKS: REQ-DSO-214
func Listed(ps []Packet) (out []Packet, whole bool) {
	n := 0
	for i := range ps {
		if ps[i].Complete {
			n++
		}
	}
	if n == 0 || n == len(ps) {
		return ps, n > 0
	}
	out = make([]Packet, 0, n)
	for i := range ps {
		if ps[i].Complete {
			out = append(out, ps[i])
		}
	}
	return out, true
}

// ListedUnits counts the units (bytes, or a word bus's words) of r's listed
// packets: a record that begins inside a byte decodes the rest of it as a
// byte of its own, which is none of the bus's. recordLen is Packets'.
// TRLC-LINKS: REQ-DSO-214
func ListedUnits(r decode.Result, recordLen int) int {
	ps, _ := Listed(Packets(r, recordLen))
	n := 0
	for i := range ps {
		n += len(ps[i].Bytes)
	}
	switch r.Proto {
	case protoMIL1553, protoARINC429, protoUART, "manchester":
		n /= wordWidth(r)
	}
	return n
}

// wordWidth is the number of bytes a decoded word takes in Packet.Bytes.
// TRLC-LINKS: REQ-DSO-214
func wordWidth(r decode.Result) int {
	switch r.Proto {
	case protoMIL1553:
		return 2
	case protoARINC429:
		return 3
	case "i2c", "spi", "canfd", protoUSBLS, "flexray", "sent":
		return 1
	case "lin", "dmx512", "midi", "modbus", protoOneWire, "ws281x", "dht", "cec", "j1850", "irnec", "irsirc", "irrc5",
		"irrc6", "dali", "usbpd", "spdif", "ps2", "swd", protoMDIO, "wiegand",
		"quad", "stepper", "pwm", "rcencode", "ook", "miller", "morse", "dcf77", "em4100", "em4305", "t55xx", "swim",
		"sdq", "pjdl", "dsi", "qi", protoSDCard, "pdi", "cjtag", "maple", "caliper", "irmp":
		return 1 // opened sets each unit's own (openedWidth)
	}
	top := 0 // UART and Manchester words take 1..16 bits
	for _, sp := range r.Spans {
		if isWord(sp.Kind) {
			top = max(top, sp.Val)
		}
	}
	switch {
	case top > 0xffff:
		return 3
	case top > 0xff:
		return 2
	}
	return 1
}

// isWord reports whether a span of a byte-stream decode carries a data word.
// TRLC-LINKS: REQ-DSO-214
func isWord(kind string) bool {
	return kind == kindData || kind == kindFrameError || kind == kindParityError
}

// grouper builds the packets of one decode.
// TRLC-LINKS: REQ-DSO-214
type grouper struct {
	from  int     // the first sample decoded
	n     int     // and the one after the last: the record length
	bit   float64 // samples per bit (0 when unknown)
	width int     // bytes per word
	out   []Packet
	cur   *Packet // the open packet, last in out
	start bool    // the open packet's start is not cut
	// room for all the packets' bytes and flags, in one piece, and how much
	// of it the closed ones took (gaps); none: each packet's own
	bytes []byte
	errs  []bool
	used  int
}

// open starts a packet at sample i0; startOK says its start is not cut.
// TRLC-LINKS: REQ-DSO-214
func (g *grouper) open(i0 int, startOK bool) {
	g.out = append(g.out, Packet{I0: i0, I1: i0})
	g.cur, g.start = &g.out[len(g.out)-1], startOK
	if g.used < len(g.bytes) {
		g.cur.Bytes, g.cur.ByteErr = g.bytes[g.used:g.used], g.errs[g.used:g.used]
	}
}

// close ends the open packet; endOK says its end is not cut.
// TRLC-LINKS: REQ-DSO-214
func (g *grouper) close(endOK bool) {
	if g.cur == nil {
		return
	}
	p := g.cur
	p.I0, p.I1 = clampInt(p.I0, g.from, g.n-1), clampInt(p.I1, g.from, g.n-1)
	p.Complete = g.start && endOK
	if g.bytes != nil { // the next packet's bytes follow: an append to these must not reach them
		n := len(p.Bytes)
		p.Bytes, p.ByteErr = p.Bytes[:n:n], p.ByteErr[:n:n]
		g.used += n
	}
	g.cur = nil
}

// span widens the open packet to cover sp.
// TRLC-LINKS: REQ-DSO-214
func (g *grouper) span(sp decode.Span) {
	g.cur.I0 = min(g.cur.I0, sp.I0, sp.I1)
	g.cur.I1 = max(g.cur.I1, sp.I0, sp.I1)
}

// word appends a decoded word to the open packet, most significant byte
// first, and widens the packet to its span.
// TRLC-LINKS: REQ-DSO-214
func (g *grouper) word(sp decode.Span, bad bool) {
	g.span(sp)
	for k := g.width - 1; k >= 0; k-- {
		g.cur.Bytes = append(g.cur.Bytes, byte(sp.Val>>(8*k)&0xff))
		g.cur.ByteErr = append(g.cur.ByteErr, bad)
	}
}

// scan appends a cJTAG scan's bits to the open packet, most significant byte
// first, four bytes at least: from its text ("DR4BA00477"), which holds them
// all where a span's value, an int, does not.
// TRLC-LINKS: REQ-DSO-214
func (g *grouper) scan(sp decode.Span) {
	g.span(sp)
	hex := strings.TrimPrefix(sp.Text[min(2, len(sp.Text)):], "..")
	hex = strings.Repeat("0", max(8-len(hex), len(hex)%2)) + hex
	for k := 0; k+2 <= len(hex); k += 2 {
		v, _ := strconv.ParseUint(hex[k:k+2], 16, 8) // the decoder's own hex
		g.cur.Bytes, g.cur.ByteErr = append(g.cur.Bytes, byte(v)), append(g.cur.ByteErr, false)
	}
}

// markLast flags the bytes of the open packet's last word.
// TRLC-LINKS: REQ-DSO-214
func (g *grouper) markLast() {
	for k := len(g.cur.ByteErr) - 1; k >= 0 && k >= len(g.cur.ByteErr)-g.width; k-- {
		g.cur.ByteErr[k] = true
	}
}

// room reports whether the record runs at least d samples past sample i.
// TRLC-LINKS: REQ-DSO-214
func (g *grouper) room(i int, d float64) bool { return float64(g.n-1-i) >= d }

// gaps groups a byte stream (UART, SPI) by idle gaps: a packet ends where the
// line idles for 1.5 byte times (the median byte span plus a bit), at a UART
// break (a framing error on a zero byte: the line held low), and where the
// decoder could not complete a frame ("gap", cut by the record's edges or
// before the decode synced), which also leaves the packets touching it cut.
// TRLC-LINKS: REQ-DSO-214
func (g *grouper) gaps(uart bool, spans []decode.Span) {
	var wsBuf [128]int
	ws := wsBuf[:0]
	if len(spans) > len(wsBuf) {
		ws = make([]int, 0, len(spans))
	}
	for _, sp := range spans {
		if isWord(sp.Kind) {
			ws = append(ws, abs(sp.I1-sp.I0))
		}
	}
	if len(ws) == 0 {
		return
	}
	g.bytes, g.errs = make([]byte, len(ws)*g.width), make([]bool, len(ws)*g.width)
	med := float64(quickselect(ws, len(ws)/2)) // the sorted middle, selected

	bit := g.bit
	if bit == 0 {
		bit = med / 9 // a start bit and 8 data bits
	}
	idle := math.Max(1, 1.5*(med+bit))
	const (
		evNone = iota
		evWord
		evBreak
		evCut
	)
	prev, prevEnd := evNone, 0 // what came before, and where it ended
	for _, sp := range spans {
		switch {
		case sp.Kind == "gap":
			if g.cur != nil {
				g.close(float64(sp.I0-g.cur.I1) > idle)
			}
			prev, prevEnd = evCut, max(prevEnd, sp.I1)
		case uart && sp.Kind == kindFrameError && sp.Val == 0:
			g.close(true)
			prev, prevEnd = evBreak, max(prevEnd, sp.I1)
		case isWord(sp.Kind):
			if g.cur == nil || float64(sp.I0-g.cur.I1) > idle {
				g.close(true)
				startOK := false
				switch prev {
				case evNone:
					startOK = float64(sp.I0-g.from) >= idle
				case evWord, evBreak:
					startOK = true
				case evCut:
					startOK = float64(sp.I0-prevEnd) > idle
				}
				g.open(sp.I0, startOK)
			}
			g.word(sp, sp.Kind != kindData)
			prev, prevEnd = evWord, max(prevEnd, sp.I1)
		}
	}
	if g.cur != nil {
		g.close(g.room(g.cur.I1, idle))
	}
}

// i2c groups START to STOP; a repeated START ends one packet and opens the
// next, each with its own address.
// TRLC-LINKS: REQ-DSO-214
func (g *grouper) i2c(spans []decode.Span) {
	addrPhase := false // the last byte seen was the address
	var faults decode.Faults
	for _, sp := range spans {
		fault := faults.Of(&sp)
		switch sp.Kind {
		case "start":
			g.close(true) // a repeated START
			g.open(sp.I0, true)
			addrPhase = false
			continue
		case "stop":
			if g.cur != nil {
				g.span(sp)
				g.close(true)
			}
			continue
		case kindFrameError: // "(no STOP)": the record ended inside the transaction
			if g.cur != nil {
				g.cur.Err = FaultNoStop
				g.close(false)
			}
			continue
		}
		if g.cur == nil {
			g.open(sp.I0, false) // bytes without a START in the record
		}
		g.span(sp)
		switch sp.Kind {
		case "addr":
			g.cur.Addr, g.cur.HasAddr = sp.Val&0x7f, true
			addrPhase = true
		case "rw":
			g.cur.Read = sp.Text == "R"
		case kindData:
			g.word(sp, false)
			addrPhase = false
		case "nak":
			switch {
			case addrPhase:
				g.cur.Err = FaultNAK // no device answered
			case fault:
				g.markLast() // a write byte refused (a read's last NAK is the master's)
			}
		}
	}
	if g.cur != nil {
		g.close(false)
	}
}

// can takes each frame from its SOF. A classic frame is complete with its ACK
// slot; an FD frame, decoded through its data field only, when the record
// holds room for its CRC and ACK after it.
// TRLC-LINKS: REQ-DSO-214
func (g *grouper) can(spans []decode.Span) {
	acked, fd := false, false
	end := func() {
		if g.cur != nil {
			g.close(acked || (fd && g.room(g.cur.I1, 32*g.bit)))
		}
	}
	for _, sp := range spans {
		if sp.Kind == "sof" {
			end()
			g.open(sp.I0, true)
			acked, fd = false, false
		}
		if g.cur == nil {
			g.open(sp.I0, false)
		}
		g.span(sp)
		switch sp.Kind {
		case "id":
			g.cur.Addr, g.cur.HasAddr = sp.Val, true
		case "rtr":
			g.cur.Read = sp.Val == 1
		case "fd":
			fd = true
		case kindData:
			g.word(sp, false)
		case kindFrameError: // the CRC field: a mismatch or a stuffing violation
			if g.cur.Err = FaultCRC; sp.Text == "DATA RATE?" {
				g.cur.Err = FaultRate
			}
		case "ack":
			acked = true
		case "nak":
			acked = true
			if g.cur.Err == "" {
				g.cur.Err = FaultNAK
			}
		}
	}
	end()
}

// framed takes the frames of the self-framing protocols, each from its start
// marker: the room a frame needs around it (in bits) says when the record's
// edges may have cut it.
// TRLC-LINKS: REQ-DSO-214
func (g *grouper) framed(proto string, spans []decode.Span) {
	var head, tail float64 // bits of record needed before and after a frame
	switch proto {
	case "manchester":
		head, tail = 2.5, 2.5 // the decoder's own inter-frame idle
	case "flexray":
		tail = 10 // a byte: the frame may go on
	case protoUSBLS:
		tail = 3 // the end of packet
	case protoMIL1553:
		tail = 20 // a word: the message may go on
	case "sent":
		tail = 28 // the longest nibble pulse: the frame may go on
	}
	head *= g.bit
	tail *= g.bit
	end := func(next bool) { // next: another frame follows in the record
		if g.cur != nil {
			g.close(next || g.room(g.cur.I1, tail))
		}
	}
	for _, sp := range spans {
		begins := false
		switch {
		case sp.Kind == "gap":
			end(true)
			continue
		case proto == protoARINC429:
			begins = sp.Kind == "addr" // each word opens with its label
		case proto == protoMIL1553:
			begins = sp.Kind == "start" && (sp.Text != "dsync" || g.cur == nil)
		default:
			begins = sp.Kind == "start" || sp.Kind == "sync"
		}
		if begins {
			end(true)
			// a data word with no command word before it: the message was cut
			g.open(sp.I0, float64(sp.I0-g.from) >= head && (proto != protoMIL1553 || sp.Text != "dsync"))
		}
		if g.cur == nil {
			g.open(sp.I0, false)
		}
		g.span(sp)
		switch sp.Kind {
		case kindData:
			if proto == protoMIL1553 && len(g.cur.Bytes) == 0 && g.start {
				// the command (or status) word: RT address and T/R bit
				g.cur.Addr, g.cur.HasAddr = (sp.Val>>11)&0x1f, true
				g.cur.Read = (sp.Val>>10)&1 == 1
			}
			g.word(sp, false)
		case "crc": // SENT's CRC nibble
			g.word(sp, false)
		case "crc-error": // USB data CRC mismatch
			g.word(sp, true)
			g.cur.Err = FaultCRC
		case "addr":
			g.cur.Addr, g.cur.HasAddr = sp.Val, true
		case kindFrameError:
			g.frameError(proto, sp)
		}
	}
	end(false)
}

// openedFault names the fault an error span marks in the protocols that
// open each frame with a start marker (opened).
var openedFault = map[string]string{
	"lin": FaultCRC, "modbus": FaultCRC, "j1850": FaultCRC, "usbpd": FaultCRC,
	"dht": FaultCRC, protoOneWire: FaultCRC, "ps2": FaultParity, "swd": FaultParity, "wiegand": FaultParity,
	"spdif": FaultParity, "irnec": FaultParity, "dmx512": FaultCoding, "midi": FaultCoding, "cec": FaultCoding,
	"irsirc": FaultCoding, "irrc5": FaultCoding, "irrc6": FaultCoding, "dali": FaultCoding, protoMDIO: FaultNAK,
	"quad": FaultCoding, "stepper": FaultCoding, "pwm": FaultCoding, "rcencode": FaultCoding, "ook": FaultCRC,
	"miller": FaultCoding, "morse": FaultCoding, "dcf77": FaultParity, "em4100": FaultParity, "em4305": FaultParity,
	"t55xx": FaultCoding, "swim": FaultParity, "sdq": FaultCoding, "pjdl": FaultCRC, "dsi": FaultCoding,
	"qi": FaultParity, protoSDCard: FaultCRC, "pdi": FaultParity, "cjtag": FaultCoding, "maple": FaultCRC,
	"caliper": FaultCoding, "irmp": FaultCoding,
}

// openedWidth is the bytes a unit of the protocols with wide units takes in
// Packet.Bytes: an MDIO header and data word and a Wiegand field are 16
// bits, an S/PDIF sample 24, an SWD data word 32 (its request and
// acknowledge one byte each), an IR multi address or command 16, a cJTAG
// scan at least 32 (scan).
// TRLC-LINKS: REQ-DSO-214
func openedWidth(proto string, sp decode.Span) int {
	switch proto {
	case protoMDIO, "wiegand", "irmp":
		return 2
	case "spdif":
		return 3
	case "swd":
		if t := strings.TrimPrefix(sp.Text, "!"); len(t) == 8 {
			return 4
		}
	}
	return 1
}

// opened takes the frames of the protocols beyond the first ten, each from
// its start marker ("sof": a break, a reset, a leader, a start bit or
// condition, a preamble, a status byte): units become the packet's bytes,
// most significant byte first; a unit flagged bad marks its bytes and the
// packet's fault. A frame is complete with the next start marker after it,
// or with a tenth of the record after it. The first unit names the packet's
// address where a protocol has one (LIN's frame ID, Modbus's server
// address, CEC's header, an IR remote's address, an MDIO frame's PHY).
// TRLC-LINKS: REQ-DSO-214
func (g *grouper) opened(proto string, spans []decode.Span) {
	tail := float64(g.n-g.from) / 10
	end := func(next bool) {
		if g.cur != nil {
			g.close(next || g.room(g.cur.I1, tail))
		}
	}
	units := 0
	for _, sp := range spans {
		if sp.Kind == "sof" {
			end(true)
			g.open(sp.I0, true)
			units = 0
			continue
		}
		if sp.Kind == "gap" {
			end(true)
			continue
		}
		if g.cur == nil {
			g.open(sp.I0, false)
			units = 0
		}
		g.span(sp)
		if sp.Kind == "nak" { // 1-Wire: a reset no device answered; CEC: a block no follower took
			if proto == protoOneWire {
				g.cur.Err = FaultNoDevice
			} else {
				g.markLast()
				g.cur.Err = FaultNAK
			}
			continue
		}
		bad := sp.Kind == kindFrameError || sp.Kind == kindParityError
		if sp.Kind != kindData && !bad {
			continue
		}
		if bad && sp.Text == "!" { // a frame cut short: no unit
			g.cur.Err = openedFault[proto]
			continue
		}
		if proto == "cjtag" {
			g.scan(sp)
		} else {
			g.width = openedWidth(proto, sp)
			g.word(sp, bad)
		}
		if bad {
			g.cur.Err = openedFault[proto]
		}
		if units == 0 {
			switch proto {
			case "lin":
				g.cur.Addr, g.cur.HasAddr = sp.Val&0x3f, true
			case "modbus", "cec", "irnec", "irrc5", "irrc6", "dali":
				g.cur.Addr, g.cur.HasAddr = sp.Val, true
			case protoMDIO:
				g.cur.Addr, g.cur.HasAddr = sp.Val>>5&0x1f, true
				g.cur.Read = sp.Val>>11&1 == 1
			}
		}
		units++
	}
	end(false)
}

// frameError records a framed protocol's error span on the open packet.
// TRLC-LINKS: REQ-DSO-214
func (g *grouper) frameError(proto string, sp decode.Span) {
	switch proto {
	case "sent": // an out-of-range nibble, or a CRC nibble that does not check
		g.word(sp, true)
	case "manchester":
		g.cur.Err = FaultCoding
	case "flexray": // the header span, flagged for a header or frame CRC error
		g.cur.Addr, g.cur.HasAddr, g.cur.Err = sp.Val, true, FaultCRC
	case protoUSBLS:
		switch sp.Text {
		case "STUFF!":
			g.cur.Err = FaultStuff
		case "LENGTH!":
			g.cur.Err = FaultLength
		default:
			g.cur.Addr, g.cur.HasAddr, g.cur.Err = sp.Val, true, FaultPID
		}
	case protoMIL1553:
		g.markLast()
		g.cur.Err = FaultParity
	case protoARINC429:
		g.cur.Err = FaultParity
	}
}

// abs is |v|.
// TRLC-LINKS: REQ-DSO-214
func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// AddrText is a packet's address as the BUS lists write it, in each bus's
// own terms: an I2C address with its direction ("24 W"), a CAN identifier
// ("123", "123 R" for a remote frame), an ARINC 429 label in octal ("310", as
// the decode strip and ARINC practice write it), a MIL-1553 RT address and
// its transmit/receive bit ("RT5 T"), else hex. "" without an address.
// TRLC-LINKS: REQ-DSO-214
func AddrText(proto string, p Packet) string {
	if !p.HasAddr {
		return ""
	}
	switch proto {
	case "i2c":
		return fmt.Sprintf("%02X %s", p.Addr, map[bool]string{true: "R", false: "W"}[p.Read])
	case "canfd":
		if p.Read {
			return fmt.Sprintf("%03X R", p.Addr)
		}
		return fmt.Sprintf("%03X", p.Addr)
	case protoARINC429:
		return fmt.Sprintf("%03o", p.Addr)
	case protoMIL1553:
		return fmt.Sprintf("RT%d %s", p.Addr, map[bool]string{true: "T", false: "R"}[p.Read])
	}
	return fmt.Sprintf("%02X", p.Addr)
}

// quickselect is the value sorting a would put at index k (a is reordered):
// the packet-width median here, the jitter medians in eyejitter.go.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-199
func quickselect[T cmp.Ordered](a []T, k int) T {
	lo, hi := 0, len(a)-1
	for lo < hi {
		mid := lo + (hi-lo)/2
		if a[mid] < a[lo] {
			a[mid], a[lo] = a[lo], a[mid]
		}
		if a[hi] < a[lo] {
			a[hi], a[lo] = a[lo], a[hi]
		}
		if a[hi] < a[mid] {
			a[hi], a[mid] = a[mid], a[hi]
		}
		p := a[mid]
		i, j := lo, hi
		for i <= j {
			for a[i] < p {
				i++
			}
			for a[j] > p {
				j--
			}
			if i <= j {
				a[i], a[j] = a[j], a[i]
				i++
				j--
			}
		}
		switch {
		case k <= j:
			hi = j
		case k >= i:
			lo = i
		default:
			return a[k]
		}
	}
	return a[k]
}
