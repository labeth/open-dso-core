// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"strings"
	"sync"
	"time"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The touch layout's values. A reading is made in one place, reading, from a
// measurement that is taken once a record (hdChan) with the panel's own
// measureCh; dock, table and drawer are given that same value. A setting is
// made in one place, setting, from its row.

// The ids of settings the view names itself; they are the rows' own.
const (
	hdRowTdiv    = "time.tdiv"
	hdRowTrigPos = "time.trig_pos"
	hdRowZoom    = "time.zoom"
	hdRowZoomPos = "time.zoom_pos"
	hdRowLevel   = "trig.level"
	hdRowPulseAt = "trig.pulse_level"
	hdRowTol     = "cmp.mask_tol"
	hdRowType    = "trig.type"
	hdRowProto   = "bus.protocol"
	hdRowLayer   = "bus.layer"
	hdRowMath    = "cmp.math"
	hdRowMask    = "cmp.mask"
	hdRowCursors = "curs.mode"
	hdRowView    = "view.view"
	hdRowBuild   = "cmp.build_mask"
	hdRowHoldoff = "trig.holdoff"
	rowCursA     = "curs.a"
	rowCursB     = "curs.b"
	rowI2CAddr   = "bus.i2c_address"
	rowLayerAddr = "bus.layer_address"
)

// How many significant digits a value is given with. The place that shows it
// rounds to them, or to fewer when it is small.
const (
	hdDigits     = 4
	hdDigitsFreq = 5
	hdDigitsSet  = 3
	// A count is given whole: a failure among many tests must be seen.
	hdDigitsCount = 9
)

// Why a value is not there, in the words of the screen.
const (
	hdNoRecord    = "no record"
	hdOff         = "channel off"
	hdNoSignal    = "no signal"
	hdNotPeriodic = "not periodic"
	hdClippedWhy  = "clipped"
	hdAwayWhy     = "off screen"
	hdCoarseWhy   = "too few samples"
	hdOverview    = "no full record"
	hdTooFast     = "needs a faster time/div"
	hdNotInRecord = "not in this record"
)

// Units and marks several values share.
const (
	hdUnitV   = "V"
	hdUnitS   = "s"
	hdUnitHz  = "Hz"
	hdUnitDBV = "dBV"
	hdUnitDB  = "dB"
	hdMinus   = "−"
	hdTimes   = "×"
)

// hdMeasName is measurement p's name in the touch layout's words: the sheets'
// but for those that say too little.
// TRLC-LINKS: REQ-DSO-403
func hdMeasName(p int) string {
	switch l := measParams[p].label; l {
	case "Rise", "Fall":
		return l + " time"
	case "-Width":
		return "−Width"
	default:
		return l
	}
}

// The ids and tokens of the channels, made once.
var (
	hdChanTokens  = [maxChans]string{"c1", "c2", "c3", "c4"}
	hdChanDrawers = [maxChans]string{"ch1", "ch2", "ch3", "ch4"}
	hdReadDrawers = [maxChans]string{"readings.1", "readings.2", "readings.3", "readings.4"}
	hdVdivIDs     = [maxChans]string{"ch1.vdiv", "ch2.vdiv", "ch3.vdiv", "ch4.vdiv"}
	hdOffsetIDs   = [maxChans]string{"ch1.offset", "ch2.offset", "ch3.offset", "ch4.offset"}
	hdCouplingIDs = [maxChans]string{"ch1.coupling", "ch2.coupling", "ch3.coupling", "ch4.coupling"}
	hdBadges      = [maxChans]string{"1", "2", "3", "4"}
	hdMeasIDs     = func() (o [maxChans][]string) {
		for ch := range o {
			for _, p := range measParams {
				o[ch] = append(o[ch], "meas."+hdBadges[ch]+"."+p.id)
			}
		}
		return o
	}()
)

// hdStatIDs are the ids of a measurement's statistics, after the reading's.
var hdStatIDs = [4]string{".mean", ".min", ".max", ".deviation"}

