// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/sample"
)

// toneOver is a tone of amp codes over a little noise;
// both channels have it.
// TRLC-LINKS: REQ-DSO-068
func toneOver(amp float64) *sample.Frame {
	c, s := make([]uint8, 4096), uint32(1)
	for i := range c {
		s = s*1664525 + 1013904223
		c[i] = uint8(math.Round(128 + amp*math.Sin(2*math.Pi*float64(i)/10) + float64(s>>24)/255 - .5))
	}
	return &sample.Frame{SampleS: 2e-9, Traces: []sample.Trace{{Codes8: c, Valid: len(c)}, {Ch: 1, Codes8: c, Valid: len(c)}}}
}

// glow is how bright waterfall row r is: its pixels' sum.
// TRLC-LINKS: REQ-DSO-068
func (sg *Spectrogram) glow(r int) (sum int) {
	k := sg.imgRow(r) * sgCols
	for _, c := range sg.img[k : k+sgCols] {
		r, g, b := unrgb(c)
		sum += int(r) + int(g) + int(b)
	}
	return sum
}

// A colour of the waterfall is one level in every row: the noise after a tone
// is switched off is as dark as it was beside the tone, a tone a tenth as
// strong is 20 dB down the scale, and one that outgrows the scale moves the
// rows there are with it.
// TRLC-LINKS: REQ-DSO-068
func TestWaterfallHasOneScale(t *testing.T) {
	sg := NewSpectrogram()
	at := func(r int) uint8 { k := sg.imgRow(r); return sg.lvl[k*sgCols+sgCols/5] } // the tone's column: 50 of 250 MHz
	sg.Push(toneOver(100), 0, 0)
	n := sg.rows
	loud, top := at(0), sg.topDB
	sg.Push(toneOver(0), 0, 0)
	if on, off := sg.glow(n), sg.glow(0); off > on {
		t.Errorf("with the tone off the row's brightness is %d, with it %d", off, on)
	}
	sg.Push(toneOver(10), 0, 0)
	if d := float64(int(loud)-int(at(0))) * sgStepDB; math.Abs(d-20) > 1.5 {
		t.Errorf("a tenth of the tone is %.1f dB down", d)
	}
	if sg.topDB != top {
		t.Errorf("the scale's top went from %g to %g dB with the strong tone in the picture", top, sg.topDB)
	}

	sg = NewSpectrogram()
	sg.Push(toneOver(3), 0, 0)
	alone := sg.glow(0)
	sg.Push(toneOver(100), 0, 0)
	if sg.topDB != top || sg.glow(n) >= alone {
		t.Errorf("a strong tone came: the scale's top is %g dB, want %g; the weak one's row has %d, had %d", sg.topDB, top, sg.glow(n), alone)
	}
	for range sgRows/n + 1 { // the strong rows leave at the bottom
		sg.Push(toneOver(3), 0, 0)
	}
	if sg.glow(0) != alone {
		t.Errorf("the strong row is gone: a row has %d, had %d", sg.glow(0), alone)
	}
}

// With the volts of a code known the levels are dBV, as the marker's and the
// table's; without, dB under the converter's full scale. The two are not mixed.
// TRLC-LINKS: REQ-DSO-068, REQ-DSO-216
func TestWaterfallLevelsAreVolts(t *testing.T) {
	sg := NewSpectrogram()
	peak := func() float64 { return float64(sg.peak[sg.imgRow(0)]) }
	sg.Push(toneOver(100), 0, 0)
	if want := 20 * math.Log10(100./128); math.Abs(peak()-want) > .3 || sg.volts {
		t.Errorf("of full scale: %.2f dB, want %.2f", peak(), want)
	}
	per := sg.rows
	sg.PerCode = .02
	sg.Push(toneOver(100), 0, 0)
	if want := 20 * math.Log10(2/math.Sqrt2); math.Abs(peak()-want) > .3 || !sg.volts {
		t.Errorf("a tone of 2 V: %.2f dBV, want %.2f", peak(), want)
	}
	if sg.rows != per {
		t.Errorf("%d rows, those in dB of full scale among them", sg.rows)
	}
	sg.PerCode = .04 // another V/div: the same volts are the same colour
	was := peak()
	sg.Push(toneOver(50), 0, 0)
	if math.Abs(peak()-was) > .3 || sg.rows != 2*per {
		t.Errorf("the tone at twice the V/div: %.2f dBV, was %.2f (%d rows)", peak(), was, sg.rows)
	}
}

