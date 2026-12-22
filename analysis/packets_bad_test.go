// ENGMODEL-OWNER-UNIT: FU-DSO-ANALYSIS

package analysis

import (
	"testing"

	"github.com/labeth/open-dso-core/decode"
)

// badCount is how many packets of r hold an error, of how many.
// TRLC-LINKS: REQ-DSO-214
func badCount(r decode.Result, n int) (bad, all int) {
	ps := Packets(r, n)
	for i := range ps {
		if ps[i].Bad() {
			bad++
		}
	}
	return bad, len(ps)
}

// An error on the wire marks its packet, decoded from the signal: a UART
// frame's stop bit low, its parity wrong, an I2C address and a write byte
// not acknowledged, a CAN frame no node acknowledged, a SENT nibble's
// checksum, a Manchester cell without its edge. The same signals without
// the error mark none.
// TRLC-LINKS: REQ-DSO-214
func TestWireErrorsMarkThePacket(t *testing.T) {
	const spb = 20
	uart := func(parity string, stop int, bad bool) decode.Result {
		w := line(nil, lvHi, 40*spb)
		for i, b := range []byte("Hello") {
			s, wrong := 1, false
			if i == 2 {
				s, wrong = stop, bad
			}
			w = uartFrame(w, b, spb, s, parity, wrong)
			w = line(w, lvHi, 2*spb) // the line back high after a stop bit held low
		}
		w = line(w, lvHi, 40*spb)
		if parity == "" {
			parity = "none"
		}
		return decode.UART(w, 1e-6, decode.UARTCfg{Baud: 1e6 / spb, Bits: 8, Parity: parity})
	}
	i2c := func(addrAck, byteAck bool) decode.Result {
		b := &i2cBus{h: 20}
		b.idle(100)
		b.start()
		b.byte(0x48, addrAck)
		b.byte(0x12, byteAck)
		b.stop()
		b.idle(200)
		return decode.I2C(b.scl, b.sda, 1e-6, decode.I2CCfg{})
	}
	can := func(ack bool) decode.Result {
		w := line(nil, lvHi, 30*spb)
		for _, b := range canFrameBits(0x123, false, []byte{1, 2, 3}, ack) {
			w = line(w, level(b), spb)
		}
		return decode.CANFD(line(w, lvHi, 60*spb), 1e-6, decode.CANFDCfg{DominantLow: true})
	}
	for _, x := range []struct {
		name      string
		good, bad decode.Result
	}{
		{"UART framing", uart("", 1, false), uart("", 0, false)},
		{"UART parity", uart("even", 1, false), uart("even", 1, true)},
		{"I2C address", i2c(true, true), i2c(false, true)},
		{"I2C byte", i2c(true, true), i2c(true, false)},
		{"CAN ACK", can(true), can(false)},
	} {
		if bad, all := badCount(x.good, 1<<20); all == 0 || bad != 0 {
			t.Errorf("%s: the good signal has %d of %d packets bad (%s)", x.name, bad, all, x.good.Error)
		}
		if bad, all := badCount(x.bad, 1<<20); bad != 1 {
			t.Errorf("%s: %d of %d packets marked", x.name, bad, all)
		}
	}
}

// Every decoder's error spans, as the decoders write them (decode's own
// tests hold them to the signals), mark the packet: in the middle of it and
// as the cut-short "!" of the protocols that open with a start marker.
// TRLC-LINKS: REQ-DSO-214
func TestEveryProtocolsErrorsMarkThePacket(t *testing.T) {
	good := []decode.Span{{I0: 100, I1: 110, Kind: "sof"}, {I0: 110, I1: 200, Kind: "data", Val: 0x55, Text: "55"}, {I0: 200, I1: 290, Kind: "data", Val: 0xAA, Text: "AA"}}
	start := func(kind string) []decode.Span {
		s := append([]decode.Span(nil), good...)
		s[0].Kind = kind
		return s
	}
	type kase struct {
		proto string
		spans []decode.Span
		errs  []decode.Span
	}
	fe := func(text string) decode.Span {
		return decode.Span{I0: 290, I1: 380, Kind: "frame-error", Val: 0x7F, Text: text}
	}
	pe := decode.Span{I0: 290, I1: 380, Kind: "parity-error", Val: 0x7F, Text: "7F"}
	nak := decode.Span{I0: 290, I1: 300, Kind: "nak"}
	cases := []kase{
		{"uart", good[1:], []decode.Span{fe("7F"), pe}},
		{"i2c", start("start"), []decode.Span{nak, fe("(no STOP)")}},
		{"canfd", good, []decode.Span{nak, fe("CRC")}},
		{"usbls", start("start"), []decode.Span{fe("STUFF!"), fe("PID"), {I0: 290, I1: 380, Kind: "crc-error"}}},
	}
	for _, p := range []string{"manchester", "flexray", "sent", protoMIL1553} {
		cases = append(cases, kase{p, start("start"), []decode.Span{fe("!")}})
	}
	cases = append(cases, kase{protoARINC429, start("addr"), []decode.Span{fe("!")}})
	cases = append(cases, kase{"cec", good, []decode.Span{nak}}, kase{protoOneWire, good[:1], []decode.Span{nak}})
	for p := range openedFault {
		cases = append(cases, kase{p, good, []decode.Span{fe("7F"), pe, fe("!")}})
	}
	for _, k := range cases {
		if k.proto == "usbls" {
			k.proto = protoUSBLS
		}
		r := decode.Result{OK: true, Proto: k.proto, SPB: 10, Spans: k.spans}
		if bad, all := badCount(r, 1<<20); bad != 0 || all == 0 {
			t.Errorf("%s: %d of %d packets bad without an error", k.proto, bad, all)
		}
		for _, e := range k.errs {
			r.Spans = append(append([]decode.Span(nil), k.spans...), e)
			if bad, all := badCount(r, 1<<20); bad != 1 {
				t.Errorf("%s: a %s %q marks %d of %d packets", k.proto, e.Kind, e.Text, bad, all)
			}
		}
	}
	// no protocol the grouper opens by its start marker is without a fault name (WS281x
	// LEDs send no check: their decoder marks no error)
	for _, p := range []string{
		"lin", "dmx512", "midi", "modbus", protoOneWire, "dht", "cec", "j1850", "irnec", "irsirc", "irrc5", "irrc6",
		"dali", "usbpd", "spdif", "ps2", "swd", protoMDIO, "wiegand", "quad", "stepper", "pwm", "rcencode", "ook", "miller", "morse", "dcf77", "em4100",
		"em4305", "t55xx", "swim", "sdq", "pjdl", "dsi", "qi", protoSDCard, "pdi", "cjtag", "maple", "caliper", "irmp",
	} {
		if openedFault[p] == "" {
			t.Errorf("%s has no fault name: a frame cut short reads as good", p)
		}
	}
}