// hdPeriodic reports whether measurement p needs a repeating signal.
// TRLC-LINKS: REQ-DSO-403
func hdPeriodic(p int) bool {
	switch measParams[p].label {
	case "Frequency", "Period", "Duty":
		return true
	}
	return false
}

// hdOnCrossings reports whether measurement p stands on the edges' crossings
// alone, which clipping leaves; a clipped record cannot give the others.
// TRLC-LINKS: REQ-DSO-403
func hdOnCrossings(p int) bool {
	return hdPeriodic(p) || strings.HasSuffix(measParams[p].label, "Width")
}

// hdChanKey is all that a channel's figures depend on besides its record.
type hdChanKey struct {
	frame                 frameKey
	src                   *sample.Frame
	vdiv, probe, off, cpd float64
	zoom, cpl             int
	inv, fe               bool
}

// hdChan is what the touch layout takes from one channel's record, once a
// record: the measurements, the miniature, the use of the converter's range.
type hdChan struct {
	key     hdChanKey
	made    bool
	ok      bool // the record holds this channel
	flat    bool // too small for timing: no signal
	aliased bool // an envelope whose columns span the swing
	env     bool // an envelope: the edges' shape is not in it
	partial bool // a display envelope: no record to measure
	pairs   bool // the extremes of the record's buckets: hdOfSamples are not in them
	clipped bool
	away    int     // clipped with all of it: +1 above the screen, -1 below
	coarse  [2]bool // the rise, the fall: too few samples lie on the edge to time it
	used    float64
	period  float64 // seconds, 0 unknown
	vals    [32]float64
	strip   touchui.Strip
}

// channel gives channel ch's figures of the record that is drawn.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-416
func (h *hdFill) channel(ch int) *hdChan {
	d := &h.u.cache.chans[ch]
	if h.f == nil {
		*d = hdChan{}
		return d
	}
	s := h.s
	k := hdChanKey{
		frame: keyOf(h.f), src: h.f, vdiv: s.vert[ch].vdiv, probe: s.probe[ch], off: s.offV[ch], cpd: frameCodesPerDiv(h.f, s, ch),
		zoom: s.vert[ch].zoom, cpl: s.cpl[ch], inv: s.hasInv && s.inv[ch], fe: s.fe,
	}
	if d.made && k.frame != (frameKey{}) && d.key == k {
		return d
	}
	h.measureChannel(d, ch)
	d.key, d.made = k, true
	return d
}

// measureChannel fills d from the record.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-404
func (h *hdFill) measureChannel(d *hdChan, ch int) {
	f, s := h.f, h.s
	*d = hdChan{}
	for p := range d.vals {
		d.vals[p] = math.NaN()
	}
	valid := h.g.valid
	if valid <= 0 || len(f.Codes8(ch)) < valid {
		return
	}
	d.ok = true
	sig := f.Codes8(ch)[:valid]
	d.used, d.clipped, d.away = hdRange(&f.Traces[ch], sig)
	if s.hasInv && s.inv[ch] {
		d.away = -d.away
	}
	h.miniature(d, ch, sig)
	if f.Flags.Has(sample.Envelope) { // as OnFrame: nothing is measured on it
		d.partial = true
		return
	}
	defer h.asTaken(ch)()
	m := measureCh(&h.u.cache.couple, f, s, ch)
	if m == nil {
		return
	}
	for p := range measParams {
		d.vals[p] = measValue(m, p)
	}
	d.pairs, d.coarse = hdReduced(f), [2]bool{m.RiseCoarse, m.FallCoarse}
	d.aliased, d.env = m.EnvAliased, m.EnvTiming && !m.EdgeShape
	d.flat = m.Vpp < hdFlatCodes*voltsPerCodeIn(f, s, ch)
	if m.HasTiming && m.Freq > 0 {
		d.period = 1 / m.Freq
	}
	d.strip.Outline = d.aliased || d.period > 0 && float64(valid)*f.SampleS/touchui.StripCols > d.period/2
}

// hdFlatCodes is the swing below which package measure looks for no timing
// (its minAmplCodes): such a record has no signal.
const hdFlatCodes = 8

