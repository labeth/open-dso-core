// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// SPECTRUM (REQ-DSO-216): the FFT large, a small time trace, and a peak
// table with frequency, level, level against the top peak, harmonic number
// and THD. Adjust moves the marker peak to peak, Position bin by bin, the
// Position push back to the largest peak, the Adjust push sets a delta
// reference. SPECTRUM again cycles FFT, spectrogram and Bode.

// The peak table: defPeaks peaks found by default, up to maxPeaks (the
// VIEW tab's Peaks listed, the web's peak count); the pane shows
// specTableRows of them at a time, the window following the marker as
// Adjust steps it through the list.
const (
	defPeaks      = 8
	maxPeaks      = 64
	specTableRows = 8
)

// specFrame computes the FFT source's spectrum in dBV and its peaks.
// TRLC-LINKS: REQ-DSO-216
func (c *Controller) specFrame(a *anaState, s *sv, f *sample.Frame) {
	if (s.viewMode == viewFFT || s.viewMode == viewSpectrogram) && !s.autoBusy {
		// the frames a spectrum can be taken of, as the web's FFT asks for: the
		// full-rate record on short screens, else the filtered decimated one,
		// not the live envelope's extremes. Not during AUTO's sweep: its
		// steps wait for frames, and a spectrum's come at a third of the rate
		// (AUTO leases one itself for its last reading).
		if e, ok := c.eng.(spectrumViewLeaser); ok {
			e.LeaseSpectrumView(3 * time.Second)
			a.specLease = true
		}
	}
	ch := s.chOf(s.fftSrc)
	framecalc.SetSpectrumWindow(s.fftWin) // the drawing's too: it asks for the same spectrum
	sp, ok := framecalc.SpectrumHeld(f, ch, f.SampleS)
	// the display holding the spectrum it analysed: its levels and peaks stand
	vpc := voltsPerCodeIn(f, s, ch)
	if ok && a.specOK && a.specCh == ch && len(sp.Mags) > 0 && len(a.spec.Mags) == len(sp.Mags) &&
		&a.spec.Mags[0] == &sp.Mags[0] && a.specVPC == vpc && a.peaksN == s.peakN {
		return
	}
	if !ok && s.ui.touch && a.specOK && a.specCh == ch && a.specTdiv == f.Snapshot.TdivS && !f.Flags.Has(sample.Roll) {
		return // an envelope between two sampled records: the last spectrum stands
	}
	a.specOK, a.specCh, a.specTdiv = ok, ch, f.Snapshot.TdivS
	if !ok || sp.BinHz <= 0 {
		a.specOK = false
		return
	}
	a.specVPC = vpc
	// Reused by the next frame: like every reader of it, this holds amu.
	db := slices.Grow(a.specDBV[:0], len(sp.Mags))[:len(sp.Mags)]
	for k, m := range sp.Mags {
		// a sine of amplitude A codes reads A*N/4 through any window
		db[k] = 20 * framecalc.Log10(4*m/float64(sp.N)*vpc/math.Sqrt2+1e-15)
	}
	a.spec, a.specDBV = sp, db
	// A marker set above this span (a slower timebase) goes back to the
	// largest peak: kept, it named a frequency the spectrum does not hold,
	// with the level of the span's top bin.
	c.mu.Lock()
	if c.ui.specFSet && c.ui.specF > sp.SpanHz*(1+1e-9) && !staleFrame(s, f) {
		c.ui.specFSet = false
	}
	c.mu.Unlock()
	// The strongest peaks in frequency order: the table holds still frame to
	// frame where a ranking by level would jitter.
	a.peaks, a.peaksN = anaPeaks(db, sp.BinHz, clampInt(s.peakN, 1, maxPeaks), sp.Win), s.peakN
	a.thd = resolvedHarmonics(a.peaks, sp.RBWHz, sp.BinHz)
	if len(db) > 2 {
		a.specMed = append(a.specMed[:0], db[1:]...)
		a.floorDBV = median(a.specMed)
	}
}

