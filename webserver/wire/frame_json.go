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
	if m.MeanUnknown {
		dst = append(dst, `,"mean_unknown":true`...)
	}
	if m.RMSUnknown {
		dst = append(dst, `,"rms_unknown":true`...)
	}
	if m.ACUnknown {
		dst = append(dst, `,"ac_unknown":true`...)
	}
	if m.ShootUnknown {
		dst = append(dst, `,"shoot_unknown":true`...)
	}
	if m.Gaps {
		dst = append(dst, `,"gaps":true`...)
	}
	if m.PairsFollow {
		dst = append(dst, `,"pairs_follow":true`...)
	}
	if m.Said != nil {
		dst = appendSaidJSON(append(dst, `,"said":`...), *m.Said)
	}
	return append(dst, '}'), nil
}

// appendSaidJSON appends what is told of figures that are no plain number.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-217
func appendSaidJSON(dst []byte, said []measure.Saying) []byte {
	if said == nil {
		return append(dst, "null"...)
	}
	dst = append(dst, '[')
	for i, s := range said {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = appendJSONString(append(dst, `{"id":`...), s.ID)
		dst = appendJSONString(append(dst, `,"mark":`...), s.Mark)
		dst = append(appendJSONString(append(dst, `,"why":`...), s.Why), '}')
	}
	return append(dst, ']')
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
	if t.Probe != 0 {
		dst = append(dst, `,"probe":`...)
		if dst, err = appendJSONFloat(dst, t.Probe); err != nil {
			return nil, err
		}
	}
	if t.Invert {
		dst = append(dst, `,"invert":true`...)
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
	if h.DroopHz != 0 {
		dst = append(dst, `,"droop_hz":`...)
		if dst, err = appendJSONFloat(dst, h.DroopHz); err != nil {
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
	if h.ScaleGen != 0 {
		dst = append(dst, `,"scale_gen":`...)
		dst = strconv.AppendUint(dst, h.ScaleGen, 10)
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
