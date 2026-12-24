// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"slices"
	"time"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The Measure workspace of the touch layout: the table, the history of its
// rows, what the chosen one measures on the trace, and the samples that all of
// it stands on.

// ---- the samples ----

// A board that reads its live picture reduced (hal.RawAccess.WholeMost) gives
// the two extremes of each bucket of a long record. The extremes of the record
// and the times over many periods are in them. What is a sum over the samples
// or a share of them, or the time of one edge, is not: a narrow pulse is as
// wide there as its bucket.

// The ids of measurements (measParams) that are asked for by name.
const (
	measFreq   = "freq"
	measPeriod = "period"
	measDuty   = "duty"
	measRise   = "rise"
	measFall   = "fall"
	measPwid   = "pwid"
	measNwid   = "nwid"
	measAmpl   = "ampl"
	measBase   = "base"
	measMean   = "mean"
	measPrsh   = "prsh"
)

// hdOfSamples are the measurements that need the record's samples.
var hdOfSamples = func() (o [32]bool) {
	for _, id := range []string{
		measMean, "rms", "acrms", measAmpl, "top", measBase, measDuty, measPwid, measNwid, measRise, measFall, "ovsh", measPrsh,
	} {
		o[measIndex(id)] = true
	}
	return o
}()

// hdReduced reports that f holds no samples but the extremes of its buckets.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-414
func hdReduced(f *sample.Frame) bool { return f != nil && f.Content == sample.PeakPairs }

// measureLeaser is an engine that can be asked for the samples of a live
// record in place of a reduced picture.
type measureLeaser interface{ LeaseMeasure(d time.Duration) }

// How long the samples are asked for, and when again.
const (
	hdLeaseFor   = 3 * time.Second
	hdLeaseAgain = time.Second
)

// leaseMeasure asks for the samples while a reading that needs them is on the
// screen, and gives them back when none is.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-414
func (h *HD) leaseMeasure(now time.Time) {
	e, ok := h.c.eng.(measureLeaser)
	if !ok {
		return
	}
	switch need := h.samples.Load(); {
	case need && (h.leased.IsZero() || now.Sub(h.leased) >= hdLeaseAgain):
		e.LeaseMeasure(hdLeaseFor)
		h.leased = now
	case !need && !h.leased.IsZero():
		e.LeaseMeasure(0)
		h.leased = time.Time{}
	}
}

// ---- the table ----

// hdBar is the history of one measurement.
type hdBar struct {
	it measItem
	v  [touchui.HistoryBars]float64
	n  int
}

// measure fills the table: the readings are the dock's own, the statistics
// OnFrame's.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) measure(a *anaState) {
	t := &h.v.Measure
	h.history(a)
	t.Captures = uint64(max(a.statN, 0))
	for i, it := range h.s.meas {
		if it.ch >= h.s.nch {
			continue
		}
		p := measParams[it.param]
		r := touchui.MeasureRow{ID: hdMeasIDs[it.ch][it.param], Name: hdMeasName(it.param), Colour: hdChanTokens[it.ch], Now: h.reading(it.ch, it.param)}
		vals, why := [4]float64{}, "no captures yet"
		if st := a.stats[it]; st != nil && st.N() > 0 {
			vals, why = [4]float64{st.Mean(), st.Min(), st.Max(), st.Sdev()}, ""
		}
		if off := a.statOff[it]; off.n > 0 { // one of them was a bound: the rest say nothing of the signal
			vals, why = [4]float64{}, choose(off.why == measure.WhyClipped, hdClippedWhy, hdCoarseWhy)
		}
		for k, grid := 0, readGridOf(h.s, it.ch); k < len(vals); k++ {
			vals[k] = grid.settle(it.param, vals[k])
		}
		for k, dst := range [4]*touchui.Value{&r.Mean, &r.Minimum, &r.Maximum, &r.Spread} {
			*dst = h.analysed(join(r.ID, hdStatIDs[k]), vals[k], p.unit, r.Now.Digits, why)
		}
		for k, q := range h.places(it.ch) {
			if q == it.param {
				r.Place = k + 1
			}
		}
		h.u.cache.bars[i].scaled(&r.Bars)
		t.Rows = append(t.Rows, r)
		if r.ID == h.u.Measure {
			t.Chosen = len(t.Rows)
		}
	}
	if t.Chosen > 0 { // a row that came later has fewer than the others
		if st := a.stats[h.s.meas[t.Chosen-1]]; st != nil {
			t.Captures = min(t.Captures, uint64(max(st.N(), 0)))
		}
	}
	t.First = min(h.u.First[touchui.Measure], len(t.Rows))
	remove := touchui.Control{Row: hdRemoveMeas, Kind: touchui.Remove, Label: "Remove"}
	reset := touchui.Control{Row: "meas.stats", Kind: touchui.Action, Label: "Reset statistics"}
	if len(t.Rows) == 0 {
		remove.Off, reset.Off = hdNoMeas, hdNoMeas
	} else {
		t.Chosen = max(t.Chosen, 1)
		h.u.samples = true // the statistics are of samples, or of nothing
	}
	t.Actions = append(t.Actions, remove, reset, touchui.Control{Row: hdAddMeas, Kind: touchui.Action, Label: "Add"})
	h.measureMarks()
}