// hdRange is the share of the converter's range a channel's samples take,
// whether more than one in 200 stands at its end, and at which when all of them
// do. The ends are the trace's own; a trace that states none has those package
// measure knows.
// TRLC-LINKS: REQ-DSO-403
func hdRange(t *sample.Trace, sig []uint8) (used float64, clipped bool, away int) {
	mn, mx := dsp.MinMax8(sig)
	lo, hi := 0, 255
	if fm := t.Format; fm.Bits != 0 && fm.Max > fm.Min {
		lo, hi = int(fm.Code8(fm.Min)), int(fm.Code8(fm.Max))
	}
	if hi <= lo {
		return 0, false, 0
	}
	used = min(float64(int(mx)-int(mn))/float64(hi-lo), 1)
	if !measure.ClippedIn(sig, t.Format) {
		return used, false, 0
	}
	const noise = 2 // codes about the end, as package measure takes it
	switch mid := (lo + hi) / 2; {
	case mx-mn > noise:
	case int(mn) > mid:
		away = 1
	default:
		away = -1
	}
	return used, true, away
}

// miniature is the whole record of channel ch in the strip's columns, in
// divisions as the trace is drawn: coupled, magnified and inverted.
// TRLC-LINKS: REQ-DSO-404
func (h *hdFill) miniature(d *hdChan, ch int, sig []uint8) {
	f, s := h.f, h.s
	d.strip.On, d.strip.Ch = true, ch
	lows, highs := sig, sig
	if a, b := f.Traces[ch].Min8, f.Traces[ch].Max8; f.Flags.Has(sample.Envelope) && len(a) > 0 && len(b) == len(a) {
		lows, highs = a, b
	}
	shift, gnd := 0, s.cpl[ch] == dsp.CoupleGND
	if s.cpl[ch] == dsp.CoupleAC {
		shift = dsp.DCShift(sig)
	}
	z := float64(max(s.vert[ch].zoom, 1)) / frameCodesPerDiv(f, s, ch)
	div := func(c uint8) float64 {
		if gnd {
			return 0
		}
		return (float64(min(max(int(c)+shift, 0), 255)) - sample.Mid8) * z
	}
	n := len(lows)
	for x := range touchui.StripCols {
		a := min(x*n/touchui.StripCols, n-1)
		b := min(max((x+1)*n/touchui.StripCols, a+1), n)
		mn, _ := dsp.MinMax8(lows[a:b])
		_, mx := dsp.MinMax8(highs[a:b])
		lo, hi := div(mn), div(mx)
		if s.hasInv && s.inv[ch] {
			lo, hi = -hi, -lo
		}
		d.strip.Low[x], d.strip.High[x] = float32(lo), float32(hi)
	}
}

// The two measurements that time one edge.
var mRise, mFall = measIndex(measRise), measIndex(measFall)

// hdCoarse reports whether measurement p is one of the edges' times that too few
// samples tell: it would be the sample interval, not the signal's.
// TRLC-LINKS: REQ-DSO-403
func hdCoarse(coarse [2]bool, p int) bool {
	return coarse[0] && p == mRise || coarse[1] && p == mFall
}

// whyNot is why channel ch has no measurement p now, "" when it has one.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) whyNot(d *hdChan, ch, p int) string {
	switch {
	case !h.s.chDisp[ch]:
		return hdOff
	case h.f == nil || !d.ok:
		return hdNoRecord
	case d.partial, d.pairs && hdOfSamples[p]:
		return hdOverview
	case d.away != 0:
		return hdAwayWhy
	case d.clipped && !hdOnCrossings(p):
		return hdClippedWhy
	case hdCoarse(d.coarse, p):
		return hdCoarseWhy
	case !math.IsNaN(d.vals[p]) && !math.IsInf(d.vals[p], 0):
		return ""
	case d.flat:
		return hdNoSignal
	case d.aliased || d.env:
		return hdTooFast
	case d.pairs: // its samples may tell
		return hdOverview
	case hdPeriodic(p):
		return hdNotPeriodic
	}
	return hdNotInRecord
}

