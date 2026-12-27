// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"image"
	"math"
	"slices"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The FFT workspace of the touch layout: the spectrum's levels, its peaks, the
// markers and the axis they stand on. The spectrum itself is specFrame's.

// hdSpecCols is how many levels the spectrum has at the most, and hdSpecPerDiv
// a division's level.
const (
	hdSpecCols   = 804
	hdSpecPerDiv = 10
)

// The ids of the spectrum's axis, which a knob's mark names.
const (
	hdSpan      = "fft.span"
	hdCentre    = "fft.centre"
	hdNoPeak    = "no peak"
	hdNoFund    = "no tone found"
	hdRowWindow = "view.fft_window"
	hdRowLog    = "view.fft_log"
	hdRowSecond = "view.fft_second"
)

// errNoSpectrum is why there is no second marker.
var errNoSpectrum = errors.New("there is no spectrum")

// hdPeakIDs are the ids of the peaks' frequencies and levels, by their place.
var hdPeakIDs = func() (l [maxPeaks][2]string) {
	for i := range l {
		n := itoa(i + 1)
		l[i] = [2]string{"fft.peak." + n + ".frequency", "fft.peak." + n + ".level"}
	}
	return l
}()

// hdLevels32 are the spectrum's levels, made once a spectrum and axis.
type hdLevels32 struct {
	made     bool
	ana      frameKey
	ch, bins int
	axis     touchui.FreqAxis
	bin, vpc float64
	win      framecalc.Window
	top      float64
	edges    [hdSpecCols + 1]int32 // the bin where each column begins
	levels   []float32
}

// hdFreqAxis is the axis that the zoom's factor and place make of a spectrum:
// a stretch of its span, or on a logarithmic axis of its decades from the first
// bin on.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-405
func hdFreqAxis(sp *framecalc.Spec, zoom int, off float64, log bool) touchui.FreqAxis {
	lo, hi := specBand(1, zoom, off)
	full := hdWholeAxis(sp, log)
	if zoom <= 1 {
		return full
	}
	ax := touchui.FreqAxis{Low: full.Hz(lo), High: full.Hz(hi), Log: full.Log}
	if ax.Low < 1e-9*sp.SpanHz { // a rounding error is no frequency
		ax.Low = full.Low
	}
	return ax
}

// hdWholeAxis is the axis of the whole span.
// TRLC-LINKS: REQ-DSO-403
func hdWholeAxis(sp *framecalc.Spec, log bool) touchui.FreqAxis {
	if log && sp.BinHz < sp.SpanHz {
		return touchui.FreqAxis{Low: sp.BinHz, High: sp.SpanHz, Log: true}
	}
	return touchui.FreqAxis{High: sp.SpanHz}
}

// spectrum fills the FFT workspace. Its span is the frequency zoom's.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) spectrum(a *anaState) {
	x, s := &h.v.FFT, h.s
	x.Source = s.chOf(s.fftSrc)
	why := ""
	switch {
	case s.viewMode != viewFFT:
		why, x.Empty = "FFT is not shown", join(viewName(s.viewMode), " has no picture here yet")
	case a.specPeak:
		why, x.Empty = "no spectrum", noSpectrumPeak
	case !a.specOK || len(a.specDBV) == 0 || !(a.spec.BinHz > 0):
		why, x.Empty = "no spectrum", "No spectrum of this record"
	}
	var ax touchui.FreqAxis
	if why == "" {
		ax = hdFreqAxis(&a.spec, s.zoom, s.zoomOff, s.fftLog)
	}
	x.Span = h.analysed(hdSpan, ax.High-ax.Low, hdUnitHz, hdDigits, why)
	x.Centre = h.analysed(hdCentre, ax.Centre(), hdUnitHz, hdDigits, why)
	if why != "" {
		x.Top, x.PerDiv = h.analysed("fft.top", 0, hdUnitDBV, 2, why), h.analysed("fft.division", hdSpecPerDiv, hdUnitDB, 2, "")
		return
	}
	l := &h.u.cache.spec
	if !l.made || a.key == (frameKey{}) || l.ana != a.key || l.ch != a.specCh || l.bins != len(a.specDBV) || l.axis != ax || l.vpc != a.specVPC || l.win != a.spec.Win {
		if l.ch != a.specCh || l.vpc != a.specVPC { // another signal: the top is found anew
			l.levels = l.levels[:0]
		}
		again := l.made && l.axis == ax && l.bins == len(a.specDBV) && l.bin == a.spec.BinHz
		l.made, l.ana, l.ch, l.bins, l.axis, l.vpc, l.win, l.bin = true, a.key, a.specCh, len(a.specDBV), ax, a.specVPC, a.spec.Win, a.spec.BinHz
		if !again {
			l.place()
		}
		l.compute(a.specDBV)
	}
	x.Top, x.PerDiv = h.analysed("fft.top", l.top, hdUnitDBV, 3, ""), h.analysed("fft.division", hdSpecPerDiv, hdUnitDB, 2, "")
	x.Levels = append(x.Levels, l.levels...)
	h.peaks(a)
	x.Hint = h.specHint(a)
	h.specMarks(a, ax, l.top)
}

