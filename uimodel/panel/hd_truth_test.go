// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// tone12 is a 12-bit converter's record of a square on channel 1 between the
// codes lo and hi, its edges rise samples long, and of a steady one on channel 2.
// TRLC-LINKS: REQ-DSO-403
func tone12(lo, hi uint16, rise int) *sample.Frame {
	const n, period = 20000, 4000
	fm := sample.CodeFormat{Bits: 12, Storage: sample.U16, Shift: 4, Min: 0x0800, Max: 0xF7F0, Mid: 0x8000}
	a, b := make([]uint16, n), make([]uint16, n)
	for i := range a {
		at := (i + period/4) % period
		up := min(float64(at)/float64(rise), 1)
		if at >= period/2 {
			up = 1 - min(float64(at-period/2)/float64(rise), 1)
		}
		a[i] = uint16(math.Round(float64(lo) + up*(float64(hi)-float64(lo))))
		b[i] = 0x7000 + uint16(at/(period/2))*0x2000
	}
	return &sample.Frame{
		WinPoints: n, TriggerAt: n / 2, SampleS: toneSampleS, Snapshot: sample.Settings{TdivS: 500e-6}, Status: sample.Status{Triggered: true},
		Traces: []sample.Trace{
			{Format: fm, Codes16: a, Valid: n, Scale: sample.Scale{Zero: 0x8000, PerCode: 1. / 30 / 256}, CodesPerDiv: 30 * 256},
			{Ch: 1, Format: fm, Codes16: b, Valid: n, Scale: sample.Scale{Zero: 0x8000, PerCode: 1. / 30 / 256}, CodesPerDiv: 30 * 256},
		},
	}
}

// A 12-bit converter that is overdriven, or whose trace lies off the screen, has
// no levels to read: the channel says so, in the statistics too, and the
// timing of a clipped one stands.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-1003
func TestHDOverdrivenTwelveBits(t *testing.T) {
	r := newHDHand(t)
	r.key("f4")
	set(t, r.c, "meas.pkpk", "C1")
	whole := 0.
	for _, x := range []struct {
		name          string
		lo, hi        uint16
		alarm         string
		away          int
		pkpk, freqWhy string
	}{
		{"on the screen", 0x4000, 0xC000, "", 0, "", ""},
		{"overdriven", 0x4000, 0xF7F0, "Clipped", 0, hdClippedWhy, ""},
		{"above", 0xF7E0, 0xF7F0, "Off screen", 1, hdAwayWhy, hdAwayWhy},
		{"below", 0x0800, 0x0810, "Off screen", -1, hdAwayWhy, hdAwayWhy},
	} {
		r.show(tone12(x.lo, x.hi, 40))
		k := &r.v.Channels[0]
		if k.Alarm() != x.alarm || k.Away != x.away {
			t.Errorf("%s: %q, away %d", x.name, k.Alarm(), k.Away)
		}
		for _, v := range k.Readings {
			want := x.freqWhy
			if strings.HasSuffix(v.ID, ".pkpk") {
				want = x.pkpk
			}
			if want == x.pkpk && x.alarm == "" && strings.HasSuffix(v.ID, ".pkpk") {
				whole = v.V
			}
			if v.Why != want {
				t.Errorf("%s: %s is %g, %q, want %q", x.name, v.ID, v.V, v.Why, want)
			}
		}
		if r.v.Channels[1].Alarm() != "" || r.v.Channels[1].Readings[1].Why != "" {
			t.Errorf("%s: channel 2 %+v", x.name, r.v.Channels[1])
		}
		checkView(t, x.name, &r.v)
	}
	if whole == 0 {
		t.Error("no peak-peak of the whole record")
	}
	for _, m := range r.v.Measure.Rows { // one of the captures counted was a bound: the rest do not stand for all of them
		if strings.HasSuffix(m.ID, ".pkpk") && (m.Mean.Why != hdClippedWhy || m.Minimum.Why != hdClippedWhy || m.Maximum.Why != hdClippedWhy) {
			t.Errorf("the statistics pass over a clipped record: %+v", m)
		}
	}
	r.inv.on[0] = true
	r.show(tone12(0xF7E0, 0xF7F0, 40))
	if k := &r.v.Channels[0]; k.Away != -1 {
		t.Errorf("inverted: away %d", k.Away)
	}
}

