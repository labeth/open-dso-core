// ENGMODEL-OWNER-UNIT: FU-DSO-FRAMECALC

// Package framecalc holds the per-frame calculations that both the LCD
// renderer and the panel's workspace tools need: the protocol decode of a
// published frame and its magnitude spectrum. Each is cached by frame
// content, so the decode strip and the BUS packet list, or the FFT plot and
// the SPECTRUM peak table, share one computation per frame instead of
// repeating it per redraw (the ARM renders about 20 times a second).
package framecalc

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
)

// Protocol numbers, shared by the panel's decode setting and the LCD.
// ProtoAuto is no decoder: it asks for the bus to be detected once and its
// protocol and settings filled in (a setup saved when Auto was a decoding
// mode holds it, and loads as that request).
const (
	ProtoOff = iota
	ProtoAuto
	ProtoUART
	ProtoI2C
	ProtoSPI
	ProtoManchester
	ProtoSENT
	ProtoCAN
	ProtoMIL1553
	ProtoARINC429
	ProtoUSB
	ProtoFlexRay
	ProtoLIN
	ProtoDMX
	ProtoMIDI
	ProtoModbus
	ProtoOneWire
	ProtoWS281x
	ProtoDHT
	ProtoCEC
	ProtoJ1850
	ProtoIRNEC
	ProtoIRSIRC
	ProtoIRRC5
	ProtoIRRC6
	ProtoDALI
	ProtoUSBPD
	ProtoSPDIF
	ProtoPS2
	ProtoSWD
	ProtoMDIO
	ProtoWiegand
	ProtoQuad
	ProtoStepper
	ProtoPWM
	ProtoRCEncode
	ProtoOOK
	ProtoMiller
	ProtoMorse
	ProtoDCF77
	ProtoEM4100
	ProtoEM4305
	ProtoT55xx
	ProtoSWIM
	ProtoSDQ
	ProtoPJDL
	ProtoDSI
	ProtoQi
	ProtoSDCard
	ProtoPDI
	ProtoCJTAG
	ProtoMaple
	ProtoCaliper
	ProtoIRMP
	NumProtos
)

// protoNumbers are the protocol numbers by a decode's Proto name.
var protoNumbers = map[string]int{
	"uart": ProtoUART, "i2c": ProtoI2C, "spi": ProtoSPI, "manchester": ProtoManchester,
	"sent": ProtoSENT, "canfd": ProtoCAN, "mil1553": ProtoMIL1553, "arinc429": ProtoARINC429, "usbls": ProtoUSB,
	"flexray": ProtoFlexRay, "lin": ProtoLIN, "dmx512": ProtoDMX, "midi": ProtoMIDI, "modbus": ProtoModbus,
	"onewire": ProtoOneWire, "ws281x": ProtoWS281x, "dht": ProtoDHT, "cec": ProtoCEC, "j1850": ProtoJ1850,
	"irnec": ProtoIRNEC, "irsirc": ProtoIRSIRC, "irrc5": ProtoIRRC5, "irrc6": ProtoIRRC6, "dali": ProtoDALI,
	"usbpd": ProtoUSBPD, "spdif": ProtoSPDIF, "ps2": ProtoPS2, "swd": ProtoSWD, "mdio": ProtoMDIO, "wiegand": ProtoWiegand,
	"quad": ProtoQuad, "stepper": ProtoStepper, "pwm": ProtoPWM, "rcencode": ProtoRCEncode, "ook": ProtoOOK,
	"miller": ProtoMiller, "morse": ProtoMorse, "dcf77": ProtoDCF77, "em4100": ProtoEM4100, "em4305": ProtoEM4305,
	"t55xx": ProtoT55xx, "swim": ProtoSWIM, "sdq": ProtoSDQ, "pjdl": ProtoPJDL, "dsi": ProtoDSI, "qi": ProtoQi,
	"sdcard": ProtoSDCard, "pdi": ProtoPDI, "cjtag": ProtoCJTAG, "maple": ProtoMaple, "caliper": ProtoCaliper,
	"irmp": ProtoIRMP,
}

// ProtoOf is the protocol number of a decode's Proto name (decode.Result's
// "uart", "lin"...), 0 for none.
// TRLC-LINKS: REQ-DSO-018
func ProtoOf(name string) int { return protoNumbers[name] }

// ResultName is the Proto name a decode of protocol p reports ("uart",
// "i2c"...), "" for none.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-241
func ResultName(p int) string {
	for name, n := range protoNumbers {
		if n == p {
			return name
		}
	}
	return ""
}

// TwoLine reports a protocol of two lines (ChA and ChB): I2C, SPI, the
// clocked PS/2, SWD, MDIO and Wiegand, an encoder's or a stepper's pair and
// the clocked SD card, PDI, cJTAG, Maple and caliper buses.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-258
func TwoLine(p int) bool {
	switch p {
	case ProtoI2C, ProtoSPI, ProtoPS2, ProtoSWD, ProtoMDIO, ProtoWiegand, ProtoQuad, ProtoStepper, ProtoSDCard,
		ProtoPDI, ProtoCJTAG, ProtoMaple, ProtoCaliper:
		return true
	}
	return false
}

// DecodeParams selects the decoder and its settings.
type DecodeParams struct {
	Proto      int // ProtoOff..ProtoIRMP
	Baud       int // UART baud, or the bit rate of the bit-rate protocols
	ChA, ChB   int // UART source / I2C SCL / SPI CLK, and I2C SDA / SPI DATA (0 = C1)
	CPOL, CPHA bool
	LSB        bool   // SPI least significant bit first
	Format     string // span text: "hex", "ascii" or "both"
	// DataDelayS is where SPI's data line is read after the clock's
	// sampling edge (0: at the edge, the channels' phase only).
	DataDelayS float64
	// Parity is Modbus RTU's character framing ("even", "odd", "none"; ""
	// the decoder finds it), and a UART's ("" none); Inverted, a line that
	// rests low (HasPolarity).
	Parity   string
	Inverted bool
	// DataBaud is the bit rate a CAN FD bus switches to for its data (0: the
	// decoder finds it).
	DataBaud int
}

// Formats are the span text formats by the decode setting's format index.
var Formats = [3]string{"hex", "ascii", "both"}

