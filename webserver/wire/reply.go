// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package wire

import "github.com/labeth/open-dso-core/measure"

// FrameReply is a two-channel 8-bit scope's published frame as it builds it
// for the page: the display codes per channel, -1 where the screen holds no
// sample (contiguous runs at the head and the tail), the scales and the
// measurements. FromReply turns it into the wire frame.
// TRLC-LINKS: REQ-DSO-163
type FrameReply struct {
	NoiseGainIdeal float64
	PassbandHz     float64
	DroopHz        float64
	Q1, Q2         []uint16
	FractionBits   uint8
	Decimation     uint32
	BandwidthHz    float64
	FilterGuard    int
	Filter         string
	CaptureDepth   int
	TriggerKind    string
	Seq            uint64
	Unchanged      bool
	C1             []int16
	C2             []int16
	IsEnv          bool
	// PeakDetect: the samples are (min, max) pairs per bucket, sample_s apart -
	// extremes, not a time series; spectra and timing use the pair midpoints.
	PeakDetect bool
	// Ordered: a peak-detect frame whose pairs are in time order, so it decodes
	// as samples sample_s apart (the live envelope; engine orderEnvelope).
	Ordered bool
	// FullRate: the converters' own samples at the full rate (engine
	// Frame.FullRate), the only frames the eye folds.
	FullRate bool
	// CaptureSampleS is the converters' sample interval when it differs from
	// sample_s (a peak-detect frame): the rate the scope really sampled at.
	CaptureSampleS float64
	E1Min          []int16
	E1Max          []int16
	E2Min          []int16
	E2Max          []int16
	EdgeX          float64
	// MatchEndS is where the hardware UART matcher received the matched
	// character's stop bit, seconds after the trigger point (engine
	// Frame.MatchEndS): the page's UART decode frames the characters back to
	// back with it from there. Absent without such a match.
	MatchEndS  *float64
	Ptp        int
	TdivS      float64
	DisplayedS float64
	Interp     bool
	Norm       bool
	Trigd      bool
	Coherent   bool
	Degraded   bool // native-fast dead tail survived retries: half-capture

	// Scale factors the client uses for cursors/FFT/XY/measurements.
	Cols     int     // number of columns returned per trace
	ColSpanS float64 // seconds spanned by the whole column array

	// DtS is the TRUE capture time per served point. It differs from
	// col_span_s/cols on the 1–200 ns/div bands, where the display window is
	// deliberately sized at the 1 ns nominal while the hardware samples every
	// 2 ns (spec 04 §6): col_span_s carries the nominal so the screen matches
	// the labelled tdiv, and anything reconstructing real time from the served
	// points (CSV/sigrok export, decode) must use dt_s instead. 0 on envelope/
	// roll frames, which aggregate many acquisitions and have no per-point time.
	DtS float64

	// Deep-memory (full=1 on decimated bands): the served array is the FULL
	// drained record, not the 10-div screen slice; the client windows it.
	Depth    int     // full-record sample count served (0 = not deep)
	EdgeFrac float64 // trigger anchor as a fraction of the served array (-1 = free-run)
	WinFrac  float64 // one 10-div screen as a fraction of the served array (1 = whole)
	// Held is a roll view's served sample ranges [a, b) no capture covered:
	// time between chunks, a gap in the trace, no signal.
	Held [][2]int
	// The page's zoom into a live envelope at full detail (its view window,
	// leased with view=): ViewN values a channel, coupled as the trace is,
	// the first at ViewA and the last at ViewB of the served array (value i
	// of n at i/(n-1), as the page draws them).
	ViewA float64
	ViewB float64
	ViewN int
	VC1   []int16
	VC2   []int16

	// Stream/stitch mode: continuity so the client stitches windows on one axis.
	StreamSeq uint64    // monotonic window counter (0 = not a stream frame)
	WindowNs  int64     // this window's captured duration
	GapNs     int64     // blackout (drain+re-arm) before this window
	Vpc1      float64   // volts per ADC code, CH1 (Vdiv/32)
	Vpc2      float64   // volts per ADC code, CH2
	On1, On2  Divisions // the divisions the page shows each channel on; zero: the record's own
	As        [2]ReadAs // how the channels' numbers were worked out
	Off1V     float64   // applied offset volts (input-referred)
	Off2V     float64

	M1 *measure.Result // CH1 auto-measurements
	M2 *measure.Result // CH2
	// MeasSeq is the frame M1 and M2 were measured on (reused for the frames
	// of the next 200 ms while running), EdgeRead that frame's edge-window
	// read: statistics count each reading once.
	MeasSeq  uint64
	EdgeRead uint64
	ScaleGen uint64 // the settings the frame's values are of (sample.Frame.ScaleGen)

	Clip1 bool // CH1 railed against the ADC full scale
	Clip2 bool // CH2 railed — readings/measurements suspect

	// SampleS is the per-sample capture interval. The raw shape (?raw=1) serves the un-windowed, un-interpolated record for the
	// super-resolution stacker; edge_x is then an absolute (sub-sample)
	// index into that record.
	SampleS float64
	WinCols int

	// Absent marks the channels the record holds no samples of (off when it was
	// taken): of such a channel the scale is sent, no samples and no readings.
	Absent [2]bool

	// Lent, when its channels hold words, are a long record's codes where
	// they lie (or its Q8.8 words, FractionBits 8), in place of C1, C2, Q1
	// and Q2.
	Lent [2]LentSamples

	// Buf, when set, is the borrowed storage of the reply's arrays: whoever
	// reads the reply hands it back with Release.
	Buf *ReplyBuf
}

