// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// TestIRWithLittleIdle: a remote's frame reads with any idle around it, of a
// receiver's active-low line and an emitter's active-high one: with 5 ms each
// side NEC's 9 ms leader is the record's longest run, and the line was read
// upside down. Here and in the browser.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-234, REQ-DSO-073
func TestIRWithLittleIdle(t *testing.T) {
	var nec, sirc, multi jsVecs
	for _, idle := range []float64{2e-3, 5e-3, 8.9e-3, 9.1e-3, 20e-3} {
		for _, high := range []bool{false, true} {
			for _, p := range []string{"NEC", "SIRC", "Samsung", "JVC"} {
				w := synth.NewLine(100e3)
				l := synth.IRLine{W: w, ActiveHigh: high}
				rest := byte(1)
				if high {
					rest = 0
				}
				w.Add(rest, idle)
				var r Result
				want := ""
				switch p {
				case "Samsung": // the leader of 4.5 ms
					synth.IRPulseDistance(l, 4.5e-3, 4.5e-3, append(synth.LSBBits(0x0707, 16), synth.LSBBits(0xFD02, 16)...), 550e-6, 550e-6, 1650e-6, idle)
					c := w.Codes()
					r, want = multi.add(c, nil, 1e-5, nil, IRMP(c, 1e-5, LineCfg{})), "SAMSG32 A707 CFD02"
				case "JVC":
					synth.IRPulseDistance(l, 9e-3, 4.5e-3, append(synth.LSBBits(3, 4), synth.LSBBits(0x17, 12)...), 560e-6, 560e-6, 1690e-6, idle)
					c := w.Codes()
					r, want = multi.add(c, nil, 1e-5, nil, IRMP(c, 1e-5, LineCfg{})), "JVC A3 C17"
				case "NEC":
					synth.NECFrame(l, 4, -1, 8)
					w.Add(rest, idle)
					c := w.Codes()
					r, want = nec.add(c, nil, 1e-5, nil, IRNEC(c, 1e-5, IRCfg{})), "LDR A04 FB C08 F7"
				case "SIRC":
					synth.SIRCFrame(l, 12, 0x15, 1, 0)
					w.Add(rest, idle)
					c := w.Codes()
					r, want = sirc.add(c, nil, 1e-5, nil, IRSIRC(c, 1e-5, IRCfg{})), "SIRC C15 A01"
				}
				if !r.OK || r.Text != want || r.Inverted != high {
					t.Errorf("%s, idle %g ms, active high %v: ok %v inverted %v %q %s", p, idle*1e3, high, r.OK, r.Inverted, r.Text, r.Error)
				}
			}
		}
	}
	nec.check(t)
	sirc.check(t)
	multi.check(t)
}

// TestACutRemoteFrameIsNoOther: a NEC frame the record ends after sixteen bits is
// no JVC frame, wherever in the next bit it ends, and AUTO takes no Samsung frame
// for RC-5, also upside down with little idle around it; RC-5 itself it takes, of
// a receiver that stretches the marks too.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-255, REQ-DSO-214, REQ-DSO-073
func TestACutRemoteFrameIsNoOther(t *testing.T) {
	const dt = 1e-5
	var multi jsVecs
	for _, high := range []bool{false, true} {
		rest := byte(1)
		if high {
			rest = 0
		}
		w := synth.NewLine(1 / dt)
		w.Add(rest, 3e-3)
		synth.NECFrame(synth.IRLine{W: w, ActiveHigh: high}, 4, -1, 8)
		c := w.Codes()
		// the leader, then the sixteen bits of 4 and its inverse: eight 0, eight 1
		at := 3e-3 + 13.5e-3 + 16*560e-6 + 8*560e-6 + 8*1690e-6
		for _, more := range []float64{.1e-3, .3e-3, .5e-3, .7e-3, 1.2e-3, 1.8e-3, 2.2e-3, 2.6e-3} {
			n := int((at + more) / dt)
			r := multi.add(c[:n], nil, dt, nil, IRMP(c[:n], dt, LineCfg{}))
			if r.OK {
				t.Errorf("NEC cut %g ms after its sixteenth bit, active high %v: %s", more*1e3, high, r.Text)
			}
		}
	}
	multi.check(t)

	for _, stretch := range []float64{-150e-6, 0, 150e-6} {
		w := synth.NewLine(1 / dt)
		w.Add(1, 30e-3+889e-6)
		var lv []int // the half bits: a 1 is a space and a mark, a 0 a mark and a space
		for _, b := range []int{1, 1, 0, 0, 0, 1, 0, 1, 1, 1, 0, 1, 0, 1} {
			lv = append(lv, 1-b, b)
		}
		for k := 1; k < len(lv); {
			n := 1
			for k+n < len(lv) && lv[k+n] == lv[k] {
				n++
			}
			if d := float64(n) * 889e-6; lv[k] == 1 {
				w.Add(0, d+stretch)
			} else {
				w.Add(1, d-stretch)
			}
			k += n
		}
		w.Add(1, 30e-3)
		c := w.Codes()
		r := IRRC5(c, dt, IRCfg{})
		s := sliceChannel(c, 0, false)
		if !r.OK || chanceReading(r, &s) {
			t.Errorf("RC-5, marks %g us longer: ok %v (%s), by chance %v", stretch*1e6, r.OK, r.Text, chanceReading(r, &s))
		}
	}
	w := synth.NewLine(1 / dt)
	w.Add(1, 5e-3)
	for range 20 { // another remote's bits, its pulses as long as its short spaces
		w.Add(0, 550e-6)
		w.Add(1, 550e-6)
	}
	w.Add(1, 5e-3)
	c := w.Codes()
	r := IRRC5(c, dt, IRCfg{})
	if s := sliceChannel(c, 0, false); !r.OK || !chanceReading(r, &s) {
		t.Errorf("pulses of 550 us: read %v (%s), by chance %v", r.OK, r.Text, chanceReading(r, &s))
	}
}
