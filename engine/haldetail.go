// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"context"
	"math"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// A live envelope frame's detail windows (sample.Detail) are stretches of
// the same capture read again at the record's rate, beside the envelope:
//   - the view windows (RoleView(s)): the stretch a surface shows magnified
//     (its zoom), leased per surface (instrument.Model.LeaseView), read as
//     an envelope of its own buckets, or raw where it is short: the screen's
//     envelope spreads its buckets over the whole screen, so a zoom of it
//     showed a bucket's (min, max) as a slope;
//   - the edge windows (Edge, EdgeOpp): the trigger edge and the first edge
//     the other way after it, raw, for rise, fall and over/preshoot, which
//     an envelope cannot hold; read every EdgeDetailEvery under one
//     committed state and carried to the frames between reads (Detail.Read
//     numbers the reads, so statistics count each once). The mean and RMS
//     of the record's samples are read with them (halmoments.go).
// A stopped record held as an envelope has the same windows, read from the
// stored record (halstopped.go).
// A window's Detail.From, To are where it lies among the frame's samples.
// A detail read the board refuses or fails costs the frame nothing.

// edgeWindowSamples is an edge window's acquired samples: 2048 at the
// record's rate (4 us at 2 ns), the least a converter calibration finds its
// rotation in.
const edgeWindowSamples = 2048

// edgeCarry is the last edge windows read, carried to the frames until the
// next read; a commit drops them.
type edgeCarry struct {
	gen       uint64 // the committed generation they were read under
	need      instrument.RecordNeed
	at        time.Time
	has       bool // the edge windows were read (they may have failed)
	edge, opp *sample.Frame
	read      uint64
}

// details reads the detail windows and the moments of frame f (a live
// envelope, read as window w), or drops those carried on a frame of another
// kind. triggered: the frame's trigger is the board's, not a forced one.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021
func (c *HALCycle) details(ctx context.Context, f *sample.Frame, w hal.Window, triggered bool) {
	if f.Content != sample.PeakPairs && !f.Flags.Has(sample.Envelope) {
		c.edges = edgeCarry{read: c.edges.read}
		return
	}
	for s := range instrument.ViewSurfaces {
		v, ok := c.inst.ViewLease(s)
		if s == int(ViewWeb) && c.running {
			// the page takes one frame of several: only that one's stretch is read
			ok = ok && c.inst.ViewAsked(s)
			f.NoView = !ok
		}
		if !ok {
			continue
		}
		c.viewWindow(ctx, f, sample.RoleView(s), v, c.moveOf(f), false)
	}
	if f.Status.Unsettled { // nothing is read of it: the next settled capture is
		c.edges = edgeCarry{read: c.edges.read}
		return
	}
	e := &c.edges
	if e.gen != c.gen || e.need != c.need {
		*e = edgeCarry{gen: c.gen, need: c.need, read: e.read}
	}
	now := time.Now()
	wanted := !c.running || c.inst.MomentsLeased()
	m := &c.moments
	if e.at.IsZero() || !wanted || !m.on {
		m.of, m.early = m.of[:0], 0 // another setting's or record's
	}
	m.on = wanted
	// not with every edge read: a trigger that comes and goes has one a capture
	means := wanted && !now.Before(m.again)
	if m.early == 0 {
		means = wanted && !now.Before(m.next)
	}
	due := e.at.IsZero() || now.Sub(e.at) >= EdgeDetailEvery || means && m.early < 3
	if triggered = triggered && f.TriggerAt >= 0; !triggered {
		e.has, e.edge, e.opp = false, nil, nil
	}
	if due || triggered && !e.has {
		e.at = now
		e.read++
		if means {
			c.readMoments(ctx, f, w, e.read)
		}
	}
	for i := range f.Traces {
		if t := &f.Traces[i]; !t.Unread && t.Ch < len(c.moments.of) {
			t.Moments = c.moments.of[t.Ch]
		}
	}
	if !triggered {
		return
	}
	if due || !e.has {
		at, opp, hasOpp := c.edgesOf(f)
		e.edge = c.rawWindow(ctx, sample.Edge, at)
		e.opp = nil
		if hasOpp {
			e.opp = c.rawWindow(ctx, sample.EdgeOpp, opp)
		}
		e.has = true
	}
	for _, d := range [...]struct {
		r sample.Role
		f *sample.Frame
	}{{sample.Edge, e.edge}, {sample.EdgeOpp, e.opp}} {
		if d.f != nil {
			f.Details = append(f.Details, sample.Detail{Role: d.r, Read: e.read, Frame: d.f})
		}
	}
}