// hdPeakRow is the row in the table of peak i, -1 for one that is not listed:
// what the resolution cannot tell from the offset is no tone.
// TRLC-LINKS: REQ-DSO-403
func hdPeakRow(a *anaState, i int) int {
	if i < 0 || i >= min(len(a.peaks), maxPeaks) || a.peaks[i].Freq < a.spec.RBWHz {
		return -1
	}
	row := 0
	for k := range i {
		row += b2ic(a.peaks[k].Freq >= a.spec.RBWHz)
	}
	return row
}

// hdToneRBW is how many times the resolution a tone has to be away from 0 Hz to
// stand apart from it, and its harmonics from each other.
const hdToneRBW = 4

// specHint says what helps when the spectrum of a signal has no tone because the
// record holds too little of it: which time/div does.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (h *hdFill) specHint(a *anaState) string {
	d := h.channel(h.v.FFT.Source)
	const some = "Time/div too short: use a longer one"
	switch {
	case a.thd.Fund >= 0 || !d.ok || d.flat:
		return ""
	case !(d.period > 0) || h.f.Snapshot.TdivS <= 0: // not one period on the record
		if top := topPeak(a.peaks); top < 0 || a.peaks[top].Freq >= a.spec.RBWHz {
			return ""
		}
		return some
	case hdToneRBW*a.spec.RBWHz*d.period <= 1:
		return "" // it is long enough: the signal has no tone
	}
	want := h.f.Snapshot.TdivS * hdToneRBW * a.spec.RBWHz * d.period
	best := math.Inf(1)
	for _, t := range h.c.tdivs {
		if t >= want && t < best {
			best = t
		}
	}
	if math.IsInf(best, 1) {
		return some
	}
	return join("Time/div too short: use ", qty(best, hdUnitS, 1), " or longer")
}

// peaks lists the peaks: harmonics by their number, others as S1, S2.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) peaks(a *anaState) {
	x := &h.v.FFT
	_, _, row, _ := specMarker(&h.s.ui, a)
	x.Chosen, x.First = hdPeakRow(a, row)+1, h.u.First[touchui.FFT]
	others := 0
	for i := range min(len(a.peaks), maxPeaks) {
		p := &a.peaks[i]
		n := harmName(*p, a.spec.RBWHz)
		if n == belowRBW {
			continue
		}
		if n == "" {
			n = hdHarmonic(p.Freq, a)
		}
		if n == "" {
			others++
			n = join("S", itoa(others))
		}
		x.Peaks = append(x.Peaks, touchui.Peak{
			Name:      n,
			Frequency: h.analysed(hdPeakIDs[i][0], p.Freq, hdUnitHz, hdDigitsFreq, ""),
			Level:     h.analysed(hdPeakIDs[i][1], p.DB, hdUnitDBV, hdDigits, ""),
		})
	}
}

// hdHarmonic is the name of a peak at a multiple of the first harmonic past
// those that the distortion counts, "" for another. The fundamental is known to
// a part of a bin, and so is the multiple, the less the higher it is.
// TRLC-LINKS: REQ-DSO-403
func hdHarmonic(hz float64, a *anaState) string {
	if a.thd.Fund < 0 || a.thd.Fund >= len(a.peaks) {
		return ""
	}
	f := a.peaks[a.thd.Fund].Freq
	n := math.Round(hz / f)
	if !(f > 0) || n < 2 || math.Abs(hz-n*f) > min(max(a.spec.BinHz, n*a.spec.BinHz/10), f/4) {
		return ""
	}
	return join("H", itoa(int(n)))
}

