// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package wire

import (
	"encoding/binary"
	"fmt"
	"slices"

	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
)

// The frame wire (/api/frame.bin), all integers little-endian:
//
//	[0:4]   "DSF2"
//	[4:8]   u32 H = JSON header byte length
//	[8:8+H] UTF-8 JSON header (FrameHeader), its traces and segs filled
//	pad     zero bytes to a multiple of 8 from the message start
//	payload the segments of header.segs; each starts at its at (bytes from
//	        the payload start, a multiple of 8) and holds n words of its
//	        storage, so a client views it in place as a typed array
//
// Any number of channels and any code format travel the same way: a trace
// says how its stored words read as volts (scale) and as divisions
// (codes_per_div), and the payload carries the words as the scope stored
// them, with no conversion.

// FrameMagic2 is a frame's first four bytes.
var FrameMagic2 = [4]byte{'D', 'S', 'F', '2'}

// The segment roles of a frame.
const (
	RoleCodes = "codes" // the trace's samples
	RoleMin   = "min"   // peak pairs: each bucket's lowest word
	RoleMax   = "max"   // peak pairs: each bucket's highest word
	RoleView  = "view"  // the leased view window at full detail
	RoleRaw   = "raw"   // the un-windowed record (?raw=1)
)

// FlagEnvelope is the header flag of a frame that stands for a display
// envelope (sample.Envelope): a min and a max a column, no samples in time.
const FlagEnvelope = "envelope"

// CodeFormat is sample.CodeFormat as the wire names it: how a trace's
// stored words map to the converter's codes.
type CodeFormat struct {
	Bits    uint8  `json:"bits"`
	Storage string `json:"storage"` // "u8" or "u16"
	Shift   uint8  `json:"shift"`   // left alignment of the code in its word
	Frac    uint8  `json:"frac"`    // fraction bits below one code
	Mid     uint32 `json:"mid"`
	Min     uint32 `json:"min"`
	Max     uint32 `json:"max"`
}

// FormatOf is f as the wire names it.
// TRLC-LINKS: REQ-DSO-163
func FormatOf(f sample.CodeFormat) CodeFormat {
	var st string
	switch f.Storage {
	case sample.U8:
		st = "u8"
	case sample.U16:
		st = "u16"
	default:
		if b, err := f.Storage.MarshalText(); err == nil {
			st = string(b)
		}
	}
	return CodeFormat{Bits: f.Bits, Storage: st, Shift: f.Shift, Frac: f.Frac, Mid: f.Mid, Min: f.Min, Max: f.Max}
}

// TraceScale reads a trace's stored words, at the probe tip:
// volts = (word − Zero)·PerCodeV − OffV, and on the screen
// divisions = (word − Zero)/CodesPerDiv + the channel's offset in divisions.
// Every value is in stored-word units, fraction bits included.
type TraceScale struct {
	Zero        float64 `json:"zero"`
	PerCodeV    float64 `json:"per_code_v"`
	OffV        float64 `json:"off_v"`
	CodesPerDiv float64 `json:"codes_per_div"`
}

// ReadAs is how a channel's numbers were worked out on its record: the coupling
// shown, the probe factor (0: not said) and the invert, which no record holds. A
// page shows none that were worked out with others than the settings' of now.
type ReadAs struct {
	Coupling string  `json:"coupling,omitempty"` // "DC", "AC", "GND"
	Probe    float64 `json:"probe,omitempty"`
	Invert   bool    `json:"invert,omitempty"`
}

// TraceHeader is one channel's entry in a frame header.
type TraceHeader struct {
	Ch    int        `json:"ch"`
	Fmt   CodeFormat `json:"fmt"`
	Scale TraceScale `json:"scale"`
	ReadAs
	Clip bool            `json:"clip,omitempty"` // railed against full scale: readings suspect
	Head int             `json:"head,omitempty"` // columns before the record (no samples served there)
	Tail int             `json:"tail,omitempty"` // columns after it
	Meas *measure.Result `json:"meas,omitempty"`
}

