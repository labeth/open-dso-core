// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// hdRecord is a record of one channel's codes, ten divisions of tdiv long.
// TRLC-LINKS: REQ-DSO-403
func hdRecord(codes []uint8, tdiv float64) *sample.Frame {
	n := len(codes)
	return &sample.Frame{
		WinPoints: n, TriggerAt: float64(n / 2), SampleS: 10 * tdiv / float64(n), SourcePtp: 100,
		Snapshot: sample.Settings{TdivS: tdiv}, Status: sample.Status{Triggered: true},
		Traces: []sample.Trace{{Codes8: codes, Valid: n}, {Ch: 1, Codes8: codes, Valid: n}},
	}
}

// hdParamOf is the measurement of a reading's id.
// TRLC-LINKS: REQ-DSO-403
func hdParamOf(id string) int {
	for ch := range hdMeasIDs {
		if p := slices.Index(hdMeasIDs[ch], id); p >= 0 {
			return p
		}
	}
	return -1
}

// hdReduce is what a board that reads its picture reduced gives of f: the two
// extremes of each of so many buckets.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-414
func hdReduce(f *sample.Frame, buckets int) *sample.Frame {
	src := f.Codes8(0)
	out := make([]uint8, 0, 2*buckets)
	for b := range buckets {
		part := src[b*len(src)/buckets : (b+1)*len(src)/buckets]
		out = append(out, slices.Min(part), slices.Max(part))
	}
	g := hdRecord(out, f.Snapshot.TdivS)
	g.Content = sample.PeakPairs
	return g
}

// hdPulses is a narrow pulse: high for wide of every period samples.
// TRLC-LINKS: REQ-DSO-414
func hdPulses(n, period, wide int, lo, hi uint8) []uint8 {
	c := make([]uint8, n)
	for i := range c {
		c[i] = choose(i%period < wide, hi, lo)
	}
	return c
}

// A mean, an RMS, a duty and a width of a long record are of its samples. The
// board's reduced picture of it has the extremes of its buckets only, in which
// a narrow pulse is as wide as a bucket: there these readings are not there and
// say why, and the statistics leave them out.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-414
func TestHDReducedRecordMeasuresNoSamples(t *testing.T) {
	r := newHDHand(t)
	r.h.setRow(rowByID["ch3.on"], 0)
	r.h.setRow(rowByID["ch4.on"], 0)
	r.tap(touchui.TargetsHead[touchui.Measure])
	for _, id := range []string{"mean", "rms", "acrms", "duty", "pwid", "rise", "fall", "ovsh", "prsh", "pkpk", "max", "min"} {
		r.h.setRow(rowByID["meas."+id], 1)
	}
	whole := hdRecord(hdPulses(1_000_000, 2000, 20, 60, 200), 1e-3)
	reduced := hdReduce(whole, 4000)
	s := r.c.snap()
	want, got := measureCh(new([]uint8), whole, s, 0), measureCh(new([]uint8), reduced, s, 0)
	if math.Abs(got.Vmean-want.Vmean) < .05*want.Vpp {
		t.Fatalf("mean %g and %g, RMS %g and %g: the reduced picture is no worse, this test tests nothing", got.Vmean, want.Vmean, got.Vrms, want.Vrms)
	}
	for range 3 {
		r.show(hdReduce(whole, 4000))
	}
	for _, x := range r.v.Measure.Rows {
		p := hdParamOf(x.ID)
		if p == mFreq {
			if x.Now.Why != hdOverview {
				t.Errorf("%s of a reduced record: %+v", x.ID, x.Now)
			}
			continue
		}
		if hdOfSamples[p] {
			if x.Now.Why != hdOverview || !math.IsNaN(x.Now.V) || x.Mean.Why == "" {
				t.Errorf("%s of a reduced record: %+v, mean %+v", x.Name, x.Now, x.Mean)
			}
		} else if x.Now.Why != "" || math.Abs(x.Now.V-measValue(want, p)) > .02*want.Vpp && slices.Contains([]string{"pkpk", "max", "min"}, measParams[p].id) {
			t.Errorf("%s of a reduced record: %+v, want %g", x.Name, x.Now, measValue(want, p))
		}
	}
	for range 3 {
		whole.ContentID = 0
		r.show(whole)
	}
	for _, x := range r.v.Measure.Rows {
		p := hdParamOf(x.ID)
		if p == mRise || p == mFall { // the pulses' edges lie between two samples
			if x.Now.Why != hdCoarseWhy || x.Mean.Why == "" {
				t.Errorf("%s of a sharp edge: %+v, mean %+v", x.Name, x.Now, x.Mean)
			}
			continue
		}
		w := measValue(want, p)
		if x.Now.Why != "" || math.Abs(x.Now.V-w) > 1e-6*math.Abs(w) || x.Mean.Why != "" || math.Abs(x.Mean.V-w) > .01*math.Abs(w)+1e-9 {
			t.Errorf("%s of the samples: %+v, mean %+v, want %g", x.Name, x.Now, x.Mean, w)
		}
	}
}

