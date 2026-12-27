// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"math/rand/v2"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"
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
	_, base, fe := newC(t)
	eng := &averagedEng{fakeEng: base}
	c := newCtl(eng, fe, testTdivs, tdiv, t.Logf)
	c.detectSync = true
	r := rand.New(rand.NewPCG(7, 1))
	c.SetFrameSource(func(fn func(*sample.Frame)) {
		tdiv := eng.Snapshot().TdivS
		points := 20480
		dt := max(2e-9, 10*tdiv/float64(points))
		decim := int(dt / 2e-9)
		if eng.raw.Load() && eng.fineS > 0 {
			points, dt = 200000, eng.fineS
		}
		t0 := r.Float64() * waves[0].Period
		f := sample.Frame{WinPoints: points, SampleS: dt, AcqDecim: decim}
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
	raw    atomic.Bool  // a full-rate lease runs
	fineS  float64      // the sample interval the memory holds under one, 0: the view's
	sets   atomic.Int32 // the times the timebase was set
}

// TRLC-LINKS: REQ-DSO-214
func (e *averagedEng) LeaseSampleView(d time.Duration) { e.leased.Store(d > 0) }

// TRLC-LINKS: REQ-DSO-214
func (e *averagedEng) LeaseDecodeView(d time.Duration) {
	e.leased.Store(d > 0)
	e.raw.Store(d > 0)
}

// SetTdiv counts the settings.
// TRLC-LINKS: REQ-DSO-214
func (e *averagedEng) SetTdiv(tdiv float64) (instrument.Timebase, bool) {
	e.sets.Add(1)
	return e.fakeEng.SetTdiv(tdiv)
}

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

// Auto-detect on a stopped scope searches the stopped record, in about a second,
// at its own rate where the memory holds more than the view: the time/div stays,
// and with no bus in it the answer says what would show one, not that a signal
// its samples average flat is too small.
// TRLC-LINKS: REQ-DSO-214
func TestDetectOnAStoppedScopeKeepsTheRecord(t *testing.T) {
	for _, q := range []struct {
		name  string
		tdiv  float64
		fineS float64
		found bool
	}{
		{"fast SPI averaged away", 50e-3, 0, false},
		{"and at 10 ms/div", 10e-3, 0, false},
		{"held finer in the memory", 1e-3, 32e-9, true},
	} {
		synctest.Test(t, func(t *testing.T) {
			c, eng := averagedRig(t, pausedSPI(1e6, 20e-6, 0x4b), q.tdiv)
			c.detectSync = false
			eng.fineS = q.fineS
			eng.SetRunning(false)
			sets, t0 := eng.sets.Load(), time.Now()
			c.runDetect()
			took := time.Since(t0)
			s := c.snap()
			if n := eng.sets.Load() - sets; n != 0 || s.st.TdivSet() != q.tdiv {
				t.Errorf("%s: the time/div was set %d times, now %g", q.name, n, s.st.TdivSet())
			}
			if took > 2*time.Second {
				t.Errorf("%s: %v", q.name, took)
			}
			if found := s.decProto == framecalc.ProtoSPI; found != q.found || !q.found && s.decProto != framecalc.ProtoOff {
				t.Errorf("%s: protocol %d (%q)", q.name, s.decProto, s.ui.notice)
			}
			if !q.found && (len(s.ui.notice) > 100 || !strings.Contains(s.ui.notice, "Run") || !strings.Contains(s.ui.notice, "time/div")) {
				t.Errorf("%s: says %q", q.name, s.ui.notice)
			}
		})
	}
}

// A name stands when its frames' checks held or another capture reads it too, and
// a later look's weaker find replaces none: a guess that no capture repeats is
// withdrawn, frames read once stand while the lines are still.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func TestABusIsNamedOnlyWhenConfirmed(t *testing.T) {
	guess := decode.Result{OK: true, Proto: "spi", SPB: 1000, Bytes: make([]int, 12), Roles: decode.Roles{ChB: 1, ModeGuess: true}}
	told := guess
	told.Roles.ModeGuess = false
	few := told
	few.Bytes = few.Bytes[:2]
	swd := decode.Result{OK: true, Proto: "swd", SPB: 1000, Cover: 0.85, Roles: decode.Roles{ChB: 1}}
	can := decode.Result{OK: true, Proto: "canfd", SPB: 1000}
	caliper := decode.Result{OK: true, Proto: "caliper", SPB: 1000, Bytes: make([]int, 3), Roles: decode.Roles{ChB: 1}} // 24 clocks, no check
	if replaces(swd, told) || replaces(swd, guess) || replaces(guess, told) || !replaces(told, guess) || !replaces(can, told) || !replaces(told, told) {
		t.Error("the order of evidence: SWD by chance, a guess, frames, checks")
	}
	var still bitLine
	still.to(0, 0)
	waves := map[string][]*edgeWave{"squares": squares(200e3, 5), "half": squares(100e3, 5), "still": {still.wave(1), still.wave(1)}, "one": {squares(200e3, 5)[1], still.wave(1)}}
	for _, q := range []struct {
		name, lines string
		find        decode.Result
		again       int // the look after it that reads the bus again, 0: none
		want        bool
		none        bool // no capture comes
	}{
		{"a guess never read again", "squares", guess, 0, false, false},
		{"a guess read again", "squares", guess, 2, true, false},
		{"frames never read again on lines that move", "squares", told, 0, false, false},
		{"a guess on lines gone still", "still", guess, 0, false, false},
		{"frames on lines gone still", "still", told, 0, true, false},
		{"frames beside a line gone still", "one", told, 0, true, false},
		{"checked frames", "squares", can, 0, true, false},
		{"a byte or two on lines gone still", "still", few, 0, true, false},
		{"frames of a record that held twice as much", "half", told, 0, true, false},
		{"a caliper never read again on lines gone still", "still", caliper, 0, false, false},
		{"a caliper read again", "squares", caliper, 3, true, false},
		{"a caliper with no capture after it", "squares", caliper, 0, false, true},
		{"a guess with no capture after it", "squares", guess, 0, false, true},
		{"checked frames with no capture after them", "squares", can, 0, true, true},
		{"frames with no capture after them", "squares", told, 0, true, true},
	} {
		c, _ := averagedRig(t, waves[q.lines], 10e-6)
		if q.none {
			c.SetFrameSource(func(fn func(*sample.Frame)) { fn(nil) })
		}
		n := 0
		got, _ := c.confirmed(q.find, 5e-9, [maxChans]int{35, 180}, func() (decode.Result, float64, bool) {
			n++
			if n == q.again {
				return q.find, 5e-9, true
			}
			return decode.Result{}, 5e-9, false
		})
		if got != q.want {
			t.Errorf("%s: confirmed %v", q.name, got)
		}
	}
}

