// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// A FlexRay frame of another length than its header says is no good one.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073
func TestFlexRayCutFrameIsFlagged(t *testing.T) {
	var js jsVecs
	frame := flexFrameBytes(0x123, 5, false, false, []int{1, 2, 3, 4, 5, 6, 7, 8})
	for _, cut := range []int{0, 1, 4} {
		r := js.add(flexrayWave([][]int{frame[:len(frame)-cut]}, 20, 8), nil, 5e-9, map[string]any{"bitrate": 10000000},
			FlexRay(flexrayWave([][]int{frame[:len(frame)-cut]}, 20, 8), 5e-9, FlexRayCfg{Bitrate: 10000000}))
		if r.OK != (cut == 0) || strings.Contains(r.Text, "!LEN") != (cut > 0) {
			t.Errorf("%d bytes short: ok %v %q", cut, r.OK, r.Text)
		}
	}
	js.check(t)
}

// A FlexRay frame longer than the record is marked as cut, and its header, whose
// CRC checks, still names the bus: at 1us/div a screen holds a 10 Mbit/s frame's
// first bytes. One with a damaged header names none.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073, REQ-DSO-214
func TestFlexRayFrameLongerThanTheRecordNamesTheBus(t *testing.T) {
	var js jsVecs
	cfg := map[string]any{"bitrate": 10000000}
	for _, bad := range []bool{false, true} {
		frame := flexFrameBytes(0x123, 5, false, false, []int{1, 2, 3, 4, 5, 6, 7, 8})
		if bad {
			frame[1] ^= 4
		}
		whole := flexrayWave([][]int{frame}, 20, 8)
		for bits := 90; bits <= 174; bits += 7 { // from past the header to within the frame's CRC
			w := whole[:20*bits]
			r := js.add(w, nil, 5e-9, cfg, FlexRay(w, 5e-9, FlexRayCfg{Bitrate: 10000000}))
			if len(r.Bytes) < 5 || len(r.Bytes) >= len(frame) {
				t.Fatalf("%d bits hold %d bytes of the frame", bits, len(r.Bytes))
			}
			if r.OK == bad || !strings.Contains(r.Text, "!") {
				t.Errorf("header damaged %v, %d bits of the frame: ok %v %q", bad, bits, r.OK, r.Text)
			}
		}
	}
	js.check(t)
}

// Digital silence on S/PDIF decodes: its subframes, all of zeros.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073, REQ-DSO-235
func TestSPDIFSilence(t *testing.T) {
	var js jsVecs
	for _, sr := range []float64{50e6, 200e6} {
		w := newTimeline(sr)
		w.Add(0, 1e-6)
		spdifStream(w, 48e3, 3, make([][2]int, 20))
		c := w.Codes()
		if r := js.add(c, nil, 1/sr, nil, SPDIF(c, 1/sr, SPDIFCfg{})); !r.OK || len(r.Bytes) < 38 || slices.Max(r.Bytes) != 0 {
			t.Errorf("%g samples a second: ok %v, %d samples (%s)", sr, r.OK, len(r.Bytes), r.Error)
		}
	}
	js.check(t)
}

// An EM4305 command reads with the field off for the data sheet's 14 clocks.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073, REQ-DSO-252
func TestEM4305ShortFieldStops(t *testing.T) {
	var js jsVecs
	for _, off := range []float64{14, 20} {
		w := newTimeline(4e6)
		f := rfidField{W: w, Carrier: true}
		f.On(500 * rfidFC)
		f.Off(55 * rfidFC)
		for _, b := range em4305Bits(2, 5, [4]int{0xDE, 0xAD, 0xBE, 0xEF}, false) {
			if b == 1 {
				f.On(32 * rfidFC)
			} else {
				f.On(18 * rfidFC)
				f.Off(off * rfidFC)
			}
		}
		f.On(400 * rfidFC)
		c := w.Codes()
		if r := js.add(c, nil, 2.5e-7, nil, EM4305(c, 2.5e-7, LineCfg{})); !r.OK || !slices.Equal(r.Bytes, []int{2, 5, 0xDE, 0xAD, 0xBE, 0xEF}) {
			t.Errorf("%g clocks off: ok %v % x %q (%s)", off, r.OK, r.Bytes, r.Text, r.Error)
		}
	}
	js.check(t)
}