// reading is measurement p of channel ch, THE value of it: every place that
// shows it is given this one.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) reading(ch, p int) touchui.Value {
	d := h.channel(ch)
	if hdOfSamples[p] && h.s.chDisp[ch] {
		h.u.samples = true
	}
	digits := hdDigits
	if p == mFreq {
		digits = hdDigitsFreq
	}
	val, why := readGridOf(h.s, ch).settle(p, d.vals[p]), h.whyNot(d, ch, p)
	if (p == mRise || p == mFall) && (why == "" || why == hdCoarseWhy) { // the edge in the zoom's window is the one that is looked at
		if e := h.zoomedEdge(ch); e != nil && e.rising == (p == mRise) {
			val, why = (e.at[1]-e.at[0])*h.g.sampleS, choose(measure.EdgeResolved(e.at[0], e.at[1]), "", hdCoarseWhy)
		}
	}
	return h.measured(hdMeasIDs[ch][p], val, measParams[p].unit, digits, why)
}

// measured makes a reading of the record that is drawn. Without a number (why)
// it holds none, neither 0 nor the last. It is old when the traces are.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) measured(id string, val float64, unit string, digits int, why string) touchui.Value {
	if why == "" && (math.IsNaN(val) || math.IsInf(val, 0)) {
		why = hdNotInRecord
	}
	if why != "" {
		val = math.NaN()
	}
	return touchui.Value{ID: id, V: val, Unit: unit, Digits: digits, Seq: h.v.Seq, Why: why, Stale: h.v.Run.Stale}
}

// analysed is measured for a figure of OnFrame's analysis (a decode, a
// spectrum, statistics): it belongs to the record analysed last. The next
// record may be drawn before its analysis, or be one that no bus can be read
// from while its samples are fetched: marked each time, the figures would
// flicker. They are old when no analysis has come for a second, or when the
// traces are.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) analysed(id string, val float64, unit string, digits int, why string) touchui.Value {
	x := h.measured(id, val, unit, digits, why)
	if h.anaKey != h.key {
		x.Seq = h.anaKey.seq
		x.Stale = x.Stale || h.late()
	}
	return x
}

// hdOldAfter is how long an analysis may be of a record before the one drawn until
// its figures are marked as old.
const hdOldAfter = time.Second

// late reports an analysis that is of another record than the drawn one and has
// not moved on for hdOldAfter.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) late() bool {
	return h.anaKey != h.key && h.s.now.Sub(h.anaAt) >= hdOldAfter
}

// setting is the value of number row r, THE value of it. A setting is not
// measured: it is never old.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) setting(r *row) touchui.Value {
	x := touchui.Value{ID: r.id, Unit: r.unitFor(h.s), Digits: hdDigitsSet, Seq: h.v.Seq}
	switch {
	case r.id == hdRowTrigPos: // the design's delay: from the trigger to the centre
		x.V, x.Unit = hdDelay(h.s), hdUnitS
	case r.id == hdRowZoomPos:
		x.V, x.Unit = h.s.zoomOff*h.recordS(), hdUnitS
	case r.kind == 0 && r.val == nil:
		x.V = float64(r.get(h.s))
	default:
		x.V = r.val(h.s)
	}
	switch {
	case r.id == hdRowPulseAt && h.atLevel():
		x.V, x.Why = h.pulseShare()
	case r.id == hdRowZoom:
		x.Unit = hdTimes
	case r.id == hdRowLevel && h.s.st.SerialMode != 0:
		x.V, x.Why = math.NaN(), "the bus's bytes decide"
	}
	if x.V == 0 {
		x.V = 0 // no negative zero
	}
	return x
}

// atLevel reports whether the pulse trigger measures at a level in volts.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-403
func (h *hdFill) atLevel() bool {
	e, ok := h.c.eng.(interface{ PulseAtLevel() bool })
	return ok && e.PulseAtLevel()
}