// Params are the decode settings as the panel holds them, made into
// DecodeParams. The panel's packet list and the LCD's strip both take them
// from here, so they ask Decode the same question: they share one decode of
// the record (the cache is keyed by the parameters), and the strip reads the
// bytes the list does (the strip without SPI's data delay read a late
// 104 MHz device one bit behind the list).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func Params(proto, baud, dataBaud, chA, chB int, cpol, cpha, lsb bool, format int, spiDelayNs float64, parity string, inverted bool) DecodeParams {
	p := DecodeParams{
		Proto: proto, Baud: baud, ChA: chA, ChB: chB, CPOL: cpol, CPHA: cpha, LSB: lsb,
		Format: Formats[((format%3)+3)%3],
	}
	if proto == ProtoSPI {
		p.DataDelayS = spiDelayNs * 1e-9
	}
	if proto == ProtoModbus || proto == ProtoUART { // the framing the detection or the S.BUS layer set (a UART's 8N1 by default)
		p.Parity = parity
	}
	if proto == ProtoCAN {
		p.DataBaud = dataBaud
	}
	p.Inverted = inverted && HasPolarity(proto)
	return p
}

// HasPolarity reports a decoder that reads a line resting high, or inverted
// one resting low, as it is told: Auto finds which, and the Line row sets it.
// The other decoders have one level or find it themselves.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func HasPolarity(proto int) bool {
	return proto == ProtoUART || proto == ProtoCAN || proto == ProtoFlexRay
}

// decodeKey identifies a frame and the decode settings a cached decode was made for.
type decodeKey struct {
	id, seq bool
	ident   uint64
	valid   int
	sampleS float64
	p       DecodeParams
}

// decodeWork is a decode under way: of a record that is decoded in parts, for
// the view at.
type decodeWork struct {
	key decodeKey
	at  Focus
}

// decodeCache holds the last few decodes: the LCD, the packet list and the
// remote can ask with different settings or frames in turn, and one entry
// would decode the held record again on every display tick.
var decodeCache struct {
	sync.Mutex
	fly  flights[decodeWork, decode.Result]
	e    [4]decodeEntry
	next int
}

// decodeRoom is a place for each decode under way: a few at a time, for a
// dense record's takes megabytes. A cached one takes none.
var decodeRoom = make(chan struct{}, 2)

// flights are the results being worked out outside a cache's lock, by key, so
// that two readers of the same frame share the work and one of another frame,
// or of a cached result, does not wait for it. The cache's lock guards it.
type flights[K comparable, V any] map[K]*flight[V]

// flight is one result being worked out: v once busy is free, if ok. A lock and
// no channel: tests run several scopes in synctest bubbles of one process, and a
// channel made in one of them cannot be waited for in another.
type flight[V any] struct {
	busy sync.Mutex
	v    V
	ok   bool
}

// do is key's result: that of the reader working it out already, or work's,
// which runs without mu. keep stores work's under mu, held at the call and
// not at the return.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func (m *flights[K, V]) do(mu *sync.Mutex, key K, work func() V, keep func(V)) V {
	if f := (*m)[key]; f != nil {
		mu.Unlock()
		f.busy.Lock() // until it is worked out
		v, ok := f.v, f.ok
		f.busy.Unlock()
		if ok {
			return v
		}
		return work() // the other reader panicked: this one's own
	}
	if *m == nil {
		*m = flights[K, V]{}
	}
	f := &flight[V]{}
	f.busy.Lock()
	(*m)[key] = f
	mu.Unlock()
	defer func() {
		mu.Lock()
		delete(*m, key)
		if f.ok {
			keep(f.v)
		}
		mu.Unlock()
		f.busy.Unlock()
	}()
	f.v = work()
	f.ok = true
	return f.v
}

// decodeEntry is one cached decode.
type decodeEntry struct {
	key decodeKey
	at  Focus // what it was decoded for
	res decode.Result
	ok  bool
}

// codes8 is trace ch's codes on the 8-bit view the decoders and the
// spectrum read: 8-bit codes as they are, a wider converter's words mapped
// onto it (decode.Codes8); nil without the trace.
// TRLC-LINKS: REQ-DSO-018
func codes8(f *sample.Frame, ch int) []uint8 {
	if ch < 0 || ch >= len(f.Traces) {
		return nil
	}
	if t := &f.Traces[ch]; t.Format.Storage == sample.U16 {
		return decode.Codes8(t)
	}
	return f.Traces[ch].Codes8
}

// Channel is trace ch's first valid codes on the 8-bit view; the first
// trace's that has codes when ch's is short of them. A channel the record
// does not hold (sample.Trace.Absent) is a flat line, not another's signal.
// TRLC-LINKS: REQ-DSO-018
func Channel(f *sample.Frame, ch, valid int) []uint8 {
	if c := codes8(f, ch); len(c) > 0 && len(c) >= valid {
		return c[:valid]
	}
	if ch >= 0 && ch < len(f.Traces) && f.Traces[ch].Absent() {
		return sample.FlatLine(valid)
	}
	return codes8(f, first(f))[:valid]
}

// first is the index of f's first trace that has codes: C1's, or the first
// channel switched on when C1 is off. 0 when none has.
// TRLC-LINKS: REQ-DSO-018
func first(f *sample.Frame) int {
	for ch := range f.Traces {
		if len(codes8(f, ch)) > 0 {
			return ch
		}
	}
	return 0
}

// Valid clamps a frame's valid-sample count into its first codes (the
// record's length whichever channels are on).
// TRLC-LINKS: REQ-DSO-018
func Valid(f *sample.Frame) int {
	return min(max(f.Len(), 1), len(codes8(f, first(f))))
}

// Captured is the stretch [a, b) of f's valid samples a decode or a spectrum
// reads: a roll view's longest run of captured ones (measure.Range), for what
// lies on the two sides of a gap no capture covered is no one signal; the
// whole record of any other frame.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-018
func Captured(f *sample.Frame) (int, int) {
	valid := Valid(f)
	a, b := measure.Range(f)
	if b == 0 && len(f.Held(0)) != f.Len() {
		return 0, valid // a hand-built frame that states no length
	}
	return min(a, valid), min(b, valid)
}

// Decode decodes f's valid samples (a roll view's longest captured stretch)
// with p, reusing the last result for the
// same frame content and settings: a deep record's decode takes most of a
// second on the ARM, and the strip, the packet list and the eye all need it.
// A zero Seq and Content (a hand-built frame) is never cached. Of a record
// with more than a decode takes it is the part decoded last, or the one about
// the trigger (DecodeAt).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func Decode(f *sample.Frame, p DecodeParams) decode.Result { return DecodeAt(f, p, Focus{}) }

