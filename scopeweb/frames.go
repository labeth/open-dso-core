// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEWEB

package scopeweb

import (
	"math"
	"slices"
	"sync"
	"time"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/webserver"
	"github.com/labeth/open-dso-core/webserver/shape"
	"github.com/labeth/open-dso-core/webserver/wire"
)

// Frames is the scope's frame source for /api/frame.bin.
// TRLC-LINKS: REQ-DSO-163
func (s *Scope) Frames() webserver.Frames {
	if s.cfg.Quiet != nil {
		return quietFrames{frames{s}}
	}
	return frames{s}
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

// Wait parks until the fan-out snapshots a frame after since, or timeout.
// TRLC-LINKS: REQ-DSO-163
func (fr frames) Wait(since uint64, timeout time.Duration) {
	fr.s.cfg.Frames.WaitNext(since, timeout)
}

// Frame fills dst for q from the newest frame: a two-channel 8-bit scope's
// reply, any other scope's every channel as it was read.
// TRLC-LINKS: REQ-DSO-163
func (fr frames) Frame(q webserver.FrameQuery, dst *wire.Frame) {
	if q.Short {
		_, holds := fr.s.cfg.Frames.(FrameHolder)
		q.Short = holds && (q.Full || q.Raw) // else Long lends none
	}
	fr.fill(q, dst, fr.s.cfg.Frames.WithFrame)
}

// longWords is the longest record, in words a channel, a reply copies: above
// every live frame of the two-channel scopes, below their stopped records.
const longWords = 1 << 16

// long says that f is lent, not copied.
// TRLC-LINKS: REQ-DSO-163
func long(f *sample.Frame) bool { return f != nil && f.Len() > longWords }

// Long says that the newest frame, one after q.Since, is lent.
// TRLC-LINKS: REQ-DSO-163
func (fr frames) Long(q webserver.FrameQuery) bool {
	if _, ok := fr.s.cfg.Frames.(FrameHolder); !ok || !q.Full && !q.Raw {
		return false
	}
	j, _ := jobs.Get().(*job)
	defer j.done()
	j.q.Since = q.Since
	fr.s.cfg.Frames.WithFrame(j.ask)
	return j.isLong
}

// Lend is Frame over the fan-out's own words, until release.
// TRLC-LINKS: REQ-DSO-163
func (fr frames) Lend(q webserver.FrameQuery, dst *wire.Frame) (release func(), ok bool) {
	h, ok := fr.s.cfg.Frames.(FrameHolder)
	if !ok {
		return nil, false
	}
	f, release := h.Hold(long)
	if f == nil {
		return nil, false
	}
	q.Lend, q.Short = true, false
	fr.fill(q, dst, func(fn func(*sample.Frame)) { fn(f) })
	return release, true
}

// fill is Frame over the frame that with gives.
// TRLC-LINKS: REQ-DSO-163
func (fr frames) fill(q webserver.FrameQuery, dst *wire.Frame, with func(func(*sample.Frame))) {
	s := fr.s
	switch {
	case !s.twoChannel8():
		fr.wide(q, dst, with)
	case q.Raw:
		j := s.newJob()
		defer j.done()
		j.q.Since, j.q.Lend, j.short, j.dst = q.Since, q.Lend, q.Short, dst
		with(j.raw)
	default:
		rep := fr.reply(q, with)
		dst.FromReply(rep)
		rep.Release()
	}
}

// reply builds a two-channel 8-bit scope's reply for q from the newest
// frame, with the current scales and trigger position; measurements reuse
// the previous frame's for 200 ms while running free (not on a single
// capture or stopped).
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164
func (fr frames) reply(q webserver.FrameQuery, with func(func(*sample.Frame))) wire.FrameReply {
	s := fr.s
	posFrac, running, single := s.scales().Position()
	if !(posFrac >= 0 && posFrac <= 1) {
		posFrac = 0.5
	}
	j := s.newJob()
	defer j.done()
	j.q.Cols, j.q.Full, j.q.Since, j.q.PosFrac, j.q.MeasThrottle = q.Cols, q.Full, q.Since, posFrac, running && !single
	j.q.Lend, j.short = q.Lend, q.Short
	with(j.reply)
	return j.rep
}

// LendsSamples reports a frame source that holds frames for their readers.
// TRLC-LINKS: REQ-DSO-163
func (fr frames) LendsSamples() bool {
	_, ok := fr.s.cfg.Frames.(FrameHolder)
	return ok
}

// LendSamples is Lend of the first frame after q.Since that is not one between
// a tool's turns (sample.Frame.Between), once it comes.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-010
func (fr frames) LendSamples(q webserver.FrameQuery, most time.Duration, dst *wire.Frame) (release func(), ok bool) {
	h, ok := fr.s.cfg.Frames.(FrameHolder)
	if !ok {
		return nil, false
	}
	f, release := h.HoldNext(func(f *sample.Frame) bool { return f.Seq != 0 && f.Seq != q.Since && !f.Between }, most)
	if f == nil {
		return nil, false
	}
	q.Lend, q.Short = true, false
	fr.fill(q, dst, func(fn func(*sample.Frame)) { fn(f) })
	return release, true
}

// ViewFrame is Frame of the first frame after q.Since with the page's zoomed
// stretch, which is read for it alone: it is asked for, and again at each frame
// that comes without (one asked for may be passed over for a newer).
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-202
func (fr frames) ViewFrame(q webserver.FrameQuery, most time.Duration) (fill func(*wire.Frame), release func()) {
	h, holds := fr.s.cfg.Frames.(FrameHolder)
	a, asks := fr.s.cfg.Parts.Leases.(ViewAsker)
	if !holds || !asks || !a.AskView() {
		return nil, nil
	}
	f, release := h.HoldNext(func(f *sample.Frame) bool {
		if f.NoView {
			a.AskView()
		}
		return !f.NoView && f.Seq != 0 && f.Seq != q.Since
	}, most)
	if f == nil {
		return nil, nil
	}
	if long(f) { // it is lent
		release()
		return nil, nil
	}
	return func(dst *wire.Frame) { fr.fill(q, dst, func(fn func(*sample.Frame)) { fn(f) }) }, release
}

// job is one request's work under the fan-out's lock. reply, raw and ask are its
// methods bound once: a closure a request, with all it captures, would be
// the frame path's garbage (WithFrame is called through an interface).
type job struct {
	s         *Scope
	q         ReplyQuery
	ownScales bool // the scales are the frame's own, not in q yet
	short     bool // a long record is no news (FrameQuery.Short)

	rep wire.FrameReply // what reply builds
	dst *wire.Frame     // what raw fills

	isLong bool // what ask answers

	reply, raw, ask func(*sample.Frame)
}

var jobs = sync.Pool{New: func() any {
	j := new(job)
	j.reply, j.raw, j.ask = j.buildReply, j.buildRaw, j.askLong
	return j
}}

// newJob borrows a job, with the scope's own scales read (they may take the
// fan-out's lock themselves).
// TRLC-LINKS: REQ-DSO-163
func (s *Scope) newJob() *job {
	j, _ := jobs.Get().(*job)
	j.s = s
	j.q.As = s.readAs()
	if s.cfg.Scales == nil {
		j.ownScales = true
	} else {
		j.q.Off, j.q.Vpc = s.cfg.Scales.Scales()
	}
	return j
}

// readAs is the coupling, the probe factor and the invert that numbers are worked out with now. It is
// read before what they are worked out from: numbers that a change of them came into
// are said to be the older ones, never the other way round, and the page asks again.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-311
func (s *Scope) readAs() (as [2]wire.ReadAs) {
	sc := s.scales()
	inv := sc.Inverted()
	for ch := range as {
		as[ch] = wire.ReadAs{Coupling: couplingName(s.couplingSet(ch)), Probe: sc.Probe(ch), Invert: inv[ch]}
	}
	return as
}

// couplingSet is channel ch's coupling as the status names it: one that a relay
// makes too, which Coupling, the display's own, leaves out.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-311
func (s *Scope) couplingSet(ch int) (cpl int) {
	if s.cfg.Scales != nil {
		return s.cfg.Scales.Coupling(ch)
	}
	s.viewState(func(st *instrument.State) {
		if ch < len(st.Channels) {
			cpl = int(st.Channels[ch].Coupling)
		}
	})
	return cpl
}

// done hands the job back.
// TRLC-LINKS: REQ-DSO-163
func (j *job) done() {
	*j = job{reply: j.reply, raw: j.raw, ask: j.ask}
	jobs.Put(j)
}

// askLong says whether f is a long record after the page's.
// TRLC-LINKS: REQ-DSO-163
func (j *job) askLong(f *sample.Frame) { j.isLong = long(f) && f.Seq != j.q.Since }

// buildReply builds the display's reply in borrowed storage.
// TRLC-LINKS: REQ-DSO-163
func (j *job) buildReply(f *sample.Frame) {
	if j.short && long(f) {
		f = nil
	}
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

// buildRaw fills the wire frame with the raw shape.
// TRLC-LINKS: REQ-DSO-163
func (j *job) buildRaw(f *sample.Frame) {
	if j.short && long(f) {
		f = nil
	}
	if rep, none := noNews(f, j.q.Since); none {
		j.dst.FromRecord(rep, [2][]uint8{}, [2][]uint16{})
		return
	}
	if j.ownScales {
		j.q.Off, j.q.Vpc = frameScales(f)
	}
	off, vpc := j.s.taken(f, j.q.Off, j.q.Vpc)
	rawFrame(j.dst, f, off, vpc, j.q.Lend)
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

// wide fills dst with the newest frame's whole record, its traces as they
// were read.
// TRLC-LINKS: REQ-DSO-163
func (fr frames) wide(q webserver.FrameQuery, dst *wire.Frame, with func(func(*sample.Frame))) {
	s := fr.s
	st := s.state()
	with(func(f *sample.Frame) {
		if q.Short && long(f) {
			f = nil
		}
		if f == nil || f.Seq == 0 || f.Seq == q.Since || f.Len() == 0 {
			var seq uint64
			if f != nil {
				seq = f.Seq
			}
			dst.Header = wire.FrameHeader{Seq: seq, Unchanged: true, EdgeX: -1, TriggerAt: -1}
			return
		}
		if q.Lend {
			dst.LendSample(f)
		} else {
			dst.FromSample(f)
		}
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
				c := &st.Channels[t.Ch]
				cpl = int(c.Coupling)
				if !q.Raw {
					tr.ReadAs = wire.ReadAs{Probe: hal.ProbeFactor(c.Probe), Invert: c.Invert}
				}
			}
			tr.Coupling = couplingName(cpl)
			own := *t
			if !q.Raw && t.Ch >= 0 && t.Ch < len(st.Channels) {
				own.Scale, tr.Scale = placed(t, tr.Scale, st.Channels[t.Ch])
			}
			if f.Content == sample.PeakPairs {
				continue
			}
			low, high := measure.TraceClips(t, f.Len())
			tr.Clip = low || high
			if q.Raw {
				continue
			}
			if f.Reads(st.Running, st.ScaleGen) {
				tr.Meas = traceMeas(f, &own, cpl).WithClip(low, high)
			}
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
	return measure.TraceOfFrame(f, t, vpc, off+t.Scale.OffsetV, cpl)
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

// ReplyQuery is what a reply is built for: the page's columns, whether
// it wants the whole record, the frame it holds, the channels' scales,
// where the trigger sits and whether measurements may lag 200 ms.
type ReplyQuery struct {
	Cols         int
	Full         bool
	Since        uint64
	Off, Vpc     [2]float64
	As           [2]wire.ReadAs // the couplings, probe factors and inverts, read before Off and Vpc
	PosFrac      float64
	MeasThrottle bool
	Lend         bool // the record's words are sent from where they lie
}

// BuildReply assembles the frame reply of a two-channel 8-bit frame. It must run inside the fan-out's
// WithFrame (f is valid only under its read lock); the reply owns all its
// data. MeasThrottle permits reusing measurements up to 200 ms old on a
// seq advance (running free only: a single capture or a stopped record is
// measured exactly).
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164
func (s *Scope) BuildReply(f *sample.Frame, q ReplyQuery) wire.FrameReply {
	if rep, none := noNews(f, q.Since); none {
		return rep
	}
	return s.buildReply(f, q, new(wire.ReplyBuf))
}

// shownCodes are channel ch's codes c as its coupling cpl shows them, or the
// samples lent for a whole record (lend). A channel the record does not hold is
// a line that takes no memory.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164
func shownCodes(f *sample.Frame, ch int, c []uint8, cpl int, lend bool, b *wire.ReplyBuf) ([]uint8, wire.LentSamples) {
	switch {
	case f.Traces[ch].Absent():
		return grounded[:min(f.Len(), len(grounded))], wire.LentSamples{Line: f.Len()}
	case lend:
		return c, lendCodes(c[:f.Len()], cpl)
	case cpl != 0:
		return couple(b, ch, c[:f.Len()], c[:f.Len()], cpl), wire.LentSamples{}
	}
	return c, wire.LentSamples{}
}

// buildReply is BuildReply for a frame with news, its arrays in b.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164
func (s *Scope) buildReply(f *sample.Frame, q ReplyQuery, b *wire.ReplyBuf) wire.FrameReply {
	cols, posFrac := q.Cols, q.PosFrac
	off, vpc := s.taken(f, q.Off, q.Vpc)
	// Clamp Valid to what the sample slices actually hold. Valid > len is an
	// engine-invariant violation, but every downstream f.C1[:f.Valid] would
	// panic the serve goroutine and crash the UI on one bad frame (frame-serve
	// fuzz). Clamp ONCE here so every path below is safe. Work on a shallow
	// copy with traces of its own: the fan-out snapshot is shared read-only
	// across clients.
	f = withIdle(f, q.Lend || !q.Full)
	if f.Len() > lineLen(f, 0) || f.Len() > lineLen(f, 1) {
		fc := *f
		fc.Traces = append([]sample.Trace(nil), f.Traces...)
		fc.SetLen(min(lineLen(&fc, 0), lineLen(&fc, 1)))
		f = &fc
	}
	// Coupling display transform (software, on this copy): AC removes the
	// DC (mean → mid-scale), GND shows a flat ground trace; both drop that
	// channel's offset so the baseline sits at centre. DC passes through.
	// Envelope frames are left untouched.
	deep := deeper(f)
	q.Lend = q.Lend && q.Full && deep && !f.Flags.Has(sample.Envelope) // else no whole record is sent
	sc := s.scales()
	c1, c2 := lineCodes(f, 0), lineCodes(f, 1)
	moff := off
	var cpl [2]int
	var lent [2]wire.LentSamples
	if f.Len() > 0 && !f.Flags.Has(sample.Envelope) {
		cpl[0], cpl[1] = sc.Coupling(0), sc.Coupling(1)
		for ch, c := range [...]*[]uint8{&c1, &c2} {
			*c, lent[ch] = shownCodes(f, ch, *c, cpl[ch], q.Lend, b)
			if cpl[ch] != 0 {
				moff[ch] = 0
			}
		}
	}
	rep := wire.FrameReply{
		Absent:         unread(f),
		Seq:            f.Seq,
		WinCols:        min(f.WinPoints, f.Len()),
		SampleS:        f.SampleS,
		NoiseGainIdeal: f.Cond.NoiseGain, PassbandHz: f.Cond.PassbandHz, DroopHz: f.Cond.DroopHz, BandwidthHz: f.Cond.BandwidthHz, FilterGuard: f.Cond.Guard, Filter: f.Cond.Filter, Decimation: uint32(f.AcqDecim), FullRate: f.Content == sample.RawFullRate, CaptureDepth: f.Depth, TriggerKind: f.TriggerName(), //nolint:gosec // G115: AcqDecim holds a fabric's 32-bit decimation word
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
		for ch := range 2 {
			var lo, hi []uint8 // of a line that holds a channel's place too (lineCodes)
			if ch < len(f.Traces) {
				lo, hi = f.Traces[ch].Min8, f.Traces[ch].Max8
			}
			b.Codes[2*ch] = shape.ResampleEnvInto(b.Codes[2*ch], lo, len(lo), cols)
			b.Codes[2*ch+1] = shape.ResampleEnvInto(b.Codes[2*ch+1], hi, len(hi), cols)
		}
		rep.E1Min, rep.E1Max, rep.E2Min, rep.E2Max = b.Codes[0], b.Codes[1], b.Codes[2], b.Codes[3]
		rep.EdgeFrac, rep.WinFrac = -1, 1
	case q.Full && deep:
		// A deep record: serve the whole record verbatim (not re-centred) and
		// report the trigger's real position (edge_frac = EdgeX/n). The page
		// centres and windows it, so the display, the super-res gate and the
		// raw-fed stacker share one coordinate system, the record's. The
		// record is anchored on the hardware trigger, so the page homes it
		// once per acquisition instead of chasing the edge; col_span_s is the
		// whole record's time so the page's Nyquist, Δt, decode and CSV agree.
		n := f.Len()
		wholeRecord(&rep, f, b, [2][]uint8{c1, c2}, lent, cpl)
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
			if vn > 1 && vn <= len(lineCodes(v, 0)) && vn <= len(lineCodes(v, 1)) && d.To > d.From {
				last := d.To - (d.To-d.From)/float64(vn) // where its last value lies
				rep.ViewA, rep.ViewB, rep.ViewN = d.From/float64(n-1), last/float64(n-1), vn
				for ch := range 2 {
					b.Codes[2+ch] = shape.RawInt16Into(b.Codes[2+ch], couple(b, 2+ch, lineCodes(v, ch)[:vn], lineCodes(f, ch)[:n], cpl[ch]))
				}
				rep.VC1, rep.VC2 = b.Codes[2], b.Codes[3]
			}
		}
	default:
		// A record no deeper than the screen: the windowed screen slice.
		for ch, c := range [...][]uint8{c1, c2} {
			if f.Traces[ch].Absent() {
				b.Codes[ch] = shape.FlatInto(b.Codes[ch], cols)
				continue
			}
			b.Codes[ch] = shape.WindowInto(b.Codes[ch], c, f.Len(), f.WinPoints, f.TriggerAt, f.Flags.Has(sample.Interp), cols, posFrac)
		}
		rep.C1, rep.C2 = b.Codes[0], b.Codes[1]
		rep.Held = heldColumns(b, f, cols, posFrac)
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
	rep.As = q.As
	rep.On1, rep.On2 = divisions(q.Off, q.Vpc, cpl)
	if rep.ScaleGen = f.ScaleGen; !s.readsNow(f) { // drawn alone
		rep.Clip1, rep.Clip2 = clipped(f, 0), clipped(f, 1)
		return rep
	}
	// Measurements over the raw record (accurate, band-independent),
	// computed once per published frame via the value-keyed cache: repeat
	// requests for the same seq (several clients) reuse it.
	inv := sc.Inverted() // measure what the inverted trace shows
	key := shape.MeasKey{Seq: f.Seq, Cpl1: cpl[0], Cpl2: cpl[1], Vpc: vpc, Off: moff, SampleS: f.SampleS, Inv: inv, Scale: f.ScaleGen}
	mv := s.meas.Get(key, q.MeasThrottle, func() shape.MeasVal {
		codes, moff := measuredCodes(f, [2][]uint8{c1, c2}, lent, moff, vpc)
		of := func(ch int) *measure.Result {
			return channelMeas(f, ch, codes[ch], vpc[ch], moff[ch], cpl[ch])
		}
		v := shape.MeasVal{M1: of(0), M2: of(1), Seq: f.Seq, EdgeRead: engine.EdgeRead(f)}
		// the raw rail state, before the coupling
		low1, high1 := traceClips(f, 0)
		low2, high2 := traceClips(f, 1)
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

// divisions are what the page draws the two channels on, a record taken with
// other settings too: volts a code vpc and offsets off, the settings' of now,
// without the offset under a coupling's display transform.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-163
func divisions(off, vpc [2]float64, cpl [2]int) (on1, on2 wire.Divisions) {
	for ch := range cpl {
		if cpl[ch] != 0 {
			off[ch] = 0
		}
	}
	return wire.Divisions{OffV: off[0], Vpc: vpc[0]}, wire.Divisions{OffV: off[1], Vpc: vpc[1]}
}

// heldColumns is the ranges of a windowed reply's columns whose sample no
// capture covered; nil when f has none.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-163
func heldColumns(b *wire.ReplyBuf, f *sample.Frame, cols int, posFrac float64) [][2]int {
	held := f.Held(0)
	if len(held) < f.Len() || !slices.Contains(held[:f.Len()], true) {
		return nil
	}
	marks := make([]uint8, f.Len())
	for i := range marks {
		if held[i] {
			marks[i] = 1
		}
	}
	at := make([]bool, cols)
	for x, v := range shape.Window(marks, f.Len(), f.WinPoints, f.TriggerAt, false, cols, posFrac) {
		at[x] = v > 0
	}
	b.Held = shape.HeldRangesInto(b.Held, at, cols)
	return b.Held
}

// deeper says that f's record is deeper than the screen.
// TRLC-LINKS: REQ-DSO-163
func deeper(f *sample.Frame) bool {
	return f.Depth > 0 || (!f.Flags.Has(sample.Interp) && f.Len() > f.WinPoints)
}

// wholeRecord gives rep f's whole record: codes c, or its lent words, and the
// Q8.8 precision words of a record that has them.
// TRLC-LINKS: REQ-DSO-163
func wholeRecord(rep *wire.FrameReply, f *sample.Frame, b *wire.ReplyBuf, c [2][]uint8, lent [2]wire.LentSamples, cpl [2]int) {
	n := f.Len()
	precision := hasWords(f, n)
	if precision {
		rep.FractionBits = 8
	}
	if lent[0].Len() > 0 {
		rep.Lent = lent
		if precision {
			rep.Lent = [2]wire.LentSamples{lendTrace(f, 0, n, cpl[0]), lendTrace(f, 1, n, cpl[1])}
		}
		return
	}
	for ch := range c {
		b.Codes[ch] = shape.RawInt16Into(b.Codes[ch], c[ch][:n])
		if precision {
			b.Words[ch] = shape.CoupleQ8Into(b.Words[ch], lineWords(f, ch), cpl[ch])
		}
	}
	rep.C1, rep.C2 = b.Codes[0], b.Codes[1]
	if precision {
		rep.Q1, rep.Q2 = b.Words[0], b.Words[1]
	}
}

// channelMeas measures channel ch of f in codes, as measuredCodes gave them, at
// vpc volts a code and offset off under coupling cpl.
// TRLC-LINKS: REQ-DSO-164, REQ-DSO-010
func channelMeas(f *sample.Frame, ch int, codes []uint8, vpc, off float64, cpl int) *measure.Result {
	part := func(sig []uint8, q []uint16) *measure.Result {
		if q == nil && f.Flags.Has(sample.Roll) { // the codes had their gaps' share in the mean taken off
			sig = dsp.CoupleDisplay(sig, cpl)
		}
		m := measure.ComputeAcquisition(sig, q, vpc, off, f.SampleS, cpl, f.Cond.Guard)
		if f.Content == sample.PeakPairs {
			m = m.OfEnvelope(f, ch, sig, vpc, off, f.SampleS, cpl)
		}
		return m
	}
	if f.Traces[ch].Absent() { // the flat line as it is
		return part(codes, nil)
	}
	return measure.OfFrame(f, codes, lineWords(f, ch), part)
}

// measuredCodes are f's codes c and offsets off as they are measured. Lent
// codes are as read: their transform goes into the offset. A precision record
// is measured on its words, which know the coupling.
// TRLC-LINKS: REQ-DSO-164
func measuredCodes(f *sample.Frame, c [2][]uint8, lent [2]wire.LentSamples, off, vpc [2]float64) (codes [2][]uint8, moff [2]float64) {
	for ch := range lent {
		switch {
		case len(lineWords(f, ch)) == f.Len(), lent[ch].Line > 0:
		case lent[ch].Flat:
			c[ch] = grounded[:min(len(c[ch]), len(grounded))]
		default:
			off[ch] -= float64(lent[ch].Shift) * vpc[ch]
		}
	}
	return c, off
}

// nowScales is optional on Scales: a scope whose Config has no Instrument says
// here whether it runs and which settings its readings are of now
// (instrument.State.ScaleGen).
type nowScales interface {
	Now() (running bool, scaleGen uint64)
}

// readsNow reports that f's figures are readings at the settings of now
// (Frame.Reads). It is asked after the scales were read (newJob): a change
// between the two leaves the figures out, and never puts old ones on new scales.
// TRLC-LINKS: REQ-DSO-311
func (s *Scope) readsNow(f *sample.Frame) bool {
	if n, ok := s.cfg.Scales.(nowScales); ok {
		return f.Reads(n.Now())
	}
	reads := true
	s.viewState(func(st *instrument.State) { reads = f.Reads(st.Running, st.ScaleGen) })
	return reads
}

// clipped reports that f's trace i stands at either end of the converter.
// TRLC-LINKS: REQ-DSO-163
func clipped(f *sample.Frame, i int) bool {
	low, high := traceClips(f, i)
	return low || high
}

// traceClips is measure.TraceClips of channel ch; none of a channel the
// frame does not hold.
// TRLC-LINKS: REQ-DSO-164
func traceClips(f *sample.Frame, ch int) (low, high bool) {
	if ch >= len(f.Traces) {
		return false, false
	}
	return measure.TraceClips(&f.Traces[ch], f.Len())
}

// grounded is a stretch of a grounded input's display codes.
var grounded = slices.Repeat([]uint8{128}, 1024)

// longLine is the most samples a channel that is not there is given codes
// for: the frames of a screen, not a whole record.
const longLine = 1 << 16

// withIdle is f with a flat line's codes and words for a channel it has
// nothing of (sample.Trace.Absent), or a flat line's codes alone, as every
// reader here takes two channels alike.
// In a long record of which no copy is made the channel stays absent: the
// record is lent (wire.LentSamples.Line), or a screen of it is sent.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-295
func withIdle(f *sample.Frame, uncopied bool) *sample.Frame {
	n := f.Len()
	if n == 0 || uncopied && n > longLine {
		return f
	}
	words := hasWords(f, n)
	if !slices.ContainsFunc(f.Traces, func(t sample.Trace) bool { return t.Absent() || t.Unread && words && len(t.Precision) != n }) {
		return f
	}
	fc := *f
	fc.Traces = slices.Clone(f.Traces)
	for i := range fc.Traces {
		t := &fc.Traces[i]
		if t.Absent() {
			t.Codes8 = sample.FlatLine(n)
		}
		if t.Unread && words {
			t.Precision = flatWords(n)
		}
	}
	return &fc
}

// flatWords is n precision words of a flat line, not to be written: the ones of
// a screen are kept, as each reply asks for them.
// TRLC-LINKS: REQ-DSO-163
func flatWords(n int) []uint16 {
	if n > longLine {
		return slices.Repeat([]uint16{128 << 8}, n)
	}
	return screenWords()[:n:n]
}

var screenWords = sync.OnceValue(func() []uint16 { return slices.Repeat([]uint16{128 << 8}, longLine) })

// unread marks the channels f has no samples of, whatever stands in for them.
// TRLC-LINKS: REQ-DSO-163
func unread(f *sample.Frame) (none [2]bool) {
	for ch := range min(len(f.Traces), len(none)) {
		none[ch] = f.Traces[ch].Unread
	}
	return none
}

// hasWords reports a record of n samples with precision words for every
// channel it holds: a flat line in the place of one that was not read has none.
// TRLC-LINKS: REQ-DSO-163
func hasWords(f *sample.Frame, n int) bool {
	held := false
	for ch := range 2 {
		if ch < len(f.Traces) && f.Traces[ch].Unread {
			continue
		}
		if held = true; len(lineWords(f, ch)) != n {
			return false
		}
	}
	return held
}

// lineLen is how many samples channel ch has to give: all of them when it is
// not there.
// TRLC-LINKS: REQ-DSO-163
func lineLen(f *sample.Frame, ch int) int {
	if ch < len(f.Traces) && f.Traces[ch].Absent() {
		return f.Len()
	}
	return len(lineCodes(f, ch))
}

// lineCodes are channel ch's codes, or those of the flat line that holds the
// place of one f has no samples of (sample.Frame.Codes8 has none of it): a reply
// carries two channels and marks that one (unread).
// TRLC-LINKS: REQ-DSO-163
func lineCodes(f *sample.Frame, ch int) []uint8 {
	if ch >= len(f.Traces) {
		return nil
	}
	return f.Traces[ch].Codes8
}

// lineWords is lineCodes of the precision words.
// TRLC-LINKS: REQ-DSO-163
func lineWords(f *sample.Frame, ch int) []uint16 {
	if ch >= len(f.Traces) {
		return nil
	}
	return f.Traces[ch].Precision
}

// lendTrace lends the n precision words of channel ch.
// TRLC-LINKS: REQ-DSO-163
func lendTrace(f *sample.Frame, ch, n, mode int) wire.LentSamples {
	if f.Traces[ch].Unread {
		return wire.LentSamples{Line: n, Wide: true}
	}
	return lendWords(lineWords(f, ch), mode)
}

// lendCodes are codes where they lie, under a coupling's display transform.
// TRLC-LINKS: REQ-DSO-163
func lendCodes(codes []uint8, mode int) wire.LentSamples {
	l := wire.LentSamples{Samples: wire.Samples{U8: codes}, Flat: mode == dsp.CoupleGND}
	if mode == dsp.CoupleAC {
		l.Shift = dsp.DCShift(codes)
	}
	return l
}

// lendWords is lendCodes of Q8.8 precision words.
// TRLC-LINKS: REQ-DSO-163
func lendWords(words []uint16, mode int) wire.LentSamples {
	l := wire.LentSamples{Samples: wire.Samples{U16: words}, Flat: mode == dsp.CoupleGND}
	if mode == dsp.CoupleAC {
		l.Shift = shape.Q8Shift(words)
	}
	return l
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

// rawFrame fills dst with the raw shape (?raw=1) of f: the un-windowed,
// un-interpolated, pre-coupling record — what the page's super-resolution
// stacker aligns and drizzles. The channels' codes (or both channels' Q8.8
// precision words) are copied under the fan-out lock (the arrays are reused
// by the next snapshot); the header carries sample_s and the sub-sample
// edge_x. No measurements: the stacker computes its own statistics, and
// skipping the measurement keeps the raw feed cheap next to the display path.
// TRLC-LINKS: REQ-DSO-163
func rawFrame(dst *wire.Frame, f *sample.Frame, off, vpc [2]float64, lend bool) {
	// clamp to the sample slices: Valid > len is an engine-invariant
	// violation, but a serve-path slice panic on one bad frame must never
	// crash the UI (frame-serve fuzz). C2 may be shorter than C1.
	f = withIdle(f, lend)
	n := min(f.Len(), lineLen(f, 0), lineLen(f, 1))
	if n <= 0 {
		dst.FromRecord(wire.FrameReply{Seq: f.Seq, Unchanged: true, EdgeX: -1}, [2][]uint8{}, [2][]uint16{})
		return
	}
	hdr := wire.FrameReply{
		Absent: unread(f),
		Seq:    f.Seq, EdgeX: f.TriggerAt, Ptp: f.SourcePtp, TdivS: f.Snapshot.TdivS, WinCols: min(f.WinPoints, n),
		DisplayedS: f.Snapshot.DisplayedS, Interp: f.Flags.Has(sample.Interp), Norm: f.Snapshot.Norm,
		Trigd: f.Status.Triggered, Coherent: f.Status.Coherent, IsEnv: f.Flags.Has(sample.Envelope), PeakDetect: f.Content == sample.PeakPairs, Ordered: f.Flags.Has(sample.Ordered), CaptureSampleS: captureSampleS(f),
		Degraded: f.Status.Degraded, // a half capture's flag travels with the raw record it describes
		Cols:     n, ColSpanS: float64(n) * f.SampleS, SampleS: f.SampleS,
		EdgeFrac: -1, WinFrac: 1,
		Vpc1: vpc[0], Vpc2: vpc[1], Off1V: off[0], Off2V: off[1],
	}
	hdr.StreamSeq, hdr.WindowNs, hdr.GapNs = f.Stream.Seq, int64(math.Round(f.Stream.WindowS*1e9)), int64(math.Round(f.Stream.GapS*1e9))
	hdr.BandwidthHz, hdr.FilterGuard, hdr.Filter = f.Cond.BandwidthHz, f.Cond.Guard, f.Cond.Filter
	hdr.NoiseGainIdeal, hdr.PassbandHz, hdr.DroopHz = f.Cond.NoiseGain, f.Cond.PassbandHz, f.Cond.DroopHz
	hdr.Decimation, hdr.CaptureDepth, hdr.TriggerKind = uint32(f.AcqDecim), f.Depth, f.TriggerName() //nolint:gosec // G115: AcqDecim holds a fabric's 32-bit decimation word
	hdr.FullRate = f.Content == sample.RawFullRate
	if lend {
		words := hasWords(f, n)
		for ch := range hdr.Lent {
			switch {
			case words:
				hdr.Lent[ch] = lendTrace(f, ch, n, 0)
			case f.Traces[ch].Absent():
				hdr.Lent[ch] = wire.LentSamples{Line: n}
			default:
				hdr.Lent[ch] = lendCodes(lineCodes(f, ch)[:n], 0)
			}
		}
		dst.FromRecord(hdr, [2][]uint8{}, [2][]uint16{})
		return
	}
	dst.FromRecord(hdr, [2][]uint8{lineCodes(f, 0)[:n], lineCodes(f, 1)[:n]}, [2][]uint16{lineWords(f, 0), lineWords(f, 1)})
}
