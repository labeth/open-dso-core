// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package wire

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"slices"
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// cmlLike is a two-channel 8-bit frame with Q8.8 precision words beside
// its codes, 25 codes a division about 128.
// TRLC-LINKS: REQ-DSO-163
func cmlLike(precision bool) *sample.Frame {
	f := &sample.Frame{Content: sample.RawFullRate, Seq: 9, TriggerAt: 1.5, TrigKind: sample.HardwareNode}
	if precision {
		f.Flags |= sample.Precision
	}
	for ch := range 2 {
		f.Traces = append(f.Traces, sample.Trace{
			Ch: ch, Format: sample.CodeFormat{Bits: 8, Storage: sample.U8, Max: 255, Mid: 128},
			Codes8: []uint8{128, 129, 130}, Precision: []uint16{128 << 8, 129<<8 + 128, 130 << 8}, PrecisionFrac: 8,
			Valid: 3, Scale: sample.Scale{Zero: 128, PerCode: 0.04, OffsetV: 0.1}, CodesPerDiv: 25,
		})
	}
	return f
}

// A precision frame serves its words with the scale in their units: the
// same volts and divisions as the codes.
// TRLC-LINKS: REQ-DSO-163
func TestFromSamplePrecision(t *testing.T) {
	var f Frame
	f.FromSample(cmlLike(true))
	tr := f.Traces[0]
	if tr.Fmt.Storage != "u16" || tr.Fmt.Frac != 8 || tr.Fmt.Mid != 128<<8 || len(tr.Codes.U16) != 3 || len(tr.Codes.U8) != 0 {
		t.Fatalf("precision trace: %+v", tr)
	}
	volts := func(w float64) float64 { return (w-tr.Scale.Zero)*tr.Scale.PerCodeV - tr.Scale.OffV }
	if got, want := volts(float64(tr.Codes.U16[1])), (129.5-128)*0.04-0.1; got-want > 1e-12 || want-got > 1e-12 {
		t.Fatalf("volts %g, want %g", got, want)
	}
	if tr.Scale.CodesPerDiv != 25*256 {
		t.Fatalf("codes per div %g", tr.Scale.CodesPerDiv)
	}
	f.FromSample(cmlLike(false))
	if tr := f.Traces[1]; tr.Fmt.Storage != "u8" || len(tr.Codes.U8) != 3 || tr.Scale.CodesPerDiv != 25 {
		t.Fatalf("code trace: %+v", tr)
	}
	if f.Header.TrigKind != "hardware-node" || f.Header.Content != "raw-full-rate" || f.Header.TriggerAt != 1.5 {
		t.Fatalf("header: %+v", f.Header)
	}
}

// The encoder pads the header to 8 bytes, places every segment at an
// 8-byte offset and refuses words that contradict their format.
// TRLC-LINKS: REQ-DSO-163
func TestEncodeFrameLayout(t *testing.T) {
	var f Frame
	f.FromSample(cmlLike(false))
	f.Traces[0].View = Samples{U8: []uint8{1, 2}}
	b, err := EncodeFrame(&f)
	if err != nil {
		t.Fatal(err)
	}
	n := int(binary.LittleEndian.Uint32(b[4:8]))
	var h FrameHeader
	if err := json.Unmarshal(b[8:8+n], &h); err != nil {
		t.Fatal(err)
	}
	start := (8 + n + 7) &^ 7
	want := []Seg{{0, RoleCodes, "u8", 3, 0}, {0, RoleView, "u8", 2, 8}, {1, RoleCodes, "u8", 3, 16}}
	if len(h.Segs) != len(want) {
		t.Fatalf("segs %+v", h.Segs)
	}
	for i, s := range want {
		if h.Segs[i] != s {
			t.Fatalf("seg %d: %+v, want %+v", i, h.Segs[i], s)
		}
	}
	if len(b) != start+16+8 || b[start] != 128 || b[start+8] != 1 || b[start+18] != 130 {
		t.Fatalf("payload % x", b[start:])
	}
	f.Traces[1].Codes = Samples{U16: []uint16{1}}
	if _, err := EncodeFrame(&f); err == nil {
		t.Fatal("u16 words in a u8 trace encoded")
	}
}

// A frame decodes back to the words and scales it was encoded from.
// TRLC-LINKS: REQ-DSO-163
func TestDecodeFrame(t *testing.T) {
	var f Frame
	f.FromSample(cmlLike(true))
	b, err := EncodeFrame(&f)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeFrame(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Traces) != len(f.Traces) || got.Header.Seq != f.Header.Seq {
		t.Fatalf("%d traces seq %d", len(got.Traces), got.Header.Seq)
	}
	for i := range f.Traces {
		w, g := f.Traces[i], got.Traces[i]
		if g.Ch != w.Ch || g.Codes.Len() != w.Codes.Len() || g.Scale != w.Scale {
			t.Fatalf("trace %d: %+v", i, g.TraceHeader)
		}
		for k := range w.Codes.Len() {
			if g.Volts(g.Codes, k) != w.Volts(w.Codes, k) {
				t.Fatalf("trace %d word %d", i, k)
			}
		}
	}
	if _, err := DecodeFrame(b[:9]); err == nil {
		t.Fatal("a cut frame decoded")
	}
}