// An edge that lies between two samples has no rise time: the figure would be
// the sample interval. In Zoom cell and mark tell one value of one edge.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-404
func TestHDEdgeTimes(t *testing.T) {
	r := newHDHand(t)
	set(t, r.c, "meas.rise", "C1")
	rise := func() touchui.Value {
		for _, v := range r.v.Channels[0].Readings {
			if strings.HasSuffix(v.ID, ".rise") {
				return v
			}
		}
		t.Fatalf("no rise time in %+v", r.v.Channels[0].Readings)
		return touchui.Value{}
	}
	for _, x := range []struct {
		samples int
		why     string
	}{{1, hdCoarseWhy}, {40, ""}} {
		if r.v.State.Zoom {
			r.key("zoom")
		}
		r.show(tone12(0x4000, 0xC000, x.samples))
		if v := rise(); v.Why != x.why || x.why == "" && math.Abs(v.V-.8*float64(x.samples)*toneSampleS) > .1*v.V {
			t.Errorf("%d samples: %+v", x.samples, v)
		}
		checkView(t, "scope", &r.v)
		if err := r.c.setZoom(10); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			r.draw()
			v, m := rise(), r.mark("This rise")
			if !r.v.State.Zoom || v.Why != x.why {
				t.Errorf("%d samples in Zoom (%v): %+v", x.samples, r.v.State.Zoom, v)
			}
			if m != nil && !same(m.Value, v) {
				t.Errorf("%d samples: the mark says %+v, the cell %+v", x.samples, m.Value, v)
			}
			checkView(t, "zoom", &r.v)
		}
	}
}

// A capture that is not compared with the mask has no verdict: the cell says
// what changed and what to do, whatever passed before it.
// TRLC-LINKS: REQ-DSO-014, REQ-DSO-403
func TestHDMaskNotTesting(t *testing.T) {
	for _, x := range []struct {
		note  string
		frame func(f *sample.Frame)
		basis engine.MaskBasis
	}{
		{"Time/div changed", func(f *sample.Frame) { f.Snapshot.TdivS *= 2 }, engine.MaskBasis{}},
		{"No trigger", func(f *sample.Frame) { f.TriggerAt = -1 }, engine.MaskBasis{}},
		{"Trigger changed", func(*sample.Frame) {}, engine.MaskBasis{Type: 1}},
	} {
		r := hdMaskHand(t)
		r.c.eng.SetRunning(true)
		f := hdMaskTone()
		x.frame(f)
		r.test(f, x.basis)
		if e := r.v.Extra; e.Word != "Not testing" || e.Note[0] != x.note || e.Note[1] == "" || e.Bad {
			t.Errorf("%s: %q %q", x.note, e.Word, e.Note)
		}
		r.test(hdMaskTone(), engine.MaskBasis{})
		if e := r.v.Extra; e.Word != "Passing" || e.Note[0] != "" {
			t.Errorf("%s, and back: %q %q", x.note, e.Word, e.Note)
		}
	}
}

// Every packet of the list can be looked at, those of a deep record too that the
// time axis leaves out; one that fits stands whole on the plot.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func TestHDEveryPacketComesOnThePlot(t *testing.T) {
	r := newBusHand(t)
	f := hdNoAnswer(4)
	f.WinPoints, f.TriggerAt = f.Len()/4, float64(f.Len())/2
	r.show(f)
	total, outside := r.v.Bus.Total, 0
	if total != 20 {
		t.Fatalf("%d packets", total)
	}
	for _, step := range []int{0, 3} {
		for num := 1; num <= total; num++ {
			r.h.u.Near = hdNear{}
			r.later(1)
			w := r.v.Window
			r.h.u.Near.Step = step
			r.h.packet(num)
			r.later(1)
			p, now := r.v.Bus.Rows[r.v.Bus.Chosen-1].Part, r.v.Window
			if r.chosen() != num {
				t.Fatalf("packet %d: %d is chosen", num, r.chosen())
			}
			outside += b2ic(p[0] < w[0] || p[1] > w[1])
			if mid := (p[0] + p[1]) / 2; mid < now[0] || mid > now[1] || now[0] < -1e-9 || now[1] > 1+1e-9 ||
				p[1]-p[0] < now[1]-now[0] && (p[0] < now[0]-1e-9 || p[1] > now[1]+1e-9) {
				t.Errorf("step %d: packet %d at %v is not on the plot, which shows %v", step, num, p, now)
			}
			if r.v.Time.Delay.ID != hdNearID && now != w {
				t.Errorf("packet %d: the window moved and the head says a delay of %+v", num, r.v.Time.Delay)
			}
		}
	}
	if outside < total/2 {
		t.Fatalf("only %d packets were outside: the test shows nothing", outside)
	}
}