// hdNoMeas is why an empty table has nothing to remove.
const hdNoMeas = "No measurement is chosen"

// hdAddMeas is the key that opens the readings of the selected channel.
const hdAddMeas = "hd.add"

// history adds a new record's readings to the bars. They begin again with the
// statistics.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-416
func (h *hdFill) history(a *anaState) {
	c := &h.u.cache
	for i, it := range h.s.meas {
		if i >= len(c.bars) {
			c.bars = append(c.bars, hdBar{it: it})
		}
		if c.bars[i].it != it {
			old := slices.IndexFunc(c.bars, func(b hdBar) bool { return b.it == it })
			if old >= 0 {
				c.bars[i], c.bars[old] = c.bars[old], c.bars[i]
			} else {
				c.bars = slices.Insert(c.bars, i, hdBar{it: it})
			}
		}
	}
	c.bars = c.bars[:len(h.s.meas)]
	if a.statN < c.barsN {
		for i := range c.bars {
			c.bars[i].n = 0
		}
	}
	c.barsN = a.statN
	if h.key == (frameKey{}) || h.key == c.barsKey {
		return
	}
	c.barsKey = h.key
	for i := range c.bars {
		b := &c.bars[i]
		if b.it.ch >= h.s.nch {
			continue
		}
		if x := h.reading(b.it.ch, b.it.param); x.Why == "" {
			copy(b.v[:], b.v[1:])
			b.v[len(b.v)-1] = x.V
			b.n = min(b.n+1, len(b.v))
		}
	}
}

// scaled writes the bars from the least to the greatest of them as 0.1 to 1,
// the newest last; 0 is no reading.
// TRLC-LINKS: REQ-DSO-403
func (b *hdBar) scaled(out *[touchui.HistoryBars]float32) {
	l := b.v[len(b.v)-b.n:]
	if len(l) == 0 {
		return
	}
	lo, hi := slices.Min(l), slices.Max(l)
	for i, x := range l {
		y := .55
		if hi > lo {
			y = .1 + .9*(x-lo)/(hi-lo)
		}
		out[len(out)-b.n+i] = float32(y)
	}
}

// ---- on the trace ----

// hdPlace2 is a place on the trace: a sample, and a level in codes.
type hdPlace2 struct{ at, code float64 }

// hdEdgeKey is what the marks of the chosen measurement depend on.
type hdEdgeKey struct {
	ch   hdChanKey
	p    int
	base float64
	top  float64
}

// hdEdges are the places the chosen measurement is taken between.
type hdEdges struct {
	made, ok bool
	key      hdEdgeKey
	a, b     hdPlace2
}

// The levels a rise and a fall are timed between, and a width at.
const (
	hdLowPart, hdHighPart, hdMiddlePart = .1, .9, .5
)