// pulseShare is at how many percent of the signal's swing the trigger's level
// is, for a pulse trigger whose level was set in volts: both rows tell of one
// line. NaN and why where the signal has no such share.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-403
func (h *hdFill) pulseShare() (share float64, why string) {
	src := h.s.chOf(h.s.st.TrigSource)
	lo, hi := math.NaN(), math.NaN()
	if h.f != nil {
		d, top := h.channel(src), measIndex("max")
		if why = h.whyNot(d, src, top); why != "" {
			return math.NaN(), join("CH", hdBadges[src], ": ", why)
		}
		lo, hi = d.vals[measIndex("min")], d.vals[top]
	} else if m, ok := h.c.measureChans(); ok && has(m[src]) { // for a step or a notice
		lo, hi = m[src].Vmin, m[src].Vmax
	}
	share = math.Round(100 * (h.s.trigV - lo) / (hi - lo))
	if !(hi > lo) || !(share >= 0 && share <= 100) {
		return math.NaN(), "Off the signal"
	}
	return share, ""
}

// settingOf is setting for the row named id.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) settingOf(id string) touchui.Value { return h.setting(rowByID[id]) }

// recordS is how long the record on the screen is.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) recordS() float64 {
	if h.c == nil {
		return recordSeconds(nil, h.s)
	}
	return recordSeconds(h.c.hd.Load(), h.s)
}

// recordSeconds is the length of the record that hd has on the screen, ten
// divisions without one.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-418
func recordSeconds(hd *HD, s *sv) float64 {
	if hd != nil {
		if t := math.Float64frombits(hd.seconds.Load()); t > 0 {
			return t
		}
	}
	return 10 * s.st.TdivSet()
}

// hdDelay is the time from the trigger to the screen's centre.
// TRLC-LINKS: REQ-DSO-403
func hdDelay(s *sv) float64 {
	pos := s.st.TrigPosFrac
	if math.IsNaN(pos) || math.IsInf(pos, 0) {
		pos = .5
	}
	return (.5 - pos) * 10 * s.st.TdivSet()
}

// ground is where zero volts of channel ch are drawn, in divisions: a
// coupled trace is drawn about the centre, an inverted one is mirrored.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) ground(ch int) float64 {
	s := h.s
	if s.cpl[ch] != dsp.CoupleDC || !(s.vert[ch].vdiv > 0) {
		return 0
	}
	g := s.offV[ch] / s.vert[ch].vdiv
	if s.hasInv && s.inv[ch] {
		g = -g
	}
	if g == 0 {
		return 0
	}
	return g
}

// hdLinesKey is what the computed traces depend on.
type hdLinesKey struct {
	frame      frameKey
	src        *sample.Frame
	mode, a, b int
	win        [2]float64
	cha, chb   hdChanKey
}

// hdMathCols is how many columns the maths trace has at the most: as many as
// the widest plot.
const hdMathCols = 1000

// hdMath is the maths trace of a record.
type hdMath struct {
	key       hdLinesKey
	made, ok  bool
	low, high []float32
	points    bool // low holds the line's points
	lo, hi    float64
	clipped   bool
}

// hdMathScale is the maths trace's units a division, as render draws it: a
// product four times the product of the scales, a sum the first's.
// TRLC-LINKS: REQ-DSO-403
func hdMathScale(s *sv) float64 {
	a, b := s.vdivTip(s.mathCh[0]), s.vdivTip(s.mathCh[1])
	if !(a > 0) {
		a = 1
	}
	if !(b > 0) {
		b = 1
	}
	if s.mathMode == 4 {
		return 4 * a * b
	}
	return a
}

// maths computes the maths trace over win, once a record and window.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-416
func (h *hdFill) maths(win [2]float64) *hdMath {
	m := &h.u.cache.math
	s := h.s
	a, b := s.chOf(s.mathCh[0]), s.chOf(s.mathCh[1])
	if h.f == nil {
		m.made, m.ok = false, false
		return m
	}
	da, db := h.channel(a), h.channel(b)
	k := hdLinesKey{frame: keyOf(h.f), src: h.f, mode: s.mathMode, a: a, b: b, win: win, cha: da.key, chb: db.key}
	if m.made && k.frame != (frameKey{}) && m.key == k {
		return m
	}
	m.key, m.made, m.ok = k, true, false
	m.clipped = da.clipped || db.clipped
	m.low, m.high = m.low[:0], m.high[:0]
	if !da.ok || !db.ok || !(win[1] > win[0]) {
		return m
	}
	var ta, tb [256]float64
	h.voltTable(&ta, a)
	h.voltTable(&tb, b)
	m.compute(h.f.Codes8(a)[:h.g.valid], h.f.Codes8(b)[:h.g.valid], &ta, &tb, s.mathMode, win, hdMathScale(s))
	return m
}