// FromReply fills f from a two-channel 8-bit scope's reply, at 25 codes a
// division about code 128 (volts = (code − 128)·vpc − off). Its -1 margins
// become each trace's head and tail, its envelope the min and max segments,
// its Q8.8 precision words u16 codes with 8 fraction bits, and its view
// window the view segments. f copies all it keeps but the measurements, so
// rep may be released after it.
// TRLC-LINKS: REQ-DSO-163
func (f *Frame) FromReply(rep FrameReply) {
	f.replyHeader(&rep)
	if rep.Unchanged {
		return
	}
	lent := rep.Lent[0].Len() > 0
	precision := rep.FractionBits == 8 && lent || rep.FractionBits == 8 && len(rep.Q1) > 0 && len(rep.Q1) == len(rep.C1) && len(rep.Q2) == len(rep.C2)
	view := !rep.IsEnv && rep.ViewN > 0 && len(rep.VC1) == rep.ViewN && len(rep.VC2) == rep.ViewN
	if view {
		f.Header.ViewA, f.Header.ViewB, f.Header.ViewN = rep.ViewA, rep.ViewB, rep.ViewN
	}
	for ch, c := range [2]struct {
		c, emin, emax, view []int16
		q                   []uint16
	}{
		{rep.C1, rep.E1Min, rep.E1Max, rep.VC1, rep.Q1},
		{rep.C2, rep.E2Min, rep.E2Max, rep.VC2, rep.Q2},
	} {
		if rep.Absent[ch] {
			f.absentTrace(&rep, ch, precision)
			continue
		}
		if len(c.c) == 0 && len(c.emin) == 0 && !lent {
			continue
		}
		t := f.replyTrace(&rep, ch, precision)
		if rep.IsEnv {
			t.Min.U8, t.Max.U8 = codes8Into(t.Min.U8, c.emin), codes8Into(t.Max.U8, c.emax)
			continue
		}
		t.Head, t.Tail = margins(c.c)
		switch {
		case lent:
			t.Lent = rep.Lent[ch]
		case precision:
			t.Codes.U16 = append(t.Codes.U16, c.q[t.Head:len(c.q)-t.Tail]...)
		default:
			t.Codes.U8 = codes8Into(t.Codes.U8, c.c[t.Head:len(c.c)-t.Tail])
		}
		switch {
		case !view:
		case precision: // a segment's words are its trace's
			for _, v := range c.view {
				t.View.U16 = append(t.View.U16, uint16(v&0xff)<<8)
			}
		default:
			t.View.U8 = codes8Into(t.View.U8, c.view)
		}
	}
}