// DecodeAt is Decode for a view of the record: one with more edges or packets
// than a decode takes is decoded where at says, and about it as far as they
// go (decode.Result.Parts).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func DecodeAt(f *sample.Frame, p DecodeParams, at Focus) decode.Result {
	if f == nil || len(codes8(f, first(f))) == 0 || p.Proto == ProtoOff || p.Proto == ProtoAuto {
		return decode.Result{}
	}
	valid := Valid(f)
	key := decodeKey{valid: valid, sampleS: f.SampleS, p: p}
	switch {
	case f.ContentID != 0:
		key.id, key.ident = true, f.ContentID
	case f.Seq != 0:
		key.seq, key.ident = true, f.Seq
	}
	cacheable := key.id || key.seq
	work := func() decode.Result {
		decodeRoom <- struct{}{}
		defer func() { <-decodeRoom }()
		res := decodeParts(f, p, at)
		if f.Content == sample.PeakPairs && f.Flags.Has(sample.Ordered) && !EnvelopeResolves(res) {
			res = decode.Result{Proto: res.Proto, Error: decode.Names[res.Proto] + unresolvedNote}
		}
		return res
	}
	if !cacheable {
		return work()
	}
	decodeCache.Lock()
	for i := range decodeCache.e {
		if c := &decodeCache.e[i]; c.ok && c.key == key && c.serves(at) {
			defer decodeCache.Unlock()
			return c.res
		}
	}
	return decodeCache.fly.do(&decodeCache.Mutex, decodeWork{key, at}, work, func(res decode.Result) {
		slot := slices.IndexFunc(decodeCache.e[:], func(c decodeEntry) bool { return c.ok && c.key == key })
		if slot < 0 {
			slot = decodeCache.next
			decodeCache.next = (decodeCache.next + 1) % len(decodeCache.e)
		} // else one part of a record is held at a time
		decodeCache.e[slot] = decodeEntry{key: key, at: at, res: res, ok: true}
	})
}

// decodeSamples decodes f's samples [from,upto) with p; the result's places
// are the record's.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func decodeSamples(f *sample.Frame, p DecodeParams, from, upto int) decode.Result {
	valid := Valid(f)
	ch := func(c int) []uint8 { return Channel(f, c, valid)[from:upto] }
	var res decode.Result
	switch p.Proto {
	case ProtoUART:
		cfg := decode.UARTCfg{Baud: p.Baud, Format: p.Format, Parity: p.Parity, Inverted: p.Inverted}
		if f.Match != nil && f.TriggerAt >= 0 && f.SampleS > 0 { // the hardware matcher's character fixes the framing
			at := f.TriggerAt + f.Match.EndS/f.SampleS
			cfg.Anchor, cfg.HasAnchor = at-float64(from), at >= float64(from) && at <= float64(upto)
		}
		res = decode.UART(ch(p.ChA), f.SampleS, cfg)
	case ProtoI2C:
		res = decode.I2C(ch(p.ChA), ch(p.ChB), f.SampleS, decode.I2CCfg{Format: p.Format})
	case ProtoSPI:
		cfg := decode.SPICfg{CPOL: p.CPOL, CPHA: p.CPHA, MSB: !p.LSB, Format: p.Format, DataLag: decode.SPIDataLag(p.ChA, f.SampleS), Record: true}
		if f.SampleS > 0 {
			cfg.DataDelay = p.DataDelayS / f.SampleS
		}
		res = decode.SPI(ch(p.ChA), ch(p.ChB), f.SampleS, cfg)
	case ProtoManchester:
		// MSB first, as Auto found it and the web decodes it (LSB first reads
		// 12 34 as 48 2C).
		res = decode.Manchester(ch(p.ChA), f.SampleS, decode.ManchesterCfg{Bitrate: p.Baud, IEEE: true, MSB: true, Format: p.Format})
	case ProtoSENT:
		res = decode.SENT(ch(p.ChA), f.SampleS, decode.SENTCfg{})
	case ProtoCAN:
		res = decode.CANFD(ch(p.ChA), f.SampleS, decode.CANFDCfg{NominalBaud: p.Baud, DataBaud: p.DataBaud, Inverted: p.Inverted})
	case ProtoMIL1553:
		res = decode.MIL1553(ch(p.ChA), f.SampleS, decode.MIL1553Cfg{Bitrate: p.Baud})
	case ProtoARINC429:
		res = decode.ARINC429(ch(p.ChA), f.SampleS, decode.ARINC429Cfg{Bitrate: p.Baud})
	case ProtoUSB:
		res = decode.USBLS(ch(p.ChA), f.SampleS, decode.USBLSCfg{Bitrate: p.Baud})
	case ProtoFlexRay:
		res = decode.FlexRay(ch(p.ChA), f.SampleS, decode.FlexRayCfg{Bitrate: p.Baud, Inverted: p.Inverted})
	default:
		res = decodeMore(p, ch, f.SampleS)
	}
	return spansFrom(decode.CutEdges(res, upto-from), from)
}

// spansFrom is res of a record's samples from at on, its spans in the record's
// own indices.
// TRLC-LINKS: REQ-DSO-018
func spansFrom(res decode.Result, at int) decode.Result {
	if at > 0 {
		for i := range res.Spans {
			res.Spans[i].I0 += at
			res.Spans[i].I1 += at
		}
	}
	return res
}