// setBodeChannel sets the Bode reference or DUT channel in the engine,
// keeping its armed state; the other row's channel swaps over.
// TRLC-LINKS: REQ-DSO-066
func (c *Controller) setBodeChannel(dut bool, ch int) error {
	b, ok := c.eng.(interface{ SetBodeMode(bool, int, int) })
	if !ok {
		return errors.New("this engine has no frequency response")
	}
	st := c.eng.Snapshot()
	ref, d := c.chOf(st.BodeRef), c.chOf(st.BodeDut)
	if dut {
		if ch == ref {
			ref = d
		}
		d = ch
	} else {
		if ch == d {
			d = ref
		}
		ref = ch
	}
	b.SetBodeMode(st.BodeMode != 0, ref, d)
	return nil
}

// bodeClear forgets the frequency-response points (the VIEW tab's action).
// TRLC-LINKS: REQ-DSO-066
func (c *Controller) bodeClear() error {
	b, ok := c.eng.(interface{ ClearBode() })
	if !ok {
		return errors.New("this engine has no frequency response")
	}
	b.ClearBode()
	c.toast("Bode points cleared", 1200*time.Millisecond)
	return nil
}

// topPeak is the index of the largest peak (-1 none).
// TRLC-LINKS: REQ-DSO-216
func topPeak(ps []Peak) int {
	for i, p := range ps {
		if p.RelDB == 0 {
			return i
		}
	}
	return -1
}

// specMarker is where the marker sits: its frequency, level (dBV) and the
// peak-table row it is on (-1 between peaks).
// TRLC-LINKS: REQ-DSO-216
func specMarker(u *uiState, a *anaState) (f, db float64, row int, ok bool) {
	if !a.specOK {
		return 0, 0, -1, false
	}
	f = u.specF
	if !u.specFSet {
		top := topPeak(a.peaks)
		if n := a.thd.Fund; u.touch && n >= 0 && n < len(a.peaks) { // what is below the resolution is no tone
			top = n
		}
		if top < 0 {
			return 0, 0, -1, false
		}
		f = a.peaks[top].Freq
	}
	row, best := -1, 2.5*a.spec.BinHz
	for i, p := range a.peaks {
		if d := math.Abs(p.Freq - f); d <= best {
			best, row = d, i
		}
	}
	if row >= 0 {
		return f, a.peaks[row].DB, row, true
	}
	k := clampInt(int(math.Round(f/a.spec.BinHz)), 0, len(a.specDBV)-1)
	return f, a.specDBV[k], -1, true
}

// specAdjust is Adjust in SPECTRUM: the marker steps peaks to the next or
// previous peak in frequency, one a detent (Bode: points). It steps from
// the marker's frequency, not its row: a running scope's peak list changes
// frame to frame, and a row looked up in a shorter list would send the
// marker back. With no peak further that way it stays where it is.
// TRLC-LINKS: REQ-DSO-216, REQ-DSO-213
func (c *Controller) specAdjust(dir, steps int) {
	s := c.snap()
	if s.viewMode == viewSound {
		if !c.saysAbsent(featSound) {
			c.soundAdjust(dir * steps)
		}
		return
	}
	if s.viewMode == viewBode {
		c.bodeMove(dir * steps)
		return
	}
	c.amu.Lock()
	f, _, _, ok := specMarker(&s.ui, &c.ana)
	peaks := append([]Peak(nil), c.ana.peaks...)
	bin := c.ana.spec.BinHz
	c.amu.Unlock()
	if !ok || len(peaks) == 0 {
		c.toast("No peaks above the noise floor", 1200*time.Millisecond)
		return
	}
	i, moved := peakStep(peaks, f, 0.75*bin, dir, steps)
	if !moved {
		return
	}
	c.mu.Lock()
	c.ui.specF, c.ui.specFSet = peaks[i].Freq, true
	c.mu.Unlock()
}

