// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package wire

import (
	"errors"
	"math"
	"strconv"
	"unicode/utf8"

	"github.com/labeth/open-dso-core/measure"
)

// errNonFiniteJSON is returned when a float field is NaN or ±Inf, matching
// encoding/json.Marshal's rejection of non-finite JSON numbers.
var errNonFiniteJSON = errors.New("wire: unsupported non-finite float")

const hexDigits = "0123456789abcdef"

// appendJSONFloat appends f in the exact representation encoding/json.Marshal
// writes for float64 (and returns errNonFiniteJSON on NaN or ±Inf).
// TRLC-LINKS: REQ-DSO-163
func appendJSONFloat(dst []byte, f float64) ([]byte, error) {
	if f == 0 && !math.Signbit(f) {
		return append(dst, '0'), nil
	}
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return nil, errNonFiniteJSON
	}
	abs := math.Abs(f)
	fmt := byte('f')
	if abs != 0 && (abs < 1e-6 || abs >= 1e21) {
		fmt = 'e'
	}
	dst = strconv.AppendFloat(dst, f, fmt, -1, 64)
	if fmt == 'e' {
		// Clean up e-09 to e-9, matching encoding/json's floatEncoder.
		n := len(dst)
		if n >= 4 && dst[n-4] == 'e' && dst[n-3] == '-' && dst[n-2] == '0' {
			dst[n-2] = dst[n-1]
			dst = dst[:n-1]
		}
	}
	return dst, nil
}

// appendJSONBool appends "true" or "false".
// TRLC-LINKS: REQ-DSO-163
func appendJSONBool(dst []byte, v bool) []byte {
	if v {
		return append(dst, "true"...)
	}
	return append(dst, "false"...)
}

// appendJSONString appends s as a JSON string matching encoding/json.Marshal
// (HTML-escaped <, >, &, \u2028, \u2029, control characters, and invalid UTF-8).
// TRLC-LINKS: REQ-DSO-163
func appendJSONString(dst []byte, s string) []byte {
	dst = append(dst, '"')
	start := 0
	for i := 0; i < len(s); {
		if b := s[i]; b < utf8.RuneSelf {
			if b >= 0x20 && b != '\\' && b != '"' && b != '<' && b != '>' && b != '&' {
				i++
				continue
			}
			if start < i {
				dst = append(dst, s[start:i]...)
			}
			switch b {
			case '\\', '"':
				dst = append(dst, '\\', b)
			case '\b':
				dst = append(dst, '\\', 'b')
			case '\f':
				dst = append(dst, '\\', 'f')
			case '\n':
				dst = append(dst, '\\', 'n')
			case '\r':
				dst = append(dst, '\\', 'r')
			case '\t':
				dst = append(dst, '\\', 't')
			default:
				dst = append(dst, '\\', 'u', '0', '0', hexDigits[b>>4], hexDigits[b&0xf])
			}
			i++
			start = i
			continue
		}
		c, size := utf8.DecodeRuneInString(s[i:])
		if c == utf8.RuneError && size == 1 {
			if start < i {
				dst = append(dst, s[start:i]...)
			}
			dst = append(dst, `\ufffd`...)
			i += size
			start = i
			continue
		}
		if c == '\u2028' || c == '\u2029' {
			if start < i {
				dst = append(dst, s[start:i]...)
			}
			dst = append(dst, '\\', 'u', '2', '0', '2', hexDigits[c&0xf])
			i += size
			start = i
			continue
		}
		i += size
	}
	if start < len(s) {
		dst = append(dst, s[start:]...)
	}
	return append(dst, '"')
}

// appendInt16SliceJSON appends a JSON array of int16 values.
// TRLC-LINKS: REQ-DSO-163
func appendInt16SliceJSON(dst []byte, s []int16) []byte {
	dst = append(dst, '[')
	for i, v := range s {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = strconv.AppendInt(dst, int64(v), 10)
	}
	return append(dst, ']')
}

// appendHeldJSON appends a JSON array of [a,b] held-sample pairs.
// TRLC-LINKS: REQ-DSO-163
func appendHeldJSON(dst []byte, held [][2]int) []byte {
	dst = append(dst, '[')
	for i, p := range held {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = append(dst, '[')
		dst = strconv.AppendInt(dst, int64(p[0]), 10)
		dst = append(dst, ',')
		dst = strconv.AppendInt(dst, int64(p[1]), 10)
		dst = append(dst, ']')
	}
	return append(dst, ']')
}