// Two PS/2 bytes with no pause between them are two, not a host's request.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073, REQ-DSO-236
func TestPS2WithoutAPause(t *testing.T) {
	var js jsVecs
	for _, gap := range []float64{0, 20e-6, 1e-3} {
		l := newTwoLine(1e6)
		l.Add(1, 1, 1e-3)
		for _, v := range []int{0xF0, 0x1C, 0x5A} {
			ps2Frame(l, v, false, false, 80e-6, gap)
		}
		l.Add(1, 1, 1e-3)
		a, b := l.A.Codes(), l.B.Codes()
		if r := js.add(a, b, 1e-6, nil, PS2(a, b, 1e-6, ClockedCfg{})); !slices.Equal(r.Bytes, []int{0xF0, 0x1C, 0x5A}) || strings.Contains(r.Text, "ACK") {
			t.Errorf("a pause of %g s: % x %q", gap, r.Bytes, r.Text)
		}
	}
	js.check(t)
}

// A SENT record that opens before a long pause pulse reads from the SYNC after it.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073
func TestSENTLongPauseFirst(t *testing.T) {
	var js jsVecs
	for _, pause := range []int{97, 105, 112, 120, 130, 140, 200} {
		c, dt := sentLine(8, pause, []int{9, 10, 11, 12, 13, 14}, []int{8, 7, 9, 13, 6, 12}, []int{15, 14, 9, 8, 7, 6})
		if r := js.add(c, nil, dt, nil, SENT(c, dt, SENTCfg{})); !r.OK || strings.Contains(r.Text, "!") || !strings.HasPrefix(r.Text, "SYNC 0 9 A B C D E") {
			t.Errorf("a pause of %d ticks: ok %v %q", pause, r.OK, r.Text)
		}
	}
	js.check(t)
}

// A LIN response cut after one byte is flagged also where that byte is what the
// checksum of nothing would be.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073, REQ-DSO-231
func TestLINResponseOfOneByte(t *testing.T) {
	const baud, sr = 19200, 1e6
	var js jsVecs
	pid := synth.LINPID(0x12)
	for _, only := range []int{0xFF, 0xFF &^ pid} {
		w := newTimeline(sr)
		w.Idle(1e-3)
		w.Add(0, 13./baud)
		w.Add(1, 1./baud)
		for _, v := range []int{0x55, pid, only} {
			tlUART(w, v, baud, "none", 1)
		}
		w.Idle(1e-3)
		c := w.Codes()
		if r := js.add(c, nil, 1/sr, map[string]any{"baud": baud}, LIN(c, 1/sr, LINCfg{Baud: baud})); r.OK || !strings.Contains(r.Text, "!CK") {
			t.Errorf("a response of %02X alone: ok %v %q", only, r.OK, r.Text)
		}
	}
	js.check(t)
}

// An encoder's lines that jump together count nothing and are flagged; a turning
// encoder is read as ever.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073, REQ-DSO-250
func TestQuadratureJumpOfBothLines(t *testing.T) {
	var js jsVecs
	square := func(per, at int) []uint8 {
		c := make([]uint8, 40*per)
		for i := range c {
			c[i] = 40
			if (i+per-at)%per < per/2 {
				c[i] = 210
			}
		}
		return c
	}
	for _, per := range []int{12, 200} {
		a := square(per, per/3)
		if r := js.add(a, a, 1e-6, nil, Quadrature(a, a, 1e-6, ClockedCfg{})); strings.Trim(r.Text, "! ") != "" || !strings.Contains(r.Text, "!") {
			t.Errorf("period %d, both lines at once: %q", per, r.Text)
		}
		b := square(per, per/3+per/4)
		if r := js.add(a, b, 1e-6, nil, Quadrature(a, b, 1e-6, ClockedCfg{})); !r.OK || strings.Contains(r.Text, "!") {
			t.Errorf("period %d, turning: ok %v %q", per, r.OK, r.Text)
		}
	}
	js.check(t)
}

// A PJON packet without data is whole; one whose end does not check is not good.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073, REQ-DSO-253
func TestPJONEndCRC(t *testing.T) {
	var js jsVecs
	for _, bad := range []bool{false, true} {
		for _, data := range [][]int{nil, {0x48, 0x69}} {
			w := newTimeline(2e6)
			w.Add(0, 500e-6)
			pjdlFrame(w, 1, pjonPacket(5, 0, data, bad), 1e-3)
			c := w.Codes()
			if r := js.add(c, nil, 5e-7, nil, PJDL(c, 5e-7, LineCfg{})); r.OK == bad || strings.Contains(r.Text, "!") != bad {
				t.Errorf("%d data bytes, end CRC wrong %v: ok %v %q", len(data), bad, r.OK, r.Text)
			}
		}
	}
	js.check(t)
}