// peakStep is the peak steps away from frequency f in direction dir, in a
// list in frequency order: a peak within tol of f is the one the marker is
// on (a tone moves a fraction of a bin frame to frame). It answers false
// with no peak beyond f that way; past the list's end it stops on the last.
// TRLC-LINKS: REQ-DSO-216
func peakStep(peaks []Peak, f, tol float64, dir, steps int) (int, bool) {
	steps = max(steps, 1)
	if dir > 0 {
		for i, p := range peaks {
			if p.Freq > f+tol {
				return min(i+steps-1, len(peaks)-1), true
			}
		}
		return 0, false
	}
	for i, p := range slices.Backward(peaks) {
		if p.Freq < f-tol {
			return max(i-steps+1, 0), true
		}
	}
	return 0, false
}

// specFine is Adjust's second job in SPECTRUM: the marker bin by bin
// (Bode: point).
// TRLC-LINKS: REQ-DSO-216, REQ-DSO-213
func (c *Controller) specFine(dir, n int) {
	s := c.snap()
	if s.viewMode == viewBode {
		c.bodeMove(dir * n)
		return
	}
	c.amu.Lock()
	f, _, _, ok := specMarker(&s.ui, &c.ana)
	bin, nyq := c.ana.spec.BinHz, c.ana.spec.SpanHz
	c.amu.Unlock()
	if !ok {
		return
	}
	c.mu.Lock()
	c.ui.specF, c.ui.specFSet = clampF(f+float64(dir*n)*bin, 0, nyq), true
	c.mu.Unlock()
}

// specDelta is the view list's F5 on the FFT and the waterfall and the Adjust
// push on Bode: a delta reference at the marker, or off. SOUND's push runs
// its page.
// TRLC-LINKS: REQ-DSO-216
func (c *Controller) specDelta() {
	s := c.snap()
	if s.viewMode == viewSound {
		if !c.saysAbsent(featSound) {
			c.soundPush()
		}
		return
	}
	if s.viewMode == viewBode {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.ui.bodeRef >= 0 {
			c.ui.bodeRef = -1
			c.toastLocked("Delta marker off", 900*time.Millisecond)
			return
		}
		pts := c.bodePoints()
		if len(pts) == 0 {
			c.toastLocked(noBodePoints, noticeFor)
			return
		}
		c.ui.bodeRef = bodeIndex(&c.ui, len(pts))
		c.toastLocked("Delta reference at "+si(pts[c.ui.bodeRef].FreqHz, "Hz")+" (push again: off)", 1500*time.Millisecond)
		return
	}
	c.amu.Lock()
	f, db, _, ok := specMarker(&s.ui, &c.ana)
	c.amu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ui.specRefSet {
		c.ui.specRefSet = false
		c.toastLocked("Delta marker off", 900*time.Millisecond)
		return
	}
	if !ok {
		return
	}
	c.ui.specRef, c.ui.specRefDB, c.ui.specRefSet = f, db, true
	c.toastLocked("Delta reference at "+si(f, "Hz")+" ("+c.viewActHow(s)+": off)", 1500*time.Millisecond)
}

// specLargest is the VIEW sheet's Marker row: the marker back to the
// largest peak (Bode: follow the sweep).
// TRLC-LINKS: REQ-DSO-216
func (c *Controller) specLargest() {
	c.mu.Lock()
	c.ui.specFSet, c.ui.bodeIdx = false, -1
	c.toastLocked("Marker: largest peak", 900*time.Millisecond)
	c.mu.Unlock()
}

// bodePoints are the Bode sweep's points (an engine without FRA has none).
// TRLC-LINKS: REQ-DSO-216
func (c *Controller) bodePoints() []engine.BodePoint {
	if b, ok := c.eng.(interface{ BodePoints() []engine.BodePoint }); ok {
		return b.BodePoints()
	}
	return nil
}

