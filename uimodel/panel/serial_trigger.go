// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"cmp"
	"errors"
	"strings"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"
)

// Serial is the TRIG tab's fifth trigger type: the engine's serial trigger
// (publish only frames whose decode matches, centred on the match). It
// decodes with the BUS tab's bus settings, so a bus is set up once; the BUS
// tab's Match bytes row and the BUS workspace's byte picker set the match.
// The armed pattern lives in the engine, so the LCD and the web always show
// and edit the same trigger.
const (
	trigTypes  = 5 // Edge, Pulse, Slope, Video, Serial
	trigSerial = 4
)

// serialEngine is the engine's serial trigger.
type serialEngine interface {
	SetSerialMode(m int)
	SetSerialParams(p engine.SerialParams)
	SerialConfig() engine.SerialParams
}

// serialTrig returns the engine's serial trigger, or nil without one.
// TRLC-LINKS: REQ-DSO-013
func (c *Controller) serialTrig() serialEngine {
	e, _ := c.eng.(serialEngine)
	return e
}

// trigTypeIndex is the TRIG tab's Type: the engine's type, or Serial while
// the serial trigger is armed.
// TRLC-LINKS: REQ-DSO-013
func trigTypeIndex(st *instrument.Stats) int {
	if st.SerialMode != 0 {
		return trigSerial
	}
	if st.TrigType > int(instrument.TrigVideo) {
		return halTypeBase + st.TrigType
	}
	return st.TrigType
}

// halTypeBase numbers the Type row's options on a scope whose instrument
// state holds every trigger type: halTypeBase + the type, past the panel's
// own Edge … Serial.
const halTypeBase = 100

// typeLister is a scope's Hardware that lists the trigger types its
// instrument state holds, with whether the board runs them.
type typeLister interface {
	TrigTypes() []instrument.TypeAvail
}

// fixedTypeOpts are the Type row's options of a scope whose engine keeps
// its trigger: Edge, Pulse, Slope, Video and Serial.
var fixedTypeOpts = []opt{{0, "Edge"}, {1, "Pulse"}, {2, "Slope"}, {3, "Video"}, {4, "Serial"}}

// trigTypeOpts are the Type row's options: the types the board runs on a
// scope that lists them (and Serial while a bus trigger is armed there), else
// the fixed five.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-011
func trigTypeOpts(s *sv) []opt {
	tl, ok := s.hw.(typeLister)
	if !ok {
		return fixedTypeOpts
	}
	var out []opt
	for _, a := range tl.TrigTypes() {
		if a.OK {
			out = append(out, opt{halTypeBase + int(a.Type), typeLabel(a.Type)})
		}
	}
	if s.st.SerialMode != 0 {
		out = append(out, opt{trigSerial, "Serial"})
	}
	return out
}

// typeLabel is a trigger type as the Type row names it.
// TRLC-LINKS: REQ-DSO-212
func typeLabel(t instrument.TrigType) string {
	switch t { //nolint:exhaustive // default: the name with its first letter up
	case instrument.TrigNthEdge:
		return "Nth edge"
	case instrument.TrigSetupHold:
		return "Setup/hold"
	case instrument.TrigI2C, instrument.TrigSPI, instrument.TrigUART, instrument.TrigCAN, instrument.TrigLIN:
		return strings.ToUpper(t.String())
	}
	n := t.String()
	return strings.ToUpper(n[:1]) + n[1:]
}

// trigTypeRow is the Type row's value.
// TRLC-LINKS: REQ-DSO-212
func trigTypeRow(s *sv) int {
	if _, ok := s.hw.(typeLister); ok && s.st.SerialMode == 0 {
		return halTypeBase + s.st.TrigType
	}
	return trigTypeIndex(&s.st)
}

// setTrigTypeIndex sets the Type, arming the serial trigger on Serial (the
// caller has checked the bus: armSerial) and disarming it on the hardware
// types. A type past the panel's own four is halTypeBase + the type.
// TRLC-LINKS: REQ-DSO-013
func (c *Controller) setTrigTypeIndex(st instrument.Stats, next int) {
	se := c.serialTrig()
	if next == trigSerial && se == nil {
		next = 0 // no serial trigger in this engine: Serial is skipped
	}
	if next == trigSerial {
		c.syncDecodeView(true) // the decode strip shows what the trigger decodes
		c.eng.SetTrigType(0)   // the hardware edge paces captures
		// the match as it stands: no bytes is any byte (of the I2C address set),
		// as the rows say it
		se.SetSerialParams(c.serialBus(se.SerialConfig()))
		se.SetSerialMode(engine.SerialTrigger)
		return
	}
	if st.SerialMode != 0 && se != nil {
		se.SetSerialMode(engine.SerialOff)
	}
	if next >= halTypeBase {
		next -= halTypeBase
	}
	c.eng.SetTrigType(next)
}