// A search for the bus names what it found and tells that it changed the
// trigger; one without a find says which channels were off.
// TRLC-LINKS: REQ-DSO-413, REQ-DSO-417
func TestHDDetectionSaysWhatItDid(t *testing.T) {
	r := newHDHand(t)
	r.key("f2")
	r.show(uartFrame([]string{"hello", "world", "hello"}, 115200, 1e-3, 1e-6, 20000))
	r.h.detect()
	r.later(10_000_000)
	n := r.v.Notice
	said := strings.Join(append([]string{n.Line1, n.Line2}, n.More[:]...), " ")
	if !strings.HasPrefix(n.Line1, "UART 115200 8N1 on CH1") || !strings.Contains(said, "rigger") || !strings.Contains(said, "Undo takes all back") {
		t.Errorf("found: %q", said)
	}
	r = newHDHand(t)
	r.key("f2")
	set(t, r.c, "ch2.on", "Off")
	r.h.detect()
	r.later(10_000_000)
	n = r.v.Notice
	if !n.Refusal || n.Line1 != "No bus found" || !strings.HasPrefix(n.Line2, "CH2 is off") {
		t.Errorf("nothing found: %+v", n)
	}
	// Auto setup looks for the bus in this workspace: the same words, with
	// other settings changed too.
	r = newHDHand(t)
	r.key("f2")
	set(t, r.c, "ch2.on", "Off")
	busy := true
	r.h.begin(hdAutoWork, "", false, func() bool { return busy }, func() error { return r.c.setTdivIdx(1) })
	busy = false
	r.later(10_000_000)
	if n = r.v.Notice; !n.Refusal || n.Line1 != "No bus found" || r.done() == 0 {
		t.Errorf("Auto setup without a bus: %+v, %d steps", n, r.done())
	}
}

// Words that said the wrong thing: the middle asked for where the level is
// already, a number between the scope's steps, a run that a failure ended at
// once, a decode that needs another time/div or V/div.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413, REQ-DSO-417
func TestHDWordsThatHelp(t *testing.T) {
	r := newHDHand(t)
	r.h.levelMiddle()
	r.h.levelMiddle()
	r.later(1)
	if n := r.v.Notice; n.Refusal || n.Line2 != "Is at 50 % already" {
		t.Errorf("the middle twice: %+v", n)
	}
	r.open("ch1", 1)
	r.number("ch1.vdiv")
	r.types("3", "V")
	if n := r.v.Notice; n.Refusal || !strings.Contains(n.Line2+" "+strings.Join(n.More[:], " "), "nearest to 3") {
		t.Errorf("3 V/div: %+v", n)
	}
	r.c.eng.SetRunning(false)
	r.h.runKey()
	r.later(1)
	if n := r.v.Notice; n.Line1 != hdRunning {
		t.Fatalf("run: %+v", n)
	}
	r.c.eng.SetRunning(false) // as a mask test's failure does
	r.later(1)
	if n := r.v.Notice; n.Line1 == hdRunning {
		t.Error("the scope is stopped and the notice says that it runs")
	}

	r = newHDHand(t)
	r.key("f2")
	set(t, r.c, "bus.protocol", "UART")
	set(t, r.c, "bus.baud", "921600")
	if err := r.c.setTdivIdx(len(testTdivs) - 1); err != nil {
		t.Fatal(err)
	}
	f := uartFrame([]string{"hello"}, 115200, 1e-3, 1e-6, 20000)
	f.Snapshot.TdivS = r.c.eng.Snapshot().TdivSet()
	r.show(f)
	if e := r.v.Bus.Empty; !strings.HasPrefix(e, "Time/div too long: use ") || !strings.HasSuffix(e, " or shorter") {
		t.Errorf("too few samples a bit: %q", e)
	}
	small := uartFrame([]string{"hello"}, 115200, 1e-3, 1e-7, 20000)
	small.Snapshot.TdivS = 0
	for i, c := range small.Codes8(0) {
		small.Codes8(0)[i] = 128 + uint8(b2ic(c > 128)*8)
	}
	r.show(small)
	if e := r.v.Bus.Empty; !strings.Contains(e, "too small") {
		t.Errorf("a small signal: %q", e)
	}
}