// bodeIndex is the marked Bode point: the chosen one, else the newest.
// TRLC-LINKS: REQ-DSO-216
func bodeIndex(u *uiState, n int) int {
	if u.bodeIdx < 0 || u.bodeIdx >= n {
		return n - 1
	}
	return u.bodeIdx
}

// noBodePoints is why Adjust and its push do nothing on an empty sweep.
const noBodePoints = "No Bode points yet: sweep the generator"

// bodeMove moves the Bode marker n points.
// TRLC-LINKS: REQ-DSO-216
func (c *Controller) bodeMove(n int) {
	pts := c.bodePoints()
	if len(pts) == 0 {
		c.toast(noBodePoints, noticeFor)
		return
	}
	c.mu.Lock()
	c.ui.bodeIdx = clampInt(bodeIndex(&c.ui, len(pts))+n, 0, len(pts)-1)
	c.mu.Unlock()
}

// resolvedHarmonics numbers the peaks against the largest one that the
// spectrum tells from DC: at least a resolution bandwidth up. A burst signal's
// repetition, a 992 Hz bump on a 2.86 kHz bandwidth, was "H1" of a spectrum
// that cannot hold it, nor its harmonics apart. Nor are there harmonics to
// number where the largest peak is so few bins up that every other place is
// near a multiple of it, and strong peaks lie between the multiples: the
// lobes of that burst's 11.6 kHz read "H1", "", "H3", "", "H4".
// TRLC-LINKS: REQ-DSO-216
func resolvedHarmonics(ps []Peak, rbwHz, binHz float64) THD {
	first := -1
	for i, p := range ps {
		if p.Freq >= rbwHz && (first < 0 || p.DB > ps[first].DB) {
			first = i
		}
	}
	if first >= 0 {
		thd := anaHarmonics(ps, ps[first].Freq)
		if ps[first].Freq >= harmBins*binHz || !slices.ContainsFunc(ps, func(p Peak) bool {
			return p.Harm == 0 && p.Freq > ps[first].Freq && p.DB > ps[first].DB-harmStrongDB
		}) {
			return thd
		}
	}
	for i := range ps {
		ps[i].Harm = 0
	}
	return THD{Fund: -1, Pct: math.NaN(), DB: math.NaN()}
}

// A peak is a harmonic within 1.5 bins of a multiple: of a fundamental under
// harmBins bins that is a quarter of all places and more. harmStrongDB under
// the fundamental at most, a peak between the multiples is of the signal.
const (
	harmBins     = 12
	harmStrongDB = 12
)

// belowRBW marks a peak nearer DC than the spectrum resolves.
const belowRBW = "< RBW"

// harmName is a peak's harmonic tag: "H3"; belowRBW where the resolution
// bandwidth rbwHz can place no tone.
// TRLC-LINKS: REQ-DSO-216
func harmName(p Peak, rbwHz float64) string {
	if p.Freq < rbwHz {
		return belowRBW
	}
	if p.Harm < 1 {
		return ""
	}
	return join("H", itoa(p.Harm))
}

// specWindow is the stretch of the peak list the table shows: its first
// index and length, specTableRows peaks at most, around the marker's row
// (between peaks: around the nearest one) so Adjust stepping past the
// table's edge brings the next peaks into view.
// TRLC-LINKS: REQ-DSO-216
func specWindow(peaks []Peak, f float64, row int, mk bool) (i0, n int) {
	n = min(len(peaks), specTableRows)
	if len(peaks) <= n {
		return 0, n
	}
	at := row
	if at < 0 && mk {
		best := math.Inf(1)
		for i, p := range peaks {
			if d := math.Abs(p.Freq - f); d < best {
				best, at = d, i
			}
		}
	}
	at = max(at, 0)
	return clampInt(at-(specTableRows/2-1), 0, len(peaks)-n), n
}