// While a reading that needs samples is on the screen, the scope is asked for
// them, and it is let go when none is. The need makes no record deeper and none
// coarser.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-414
func TestHDMeasureAsksForSamples(t *testing.T) {
	r := newHDHand(t)
	want := func(on bool, where string) {
		t.Helper()
		r.later(20 * time.Millisecond)
		r.later(20 * time.Millisecond)
		n := r.m.RecordNeed()
		if on != (n != instrument.RecordNeed{}) || n.FullRate || n.Samples > 0 || on && !math.IsInf(n.SampleS, 1) {
			t.Errorf("%s: the scope is asked for %+v", where, n)
		}
	}
	want(false, "Scope with frequency and peak-peak")
	r.tap(touchui.TargetsHead[touchui.Measure])
	want(true, "Measure")
	r.tap(touchui.TargetsHead[touchui.Scope])
	want(false, "Scope again")
	r.h.u.Places[0] = [2]int{measIndex("rms") + 1, 0}
	want(true, "RMS in the dock")
	r.h.u.Places[0] = [2]int{measIndex("freq") + 1, 0}
	want(false, "frequency in the dock")
	for p := range measParams { // whatever says that it needs samples also asks for them
		r.h.u.Places[0] = [2]int{p + 1, 0}
		_, inExtremes := map[string]bool{"freq": true, "period": true, "pkpk": true, "max": true, "min": true}[measParams[p].id]
		want(!inExtremes, measParams[p].id+" in the dock")
	}
	r.h.u.Places[0] = [2]int{measIndex("freq") + 1, 0}
	r.h.setRow(rowByID["ch3.on"], 0)
	r.h.u.Places[2] = [2]int{measIndex("rms") + 1, 0}
	want(false, "RMS of a channel that is off")
}

// hdNaive measures codes with nothing but the definitions.
// TRLC-LINKS: REQ-DSO-414
func hdNaive(codes []uint8, perCode float64) (mean, rms, ac, mn, mx float64) {
	mn, mx = math.Inf(1), math.Inf(-1)
	var a, b float64
	for _, c := range codes {
		v := (float64(c) - sample.Mid8) * perCode
		a += v
		b += v * v
		mn, mx = min(mn, v), max(mx, v)
	}
	n := float64(len(codes))
	mean, rms = a/n, math.Sqrt(b/n)
	return mean, rms, math.Sqrt(max(b/n-mean*mean, 0)), mn, mx
}