// decodeMore decodes the protocols beyond the first ten with p's settings;
// ch gives a channel's samples.
// TRLC-LINKS: REQ-DSO-018
func decodeMore(p DecodeParams, ch func(int) []uint8, sampleS float64) decode.Result {
	a := ch(p.ChA)
	ir := decode.IRCfg{Format: p.Format}
	two := decode.ClockedCfg{Format: p.Format}
	switch p.Proto {
	case ProtoLIN:
		return decode.LIN(a, sampleS, decode.LINCfg{Baud: p.Baud, Format: p.Format})
	case ProtoDMX:
		return decode.DMX512(a, sampleS, decode.DMXCfg{Format: p.Format})
	case ProtoMIDI:
		return decode.MIDI(a, sampleS, decode.MIDICfg{Format: p.Format})
	case ProtoModbus:
		return decode.Modbus(a, sampleS, decode.ModbusCfg{Baud: p.Baud, Parity: p.Parity, Format: p.Format})
	case ProtoOneWire:
		return decode.OneWire(a, sampleS, decode.OneWireCfg{Overdrive: OneWireOverdrive(p.Baud), Format: p.Format})
	case ProtoWS281x:
		return decode.WS281x(a, sampleS, decode.WS281xCfg{Format: p.Format})
	case ProtoDHT:
		return decode.DHT(a, sampleS, decode.DHTCfg{Format: p.Format})
	case ProtoCEC:
		return decode.CEC(a, sampleS, decode.CECCfg{Format: p.Format})
	case ProtoJ1850:
		return decode.J1850(a, sampleS, decode.J1850Cfg{Format: p.Format})
	case ProtoIRNEC:
		return decode.IRNEC(a, sampleS, ir)
	case ProtoIRSIRC:
		return decode.IRSIRC(a, sampleS, ir)
	case ProtoIRRC5:
		return decode.IRRC5(a, sampleS, ir)
	case ProtoIRRC6:
		return decode.IRRC6(a, sampleS, ir)
	case ProtoDALI:
		return decode.DALI(a, sampleS, decode.DALICfg{Format: p.Format})
	case ProtoUSBPD:
		return decode.USBPD(a, sampleS, decode.USBPDCfg{Format: p.Format})
	case ProtoSPDIF:
		return decode.SPDIF(a, sampleS, decode.SPDIFCfg{Format: p.Format})
	case ProtoPS2:
		return decode.PS2(a, ch(p.ChB), sampleS, two)
	case ProtoSWD:
		return decode.SWD(a, ch(p.ChB), sampleS, two)
	case ProtoMDIO:
		return decode.MDIO(a, ch(p.ChB), sampleS, two)
	case ProtoWiegand:
		return decode.Wiegand(a, ch(p.ChB), sampleS, two)
	}
	return decodePhys(p, a, ch(p.ChB), sampleS)
}

// decodePhys decodes the sigrok protocols beyond the first thirty on line a
// (and b, the two-line ones'). Each finds its own timing and variant on the
// record (a tag's data rate, an RC code's trits or bytes, a PJON mode, the
// IR protocol), as Auto's detection does.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-258
func decodePhys(p DecodeParams, a, b []uint8, sampleS float64) decode.Result {
	two := decode.ClockedCfg{Format: p.Format}
	lc := decode.LineCfg{Format: p.Format}
	switch p.Proto {
	case ProtoQuad:
		return decode.Quadrature(a, b, sampleS, two)
	case ProtoStepper:
		return decode.Stepper(a, b, sampleS, two)
	case ProtoSDCard:
		return decode.SDCard(a, b, sampleS, two)
	case ProtoPDI:
		return decode.PDI(a, b, sampleS, two)
	case ProtoCJTAG:
		return decode.CJTAG(a, b, sampleS, two)
	case ProtoMaple:
		return decode.Maple(a, b, sampleS, two)
	case ProtoCaliper:
		return decode.Caliper(a, b, sampleS, two)
	}
	line := map[int]func([]uint8, float64, decode.LineCfg) decode.Result{
		ProtoPWM: decode.PWM, ProtoRCEncode: decode.RCEncode, ProtoOOK: decode.OOK,
		ProtoMiller: decode.Miller, ProtoMorse: decode.Morse, ProtoDCF77: decode.DCF77,
		ProtoEM4100: decode.EM4100, ProtoEM4305: decode.EM4305, ProtoT55xx: decode.T55xx,
		ProtoSWIM: decode.SWIM, ProtoSDQ: decode.SDQ, ProtoPJDL: decode.PJDL, ProtoDSI: decode.DSI,
		ProtoQi: decode.Qi, ProtoIRMP: decode.IRMP,
	}[p.Proto]
	if line == nil {
		return decode.Result{}
	}
	return line(a, sampleS, lc)
}

// Detect finds the bus on f's valid samples: the protocol, channel roles and
// settings that decode it best (decode.Autodetect), with the spans in the
// frame's sample indices. It is Auto's search on one frame, run when a
// detection is asked for, never per frame.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214, REQ-DSO-222
func Detect(f *sample.Frame, format string) decode.Result {
	return DetectPair(f, format, [2]int{0, 1})
}

// DetectPair is Detect on the two lines of channels pair: the search is a
// two-line one, so a scope of more channels names the pair it searches,
// and the result's roles (Roles, Src) name scope channels.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214, REQ-DSO-222
func DetectPair(f *sample.Frame, format string, pair [2]int) decode.Result {
	return DetectPairStep(f, format, pair, func() {})
}

// DetectPairStep is DetectPair with step called between the decoders tried: a
// caller that needs the answer no more ends the goroutine there.
// TRLC-LINKS: REQ-DSO-214
func DetectPairStep(f *sample.Frame, format string, pair [2]int, step func()) decode.Result {
	if f == nil || len(codes8(f, first(f))) == 0 {
		return decode.Result{}
	}
	valid := Valid(f)
	from, to := Captured(f)
	if to == from {
		return decode.Result{}
	}
	// Strided: a full Autodetect of a 500 k-sample screen took 14 s on the
	// scope's ARM.
	res, st := decode.AutodetectStep(Channel(f, pair[0], valid)[from:to], Channel(f, pair[1], valid)[from:to], f.SampleS, format, step)
	if pair != [2]int{0, 1} {
		res = onPair(res, pair)
	}
	if k := int(st/f.SampleS + 0.5); k > 1 {
		for i := range res.Spans { // back to the frame's sample indices
			res.Spans[i].I0 *= k
			res.Spans[i].I1 *= k
		}
		res.SPB *= float64(k)
		res.Feature *= float64(k) // a stepper's STEP pulse, a PWM line's narrowest run: samples too
	}
	res = spansFrom(res, from)
	if f.Content == sample.PeakPairs && f.Flags.Has(sample.Ordered) && res.Proto == "off" && res.Error == "no protocol matched" {
		// a bus the envelope cannot resolve is not found either (a 115200 Bd
		// UART at 500us/div matches no protocol there)
		res.Error = "no protocol resolved at this timebase - S/DIV faster, or SINGLE"
	}
	return res
}

// MinEnvelopeFeature is the shortest bus feature, in points, a live envelope
// decodes: well over its (min, max) bucket of two points (a CAN frame of
// ideal edges fails at 2.8 points a bit; a 115200 Bd UART at 500us/div's 3.6
// reads 0A as 02 and 20 as 30).
const MinEnvelopeFeature = 4.0

// EnvelopeResolves reports whether a decode of a live envelope can stand. The
// envelope holds a (min, max) pair per bucket; a line that changes within a
// bucket aliases there (a fast clock reads as a clock of two buckets, its
// data as starts and stops: I2C at 500us/div lists packets of no bytes), so a
// bus whose shortest feature is not well over a bucket is
// not decoded from it.
// TRLC-LINKS: REQ-DSO-214
func EnvelopeResolves(res decode.Result) bool {
	fs := decode.EnvelopeFeatureSamples(res)
	return fs == 0 || fs >= MinEnvelopeFeature
}