// specPane builds the SPECTRUM pane.
// TRLC-LINKS: REQ-DSO-216
func (c *Controller) specPane(s *sv) *wsview.SpecPane {
	u := &s.ui
	p := &wsview.SpecPane{BodeIdx: -1, BodeRef: -1, Ch: s.fftSrc}
	p.Title = "SPECTRUM"
	p.Again = againText(s, wsview.Spectrum, viewName(nextSpecView(s.viewMode)))
	if s.viewMode == viewBode {
		c.bodePane(s, p)
		if c.texts().frame { // the frame's title says Bode
			p.Caption = upperFirst(strings.TrimPrefix(p.Caption, "BODE  "))
		}
		return p
	}
	c.amu.Lock()
	a := &c.ana
	ok := a.specOK
	f, db, row, mk := specMarker(u, a)
	peaks := a.peaks // a frame's list: replaced whole by the next, never changed in place
	sp, thd, floor := a.spec, a.thd, a.floorDBV
	c.amu.Unlock()
	kind := "FFT"
	switch s.viewMode {
	case viewSpectrogram:
		kind, p.Heat = "SPGM", true
	case viewFFT:
	default:
		kind = "FFT (view " + viewName(s.viewMode) + ")"
	}
	t := c.texts()
	p.Right = "S/DIV: span"
	if !ok {
		p.Caption = fmt.Sprintf("%s C%d  waiting for a sampled frame", kind, s.fftSrc+1)
		if t.frame {
			p.Caption = fmt.Sprintf("CH%d · waiting for a sampled frame", s.fftSrc+1)
		}
		p.Empty = "No spectrum: the frame on screen has no samples (roll or envelope)"
	} else {
		p.Caption = specCaption(s, t, kind, sp, floor)
	}
	p.TimeLabel = "TIME"
	if s.zoom > 1 {
		p.TimeLabel = fmt.Sprintf("TIME (ZOOM %dx; FFT: all)", s.zoom)
	}
	p.Head = [4]string{"FREQ", "LEVEL", "VS TOP", "HARM"}
	if t.frame {
		p.Head = [4]string{"Frequency", "Level", "Relative", "Harmonic"}
	}
	i0, n := specWindow(peaks, f, row, mk)
	p.Rows = make([]wsview.SpecRow, 0, n)
	for i := i0; i < i0+n; i++ {
		q := peaks[i]
		rel := "0dB"
		if q.RelDB != 0 || t.frame {
			rel = t.dB(q.RelDB, "dB")
		}
		p.Rows = append(p.Rows, wsview.SpecRow{
			Num: i + 1, Freq: t.q(q.Freq, "Hz"), Level: t.dB(q.DB, "dBV"),
			Rel: rel, Harm: harmName(q, sp.RBWHz), Sel: i == row,
		})
	}
	if ok && len(peaks) == 0 {
		p.Empty = "No peaks above the noise floor"
	}
	top := topPeak(peaks)
	p.Readout = make([]wsview.Span, 0, 5)
	if top >= 0 {
		p.Readout = append(p.Readout, wsview.Span{Text: join("top ", t.q(peaks[top].Freq, "Hz")), Col: wsview.Text},
			wsview.Span{Text: join("    ", t.dB(peaks[top].DB, "dBV")), Col: wsview.Text})
		th := "THD ---"
		if !math.IsNaN(thd.Pct) {
			th = join("THD ", fixed(thd.Pct, 1), "% (", itoa(thd.N), "h)")
		}
		p.Readout = append(p.Readout, wsview.Span{Text: th, Col: wsview.Text})
	}
	if ok && sp.EffNyq > 0 {
		p.Readout = append(p.Readout, wsview.Span{Text: join("fs ", t.q(2*sp.EffNyq, "Sa/s")), Col: wsview.Dim})
	}
	if len(peaks) > n {
		p.Readout = append(p.Readout, wsview.Span{Text: join("peaks ", itoa(i0+1), "-", itoa(i0+n), " of ", itoa(len(peaks))), Col: wsview.Dim})
	}
	if mk && top >= 0 {
		p.HasMark, p.MarkHz, p.MarkRel = true, f, db-peaks[top].DB
		harm := ""
		if row >= 0 {
			harm = harmName(peaks[row], sp.RBWHz)
		}
		specMarkText(u, t, p, f, db, harm)
	}
	p.Tool = toolLine(s, adjustSegs(s)...)
	if t.frame { // the range at the right end, the knob that sets it among the knobs
		specFrameSpan(s, p, ok, sp.SpanHz)
	}
	return p
}

