package simboard

import (
	"errors"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
)

// q88 is an 8-bit scope's codes with eight fraction bits below them, as
// the frame wire carries its precision words beside its codes.
var q88 = sample.CodeFormat{Bits: 8, Storage: sample.U16, Frac: 8, Max: 255 << 8, Mid: 128 << 8}

// pairsRecord is a peak-pairs record of n Q8.8 words a channel on two
// channels, at the given time/div, its words w(i).
func pairsRecord(n int, tdiv float64, w func(i int) uint16) *sample.Frame {
	f := &sample.Frame{
		Content: sample.PeakPairs, SampleS: 248e-9, CaptureS: 2e-9, AcqDecim: 1, TriggerAt: 435.1,
		Depth: 1 << 20, WinPoints: 4032, Snapshot: sample.Settings{TdivS: tdiv, DisplayedS: tdiv},
	}
	for ch := range 2 {
		words := make([]uint16, n)
		for i := range words {
			words[i] = w(i)
		}
		f.Traces = append(f.Traces, sample.Trace{
			Ch: ch, Format: q88, Codes16: words, Valid: n,
			Scale: sample.Scale{Zero: 128 << 8, PerCode: 0.04 / 256, OffsetV: -1.62}, CodesPerDiv: 25 << 8,
		})
	}
	return f
}