// unresolvedNote ends the error of a decode refused on a live envelope that
// does not resolve the bus (EnvelopeResolves, Unresolved).
const unresolvedNote = " not resolved at this timebase - S/DIV faster, or SINGLE"

// Unresolved reports a decode refused because the live envelope does not
// resolve the bus: sampled frames would decode it.
// TRLC-LINKS: REQ-DSO-214
func Unresolved(res decode.Result) bool {
	return !res.OK && strings.HasSuffix(res.Error, unresolvedNote)
}

// ---- spectrum ----

// MaxFFT caps the transform length so a frame's spectrum stays well under
// the render budget on the ARM.
const MaxFFT = 8192

// Window is the spectrum's window function.
type Window int

// The windows. Hann is the default: it parts close tones and keeps a strong
// one from hiding a weak one. FlatTop reads a level right wherever the tone
// falls between two bins (Hann up to 1.4 dB low, Rectangular 3.9) and parts
// tones the least. Rectangular parts two close equal tones the most, and is
// the one for a burst that begins and ends inside the record; the skirts of
// any other tone cover the weak ones.
const (
	Hann Window = iota
	FlatTop
	Rectangular
	NumWindows
)

// WindowNames are the windows' names, in the page's and the screen's words.
var WindowNames = [NumWindows]string{"Hann", "Flat top", "Rectangular"}

// Name is the window's name.
// TRLC-LINKS: REQ-DSO-070
func (w Window) Name() string { return WindowNames[cleanWindow(int(w))] }

// cleanWindow is window n, Hann for a number that is none.
// TRLC-LINKS: REQ-DSO-070
func cleanWindow(n int) Window {
	if n < 0 || n >= int(NumWindows) {
		return Hann
	}
	return Window(n)
}

// specWindow is the window every spectrum is taken with.
var specWindow atomic.Int64

// SetSpectrumWindow chooses the window of every spectrum from here on: the
// screen's trace, its waterfall and its peak table are then of one window. A
// number that is no window is Hann.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
func SetSpectrumWindow(w Window) { specWindow.Store(int64(cleanWindow(int(w)))) }

// spectrumWindow is the window chosen.
// TRLC-LINKS: REQ-DSO-070
func spectrumWindow() Window { return Window(specWindow.Load()) }

// Spec is one channel's windowed magnitude spectrum: the record
// block-mean decimated to N (a power of two, at most MaxFFT) samples, mean
// removed, transformed. Mags is the half spectrum (bin 0 = DC) in code
// units; a sine of amplitude A codes reads A·N/4 at its bin, whatever the
// window: each is scaled to the gain of Hann.
type Spec struct {
	Mags   []float64
	N      int
	Stride int // record samples per transform sample
	// EffNyq is half the rate of what was transformed: the record's, over the
	// samples averaged to a point (of a record resampled onto N, the record's)
	EffNyq float64
	// Mean is the samples (or bucket midpoints) averaged to a transform point. Of 2
	// and up, what the signal holds above SpanHz folds back into it.
	Mean int
	// SpanHz is what the spectrum covers: EffNyq, or a decimated capture's
	// filter bandwidth when lower (Mags then ends there: above it the bins
	// hold the filter's stopband, not the signal). A resampled record's bins
	// end at half its own rate, for above that are only mirror images.
	SpanHz float64
	BinHz  float64
	Win    Window // the window it was taken with
	// RBWHz is the resolution bandwidth: the window's equivalent noise
	// bandwidth (1.5 bins of Hann, 3.8 of the flat top, 1 rectangular)
	RBWHz float64
	Peak  float64 // the largest magnitude, DC excluded
	PeakK int
}

// EnvPair is 2 for a peak-detect envelope, whose values come in (min, max)
// pairs per bucket, else 1.
// TRLC-LINKS: REQ-DSO-070
func EnvPair(f *sample.Frame) int {
	if f.Content == sample.PeakPairs {
		return 2
	}
	return 1
}

// PairStride is the block length that reduces a record to its spectrum
// samples. An envelope's blocks hold whole (min, max) pairs, so each spectrum
// sample is bucket midpoints: transforming the pairs themselves puts their
// alternation at the top of the axis as a rising false spectrum (a UART at
// 10 us/div). A length that splits a pair is cut to the whole pairs in it, so
// the blocks stay inside the record they were counted from: made up to the
// next pair, a record of 3 to a block (7000 samples) was read past its end.
// TRLC-LINKS: REQ-DSO-070
func PairStride(f *sample.Frame, stride int) int {
	p := EnvPair(f)
	return max(stride-stride%p, p)
}

// BlockMeans reduces src to n samples, each the mean of stride consecutive
// samples: a boxcar low-pass ahead of the decimation. Taking every stride-th
// sample instead folded everything above the reduced Nyquist back into the
// plot (a 1 MHz square's harmonics and the 200 MHz interleave spur at stride 2).
// TRLC-LINKS: REQ-DSO-070
func BlockMeans(src []uint8, n, stride int) []float64 {
	out := make([]float64, n)
	blockMeans(out, src, stride)
	return out
}

// blockMeans is BlockMeans into out, every sample of it written.
// TRLC-LINKS: REQ-DSO-070
func blockMeans(out []float64, src []uint8, stride int) {
	stride = max(stride, 1)
	for i := range out {
		sum := 0
		for _, v := range src[i*stride : (i+1)*stride] {
			sum += int(v)
		}
		out[i] = float64(sum) / float64(stride)
	}
}

// twiddles is one FFT level's: h of each, by the recurrence from 1 that every
// block of the level would run.
type twiddles struct{ re, im []float64 }

// fftLevels holds the twiddles of the levels the spectrum's transforms have
// (up to MaxFFT/2 points), made at first use and never changed: a level's
// are the same in a transform of any length, so all lengths share them.
// Full, 64 KB.
var fftLevels [12]atomic.Pointer[twiddles]

// levelTwiddles is the twiddles of level lg, whose blocks are 2<<lg points.
// TRLC-LINKS: REQ-DSO-070
func levelTwiddles(lg int) *twiddles {
	if lg >= len(fftLevels) {
		return makeTwiddles(1 << lg) // longer than any spectrum's: not kept
	}
	if t := fftLevels[lg].Load(); t != nil {
		return t
	}
	t := makeTwiddles(1 << lg)
	fftLevels[lg].Store(t) // two makers at once store equal tables
	return t
}