// The table's readings are those of a second implementation, from the
// definitions, over the shapes of signals and the lengths of records there are.
// A periodic signal's mean and RMS may be taken over whole periods: the
// reference then takes both.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-414
func TestHDMeasuresAsTheDefinitionsSay(t *testing.T) {
	rnd := rand.New(rand.NewPCG(4, 12))
	shapes := map[string]func(x float64, i int) float64{ // x: periods
		"sine":    func(x float64, _ int) float64 { return 128 + 70*math.Sin(2*math.Pi*x) },
		"square":  func(x float64, _ int) float64 { return choose(x-math.Floor(x) < .5, 200.0, 60) },
		"pulse":   func(x float64, _ int) float64 { return choose(x-math.Floor(x) < .1, 200.0, 60) },
		"burst":   func(x float64, _ int) float64 { return choose(x > 3 && x < 5, 128+70*math.Sin(2*math.Pi*4*x), 128) },
		"DC":      func(float64, int) float64 { return 170 },
		"noise":   func(float64, int) float64 { return 128 + 20*rnd.NormFloat64() },
		"clipped": func(x float64, _ int) float64 { return 128 + 300*math.Sin(2*math.Pi*x) },
	}
	lengths := []int{1000, 20_000, 100_001, 1_000_000, 10_000_000}
	if testing.Short() {
		lengths = lengths[:3]
	}
	r := newHDRig(t)
	set(t, r.c, "meas.mean", "1")
	r.u.Places[0] = [2]int{measIndex("mean") + 1, measIndex("rms") + 1}
	r.workspace(touchui.Measure)
	for _, id := range []string{"mean", "rms", "acrms", "min", "max", "pkpk", "freq", "duty", "period", "pwid", "nwid"} {
		set(t, r.c, "meas."+id, "1")
	}
	for name, shape := range shapes {
		for _, n := range lengths {
			const periods = 8.37
			codes := make([]uint8, n)
			for i := range codes {
				codes[i] = uint8(clampF(math.Round(shape(periods*float64(i)/float64(n), i)), 0, 255))
			}
			f := hdRecord(codes, 1e-3)
			v := r.put(f)
			vpc := voltsPerCodeIn(r.f, r.c.snap(), 0)
			per := int(float64(n) / periods)
			got := map[string]touchui.Value{}
			for _, x := range v.Measure.Rows {
				got[measParams[hdParamOf(x.ID)].id] = x.Now
			}
			where := fmt.Sprintf("%s, %d samples", name, n)
			if name == "clipped" {
				for _, id := range []string{"mean", "rms", "pkpk"} {
					if got[id].Why != hdClippedWhy {
						t.Errorf("%s: %s is %+v", where, id, got[id])
					}
				}
				continue
			}
			mean, rms, ac, mn, mx := hdNaive(codes, vpc)
			wholes := codes[:per*8]
			mean2, rms2, ac2, _, _ := hdNaive(wholes, vpc)
			off := func() float64 { return r.c.snap().offV[0] * r.c.snap().probe[0] }()
			tol := 1.01 * vpc // a code
			for id, w := range map[string][2]float64{
				"mean": {mean, mean2}, "acrms": {ac, ac2}, "min": {mn, mn}, "max": {mx, mx}, "pkpk": {mx - mn, mx - mn}, "rms": {rms, rms2},
			} {
				if off != 0 && id != "acrms" && id != "pkpk" {
					continue
				}
				lo, hi := min(w[0], w[1])-tol, max(w[0], w[1])+tol
				if x := got[id]; x.Why != "" || x.V < lo || x.V > hi {
					t.Errorf("%s: %s is %+v, by definition %g or %g", where, id, x, w[0], w[1])
				}
			}
			if name == "sine" || name == "square" || name == "pulse" {
				period := 10e-3 / periods
				duty := map[string]float64{"sine": 50, "square": 50, "pulse": 10}[name]
				if x := got["period"]; math.Abs(x.V-period) > .005*period {
					t.Errorf("%s: period %+v, want %g", where, x, period)
				}
				if x := got["freq"]; math.Abs(x.V*period-1) > .005 {
					t.Errorf("%s: frequency %+v", where, x)
				}
				if x := got["duty"]; math.Abs(x.V-duty) > 1 {
					t.Errorf("%s: duty %+v, want %g", where, x, duty)
				}
				if a, b, p := got["pwid"].V, got["nwid"].V, got["period"].V; math.Abs(a+b-p) > .005*p || math.Abs(a/p*100-got["duty"].V) > .5 {
					t.Errorf("%s: +Width %g, -Width %g, Period %g and Duty %g are of other cycles", where, a, b, p, got["duty"].V)
				}
			}
		}
	}
}