// A scope's record of Q8.8 precision words (its 8-bit codes with their
// calibrated fraction) replays on the 8-bit board as the scope held it:
// its codes rounded as the scope rounds them, the words kept beside them
// as precision words, its scale in codes. At the record's own time/div the
// board's record is the scope's peak-pairs readout word for word, though
// its own plan there is a decimated record of another interval.
// TRLC-LINKS: REQ-DSO-1001
func TestReplayPrecisionPairs(t *testing.T) {
	b := newBoard(t, 2, format8, 25)
	words := []uint16{0x7070, 0x8180, 0x8080, 0x55A2, 0xFF00, 0x0000, 0x1234, 0xA27F}
	rec := pairsRecord(4096, 100e-6, func(i int) uint16 { return words[i%len(words)] })
	if err := b.Replay(rec); err != nil {
		t.Fatal(err)
	}
	f, _, err := acquire(t, b, hal.Channel{On: true, VoltsDiv: 1, Probe: 1}, hal.Request{TimePerDivS: 100e-6},
		edge(0, 0, hal.NormalSweep), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if f.Content != sample.PeakPairs || f.SampleS != rec.SampleS || f.TriggerAt != rec.TriggerAt || f.Len() != 4096 || !f.Flags.Has(sample.Precision) {
		t.Fatalf("content %v, %g s a sample, trigger at %g, %d samples, flags %v", f.Content, f.SampleS, f.TriggerAt, f.Len(), f.Flags)
	}
	tr := f.Traces[0]
	wantCodes := []uint8{0x70, 0x82, 0x81, 0x56, 0xFF, 0x00, 0x12, 0xA2}
	if tr.Format != format8 || tr.PrecisionFrac != 8 || !slices.Equal(tr.Codes8[:8], wantCodes) || !slices.Equal(tr.Precision[:8], words) {
		t.Fatalf("format %+v frac %d codes %x precision %x", tr.Format, tr.PrecisionFrac, tr.Codes8[:8], tr.Precision[:8])
	}
	if tr.Scale != (sample.Scale{Zero: 128, PerCode: 0.04, OffsetV: -1.62}) || tr.CodesPerDiv != 25 {
		t.Fatalf("scale %+v, %g codes a division", tr.Scale, tr.CodesPerDiv)
	}
}

// A record whose words are not this scope's codes, refined or not, is
// refused.
// TRLC-LINKS: REQ-DSO-1001
func TestReplayRefusesOtherConverters(t *testing.T) {
	b := newBoard(t, 2, format8, 25)
	rec := pairsRecord(16, 100e-6, func(int) uint16 { return 0x8000 })
	for i := range rec.Traces {
		rec.Traces[i].Format = format12
	}
	var r *hal.Refusal
	if err := b.Replay(rec); !errors.As(err, &r) {
		t.Fatalf("a 12-bit record on an 8-bit scope: %v", err)
	}
}

// squareRecord is a record of n samples on C1 at the profile's codes, period
// samples a cycle, from 0 V to 2 V at 0.04 V a code.
func squareRecord(n, period int) *sample.Frame {
	c := make([]uint8, n)
	for i := range c {
		c[i] = 128
		if i%period < period/4 { // a quarter high: 0.5 V in the mean
			c[i] = 178
		}
	}
	return &sample.Frame{
		Content: sample.RawFullRate, SampleS: 1e-6, CaptureS: 1e-6, AcqDecim: 1, Depth: n, WinPoints: n,
		Traces: []sample.Trace{{Ch: 0, Format: format8, Codes8: c, Valid: n, Scale: sample.Scale{Zero: 128, PerCode: 0.04}, CodesPerDiv: 25}},
	}
}

// A replay file whose traces hold less than they say is refused, and captures
// go on.
// TRLC-LINKS: REQ-DSO-1001
func TestReplayRefusesFilesThatHoldLess(t *testing.T) {
	b := newBoard(t, 2, format8, 25)
	for name, spoil := range map[string]func(f *sample.Frame){
		"codes in the other storage": func(f *sample.Frame) { f.Traces[0].Codes16, f.Traces[0].Codes8 = make([]uint16, 1000), nil },
		"a second trace of none":     func(f *sample.Frame) { tr := f.Traces[0]; tr.Ch, tr.Codes8 = 1, nil; f.Traces = append(f.Traces, tr) },
		"no finite interval":         func(f *sample.Frame) { f.SampleS = math.Inf(1) },
		"no trigger place":           func(f *sample.Frame) { f.TriggerAt = math.NaN() },
	} {
		f := squareRecord(1000, 100)
		spoil(f)
		var ref *hal.Refusal
		if err := b.Replay(f); !errors.As(err, &ref) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
	if _, _, err := acquire(t, b, hal.Channel{On: true, VoltsDiv: 1, Probe: 1}, hal.Request{TimePerDivS: 1e-6}, edge(0, 0, hal.Auto), 2*time.Second); err != nil {
		t.Errorf("a capture after them: %v", err)
	}
}

// A replayed trace goes through the front end as the generator's signal does:
// AC takes off its own mean, Invert turns it over, and the counter reads its
// rate, and none of a grounded input.
// TRLC-LINKS: REQ-DSO-1001
func TestReplayThroughTheFrontEnd(t *testing.T) {
	b := newBoard(t, 2, format8, 25)
	if err := b.Signals().Set(0, "square,5e3,8,3"); err != nil { // behind the record: another mean, another rate
		t.Fatal(err)
	}
	if err := b.Replay(squareRecord(10000, 100)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		c      hal.Channel
		lo, hi float64
		hz     float64
	}{
		{hal.Channel{Coupling: hal.DC}, 0, 2, 1e4},
		{hal.Channel{Coupling: hal.AC}, -0.5, 1.5, 1e4},
		{hal.Channel{Coupling: hal.DC, Invert: true}, -2, 0, 1e4},
		{hal.Channel{Coupling: hal.GND}, 0, 0, 0},
	} {
		tc.c.On, tc.c.VoltsDiv, tc.c.Probe = true, 1, 1
		f, _, err := acquire(t, b, tc.c, hal.Request{TimePerDivS: 50e-6}, edge(0, 0, hal.Auto), 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		lo, hi := math.Inf(1), math.Inf(-1)
		for i := range f.Traces[0].Valid {
			v := f.Traces[0].Scale.Volts(float64(f.Traces[0].Word(i)))
			lo, hi = min(lo, v), max(hi, v)
		}
		if math.Abs(lo-tc.lo) > 0.05 || math.Abs(hi-tc.hi) > 0.05 {
			t.Errorf("%+v: %.2f … %.2f V, want %g … %g", tc.c, lo, hi, tc.lo, tc.hi)
		}
		cnt, _ := b.Counter()
		if got, err := cnt.Read(); err != nil || got.Valid != (tc.hz > 0) || math.Abs(got.FreqHz-tc.hz) > tc.hz/50 {
			t.Errorf("%+v: the counter reads %+v, %v, want %g Hz", tc.c, got, err, tc.hz)
		}
	}
}
