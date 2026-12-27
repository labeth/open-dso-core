// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"math/rand/v2"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// repeatedI2C is a master that sends one acknowledged write (0x24, 55
// AA 0F F0) over and over, gap between a STOP and the next START.
// TRLC-LINKS: REQ-DSO-214
func repeatedI2C(clock, gap float64) []*edgeWave {
	half := .5 / clock
	var scl, sda bitLine
	at := gap
	scl.to(0, 1)
	sda.to(0, 1)
	sda.to(at, 0)
	at += half
	bit := func(v int) {
		scl.to(at, 0)
		sda.to(at+half/2, v)
		scl.to(at+half, 1)
		at += 2 * half
	}
	for _, b := range []int{0x48, 0x55, 0xaa, 0x0f, 0xf0} {
		for _, v := range append(msbFirst(b, 8), 0) {
			bit(v)
		}
	}
	bit(0)
	sda.to(at, 1)
	return []*edgeWave{scl.wave(at), sda.wave(at)}
}

// averagedRig is a scope at tdiv with waves on its channels, whose records are
// the converters' averages over each sample interval, as the fabric reduces
// them; the live view, with no lease running, is their peak-detect envelope.
// TRLC-LINKS: REQ-DSO-214
func averagedRig(t *testing.T, waves []*edgeWave, tdiv float64) (*Controller, *averagedEng) {
	t.Helper()
	const points = 20480
	_, base, fe := newC(t)
	eng := &averagedEng{fakeEng: base}
	c := newCtl(eng, fe, testTdivs, tdiv, t.Logf)
	c.detectSync = true
	r := rand.New(rand.NewPCG(7, 1))
	c.SetFrameSource(func(fn func(*sample.Frame)) {
		tdiv := eng.Snapshot().TdivS
		dt := max(2e-9, 10*tdiv/points)
		t0 := r.Float64() * waves[0].Period
		f := sample.Frame{WinPoints: points, SampleS: dt}
		for ch, w := range waves {
			codes := make([]uint8, points)
			for i, x := range w.mean(t0, dt, 5e-9, points) {
				codes[i] = uint8(math.Round(87 + 82*x + .5*r.NormFloat64()))
			}
			f.Traces = append(f.Traces, sample.Trace{Ch: ch, Codes8: codes, Valid: points})
		}
		if !eng.leased.Load() {
			f = *envelope2(&f, 8)
		}
		f.Snapshot.TdivS = tdiv
		fn(&f)
	})
	c.setTdivNearest(tdiv)
	return c, eng
}

// averagedEng is an engine that serves whole records while any view is leased.
type averagedEng struct {
	*fakeEng
	leased atomic.Bool
}

// TRLC-LINKS: REQ-DSO-214
func (e *averagedEng) LeaseSampleView(d time.Duration) { e.leased.Store(d > 0) }

// TRLC-LINKS: REQ-DSO-214
func (e *averagedEng) LeaseDecodeView(d time.Duration) { e.leased.Store(d > 0) }

// BUS's Auto-detect row names what the AUTO key names, from any timebase: a
// 200 kHz I2C bus that sends message after message, 4 us between them, was SPI
// from 2 us/div and from 50 ms/div, its messages averaged at 20 ms/div into the
// pulses of a slow clock.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func TestDetectNamesABackToBackI2CFromAnyTimebase(t *testing.T) {
	for _, tdiv := range []float64{2e-6, 500e-6, 50e-3} {
		for _, key := range []bool{false, true} {
			synctest.Test(t, func(t *testing.T) {
				c, _ := averagedRig(t, repeatedI2C(200e3, 4e-6), tdiv)
				if key {
					c.mu.Lock()
					c.ui.ws = wsview.Bus
					c.mu.Unlock()
					press(t, c, "auto")
				} else {
					c.runDetect()
				}
				if s := c.snap(); s.decProto != framecalc.ProtoI2C || s.decChA != 0 || s.decChB != 1 {
					t.Errorf("from %s/div, AUTO key %v: protocol %d on %d/%d, want I2C on C1/C2 (%q)", si(tdiv, "s"), key, s.decProto, s.decChA, s.decChB, s.ui.notice)
				}
			})
		}
	}
}

// A clocked bus named on a slow record is withdrawn when its lines change far
// faster on a screen of its clock, and stands when they do not.
// TRLC-LINKS: REQ-DSO-214
func TestSlowFindOfAFasterBusIsWithdrawn(t *testing.T) {
	c, _ := averagedRig(t, repeatedI2C(200e3, 4e-6), 20e-3)
	spi := look{found: true, sampleS: 12.2e-6, res: decode.Result{OK: true, Proto: "spi", SPB: 19.4, Roles: decode.Roles{ChA: 0, ChB: 1}}}
	if !c.fasterThan(spi) {
		t.Error("SPI of a 118 us half clock over a 200 kHz I2C bus stands")
	}
	c, _ = averagedRig(t, repeatedI2C(4e3, 200e-6), 20e-3)
	i2c := look{found: true, sampleS: 12.2e-6, res: decode.Result{OK: true, Proto: "i2c", SPB: 20.5, Roles: decode.Roles{ChA: 0, ChB: 1}}}
	if c.fasterThan(i2c) {
		t.Error("a 4 kHz I2C bus is withdrawn")
	}
}