// The waterfall says how old its oldest row is, and draws a line where captures
// were long apart, not between those that come at their usual pace.
// TRLC-LINKS: REQ-DSO-068
func TestWaterfallTellsTime(t *testing.T) {
	sg, now := NewSpectrogram(), time.Unix(1e9, 0)
	sg.Now = func() time.Time { return now }
	gaps := func() (n int) {
		for r := range sg.rows {
			if sg.gap[sg.imgRow(r)] {
				n++
			}
		}
		return n
	}
	for range 5 {
		sg.Push(toneOver(50), 0, 0)
		now = now.Add(200 * time.Millisecond)
	}
	if l := sg.legend(); l.age != 800*time.Millisecond || gaps() != 0 {
		t.Errorf("five captures in 0.8 s: %v old, %d gaps", l.age, gaps())
	}
	per := sg.rows / 5
	now = now.Add(time.Hour)
	sg.Push(toneOver(50), 0, 0)
	if gaps() != 1 || !sg.gap[sg.imgRow(per-1)] {
		t.Errorf("after an hour: %d gaps, under the new capture's rows %v", gaps(), sg.gap[sg.imgRow(per-1)])
	}
	if s := string(appendLong(nil, sg.legend().age)); s != "1 h" {
		t.Errorf("the oldest row is %q old", s)
	}
	m := NewImage565(m800)
	if _, ok := blitSpectrogram(m, sg, 400, sgRows); !ok || at565(m, 0, per) != pack565(cRuler) || at565(m, 0, per+1) == pack565(cRuler) {
		t.Errorf("no line under the new capture's %d rows", per)
	}
	for d, want := range map[time.Duration]string{0: "0 s", 40 * time.Millisecond: "40 ms", 12 * time.Second: "12 s", 3 * time.Minute: "3 min", 2 * time.Hour: "2 h"} {
		if got := string(appendLong(nil, d)); got != want {
			t.Errorf("%v reads %q, want %q", d, got, want)
		}
	}
}

// The spectra of two channels share one scale: a hundredth of the volts is
// drawn 40 dB lower, whatever the V/div they fill the screen at.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
func TestSpectraOfTwoChannelsShareAScale(t *testing.T) {
	f := toneOver(100)
	hud := defaultHUD()
	hud.SampleS = f.SampleS
	hud.Ch[0].VdivV, hud.Ch[1].VdivV = 1, .01
	sf, p := NewImage565(m800), fullPlot
	drawShellFFT(sf, p, f, hud)
	top := func(c Color) int {
		for y := range sf.h {
			for x := range sf.w {
				if at565(sf, x, y) == pack565(c) {
					return y
				}
			}
		}
		return -1
	}
	a, b := top(chanColor(0)), top(chanColor(1))
	if want := 40.0 / (10 * fftDivs) * float64(p.bot-p.top); a < 0 || math.Abs(float64(b-a)-want) > 3 {
		t.Errorf("1 V peaks at row %d, 10 mV at row %d: want it %.0f lower", a, b, want)
	}
}

// The phase at +179° and the next at -179° are neighbours: no line crosses the
// picture between them.
// TRLC-LINKS: REQ-DSO-216
func TestPhaseLineDoesNotCrossTheTurn(t *testing.T) {
	for _, x := range []struct {
		a, b float64
		want bool
	}{{179, -179, false}, {-170, 175, false}, {100, -60, true}, {-90, 90, true}} {
		if phaseJoins(x.a, x.b) != x.want {
			t.Errorf("from %g to %g degrees: a line %v", x.a, x.b, !x.want)
		}
	}
}
