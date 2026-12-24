// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEWEB

package scopeweb

import (
	"math"
	"slices"
	"sync"
	"time"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/webserver"
	"github.com/labeth/open-dso-core/webserver/shape"
	"github.com/labeth/open-dso-core/webserver/wire"
)

// Frames is the scope's frame source for /api/frame.bin.
// TRLC-LINKS: REQ-DSO-163
func (s *Scope) Frames() webserver.Frames {
	fr := frames{s}
	switch {
	case !s.v1Wire() && s.cfg.Quiet != nil:
		return quietFramesV2Only{framesV2Only{fr}}
	case !s.v1Wire():
		return framesV2Only{fr}
	case s.cfg.Quiet != nil:
		return quietFrames{fr}
	}
	return fr
}

// frames serves the fan-out's frames.
type frames struct{ s *Scope }

// quietFrames are frames whose serialisation waits out the acquisition's
// load-sensitive windows.
type quietFrames struct{ frames }

// TRLC-LINKS: REQ-DSO-163
func (q quietFrames) QuietRLock() { q.s.cfg.Quiet.QuietRLock() }

// TRLC-LINKS: REQ-DSO-163
func (q quietFrames) QuietRUnlock() { q.s.cfg.Quiet.QuietRUnlock() }

// quietFramesV2Only are frames v1 cannot carry whose serialisation waits
// out the acquisition's load-sensitive windows.
type quietFramesV2Only struct{ framesV2Only }

// TRLC-LINKS: REQ-DSO-163
func (q quietFramesV2Only) QuietRLock() { q.s.cfg.Quiet.QuietRLock() }

// TRLC-LINKS: REQ-DSO-163
func (q quietFramesV2Only) QuietRUnlock() { q.s.cfg.Quiet.QuietRUnlock() }

// framesV2Only are the frames of a scope v1 cannot carry.
type framesV2Only struct{ frames }

// V2Only marks frames v1 cannot carry.
// TRLC-LINKS: REQ-DSO-163
func (framesV2Only) V2Only() {}

// Wait parks until the fan-out snapshots a frame after since, or timeout.
// TRLC-LINKS: REQ-DSO-163
func (fr frames) Wait(since uint64, timeout time.Duration) {
	fr.s.cfg.Frames.WaitNext(since, timeout)
}

// Frame builds the v1 reply for q from the newest frame, with the current
// scales and trigger position; measurements reuse the previous frame's for
// 100 ms while running free (not on a single capture or stopped).
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164
func (fr frames) Frame(q webserver.FrameQuery) wire.FrameReply {
	s := fr.s
	posFrac, running, single := s.scales().Position()
	if !(posFrac >= 0 && posFrac <= 1) {
		posFrac = 0.5
	}
	j := s.newJob()
	defer j.done()
	j.q.Cols, j.q.Full, j.q.Since, j.q.PosFrac, j.q.MeasThrottle = q.Cols, q.Full, q.Since, posFrac, running && !single
	s.cfg.Frames.WithFrame(j.reply)
	return j.rep
}

// RawFrame builds the raw shape (?raw=1).
// TRLC-LINKS: REQ-DSO-163
func (fr frames) RawFrame(since uint64) wire.RawFrame {
	s := fr.s
	if !s.v1Wire() {
		return wire.RawFrame{Header: wire.FrameReply{Seq: since, Unchanged: true, EdgeX: -1}, Unchanged: true}
	}
	j := s.newJob()
	defer j.done()
	j.q.Since = since
	s.cfg.Frames.WithFrame(j.raw)
	return j.rawRep
}

// job is one request's work under the fan-out's lock. reply and raw are its
// methods bound once: a closure a request, with all it captures, would be
// the frame path's garbage (WithFrame is called through an interface).
type job struct {
	s         *Scope
	q         ReplyQuery
	ownScales bool // the scales are the frame's own, not in q yet

	rep    wire.FrameReply
	rawRep wire.RawFrame

	reply, raw func(*sample.Frame)
}

var jobs = sync.Pool{New: func() any {
	j := new(job)
	j.reply, j.raw = j.buildReply, j.buildRaw
	return j
}}

// newJob borrows a job, with the scope's own scales read (they may take the
// fan-out's lock themselves).
// TRLC-LINKS: REQ-DSO-163
func (s *Scope) newJob() *job {
	j, _ := jobs.Get().(*job)
	j.s = s
	if s.cfg.Scales == nil {
		j.ownScales = true
	} else {
		j.q.Off, j.q.Vpc = s.cfg.Scales.Scales()
	}
	return j
}