// specMarkText writes the marker at f (db; harm its harmonic's name, "" none)
// on the plot and in the pane's marker line, against the reference where one
// is set.
// TRLC-LINKS: REQ-DSO-216
func specMarkText(u *uiState, t texts, p *wsview.SpecPane, f, db float64, harm string) {
	p.MarkText = join("M ", t.q(f, "Hz"), " ", t.dB(db, "dBV"))
	m := join("MKR ", t.q(f, "Hz"), "  ", t.dB(db, "dBV"))
	if t.frame { // the table names the peak: the line reads the marker
		m = join(t.q(f, "Hz"), "  ", t.dB(db, "dBV"))
		p.MarkText = t.q(f, "Hz")
	}
	if harm != "" {
		m = join(m, "  ", harm)
	}
	if !u.specFSet && !t.frame {
		m += "  (largest peak)"
	}
	if u.specRefSet {
		p.HasRef, p.RefHz = true, u.specRef
		df, dl := t.dq(f-u.specRef, "Hz"), t.dB(db-u.specRefDB, "dB")
		if t.frame {
			m = join("Δ ", df, "  ", dl)
		} else {
			m = fmt.Sprintf("MKR %s  %s   D %s  %s", t.q(f, "Hz"), t.dB(db, "dBV"), df, dl)
		}
	}
	p.Marker = m
}

// specFrameSpan is what the instrument frame adds: the range at the right end,
// the knob that sets it among the knobs.
// TRLC-LINKS: REQ-DSO-216, REQ-DSO-311
func specFrameSpan(s *sv, p *wsview.SpecPane, ok bool, spanHz float64) {
	zoomed := s.zoom > 1 && s.viewMode == viewFFT
	if p.Right = ""; ok {
		p.Right = join("0–", qty(spanHz, "Hz", 3))
		if zoomed {
			lo, hi := specBand(spanHz, s.zoom, s.zoomOff)
			p.Right = join(qty(lo, "Hz", 3), " – ", qty(hi, "Hz", 3))
		}
	}
	turn, push := "Span", jobZoom
	if zoomed {
		turn, push = labelZoom, "zoom off"
	}
	p.Tool = append(p.Tool, wsview.Seg{Key: "S/DIV", Job: turn})
	if s.viewMode == viewFFT {
		p.Tool = append(p.Tool, wsview.Seg{Key: ctlPush, Job: push})
	}
}

// specBand is the stretch of a span the zoomed FFT shows, as the plot takes
// it from the horizontal zoom (its factor and pan).
// TRLC-LINKS: REQ-DSO-216
func specBand(spanHz float64, zoom int, off float64) (lo, hi float64) {
	w := spanHz / float64(max(zoom, 1))
	lo = clampF((0.5+off)*spanHz-w/2, 0, spanHz-w)
	return lo, lo + w
}