// makeTwiddles is the h twiddles of a level with blocks of 2h points.
// TRLC-LINKS: REQ-DSO-070
func makeTwiddles(h int) *twiddles {
	t := &twiddles{re: make([]float64, h), im: make([]float64, h)}
	ang := -2 * math.Pi / float64(2*h)
	wr, wi := math.Cos(ang), math.Sin(ang)
	cr, ci := 1.0, 0.0
	for k := range h {
		t.re[k], t.im[k] = cr, ci
		cr, ci = cr*wr-ci*wi, cr*wi+ci*wr
	}
	return t
}

// FFT is an in-place iterative radix-2 Cooley-Tukey transform (len must be
// a power of two).
// TRLC-LINKS: REQ-DSO-070
func FFT(re, im []float64) {
	n := len(re)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	// Each level's twiddles follow one recurrence from 1 at every block's
	// start: made once a level, they are the very values each block made
	// for itself, and the butterflies no longer wait on the recurrence.
	for l, lg := 2, 0; l <= n; l, lg = l<<1, lg+1 {
		tw := levelTwiddles(lg)
		h := l / 2
		wre, wim := tw.re, tw.im
		for i := 0; i < n; i += l {
			ar, ai := re[i:i+h], im[i:i+h]
			br, bi := re[i+h:i+l], im[i+h:i+l]
			br, bi, ai = br[:len(ar)], bi[:len(ar)], ai[:len(ar)]
			wre, wim := wre[:len(ar)], wim[:len(ar)]
			for k := range ar {
				cr, ci := wre[k], wim[k]
				tr := br[k]*cr - bi[k]*ci
				ti := br[k]*ci + bi[k]*cr
				br[k] = ar[k] - tr
				bi[k] = ai[k] - ti
				ar[k] += tr
				ai[k] += ti
			}
		}
	}
}

// fftScratch is the working room of one spectrum of up to MaxFFT points
// (128 KB): its samples and the half-length complex transform. It is lent
// to one computation at a time, and nothing of it is in a result.
type fftScratch struct {
	samples [MaxFFT]float64
	zr, zi  [MaxFFT / 2]float64
}

// fftScratches lends the scratch: one for each spectrum being computed at
// once, dropped by the garbage collector when no spectrum is shown.
var fftScratches = sync.Pool{New: func() any { return new(fftScratch) }}

// Mags windows samples (mean removed; the window SetSpectrumWindow chose),
// transforms them and returns the
// half-spectrum magnitudes and the largest of them, DC excluded (Hann
// leakage at DC would otherwise become a false 0 dB anchor). The samples are
// real: their even and odd ones go through one complex transform of half the
// length, and the window and the unpacking twiddles are tabled per length -
// an 8192-point spectrum took 86 ms on the scope's ARM, two a SPECTRUM frame.
// The transform takes a power of two of sample pairs: any other number has no
// magnitudes.
// TRLC-LINKS: REQ-DSO-070
func Mags(samples []float64) ([]float64, float64, int) {
	half := len(samples) / 2
	if half&(half-1) != 0 {
		return nil, 1e-9, 1
	}
	mags := make([]float64, half)
	if half > MaxFFT/2 { // longer than any spectrum's
		peak, peakK := magsInto(mags, samples, make([]float64, half), make([]float64, half), magsTables(len(samples), spectrumWindow()))
		return mags, peak, peakK
	}
	sc := fftScratches.Get().(*fftScratch) //nolint:forcetypeassert,errcheck // the pool holds nothing else
	peak, peakK := magsInto(mags, samples, sc.zr[:half:half], sc.zi[:half:half], magsTables(len(samples), spectrumWindow()))
	fftScratches.Put(sc)
	return mags, peak, peakK
}

// magsInto is Mags into mags, half as long as samples, as are the working
// rooms zr and zi; tab is the length's table.
// TRLC-LINKS: REQ-DSO-070
func magsInto(mags, samples, zr, zi []float64, tab *magsTable) (float64, int) {
	n := len(samples)
	half := n / 2
	var mean float64
	for _, v := range samples {
		mean += v
	}
	mean /= float64(n)
	for k := range half {
		zr[k] = (samples[2*k] - mean) * tab.win[2*k]
		zi[k] = (samples[2*k+1] - mean) * tab.win[2*k+1]
	}
	FFT(zr, zi)
	peak, peakK := 1e-9, 1
	for k := range half {
		j := half - k // (half-k) mod half, without a division a bin
		if k == 0 {
			j = 0
		}
		er, ei := (zr[k]+zr[j])/2, (zi[k]-zi[j])/2 // the even samples' transform
		or, oi := (zi[k]+zi[j])/2, (zr[j]-zr[k])/2 // the odd samples'
		c, s := tab.cos[k], tab.sin[k]
		mags[k] = hypotFinite(er+c*or+s*oi, ei+c*oi-s*or)
		if k >= 1 && mags[k] > peak {
			peak, peakK = mags[k], k
		}
	}
	return peak, peakK
}

// magsTable is a window and Mags' unpacking twiddles for one length (16
// bytes a sample), never changed once made.
type magsTable struct {
	w             Window
	enbw          float64 // the window's equivalent noise bandwidth, in bins
	win, cos, sin []float64
}

// magsCache keeps the tables of the lengths used last, the latest first: a
// picture needs the record's own and the waterfall rows', of each channel's
// the same. Full, at most 224 KB (8192, 4096 and 2048 samples).
var magsCache struct {
	sync.Mutex
	last [3]*magsTable
}

// magsTables is the table for n samples; one longer than any spectrum's is
// not kept.
// TRLC-LINKS: REQ-DSO-070
func magsTables(n int, w Window) *magsTable {
	if n > MaxFFT {
		return makeMagsTable(n, w)
	}
	magsCache.Lock()
	defer magsCache.Unlock()
	last := &magsCache.last
	for i, t := range last {
		if t != nil && len(t.win) == n && t.w == w {
			copy(last[1:i+1], last[:i])
			last[0] = t
			return t
		}
	}
	t := makeMagsTable(n, w)
	copy(last[1:], last[:])
	last[0] = t
	return t
}

// flatTop are the five cosine terms of the flat top window (the HFT and
// SR785 kind, sidelobes under -90 dB, 0.01 dB of ripple across a bin).
var flatTop = [5]float64{0.21557895, 0.41663158, 0.277263158, 0.083578947, 0.006947368}