// serialBus copies the BUS tab's bus settings into p, keeping its match and
// its I2C address and direction: the engine reads those for I2C only, so a
// bus other than I2C keeps them for when it is I2C again (the I2C address
// row reads the kept value, not in use). The bus is decoded as the BUS
// workspace decodes it (Manchester IEEE and most significant bit first, SPI in
// its bit order); the
// engine measures what the panel does not set (the threshold, SENT's tick
// and nibbles).
// TRLC-LINKS: REQ-DSO-013
func (c *Controller) serialBus(p engine.SerialParams) engine.SerialParams {
	c.mu.Lock()
	defer c.mu.Unlock()
	if serialProto(c.decProto) {
		p.Proto = c.decProto - 1 // the engine's numbering is the panel's less one
	}
	p.ChA, p.ChB = c.decChA, c.decChB
	p.Baud, p.Bits, p.Parity = c.decBaud, 8, parityNone
	p.CPOL, p.CPHA, p.MSB, p.IEEE = c.decCPOL, c.decCPHA, !c.decLSB || c.decProto != framecalc.ProtoSPI, true
	p.HaveThr, p.TickNs, p.Nibbles, p.DataBaud = false, 0, 0, 0
	p.Fine, p.SPIDelayNs = c.decFine, 0
	p.Overdrive = false
	switch c.decProto {
	case framecalc.ProtoModbus: // the framing set, else the one the frames' CRCs showed, RTU's even parity before
		p.Parity = cmp.Or(c.decParity, c.foundLocked().parity, parityEven)
	case framecalc.ProtoCAN: // the data rate set, else the one the frames' CRCs showed (0: the engine's decoder looks for it)
		p.DataBaud = cmp.Or(c.decDataBaud, c.foundLocked().dataBaud)
	case framecalc.ProtoOneWire:
		p.Overdrive = framecalc.OneWireOverdrive(c.decBaud)
	case framecalc.ProtoUART: // the framing detection or the S.BUS layer set
		if c.decParity != "" {
			p.Parity = c.decParity
		}
	}
	p.Inverted = c.invertedLocked()
	if variantProto(c.decProto) {
		p.Bits = c.variantLocked()
	}
	if c.decProto == framecalc.ProtoSPI {
		p.SPIDelayNs = spiDelayOf(c.decDelayAuto, c.decDelayNs, c.spiEyeLocked())
	}
	return p
}

// busFound is what the decoder found of the bus on screen beyond its
// settings, and the settings it read it with: a trigger that waits for the bus
// with one of them on Auto is told what was found.
type busFound struct {
	proto, baud, chA int
	inv              bool
	parity           string // Modbus RTU's framing
	dataBaud         int    // CAN FD's data rate
	bits             int    // the frame's length or the variant (variantProto)
	marks            bool   // the marks' level, as the decoder reads it (Result.Inverted)
}

// variantProto reports a protocol whose decoder tells the length or the variant
// of its frames (Result.FrameBits), which the trigger is laid out by: SIRC's,
// Wiegand's and a T55xx command's length, an RC remote's trits or bits,
// Oregon's version, the PJON mode, the IR code.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214
func variantProto(proto int) bool {
	switch proto {
	case framecalc.ProtoIRSIRC, framecalc.ProtoWiegand, framecalc.ProtoT55xx, framecalc.ProtoRCEncode, framecalc.ProtoOOK,
		framecalc.ProtoPJDL, framecalc.ProtoIRMP:
		return true
	}
	return false
}

// variantLocked is the frame's length or variant in the frames on screen, else
// the one a detection found (0: not known; c.mu).
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214
func (c *Controller) variantLocked() int { return variantOf(c.foundLocked(), c.decBits) }

// variantOf is variantLocked of what was found and set.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214
func variantOf(f busFound, set int) int { return cmp.Or(f.bits, set) }

// invertedLocked is the line's polarity for the trigger: its level at rest, as
// Auto found it or the Line row says, where the bus has that row; else what the
// decoder reads itself (an IR line's marks high, an RC line's low, Miller with
// pauses, a reader's carrier), in the frames on screen or at the detection
// (c.mu).
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214
func (c *Controller) invertedLocked() bool { return marksOf(c.foundLocked(), c.decProto, c.decInv) }