// A channel that was not read is not on the wire: its line would be read as a
// signal at 0 V.
// TRLC-LINKS: REQ-DSO-163
func TestFromSampleLeavesUnreadChannels(t *testing.T) {
	src := cmlLike(false)
	src.Traces[0].Unread = true
	var f Frame
	for range 2 { // the second time into its own storage
		f.FromSample(src)
		if len(f.Traces) != len(src.Traces)-1 || f.Traces[0].Ch != src.Traces[1].Ch {
			t.Fatalf("%d traces, the first of channel %d", len(f.Traces), f.Traces[0].Ch)
		}
	}
}

// A reply's frame says what its samples are: peak pairs in time order are
// samples, an envelope is flagged as one, raw too; margins become head and
// tail, and the view window takes its trace's format.
// TRLC-LINKS: REQ-DSO-163
func TestFromReply(t *testing.T) {
	base := FrameReply{Seq: 3, Cols: 4, Vpc1: 0.04, Vpc2: 0.02, Off1V: 0.1}
	pairs := base
	pairs.C1, pairs.C2, pairs.PeakDetect, pairs.Ordered = []int16{-1, 7, 8, -1}, []int16{1, 2, 3, 4}, true, true
	pairs.ViewA, pairs.ViewB, pairs.ViewN, pairs.VC1, pairs.VC2 = 0.2, 0.8, 2, []int16{5, 6}, []int16{15, 16}
	var f Frame
	f.FromReply(pairs)
	if h := f.Header; h.Content != "peak-pairs" || !slices.Equal(h.Flags, []string{"ordered"}) || h.ViewN != 2 {
		t.Fatalf("pairs: %+v", h)
	}
	if tr := f.Traces[0]; tr.Head != 1 || tr.Tail != 1 || !bytes.Equal(tr.Codes.U8, []byte{7, 8}) || !bytes.Equal(tr.View.U8, []byte{5, 6}) {
		t.Fatalf("pairs C1: %+v", tr)
	}

	words := pairs
	words.FractionBits, words.Q1, words.Q2 = 8, []uint16{0, 7<<8 | 5, 8 << 8, 0}, []uint16{1, 2, 3, 4}
	f.FromReply(words)
	if tr := f.Traces[0]; tr.Fmt.Frac != 8 || !slices.Equal(tr.Codes.U16, []uint16{7<<8 | 5, 8 << 8}) || !slices.Equal(tr.View.U16, []uint16{5 << 8, 6 << 8}) || len(tr.View.U8) != 0 {
		t.Fatalf("precision C1: %+v", tr)
	}
	if _, err := EncodeFrame(&f); err != nil {
		t.Fatal(err)
	}

	env := base
	env.IsEnv, env.PeakDetect = true, true
	env.E1Min, env.E1Max, env.E2Min, env.E2Max = []int16{1, 2, 3, 4}, []int16{5, 6, 7, 8}, []int16{1, 1, 1, 1}, []int16{2, 2, 2, 2}
	f.FromReply(env)
	if !slices.Equal(f.Header.Flags, []string{FlagEnvelope}) || !bytes.Equal(f.Traces[0].Max.U8, []byte{5, 6, 7, 8}) || f.Traces[0].Codes.Len() != 0 {
		t.Fatalf("envelope: %+v %+v", f.Header, f.Traces[0])
	}
	// an envelope over a plain record says so by its flag alone: its content
	// is not peak pairs, and a mask is built from its raw codes
	env.PeakDetect = false
	f.FromReply(env)
	if f.Header.Content != "" || !slices.Equal(f.Header.Flags, []string{FlagEnvelope}) {
		t.Fatalf("envelope of a plain record: %+v", f.Header)
	}
}

// The raw shape carries both channels' record whole under the raw role: the
// codes, or the precision words where both channels have them.
// TRLC-LINKS: REQ-DSO-163
func TestFromRecord(t *testing.T) {
	codes, words := [2][]uint8{{1, 2, 3}, {4, 5, 6}}, [2][]uint16{{256, 513, 768}, {1024, 1280, 1536}}
	for _, precision := range []bool{false, true} {
		w := [2][]uint16{}
		if precision {
			w = words
		}
		var f Frame
		f.FromRecord(FrameReply{Seq: 9, Cols: 3, EdgeX: 1.5, SampleS: 2e-9, Vpc1: 0.04, Vpc2: 0.08}, codes, w)
		b, err := EncodeFrame(&f)
		if err != nil {
			t.Fatal(err)
		}
		got, err := DecodeFrame(b)
		if err != nil {
			t.Fatal(err)
		}
		if h := got.Header; !h.Raw || h.Seq != 9 || len(h.Segs) != 2 || h.Segs[0].Role != RoleRaw || h.EdgeX != 1.5 || h.TriggerAt != 1.5 {
			t.Fatalf("header %+v", h)
		}
		if tr := got.Traces[1]; precision != slices.Equal(tr.Codes.U16, words[1]) || precision == bytes.Equal(tr.Codes.U8, codes[1]) || math.Abs(tr.Volts(tr.Codes, 0)-(4-128)*0.08) > 1e-12 {
			t.Fatalf("precision %v: C2 %+v", precision, tr)
		}
	}
}