// Seg places one payload segment.
type Seg struct {
	Ch      int    `json:"ch"`
	Role    string `json:"role"`
	Storage string `json:"storage"`
	N       int    `json:"n"`  // words
	At      int    `json:"at"` // bytes from the payload start
}

// FrameHeader is a frame's JSON header: every field that is not per channel,
// what the samples are, and the traces and their segments. The encoder fills
// Traces and Segs from the frame's traces.
type FrameHeader struct {
	Seq       uint64 `json:"seq"`
	Unchanged bool   `json:"unchanged,omitempty"`
	Raw       bool   `json:"raw,omitempty"` // the raw shape: segments of role raw

	Content   string   `json:"content,omitempty"` // sample.Content's name
	Flags     []string `json:"flags,omitempty"`   // sample.ContentFlag names
	SampleS   float64  `json:"sample_s,omitempty"`
	CaptureS  float64  `json:"capture_s,omitempty"`
	AcqDecim  int      `json:"acq_decim,omitempty"`
	TriggerAt float64  `json:"trigger_at"`
	TrigKind  string   `json:"trig_kind,omitempty"`

	TdivS      float64  `json:"tdiv_s"`
	DisplayedS float64  `json:"displayed_sdiv_s"`
	Cols       int      `json:"cols"`
	ColSpanS   float64  `json:"col_span_s"`
	DtS        float64  `json:"dt_s,omitempty"`
	Depth      int      `json:"depth,omitempty"`
	CaptureDep int      `json:"capture_depth,omitempty"`
	WinCols    int      `json:"win_cols,omitempty"`
	EdgeX      float64  `json:"edge_x"`
	EdgeFrac   float64  `json:"edge_frac"`
	WinFrac    float64  `json:"win_frac"`
	Held       [][2]int `json:"held,omitempty"`
	ViewA      float64  `json:"view_a,omitempty"`
	ViewB      float64  `json:"view_b,omitempty"`
	ViewN      int      `json:"view_n,omitempty"`
	StreamSeq  uint64   `json:"stream_seq,omitempty"`
	WindowNs   int64    `json:"window_ns,omitempty"`
	GapNs      int64    `json:"gap_ns,omitempty"`
	MatchEndS  *float64 `json:"match_end_s,omitempty"`
	Ptp        int      `json:"ptp"`
	Interp     bool     `json:"interp"`
	Norm       bool     `json:"norm"`
	Trigd      bool     `json:"trigd"`
	Coherent   bool     `json:"coherent"`
	Degraded   bool     `json:"degraded,omitempty"`

	Filter         string  `json:"filter,omitempty"`
	FilterGuard    int     `json:"filter_guard,omitempty"`
	BandwidthHz    float64 `json:"bandwidth_hz,omitempty"`
	PassbandHz     float64 `json:"passband_hz,omitempty"`
	NoiseGainIdeal float64 `json:"noise_gain_ideal,omitempty"`
	DroopHz        float64 `json:"droop_hz,omitempty"`
	MeasSeq        uint64  `json:"meas_seq,omitempty"`
	EdgeRead       uint64  `json:"edge_read,omitempty"`
	// ScaleGen names the settings the frame's values are of, as the status's
	// scale_gen does those of now: a page shows no reading of older ones.
	ScaleGen uint64 `json:"scale_gen,omitempty"`

	Traces []TraceHeader `json:"traces,omitempty"`
	Segs   []Seg         `json:"segs,omitempty"`
}

// Samples is one segment's words: U8 or U16, as the trace's storage says.
type Samples struct {
	U8  []uint8
	U16 []uint16
}

// Len is the segment's word count.
// TRLC-LINKS: REQ-DSO-163
func (s Samples) Len() int { return max(len(s.U8), len(s.U16)) }