// measureMarks shows what the chosen row measures: the two places a time is
// taken between, or the levels. A mark says the row's own value.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-414
func (h *hdFill) measureMarks() {
	v := h.v
	if v.Measure.Chosen == 0 || h.f == nil {
		return
	}
	r := &v.Measure.Rows[v.Measure.Chosen-1]
	it := measItem{}
	for _, x := range h.s.meas {
		if x.ch < h.s.nch && hdMeasIDs[x.ch][x.param] == r.ID {
			it = x
		}
	}
	d := h.channel(it.ch)
	if r.Now.Why != "" || h.v.Run.Stale {
		return
	}
	vals := func(id string) float64 { return d.vals[measIndex(id)] }
	line := func(text string, val float64) {
		y := h.level(it.ch, val)
		v.Marks = append(v.Marks, touchui.Mark{
			Text: text, Axis: touchui.LevelAxis, From: [2]float64{v.Window[0], y}, To: [2]float64{v.Window[1], y}, Colour: r.Colour,
			Value: r.Now,
		})
	}
	switch id := measParams[it.param].id; id {
	case "pkpk":
		line("Maximum", vals("max"))
		line("Minimum", vals("min"))
	case measAmpl:
		line("Top", vals("top"))
		line("Base", vals(measBase))
	case "max", "min", "top", measBase, measMean, "rms":
		line(r.Name, r.Now.V)
	case measRise, measFall, measPeriod, measFreq, measDuty, measPwid, measNwid:
		e := h.edges(d, it.ch, id, vals(measBase), vals("top"))
		if !e.ok {
			return
		}
		y := func(p hdPlace2) float64 { return h.codeLevel(it.ch, p.code) }
		v.Marks = append(v.Marks, touchui.Mark{
			Text: r.Name, Value: r.Now, From: [2]float64{h.part(e.a.at), y(e.a)}, To: [2]float64{h.part(e.b.at), y(e.b)}, Colour: r.Colour,
		})
	}
}

// codeLevel is where code c of channel ch is drawn, in divisions.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) codeLevel(ch int, c float64) float64 {
	s := h.s
	y := (c - sample.Mid8) * float64(max(s.vert[ch].zoom, 1)) / frameCodesPerDiv(h.f, s, ch)
	if s.hasInv && s.inv[ch] {
		return -y
	}
	return y
}

// edges finds the places of time measurement id nearest the trigger, once a
// record.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-414, REQ-DSO-416
func (h *hdFill) edges(d *hdChan, ch int, id string, base, top float64) *hdEdges {
	e := &h.u.cache.edges
	k := hdEdgeKey{ch: d.key, p: measIndex(id), base: base, top: top}
	if e.made && e.key == k && k.ch.frame != (frameKey{}) {
		return e
	}
	*e = hdEdges{made: true, key: k}
	if !(top > base) || hdReduced(h.f) {
		return e
	}
	x, shift, ok := h.crossings(ch, base, top)
	if !ok {
		return e
	}
	near := int(clampF(h.edge(), 0, float64(len(x.sig)-1)))
	var a, b hdPlace2
	switch id {
	case measRise, measFall:
		a, b, ok = x.edge(near, id == measRise)
	case measNwid:
		a, b, ok = x.width(near, false)
	case measPwid, measDuty:
		a, b, ok = x.width(near, true)
	default:
		a, b, ok = x.period(near)
	}
	a.code, b.code = a.code+float64(shift), b.code+float64(shift)
	e.a, e.b, e.ok = a, b, ok
	return e
}

// crossings are channel ch's samples with the levels its edges are timed at,
// for a base and a top in volts, and how far its codes are shifted by AC
// coupling. ok false: it has no edges.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-414
func (h *hdFill) crossings(ch int, base, top float64) (x hdCrossings, shift int, ok bool) {
	if !(top > base) || len(h.f.Codes8(ch)) < h.g.valid {
		return x, 0, false
	}
	sig := h.f.Codes8(ch)[:h.g.valid]
	if h.s.cpl[ch] == dsp.CoupleGND {
		return x, 0, false
	}
	// the levels in codes, from volts: the drawn line through the ground
	if h.s.cpl[ch] == dsp.CoupleAC {
		shift = dsp.DCShift(sig)
	}
	inverted := h.s.hasInv && h.s.inv[ch]
	code := func(val float64) float64 {
		y := h.level(ch, val)
		if inverted {
			y = -y
		}
		return y*frameCodesPerDiv(h.f, h.s, ch)/float64(max(h.s.vert[ch].zoom, 1)) + sample.Mid8 - float64(shift)
	}
	lo, hi := code(base), code(top)
	at := func(part float64) float64 { return lo + part*(hi-lo) }
	x = hdCrossings{sig: sig, up: hi > lo, low: at(hdLowPart), mid: at(hdMiddlePart), high: at(hdHighPart)}
	return x, shift, true
}

