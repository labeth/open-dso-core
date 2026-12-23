// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package wire

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"testing"

	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
)

// sampleMeas returns a fully populated measure.Result covering every field.
// TRLC-LINKS: REQ-DSO-163
func sampleMeas(scale float64) *measure.Result {
	return &measure.Result{
		Vpp:          3.3 * scale,
		Vmax:         1.65 * scale,
		Vmin:         -1.65 * scale,
		Vmean:        0.000000125 * scale, // exercises e-7 scientific notation
		Vrms:         1.1667 * scale,
		VrmsAC:       1.1666 * scale,
		Vtop:         1.6 * scale,
		Vbase:        -1.6 * scale,
		Vampl:        3.2 * scale,
		Overshoot:    1.5625,
		Preshoot:     0.78125,
		Freq:         1000.5,
		Period:       0.0009995,
		Duty:         50.0,
		RiseS:        1.2e-8,
		FallS:        1.3e-8,
		PosWidthS:    0.00049975,
		NegWidthS:    0.00049975,
		HasTiming:    true,
		EnvTiming:    true,
		EdgeShape:    true,
		EnvAliased:   true,
		WindowTiming: true,
		WindowMean:   true,
	}
}

// richReply builds a FrameReply with every header field populated.
// TRLC-LINKS: REQ-DSO-163
func richReply() FrameReply {
	matchEnd := 1.25e-5
	return FrameReply{
		NoiseGainIdeal: 0.5,
		PassbandHz:     2e7,
		FractionBits:   0,
		Decimation:     4,
		BandwidthHz:    1.5e7,
		FilterGuard:    12,
		Filter:         `fir<low>&"1"`,
		CaptureDepth:   20480,
		TriggerKind:    "hardware-edge",
		Seq:            42,
		C1:             []int16{-1, 100, 128, 156, 200, -1},
		C2:             []int16{-1, 10, 20, 30, 40, -1},
		PeakDetect:     true,
		Ordered:        true,
		FullRate:       true,
		CaptureSampleS: 2e-9,
		EdgeX:          3.25,
		MatchEndS:      &matchEnd,
		Ptp:            120,
		TdivS:          1e-6,
		DisplayedS:     1e-6,
		Interp:         true,
		Norm:           true,
		Trigd:          true,
		Coherent:       true,
		Degraded:       true,
		Cols:           6,
		ColSpanS:       1e-5,
		DtS:            2e-9,
		Depth:          6,
		EdgeFrac:       0.5,
		WinFrac:        0.25,
		Held:           [][2]int{{1, 2}, {4, 5}},
		ViewA:          0.1,
		ViewB:          0.9,
		ViewN:          3,
		VC1:            []int16{11, 12, 13},
		VC2:            []int16{21, 22, 23},
		StreamSeq:      9,
		WindowNs:       10000,
		GapNs:          500,
		Vpc1:           0.04,
		Vpc2:           0.02,
		Off1V:          0.1,
		Off2V:          -0.05,
		M1:             sampleMeas(1),
		M2:             sampleMeas(0.5),
		MeasSeq:        41,
		EdgeRead:       7,
		Clip1:          true,
		Clip2:          true,
		SampleS:        2e-9,
		WinCols:        1000,
	}
}

