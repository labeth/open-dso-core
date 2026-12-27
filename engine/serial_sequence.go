// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"math"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/hal/prototrig"
)

// PatternElem is one trigger pattern token (prototrig.PatternElem).
type PatternElem = prototrig.PatternElem

// Pattern token kinds.
const (
	PatternStart = 1
	PatternData  = 2
	PatternError = 4
)

// MILCommand is the flag of a MIL-1553 word received after a command (or
// status) sync, beside its sixteen bits in the matcher's event value.
const MILCommand = 1 << 16

// UnitFlags are the event metadata bits a pattern unit may require beside
// the unit (the MIL command sync).
// TRLC-LINKS: REQ-DSO-013
func UnitFlags(p SerialParams) int {
	if p.Proto == SerMIL1553 {
		return MILCommand
	}
	return 0
}

// nativeLimit is the longest plain pattern the protocol's own hardware
// matcher takes; longer ones and any Pattern use the sequence trigger.
// TRLC-LINKS: REQ-DSO-013
func nativeLimit(proto int) int {
	switch proto {
	case SerMIL1553, SerARINC:
		return 1
	case SerCAN, SerFlexRay:
		return 8
	}
	return 4
}

// SequenceNeeded reports a request beyond the protocol's native matcher, which
// compares a UART's low eight bits only.
// TRLC-LINKS: REQ-DSO-013
func SequenceNeeded(p SerialParams) bool {
	return len(p.Pattern) != 0 || len(p.Bytes) != 0 && p.Proto == SerUART && UnitMask(p) > 0xff || len(p.Bytes) > nativeLimit(p.Proto)
}

// PatternOf is the request as tokens: Pattern, or Bytes as exact units.
// TRLC-LINKS: REQ-DSO-013
func PatternOf(p SerialParams) []PatternElem {
	if len(p.Pattern) != 0 {
		return p.Pattern
	}
	out := make([]PatternElem, len(p.Bytes))
	for i, b := range p.Bytes {
		out[i] = PatternElem{Kind: PatternData, Value: b, Mask: UnitMask(p)}
	}
	return out
}

// SerialUntold is what a request that no receiver takes leaves open about its
// frames, in words; "" when it leaves nothing open. A Sony remote's, a Wiegand
// card's, an RC remote's and another infrared code's units have the widths of
// the frame's length or code (Bits), which the decoder finds in a frame.
// TRLC-LINKS: REQ-DSO-013
func SerialUntold(p SerialParams) string {
	if p.Bits != 0 {
		return ""
	}
	switch p.Proto {
	case SerIRMP:
		return "which infrared code this remote sends is not known yet: show one of its frames on the screen"
	case SerIRSIRC, SerRCEncode, SerWiegand:
		return "how long this bus's frames are is not known yet: show one of them on the screen"
	}
	return ""
}

// UnitMask covers one decoded unit of the protocol: the one place that says how
// wide a bus's units are (the page's stUnitMask is its twin). A UART's and a
// Manchester's have the word length set.
// TRLC-LINKS: REQ-DSO-013
func UnitMask(p SerialParams) int {
	switch p.Proto {
	case SerMIL1553:
		return 0xffff
	case SerARINC:
		return 0x7ffff
	case SerSENT:
		return 0xf
	case SerMDIO, SerWiegand, SerIRMP:
		return 0xffff
	case SerQuad, SerStepper:
		return 1 // a step: its direction
	case SerOOK:
		return 0xf // a nibble
	case SerCJTAG:
		return 0x7fffffff // a scan's low 31 bits
	case SerSPDIF:
		return 0xffffff
	case SerSWD:
		// a data word's low 31 bits (a pattern unit is an int, 32 bits on the
		// scope); the request and acknowledge fit too
		return 0x7fffffff
	case SerUART, SerManchester:
		bits := p.Bits
		if bits <= 0 || bits > 16 {
			bits = 8
		}
		return 1<<bits - 1
	}
	return 0xff
}

// TokenMask covers one token of a match as the scope's editor holds it: a unit,
// or a byte of one that is held as its bytes (JoinUnits).
// TRLC-LINKS: REQ-DSO-013
func TokenMask(p SerialParams) int {
	if _, wide := unitWidths(p.Proto, 0); wide {
		return 0xff
	}
	return UnitMask(p)
}

// FramedProtocol decoders validate whole frames; a data sequence on them
// triggers only when its frame ends valid, as their native matchers do.
// TRLC-LINKS: REQ-DSO-013
func FramedProtocol(proto int) bool {
	switch proto {
	case SerCAN, SerFlexRay, SerUSB, SerSENT, SerManchester, SerARINC:
		return true
	}
	return proto >= SerLIN && proto != SerMIDI // the decoders that frame their units
}

// i2cSelected reports whether the I2C address span sp[i] opens a
// transaction p asks for: its address (any when p.Addr < 0) and direction
// (p.RW 0 write, 1 read, 2 either).
// TRLC-LINKS: REQ-DSO-013
func i2cSelected(sp []decode.Span, i int, p SerialParams) bool {
	rw := "" // the direction's text: W, R (none for another RW)
	switch p.RW {
	case 0:
		rw = "W"
	case 1:
		rw = "R"
	}
	return (p.Addr < 0 || sp[i].Val == p.Addr) && (p.RW == 2 || i+1 < len(sp) && sp[i+1].Kind == "rw" && sp[i+1].Text == rw)
}