// done hands the job back.
// TRLC-LINKS: REQ-DSO-163
func (j *job) done() {
	*j = job{reply: j.reply, raw: j.raw}
	jobs.Put(j)
}

// buildReply builds the display's reply in borrowed storage.
// TRLC-LINKS: REQ-DSO-163
func (j *job) buildReply(f *sample.Frame) {
	if rep, none := noNews(f, j.q.Since); none {
		j.rep = rep
		return
	}
	if j.ownScales {
		j.q.Off, j.q.Vpc = frameScales(f)
	}
	b := wire.BorrowReplyBuf()
	j.rep = j.s.buildReply(f, j.q, b)
	j.rep.Buf = b
}

// buildRaw builds the raw shape in borrowed storage.
// TRLC-LINKS: REQ-DSO-163
func (j *job) buildRaw(f *sample.Frame) {
	if rep, none := noNews(f, j.q.Since); none {
		j.rawRep = wire.RawFrame{Header: rep, Unchanged: true}
		return
	}
	if j.ownScales {
		j.q.Off, j.q.Vpc = frameScales(f)
	}
	j.rawRep = rawFrame(f, j.q.Off, j.q.Vpc)
}

// noNews is the unchanged reply when f is not a frame after since.
// TRLC-LINKS: REQ-DSO-163
func noNews(f *sample.Frame, since uint64) (wire.FrameReply, bool) {
	if f != nil && f.Seq != 0 && f.Seq != since {
		return wire.FrameReply{}, false
	}
	var seq uint64
	if f != nil {
		seq = f.Seq
	}
	return wire.FrameReply{Seq: seq, Unchanged: true, EdgeX: -1}, true
}

// Lease renews or ends one of the engine's consumer leases.
// TRLC-LINKS: REQ-DSO-163
func (fr frames) Lease(n webserver.Need) bool {
	if l := fr.s.cfg.Parts.Leases; l != nil {
		return l.Lease(n)
	}
	return false
}

// FrameV2 fills dst for q: a v1 scope's reply in wire v2, or the newest
// frame's whole record with its traces as they were read.
// TRLC-LINKS: REQ-DSO-163
func (fr frames) FrameV2(q webserver.FrameQueryV2, dst *wire.Frame) {
	s := fr.s
	if s.v1Wire() {
		var rep wire.FrameReply
		if q.Raw {
			rep = fr.RawFrame(q.Since).Reply()
		} else {
			rep = fr.Frame(q.FrameQuery)
		}
		dst.FromReply(rep)
		dst.Header.Raw = q.Raw
		rep.Release()
		return
	}
	st := s.state()
	s.cfg.Frames.WithFrame(func(f *sample.Frame) {
		if f == nil || f.Seq == 0 || f.Seq == q.Since || f.Len() == 0 {
			var seq uint64
			if f != nil {
				seq = f.Seq
			}
			dst.Header = wire.FrameHeader{Seq: seq, Unchanged: true, EdgeX: -1, TriggerAt: -1}
			return
		}
		dst.FromSample(f)
		n := f.Len()
		h := &dst.Header
		h.Raw = q.Raw
		h.Cols, h.Depth, h.EdgeX = n, n, f.TriggerAt
		h.ColSpanS, h.DtS = float64(n)*f.SampleS, f.SampleS
		h.EdgeFrac, h.WinFrac = -1, 1
		if f.TriggerAt >= 0 {
			h.EdgeFrac = f.TriggerAt / float64(n)
		}
		if f.WinPoints > 0 && f.WinPoints < n {
			h.WinFrac = float64(f.WinPoints) / float64(n)
		}
		h.Held = shape.HeldRanges(f.Held(0), n)
		h.Ptp = f.SourcePtp
		for i := range dst.Traces {
			tr := &dst.Traces[i]
			at := slices.IndexFunc(f.Traces, func(t sample.Trace) bool { return t.Ch == tr.Ch && !t.Unread })
			t := &f.Traces[at] // tr was made of it
			cpl := 0
			if t.Ch >= 0 && t.Ch < len(st.Channels) {
				cpl = int(st.Channels[t.Ch].Coupling)
			}
			tr.Coupling = couplingName(cpl)
			if q.Raw || f.Content == sample.PeakPairs {
				continue
			}
			low, high := measure.ClipEnds(t.View8(), t.Format)
			tr.Clip = low || high
			tr.Meas = traceMeas(f, t, cpl).WithClip(low, high)
		}
	})
}