// voltTable is each code of channel ch in volts at the tip, as the maths and
// the measurements read it.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) voltTable(t *[256]float64, ch int) {
	s := h.s
	defer h.asTaken(ch)()
	vpc := voltsPerCodeIn(h.f, s, ch)
	shift, off := 0, s.offV[ch]*s.probe[ch]
	if s.cpl[ch] == dsp.CoupleAC {
		shift = dsp.DCShift(h.f.Codes8(ch)[:h.g.valid])
	}
	if s.cpl[ch] != dsp.CoupleDC || !s.fe {
		off = 0
	}
	for c := range t {
		code := float64(min(max(c+shift, 0), 255))
		if s.cpl[ch] == dsp.CoupleGND {
			code = sample.Mid8
		}
		t[c] = (code-sample.Mid8)*vpc - off
	}
}

// hdCombine is one sample of the maths.
// TRLC-LINKS: REQ-DSO-403
func hdCombine(mode int, a, b float64) float64 {
	switch mode {
	case 1:
		return a + b
	case 2:
		return a - b
	case 3:
		return b - a
	}
	return a * b
}

// compute fills the columns of win from the two channels' codes.
// TRLC-LINKS: REQ-DSO-403
func (m *hdMath) compute(ca, cb []uint8, ta, tb *[256]float64, mode int, win [2]float64, scale float64) {
	n := len(ca)
	from, span := win[0]*float64(n), (win[1]-win[0])*float64(n)
	m.points = span <= 2*hdMathCols
	m.lo, m.hi = math.Inf(1), math.Inf(-1)
	note := func(v float64) {
		m.lo, m.hi = min(m.lo, v), max(m.hi, v)
	}
	for x := range hdMathCols {
		p := from + float64(x)*span/hdMathCols
		if m.points {
			i := min(max(int(math.Floor(p)), 0), n-1)
			v := hdCombine(mode, ta[ca[i]], tb[cb[i]])
			if j := i + 1; j < n && p > float64(i) {
				v += (hdCombine(mode, ta[ca[j]], tb[cb[j]]) - v) * (p - float64(i))
			}
			note(v)
			m.low = append(m.low, float32(v/scale))
			continue
		}
		a := min(max(int(math.Floor(p)), 0), n-1)
		b := min(max(int(math.Floor(from+float64(x+1)*span/hdMathCols)), a+1), n)
		lo, hi := math.Inf(1), math.Inf(-1)
		for i := a; i < b; i++ {
			v := hdCombine(mode, ta[ca[i]], tb[cb[i]])
			lo, hi = min(lo, v), max(hi, v)
		}
		note(lo)
		note(hi)
		m.low, m.high = append(m.low, float32(lo/scale)), append(m.high, float32(hi/scale))
	}
	m.ok = true
}

// hdRefLines is the room of the references' points, and what they were made
// for.
type hdRefLines struct {
	made bool
	key  hdRefKey
	pts  []float32
}

// hdRefKey is what a reference's points depend on.
type hdRefKey struct {
	gen                         uint64
	vdiv, off, probe            float64
	refVdiv, refOff, refP, rcpd float64
	zoom                        int
	inv                         bool
}