// storage names the segment's word type; "" when it holds none.
// TRLC-LINKS: REQ-DSO-163
func (s Samples) storage() string {
	switch {
	case len(s.U16) > 0:
		return "u16"
	case len(s.U8) > 0:
		return "u8"
	}
	return ""
}

// FrameTrace is one channel of a frame: its header entry and its
// segments' words. A peak-pairs trace fills Min and Max; a raw frame's
// trace fills Codes, sent as role raw.
type FrameTrace struct {
	TraceHeader
	Codes, Min, Max, View Samples
	// Lent, when it holds words, is sent in Codes' place. It is a long
	// record's own memory, not the frame's: good only while its lender says.
	Lent LentSamples
}

// LentSamples are a record's words where they lie, and the coupling display
// transform they are sent under.
type LentSamples struct {
	Samples
	Shift int  // added to each word, within its storage's range
	Flat  bool // each word is sent as mid-scale (a grounded input)
	// Line, when over 0, is a flat line of so many words that lie nowhere (a
	// channel the record does not hold), Wide ones of 16 bits.
	Line int
	Wide bool
}

// Len is the segment's word count.
// TRLC-LINKS: REQ-DSO-163
func (s LentSamples) Len() int { return max(s.Samples.Len(), s.Line) }

// storage names the segment's word type; "" when it holds none.
// TRLC-LINKS: REQ-DSO-163
func (s LentSamples) storage() string {
	switch {
	case s.Line > 0 && s.Wide:
		return "u16"
	case s.Line > 0:
		return "u8"
	}
	return s.Samples.storage()
}

// Frame is a published frame as /api/frame.bin serves it. A scope fills it (FromSample
// does the parts a sample.Frame holds; the shaping fields of Header are
// the scope's), and EncodeFrame lays it out. It owns its memory; the
// server reuses one across requests.
type Frame struct {
	Header FrameHeader
	Traces []FrameTrace

	// The header's own storage, kept across Reset. A slice a scope set in
	// Header stays the scope's: it is never taken over.
	flagsBuf  []string
	tracesBuf []TraceHeader
	segsBuf   []Seg
	heldBuf   [][2]int
	matchEnd  float64
}

// Reset empties f for reuse, keeping its own storage.
// TRLC-LINKS: REQ-DSO-163
func (f *Frame) Reset() {
	for i := range f.Traces {
		f.Traces[i].Lent = LentSamples{}
	}
	*f = Frame{Traces: f.Traces[:0], flagsBuf: f.flagsBuf, tracesBuf: f.tracesBuf, segsBuf: f.segsBuf, heldBuf: f.heldBuf}
}

// flagNames are sample.ContentFlag's bits by name, low bit first.
var flagNames = [...]string{"ordered", "interp", "roll", "held", "segmented", "precision", FlagEnvelope}

// trigKindNames are sample.TrigKind's names.
var trigKindNames = [...]string{"", "hardware-node", "software-refined", "forced", "stream-stop"}

// FromSample fills f's header and traces from a published sample frame:
// what the samples are, the timing, the trigger, the state and every
// trace's words, format and scale. A trace with precision words on a frame
// flagged Precision is served as those words (u16 with their fraction
// bits), its scale stretched to match. The words are copied (f owns them).
// The page's shaping fields (cols, col_span_s, edge_frac, win_frac, view)
// are the scope's to set after it.
// TRLC-LINKS: REQ-DSO-163
func (f *Frame) FromSample(src *sample.Frame) { f.fromSample(src, false) }

// LendSample is FromSample with the traces' codes lent, not copied.
// TRLC-LINKS: REQ-DSO-163
func (f *Frame) LendSample(src *sample.Frame) { f.fromSample(src, true) }

