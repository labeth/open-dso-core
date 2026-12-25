// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// canFDTestData is n bytes with runs that need stuff bits among them.
// TRLC-LINKS: REQ-DSO-018
func canFDTestData(n int) []int {
	d := make([]int, n)
	for i := range d {
		d[i] = (i*91 + 17) & 0xff
		if i%5 == 3 {
			d[i] = 0xff * (i & 1)
		}
	}
	return d
}

// TestCANFDExtendedFrameIsFD: a CAN FD frame with a 29-bit identifier reads
// as FD, its length code and CRC as FD's, here and in the browser: the bit
// after its RRS is FDF, not a reserved one.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073
func TestCANFDExtendedFrameIsFD(t *testing.T) {
	const sr, baud = 25e6, 500e3
	var js jsVecs
	for _, n := range []int{8, 64} {
		data := canFDTestData(n)
		// the same rate in both phases: BRS alone tells no other time
		w := synth.NewLine(sr)
		w.Idle(20 / baud)
		synth.CANFDSwitch(w, synth.CANFDSwitched{ID: 0x12345678, Ext: true, Data: data, Nominal: baud, Rate: baud, SP: 0.8, DataSP: 0.8, Trail: 20})
		r := js.add(w.Codes(), nil, 1/sr, map[string]any{"nominalBaud": 500000}, CANFD(w.Codes(), 1/sr, CANFDCfg{NominalBaud: 500000}))
		if !strings.HasPrefix(r.Text, "XID:12345678 FD ") || !slices.Equal(r.Bytes, data) || strings.Contains(r.Text, "!") || !strings.HasSuffix(r.Text, "ACK") {
			t.Errorf("%d bytes: %s", n, r.Text)
		}
	}
	js.check(t)
}

// TestCANFDRateSwitch: a CAN FD frame that switches its bit rate at BRS's
// sample point, wherever that lies, decodes to its bytes, CRC and ACK with
// no data rate given - the rate is found and told - and with it given; from
// an error-active or error-passive sender, of either identifier length,
// acknowledged on time, late or not at all; here and in the browser.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073
func TestCANFDRateSwitch(t *testing.T) {
	const sr = 50e6
	var js jsVecs
	for _, rate := range [][2]float64{{500e3, 2e6}, {500e3, 5e6}, {1e6, 8e6}, {250e3, 1e6}, {500e3, 4e6}, {500e3, 500e3}} {
		for _, sp := range []float64{0.6, 0.7, 0.75, 0.8, 0.875, 1} {
			for k, f := range []synth.CANFDSwitched{
				{ID: 0x123, Data: canFDTestData(8)},
				{ID: 0x18DAF110, Ext: true, Data: canFDTestData(20), Passive: true},
				{ID: 0x7FF, Data: nil, NACK: true, Passive: true},
				{ID: 0x001, Data: canFDTestData(3), AckLate: 0.6 / rate[0]},
			} {
				f.Nominal, f.Rate, f.SP, f.DataSP, f.Trail = rate[0], rate[1], sp, sp, 15
				w := synth.NewLine(sr)
				w.Idle(20 / rate[0])
				synth.CANFDSwitch(w, f)
				synth.CANFDSwitch(w, f)
				c := w.Codes()
				id := fmt.Sprintf("ID:%X", f.ID)
				if f.Ext {
					id = "X" + id
				}
				for _, given := range []int{0, int(rate[1])} {
					r := js.add(c, nil, 1/sr, map[string]any{"nominalBaud": rate[0], "dataBaud": given},
						CANFD(c, 1/sr, CANFDCfg{NominalBaud: int(rate[0]), DataBaud: given}))
					name := fmt.Sprintf("%g/%g sample point %g frame %d, rate given %d", rate[0], rate[1], sp, k, given)
					if !slices.Equal(r.Bytes, append(append([]int{}, f.Data...), f.Data...)) || strings.Contains(r.Text, "!") {
						t.Errorf("%s: %s", name, r.Text)
						continue
					}
					end := "ACK"
					if f.NACK {
						end = "NAK"
					}
					if n := strings.Count(r.Text, id+" FD BRS "+canRateText(rate[1])+" DLC:"); n != 2 || strings.Count(r.Text, end) != 2 {
						t.Errorf("%s: %s", name, r.Text)
					}
					if d := float64(r.DataBaud) - rate[1]; d > 1 || d < -1 {
						t.Errorf("%s: data rate %d", name, r.DataBaud)
					}
				}
			}
		}
	}
	js.check(t)
}

// TestCANFDRateSwitchAutoNominal: with neither rate given, a bus of frames
// that switch their rate, whose edges are mostly the data phase's, finds
// both.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073
func TestCANFDRateSwitchAutoNominal(t *testing.T) {
	const sr = 50e6
	var js jsVecs
	for _, rate := range [][2]float64{{500e3, 2e6}, {250e3, 2e6}, {1e6, 5e6}, {125e3, 500e3}} {
		w := synth.NewLine(sr)
		w.Idle(20 / rate[0])
		var want []int
		for k := range 3 {
			f := synth.CANFDSwitched{ID: 0x100 + k, Data: canFDTestData(8 + 4*k), Nominal: rate[0], Rate: rate[1], SP: 0.8, DataSP: 0.7, Trail: 20}
			want = append(want, f.Data...)
			synth.CANFDSwitch(w, f)
		}
		r := js.add(w.Codes(), nil, 1/sr, nil, CANFD(w.Codes(), 1/sr, CANFDCfg{}))
		if !slices.Equal(r.Bytes, want) || r.Baud != int(rate[0]) || r.DataBaud != int(rate[1]) || strings.Contains(r.Text, "!") {
			t.Errorf("%g/%g: read as %d/%d: %s", rate[0], rate[1], r.Baud, r.DataBaud, r.Text)
		}
	}
	js.check(t)
}

// TestCANFDUnknownDataRateIsMarked: a frame that switches to a rate that is
// not known (none of the usual ones, or too fast for the record) shows its
// identifier and a mark, and no byte made up for the rest; a classic frame
// after it decodes; and a frame the record's end cuts in its data takes the
// rate of a whole one, so nothing is marked.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073
func TestCANFDUnknownDataRateIsMarked(t *testing.T) {
	const nom = 500e3
	var js jsVecs
	for _, tc := range []struct{ sr, rate float64 }{{50e6, 3.4e6}, {5e6, 2e6}} {
		w := synth.NewLine(tc.sr)
		w.Idle(20 / nom)
		f := synth.CANFDSwitched{ID: 0x321, Data: canFDTestData(16), Nominal: nom, Rate: tc.rate, SP: 0.8, DataSP: 0.8, Trail: 20}
		synth.CANFDSwitch(w, f)
		wire, _, _ := synth.CANWire(synth.CANFrame{ID: 0x55, DLC: 2, Data: []int{0xAB, 0xCD}})
		synth.WireBits(w, nom, 0, 20, wire)
		r := js.add(w.Codes(), nil, 1/tc.sr, map[string]any{"nominalBaud": nom}, CANFD(w.Codes(), 1/tc.sr, CANFDCfg{NominalBaud: nom}))
		if !strings.HasPrefix(r.Text, "ID:321 FD BRS DATA RATE? ID:55 DLC:2 AB CD CRC:") || !slices.Equal(r.Bytes, []int{0xAB, 0xCD}) || r.DataBaud != 0 {
			t.Errorf("%g at %g samples a second: data rate %d: %s", tc.rate, tc.sr, r.DataBaud, r.Text)
		}
	}
	js.check(t)
}