// A difference has the difference's sign and not a peak's name, and a harmonic
// past those that the distortion counts is one all the same.
// TRLC-LINKS: REQ-DSO-403
func TestHDMarkerNames(t *testing.T) {
	r := hdFFTHand(t)
	r.h.setRow(rowByID[hdRowSecond], 1)
	r.draw()
	if x := r.v.Extra; x.Badge != "Δ" || !strings.HasSuffix(x.Title, " − R") {
		t.Errorf("two markers: %q %q", x.Badge, x.Title)
	}
	a := &anaState{peaks: []Peak{{Freq: 1000.4, Harm: 1}}}
	a.spec.BinHz = 48.8
	for hz, want := range map[float64]string{11000: "H11", 15003: "H15", 11400: "", 520: "", 1010: ""} {
		if got := hdHarmonic(hz, a); got != want {
			t.Errorf("%g Hz is %q, want %q", hz, got, want)
		}
	}
	if a.thd.Fund = -1; hdHarmonic(11000, a) != "" {
		t.Error("a harmonic of nothing")
	}
}

// The mask is a shape in volts: a record of another scale or position is tested
// on, passes as the same signal and fails as another one, the band lies on its
// trace, and the cell says when its range ends before part of the mask.
// TRLC-LINKS: REQ-DSO-014, REQ-DSO-403
func TestHDMaskKeepsItsVolts(t *testing.T) {
	r := hdMaskHand(t)
	// at is the tone, times gain, taken at k times the volts a code, moved by
	// off codes
	at := func(k, off, gain float64) *sample.Frame {
		f := hdMaskTone()
		tr := &f.Traces[0]
		z, c := float64(sample.Mid8), tr.Codes8
		for i := range c {
			c[i] = uint8(min(max(math.Round((float64(c[i])-z)*gain/k+z+off), 0), 255))
		}
		tr.Scale = sample.Scale{Zero: z + off, PerCode: .04 * k}
		return f
	}
	r.engineMask().SetMask(engine.MaskFromFrame(at(1, 0, 1), 0, r.pos(), .02, .3, 10))
	for _, x := range []struct {
		name    string
		k, off  float64
		gain    float64
		word    string
		partOff bool
	}{
		{"as built", 1, 0, 1, "Passing", false},
		{"twice the V/div", 2, 0, 1, "Passing", false},
		{"moved", 1, 20, 1, "Passing", false},
		{"moved off the range", 1, 100, 1, "Passing", true},
		{"twice the V/div and twice the signal", 2, 0, 2, "Failed", false},
	} {
		r.test(at(x.k, x.off, x.gain), engine.MaskBasis{})
		e := r.v.Extra
		if e.Word != x.word || (e.Note[0] == "Part of it is off range") != x.partOff {
			t.Errorf("%s: %q %q, %+v", x.name, e.Word, e.Note, r.engineMask().Counts())
		}
		left := 0
		for _, side := range r.v.Mask.Left {
			if side != 0 {
				left++
			}
		}
		if (left > 0) != (x.gain != 1) {
			t.Errorf("%s: %d columns of the band drawn as left", x.name, left)
		}
	}
}

// An AC-coupled record is drawn about its mean, and its mask with it: the band
// stands on the trace however far the mean is from the converter's centre.
// TRLC-LINKS: REQ-DSO-014, REQ-DSO-403
func TestHDMaskOnAnACChannel(t *testing.T) {
	r := hdMaskHand(t)
	set(t, r.c, "ch1.coupling", "AC")
	// TRLC-LINKS: REQ-DSO-014
	at := func(dc float64) *sample.Frame {
		f := hdMaskTone()
		tr := &f.Traces[0]
		sum := 0.
		for _, c := range tr.Codes8 {
			sum += float64(c)
		}
		mean := sum / float64(len(tr.Codes8))
		for i, c := range tr.Codes8 {
			tr.Codes8[i] = uint8(math.Round((float64(c)-mean)/2 + sample.Mid8 + dc))
		}
		tr.Scale = sample.Scale{Zero: sample.Mid8 + dc, PerCode: .04}
		return f
	}
	r.engineMask().SetMask(engine.MaskFromFrame(at(0), 0, r.pos(), .02, .3, 10))
	r.test(at(0), engine.MaskBasis{})
	want := slices.Clone(r.v.Mask.High)
	for _, dc := range []float64{40, -30} { // the signal's DC changed: what AC takes away
		r.test(at(dc), engine.MaskBasis{})
		if k := r.engineMask().Counts(); k.Fail != 0 || k.Skip != 0 {
			t.Errorf("%g codes of DC: %+v", dc, k)
		}
		if len(want) == 0 || len(r.v.Mask.High) != len(want) {
			t.Fatalf("%d and %d columns", len(want), len(r.v.Mask.High))
		}
		for i, v := range r.v.Mask.High {
			if math.Abs(float64(v-want[i])) > 1.01/25 {
				t.Fatalf("%g codes of DC: column %d of the band at %g divisions, %g without", dc, i, v, want[i])
			}
		}
	}
}