// appendMeasureResultJSON appends *m in exact encoding/json.Marshal order.
// TRLC-LINKS: REQ-DSO-163
func appendMeasureResultJSON(dst []byte, m *measure.Result) ([]byte, error) {
	var err error
	dst = append(dst, `{"vpp":`...)
	if dst, err = appendJSONFloat(dst, m.Vpp); err != nil {
		return nil, err
	}
	dst = append(dst, `,"vmax":`...)
	if dst, err = appendJSONFloat(dst, m.Vmax); err != nil {
		return nil, err
	}
	dst = append(dst, `,"vmin":`...)
	if dst, err = appendJSONFloat(dst, m.Vmin); err != nil {
		return nil, err
	}
	dst = append(dst, `,"vmean":`...)
	if dst, err = appendJSONFloat(dst, m.Vmean); err != nil {
		return nil, err
	}
	dst = append(dst, `,"vrms":`...)
	if dst, err = appendJSONFloat(dst, m.Vrms); err != nil {
		return nil, err
	}
	dst = append(dst, `,"vrms_ac":`...)
	if dst, err = appendJSONFloat(dst, m.VrmsAC); err != nil {
		return nil, err
	}
	dst = append(dst, `,"vtop":`...)
	if dst, err = appendJSONFloat(dst, m.Vtop); err != nil {
		return nil, err
	}
	dst = append(dst, `,"vbase":`...)
	if dst, err = appendJSONFloat(dst, m.Vbase); err != nil {
		return nil, err
	}
	dst = append(dst, `,"vampl":`...)
	if dst, err = appendJSONFloat(dst, m.Vampl); err != nil {
		return nil, err
	}
	dst = append(dst, `,"overshoot":`...)
	if dst, err = appendJSONFloat(dst, m.Overshoot); err != nil {
		return nil, err
	}
	dst = append(dst, `,"preshoot":`...)
	if dst, err = appendJSONFloat(dst, m.Preshoot); err != nil {
		return nil, err
	}
	dst = append(dst, `,"freq":`...)
	if dst, err = appendJSONFloat(dst, m.Freq); err != nil {
		return nil, err
	}
	dst = append(dst, `,"period":`...)
	if dst, err = appendJSONFloat(dst, m.Period); err != nil {
		return nil, err
	}
	dst = append(dst, `,"duty":`...)
	if dst, err = appendJSONFloat(dst, m.Duty); err != nil {
		return nil, err
	}
	dst = append(dst, `,"rise_s":`...)
	if dst, err = appendJSONFloat(dst, m.RiseS); err != nil {
		return nil, err
	}
	dst = append(dst, `,"fall_s":`...)
	if dst, err = appendJSONFloat(dst, m.FallS); err != nil {
		return nil, err
	}
	dst = append(dst, `,"pos_width_s":`...)
	if dst, err = appendJSONFloat(dst, m.PosWidthS); err != nil {
		return nil, err
	}
	dst = append(dst, `,"neg_width_s":`...)
	if dst, err = appendJSONFloat(dst, m.NegWidthS); err != nil {
		return nil, err
	}
	if m.RiseLimS != 0 {
		dst = append(dst, `,"rise_lim_s":`...)
		if dst, err = appendJSONFloat(dst, m.RiseLimS); err != nil {
			return nil, err
		}
	}
	if m.FallLimS != 0 {
		dst = append(dst, `,"fall_lim_s":`...)
		if dst, err = appendJSONFloat(dst, m.FallLimS); err != nil {
			return nil, err
		}
	}
	if m.ClipLow {
		dst = append(dst, `,"clip_low":true`...)
	}
	if m.ClipHigh {
		dst = append(dst, `,"clip_high":true`...)
	}
	dst = append(dst, `,"has_timing":`...)
	dst = appendJSONBool(dst, m.HasTiming)
	dst = append(dst, `,"env_timing":`...)
	dst = appendJSONBool(dst, m.EnvTiming)
	dst = append(dst, `,"edge_shape":`...)
	dst = appendJSONBool(dst, m.EdgeShape)
	dst = append(dst, `,"env_aliased":`...)
	dst = appendJSONBool(dst, m.EnvAliased)
	if m.WindowTiming {
		dst = append(dst, `,"window_timing":true`...)
	}
	if m.WindowMean {
		dst = append(dst, `,"window_mean":true`...)
	}
	return append(dst, '}'), nil
}