// The marks of the chosen row stand where the trace passes the levels it names,
// and say the row's own value (T3, T6).
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-414
func TestHDMarksOfTheChosenMeasurement(t *testing.T) {
	r := newHDRig(t)
	r.workspace(touchui.Measure)
	n := 20_000
	codes := make([]uint8, n) // rises over 200 samples, stays 800, falls over 400, stays 600
	for i := range codes {
		switch x := (i + 900) % 2000; {
		case x < 200:
			codes[i] = uint8(60 + 140*x/200)
		case x < 1000:
			codes[i] = 200
		case x < 1400:
			codes[i] = uint8(200 - 140*(x-1000)/400)
		default:
			codes[i] = 60
		}
	}
	f := hdRecord(codes, 1e-3)
	for id, want := range map[string]float64{"rise": 160, "fall": 320, "period": 2000, "freq": 2000, "pwid": 1100, "nwid": 900} {
		set(t, r.c, "meas."+id, "1")
		r.u.Measure = hdMeasIDs[0][measIndex(id)]
		f.ContentID = 0
		v := r.put(f)
		row := &v.Measure.Rows[v.Measure.Chosen-1]
		if len(v.Marks) != 1 || v.Marks[0].ID != "" || !same(v.Marks[0].Value, row.Now) {
			t.Errorf("%s: marks %+v", id, v.Marks)
			continue
		}
		m := v.Marks[0]
		if w := (m.To[0] - m.From[0]) * float64(n); math.Abs(w-want) > 6 {
			t.Errorf("%s: %g samples between the marks, want %g", id, w, want)
		}
		if id == "rise" || id == "period" {
			if m.To[0] < m.From[0] || m.To[1] < m.From[1]-.01 {
				t.Errorf("%s: %+v", id, m)
			}
		}
		if s := math.Abs(m.To[1] - m.From[1]); id == "rise" || id == "fall" {
			if all := math.Abs(140 / frameCodesPerDiv(r.f, r.c.snap(), 0)); math.Abs(s-.8*all) > .05*all {
				t.Errorf("%s: %g divisions between the marks of a swing of %g", id, s, all)
			}
		}
	}
	for id, want := range map[string]int{"pkpk": 2, "max": 1, "mean": 1, "ampl": 2, "ovsh": 0} {
		set(t, r.c, "meas."+id, "1")
		r.u.Measure = hdMeasIDs[0][measIndex(id)]
		f.ContentID = 0
		if v := r.put(f); len(v.Marks) != want {
			t.Errorf("%s: marks %+v", id, v.Marks)
		}
	}
}

// There is no limit on the rows: forty and more can be added, each is reached
// by the arrows and by dragging, and removed.
// TRLC-LINKS: REQ-DSO-414
func TestHDMeasureFortyRows(t *testing.T) {
	r := newHDHand(t)
	r.tap(touchui.TargetsHead[touchui.Measure])
	r.key(KeyCh3)
	r.h.closeAll()
	for p := range measParams {
		r.h.setRow(rowByID["meas."+measParams[p].id], 7)
	}
	r.show(toneFrame(""))
	n := len(r.v.Measure.Rows)
	if n != 3*len(measParams) || n < 40 {
		t.Fatalf("%d rows of %d", n, 3*len(measParams))
	}
	seen := map[string]bool{}
	r.turn(KnobAdjust, -100)
	for range n {
		v := r.draw()
		seen[v.Measure.Rows[v.Measure.Chosen-1].ID] = true
		if fr := touchui.LayoutOf(v.State); touchui.ListRowBox(&fr, v, v.Measure.Chosen).Dy() != touchui.ListRowH(touchui.Measure, true) {
			t.Fatalf("row %d is not whole on the screen", v.Measure.Chosen)
		}
		r.turn(KnobAdjust, 1)
	}
	if len(seen) != n {
		t.Errorf("%d of %d rows were reached", len(seen), n)
	}
	for left := n; left > 0; left-- {
		if len(r.v.Measure.Rows) != left {
			t.Fatalf("%d rows, want %d", len(r.v.Measure.Rows), left)
		}
		r.tap(touchui.TargetsAct[0])
		r.draw()
	}
	if r.v.Measure.Chosen != 0 || len(r.v.Measure.Actions) != 3 || r.v.Measure.Actions[0].Off == "" || r.v.Measure.Actions[2].Off != "" {
		t.Errorf("the empty table: %+v", r.v.Measure)
	}
}

// A figure below what the scope resolves is what floating point leaves of
// nothing: the deviation of a steady frequency is 0, not picohertz.
// TRLC-LINKS: REQ-DSO-311, REQ-DSO-403
func TestHDResidueIsZero(t *testing.T) {
	r := newHDHand(t)
	set(t, r.c, "meas.freq", "C1")
	r.key("f4")
	r.show(toneFrame(""))
	it := measItem{ch: 0, param: mFreq}
	st := r.c.ana.stats[it]
	if st == nil {
		t.Fatalf("no statistics of %v: %v", it, r.c.ana.stats)
	}
	st.Reset()
	st.Add(1000)
	st.Add(1000 + 1e-7)
	i := slices.IndexFunc(r.draw().Measure.Rows, func(x touchui.MeasureRow) bool { return x.ID == hdMeasIDs[0][mFreq] })
	if i < 0 {
		t.Fatalf("no row: %+v", r.v.Measure.Rows)
	}
	if x := r.v.Measure.Rows[i]; x.Spread.V != 0 || x.Spread.Why != "" || math.Abs(x.Mean.V-1000) > 1e-3 {
		t.Errorf("mean %+v, deviation %+v", x.Mean, x.Spread)
	}
}