// specMarks fills the markers that can be dragged, and what the contract's
// Spectrum has no field for (touchui.SpecMark).
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-405
func (h *hdFill) specMarks(a *anaState, ax touchui.FreqAxis, top float64) {
	v, u := h.v, &h.s.ui
	div := func(db float64) float64 { return (db - top) / hdSpecPerDiv }
	if f, db, row, ok := specMarker(u, a); ok {
		m := touchui.Mark{
			ID: touchui.GripMarker, Text: "M", Value: h.analysed("fft.marker", f, hdUnitHz, hdDigitsFreq, ""), Colour: "fft-cursor", Active: true,
			From: [2]float64{ax.Part(f), div(db)},
		}
		if row = hdPeakRow(a, row); row >= 0 && row < len(v.FFT.Peaks) {
			m.Text = v.FFT.Peaks[row].Name
		}
		v.Marks = append(v.Marks, m)
	}
	if u.specRefSet {
		f, db := specLevel(a, u.specRef)
		v.Marks = append(v.Marks, touchui.Mark{
			ID: touchui.GripSecond, Text: "R", Value: h.analysed("fft.second", f, hdUnitHz, hdDigitsFreq, ""), Colour: "ref",
			From: [2]float64{ax.Part(f), div(db)},
		})
	}
	v.Marks = append(v.Marks, touchui.Mark{Text: a.spec.Win.Name(), Value: h.analysed(touchui.SpecWindow, a.spec.RBWHz, hdUnitHz, hdDigits, "")})
	if ax.Log {
		v.Marks = append(v.Marks, touchui.Mark{Text: "Log", Value: h.analysed(touchui.SpecLog, 1, "", 1, "")})
	}
	why := ""
	switch {
	case a.thd.Fund < 0:
		why = hdNoFund
	case math.IsNaN(a.thd.Pct):
		why = "no harmonics"
	}
	v.Marks = append(v.Marks, touchui.Mark{Text: "Distortion", Value: h.analysed(touchui.SpecDistortion, a.thd.Pct, "%", 3, why)})
}

// specLevel is the level at frequency f: a peak's where one stands there, else
// that of its bin.
// TRLC-LINKS: REQ-DSO-403
func specLevel(a *anaState, f float64) (hz, db float64) {
	u := uiState{specF: min(f, a.spec.SpanHz), specFSet: true}
	hz, db, _, _ = specMarker(&u, a)
	return hz, db
}

// place finds the bin where each column begins.
// TRLC-LINKS: REQ-DSO-403
func (l *hdLevels32) place() {
	for x := range l.edges {
		l.edges[x] = int32(clampInt(int(l.axis.Hz(float64(x)/hdSpecCols)/l.bin+.5), 0, l.bins)) //nolint:gosec // G115: a spectrum has some thousand bins
	}
}

// compute fills the levels: the greatest bin of each column, in divisions
// below the top. The top is a ten above the greatest of all; it stays while
// that is less than twelve below it, so that a level about a ten does not move
// the whole picture up and down.
// TRLC-LINKS: REQ-DSO-403
func (l *hdLevels32) compute(db []float64) {
	most := math.Inf(-1)
	for _, v := range db[min(1, len(db)-1):] { // the first bin is the offset
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			most = max(most, v)
		}
	}
	if math.IsInf(most, -1) {
		most = 0
	}
	if len(l.levels) == 0 || !(most <= l.top && most > l.top-hdSpecPerDiv-2) {
		l.top = hdSpecPerDiv * math.Ceil(most/hdSpecPerDiv)
	}
	l.top += 0 // no −0
	l.levels = l.levels[:0]
	n := len(db)
	for x := range hdSpecCols {
		a := min(int(l.edges[x]), n-1)
		d := (slices.Max(db[a:min(max(int(l.edges[x+1]), a+1), n)]) - l.top) / hdSpecPerDiv
		if !(d > -100) { // no level at all is far below the plot
			d = -100
		}
		l.levels = append(l.levels, float32(d))
	}
}

