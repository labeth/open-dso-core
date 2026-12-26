// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"math/rand/v2"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
)

// The period AUTO shows a line by: a clock's own, its bursts' gaps aside, and
// two of a data line's shortest bits, off few cycles too.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224
func TestPeriodOfClockAndData(t *testing.T) {
	bits := func(s string) (sig []uint8) {
		for _, b := range s {
			for range 100 {
				sig = append(sig, uint8(60+(b-'0')*130))
			}
		}
		return sig
	}
	for _, x := range []struct {
		name, bits string
		steady     bool
	}{
		{"a clock", "0101010101010101010101", true},
		{"a clock in bursts", "010101010101000000000001010101010100000000", true},
		{"a data line", "100111110011101011000101000101111000000111100100", false},
		{"a few of its cycles", "10011111001110101100010100010", false},
	} {
		var l autoLook
		l.cycles[0], l.pulses[0] = pulsesOf(bits(x.bits), 128, 20, 5e-8) // 5 us a bit
		p, steady := periodOf([]autoLook{l}, 0)
		if math.Abs(p-10e-6) > 1e-7 || steady != x.steady {
			t.Errorf("%s (%d cycles): %.3g s, repeats %v, want 10 us, %v", x.name, len(l.cycles[0]), p, steady, x.steady)
		}
	}
}

// The noise on a slope that fills the capture (a tenth of a 1 kHz cycle at
// 10 us/div) is no frequency, wherever on the cycle the capture lies: AUTO left
// a burst at 200 ns/div, now and then. A square under a rare spike keeps
// its own.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224
func TestNoiseOnASlopeIsNoFrequency(t *testing.T) {
	c, _, _ := newC(t)
	const n, dt = 5000, 20e-9
	r := rand.New(rand.NewPCG(1, 2))
	flat := make([]uint8, n)
	for i := range flat {
		flat[i] = 128
	}
	read := func(at func(i int) float64) float64 {
		sig := make([]uint8, n)
		for i := range sig {
			sig[i] = uint8(min(max(math.Round(at(i)+r.NormFloat64()), 0), 255))
		}
		c.SetFrameSource(func(fn func(*sample.Frame)) {
			fn(&sample.Frame{SampleS: dt, Traces: []sample.Trace{{Codes8: sig, Valid: n}, {Ch: 1, Codes8: flat, Valid: n}}})
		})
		m, _ := c.measureChans()
		if !has(m[0]) {
			return 0
		}
		return m[0].Freq
	}
	const places = 400
	bad := 0
	for k := range places {
		if f := read(func(i int) float64 {
			return 128 + 82*math.Sin(2*math.Pi*(float64(k)/places+float64(i)*dt*1e3))
		}); f > 0 {
			bad++
		}
	}
	if bad > 0 {
		t.Errorf("%d of %d slopes read a frequency", bad, places)
	}
	if f := read(func(i int) float64 {
		if i >= 2500 && i < 2520 {
			return 240
		}
		return 70 + float64(i/50%2)*88
	}); math.Abs(f-500e3) > 5e3 {
		t.Errorf("a 500 kHz square under a rare spike reads %g Hz", f)
	}
}

// slowCaptures is a scope of a square of 100 kHz whose first capture comes after
// first and each next one after every, as on a busy processor.
// TRLC-LINKS: REQ-DSO-137
func slowCaptures(t *testing.T, first, every time.Duration, tdiv float64) *Controller {
	t.Helper()
	c, e, _ := newC(t)
	e.stats.TdivS = tdiv
	e.stats.Running = true
	start := time.Now()
	c.SetFrameSource(func(fn func(*sample.Frame)) {
		since := time.Since(start) - first
		if since < 0 {
			fn(nil)
			return
		}
		const n = 1000
		dt := 10 * e.stats.TdivS / n
		sig := make([]uint8, n)
		for i := range sig {
			sig[i] = uint8(68 + 120*(int(float64(i)*dt*200e3)%2))
		}
		fn(&sample.Frame{Seq: 1 + uint64(since/every), SampleS: dt, Traces: []sample.Trace{{Codes8: sig, Valid: n}, {Ch: 1, Codes8: sig, Valid: n}}})
	})
	return c
}

// Auto decides from the captures it wants however long they take to come, two
// of a timebase whose captures are long themselves, and gives up when none come.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224
func TestAutoCountsCapturesNotTime(t *testing.T) {
	for _, x := range []struct {
		name  string
		every time.Duration
		tdiv  float64
		want  int
	}{
		{"fast", 20 * time.Millisecond, 10e-6, timeLooks},
		{"a busy processor", 2 * time.Second, 10e-6, timeLooks},
		{"a slow timebase", 5 * time.Second, .5, 2},
		{"no more captures", time.Hour, 10e-6, 1},
	} {
		t.Run(x.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := slowCaptures(t, 0, x.every, x.tdiv)
				var swing [maxChans]*measure.Result
				ls, ok := c.looks(make(chan struct{}), timeLooks, 0, 0, &swing)
				if !ok || len(ls) != x.want {
					t.Errorf("%d captures, want %d", len(ls), x.want)
				}
			})
		})
	}
}