// hdCrossings finds where a channel passes the three levels an edge is timed
// at. up: more volts are more codes.
type hdCrossings struct {
	sig            []uint8
	up             bool
	low, mid, high float64
}

// above reports sample i past level l, in the sense of the volts.
// TRLC-LINKS: REQ-DSO-414
func (x *hdCrossings) above(i int, l float64) bool { return (float64(x.sig[i]) > l) == x.up }

// cross is where the trace passes level l between samples i-1 and i.
// TRLC-LINKS: REQ-DSO-414
func (x *hdCrossings) cross(i int, l float64) hdPlace2 {
	a, b := float64(x.sig[i-1]), float64(x.sig[i])
	if a == b {
		return hdPlace2{float64(i), l}
	}
	return hdPlace2{float64(i-1) + clampF((l-a)/(b-a), 0, 1), l}
}

// next is the first edge from sample i on: where it passes the first level (a),
// the middle and the last. An edge goes from beyond one level to beyond the
// other; noise at one of them is none.
// TRLC-LINKS: REQ-DSO-414
func (x *hdCrossings) next(i int, rising bool) (a, mid, b hdPlace2, end int, ok bool) {
	from, to := x.low, x.high
	if !rising {
		from, to = to, from
	}
	was := func(k int, l float64) bool { return x.above(k, l) != rising }
	left := -1 // the last sample still before the first level
	for i = max(i, 0); i < len(x.sig); i++ {
		if was(i, from) {
			left = i
			continue
		}
		if left < 0 || was(i, to) {
			continue
		}
		a, b = x.cross(left+1, from), x.cross(i, to)
		mid = a
		for k := left + 1; k <= i; k++ {
			if !was(k, x.mid) {
				mid = x.cross(k, x.mid)
				break
			}
		}
		return a, mid, b, i, true
	}
	return a, mid, b, len(x.sig), false
}

// hdLookBack is how many samples before the trigger the first edge is looked
// for at the most.
const hdLookBack = 200_000

// from is where the search for a measurement that ends about sample near begins:
// so that the one found is the first at the trigger or after it, or the last
// before it.
// TRLC-LINKS: REQ-DSO-414
func (x *hdCrossings) from(near int, find func(i int) (hdPlace2, hdPlace2, int, bool)) (a, b hdPlace2, ok bool) {
	for i := max(0, near-hdLookBack); ; {
		p, q, end, found := find(i)
		if !found {
			return a, b, ok
		}
		a, b, ok = p, q, true
		if q.at >= float64(near) {
			return a, b, ok
		}
		i = end
	}
}

// edge is the edge nearest the trigger, between 10 and 90 %.
// TRLC-LINKS: REQ-DSO-414
func (x *hdCrossings) edge(near int, rising bool) (a, b hdPlace2, ok bool) {
	return x.from(near, func(i int) (hdPlace2, hdPlace2, int, bool) {
		p, _, q, end, ok := x.next(i, rising)
		return p, q, end, ok
	})
}

// width is the pulse nearest the trigger, at half its height.
// TRLC-LINKS: REQ-DSO-414
func (x *hdCrossings) width(near int, high bool) (a, b hdPlace2, ok bool) {
	return x.from(near, func(i int) (hdPlace2, hdPlace2, int, bool) {
		_, p, _, end, ok := x.next(i, high)
		if !ok {
			return p, p, end, false
		}
		_, q, _, _, ok := x.next(end, !high)
		return p, q, end, ok
	})
}

// period is the period nearest the trigger, from rise to rise at half height.
// TRLC-LINKS: REQ-DSO-414
func (x *hdCrossings) period(near int) (a, b hdPlace2, ok bool) {
	return x.from(near, func(i int) (hdPlace2, hdPlace2, int, bool) {
		_, p, _, end, ok := x.next(i, true)
		if !ok {
			return p, p, end, false
		}
		_, q, _, _, ok := x.next(end, true)
		return p, q, end, ok
	})
}
