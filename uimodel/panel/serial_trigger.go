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
		p := se.SerialConfig()
		if len(p.Bytes) == 0 && len(p.Pattern) == 0 { // never armed: 55, any I2C address/direction
			p.Bytes, p.Addr, p.RW = []int{0x55}, -1, 2
		}
		se.SetSerialParams(c.serialBus(p))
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
	p.Inverted, p.Overdrive = false, false
	switch c.decProto {
	case framecalc.ProtoModbus: // the framing set, else the one the frames' CRCs showed, RTU's even parity before
		p.Parity = cmp.Or(c.decParity, c.foundLocked().parity, parityEven)
	case framecalc.ProtoCAN: // the data rate set, else the one the frames' CRCs showed (0: the engine's decoder looks for it)
		p.DataBaud = cmp.Or(c.decDataBaud, c.foundLocked().dataBaud)
	case framecalc.ProtoIRNEC, framecalc.ProtoIRSIRC, framecalc.ProtoIRRC5, framecalc.ProtoIRRC6, framecalc.ProtoDALI,
		framecalc.ProtoIRMP, framecalc.ProtoDSI:
		p.Inverted = c.decInv // marks at the high level, as detected
	case framecalc.ProtoRCEncode, framecalc.ProtoMorse, framecalc.ProtoDCF77:
		p.Inverted = c.decInv // marks at the low level, as detected
	case framecalc.ProtoEM4305, framecalc.ProtoT55xx:
		p.Inverted = c.decInv // the reader's carrier itself, not its envelope
	case framecalc.ProtoOneWire:
		p.Overdrive = c.decBaud >= 100000
	case framecalc.ProtoUART: // the framing detection or the S.BUS layer set
		if c.decParity != "" {
			p.Parity = c.decParity
		}
	}
	if framecalc.HasPolarity(c.decProto) {
		p.Inverted = c.decInv // the line's level at rest, as Auto found it or the Line row says
	}
	switch c.decProto {
	case framecalc.ProtoIRSIRC, framecalc.ProtoWiegand, framecalc.ProtoT55xx:
		p.Bits = c.decBits // the frame length sets the units' widths
	case framecalc.ProtoRCEncode, framecalc.ProtoOOK, framecalc.ProtoPJDL, framecalc.ProtoIRMP:
		p.Bits = c.decBits // the variant detected: trits or bytes, Oregon's version, the PJON mode, the IR protocol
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
}

// busFoundIn is what res, read with these settings, says of the bus.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214
func busFoundIn(proto, baud, chA int, inv bool, res *decode.Result) busFound {
	return busFound{proto: proto, baud: baud, chA: chA, inv: inv, parity: res.Parity, dataBaud: res.DataBaud}
}

// foundLocked is what was found of the bus the settings name, zero when it was
// found with others (c.mu).
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214
func (c *Controller) foundLocked() busFound {
	if f := c.busFound; f.proto == c.decProto && f.baud == c.decBaud && f.chA == c.decChA && f.inv == c.decInv {
		return f
	}
	return busFound{}
}

// noteBusFound keeps what a decode of the settings s found of the bus; a
// framing or a data rate other than the one kept, with its row on Auto,
// re-sends the bus to an armed trigger. A record that shows none (no frame, or
// CAN frames at one rate) changes nothing.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214
func (c *Controller) noteBusFound(s *sv, res *decode.Result) {
	modbus, can := s.decProto == framecalc.ProtoModbus && s.decParity == "", s.decProto == framecalc.ProtoCAN && s.decDataBaud == 0
	if !res.OK || (!modbus || res.Parity == "") && (!can || res.DataBaud <= 0) {
		return
	}
	now := busFoundIn(s.decProto, s.decBaud, s.decChA, s.decInv, res)
	c.mu.Lock()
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
	se := c.serialTrig()
	if se == nil {
		return errors.New("no serial trigger in this engine")
	}
	p := se.SerialConfig()
	p.Addr = clampInt(a, -1, 127)
	se.SetSerialParams(c.serialBus(p)) // a bus other than I2C keeps it for when it is I2C
	return nil
}