// appendTraceHeaderJSON appends *t in exact encoding/json.Marshal order.
// TRLC-LINKS: REQ-DSO-163
func appendTraceHeaderJSON(dst []byte, t *TraceHeader) ([]byte, error) {
	var err error
	dst = append(dst, `{"ch":`...)
	dst = strconv.AppendInt(dst, int64(t.Ch), 10)
	dst = append(dst, `,"fmt":{"bits":`...)
	dst = strconv.AppendUint(dst, uint64(t.Fmt.Bits), 10)
	dst = append(dst, `,"storage":`...)
	dst = appendJSONString(dst, t.Fmt.Storage)
	dst = append(dst, `,"shift":`...)
	dst = strconv.AppendUint(dst, uint64(t.Fmt.Shift), 10)
	dst = append(dst, `,"frac":`...)
	dst = strconv.AppendUint(dst, uint64(t.Fmt.Frac), 10)
	dst = append(dst, `,"mid":`...)
	dst = strconv.AppendUint(dst, uint64(t.Fmt.Mid), 10)
	dst = append(dst, `,"min":`...)
	dst = strconv.AppendUint(dst, uint64(t.Fmt.Min), 10)
	dst = append(dst, `,"max":`...)
	dst = strconv.AppendUint(dst, uint64(t.Fmt.Max), 10)
	dst = append(dst, `},"scale":{"zero":`...)
	if dst, err = appendJSONFloat(dst, t.Scale.Zero); err != nil {
		return nil, err
	}
	dst = append(dst, `,"per_code_v":`...)
	if dst, err = appendJSONFloat(dst, t.Scale.PerCodeV); err != nil {
		return nil, err
	}
	dst = append(dst, `,"off_v":`...)
	if dst, err = appendJSONFloat(dst, t.Scale.OffV); err != nil {
		return nil, err
	}
	dst = append(dst, `,"codes_per_div":`...)
	if dst, err = appendJSONFloat(dst, t.Scale.CodesPerDiv); err != nil {
		return nil, err
	}
	dst = append(dst, '}')
	if t.Coupling != "" {
		dst = append(dst, `,"coupling":`...)
		dst = appendJSONString(dst, t.Coupling)
	}
	if t.Clip {
		dst = append(dst, `,"clip":true`...)
	}
	if t.Head != 0 {
		dst = append(dst, `,"head":`...)
		dst = strconv.AppendInt(dst, int64(t.Head), 10)
	}
	if t.Tail != 0 {
		dst = append(dst, `,"tail":`...)
		dst = strconv.AppendInt(dst, int64(t.Tail), 10)
	}
	if t.Meas != nil {
		dst = append(dst, `,"meas":`...)
		if dst, err = appendMeasureResultJSON(dst, t.Meas); err != nil {
			return nil, err
		}
	}
	return append(dst, '}'), nil
}