// refPoints are reference r's columns of channel ch in divisions at the live
// scale, so that it keeps the volts it was stored at.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-416
func (h *hdFill) refPoints(slot, ch int, r *refWave) []float32 {
	s, l := h.s, &h.u.cache.refs[slot][ch]
	cpd := r.cpd[ch]
	if !(cpd > 0) {
		cpd = defaultCodesPerDiv
	}
	off := s.offV[ch]
	if s.cpl[ch] != dsp.CoupleDC {
		off = 0
	}
	vdiv, probe := s.vert[ch].vdiv, s.probe[ch]
	if r.own {
		vdiv, off, probe = r.vdiv[ch], r.off[ch], r.probe[ch]
	}
	k := hdRefKey{
		gen: r.gen, vdiv: vdiv, off: off, probe: probe, zoom: max(s.vert[ch].zoom, 1),
		refVdiv: r.vdiv[ch], refOff: r.off[ch], refP: r.probe[ch], rcpd: cpd, inv: s.hasInv && s.inv[ch],
	}
	if l.made && l.key == k && len(l.pts) == len(r.cs[ch]) {
		return l.pts
	}
	l.made, l.key, l.pts = true, k, l.pts[:0]
	live := k.vdiv
	if !(live > 0) {
		live = 1
	}
	p := max(k.refP, 1) / max(k.probe, 1)
	for _, c := range r.cs[ch] {
		// its volts at the tip then, on the live channel's scale and offset
		v := (float64(c)-sample.Mid8)*k.refVdiv/cpd - k.refOff
		d := (v*p + k.off) / live
		if k.inv {
			d = -d
		}
		l.pts = append(l.pts, float32(d))
	}
	return l.pts
}

// hdFrameGeom is where frame f's samples sit, as OnFrame keeps it.
// TRLC-LINKS: REQ-DSO-404
func hdFrameGeom(f *sample.Frame) geom {
	return geom{
		valid: framecalc.Valid(f), winCols: f.WinPoints, edgeX: f.TriggerAt, sampleS: f.SampleS, tdivS: f.Snapshot.TdivS,
		peak: f.Content == sample.PeakPairs, captureS: f.CaptureS,
	}
}

// hdTaken remembers the probe factors at the time a record was first seen.
type hdTaken struct {
	mu    sync.Mutex
	id    uint64
	probe [maxChans]float64
}

// of gives the probe factors record f was taken with; now are the settings'.
// TRLC-LINKS: REQ-DSO-403
func (t *hdTaken) of(f *sample.Frame, now *[maxChans]float64) [maxChans]float64 {
	id := f.ContentID
	if id == 0 {
		id = f.Seq
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if id != t.id || t.probe[0] == 0 {
		t.id, t.probe = id, *now
	}
	return t.probe
}

// probed is how many times more volts the probe factor of now makes of the
// record than the one it was taken with.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) probed(ch int) float64 {
	if was, now := h.probe[ch], h.s.probe[ch]; was > 0 && now > 0 {
		return now / was
	}
	return 1
}

// asTaken puts the scale and the offset the record states for channel ch in
// place of the settings', until the function it gives is called: a held record
// keeps its volts when a knob turns. A trace that states none was taken with
// the settings of now.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) asTaken(ch int) func() {
	s := h.s
	if h.u.Frame == nil || ch >= len(h.u.Frame.Traces) || !(h.probe[ch] > 0) {
		return func() {}
	}
	t := &h.u.Frame.Traces[ch]
	taken := math.Abs(t.Scale.PerCode) * t.CodesPerDiv
	if !(taken > 0) {
		return func() {}
	}
	vert, off := s.vert[ch], s.offV[ch]
	s.vert[ch].vdiv, s.vert[ch].zoom, s.offV[ch] = taken/h.probe[ch], 1, t.Scale.OffsetV/h.probe[ch]
	return func() { s.vert[ch], s.offV[ch] = vert, off }
}

// hdCursorInk is the cursors' colour.
const hdCursorInk = "cursor"

// hdKnownYear is the least year of a clock that was ever set.
const hdKnownYear = 2024

// hdRefBadges are the references' names on their tags.
var hdRefBadges = [2]string{"R1", "R2"}