// traceMeas measures one trace on its 8-bit view at its own codes a
// division, in volts at the probe tip.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164
func traceMeas(f *sample.Frame, t *sample.Trace, cpl int) *measure.Result {
	cpd := t.CodesPerDiv8()
	if !(cpd > 0) || !(t.Scale.PerCode != 0) {
		return nil
	}
	unit := t.Format.Unit8()
	vpc := t.Scale.PerCode * unit
	off := -(float64(t.Format.Mid) - t.Scale.Zero) * t.Scale.PerCode
	lo, hi := measure.Range(f)
	return measure.ComputeTrace(t, lo, hi, vpc, off+t.Scale.OffsetV, f.SampleS, cpl, f.Cond.Guard)
}

// couplingName is a coupling as the wire names it.
// TRLC-LINKS: REQ-DSO-163
func couplingName(c int) string {
	switch c {
	case 1:
		return "AC"
	case 2:
		return "GND"
	}
	return "DC"
}

// ReplyQuery is what a v1 reply is built for: the page's columns, whether
// it wants the whole record, the frame it holds, the channels' scales,
// where the trigger sits and whether measurements may lag 100 ms.
type ReplyQuery struct {
	Cols         int
	Full         bool
	Since        uint64
	Off, Vpc     [2]float64
	PosFrac      float64
	MeasThrottle bool
}

// BuildReply assembles the v1 frame reply (binary header + raw payload)
// of a two-channel 8-bit frame. It must run inside the fan-out's
// WithFrame (f is valid only under its read lock); the reply owns all its
// data. MeasThrottle permits reusing measurements up to 100 ms old on a
// seq advance (running free only: a single capture or a stopped record is
// measured exactly).
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164
func (s *Scope) BuildReply(f *sample.Frame, q ReplyQuery) wire.FrameReply {
	if rep, none := noNews(f, q.Since); none {
		return rep
	}
	return s.buildReply(f, q, new(wire.ReplyBuf))
}

