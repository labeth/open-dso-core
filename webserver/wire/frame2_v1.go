// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package wire

import (
	"encoding/binary"
	"encoding/json"
	"errors"
)

// FromReply fills f from a v1 reply: the two-channel 8-bit frame a v1 scope
// builds, at 25 codes a division about code 128 (volts = (code − 128)·vpc −
// off). Its -1 margins become each trace's head and tail, its envelope the
// min and max segments, its Q8.8 precision words u16 codes with 8 fraction
// bits, and its view window the view segments. A scope that builds v1
// replies serves v2 with it until it fills f from its own frames. f copies
// all it keeps but the measurements, so rep may be released after it.
// TRLC-LINKS: REQ-DSO-163
func (f *Frame) FromReply(rep FrameReply) {
	f.Reset()
	f.Header = FrameHeader{
		Seq: rep.Seq, Unchanged: rep.Unchanged,
		SampleS: rep.SampleS, CaptureS: rep.CaptureSampleS, AcqDecim: int(rep.Decimation), TriggerAt: rep.EdgeX,
		TrigKind: rep.TriggerKind, TdivS: rep.TdivS, DisplayedS: rep.DisplayedS, Cols: rep.Cols, ColSpanS: rep.ColSpanS,
		DtS: rep.DtS, Depth: rep.Depth, CaptureDep: rep.CaptureDepth, WinCols: rep.WinCols, EdgeX: rep.EdgeX,
		EdgeFrac: rep.EdgeFrac, WinFrac: rep.WinFrac, StreamSeq: rep.StreamSeq,
		WindowNs: rep.WindowNs, GapNs: rep.GapNs, Ptp: rep.Ptp, Interp: rep.Interp,
		Norm: rep.Norm, Trigd: rep.Trigd, Coherent: rep.Coherent, Degraded: rep.Degraded,
		Filter: rep.Filter, FilterGuard: rep.FilterGuard, BandwidthHz: rep.BandwidthHz, PassbandHz: rep.PassbandHz,
		NoiseGainIdeal: rep.NoiseGainIdeal, MeasSeq: rep.MeasSeq, EdgeRead: rep.EdgeRead,
	}
	switch {
	case rep.PeakDetect || rep.IsEnv:
		f.Header.Content = "peak-pairs"
	case rep.FullRate:
		f.Header.Content = "raw-full-rate"
	}
	if rep.Ordered {
		f.flagsBuf = append(f.flagsBuf[:0], "ordered")
		f.Header.Flags = f.flagsBuf
	}
	if len(rep.Held) > 0 {
		f.heldBuf = append(f.heldBuf[:0], rep.Held...)
		f.Header.Held = f.heldBuf
	}
	if rep.MatchEndS != nil {
		f.matchEnd = *rep.MatchEndS
		f.Header.MatchEndS = &f.matchEnd
	}
	if rep.Unchanged {
		return
	}
	precision := rep.FractionBits == 8 && len(rep.Q1) > 0 && len(rep.Q1) == len(rep.C1) && len(rep.Q2) == len(rep.C2)
	type chv1 struct {
		c, emin, emax, view []int16
		q                   []uint16
		vpc, off            float64
		clip                bool
	}
	chans := [2]chv1{
		{rep.C1, rep.E1Min, rep.E1Max, rep.VC1, rep.Q1, rep.Vpc1, rep.Off1V, rep.Clip1},
		{rep.C2, rep.E2Min, rep.E2Max, rep.VC2, rep.Q2, rep.Vpc2, rep.Off2V, rep.Clip2},
	}
	for ch, c := range chans {
		if len(c.c) == 0 && len(c.emin) == 0 {
			continue
		}
		idx := len(f.Traces)
		if idx < cap(f.Traces) {
			f.Traces = f.Traces[:idx+1]
		} else {
			f.Traces = append(f.Traces, FrameTrace{})
		}
		t := &f.Traces[idx]
		t.TraceHeader = TraceHeader{
			Ch: ch, Fmt: CodeFormat{Bits: 8, Storage: "u8", Mid: 128, Max: 255},
			Scale: TraceScale{Zero: 128, PerCodeV: c.vpc, OffV: c.off, CodesPerDiv: 25}, Clip: c.clip,
		}
		if ch == 0 {
			t.Meas = rep.M1
		} else {
			t.Meas = rep.M2
		}
		t.Codes = Samples{U8: t.Codes.U8[:0], U16: t.Codes.U16[:0]}
		t.Min = Samples{U8: t.Min.U8[:0], U16: t.Min.U16[:0]}
		t.Max = Samples{U8: t.Max.U8[:0], U16: t.Max.U16[:0]}
		t.View = Samples{U8: t.View.U8[:0], U16: t.View.U16[:0]}
		head, tail := margins(c.c)
		switch {
		case rep.IsEnv:
			t.Min.U8, t.Max.U8 = codes8Into(t.Min.U8, c.emin), codes8Into(t.Max.U8, c.emax)
		case precision:
			t.Fmt = CodeFormat{Bits: 8, Storage: "u16", Frac: 8, Mid: 128 << 8, Max: 255 << 8}
			t.Scale = TraceScale{Zero: 128 << 8, PerCodeV: c.vpc / 256, OffV: c.off, CodesPerDiv: 25 << 8}
			t.Codes.U16 = reuse(t.Codes.U16, c.q[head:len(c.q)-tail], len(c.q)-head-tail)
			t.Head, t.Tail = head, tail
		default:
			t.Codes.U8 = codes8Into(t.Codes.U8, c.c[head:len(c.c)-tail])
			t.Head, t.Tail = head, tail
		}
		if !rep.IsEnv && rep.ViewN > 0 && len(c.view) == rep.ViewN && !precision {
			t.View.U8 = codes8Into(t.View.U8, c.view)
		}
	}
	if len(f.Traces) == 2 && (len(f.Traces[0].View.U8) == 0) == (len(f.Traces[1].View.U8) == 0) && len(f.Traces[0].View.U8) > 0 {
		f.Header.ViewA, f.Header.ViewB, f.Header.ViewN = rep.ViewA, rep.ViewB, rep.ViewN
	} else {
		for i := range f.Traces {
			f.Traces[i].View.U8 = f.Traces[i].View.U8[:0]
			f.Traces[i].View.U16 = f.Traces[i].View.U16[:0]
		}
	}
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

// DecodeRawFrame reads a v1 raw-shape frame as EncodeRawFrame wrote it.
// TRLC-LINKS: REQ-DSO-163
func DecodeRawFrame(b []byte) (RawFrame, error) {
	if len(b) < 8 || b[0] != BinMagic {
		return RawFrame{}, errors.New("not a v1 frame")
	}
	flags := b[1]
	if flags&FlagRaw == 0 {
		return RawFrame{}, errors.New("not a raw-shape frame")
	}
	n := int(binary.LittleEndian.Uint32(b[4:8]))
	if n < 0 || 8+n > len(b) {
		return RawFrame{}, errors.New("a short frame header")
	}
	var rf RawFrame
	if err := json.Unmarshal(b[8:8+n], &rf.Header); err != nil {
		return RawFrame{}, err
	}
	rf.Unchanged, rf.Empty, rf.Precision = flags&FlagUnchanged != 0, flags&FlagEmpty != 0, flags&FlagPrecision != 0
	rf.Payload = append([]byte(nil), b[8+n:]...)
	return rf, nil
}

// Reply is the raw frame as the v1 reply it carries: its codes in C1 and
// C2, and with precision its Q8.8 words in Q1 and Q2 beside the codes they
// round to (FromReply then reads the words).
// TRLC-LINKS: REQ-DSO-163
func (f RawFrame) Reply() FrameReply {
	rep := f.Header
	if f.Unchanged {
		return rep
	}
	b := rep.Buf
	if b == nil {
		b = new(ReplyBuf)
	}
	if f.Precision {
		n := len(f.Payload) / 4
		rep.Q1, rep.Q2 = b.words(0, n), b.words(1, n)
		rep.C1, rep.C2 = b.codes(0, n), b.codes(1, n)
		for i := range n {
			q1 := binary.LittleEndian.Uint16(f.Payload[2*i:])
			q2 := binary.LittleEndian.Uint16(f.Payload[2*(n+i):])
			rep.Q1[i], rep.Q2[i] = q1, q2
			rep.C1[i], rep.C2[i] = roundQ88(q1), roundQ88(q2)
		}
		rep.FractionBits = 8
		return rep
	}
	n := len(f.Payload) / 2
	rep.C1, rep.C2 = b.codes(0, n), b.codes(1, n)
	for i := range n {
		rep.C1[i], rep.C2[i] = int16(f.Payload[i]), int16(f.Payload[n+i])
	}
	return rep
}

// roundQ88 is a Q8.8 word's nearest code.
// TRLC-LINKS: REQ-DSO-163
func roundQ88(q uint16) int16 {
	return int16(min((uint32(q)+0x80)>>8, 255))
}

// RawV2 is a v1 raw-shape frame (DecodeRawFrame) in wire v2, as a scope
// that builds v1 replies serves ?v=2&raw=1: its reply's traces, marked raw.
// TRLC-LINKS: REQ-DSO-163
func RawV2(f RawFrame) ([]byte, error) {
	var v2 Frame
	v2.FromReply(f.Reply())
	v2.Header.Raw = true
	return EncodeFrame2(&v2)
}