// An SPI bus that reads as SWD in one capture of a few keeps its name: a search on
// the unit read SPI twice, then two SWD transfers whose parities held by chance, and
// named SWD. An SWD bus that reads as SPI once is SWD.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func TestOneSWDReadingOutweighsNoSPI(t *testing.T) {
	spi := decode.Result{OK: true, Proto: "spi", SPB: 1000, Bytes: make([]int, 40), Roles: decode.Roles{ChA: 1}}
	few := spi
	few.Bytes = few.Bytes[:8]
	swd := decode.Result{OK: true, Proto: "swd", SPB: 1000, Cover: 0.9, Roles: decode.Roles{ChA: 1}}
	for _, req := range []string{"RDP4", "RAPC"} {
		for _, text := range []string{req, "OK", "09E0403A"} {
			swd.Spans = append(swd.Spans, decode.Span{Text: text, Kind: "data"})
		}
	}
	if !decode.SWDProven(swd) {
		t.Fatal("two different transfers whose parities hold")
	}
	none := decode.Result{}
	for _, q := range []struct {
		looks []decode.Result // the last again and again
		want  string
	}{
		{[]decode.Result{none, none, few, spi, swd, none}, "spi"},
		{[]decode.Result{none, none, few, spi, swd, swd, spi, spi}, "spi"},
		{[]decode.Result{none, none, swd, spi, spi}, "spi"},
		{[]decode.Result{none, none, spi, swd}, "swd"},
		{[]decode.Result{none, none, swd, spi, swd}, "swd"},
	} {
		c, _ := averagedRig(t, squares(200e3, 5), 500e-6)
		n := 0
		r, _, ok, _, _ := c.findConfirmed(func() (decode.Result, float64, bool) {
			r := q.looks[min(n, len(q.looks)-1)]
			n++
			return r, 5e-9, r.OK
		}, func() bool { return true })
		if !ok || r.Proto != q.want {
			var says []string
			for _, l := range q.looks {
				says = append(says, l.Proto)
			}
			t.Errorf("looks %q: %q, want %q", says, r.Proto, q.want)
		}
	}
}