// buildReply is BuildReply for a frame with news, its arrays in b.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164
func (s *Scope) buildReply(f *sample.Frame, q ReplyQuery, b *wire.ReplyBuf) wire.FrameReply {
	cols, off, vpc, posFrac := q.Cols, q.Off, q.Vpc, q.PosFrac
	// Clamp Valid to what the sample slices actually hold. Valid > len is an
	// engine-invariant violation, but every downstream f.C1[:f.Valid] would
	// panic the serve goroutine and crash the UI on one bad frame (frame-serve
	// fuzz). Clamp ONCE here so every path below is safe. Work on a shallow
	// copy with traces of its own: the fan-out snapshot is shared read-only
	// across clients.
	if f.Len() > len(f.Codes8(0)) || f.Len() > len(f.Codes8(1)) {
		fc := *f
		fc.Traces = append([]sample.Trace(nil), f.Traces...)
		if fc.Len() > len(fc.Codes8(0)) {
			fc.SetLen(len(fc.Codes8(0)))
		}
		if fc.Len() > len(fc.Codes8(1)) {
			fc.SetLen(len(fc.Codes8(1)))
		}
		f = &fc
	}
	// Coupling display transform (software, on this copy): AC removes the
	// DC (mean → mid-scale), GND shows a flat ground trace; both drop that
	// channel's offset so the baseline sits at centre. DC passes through.
	// Envelope frames are left untouched.
	sc := s.scales()
	c1, c2 := f.Codes8(0), f.Codes8(1)
	moff := off
	var cpl [2]int
	if f.Len() > 0 && !f.Flags.Has(sample.Envelope) {
		cpl[0], cpl[1] = sc.Coupling(0), sc.Coupling(1)
		if cpl[0] != 0 {
			c1, moff[0] = couple(b, 0, c1[:f.Len()], c1[:f.Len()], cpl[0]), 0
		}
		if cpl[1] != 0 {
			c2, moff[1] = couple(b, 1, c2[:f.Len()], c2[:f.Len()], cpl[1]), 0
		}
	}
	rep := wire.FrameReply{
		Seq:            f.Seq,
		WinCols:        min(f.WinPoints, f.Len()),
		SampleS:        f.SampleS,
		NoiseGainIdeal: f.Cond.NoiseGain, PassbandHz: f.Cond.PassbandHz, BandwidthHz: f.Cond.BandwidthHz, FilterGuard: f.Cond.Guard, Filter: f.Cond.Filter, Decimation: uint32(f.AcqDecim), FullRate: f.Content == sample.RawFullRate, CaptureDepth: f.Depth, TriggerKind: f.TriggerName(), //nolint:gosec // G115: AcqDecim holds a fabric's 32-bit decimation word
		EdgeX:          f.TriggerAt,
		Ptp:            f.SourcePtp,
		TdivS:          f.Snapshot.TdivS,
		DisplayedS:     f.Snapshot.DisplayedS,
		Interp:         f.Flags.Has(sample.Interp),
		Norm:           f.Snapshot.Norm,
		Trigd:          f.Status.Triggered,
		Coherent:       f.Status.Coherent,
		Degraded:       f.Status.Degraded,
		PeakDetect:     f.Content == sample.PeakPairs,
		Ordered:        f.Flags.Has(sample.Ordered),
		CaptureSampleS: captureSampleS(f),
		Cols:           cols,
		ColSpanS:       f.Snapshot.DisplayedS * 10, // the window spans 10 divisions
		Vpc1:           vpc[0], Vpc2: vpc[1],
		Off1V: moff[0], Off2V: moff[1],
	}
	// ColSpanS stays the 10-div screen time except on the deep path below,
	// which overrides it to the full-record time.
	switch {
	case f.Flags.Has(sample.Envelope):
		rep.IsEnv = true
		for i, v := range [...][]uint8{f.Min8(0), f.Max8(0), f.Min8(1), f.Max8(1)} {
			b.Codes[i] = shape.ResampleEnvInto(b.Codes[i], v, len(f.Min8(0)), cols)
		}
		rep.E1Min, rep.E1Max, rep.E2Min, rep.E2Max = b.Codes[0], b.Codes[1], b.Codes[2], b.Codes[3]
		rep.EdgeFrac, rep.WinFrac = -1, 1
	case q.Full && (f.Depth > 0 || (!f.Flags.Has(sample.Interp) && f.Len() > f.WinPoints)):
		// A deep record: serve the whole record verbatim (not re-centred) and
		// report the trigger's real position (edge_frac = EdgeX/n). The page
		// centres and windows it, so the display, the super-res gate and the
		// raw-fed stacker share one coordinate system, the record's. The
		// record is anchored on the hardware trigger, so the page homes it
		// once per acquisition instead of chasing the edge; col_span_s is the
		// whole record's time so the page's Nyquist, Δt, decode and CSV agree.
		n := f.Len()
		b.Codes[0], b.Codes[1] = shape.RawInt16Into(b.Codes[0], c1[:n]), shape.RawInt16Into(b.Codes[1], c2[:n])
		rep.C1, rep.C2 = b.Codes[0], b.Codes[1]
		if len(f.Precision(0)) == n && len(f.Precision(1)) == n {
			b.Words[0] = shape.CoupleQ8Into(b.Words[0], f.Precision(0), cpl[0])
			b.Words[1] = shape.CoupleQ8Into(b.Words[1], f.Precision(1), cpl[1])
			rep.Q1, rep.Q2 = b.Words[0], b.Words[1]
			rep.FractionBits = 8
		}
		if f.TriggerAt >= 0 {
			rep.EdgeFrac = f.TriggerAt / float64(n)
		} else {
			rep.EdgeFrac = -1
		}
		rep.Cols, rep.ColSpanS, rep.Depth = n, float64(n)*f.SampleS, n
		rep.DtS = f.SampleS
		rep.WinFrac = float64(f.WinPoints) / float64(n)
		b.Held = shape.HeldRangesInto(b.Held, f.Held(0), n)
		rep.Held = b.Held
		if d := engine.ViewDetail(f, engine.ViewWeb); d != nil && f.Content == sample.PeakPairs && n > 1 {
			v, vn := d.Frame, d.Frame.Len()
			if vn > 1 && vn <= len(v.Codes8(0)) && vn <= len(v.Codes8(1)) && d.To > d.From {
				last := d.To - (d.To-d.From)/float64(vn) // where its last value lies
				rep.ViewA, rep.ViewB, rep.ViewN = d.From/float64(n-1), last/float64(n-1), vn
				for ch := range 2 {
					b.Codes[2+ch] = shape.RawInt16Into(b.Codes[2+ch], couple(b, 2+ch, v.Codes8(ch)[:vn], f.Codes8(ch)[:n], cpl[ch]))
				}
				rep.VC1, rep.VC2 = b.Codes[2], b.Codes[3]
			}
		}
	default:
		// A record no deeper than the screen: the windowed screen slice.
		for ch, c := range [...][]uint8{c1, c2} {
			b.Codes[ch] = shape.WindowInto(b.Codes[ch], c, f.Len(), f.WinPoints, f.TriggerAt, f.Flags.Has(sample.Interp), cols, posFrac)
		}
		rep.C1, rep.C2 = b.Codes[0], b.Codes[1]
		// True per-column time: the window really spans min(WinCols, Valid)
		// samples (mirrors Window's clamp) at SampleS each — not
		// col_span_s/cols, which is nominal on interpolated timebases.
		if win := f.WinPoints; f.Len() >= 1 {
			if win > f.Len() {
				win = f.Len()
			}
			rep.DtS = float64(win) * f.SampleS / float64(cols)
		}
		rep.WinFrac = 1
		if f.TriggerAt >= 0 {
			rep.EdgeFrac = posFrac
		} else {
			rep.EdgeFrac = -1
		}
	}
	rep.StreamSeq, rep.WindowNs, rep.GapNs = f.Stream.Seq, int64(math.Round(f.Stream.WindowS*1e9)), int64(math.Round(f.Stream.GapS*1e9))
	if f.Match != nil && rep.EdgeFrac >= 0 {
		b.MatchEnd = f.Match.EndS
		rep.MatchEndS = &b.MatchEnd
	}
	// Measurements over the raw record (accurate, band-independent),
	// computed once per published frame via the value-keyed cache: repeat
	// requests for the same seq (several clients, or a v2 and a v1 read)
	// reuse it.
	inv := sc.Inverted() // measure what the inverted trace shows
	key := shape.MeasKey{Seq: f.Seq, Cpl1: cpl[0], Cpl2: cpl[1], Vpc: vpc, Off: moff, SampleS: f.SampleS, Inv: inv}
	mv := s.meas.Get(key, q.MeasThrottle, func() shape.MeasVal {
		a, b := measure.Range(f) // a roll view's captured stretch
		qa := func(q []uint16) []uint16 {
			if len(q) < b {
				return nil
			}
			return q[a:b]
		}
		v := shape.MeasVal{
			M1:  measure.ComputeAcquisition(c1[a:b], qa(f.Precision(0)), vpc[0], moff[0], f.SampleS, cpl[0], f.Cond.Guard),
			M2:  measure.ComputeAcquisition(c2[a:b], qa(f.Precision(1)), vpc[1], moff[1], f.SampleS, cpl[1], f.Cond.Guard),
			Seq: f.Seq, EdgeRead: engine.EdgeRead(f),
		}
		if f.Content == sample.PeakPairs {
			v.M1 = v.M1.WithEnvelopeTiming(c1[:f.Len()], vpc[0], moff[0], f.SampleS).WithEdgeDetail(vpc[0], moff[0], measure.EdgeWindows(f, 0)...)
			v.M2 = v.M2.WithEnvelopeTiming(c2[:f.Len()], vpc[1], moff[1], f.SampleS).WithEdgeDetail(vpc[1], moff[1], measure.EdgeWindows(f, 1)...)
		}
		// the raw rail state, before the coupling
		low1, high1 := measure.ClipEnds(f.Codes8(0)[:f.Len()], f.Traces[0].Format)
		low2, high2 := measure.ClipEnds(f.Codes8(1)[:f.Len()], f.Traces[1].Format)
		v.Clip1, v.Clip2 = low1 || high1, low2 || high2
		v.M1, v.M2 = v.M1.WithClip(low1, high1), v.M2.WithClip(low2, high2)
		if inv[0] {
			v.M1 = v.M1.Inverted()
		}
		if inv[1] {
			v.M2 = v.M2.Inverted()
		}
		return v
	})
	rep.M1, rep.M2, rep.Clip1, rep.Clip2 = mv.M1, mv.M2, mv.Clip1, mv.Clip2
	rep.MeasSeq, rep.EdgeRead = mv.Seq, mv.EdgeRead
	return rep
}