// milDataSync is the text of the sync before a MIL-1553 data word.
const milDataSync = "dsync"

// startWithin takes a start that breaks no sequence: a start element matches
// it, every other partial match waits on for its next unit.
// TRLC-LINKS: REQ-DSO-013
func startWithin(elems []PatternElem, state []int, at int) {
	for k := len(elems) - 1; k >= 0; k-- {
		if elems[k].Kind != PatternStart {
			continue
		}
		if k == 0 {
			state[k] = at
		} else if state[k-1] >= 0 {
			state[k] = state[k-1]
		}
	}
}

// MatchSequence is the software form of the sequence trigger over decoded
// spans, in the decoder's units: data spans are units, error spans are
// errors, and packet boundaries break contiguity (an I2C START and the byte
// after its address stand together). On framed protocols a data
// sequence counts only in a packet without errors, like matchPackets. I2C
// counts only data in transactions whose address and direction match.
// TRLC-LINKS: REQ-DSO-013
func MatchSequence(sp []decode.Span, p SerialParams) (bool, int) {
	return matchSequence(sp, p, math.MinInt)
}

// matchSequence is MatchSequence's first match that opens after sample after.
// TRLC-LINKS: REQ-DSO-013
func matchSequence(sp []decode.Span, p SerialParams, after int) (bool, int) {
	elems := PatternOf(p)
	if len(elems) == 0 {
		return false, -1
	}
	dataOnly := true
	for _, e := range elems {
		dataOnly = dataOnly && e.Kind == PatternData
	}
	qualify := dataOnly && FramedProtocol(p.Proto)
	var buf [16]int
	state := buf[:0] // start index of each partial match, -1 none (on the stack up to 16)
	if len(elems) > len(buf) {
		state = make([]int, 0, len(elems))
	}
	state = state[:len(elems)]
	reset := func() {
		for k := range state {
			state[k] = -1
		}
	}
	reset()
	selected := p.Proto != SerI2C
	command := 0 // MILCommand while the word after a command sync is read
	bad, hit := false, -1
	finish := func() (bool, int) {
		if hit >= 0 && !bad {
			return true, hit
		}
		bad, hit = false, -1
		return false, -1
	}
	for i, s := range sp {
		kind := 0
		switch s.Kind {
		case SpanData:
			kind = PatternData
		case SpanFrameError, SpanParityError:
			kind, bad = PatternError, true
		case SpanGap, spanStart, spanStop, SpanSOF, spanSync:
			if p.Proto == SerMIL1553 && s.Text == milDataSync {
				// the next data word of the message: a frame's start for a
				// pattern that asks for one, no break for the words before it
				command = 0
				startWithin(elems, state, i)
				continue
			}
			reset()
			if qualify {
				if ok, at := finish(); ok {
					return true, at
				}
			}
			if p.Proto == SerI2C && s.Kind == spanStop {
				selected = false
			}
			if p.Proto == SerMIL1553 {
				command = 0
				if s.Text == "csync" {
					command = MILCommand
				}
			}
			if s.Kind == SpanGap || s.Kind == spanStop {
				continue
			}
			kind = PatternStart // a frame opens: a start element matches here
		case spanAddr:
			if p.Proto != SerI2C {
				continue
			}
			if selected = i2cSelected(sp, i, p); !selected {
				reset()
				continue
			}
			// the address stands between the START and the first data byte: a
			// START waits on for that byte, and is a whole match here, where the
			// transaction is known to be one asked for
			for k := range state {
				if elems[k].Kind != PatternStart {
					state[k] = -1
				}
			}
			if at := state[len(elems)-1]; at >= 0 && sp[at].I0 > after {
				return true, sp[at].I0
			}
			continue
		default:
			continue
		}
		if kind == PatternData && !selected {
			reset()
			continue
		}
		advance(elems, state, kind, s.Val|command, i)
		if at := state[len(elems)-1]; at >= 0 && sp[at].I0 > after && (p.Proto != SerI2C || kind != PatternStart) {
			if !qualify {
				return true, sp[at].I0
			}
			if hit < 0 {
				hit = sp[at].I0
			}
		}
	}
	if qualify {
		return finish()
	}
	return false, -1
}

// advance takes span i, of kind and with value val, into the partial matches of
// elems: state[k] is the span the match that ends at element k begins with.
// TRLC-LINKS: REQ-DSO-013
func advance(elems []PatternElem, state []int, kind, val, i int) {
	for k := len(elems) - 1; k >= 0; k-- {
		e := elems[k]
		ok := e.Kind == kind && (kind != PatternData || (val^e.Value)&e.Mask == 0)
		start := i
		if k > 0 {
			start = state[k-1]
		}
		if ok && start >= 0 {
			state[k] = start
		} else {
			state[k] = -1
		}
	}
}