// moveOf is how far frame f's trigger point will be moved or was: as the
// last match's, 0 for a frame with no serial match of its own.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-021
func (c *HALCycle) moveOf(f *sample.Frame) float64 {
	if c.cur.SerialMode == 0 || !f.Status.Triggered || f.Status.Forced {
		return 0
	}
	return c.match.by
}

// screenSamples is the acquired samples across the screen in the
// committed plan (the frame's own when the plan gives none).
// TRLC-LINKS: REQ-DSO-021
func (c *HALCycle) screenSamples(f *sample.Frame) float64 {
	if c.plan.WinSamples > 0 {
		return float64(c.plan.WinSamples)
	}
	if f.CaptureS > 0 && f.SampleS > 0 {
		return float64(f.WinPoints) * f.SampleS / f.StoredS()
	}
	return 0
}

// anchor is where a view window's screen widths count from, in acquired
// samples from the trigger: the trigger on a triggered frame, else the
// screen's middle (the screen centre sits DelayS after the trigger).
// TRLC-LINKS: REQ-DSO-021
func (c *HALCycle) anchor(f *sample.Frame) float64 {
	if f.TriggerAt >= 0 {
		return 0
	}
	return (.5 - c.posFrac()) * c.screenSamples(f)
}

// indexOf is frame f's sample index of the acquired sample o samples from
// the trigger.
// TRLC-LINKS: REQ-DSO-021
func (c *HALCycle) indexOf(f *sample.Frame, o float64) float64 {
	per := 1.0
	if f.CaptureS > 0 && f.SampleS > 0 {
		per = f.StoredS() / f.SampleS
	}
	if f.TriggerAt >= 0 {
		return f.TriggerAt + o*per
	}
	return float64(f.Len())/2 + (o-c.anchor(f))*per
}

// viewWindow reads surface role's view window v of frame f's capture. The
// window counts from the trigger as the picture shows it: by acquired
// samples from where the board fired (matchMove; a live frame, read before
// it is placed, is taken to move as the last one did), which are already in
// f's trigger point when it is placed.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021
func (c *HALCycle) viewWindow(ctx context.Context, f *sample.Frame, role sample.Role, v instrument.ViewWindow, by float64, placed bool) {
	screen := c.screenSamples(f)
	if !(screen > 0) {
		return
	}
	buckets := ViewBuckets(v.A, v.B, v.Cols, uint32(max(f.WinPoints/2, 0))) //nolint:gosec // G115: a screen's buckets
	if buckets == 0 {
		return // the screen's envelope resolves the stretch already
	}
	if f.TriggerAt < 0 {
		by = 0
	}
	from := math.Floor(c.anchor(f) + by + v.A*screen)
	span := math.Ceil((v.B - v.A) * screen)
	w := hal.Window{Role: role, StartSample: int64(from), Span: int64(span), Points: int(buckets), Want: sample.PeakPairs}
	if span <= 2*float64(buckets) {
		w.Points, w.Want = 0, c.wordContent()
	}
	g, err := (*sample.Frame)(nil), error(nil)
	if fast, ok := viewFabric(w); ok {
		if g, err = c.read(ctx, fast); err == nil {
			w, from, span = fast, float64(fast.StartSample), float64(fast.Span)
		}
	}
	if g == nil || err != nil { // or past the record's end by a bucket
		g, err = c.read(ctx, w)
	}
	if err != nil || g.Len() < 2 {
		return
	}
	shown := from // from the frame's trigger point
	if placed {
		shown -= by
	}
	f.Details = append(f.Details, sample.Detail{Role: role, From: c.indexOf(f, shown), To: c.indexOf(f, shown+span), Frame: g})
}