// makeMagsTable is the table for n samples through window w, scaled to
// Hann's gain of a half.
// TRLC-LINKS: REQ-DSO-070
func makeMagsTable(n int, w Window) *magsTable {
	t := &magsTable{w: w, win: make([]float64, n), cos: make([]float64, n/2), sin: make([]float64, n/2)}
	for i := range t.win {
		x := 2 * math.Pi * float64(i) / float64(n-1)
		switch w {
		case FlatTop:
			t.win[i] = (flatTop[0] - flatTop[1]*math.Cos(x) + flatTop[2]*math.Cos(2*x) - flatTop[3]*math.Cos(3*x) + flatTop[4]*math.Cos(4*x)) / (2 * flatTop[0])
		case Rectangular:
			t.win[i] = 0.5
		case Hann, NumWindows:
			t.win[i] = 0.5 - 0.5*math.Cos(x)
		}
	}
	var sum, sq float64
	for _, v := range t.win {
		sum += v
		sq += v * v
	}
	t.enbw = float64(n) * sq / (sum * sum)
	for k := range t.cos {
		t.cos[k], t.sin[k] = math.Cos(2*math.Pi*float64(k)/float64(n)), math.Sin(2*math.Pi*float64(k)/float64(n))
	}
	return t
}

// specKey identifies a frame and the spectrum settings a cached spectrum was made for.
type specKey struct {
	id, seq bool
	ident   uint64
	valid   int
	ch      int
	sampleS float64
	pd      bool
	win     Window
}

var specCache struct {
	sync.Mutex
	slot []specSlot // by channel
	fly  flights[specKey, Spec]
}

// specSlot is one channel's cached spectrum.
type specSlot struct {
	key  specKey
	spec Spec
	ok   bool
}

// Spectrum returns channel ch's spectrum of frame f at sampleS seconds per
// sample, cached per channel by frame content. Its Mags are shared by every
// caller and never written again: a caller may keep them, not change them.
// ok is false for a frame without per-sample data (an envelope, peak detect's
// extremes) or too few samples.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
func Spectrum(f *sample.Frame, ch int, sampleS float64) (Spec, bool) {
	p, ok := planSpectrum(f, ch)
	if !ok {
		return Spec{}, false
	}
	key := specKey{valid: p.valid, ch: ch, sampleS: sampleS, pd: f.Content == sample.PeakPairs, win: spectrumWindow()}
	switch {
	case f.ContentID != 0:
		key.id, key.ident = true, f.ContentID
	case f.Seq != 0:
		key.seq, key.ident = true, f.Seq
	}
	work := func() Spec { return p.spectrum(f, key, sampleS) }
	if !key.id && !key.seq {
		return work(), true
	}
	specCache.Lock()
	if ch >= len(specCache.slot) {
		specCache.slot = append(specCache.slot, make([]specSlot, ch+1-len(specCache.slot))...)
	}
	if s := &specCache.slot[ch]; s.ok && s.key == key {
		defer specCache.Unlock()
		return s.spec, true
	}
	return specCache.fly.do(&specCache.Mutex, key, work, func(sp Spec) {
		specCache.slot[ch] = specSlot{key: key, spec: sp, ok: true}
	}), true
}

// spectrum is the plan's spectrum of f, for the channel and window of key.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
func (p specPlan) spectrum(f *sample.Frame, key specKey, sampleS float64) Spec {
	src, step := p.samples(f, key.ch), float64(p.stride)
	sc := fftScratches.Get().(*fftScratch) //nolint:forcetypeassert,errcheck // the pool holds nothing else
	samples := sc.samples[:p.n]
	if p.between {
		resample(samples, src)
		step = float64(p.valid-1) / float64(p.n-1)
	} else {
		blockMeans(samples, src, p.stride)
	}
	// the magnitudes in memory of their own: readers keep them
	sp := specOf(make([]float64, p.n/2), samples, sc, key.win, p, step, sampleS, &f.Cond)
	fftScratches.Put(sc)
	return sp
}

// specPlan is how a channel's record becomes its spectrum's samples.
type specPlan struct {
	from   int // the first record sample read: a roll view's captured stretch starts there
	valid  int // record samples
	n      int // spectrum samples
	stride int // record samples in each
	// between: the record is between two powers of two and is resampled onto
	// the upper one (n), so the transform spans all of it: cutting it to the
	// power below kept half of a 2000-sample screen, one period of a tone
	// shown for two
	between bool
	mean    int // values averaged to each spectrum sample: the stride, in pairs of an envelope
}

// loss is the plan's losses at n points a transform.
// TRLC-LINKS: REQ-DSO-070
func (p specPlan) loss(n int) lossKey {
	if p.between {
		return lossKey{n: n, valid: p.valid}
	}
	return lossKey{n: n, mean: p.mean}
}

// samples is channel ch's samples of f the plan reads.
// TRLC-LINKS: REQ-DSO-070
func (p specPlan) samples(f *sample.Frame, ch int) []uint8 {
	return Channel(f, ch, p.from+p.valid)[p.from:]
}

// planSpectrum is the plan for channel ch of f, false where it has no
// spectrum: a record of extremes holds no samples, and what is between two
// extremes is not the signal (a tone faster than the buckets comes out as one that
// is not there).
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
func planSpectrum(f *sample.Frame, ch int) (specPlan, bool) {
	if f == nil || f.Flags.Has(sample.Envelope) || f.Content == sample.PeakPairs || ch < 0 || ch >= len(f.Traces) || len(codes8(f, ch)) == 0 {
		return specPlan{}, false
	}
	if len(codes8(f, ch)) < Valid(f) {
		return specPlan{}, false
	}
	from, to := Captured(f)
	valid := to - from
	n := 1
	for n*2 <= valid/EnvPair(f) && n < MaxFFT {
		n <<= 1
	}
	if n < 16 {
		return specPlan{}, false
	}
	if EnvPair(f) == 1 && valid > n && 2*n <= MaxFFT {
		return specPlan{from: from, valid: valid, n: 2 * n, stride: 1, mean: 1, between: true}, true
	}
	stride := PairStride(f, valid/n)
	return specPlan{from: from, valid: valid, n: n, stride: stride, mean: stride / EnvPair(f)}, true
}