// FromRecord fills f with the raw shape (?raw=1) of a two-channel 8-bit
// scope: rep's header over the un-windowed record, each channel's codes, or
// its Q8.8 precision words where both have them. The words are copied.
// TRLC-LINKS: REQ-DSO-163
func (f *Frame) FromRecord(rep FrameReply, codes [2][]uint8, words [2][]uint16) {
	f.replyHeader(&rep)
	f.Header.Raw = true
	if rep.Unchanged {
		return
	}
	precision := len(words[0]) > 0 && len(words[0]) == len(codes[0]) && len(words[1]) == len(codes[1])
	lent := rep.Lent[0].Len() > 0
	wide := precision || lent && rep.Lent[0].storage() == "u16"
	for ch := range codes {
		if rep.Absent[ch] {
			f.absentTrace(&rep, ch, wide)
			continue
		}
		t := f.replyTrace(&rep, ch, wide)
		switch {
		case lent:
			t.Lent = rep.Lent[ch]
		case precision:
			t.Codes.U16 = append(t.Codes.U16, words[ch]...)
		default:
			t.Codes.U8 = append(t.Codes.U8, codes[ch]...)
		}
	}
}

// replyHeader empties f and fills its header from a reply's fields.
// TRLC-LINKS: REQ-DSO-163
func (f *Frame) replyHeader(rep *FrameReply) {
	f.Reset()
	f.Header = FrameHeader{
		Seq: rep.Seq, Unchanged: rep.Unchanged,
		SampleS: rep.SampleS, CaptureS: rep.CaptureSampleS, AcqDecim: int(rep.Decimation), TriggerAt: rep.EdgeX,
		TrigKind: rep.TriggerKind, TdivS: rep.TdivS, DisplayedS: rep.DisplayedS, Cols: rep.Cols, ColSpanS: rep.ColSpanS,
		DtS: rep.DtS, Depth: rep.Depth, CaptureDep: rep.CaptureDepth, WinCols: rep.WinCols, EdgeX: rep.EdgeX,
		EdgeFrac: rep.EdgeFrac, WinFrac: rep.WinFrac, StreamSeq: rep.StreamSeq,
		WindowNs: rep.WindowNs, GapNs: rep.GapNs, Ptp: rep.Ptp, Interp: rep.Interp,
		Norm: rep.Norm, Trigd: rep.Trigd, Coherent: rep.Coherent, Degraded: rep.Degraded,
		Filter: rep.Filter, FilterGuard: rep.FilterGuard, BandwidthHz: rep.BandwidthHz, PassbandHz: rep.PassbandHz, DroopHz: rep.DroopHz,
		NoiseGainIdeal: rep.NoiseGainIdeal, MeasSeq: rep.MeasSeq, EdgeRead: rep.EdgeRead, ScaleGen: rep.ScaleGen,
	}
	switch {
	case rep.PeakDetect:
		f.Header.Content = "peak-pairs"
	case rep.FullRate:
		f.Header.Content = "raw-full-rate"
	}
	flags := f.flagsBuf[:0]
	if rep.Ordered {
		flags = append(flags, "ordered")
	}
	if rep.IsEnv {
		flags = append(flags, FlagEnvelope)
	}
	if f.flagsBuf = flags; len(flags) > 0 {
		f.Header.Flags = flags
	}
	if len(rep.Held) > 0 {
		f.heldBuf = append(f.heldBuf[:0], rep.Held...)
		f.Header.Held = f.heldBuf
	}
	if rep.MatchEndS != nil {
		f.matchEnd = *rep.MatchEndS
		f.Header.MatchEndS = &f.matchEnd
	}
}