// viewWhole is the acquired samples a view's bucket is a multiple of, for a
// fabric to reduce it: an even number of words of one or two samples.
const viewWhole = 4

// viewFabric is view window w with buckets of whole words, a little finer and
// up to two buckets longer, which a board whose fabric reduces a record reads
// from it reduced. (With any other bucket the SDS1000 read every sample of the
// stretch, ten times as much, and reduced it on its processor.) ok is false for
// raw samples and for buckets so short that all are soon read.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021
func viewFabric(w hal.Window) (fast hal.Window, ok bool) {
	if w.Points <= 0 {
		return w, false
	}
	per := w.Span / int64(w.Points)
	if per < 2*viewWhole {
		return w, false
	}
	per -= per % viewWhole
	start := w.StartSample - ((w.StartSample%viewWhole)+viewWhole)%viewWhole
	n := (w.StartSample + w.Span - start + per - 1) / per
	n += n & 1 // the reducer takes buckets in pairs
	w.StartSample, w.Span, w.Points = start, n*per, int(n)
	return w, true
}

// rawWindow is an edge window of the capture, raw, centred o acquired
// samples from the trigger; nil when the board does not read it.
// TRLC-LINKS: REQ-DSO-021
func (c *HALCycle) rawWindow(ctx context.Context, role sample.Role, o float64) *sample.Frame {
	start := math.Floor(o) - edgeWindowSamples/2
	w := hal.Window{Role: role, StartSample: int64(start), Span: edgeWindowSamples, Want: c.rawContent()}
	g, err := c.read(ctx, w)
	if err != nil || g.Len() < 2 {
		return nil
	}
	return g
}

// rawContent is the raw content the committed plan's records hold.
// TRLC-LINKS: REQ-DSO-021
func (c *HALCycle) rawContent() sample.Content {
	if c.plan.AcqDecim > 1 {
		return sample.RawDecimated
	}
	return sample.RawFullRate
}

// wordContent is the content of the committed plan's record read word for
// word: raw samples, or the pairs a board that reads its picture reduced
// recorded in peak detect.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-1003
func (c *HALCycle) wordContent() sample.Content {
	if raw := c.rawContent(); !c.reduces() || c.plan.Content == 0 || c.plan.Content.Has(raw) {
		return raw
	}
	return sample.PeakPairs
}

// edgesOf is where frame f's edge windows go, in acquired samples from the
// trigger: the trigger edge, and the first edge after it where the trigger
// channel comes back from the level the edge went to (hasOpp false: its
// envelope shows none). A serial, pulse, slope or video trigger points at
// no edge of the trigger's own direction (a UART match ends in its stop
// bit): the edge windows go to the edge nearest it, either way.
// TRLC-LINKS: REQ-DSO-021
func (c *HALCycle) edgesOf(f *sample.Frame) (at, opp float64, hasOpp bool) {
	spec := c.cur.TriggerSpec()
	if len(spec.Stages) == 0 {
		return 0, 0, false
	}
	st := spec.Stages[0]
	var t *sample.Trace
	for i := range f.Traces {
		if f.Traces[i].Ch == st.Source.Index {
			t = &f.Traces[i]
		}
	}
	if t == nil || t.Valid < 4 {
		return 0, 0, false
	}
	pairs := make([]uint8, t.Valid&^1)
	for k := range pairs {
		pairs[k] = t.Format.Code8(t.Word(k))
	}
	per := 1.0 // acquired samples a frame value
	if f.CaptureS > 0 && f.SampleS > 0 {
		per = f.SampleS / f.StoredS()
	}
	offset := func(b int) float64 { return (float64(2*b) + 1 - f.TriggerAt) * per } // bucket b's middle
	trig, rising := int(f.TriggerAt)/2, st.Levels.Slope != hal.Falling
	if c.cur.SerialMode != 0 || c.cur.Trigger.Type != instrument.TrigEdge {
		if b, r := NearestEdgeBucket(pairs, trig); b >= 0 {
			at, trig, rising = offset(b), b, r
		}
	}
	if b := OppositeEdgeBucket(pairs, trig, rising); b >= 0 {
		return at, offset(b), true
	}
	return at, 0, false
}