// specOf is the spectrum of samples through window w, step record samples apart (a resampled
// record's step is not a whole number) at sampleS a record sample, freed of what
// plan p took off its tones, cut at half a resampled record's own rate and at a
// decimated capture's filter bandwidth and freed of its droop (cond). Its magnitudes are
// written into mags, half as long as samples.
// TRLC-LINKS: REQ-DSO-070
func specOf(mags, samples []float64, sc *fftScratch, w Window, p specPlan, step, sampleS float64, cond *sample.Conditioning) Spec {
	n := len(samples)
	tab := magsTables(n, w)
	peak, peakK := magsInto(mags, samples, sc.zr[:n/2], sc.zi[:n/2], tab)
	sp := Spec{Mags: mags, Win: w, N: n, Stride: p.stride, Mean: p.mean, Peak: peak, PeakK: peakK}
	if p.between {
		sp.Mags = mags[:min(n/2, int(float64(n)*step/2))]
	}
	if loss := p.loss(n).loss(); loss != nil {
		for k := range sp.Mags {
			sp.Mags[k] /= loss[k]
		}
		sp.findPeak()
	}
	if sampleS > 0 {
		sp.scale(tab.enbw, sampleS, step, p, cond)
	}
	return sp
}

// scale sets sp's frequencies, of a record of sampleS brought to its points with p,
// step points a sample apart, whose window is enbw bins wide, and what the
// decimation cond tells of did to it.
// TRLC-LINKS: REQ-DSO-070
func (sp *Spec) scale(enbw, sampleS, step float64, p specPlan, cond *sample.Conditioning) {
	sp.EffNyq = 0.5 / sampleS / step
	sp.BinHz = sp.EffNyq / float64(sp.N/2)
	sp.SpanHz, sp.RBWHz = sp.EffNyq, enbw*sp.BinHz
	if p.between {
		sp.EffNyq, sp.SpanHz = 0.5/sampleS, float64(len(sp.Mags))*sp.BinHz
	}
	bw := cond.BandwidthHz
	if rate := cond.DroopHz; rate > 0 {
		if clean := dsp.CIC3Clean * rate; !(bw > 0 && bw < clean) {
			bw = clean
		}
		sp.flatten(rate, bw)
	}
	if bw > 0 && bw < sp.EffNyq {
		sp.cutAt(bw)
	}
}

// flatten divides the droop of a CIC3 decimation to rate samples a second out of the bins
// up to frequency bw: a trace is drawn with it, for the filter that flattens it
// overshoots, but a tone's level is read off a spectrum.
// TRLC-LINKS: REQ-DSO-037, REQ-DSO-070
func (sp *Spec) flatten(rate, bw float64) {
	for k := range sp.Mags {
		f := float64(k) * sp.BinHz
		if f > bw+sp.BinHz {
			break
		}
		sp.Mags[k] /= dsp.CIC3Droop(f, rate)
	}
	sp.findPeak()
}

// findPeak finds the largest bin past DC.
// TRLC-LINKS: REQ-DSO-070
func (sp *Spec) findPeak() {
	sp.Peak, sp.PeakK = 1e-9, 1
	for k := 1; k < len(sp.Mags); k++ {
		if m := sp.Mags[k]; m > sp.Peak {
			sp.Peak, sp.PeakK = m, k
		}
	}
}

// cutAt ends the spectrum at a decimated capture's filter bandwidth bw: past
// it the bins hold nothing (a capture filtered at 4.2 MHz drawn to 15.6 MHz
// shows its harmonics above 4.2 MHz gone).
// TRLC-LINKS: REQ-DSO-070
func (sp *Spec) cutAt(bw float64) {
	kb := min(len(sp.Mags), max(4, int(math.Ceil(bw/sp.BinHz))))
	sp.Mags, sp.SpanHz = sp.Mags[:kb], float64(kb)*sp.BinHz
	sp.findPeak()
}

// RowFFT is the length of a spectrogram row's transform: a 2048-point
// spectrum has 1024 bins, more than the waterfall's columns.
const RowFFT = 2048

// RowBuf is the room SpectrumRows writes its rows into, reused by the next
// call (at most 32 KB: MaxFFT/RowFFT rows). One waterfall owns it.
type RowBuf struct {
	specs []Spec
	mags  []float64
}

// SpectrumRows is channel ch's record of frame f as spectrogram rows, oldest
// first: the record in consecutive stretches, each transformed at RowFFT
// points with the stride and span of the record's own spectrum (Spectrum),
// so one capture paints several rows of the time it spans. A record whose
// spectrum is shorter than two rows' gives that spectrum alone. The rows are
// in buf and hold until the next call with it.
// TRLC-LINKS: REQ-DSO-068, REQ-DSO-070
func SpectrumRows(f *sample.Frame, ch int, sampleS float64, buf *RowBuf) []Spec {
	p, ok := planSpectrum(f, ch)
	if !ok {
		return nil
	}
	n := p.n
	if p.between { // resampled onto the power above: the rows take the one below, as it is
		n /= 2
	}
	out := buf.specs[:0]
	k := n / RowFFT
	if k < 2 {
		full, _ := Spectrum(f, ch, sampleS) // it has a plan, so a spectrum
		out = append(out, full)
		buf.specs = out
		return out
	}
	const bins = RowFFT / 2
	if len(buf.mags) < k*bins {
		buf.mags = make([]float64, k*bins)
	}
	src := p.samples(f, ch)
	p.between = false
	seg, win := RowFFT*p.stride, spectrumWindow()
	sc := fftScratches.Get().(*fftScratch) //nolint:forcetypeassert,errcheck // the pool holds nothing else
	samples := sc.samples[:RowFFT]
	for i := range k {
		blockMeans(samples, src[i*seg:(i+1)*seg], p.stride)
		out = append(out, specOf(buf.mags[i*bins:(i+1)*bins], samples, sc, win, p, float64(p.stride), sampleS, &f.Cond))
	}
	fftScratches.Put(sc)
	buf.specs = out
	return out
}

// onPair restates a two-line search's roles, found on lines C1 and C2, as
// the scope channels pair names.
// TRLC-LINKS: REQ-DSO-214
func onPair(res decode.Result, pair [2]int) decode.Result {
	res.Roles.ChA, res.Roles.ChB = pair[res.Roles.ChA&1], pair[res.Roles.ChB&1]
	if res.Src != "" {
		w := strings.Fields(res.Src)
		for i, t := range w {
			switch t {
			case "C1":
				w[i] = "C" + strconv.Itoa(pair[0]+1)
			case "C2":
				w[i] = "C" + strconv.Itoa(pair[1]+1)
			}
		}
		res.Src = strings.Join(w, " ")
	}
	return res
}

// OneWireOverdrive reports a 1-Wire bit rate as its overdrive speed.
// TRLC-LINKS: REQ-DSO-214
func OneWireOverdrive(baud int) bool { return baud >= 100000 }