// richSampleFrame builds a sample.Frame covering every header and trace field.
// TRLC-LINKS: REQ-DSO-163
func richSampleFrame(n int, precision bool) *sample.Frame {
	f := &sample.Frame{
		Content:   sample.RawFullRate,
		Flags:     sample.Ordered | sample.Interp | sample.Roll | sample.Held | sample.Segmented,
		SampleS:   2e-9,
		CaptureS:  2e-9,
		AcqDecim:  2,
		Depth:     n,
		WinPoints: n / 2,
		TriggerAt: float64(n)/2 + 0.25,
		TrigKind:  sample.HardwareNode,
		Match:     &sample.Match{EndS: 3.5e-6},
		Cond: sample.Conditioning{
			Filter:      "gauss<20M>&ok",
			Guard:       8,
			BandwidthHz: 2e7,
			PassbandHz:  1.8e7,
			NoiseGain:   0.707,
		},
		Stream:    sample.StreamPos{Seq: 5, WindowS: 1e-4, GapS: 2e-6},
		Seq:       99,
		Status:    sample.Status{Triggered: true, Coherent: true, Degraded: true},
		Snapshot:  sample.Settings{TdivS: 1e-6, DisplayedS: 1e-6, Norm: true},
		SourcePtp: 140,
	}
	if precision {
		f.Flags |= sample.Precision
	}
	for ch := range 2 {
		c8 := make([]uint8, n)
		p16 := make([]uint16, n)
		for i := range n {
			v := uint8((i*7 + ch*53) & 0xff)
			c8[i] = v
			p16[i] = uint16(v)<<8 | uint16((i*13)&0xff)
		}
		f.Traces = append(f.Traces, sample.Trace{
			Ch:            ch,
			Format:        sample.CodeFormat{Bits: 8, Storage: sample.U8, Max: 255, Mid: 128},
			Codes8:        c8,
			Precision:     p16,
			PrecisionFrac: 8,
			Valid:         n,
			Scale:         sample.Scale{Zero: 128, PerCode: 0.04, OffsetV: -0.1 * float64(ch)},
			CodesPerDiv:   25,
		})
	}
	return f
}

// TestEncodeFrame2HeaderMatchesStdJSON pins EncodeFrame2's header JSON bytes
// byte-for-byte against encoding/json.Marshal across rich sample frames,
// precision frames, unchanged frames, and special float/string values.
// TRLC-LINKS: REQ-DSO-163
func TestEncodeFrame2HeaderMatchesStdJSON(t *testing.T) {
	check := func(t *testing.T, f *Frame) {
		t.Helper()
		b, err := EncodeFrame2(f)
		if err != nil {
			t.Fatal(err)
		}
		if len(b) < 8 || !bytes.Equal(b[:4], FrameMagic2[:]) {
			t.Fatalf("bad magic: % x", b[:min(8, len(b))])
		}
		hlen := int(binary.LittleEndian.Uint32(b[4:8]))
		gotJSON := b[8 : 8+hlen]
		wantJSON, err := json.Marshal(&f.Header)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(gotJSON, wantJSON) {
			t.Fatalf("json differs:\n got: %s\nwant: %s", gotJSON, wantJSON)
		}
		start := align8(8 + hlen)
		for i := 8 + hlen; i < start; i++ {
			if b[i] != 0 {
				t.Fatalf("non-zero header pad byte at %d: %#x", i, b[i])
			}
		}
	}

	t.Run("sample_u8", func(t *testing.T) {
		var f Frame
		f.FromSample(richSampleFrame(11, false))
		f.Header.Cols, f.Header.ColSpanS, f.Header.DtS = 11, 22e-9, 2e-9
		f.Header.EdgeX, f.Header.EdgeFrac, f.Header.WinFrac = 5.5, 0.5, 0.5
		f.Header.Held = [][2]int{{0, 2}, {7, 9}}
		f.Header.ViewA, f.Header.ViewB, f.Header.ViewN = 0.2, 0.8, 3
		f.Header.MeasSeq, f.Header.EdgeRead = 98, 4
		f.Traces[0].Coupling, f.Traces[0].Clip, f.Traces[0].Head, f.Traces[0].Tail = "DC", true, 1, 2
		f.Traces[0].Meas = sampleMeas(1)
		f.Traces[0].View = Samples{U8: []uint8{1, 2, 3}}
		f.Traces[1].Coupling = "AC"
		f.Traces[1].Meas = sampleMeas(0.25)
		f.Traces[1].View = Samples{U8: []uint8{4, 5, 6}}
		check(t, &f)
	})

	t.Run("sample_precision", func(t *testing.T) {
		var f Frame
		f.FromSample(richSampleFrame(13, true))
		f.Header.Cols = 13
		check(t, &f)
	})

	t.Run("from_reply_rich", func(t *testing.T) {
		var f Frame
		f.FromReply(richReply())
		check(t, &f)
	})

	t.Run("unchanged", func(t *testing.T) {
		var f Frame
		f.Header = FrameHeader{Seq: 55, Unchanged: true, EdgeX: -1, TriggerAt: -1}
		check(t, &f)
	})

	t.Run("special_floats_and_strings", func(t *testing.T) {
		var f Frame
		f.Header = FrameHeader{
			Seq:            1,
			Content:        "line1\nline2\t\"\\<>&\x00\x1f\u2028\u2029\xff",
			Filter:         "a\rb\x08\x0c",
			SampleS:        1e-7,
			CaptureS:       1e-6,
			TdivS:          1e21,
			DisplayedS:     1e20,
			ColSpanS:       math.Copysign(0, -1),
			DtS:            1e-10,
			EdgeX:          -1e-8,
			EdgeFrac:       0,
			WinFrac:        1.0 / 3.0,
			BandwidthHz:    math.Copysign(0, -1), // omitempty -0.0 must be omitted
			NoiseGainIdeal: 1e-100,
			TriggerAt:      math.Copysign(0, -1),
		}
		check(t, &f)
	})

	t.Run("non_finite_error", func(t *testing.T) {
		var f Frame
		f.Header = FrameHeader{Seq: 1, EdgeX: math.NaN()}
		if _, err := EncodeFrame2(&f); err == nil {
			t.Fatal("expected error for NaN in FrameHeader")
		}
		f.Header = FrameHeader{Seq: 1, EdgeX: 0}
		f.Traces = []FrameTrace{{TraceHeader: TraceHeader{Ch: 0, Fmt: CodeFormat{Storage: "u8"}, Scale: TraceScale{PerCodeV: math.Inf(1)}}}}
		if _, err := EncodeFrame2(&f); err == nil {
			t.Fatal("expected error for +Inf in TraceScale")
		}
		f.Traces[0].Scale.PerCodeV = 0.04
		m := sampleMeas(1)
		m.Vrms = math.NaN()
		f.Traces[0].Meas = m
		if _, err := EncodeFrame2(&f); err == nil {
			t.Fatal("expected error for NaN in measure.Result")
		}
	})
}