// extraMarker is the spectrum's marker: its level, and that against the first
// harmonic; with a second marker the difference of the two (c.amu held).
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) extraMarker(x *touchui.Extra) {
	a, u := &h.c.ana, &h.s.ui
	x.ID, x.Title, x.Colour = "marker", "Marker", "fft-cursor"
	f, db, row, ok := specMarker(u, a)
	why := ""
	switch {
	case h.v.FFT.Empty != "":
		why = "no spectrum"
	case !ok:
		why = hdNoPeak
	}
	if why == "" {
		x.Badge = "M"
		if row = hdPeakRow(a, row); row >= 0 && row < len(h.v.FFT.Peaks) {
			x.Badge = h.v.FFT.Peaks[row].Name
		}
		if u.specRefSet {
			at, level := specLevel(a, u.specRef)
			x.Badge, x.Title = "Δ", join(choose(x.Badge == "M", "Marker", x.Badge), " ", hdMinus, " R") // a difference, not the peak's own
			together := ""
			if f == at { // nothing but the other one's name is seen where they stand together
				together = "R is here: drag one"
			}
			x.Values[0] = touchui.Labelled{Value: h.analysed("fft.difference", choose(f == at, math.NaN(), f-at), hdUnitHz, hdDigits, together)}
			x.Values[1] = touchui.Labelled{Label: "Level", Value: h.analysed("fft.difference.level", db-level, hdUnitDB, hdDigits, "")}
			return
		}
	}
	rel, relWhy := math.NaN(), why
	if n := a.thd.Fund; why == "" && n >= 0 && n < len(a.peaks) {
		rel = db - a.peaks[n].DB
	} else if why == "" {
		relWhy = hdNoFund
	}
	x.Values[0] = touchui.Labelled{Value: h.analysed("fft.marker", f, hdUnitHz, hdDigitsFreq, why)}
	x.Values[1] = touchui.Labelled{Value: h.analysed("fft.marker.level", db, hdUnitDBV, hdDigits, why)}
	x.Values[2] = touchui.Labelled{Label: "to H1", Value: h.analysed("fft.marker.relative", rel, hdUnitDB, hdDigits, relWhy)}
}

// ---- what fingers and knobs do ----

// hdSnapPx is how near a marker comes to a peak before it stands on it.
const hdSnapPx = 12

// markerRule drags a marker along the frequency axis. It takes a peak within
// reach, and stands on any other frequency by itself. A marker is no setting:
// it makes no step.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func (h *HD) markerRule(d *hdDrag, second bool) {
	c := h.c
	d.nav = true
	var ax touchui.FreqAxis
	d.begin = func(d *hdDrag) {
		v := h.look()
		ax = v.FreqAxis()
		d.from = 0
		for i := range v.Marks {
			if v.Marks[i].ID == d.id { // off the axis its flag stands at the edge
				d.from = clampF(v.Marks[i].From[0], 0, 1)
			}
		}
	}
	d.set = func(d *hdDrag) error {
		w := float64(max(h.scr.frame.Plot.Dx(), 1))
		part := clampF(d.from+d.dx()/w, 0, 1)
		hz := ax.Hz(part)
		c.amu.Lock()
		if c.ana.specOK {
			hz = clampF(hz, 0, c.ana.spec.SpanHz)
			way := hdSnapPx / w
			for i := range c.ana.peaks {
				if p := ax.Part(c.ana.peaks[i].Freq); math.Abs(p-part) < way {
					hz, way = c.ana.peaks[i].Freq, math.Abs(p-part)
				}
			}
		}
		c.amu.Unlock()
		c.mu.Lock()
		if second {
			c.ui.specRef = hz
		} else {
			c.ui.specF, c.ui.specFSet = hz, true
		}
		c.mu.Unlock()
		return nil
	}
}

// tapPeak puts the marker on peak n of the table, from 1.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (h *HD) tapPeak(n int) {
	v := h.look()
	if n < 1 || n > len(v.FFT.Peaks) || n > len(h.scr.peaks) {
		h.refuse("No row here", "")
		return
	}
	h.c.mu.Lock()
	h.c.ui.specF, h.c.ui.specFSet = h.scr.peaks[n-1], true // the peak that the finger saw
	h.c.mu.Unlock()
	h.sayMarker()
}

// hdTapPeak is how near a peak a tap on the plot takes the marker there.
const hdTapPeak = 24

// tapSpectrum takes the marker to the peak at a finger, or to its name; false:
// none is there.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func (h *HD) tapSpectrum(at image.Point) bool {
	v, r := h.look(), h.scr.frame.Plot
	if v.State.Workspace != touchui.FFT || v.FFT.Empty != "" || !at.In(r) {
		return false
	}
	ax := v.FreqAxis()
	best, way := -1, float64(hdTapPeak)
	for i := range v.FFT.Peaks {
		if d := math.Abs(ax.Part(v.FFT.Peaks[i].Frequency.V)*float64(r.Dx()) - float64(at.X-r.Min.X)); d <= way {
			best, way = i, d
		}
	}
	if best < 0 {
		return false
	}
	h.c.mu.Lock()
	h.c.ui.specF, h.c.ui.specFSet = v.FFT.Peaks[best].Frequency.V, true
	h.c.mu.Unlock()
	h.sayMarker()
	return true
}