// couple is part under a coupling's display transform, moved as sig is
// (dsp.CoupleDisplayBy), in b's array i; DC is part itself.
// TRLC-LINKS: REQ-DSO-163
func couple(b *wire.ReplyBuf, i int, part, sig []uint8, mode int) []uint8 {
	if len(sig) == 0 || mode != dsp.CoupleAC && mode != dsp.CoupleGND {
		return part // never kept in b: it is the frame's memory
	}
	b.Coupled[i] = dsp.CoupleDisplayByInto(b.Coupled[i], part, sig, mode)
	return b.Coupled[i]
}

// captureSampleS reports a frame's converter interval when it is not sample_s.
// TRLC-LINKS: REQ-DSO-163
func captureSampleS(f *sample.Frame) float64 {
	if f.Content == sample.PeakPairs && f.CaptureS > 0 && f.CaptureS != f.SampleS {
		return f.CaptureS
	}
	return 0
}

// rawFrame assembles the raw-shape frame (?raw=1) of f: the un-windowed,
// un-interpolated, pre-coupling record — what the page's super-resolution
// stacker aligns and drizzles. Payload = c1[n] c2[n] codes (or both
// channels' Q8.8 precision words), copied under the fan-out lock (the
// arrays are reused by the next snapshot) into borrowed storage; the header
// carries sample_s and the sub-sample edge_x. No measurements: the stacker
// computes its own statistics, and skipping the measurement keeps the raw
// feed cheap next to the display path.
// TRLC-LINKS: REQ-DSO-163
func rawFrame(f *sample.Frame, off, vpc [2]float64) wire.RawFrame {
	// clamp to the sample slices: Valid > len is an engine-invariant
	// violation, but a serve-path slice panic on one bad frame must never
	// crash the UI (frame-serve fuzz). C2 may be shorter than C1.
	n := min(f.Len(), len(f.Codes8(0)), len(f.Codes8(1)))
	if n <= 0 {
		return wire.RawFrame{Header: wire.FrameReply{Seq: f.Seq, Unchanged: true, EdgeX: -1}, Unchanged: true, Empty: true}
	}
	hdr := wire.FrameReply{
		Seq: f.Seq, EdgeX: f.TriggerAt, Ptp: f.SourcePtp, TdivS: f.Snapshot.TdivS, WinCols: min(f.WinPoints, n),
		DisplayedS: f.Snapshot.DisplayedS, Interp: f.Flags.Has(sample.Interp), Norm: f.Snapshot.Norm,
		Trigd: f.Status.Triggered, Coherent: f.Status.Coherent, IsEnv: f.Flags.Has(sample.Envelope), PeakDetect: f.Content == sample.PeakPairs, Ordered: f.Flags.Has(sample.Ordered), CaptureSampleS: captureSampleS(f),
		Degraded: f.Status.Degraded, // a half capture's flag travels with the raw record it describes
		Cols:     n, ColSpanS: float64(n) * f.SampleS, SampleS: f.SampleS,
		EdgeFrac: -1, WinFrac: 1,
		Vpc1: vpc[0], Vpc2: vpc[1], Off1V: off[0], Off2V: off[1],
	}
	hdr.StreamSeq, hdr.WindowNs, hdr.GapNs = f.Stream.Seq, int64(math.Round(f.Stream.WindowS*1e9)), int64(math.Round(f.Stream.GapS*1e9))
	hdr.BandwidthHz, hdr.FilterGuard, hdr.Filter = f.Cond.BandwidthHz, f.Cond.Guard, f.Cond.Filter
	hdr.NoiseGainIdeal, hdr.PassbandHz = f.Cond.NoiseGain, f.Cond.PassbandHz
	hdr.Decimation, hdr.CaptureDepth, hdr.TriggerKind = uint32(f.AcqDecim), f.Depth, f.TriggerName() //nolint:gosec // G115: AcqDecim holds a fabric's 32-bit decimation word
	hdr.FullRate = f.Content == sample.RawFullRate
	b := wire.BorrowReplyBuf()
	hdr.Buf = b
	if len(f.Precision(0)) == n && len(f.Precision(1)) == n {
		hdr.FractionBits = 8
		b.Payload = append(append(b.Payload[:0], wire.LEBytes(f.Precision(0))...), wire.LEBytes(f.Precision(1))...)
		return wire.RawFrame{Header: hdr, Precision: true, Payload: b.Payload}
	}
	b.Payload = append(append(b.Payload[:0], f.Codes8(0)[:n]...), f.Codes8(1)[:n]...)
	return wire.RawFrame{Header: hdr, Payload: b.Payload}
}