// TestFrameReuseAcrossCalls verifies Reset + FromSample / FromReply produce
// identical bytes on repeated reuse of a single wire.Frame.
// TRLC-LINKS: REQ-DSO-163
func TestFrameReuseAcrossCalls(t *testing.T) {
	var f Frame
	s1 := richSampleFrame(32, false)
	s2 := richSampleFrame(64, true)
	r1 := richReply()

	f.FromSample(s1)
	b1First, err := EncodeFrame2(&f)
	if err != nil {
		t.Fatal(err)
	}
	f.Reset()
	f.FromSample(s2)
	b2First, err := EncodeFrame2(&f)
	if err != nil {
		t.Fatal(err)
	}
	f.Reset()
	f.FromReply(r1)
	brFirst, err := EncodeFrame2(&f)
	if err != nil {
		t.Fatal(err)
	}
	// Repeat and compare byte-for-byte with fresh Frames.
	f.Reset()
	f.FromSample(s1)
	b1Second, err := EncodeFrame2(&f)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b1First, b1Second) {
		t.Fatalf("s1 reuse mismatch")
	}
	f.Reset()
	f.FromSample(s2)
	b2Second, err := EncodeFrame2(&f)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b2First, b2Second) {
		t.Fatalf("s2 reuse mismatch")
	}
	f.Reset()
	f.FromReply(r1)
	brSecond, err := EncodeFrame2(&f)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(brFirst, brSecond) {
		t.Fatalf("r1 reuse mismatch")
	}
}

// Reset never takes a slice the scope set in the header for its own storage:
// the next frame would be written over the scope's memory.
// TRLC-LINKS: REQ-DSO-163
func TestFrameResetLeavesForeignSlices(t *testing.T) {
	flags, held := []string{"mine", "too"}, [][2]int{{1, 2}, {3, 4}}
	var f Frame
	f.Header.Flags, f.Header.Held = flags, held
	f.Reset()
	f.FromSample(richSampleFrame(8, false))
	f.Reset()
	f.FromReply(FrameReply{Seq: 1, Ordered: true, Held: [][2]int{{7, 8}}, C1: []int16{1}, C2: []int16{2}})
	if flags[0] != "mine" || held[0] != [2]int{1, 2} {
		t.Fatalf("overwritten: %v %v", flags, held)
	}
}