// sayMarker says where the marker is.
// TRLC-LINKS: REQ-DSO-417
func (h *HD) sayMarker() {
	v := h.look()
	for i := range v.Marks {
		if m := &v.Marks[i]; m.ID == touchui.GripMarker {
			h.say(HDChange, choose(m.Text == "M", "Marker", join("Marker on ", m.Text)), render.HDValueText(&m.Value))
			return
		}
	}
	h.refuse("Marker", hdFront(hdNoPeak))
}

// setSecond puts a second marker at the marker's place, or takes it away.
// TRLC-LINKS: REQ-DSO-401
func (c *Controller) setSecond(on bool) error {
	s := c.snap()
	c.amu.Lock()
	f, _, _, ok := specMarker(&s.ui, &c.ana)
	c.amu.Unlock()
	if on && !ok {
		return errNoSpectrum
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if on && !c.ui.specRefSet {
		c.ui.specRef = f
	}
	c.ui.specRefSet = on
	return nil
}

// markerPlace is the zoom's place that has the marker in the middle, 0 without
// one: the whole span narrows about what is looked at.
// TRLC-LINKS: REQ-DSO-408
func (h *HD) markerPlace() float64 {
	s := h.c.snap()
	h.c.amu.Lock()
	defer h.c.amu.Unlock()
	f, _, _, ok := specMarker(&s.ui, &h.c.ana)
	if !ok {
		return 0
	}
	return clampF(hdWholeAxis(&h.c.ana.spec, s.fftLog).Part(f)-.5, -.5, .5)
}

// keepSpanLocked keeps the FFT's window within the spectrum on the touch layout:
// a place beyond it looks like the one at the end, and a finger or a knob would
// have to come all the way back before anything moved (c.mu held).
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-408
func (c *Controller) keepSpanLocked() {
	if !c.ui.touch || c.ui.ws.Workspace() != touchui.FFT || c.viewMode != viewFFT {
		return
	}
	free := (1 - 1/float64(max(c.zoom, 1))) / 2
	c.zoomOff = clampF(c.zoomOff, -free, free)
}

// hdSpanName is what the zoom of the frequency axis is called.
const hdSpanName = "FFT span"

// axisNow is the axis of the spectrum there is, wherever a control asks for it:
// on the screen or on the page of a phone.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-418
func (h *hdFill) axisNow() (ax touchui.FreqAxis, ok bool) {
	s := h.s
	if s.ui.ws.Workspace() != touchui.FFT || s.viewMode != viewFFT {
		return ax, false
	}
	h.c.amu.Lock()
	ok = h.c.ana.specOK
	sp := h.c.ana.spec
	h.c.amu.Unlock()
	if !ok || !(sp.BinHz > 0) {
		return ax, false
	}
	return hdFreqAxis(&sp, s.zoom, s.zoomOff, s.fftLog), true
}

// hdNoSpectrumOff is why the axis' steppers cannot be used.
const hdNoSpectrumOff = "There is no spectrum"

// hdSpanStepper makes the zoom's row of the FFT drawer the span it leaves.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func hdSpanStepper(h *hdFill, ct *touchui.Control) {
	ax, ok := h.axisNow()
	ct.Options, ct.On, ct.Typed = nil, 0, false
	ct.Value = h.analysed(hdSpan, ax.High-ax.Low, hdUnitHz, hdDigits, choose(ok, "", "no spectrum"))
	if !ok {
		ct.Off = hdNoSpectrumOff
	}
}

// hdCentreStepper makes the zoom's place the frequency in the plot's middle.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func hdCentreStepper(h *hdFill, ct *touchui.Control) {
	ax, ok := h.axisNow()
	ct.Options, ct.On, ct.Typed = nil, 0, false
	ct.Value = h.analysed(hdCentre, ax.Centre(), hdUnitHz, hdDigits, choose(ok, "", "no spectrum"))
	switch {
	case !ok:
		ct.Off = hdNoSpectrumOff
	case h.s.zoom <= 1:
		ct.Off = "The whole span is shown"
	}
}