// marksOf is invertedLocked of what was found and set.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214
func marksOf(f busFound, proto int, set bool) bool {
	if f.proto == framecalc.ProtoOff || framecalc.HasPolarity(proto) {
		return set
	}
	return f.marks
}

// busFoundIn is what res, read with these settings, says of the bus.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214
func busFoundIn(proto, baud, chA int, inv bool, res *decode.Result) busFound {
	return busFound{proto: proto, baud: baud, chA: chA, inv: inv, parity: res.Parity, dataBaud: res.DataBaud, bits: res.FrameBits, marks: res.Inverted}
}

// foundLocked is what was found of the bus the settings name, zero when it was
// found with others (c.mu).
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214
func (c *Controller) foundLocked() busFound {
	return c.busFound.of(c.decProto, c.decBaud, c.decChA, c.decInv)
}

// of is f, zero when it was found with settings other than these.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214
func (f busFound) of(proto, baud, chA int, inv bool) busFound {
	if f.proto == proto && f.baud == baud && f.chA == chA && f.inv == inv {
		return f
	}
	return busFound{}
}

// noteBusFound keeps what a decode of the settings s found of the bus: a
// framing or a data rate with its row on Auto, the frames' variant and the
// marks' level. One other than the one kept re-sends the bus to an armed
// trigger. A record that shows none (no frame, or CAN frames at one rate)
// changes nothing, and a variant or a level other than the one kept has to come
// twice in a row: one frame read wrong does not move the trigger.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214
func (c *Controller) noteBusFound(s *sv, res *decode.Result) {
	if !res.OK || framecalc.ProtoOf(res.Proto) != s.decProto {
		return
	}
	now := busFoundIn(s.decProto, s.decBaud, s.decChA, s.decInv, res)
	c.mu.Lock()
	was := c.busFound.of(s.decProto, s.decBaud, s.decChA, s.decInv)
	if s.decProto != framecalc.ProtoModbus || s.decParity != "" || now.parity == "" {
		now.parity = was.parity
	}
	if s.decProto != framecalc.ProtoCAN || s.decDataBaud != 0 || now.dataBaud <= 0 {
		now.dataBaud = was.dataBaud
	}
	if now.bits == 0 || !variantProto(s.decProto) {
		now.bits = was.bits
	}
	if again := now == c.busNext; was.proto != framecalc.ProtoOff && (now.bits != was.bits && was.bits != 0 || now.marks != was.marks) && !again {
		c.busNext = now
		now.bits, now.marks = was.bits, was.marks
	} else {
		c.busNext = busFound{}
	}
	moved := now != c.busFound
	c.busFound = now
	c.mu.Unlock()
	if moved {
		c.job(c.syncSerialBus)
	}
}

// serialProto reports a decoder the serial trigger matches: every one, from
// UART to Wiegand (the packet, line and qualifier FPGA images match the
// buses the general image does not).
// TRLC-LINKS: REQ-DSO-013
func serialProto(proto int) bool {
	return proto >= framecalc.ProtoUART && proto < framecalc.NumProtos
}

// syncSerialBus re-sends the BUS settings to an armed serial trigger, or
// disarms it when decode no longer names a bus (Off).
// TRLC-LINKS: REQ-DSO-013
func (c *Controller) syncSerialBus() {
	se := c.serialTrig()
	if se == nil || c.eng.Snapshot().SerialMode == 0 {
		return
	}
	c.mu.Lock()
	proto := c.decProto
	c.mu.Unlock()
	if !serialProto(proto) {
		se.SetSerialMode(engine.SerialOff)
		return
	}
	se.SetSerialParams(c.serialBus(se.SerialConfig()))
}

// setI2CAddr sets the serial trigger's I2C address (-1 = any).
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-212
func (c *Controller) setI2CAddr(a int) error {
	return c.setI2CSelect(func(p *engine.SerialParams) { p.Addr = clampInt(a, -1, 127) })
}

// setI2CDir sets the direction of the transactions the serial trigger takes:
// 0 write, 1 read, 2 either.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-212
func (c *Controller) setI2CDir(rw int) error {
	return c.setI2CSelect(func(p *engine.SerialParams) { p.RW = clampInt(rw, 0, 2) })
}

// setI2CSelect changes which I2C transactions the serial trigger takes.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-212
func (c *Controller) setI2CSelect(set func(*engine.SerialParams)) error {
	se := c.serialTrig()
	if se == nil {
		return errors.New("no serial trigger in this engine")
	}
	p := se.SerialConfig()
	set(&p)
	se.SetSerialParams(c.serialBus(p)) // a bus other than I2C keeps it for when it is I2C
	return nil
}