// appendFrameHeaderJSON appends *h in exact encoding/json.Marshal order without
// reflection or intermediate allocations.
// TRLC-LINKS: REQ-DSO-163
func appendFrameHeaderJSON(dst []byte, h *FrameHeader) ([]byte, error) { //nolint:gocyclo,funlen // one append a field, in encoding/json's order: read against the struct, checked against encoding/json by the tests
	var err error
	dst = append(dst, `{"seq":`...)
	dst = strconv.AppendUint(dst, h.Seq, 10)
	if h.Unchanged {
		dst = append(dst, `,"unchanged":true`...)
	}
	if h.Raw {
		dst = append(dst, `,"raw":true`...)
	}
	if h.Content != "" {
		dst = append(dst, `,"content":`...)
		dst = appendJSONString(dst, h.Content)
	}
	if len(h.Flags) > 0 {
		dst = append(dst, `,"flags":[`...)
		for i, fl := range h.Flags {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = appendJSONString(dst, fl)
		}
		dst = append(dst, ']')
	}
	if h.SampleS != 0 {
		dst = append(dst, `,"sample_s":`...)
		if dst, err = appendJSONFloat(dst, h.SampleS); err != nil {
			return nil, err
		}
	}
	if h.CaptureS != 0 {
		dst = append(dst, `,"capture_s":`...)
		if dst, err = appendJSONFloat(dst, h.CaptureS); err != nil {
			return nil, err
		}
	}
	if h.AcqDecim != 0 {
		dst = append(dst, `,"acq_decim":`...)
		dst = strconv.AppendInt(dst, int64(h.AcqDecim), 10)
	}
	dst = append(dst, `,"trigger_at":`...)
	if dst, err = appendJSONFloat(dst, h.TriggerAt); err != nil {
		return nil, err
	}
	if h.TrigKind != "" {
		dst = append(dst, `,"trig_kind":`...)
		dst = appendJSONString(dst, h.TrigKind)
	}
	dst = append(dst, `,"tdiv_s":`...)
	if dst, err = appendJSONFloat(dst, h.TdivS); err != nil {
		return nil, err
	}
	dst = append(dst, `,"displayed_sdiv_s":`...)
	if dst, err = appendJSONFloat(dst, h.DisplayedS); err != nil {
		return nil, err
	}
	dst = append(dst, `,"cols":`...)
	dst = strconv.AppendInt(dst, int64(h.Cols), 10)
	dst = append(dst, `,"col_span_s":`...)
	if dst, err = appendJSONFloat(dst, h.ColSpanS); err != nil {
		return nil, err
	}
	if h.DtS != 0 {
		dst = append(dst, `,"dt_s":`...)
		if dst, err = appendJSONFloat(dst, h.DtS); err != nil {
			return nil, err
		}
	}
	if h.Depth != 0 {
		dst = append(dst, `,"depth":`...)
		dst = strconv.AppendInt(dst, int64(h.Depth), 10)
	}
	if h.CaptureDep != 0 {
		dst = append(dst, `,"capture_depth":`...)
		dst = strconv.AppendInt(dst, int64(h.CaptureDep), 10)
	}
	if h.WinCols != 0 {
		dst = append(dst, `,"win_cols":`...)
		dst = strconv.AppendInt(dst, int64(h.WinCols), 10)
	}
	dst = append(dst, `,"edge_x":`...)
	if dst, err = appendJSONFloat(dst, h.EdgeX); err != nil {
		return nil, err
	}
	dst = append(dst, `,"edge_frac":`...)
	if dst, err = appendJSONFloat(dst, h.EdgeFrac); err != nil {
		return nil, err
	}
	dst = append(dst, `,"win_frac":`...)
	if dst, err = appendJSONFloat(dst, h.WinFrac); err != nil {
		return nil, err
	}
	if len(h.Held) > 0 {
		dst = append(dst, `,"held":`...)
		dst = appendHeldJSON(dst, h.Held)
	}
	if h.ViewA != 0 {
		dst = append(dst, `,"view_a":`...)
		if dst, err = appendJSONFloat(dst, h.ViewA); err != nil {
			return nil, err
		}
	}
	if h.ViewB != 0 {
		dst = append(dst, `,"view_b":`...)
		if dst, err = appendJSONFloat(dst, h.ViewB); err != nil {
			return nil, err
		}
	}
	if h.ViewN != 0 {
		dst = append(dst, `,"view_n":`...)
		dst = strconv.AppendInt(dst, int64(h.ViewN), 10)
	}
	if h.StreamSeq != 0 {
		dst = append(dst, `,"stream_seq":`...)
		dst = strconv.AppendUint(dst, h.StreamSeq, 10)
	}
	if h.WindowNs != 0 {
		dst = append(dst, `,"window_ns":`...)
		dst = strconv.AppendInt(dst, h.WindowNs, 10)
	}
	if h.GapNs != 0 {
		dst = append(dst, `,"gap_ns":`...)
		dst = strconv.AppendInt(dst, h.GapNs, 10)
	}
	if h.MatchEndS != nil {
		dst = append(dst, `,"match_end_s":`...)
		if dst, err = appendJSONFloat(dst, *h.MatchEndS); err != nil {
			return nil, err
		}
	}
	dst = append(dst, `,"ptp":`...)
	dst = strconv.AppendInt(dst, int64(h.Ptp), 10)
	dst = append(dst, `,"interp":`...)
	dst = appendJSONBool(dst, h.Interp)
	dst = append(dst, `,"norm":`...)
	dst = appendJSONBool(dst, h.Norm)
	dst = append(dst, `,"trigd":`...)
	dst = appendJSONBool(dst, h.Trigd)
	dst = append(dst, `,"coherent":`...)
	dst = appendJSONBool(dst, h.Coherent)
	if h.Degraded {
		dst = append(dst, `,"degraded":true`...)
	}
	if h.Filter != "" {
		dst = append(dst, `,"filter":`...)
		dst = appendJSONString(dst, h.Filter)
	}
	if h.FilterGuard != 0 {
		dst = append(dst, `,"filter_guard":`...)
		dst = strconv.AppendInt(dst, int64(h.FilterGuard), 10)
	}
	if h.BandwidthHz != 0 {
		dst = append(dst, `,"bandwidth_hz":`...)
		if dst, err = appendJSONFloat(dst, h.BandwidthHz); err != nil {
			return nil, err
		}
	}
	if h.PassbandHz != 0 {
		dst = append(dst, `,"passband_hz":`...)
		if dst, err = appendJSONFloat(dst, h.PassbandHz); err != nil {
			return nil, err
		}
	}
	if h.NoiseGainIdeal != 0 {
		dst = append(dst, `,"noise_gain_ideal":`...)
		if dst, err = appendJSONFloat(dst, h.NoiseGainIdeal); err != nil {
			return nil, err
		}
	}
	if h.MeasSeq != 0 {
		dst = append(dst, `,"meas_seq":`...)
		dst = strconv.AppendUint(dst, h.MeasSeq, 10)
	}
	if h.EdgeRead != 0 {
		dst = append(dst, `,"edge_read":`...)
		dst = strconv.AppendUint(dst, h.EdgeRead, 10)
	}
	if len(h.Traces) > 0 {
		dst = append(dst, `,"traces":[`...)
		for i := range h.Traces {
			if i > 0 {
				dst = append(dst, ',')
			}
			if dst, err = appendTraceHeaderJSON(dst, &h.Traces[i]); err != nil {
				return nil, err
			}
		}
		dst = append(dst, ']')
	}
	if len(h.Segs) > 0 {
		dst = append(dst, `,"segs":[`...)
		for i := range h.Segs {
			s := &h.Segs[i]
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = append(dst, `{"ch":`...)
			dst = strconv.AppendInt(dst, int64(s.Ch), 10)
			dst = append(dst, `,"role":`...)
			dst = appendJSONString(dst, s.Role)
			dst = append(dst, `,"storage":`...)
			dst = appendJSONString(dst, s.Storage)
			dst = append(dst, `,"n":`...)
			dst = strconv.AppendInt(dst, int64(s.N), 10)
			dst = append(dst, `,"at":`...)
			dst = strconv.AppendInt(dst, int64(s.At), 10)
			dst = append(dst, '}')
		}
		dst = append(dst, ']')
	}
	return append(dst, '}'), nil
}