// specZoom is the S/DIV push on the FFT: zoom onto the marker, from 0 Hz and
// wide enough for its harmonics where that shows it, else centred on it;
// again: the whole span. It reports false where there is no marker to zoom on.
// TRLC-LINKS: REQ-DSO-213, REQ-DSO-216
func (c *Controller) specZoom(s *sv) bool {
	if s.zoom > 1 {
		return false // the plain push: zoom off
	}
	c.amu.Lock()
	f, _, _, mk := specMarker(&s.ui, &c.ana)
	ok, span := c.ana.specOK, c.ana.spec.SpanHz
	c.amu.Unlock()
	if !ok || !mk || !(span > 0) || !(f > 0) {
		return false
	}
	z := zoomFactors[1]
	for _, k := range zoomFactors[1:] {
		if span/float64(k) >= 10*f {
			z = k
		}
	}
	centre := f / span
	if w := 1 / float64(z); f < 0.9*w*span {
		centre = w / 2
	}
	_ = c.setZoom(z) // one of the offered zooms
	_ = c.setZoomOff(centre - 0.5)
	c.toast(fmt.Sprintf("Zoom %dx on %s", z, c.texts().q(f, "Hz")), 1400*time.Millisecond)
	return true
}

// specCaption is SPECTRUM's caption: the source, its span, the window
// with its resolution bandwidth, and the noise floor.
// TRLC-LINKS: REQ-DSO-216
func specCaption(s *sv, t texts, kind string, sp framecalc.Spec, floor float64) string {
	rbw := t.q(sp.RBWHz, "Hz")
	if s.viewMode == viewSpectrogram && sp.N >= 2*framecalc.RowFFT { // a row a 2048-point stretch of the record
		row := t.q(sp.RBWHz*float64(sp.N/framecalc.RowFFT), "Hz")
		rbw += choose(t.frame, " · rows "+row, " (rows "+row+")") // a line may end before a fact, not inside a bracket
	}
	if t.frame {
		lvl := fixed(floor, 0)
		if strings.HasPrefix(lvl, "-") {
			lvl = join("−", lvl[1:])
		}
		return join("CH", itoa(s.fftSrc+1), " · ", sp.Win.Name(), " · RBW ", rbw, " · floor ", lvl, " dBV")
	}
	return fmt.Sprintf("%s C%d  span 0-%s  %s RBW %s  floor %.0fdBV", kind, s.fftSrc+1, si(sp.SpanHz, "Hz"), sp.Win.Name(), rbw, uimodel.ZeroAt(floor, 0))
}

// bodePane fills the pane with the Bode sweep around the marker.
// TRLC-LINKS: REQ-DSO-216
func (c *Controller) bodePane(s *sv, p *wsview.SpecPane) {
	pts := c.bodePoints()
	u := &s.ui
	p.Bode = true
	p.TimeLabel = "INPUTS"
	t := c.texts()
	p.Head = [4]string{"FREQ", "GAIN", "PHASE", ""}
	if t.frame {
		p.Head = [4]string{"Frequency", "Gain", "Phase", "Point"}
	}
	if len(pts) == 0 {
		p.Caption = fmt.Sprintf("BODE  sweeping the source (ref C%d, DUT C%d)...", s.chOf(s.st.BodeRef)+1, s.chOf(s.st.BodeDut)+1)
		p.Empty = "Sweeping..."
		if why := s.st.BodeWhy; why != "" { // a capture gave no point: say why
			p.Empty = "No point: " + why
		}
	} else {
		bodeSweep(s, t, p, pts)
	}
	delta := "delta"
	if u.bodeRef >= 0 {
		delta = "delta off"
	}
	p.Tool = toolLine(s, wsview.Seg{Key: ctlAdjust, Job: "point"}, wsview.Seg{Key: ctlPush, Job: delta})
}