// replyTrace appends channel ch's trace to f, its header from the reply and
// its segments empty over the storage they had: 8-bit codes, or with
// precision u16 words of 8 fraction bits.
// TRLC-LINKS: REQ-DSO-163
func (f *Frame) replyTrace(rep *FrameReply, ch int, precision bool) *FrameTrace {
	if n := len(f.Traces); n < cap(f.Traces) {
		f.Traces = f.Traces[:n+1]
	} else {
		f.Traces = append(f.Traces, FrameTrace{})
	}
	t := &f.Traces[len(f.Traces)-1]
	for _, s := range [...]*Samples{&t.Codes, &t.Min, &t.Max, &t.View} {
		s.U8, s.U16 = s.U8[:0], s.U16[:0]
	}
	t.Lent = LentSamples{}
	vpc, off, clip, meas := rep.Vpc1, rep.Off1V, rep.Clip1, rep.M1
	if ch == 1 {
		vpc, off, clip, meas = rep.Vpc2, rep.Off2V, rep.Clip2, rep.M2
	}
	on := rep.On1
	if ch == 1 {
		on = rep.On2
	}
	zero, cpd, off := on.place(vpc, off)
	t.TraceHeader = TraceHeader{
		Ch: ch, Fmt: CodeFormat{Bits: 8, Storage: "u8", Mid: 128, Max: 255},
		Scale: TraceScale{Zero: zero, PerCodeV: vpc, OffV: off, CodesPerDiv: cpd}, ReadAs: rep.As[ch], Clip: clip, Meas: meas,
	}
	if precision {
		t.Fmt = CodeFormat{Bits: 8, Storage: "u16", Frac: 8, Mid: 128 << 8, Max: 255 << 8}
		t.Scale = TraceScale{Zero: zero * 256, PerCodeV: vpc / 256, OffV: off, CodesPerDiv: cpd * 256}
	}
	return t
}

// Divisions are the volts a code of 25 a division, and the offset, of the
// settings a channel is shown at.
type Divisions struct{ OffV, Vpc float64 }

// place is the scale of 8-bit codes that read (code - 128)*vpc - off and are
// drawn on divisions d: the code at its centre line, the codes a division and
// the offset. The volts stay the record's; a record taken at d is drawn at 25
// codes a division about 128.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-163
func (d Divisions) place(vpc, off float64) (zero, codesPerDiv, offV float64) {
	if !(d.Vpc > 0) || vpc == 0 || d.Vpc == vpc && d.OffV == off {
		return 128, 25, off
	}
	return 128 + (off-d.OffV)/vpc, 25 * d.Vpc / vpc, d.OffV
}

// absentTrace is replyTrace for a channel without samples: its scale alone. A
// flat line in their place would be read as a signal at 0 V.
// TRLC-LINKS: REQ-DSO-163
func (f *Frame) absentTrace(rep *FrameReply, ch int, precision bool) {
	t := f.replyTrace(rep, ch, precision)
	t.Meas, t.Clip = nil, false
}

// margins counts c's contiguous -1 head and tail runs.
// TRLC-LINKS: REQ-DSO-163
func margins(c []int16) (head, tail int) {
	for head < len(c) && c[head] < 0 {
		head++
	}
	for tail < len(c)-head && c[len(c)-1-tail] < 0 {
		tail++
	}
	return head, tail
}

// codes8Into narrows c into dst as bytes (display codes, 0..255), reusing
// dst's backing array when large enough.
// TRLC-LINKS: REQ-DSO-163
func codes8Into(dst []uint8, c []int16) []uint8 {
	n := len(c)
	if cap(dst) >= n {
		dst = dst[:n]
	} else {
		dst = make([]uint8, n)
	}
	for i, v := range c {
		dst[i] = uint8(v & 0xff)
	}
	return dst
}