// fromSample is FromSample, its codes copied or lent.
// TRLC-LINKS: REQ-DSO-163
func (f *Frame) fromSample(src *sample.Frame, lend bool) {
	h := &f.Header
	h.Seq = src.Seq
	h.Content = ""
	if src.Content != 0 {
		h.Content = src.Content.String()
	}
	flags := f.flagsBuf[:0]
	for i, n := range flagNames {
		if src.Flags&(1<<i) != 0 {
			flags = append(flags, n)
		}
	}
	f.flagsBuf = flags
	if len(flags) == 0 {
		h.Flags = nil
	} else {
		h.Flags = flags
	}
	h.SampleS, h.CaptureS, h.AcqDecim = src.SampleS, src.CaptureS, src.AcqDecim
	h.TriggerAt = src.TriggerAt
	h.TrigKind = ""
	if int(src.TrigKind) < len(trigKindNames) {
		h.TrigKind = trigKindNames[src.TrigKind]
	}
	h.CaptureDep, h.WinCols = src.Depth, src.WinPoints
	h.TdivS, h.DisplayedS, h.Norm = src.Snapshot.TdivS, src.Snapshot.DisplayedS, src.Snapshot.Norm
	h.ScaleGen = src.ScaleGen
	h.Trigd, h.Coherent, h.Degraded = src.Status.Triggered, src.Status.Coherent, src.Status.Degraded
	h.Interp = src.Flags&sample.Interp != 0
	h.Filter, h.FilterGuard = src.Cond.Filter, src.Cond.Guard
	h.BandwidthHz, h.PassbandHz, h.NoiseGainIdeal, h.DroopHz = src.Cond.BandwidthHz, src.Cond.PassbandHz, src.Cond.NoiseGain, src.Cond.DroopHz
	// A frame outside a decoded stream carries the zero StreamPos.
	h.StreamSeq = src.Stream.Seq
	h.WindowNs = int64(src.Stream.WindowS * 1e9)
	h.GapNs = int64(src.Stream.GapS * 1e9)
	h.MatchEndS = nil
	if src.Match != nil {
		f.matchEnd = src.Match.EndS
		h.MatchEndS = &f.matchEnd
	}
	precision := src.Flags&sample.Precision != 0
	f.Traces = f.Traces[:0]
	for i := range src.Traces {
		t := &src.Traces[i]
		if t.Unread { // a reader would take its line for a signal at 0 V
			continue
		}
		k := len(f.Traces)
		if k < cap(f.Traces) {
			f.Traces = f.Traces[:k+1]
		} else {
			f.Traces = append(f.Traces, FrameTrace{})
		}
		out := &f.Traces[k]
		n := t.Valid
		out.Min = Samples{U8: reuse(out.Min.U8, t.Min8, n), U16: reuse(out.Min.U16, t.Min16, n)}
		out.Max = Samples{U8: reuse(out.Max.U8, t.Max8, n), U16: reuse(out.Max.U16, t.Max16, n)}
		out.View = Samples{U8: out.View.U8[:0], U16: out.View.U16[:0]}
		if precision && len(t.Precision) > 0 && t.PrecisionFrac > 0 {
			k := float64(uint32(1) << t.PrecisionFrac)
			fr := t.PrecisionFrac
			out.TraceHeader = TraceHeader{
				Ch: t.Ch,
				Fmt: CodeFormat{
					Bits: t.Format.Bits, Storage: "u16", Shift: t.Format.Shift, Frac: t.Format.Frac + fr,
					Mid: t.Format.Mid << fr, Min: t.Format.Min << fr, Max: t.Format.Max << fr,
				},
				Scale: TraceScale{
					Zero: t.Scale.Zero * k, PerCodeV: t.Scale.PerCode / k,
					OffV: t.Scale.OffsetV, CodesPerDiv: t.CodesPerDiv * k,
				},
			}
			out.codes(Samples{U16: t.Precision}, n, lend)
		} else {
			out.TraceHeader = TraceHeader{
				Ch: t.Ch, Fmt: FormatOf(t.Format),
				Scale: TraceScale{Zero: t.Scale.Zero, PerCodeV: t.Scale.PerCode, OffV: t.Scale.OffsetV, CodesPerDiv: t.CodesPerDiv},
			}
			out.codes(Samples{U8: t.Codes8, U16: t.Codes16}, n, lend)
		}
	}
}