// A frame filled from a reply outlives the reply's storage.
// TRLC-LINKS: REQ-DSO-163
func TestFromReplyCopies(t *testing.T) {
	rep := richReply()
	rep.Buf = &ReplyBuf{MatchEnd: 1.25e-5, Held: [][2]int{{1, 2}, {4, 5}}}
	rep.MatchEndS, rep.Held = &rep.Buf.MatchEnd, rep.Buf.Held
	var f Frame
	f.FromReply(rep)
	want, err := EncodeFrame2(&f)
	if err != nil {
		t.Fatal(err)
	}
	rep.Buf.MatchEnd, rep.Buf.Held[0] = 9, [2]int{9, 9} // the next borrower writes
	clear(rep.C1)
	clear(rep.VC1)
	if got, err := EncodeFrame2(&f); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("the frame changed with the reply's storage (%v)", err)
	}
}

// TestAppendIntoPrefix verifies AppendFrame2 preserves any existing prefix
// bytes in dst.
// TRLC-LINKS: REQ-DSO-163
func TestAppendIntoPrefix(t *testing.T) {
	prefix := []byte("PRE:")
	var f Frame
	f.FromSample(richSampleFrame(15, true))
	want, err := EncodeFrame2(&f)
	if err != nil {
		t.Fatal(err)
	}
	got, err := AppendFrame2(append([]byte(nil), prefix...), &f)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(got, prefix) || !bytes.Equal(got[len(prefix):], want) {
		t.Fatal("AppendFrame2 prefix mismatch")
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkEncodeFrame2Codes(b *testing.B) {
	var f Frame
	f.FromSample(richSampleFrame(20480, false))
	f.Header.Cols = 20480
	f.Traces[0].Meas = sampleMeas(1)
	f.Traces[1].Meas = sampleMeas(0.5)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := EncodeFrame2(&f); err != nil {
			b.Fatal(err)
		}
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkEncodeFrame2Precision(b *testing.B) {
	var f Frame
	f.FromSample(richSampleFrame(20480, true))
	f.Header.Cols = 20480
	f.Traces[0].Meas = sampleMeas(1)
	f.Traces[1].Meas = sampleMeas(0.5)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := EncodeFrame2(&f); err != nil {
			b.Fatal(err)
		}
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkEncodeFrame2Unchanged(b *testing.B) {
	var f Frame
	f.Header = FrameHeader{Seq: 42, Unchanged: true, EdgeX: -1, TriggerAt: -1}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := EncodeFrame2(&f); err != nil {
			b.Fatal(err)
		}
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkFromSampleCodes(b *testing.B) {
	src := richSampleFrame(20480, false)
	var f Frame
	f.FromSample(src)
	b.ReportAllocs()
	for b.Loop() {
		f.Reset()
		f.FromSample(src)
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkFromSamplePrecision(b *testing.B) {
	src := richSampleFrame(20480, true)
	var f Frame
	f.FromSample(src)
	b.ReportAllocs()
	for b.Loop() {
		f.Reset()
		f.FromSample(src)
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkFromReplyNative(b *testing.B) {
	rep := FrameReply{
		Seq: 42, Cols: 800, EdgeX: 400, EdgeFrac: 0.5, WinFrac: 1,
		Vpc1: 0.04, Vpc2: 0.04, Ordered: true,
		C1: make([]int16, 800), C2: make([]int16, 800),
		M1: sampleMeas(1), M2: sampleMeas(0.5),
	}
	var f Frame
	f.FromReply(rep)
	b.ReportAllocs()
	for b.Loop() {
		f.FromReply(rep)
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkFromRecord(b *testing.B) {
	const n = 20480
	rep := FrameReply{Seq: 42, Cols: n, EdgeX: 10000.5, SampleS: 2e-9, EdgeFrac: -1, WinFrac: 1, Vpc1: 0.04, Vpc2: 0.04}
	codes := [2][]uint8{make([]uint8, n), make([]uint8, n)}
	var f Frame
	b.ReportAllocs()
	for b.Loop() {
		f.FromRecord(rep, codes, [2][]uint16{})
	}
}