// bodeSweep fills the Bode pane from the sweep's points: the rows around
// the marker, the start, peak and -3 dB readouts, and the marker's line.
// TRLC-LINKS: REQ-DSO-216
func bodeSweep(s *sv, t texts, p *wsview.SpecPane, pts []engine.BodePoint) {
	p.Caption = fmt.Sprintf("BODE  ref C%d, DUT C%d  %d %s", s.chOf(s.st.BodeRef)+1, s.chOf(s.st.BodeDut)+1, len(pts), plural(len(pts), "point"))
	if t.frame {
		p.Caption = fmt.Sprintf("Ref CH%d, DUT CH%d · %d %s", s.chOf(s.st.BodeRef)+1, s.chOf(s.st.BodeDut)+1, len(pts), plural(len(pts), "point"))
	}
	if why := s.st.BodeWhy; why != "" {
		p.Caption += "  - " + why
	}
	p.Right = t.q(pts[0].FreqHz, "Hz") + ".." + t.q(pts[len(pts)-1].FreqHz, "Hz")
	if t.frame {
		p.Right = qty(pts[0].FreqHz, "Hz", 3) + " – " + qty(pts[len(pts)-1].FreqHz, "Hz", 3)
	}
	mi := bodeIndex(&s.ui, len(pts))
	p.BodeIdx = mi
	if s.ui.bodeRef >= 0 && s.ui.bodeRef < len(pts) {
		p.BodeRef = s.ui.bodeRef
	}
	i0 := clampInt(mi-3, 0, max(0, len(pts)-7))
	for r := 0; r < 7 && i0+r < len(pts); r++ {
		q := pts[i0+r]
		p.Rows = append(p.Rows, wsview.SpecRow{
			Num: i0 + r + 1, Freq: t.q(q.FreqHz, "Hz"),
			Level: t.dB(q.GainDB, "dB"), Rel: t.deg(q.PhaseDeg), Sel: i0+r == mi,
		})
	}
	pk, f3 := 0, -1
	for i := range pts {
		if pts[i].GainDB > pts[pk].GainDB {
			pk = i
		}
	}
	for i := 1; i < len(pts); i++ {
		if pts[i].GainDB < pts[0].GainDB-3 {
			f3 = i
			break
		}
	}
	p.Readout = append(p.Readout,
		wsview.Span{Text: fmt.Sprintf("start %.1fdB", uimodel.ZeroAt(pts[0].GainDB, 1)), Col: wsview.Text},
		wsview.Span{Text: fmt.Sprintf("peak %.1fdB %s", uimodel.ZeroAt(pts[pk].GainDB, 1), si(pts[pk].FreqHz, "Hz")), Col: wsview.Text})
	if f3 >= 0 {
		p.Readout = append(p.Readout, wsview.Span{Text: "-3dB near " + si(pts[f3].FreqHz, "Hz"), Col: wsview.Text})
	} else {
		p.Readout = append(p.Readout, wsview.Span{Text: "-3dB ---", Col: wsview.Text})
	}
	m := pts[mi]
	line := fmt.Sprintf("MKR %s  %s  %s", t.q(m.FreqHz, "Hz"), t.dB(m.GainDB, "dB"), t.deg(m.PhaseDeg))
	if t.frame {
		line = t.q(m.FreqHz, "Hz") + "  " + t.dB(m.GainDB, "dB") + "  " + t.deg(m.PhaseDeg)
	}
	if p.BodeRef >= 0 {
		r := pts[p.BodeRef]
		d := t.dq(m.FreqHz-r.FreqHz, "Hz") + "  " + t.dB(m.GainDB-r.GainDB, "dB") + "  " + t.deg(m.PhaseDeg-r.PhaseDeg)
		if t.frame {
			line = "Δ " + d
		} else {
			line += "   D " + d
		}
	}
	p.Marker = line
	p.HasMark, p.MarkHz = true, m.FreqHz
	p.MarkText = "M " + t.q(m.FreqHz, "Hz") + " " + t.dB(m.GainDB, "dB")
	if t.frame {
		p.MarkText = t.q(m.FreqHz, "Hz")
	}
}

// nextSpecView is SPECTRUM again: FFT, spectrogram, Bode, SOUND, FFT.
// TRLC-LINKS: REQ-DSO-216, REQ-DSO-273
func nextSpecView(v int) int {
	switch v {
	case viewFFT:
		return viewSpectrogram
	case viewSpectrogram:
		return viewBode
	case viewBode:
		return viewSound
	}
	return viewFFT
}