// appendFrameReplyJSON appends *r in exact encoding/json.Marshal order without
// reflection or intermediate allocations.
// TRLC-LINKS: REQ-DSO-163
func appendFrameReplyJSON(dst []byte, r *FrameReply) ([]byte, error) { //nolint:gocyclo,funlen // one append a field, in encoding/json's order: read against the struct, checked against encoding/json by the tests
	var err error
	objStart := len(dst)
	dst = append(dst, '{')
	comma := func(b []byte) []byte {
		if len(b) > objStart+1 {
			return append(b, ',')
		}
		return b
	}
	if r.NoiseGainIdeal != 0 {
		dst = append(dst, `"noise_gain_ideal":`...)
		if dst, err = appendJSONFloat(dst, r.NoiseGainIdeal); err != nil {
			return nil, err
		}
	}
	if r.PassbandHz != 0 {
		dst = comma(dst)
		dst = append(dst, `"passband_hz":`...)
		if dst, err = appendJSONFloat(dst, r.PassbandHz); err != nil {
			return nil, err
		}
	}
	if r.FractionBits != 0 {
		dst = comma(dst)
		dst = append(dst, `"fraction_bits":`...)
		dst = strconv.AppendUint(dst, uint64(r.FractionBits), 10)
	}
	if r.Decimation != 0 {
		dst = comma(dst)
		dst = append(dst, `"decimation":`...)
		dst = strconv.AppendUint(dst, uint64(r.Decimation), 10)
	}
	if r.BandwidthHz != 0 {
		dst = comma(dst)
		dst = append(dst, `"bandwidth_hz":`...)
		if dst, err = appendJSONFloat(dst, r.BandwidthHz); err != nil {
			return nil, err
		}
	}
	if r.FilterGuard != 0 {
		dst = comma(dst)
		dst = append(dst, `"filter_guard":`...)
		dst = strconv.AppendInt(dst, int64(r.FilterGuard), 10)
	}
	if r.Filter != "" {
		dst = comma(dst)
		dst = append(dst, `"filter":`...)
		dst = appendJSONString(dst, r.Filter)
	}
	if r.CaptureDepth != 0 {
		dst = comma(dst)
		dst = append(dst, `"capture_depth":`...)
		dst = strconv.AppendInt(dst, int64(r.CaptureDepth), 10)
	}
	if r.TriggerKind != "" {
		dst = comma(dst)
		dst = append(dst, `"trigger_kind":`...)
		dst = appendJSONString(dst, r.TriggerKind)
	}
	dst = comma(dst)
	dst = append(dst, `"seq":`...)
	dst = strconv.AppendUint(dst, r.Seq, 10)
	if r.Unchanged {
		dst = append(dst, `,"unchanged":true`...)
	}
	if len(r.C1) > 0 {
		dst = append(dst, `,"c1":`...)
		dst = appendInt16SliceJSON(dst, r.C1)
	}
	if len(r.C2) > 0 {
		dst = append(dst, `,"c2":`...)
		dst = appendInt16SliceJSON(dst, r.C2)
	}
	if r.IsEnv {
		dst = append(dst, `,"is_env":true`...)
	}
	if r.PeakDetect {
		dst = append(dst, `,"peak_detect":true`...)
	}
	if r.Ordered {
		dst = append(dst, `,"ordered":true`...)
	}
	if r.FullRate {
		dst = append(dst, `,"full_rate":true`...)
	}
	if r.CaptureSampleS != 0 {
		dst = append(dst, `,"capture_sample_s":`...)
		if dst, err = appendJSONFloat(dst, r.CaptureSampleS); err != nil {
			return nil, err
		}
	}
	if len(r.E1Min) > 0 {
		dst = append(dst, `,"e1min":`...)
		dst = appendInt16SliceJSON(dst, r.E1Min)
	}
	if len(r.E1Max) > 0 {
		dst = append(dst, `,"e1max":`...)
		dst = appendInt16SliceJSON(dst, r.E1Max)
	}
	if len(r.E2Min) > 0 {
		dst = append(dst, `,"e2min":`...)
		dst = appendInt16SliceJSON(dst, r.E2Min)
	}
	if len(r.E2Max) > 0 {
		dst = append(dst, `,"e2max":`...)
		dst = appendInt16SliceJSON(dst, r.E2Max)
	}
	dst = append(dst, `,"edge_x":`...)
	if dst, err = appendJSONFloat(dst, r.EdgeX); err != nil {
		return nil, err
	}
	if r.MatchEndS != nil {
		dst = append(dst, `,"match_end_s":`...)
		if dst, err = appendJSONFloat(dst, *r.MatchEndS); err != nil {
			return nil, err
		}
	}
	dst = append(dst, `,"ptp":`...)
	dst = strconv.AppendInt(dst, int64(r.Ptp), 10)
	dst = append(dst, `,"tdiv_s":`...)
	if dst, err = appendJSONFloat(dst, r.TdivS); err != nil {
		return nil, err
	}
	dst = append(dst, `,"displayed_sdiv_s":`...)
	if dst, err = appendJSONFloat(dst, r.DisplayedS); err != nil {
		return nil, err
	}
	dst = append(dst, `,"interp":`...)
	dst = appendJSONBool(dst, r.Interp)
	dst = append(dst, `,"norm":`...)
	dst = appendJSONBool(dst, r.Norm)
	dst = append(dst, `,"trigd":`...)
	dst = appendJSONBool(dst, r.Trigd)
	dst = append(dst, `,"coherent":`...)
	dst = appendJSONBool(dst, r.Coherent)
	if r.Degraded {
		dst = append(dst, `,"degraded":true`...)
	}
	dst = append(dst, `,"cols":`...)
	dst = strconv.AppendInt(dst, int64(r.Cols), 10)
	dst = append(dst, `,"col_span_s":`...)
	if dst, err = appendJSONFloat(dst, r.ColSpanS); err != nil {
		return nil, err
	}
	if r.DtS != 0 {
		dst = append(dst, `,"dt_s":`...)
		if dst, err = appendJSONFloat(dst, r.DtS); err != nil {
			return nil, err
		}
	}
	if r.Depth != 0 {
		dst = append(dst, `,"depth":`...)
		dst = strconv.AppendInt(dst, int64(r.Depth), 10)
	}
	dst = append(dst, `,"edge_frac":`...)
	if dst, err = appendJSONFloat(dst, r.EdgeFrac); err != nil {
		return nil, err
	}
	dst = append(dst, `,"win_frac":`...)
	if dst, err = appendJSONFloat(dst, r.WinFrac); err != nil {
		return nil, err
	}
	if len(r.Held) > 0 {
		dst = append(dst, `,"held":`...)
		dst = appendHeldJSON(dst, r.Held)
	}
	if r.ViewA != 0 {
		dst = append(dst, `,"view_a":`...)
		if dst, err = appendJSONFloat(dst, r.ViewA); err != nil {
			return nil, err
		}
	}
	if r.ViewB != 0 {
		dst = append(dst, `,"view_b":`...)
		if dst, err = appendJSONFloat(dst, r.ViewB); err != nil {
			return nil, err
		}
	}
	if r.ViewN != 0 {
		dst = append(dst, `,"view_n":`...)
		dst = strconv.AppendInt(dst, int64(r.ViewN), 10)
	}
	if len(r.VC1) > 0 {
		dst = append(dst, `,"vc1":`...)
		dst = appendInt16SliceJSON(dst, r.VC1)
	}
	if len(r.VC2) > 0 {
		dst = append(dst, `,"vc2":`...)
		dst = appendInt16SliceJSON(dst, r.VC2)
	}
	if r.StreamSeq != 0 {
		dst = append(dst, `,"stream_seq":`...)
		dst = strconv.AppendUint(dst, r.StreamSeq, 10)
	}
	if r.WindowNs != 0 {
		dst = append(dst, `,"window_ns":`...)
		dst = strconv.AppendInt(dst, r.WindowNs, 10)
	}
	if r.GapNs != 0 {
		dst = append(dst, `,"gap_ns":`...)
		dst = strconv.AppendInt(dst, r.GapNs, 10)
	}
	dst = append(dst, `,"vpc1":`...)
	if dst, err = appendJSONFloat(dst, r.Vpc1); err != nil {
		return nil, err
	}
	dst = append(dst, `,"vpc2":`...)
	if dst, err = appendJSONFloat(dst, r.Vpc2); err != nil {
		return nil, err
	}
	dst = append(dst, `,"off1_v":`...)
	if dst, err = appendJSONFloat(dst, r.Off1V); err != nil {
		return nil, err
	}
	dst = append(dst, `,"off2_v":`...)
	if dst, err = appendJSONFloat(dst, r.Off2V); err != nil {
		return nil, err
	}
	if r.M1 != nil {
		dst = append(dst, `,"m1":`...)
		if dst, err = appendMeasureResultJSON(dst, r.M1); err != nil {
			return nil, err
		}
	}
	if r.M2 != nil {
		dst = append(dst, `,"m2":`...)
		if dst, err = appendMeasureResultJSON(dst, r.M2); err != nil {
			return nil, err
		}
	}
	if r.MeasSeq != 0 {
		dst = append(dst, `,"meas_seq":`...)
		dst = strconv.AppendUint(dst, r.MeasSeq, 10)
	}
	if r.EdgeRead != 0 {
		dst = append(dst, `,"edge_read":`...)
		dst = strconv.AppendUint(dst, r.EdgeRead, 10)
	}
	if r.Clip1 {
		dst = append(dst, `,"clip1":true`...)
	}
	if r.Clip2 {
		dst = append(dst, `,"clip2":true`...)
	}
	if r.Head != 0 {
		dst = append(dst, `,"head":`...)
		dst = strconv.AppendInt(dst, int64(r.Head), 10)
	}
	if r.Tail != 0 {
		dst = append(dst, `,"tail":`...)
		dst = strconv.AppendInt(dst, int64(r.Tail), 10)
	}
	if r.SampleS != 0 {
		dst = append(dst, `,"sample_s":`...)
		if dst, err = appendJSONFloat(dst, r.SampleS); err != nil {
			return nil, err
		}
	}
	if r.WinCols != 0 {
		dst = append(dst, `,"win_cols":`...)
		dst = strconv.AppendInt(dst, int64(r.WinCols), 10)
	}
	return append(dst, '}'), nil
}
