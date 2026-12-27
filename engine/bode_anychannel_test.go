package engine

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// sineFrame is a four-channel 8-bit frame: C3 a sine of amp3 codes, C4 the
// same tone at amp4 codes delayed by lag samples, C1 absent (switched off).
func sineFrame(n int, period, amp3, amp4, lag float64) *sample.Frame {
	f := &sample.Frame{SampleS: 1e-6, TrigKind: sample.HardwareNode, Traces: make([]sample.Trace, 4)}
	for ch := range f.Traces {
		f.Traces[ch] = sample.Trace{Ch: ch, Valid: n, Format: sample.Format8, CodesPerDiv: 25}
	}
	for ch := 1; ch < 4; ch++ {
		f.Traces[ch].Codes8 = make([]uint8, n)
		for i := range n {
			v := 128.0
			switch ch {
			case 2:
				v += amp3 * math.Sin(2*math.Pi*float64(i)/period)
			case 3:
				v += amp4 * math.Sin(2*math.Pi*(float64(i)-lag)/period)
			}
			f.Traces[ch].Codes8[i] = uint8(math.Round(v))
		}
	}
	return f
}

// The frequency response takes its reference and DUT on any channels, C1
// switched off included, and says why a channel without a trace gives no
// point.
// TRLC-LINKS: REQ-DSO-066
func TestBodeOnAnyChannels(t *testing.T) {
	b := NewBode()
	b.SetBodeMode(true, 2, 3)
	b.Frame(sineFrame(4000, 100, 80, 40, 25), func(int) float64 { return 1 }, false)
	var st instrument.Stats
	b.FillStats(&st)
	if !st.BodeValid || st.BodeRef != 2 || st.BodeDut != 3 || st.BodeMode != BodeOn {
		t.Fatalf("no point on C3/C4: %+v", st)
	}
	if math.Abs(st.BodeGainDB+6.02) > 0.3 || math.Abs(math.Abs(st.BodePhaseDeg)-90) > 3 {
		t.Fatalf("gain %.2f dB phase %.1f°, want -6 dB, 90°", st.BodeGainDB, st.BodePhaseDeg)
	}
	if math.Abs(st.BodeFreqHz-10e3) > 100 {
		t.Fatalf("tone %g Hz", st.BodeFreqHz)
	}
	b.SetBodeMode(true, 0, 3)
	b.Frame(sineFrame(4000, 100, 80, 40, 25), nil, false)
	b.FillStats(&st)
	if st.BodeValid || st.BodeWhy == "" {
		t.Fatalf("C1 off gave a point: %+v", st)
	}
}

// A clipped reference or DUT gives no point: its gain would be wrong, and the
// curve would hold it. The user is told which channel, and a tone back on the
// screen gives its point again.
// TRLC-LINKS: REQ-DSO-066
func TestBodeRefusesAClippedChannel(t *testing.T) {
	clip := func(f *sample.Frame, ch int) *sample.Frame {
		for i := range f.Traces[ch].Codes8 { // twice the V/div too small
			f.Traces[ch].Codes8[i] = uint8(max(0, min(255, 128+2*(int(f.Traces[ch].Codes8[i])-128))))
		}
		return f
	}
	for ch, why := range map[int]string{2: "CH3 is off the screen: V/DIV larger", 3: "CH4 is off the screen: V/DIV larger"} {
		b := NewBode()
		b.SetBodeMode(true, 2, 3)
		b.Frame(clip(sineFrame(4000, 100, 100, 100, 25), ch), nil, false)
		var st instrument.Stats
		b.FillStats(&st)
		if len(b.BodePoints()) != 0 || st.BodeValid || st.BodeWhy != why {
			t.Errorf("C%d clipped: %d points, %q, want none and %q", ch+1, len(b.BodePoints()), st.BodeWhy, why)
		}
		b.Frame(sineFrame(4000, 100, 100, 100, 25), nil, false)
		if len(b.BodePoints()) != 1 {
			t.Errorf("C%d back on the screen gives no point", ch+1)
		}
	}
}

// The tone's frequency is found through noise of several codes on a slow
// tone, and of a pulse whose mean lies near its base or its top.
// TRLC-LINKS: REQ-DSO-066
func TestBodeFrequencyThroughNoise(t *testing.T) {
	rng := rand.New(rand.NewPCG(8, 1225))
	const n, period = 20000, 4000.0
	for name, level := range map[string]func(ph float64) float64{
		"sine":           func(ph float64) float64 { return 128 + 80*math.Sin(2*math.Pi*ph) },
		"small sine":     func(ph float64) float64 { return 128 + 25*math.Sin(2*math.Pi*ph) },
		"5 % pulse":      func(ph float64) float64 { return 60 + 120*bode01(ph < .05) },
		"95 % pulse":     func(ph float64) float64 { return 60 + 120*bode01(ph < .95) },
		"sine, a glitch": func(ph float64) float64 { return 128 + 40*math.Sin(2*math.Pi*ph) },
	} {
		for range 40 { // each on noise of its own: a pulse failed on one in seven
			sig := make([]uint8, n)
			for i := range sig {
				_, ph := math.Modf(float64(i)/period + .3)
				sig[i] = uint8(max(0, min(255, math.Round(level(ph)+1.5*rng.NormFloat64()))))
			}
			if name == "sine, a glitch" {
				sig[n/2] = 0
			}
			if got := FundamentalHz(sig, 1e-6); math.Abs(got-250) > 2.5 {
				t.Errorf("%s: %.4g Hz, want 250", name, got)
			}
		}
	}
}

func bode01(on bool) float64 {
	if on {
		return 1
	}
	return 0
}

// In a mode that gives only envelopes, and in a roll, the sweep says why it has
// no point instead of keeping the last one; a single envelope of Normal
// acquisition is passed over.
// TRLC-LINKS: REQ-DSO-066
func TestBodeSaysThatEnvelopesGiveNoPoint(t *testing.T) {
	for _, tc := range []struct {
		name      string
		content   sample.Content
		add       func(f *sample.Frame)
		envelopes bool
		stays     bool
	}{
		{"peak detect", sample.PeakPairs, func(*sample.Frame) {}, true, false},
		{"a roll", sample.RawDecimated, func(f *sample.Frame) { f.Flags |= sample.Roll }, false, false},
		{"a screen envelope of Normal", sample.PeakPairs, func(f *sample.Frame) { f.Flags |= sample.Envelope }, false, true},
	} {
		b := NewBode()
		b.SetBodeMode(true, 2, 3)
		b.Frame(sineFrame(4000, 100, 80, 40, 25), nil, false)
		if !b.LiveValid {
			t.Fatalf("no point of a plain capture: %s", b.Why)
		}
		f := sineFrame(4000, 100, 80, 40, 25)
		f.Content = tc.content
		tc.add(f)
		b.Frame(f, nil, tc.envelopes)
		if b.LiveValid != tc.stays || !tc.stays && b.Why != "Bode needs Normal acquisition" {
			t.Errorf("%s: a point %v, %q", tc.name, b.LiveValid, b.Why)
		}
	}
}