// Auto pressed on a scope that has captured nothing yet waits for the first
// capture: it judged nothing and found no signal.
// TRLC-LINKS: REQ-DSO-137
func TestAutoWaitsForTheFirstCapture(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := slowCaptures(t, 8*time.Second, 300*time.Millisecond, 1e-3)
		if !c.firstCapture(make(chan struct{})) || c.frameSeq() == 0 {
			t.Error("the sweep began without a capture")
		}
	})
}

// AUTO on a scope that captures nothing, or no more, puts the settings back and
// says so: it fitted the signal by the last capture, made with the settings
// before, or found none.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func TestAutoEndsWhenNoCapturesCome(t *testing.T) {
	sig := make([]uint8, 1000)
	for i := range sig {
		sig[i] = uint8(68 + 120*(i/50%2))
	}
	for name, f := range map[string]*sample.Frame{
		"never one": nil,
		"no more":   {Seq: 1, CaptureGen: 6, SampleS: 1e-5, Traces: []sample.Trace{{Codes8: sig, Valid: len(sig)}, {Ch: 1, Codes8: sig, Valid: len(sig)}}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, e, _ := newC(t)
				e.stats.TdivS, e.stats.Running, e.stats.CaptureGen = 1e-3, true, 7
				c.SetFrameSource(func(fn func(*sample.Frame)) { fn(f) })
				before := c.eng.Snapshot().TdivS
				start := time.Now()
				c.autoset()
				for c.AutosetBusy() {
					time.Sleep(50 * time.Millisecond)
				}
				if took, most := time.Since(start), map[bool]time.Duration{true: captureGap, false: 5 * time.Second}[f == nil]; took > most+time.Second {
					t.Errorf("AUTO took %v to end, at 1 ms/div, want %v", took, most)
				}
				if got := c.eng.Snapshot().TdivS; got != before {
					t.Errorf("the timebase is %g, want %g as before", got, before)
				}
				c.mu.Lock()
				defer c.mu.Unlock()
				if !c.autoDry {
					t.Error("AUTO does not say that no captures come")
				}
			})
		})
	}
}

// One of AUTO's waits without a capture ends after a few seconds and a few screens
// of the time/div it looks at, and the time an FPGA image takes to load is not
// counted.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func TestAutosWaitIsBoundedByTheTimebase(t *testing.T) {
	for _, x := range []struct {
		tdiv    float64
		loading time.Duration
		want    time.Duration
	}{
		{1e-6, 0, 4 * time.Second},
		{10e-3, 0, 4400 * time.Millisecond},
		{.5, 0, 24 * time.Second},
		{1e-6, 3 * time.Second, 7 * time.Second},
		{1e-6, time.Hour, 14 * time.Second}, // a load that does not end
	} {
		synctest.Test(t, func(t *testing.T) {
			c, e, _ := newC(t)
			e.stats.TdivS, e.stats.Running, e.stats.CaptureGen = x.tdiv, true, 7
			f := smallFrame()
			f.Seq, f.CaptureGen = 1, 6
			t0 := time.Now()
			c.SetFrameSource(func(fn func(*sample.Frame)) {
				e.set(func(st *instrument.Stats) { st.Busy = choose(time.Since(t0) < x.loading, "loading general image", "") })
				fn(f)
			})
			_, dry := c.frameAfter(make(chan struct{}))
			if took := time.Since(t0); !dry || took < x.want-50*time.Millisecond || took > x.want+300*time.Millisecond {
				t.Errorf("%g s/div, loading for %v: dry %v after %v, want %v", x.tdiv, x.loading, dry, took, x.want)
			}
		})
	}
}

// A decision that looks for a quiet line's cycles waits for them for so long
// only: at a capture a second it took half a minute.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224
func TestAutosMoreLooksEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, _, _ := newC(t)
		flat := make([]uint8, 1000)
		t0 := time.Now()
		c.SetFrameSource(func(fn func(*sample.Frame)) {
			fn(&sample.Frame{Seq: 1 + uint64(time.Since(t0)/time.Second), SampleS: 1e-9, Traces: []sample.Trace{{Codes8: flat, Valid: len(flat)}, {Ch: 1, Codes8: flat, Valid: len(flat)}}})
		})
		ls, ok := c.looks(make(chan struct{}), timeLooks, moreLooks, 0, &[maxChans]*measure.Result{})
		if took := time.Since(t0); !ok || len(ls) < timeLooks || took > (timeLooks+2)*time.Second+moreFor {
			t.Errorf("%d captures in %v, not cancelled %v", len(ls), took, ok)
		}
	})
}

// The captures ending after AUTO in SPECTRUM fitted the signal leave the fit
// and its notice.
// TRLC-LINKS: REQ-DSO-224
func TestAutoSpectrumFitStandsWithoutCaptures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, e, _ := newC(t)
		e.stats.Running, e.stats.CaptureGen = true, 7
		f := smallFrame()
		f.Seq, f.CaptureGen = 1, 6
		c.SetFrameSource(func(fn func(*sample.Frame)) { fn(f) })
		t0 := time.Now()
		c.spectrumAuto(make(chan struct{}), &autoResult{})
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.autoDry || time.Since(t0) > captureGap+time.Second {
			t.Errorf("no captures after the fit: AUTO ended dry %v, after %v", c.autoDry, time.Since(t0))
		}
	})
}