// hdSpanChoices are the two spans that need no turning: all of it, and the
// fundamental with its harmonics.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func hdSpanChoices(h *hdFill, ct *touchui.Control) {
	ct.Options = hdSpanWords
	if _, ok := h.axisNow(); !ok {
		ct.Off = hdNoSpectrumOff
	}
}

// hdSpanWords are those buttons.
var hdSpanWords = []string{"Whole span", "Harmonics"}

// spanKey runs button k of the span's.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func (h *HD) spanKey(k int) {
	z := 1
	if k > 0 {
		if z = h.harmonicsZoom(h.c.snap().fftLog); z == 0 {
			h.refuse("No fundamental found", "The span stays")
			return
		}
	}
	h.fitted = true
	h.change(hdChange{name: hdSpanName, row: rowByID[hdRowZoom], run: func() error { return h.zoomFromZero(z) }})
}

// harmonicsZoom is the greatest factor that shows ten harmonics of the
// fundamental from 0 Hz on, 0 while there is none. On a logarithmic axis they
// are at its right end, and the whole of it is best.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func (h *HD) harmonicsZoom(log bool) int {
	h.c.amu.Lock()
	defer h.c.amu.Unlock()
	a := &h.c.ana
	if !a.specOK || a.thd.Fund < 0 || a.thd.Fund >= len(a.peaks) || !(a.peaks[a.thd.Fund].Freq > 0) {
		return 0
	}
	best := 1
	for _, z := range zoomFactors {
		if a.spec.SpanHz/float64(z) >= 10*a.peaks[a.thd.Fund].Freq && !log {
			best = z
		}
	}
	return best
}

// setLog makes the frequency axis logarithmic or not, and shows what that axis is
// for: all of it, or the fundamental with its harmonics. A part of the one is
// nowhere on the other.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-407
func (h *HD) setLog(r *row, v int) {
	z := max(h.harmonicsZoom(v != 0), 1)
	h.fitted = true
	h.change(hdChange{name: hdRowName(r.id), row: r, run: func() error {
		if err := r.set(h.c, v); err != nil {
			return err
		}
		return h.zoomFromZero(z)
	}})
}

// zoomFromZero shows the first part of the span.
// TRLC-LINKS: REQ-DSO-405
func (h *HD) zoomFromZero(z int) error {
	err := h.c.setZoom(z)
	_ = h.c.setZoomOff(-.5) // cannot fail; keepSpanLocked ends it at 0 Hz
	return err
}

// fitSpan gives the FFT a span that shows something the first time it has a
// spectrum: a scope's whole span is some thousand times the signal. It is a way
// of looking and no setting, and is done once.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func (h *HD) fitSpan() {
	if h.fitted || h.workspace() != touchui.FFT || h.sweeps() {
		return
	}
	if h.zoom() > 1 {
		h.fitted = true
		return
	}
	if z := h.harmonicsZoom(h.c.snap().fftLog); z > 0 {
		h.fitted = true
		_ = h.zoomFromZero(z) // an offered factor
		h.changes.Add(1)
	}
}

// axisWord is the span or the centre that the zoom's factor or place makes in
// the FFT, "" for another row or elsewhere.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-417
func (h *hdFill) axisWord(r *row, digits int) string {
	if r.id != hdRowZoom && r.id != hdRowZoomPos {
		return ""
	}
	ax, ok := h.axisNow()
	switch {
	case !ok:
		return ""
	case r.id == hdRowZoom:
		return qty(ax.High-ax.Low, hdUnitHz, digits)
	}
	return qty(ax.Centre(), hdUnitHz, digits)
}

// peakRows notes which peak of the table stands where, and at what frequency:
// the list may be another when a finger lifts.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func (s *hdScreen) peakRows(v *touchui.View) {
	s.peaks = s.peaks[:0]
	r := touchui.PeakTable(&s.frame, v)
	if r.Empty() {
		return
	}
	for i := range v.FFT.Peaks {
		s.peaks = append(s.peaks, v.FFT.Peaks[i].Frequency.V)
	}
	first := touchui.PeakFirst(&v.FFT)
	s.first = [2]int{first + 1, len(v.FFT.Peaks)}
	for i := range min(touchui.PeakRows, len(v.FFT.Peaks)) {
		y := r.Min.Y + touchui.PeakHeadH + i*touchui.PeakRowH
		s.rowAt = append(s.rowAt, hdListPlace{y0: y, y1: y + touchui.PeakRowH, n: first + i + 1})
	}
}