// old reports that the record is not what the scope's hardware would draw: it
// is an old one, which has to look old, it is held while a scale or a position
// was turned, or it was taken at another time/div. The trace must stand where
// the numbers say.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-403, REQ-DSO-404
func (h *hdFill) old() bool {
	switch f := h.u.Frame; {
	case h.v.Run.Stale:
		return true
	case h.f == nil || f == nil:
		return false
	case h.stretch() != 1: // running, too: until the first record at the new time/div
		return true
	case h.s.st.Running:
		return false
	default:
		for ch := range min(h.s.nch, len(f.Traces)) {
			k := &h.v.Channels[ch]
			if zoom, shift := render.HDPlaced(&f.Traces[ch], k); h.v.State.On[ch] && (shift != 0 || zoom != math.Trunc(zoom) || zoom < 1) {
				return true
			}
		}
	}
	return false
}

// hdGhost is the trace of a channel as it was when a drag began.
type hdGhost struct {
	no        uint64
	low, high []float32
	window    [2]float64
}

// dragged fills what a finger moves on the plot: its value, and for a channel
// the trace where it was.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-405
func (h *hdFill) dragged() {
	d := &h.u.dragged
	if d.grip == "" || h.u.Print {
		return
	}
	h.v.Drag = touchui.Dragged{ID: d.grip, Value: h.settingOf(d.row), Colour: d.colour}
	if d.ch == 0 || h.f == nil || d.ch > min(len(h.f.Traces), len(h.u.Frame.Traces)) || !h.v.State.On[d.ch-1] || h.v.State.Zoom {
		return
	}
	g := &h.u.cache.ghost
	if g.no != d.no {
		g.no, g.window = d.no, h.v.Window
		g.low, g.high = g.low[:0], g.high[:0]
		h.ghost(g, d)
	}
	if len(g.low) > 0 {
		h.v.Lines = append(h.v.Lines, touchui.Line{
			ID: touchui.GhostID, Colour: d.colour, Ground: d.from, Window: g.window, Low: g.low, High: g.high,
		})
	}
}

// ghost makes the columns of g from the record: its volts about the ground
// there was.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-405
func (h *hdFill) ghost(g *hdGhost, d *hdDragged) {
	ch := d.ch - 1
	k := h.v.Channels[ch]
	k.Ground = d.from
	zoom, shift := render.HDPlaced(&h.u.Frame.Traces[ch], &k)
	codes := h.f.Codes8(ch)[:h.g.valid]
	cpd := h.f.Traces[ch].CodesPerDiv8()
	if len(codes) == 0 || !(cpd > 0) || k.Coupling != "DC" {
		return
	}
	if k.Invert {
		zoom = -zoom
	}
	n := float64(len(codes))
	from, span := g.window[0]*n, (g.window[1]-g.window[0])*n
	for x := range hdMathCols {
		a := min(max(int(from+float64(x)*span/hdMathCols), 0), len(codes)-1)
		b := min(max(int(from+float64(x+1)*span/hdMathCols), a+1), len(codes))
		lo, hi := codes[a], codes[a]
		for _, c := range codes[a:b] {
			lo, hi = min(lo, c), max(hi, c)
		}
		p, q := (float64(lo)-sample.Mid8)/cpd*zoom+shift, (float64(hi)-sample.Mid8)/cpd*zoom+shift
		g.low, g.high = append(g.low, float32(min(p, q))), append(g.high, float32(max(p, q)))
	}
}

// firstRun says whether the plot offers Auto setup: nothing is open, nothing
// was changed yet, and no channel that is on has had a signal since the start.
// It goes with the first signal and with the first change.
// TRLC-LINKS: REQ-DSO-401
func (h *hdFill) firstRun() {
	v, c := h.v, &h.u.cache
	on := false
	for ch := range v.Channels {
		if !v.State.On[ch] {
			continue
		}
		on = true
		if r := h.reading(ch, mFreq); r.Why != hdNoSignal && r.Why != hdNoRecord {
			c.signal = true
		}
	}
	s := &v.State
	v.FirstRun = on && !c.signal && s.Workspace == touchui.Scope && !s.Drawer && !s.Focus && !s.Print && !s.Zoom && !s.Extra &&
		(v.Run.State == touchui.Running || v.Run.State == touchui.Waiting) && len(v.Undo.Done)+len(v.Undo.Undone)+len(v.Lines) == 0
}