// codes gives t the first n words of s: copied, or lent.
// TRLC-LINKS: REQ-DSO-163
func (t *FrameTrace) codes(s Samples, n int, lend bool) {
	t.Lent = LentSamples{}
	if lend {
		t.Codes = Samples{U8: t.Codes.U8[:0], U16: t.Codes.U16[:0]}
		t.Lent.Samples = Samples{U8: s.U8[:min(n, len(s.U8))], U16: s.U16[:min(n, len(s.U16))]}
		return
	}
	t.Codes = Samples{U8: reuse(t.Codes.U8, s.U8, n), U16: reuse(t.Codes.U16, s.U16, n)}
}

// segments are t's segments in the payload's order, those without words too.
// TRLC-LINKS: REQ-DSO-163
func (t *FrameTrace) segments() [4]LentSamples {
	codes := t.Lent
	if codes.Len() == 0 {
		codes = LentSamples{Samples: t.Codes}
	}
	return [4]LentSamples{codes, {Samples: t.Min}, {Samples: t.Max}, {Samples: t.View}}
}

// appendWords appends words [a, b) of s as they are sent.
// TRLC-LINKS: REQ-DSO-163
func (s LentSamples) appendWords(dst []byte, a, b int) []byte {
	at := len(dst)
	if s.Line > 0 && !s.Wide {
		for range b - a {
			dst = append(dst, 0x80)
		}
		return dst
	}
	if s.storage() == "u16" {
		if s.Flat || s.Line > 0 {
			for range b - a {
				dst = append(dst, 0, 0x80)
			}
			return dst
		}
		dst = append(dst, LEBytes(s.U16[a:b])...)
		if s.Shift != 0 {
			for i := at; i < len(dst); i += 2 {
				v := min(max(int(binary.LittleEndian.Uint16(dst[i:]))+s.Shift, 0), 0xffff)
				binary.LittleEndian.PutUint16(dst[i:], uint16(v))
			}
		}
		return dst
	}
	dst = append(dst, s.U8[a:b]...)
	for i := at; i < len(dst) && (s.Flat || s.Shift != 0); i++ {
		if s.Flat {
			dst[i] = 0x80
		} else {
			dst[i] = uint8(min(max(int(dst[i])+s.Shift, 0), 0xff))
		}
	}
	return dst
}

// reuse copies src's first n words into buf's storage.
// TRLC-LINKS: REQ-DSO-163
func reuse[T uint8 | uint16](buf, src []T, n int) []T {
	return append(buf[:0], src[:min(n, len(src))]...)
}

// EncodeFrame lays f out on the wire. It fills f.Header.Traces and Segs. A
// trace whose segments disagree with its format's storage is an error (the
// page would read its words with the wrong width).
// TRLC-LINKS: REQ-DSO-163
func EncodeFrame(f *Frame) ([]byte, error) {
	return AppendFrame(nil, f)
}

// AppendFrame appends f as EncodeFrame lays it out to dst and returns the extended
// slice, avoiding per-frame allocations when dst is reused. It fills
// f.Header.Traces and Segs.
// TRLC-LINKS: REQ-DSO-163
func AppendFrame(dst []byte, f *Frame) ([]byte, error) {
	return appendHead(dst, f, true)
}

// AppendHead is AppendFrame up to the payload, for a reply sent in pieces
// (AppendPayload); payload is the bytes that follow.
// TRLC-LINKS: REQ-DSO-163
func AppendHead(dst []byte, f *Frame) (head []byte, payload int, err error) {
	head, err = appendHead(dst, f, false)
	if n := len(f.Header.Segs); err == nil && n > 0 {
		s := f.Header.Segs[n-1]
		payload = align8(s.At + s.N*storageBytes(s.Storage))
	}
	return head, payload, err
}

// AppendPayload appends the payload's bytes [at, at+n), cut to its end: at
// and n are multiples of 8, f as AppendHead left it.
// TRLC-LINKS: REQ-DSO-163
func (f *Frame) AppendPayload(dst []byte, at, n int) []byte {
	var zeros [8]byte
	start, end := 0, at+n // where the segment begins
	for i := range f.Traces {
		for _, s := range f.Traces[i].segments() {
			size := 1
			if s.storage() == "u16" {
				size = 2
			}
			long := s.Len() * size
			a, b := max(at, start)-start, min(end, start+align8(long))-start
			if a < b {
				dst = s.appendWords(dst, a/size, min(b, long)/size)
				dst = append(dst, zeros[:max(b-long, 0)]...)
			}
			start += align8(long)
		}
	}
	return dst
}

// appendHead is AppendFrame, the payload with it or not.
// TRLC-LINKS: REQ-DSO-163
func appendHead(dst []byte, f *Frame, words bool) ([]byte, error) {
	h := &f.Header
	traces, segs := f.tracesBuf[:0], f.segsBuf[:0]
	payload := 0
	if !h.Unchanged {
		for i := range f.Traces {
			t := &f.Traces[i]
			traces = append(traces, t.TraceHeader)
			codes := RoleCodes
			if h.Raw {
				codes = RoleRaw
			}
			roles := [...]string{codes, RoleMin, RoleMax, RoleView}
			for k, w := range t.segments() {
				st, role := w.storage(), roles[k]
				if st == "" {
					continue
				}
				if st != t.Fmt.Storage {
					f.tracesBuf, f.segsBuf = traces, segs
					return nil, fmt.Errorf("wire: channel %d %s words are %s, its format says %q", t.Ch, role, st, t.Fmt.Storage)
				}
				n := w.Len()
				segs = append(segs, Seg{Ch: t.Ch, Role: role, Storage: st, N: n, At: payload})
				payload = align8(payload + n*storageBytes(st))
			}
		}
	}
	f.tracesBuf, f.segsBuf = traces, segs
	if len(traces) == 0 {
		h.Traces = nil
	} else {
		h.Traces = traces
	}
	if len(segs) == 0 {
		h.Segs = nil
	} else {
		h.Segs = segs
	}
	hdrEst := 256
	if !h.Unchanged {
		hdrEst = 384 + 384*len(traces) + 64*len(segs)
	}
	if words {
		hdrEst += payload
	}
	dst = slices.Grow(dst, 8+hdrEst+8)
	base := len(dst)
	dst = append(dst, FrameMagic2[0], FrameMagic2[1], FrameMagic2[2], FrameMagic2[3], 0, 0, 0, 0)
	var err error
	dst, err = appendFrameHeaderJSON(dst, h)
	if err != nil {
		return nil, err
	}
	hlen := len(dst) - (base + 8)
	binary.LittleEndian.PutUint32(dst[base+4:base+8], uint32(hlen)) //nolint:gosec // G115: a JSON header of a few KB
	var zeros [8]byte
	if rem := (8 + hlen) & 7; rem != 0 {
		dst = append(dst, zeros[:8-rem]...)
	}
	if h.Unchanged || !words {
		return dst, nil
	}
	dst = f.AppendPayload(slices.Grow(dst, payload), 0, payload)
	return dst, nil
}

// align8 rounds n up to a multiple of 8.
// TRLC-LINKS: REQ-DSO-163
func align8(n int) int { return (n + 7) &^ 7 }

// storageBytes is a stored word's size.
// TRLC-LINKS: REQ-DSO-163
func storageBytes(st string) int {
	if st == "u16" {
		return 2
	}
	return 1
}
