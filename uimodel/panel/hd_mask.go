// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"slices"
	"strings"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// ---- Mask ----

// hdMaskBand is what is kept of the mask from picture to picture: the engine's,
// read once for each mask, and the failure that stopped its test.
type hdMaskBand struct {
	made      bool
	gen       uint64
	mask      *engine.Mask
	msg       string
	built, of int

	failOf   hdFailKey
	failedAt [2]float64

	leftOf hdLeftKey
	onOf   hdMaskOnKey
	on     *engine.Mask // the mask on the codes of the record shown
	left   []touchui.MaskSide
}

// hdLeftKey is what the columns that left the mask depend on.
type hdLeftKey struct {
	key    frameKey
	gen    uint64
	window [2]float64
	pos    float64
	invert bool
}

// hdFailKey is what the place of a failure depends on.
type hdFailKey struct {
	key   frameKey
	gen   uint64
	fails int64
}

// maskFails are the captures that failed, the newest last.
// TRLC-LINKS: REQ-DSO-403
func (c *Controller) maskFails() []engine.MaskFail {
	switch e := c.eng.(type) {
	case interface{ MaskFails() []engine.MaskFail }:
		return e.MaskFails()
	case interface{ frameMask() *engine.FrameMask }:
		if m := e.frameMask(); m != nil {
			return m.MaskFails()
		}
	}
	return nil
}

// hdMaskEnds is how many columns at either end of the window the mask test
// leaves out (engine.FrameMask): no band is shown there.
const hdMaskEnds = 2

// theMask is the mask that is set, nil without one.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-416
func (h *hdFill) theMask() *engine.Mask {
	b, st := &h.u.cache.mask, &h.s.st
	if !st.MaskSet {
		b.made, b.mask = false, nil
		return nil
	}
	if b.made && b.gen == st.MaskGen {
		return b.mask
	}
	b.made, b.gen, b.mask = true, st.MaskGen, h.c.maskNow()
	if k := b.mask; k != nil && (len(k.Lo) != len(k.Hi) || k.WinCols <= 0) {
		b.mask = nil
	}
	return b.mask
}

// maskOn is mask k on the codes of the record shown (engine.Mask.On).
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-015
func (h *hdFill) maskOn(k *engine.Mask) *engine.Mask {
	if k.Ch < 0 || k.Ch >= len(h.f.Traces) {
		return k
	}
	t, probe, b := &h.f.Traces[k.Ch], h.s.probe[h.s.chOf(k.Ch)], &h.u.cache.mask
	if key := (hdMaskOnKey{k, t.Scale, t.Probe, probe}); b.on == nil || b.onOf != key {
		b.onOf = key
		b.on, _ = k.On(t, h.c.fe.Ladder(k.Ch), probe)
	}
	return b.on
}

// hdMaskOnKey is what maskOn depends on.
type hdMaskOnKey struct {
	of         *engine.Mask
	taken      sample.Scale
	own, probe float64
}

// maskChannel is the channel that is tested: the mask's own, and before there
// is one the trigger's source, around which it is built.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-408
func (h *hdFill) maskChannel() int {
	if k := h.theMask(); k != nil && !h.s.maskBusy {
		return h.s.chOf(k.Ch)
	}
	return h.s.chOf(h.s.st.TrigSource)
}

// mask fills the mask test.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) mask() {
	m, s := &h.v.Mask, h.s
	m.Channel = h.maskChannel()
	m.Failed = uint64(max(s.st.MaskFail, 0))
	m.Tested = uint64(max(s.st.MaskPass+s.st.MaskFail, 0))
	switch {
	case s.maskBusy:
		m.Phase = touchui.MaskBuilding
		m.Built, m.Of = h.maskProgress()
		if g := h.c.maskGrown.Load(); g != nil && h.f != nil {
			h.maskBand(h.maskOn(g.mask))
		}
		return
	case !s.st.MaskSet:
		m.Phase = touchui.MaskNone
		return
	case s.st.MaskStopped:
		m.Phase = touchui.MaskFailed
	case s.st.MaskMode == 0:
		m.Phase = touchui.MaskPaused
	default:
		m.Phase = touchui.MaskTesting
	}
	k := h.theMask()
	if k == nil || h.f == nil {
		return
	}
	k = h.maskOn(k)
	h.maskBand(k)
	compared := m.Phase == touchui.MaskTesting && s.st.MaskWhy == ""
	if m.Phase == touchui.MaskFailed {
		m.FailedAt = h.failedAt(k)
		compared = m.FailedAt != [2]float64{}
	}
	if compared && len(m.Low) > 0 {
		m.Left = append(m.Left, h.leftMask(k)...)
	}
}

// leftMask is, for each column of the band, where the record that is shown lies
// outside it. A column is compared with the band a sample wider than itself:
// the engine places a record on the mask to a sample, and one that passed must
// not be marked.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-404
func (h *hdFill) leftMask(k *engine.Mask) []touchui.MaskSide {
	b, m, w := &h.u.cache.mask, h.maskMap(k), h.v.Window
	key := hdLeftKey{h.key, h.s.st.MaskGen, w, h.s.st.TrigPosFrac, m.invert}
	if b.leftOf == key && len(b.left) > 0 {
		return b.left
	}
	b.leftOf, b.left = key, append(b.left[:0], make([]touchui.MaskSide, hdMaskCols)...)
	var tr *sample.Trace
	for i := range h.f.Traces {
		if h.f.Traces[i].Ch == k.Ch {
			tr = &h.f.Traces[i]
		}
	}
	if tr == nil || tr.Unread || !m.ok {
		return b.left
	}
	n := float64(max(h.g.valid, 1))
	first, step := w[0]*n, (w[1]-w[0])*n/hdMaskCols
	above, below := touchui.MaskAbove, touchui.MaskBelow
	if m.invert {
		above, below = below, above
	}
	for i := range b.left {
		p, q := first+float64(i)*step, first+float64(i+1)*step
		from, to := max(int(p), int(math.Ceil(m.from)), 0), min(max(int(math.Ceil(q)), int(p)+1), int(m.to), h.g.valid)
		lo, hi, ok := m.codes(math.Floor(p)-1, math.Ceil(q)+1)
		if !ok {
			continue
		}
		for s := from; s < to; s++ {
			if c := tr.Format.Code8(tr.Word(s)); c > hi {
				b.left[i] |= above
			} else if c < lo {
				b.left[i] |= below
			}
		}
	}
	return b.left
}

// maskProgress is how many captures a build has, and of how many.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) maskProgress() (built, of int) {
	if g := h.c.maskGrown.Load(); g != nil {
		return g.got, g.of
	}
	b := &h.u.cache.mask
	if b.msg != h.s.maskMsg {
		b.msg = h.s.maskMsg
		b.built, b.of = hdProgress(h.s.maskMsg)
	}
	if b.of == 0 {
		return b.built, h.s.maskN
	}
	return b.built, b.of
}

// hdMaskMap is how the mask lies on the record that is shown: it stands at the
// trigger, whatever the trigger's place on the screen is now, and is read
// through time where the record is sampled otherwise.
type hdMaskMap struct {
	k          *engine.Mask
	ratio, at  float64 // mask columns a sample; the trigger's column
	edge       float64 // the trigger's sample
	from, to   float64 // the samples that are tested
	z, shift   float64 // divisions a code, and above the centre
	invert, ok bool
}

// maskMap places the mask; not ok when it was made for another time/div and is
// compared with nothing now.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-404
func (h *hdFill) maskMap(k *engine.Mask) (m hdMaskMap) {
	s, f := h.s, h.f
	win := h.g.winCols
	if win <= 0 || win > h.g.valid {
		win = h.g.valid
	}
	if win <= 0 || k.TdivS > 0 && f.Snapshot.TdivS > 0 && k.TdivS != f.Snapshot.TdivS || h.g.edgeX < 0 {
		return m
	}
	ch := s.chOf(k.Ch)
	m = hdMaskMap{k: k, ratio: 1, edge: h.g.edgeX, invert: s.hasInv && s.inv[ch], ok: true}
	m.z, m.shift = placed(f, s, ch)                        // on the trace of the record it is laid on
	if s.cpl[ch] == dsp.CoupleAC && k.Ch < len(f.Traces) { // drawn about its mean, where its scale has its zero
		m.shift -= (engine.MaskTaken(&f.Traces[k.Ch]).Scale.Zero - sample.Mid8) * m.z
	}
	pos := s.st.TrigPosFrac
	if math.IsNaN(pos) || pos < 0 || pos > 1 {
		pos = .5
	}
	m.at = float64(k.WinCols) * choose(k.PosOK, k.PosFrac, pos)
	if k.SampleS > 0 && h.g.sampleS > 0 {
		m.ratio = h.g.sampleS / k.SampleS
	}
	left := h.g.edgeX - float64(win)*pos
	m.from, m.to = left+hdMaskEnds, left+float64(win)-hdMaskEnds
	return m
}

// codes are the mask's bounds between the samples a and b; false where it has
// none.
// TRLC-LINKS: REQ-DSO-403
func (m *hdMaskMap) codes(a, b float64) (lo, hi uint8, ok bool) {
	if b <= m.from || a >= m.to {
		return 0, 0, false
	}
	p, q := (a-m.edge)*m.ratio+m.at, (b-m.edge)*m.ratio+m.at
	i, j := int(math.Floor(p+1e-6)), int(math.Ceil(q-1e-6))
	if j = max(j, i+1); i < 0 || j > min(m.k.WinCols, len(m.k.Lo)) {
		return 0, 0, false
	}
	lo, hi = slices.Min(m.k.Lo[i:j]), slices.Max(m.k.Hi[i:j])
	return lo, hi, lo > 0 || hi < 255 // a column that no capture had passes everything
}

// hdMaskCols is how many columns the band has over the plot.
const hdMaskCols = 1000

// maskBand gives the view the mask over its window, in divisions; a column
// without one has its low above its high.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-404, REQ-DSO-416
func (h *hdFill) maskBand(k *engine.Mask) {
	m, w := h.maskMap(k), h.v.Window
	if !m.ok || !(w[1] > w[0]) {
		return
	}
	out := &h.v.Mask
	n, first := float64(max(h.g.valid, 1)), w[0]
	step := (w[1] - w[0]) / hdMaskCols
	for i := range hdMaskCols {
		at := first + float64(i)*step
		lo, hi, ok := m.codes(at*n, (at+step)*n)
		if !ok {
			out.Low, out.High = append(out.Low, 1), append(out.High, 0)
			continue
		}
		a, b := (float64(lo)-sample.Mid8)*m.z+m.shift, (float64(hi)-sample.Mid8)*m.z+m.shift
		if m.invert {
			a, b = -b, -a
		}
		out.Low, out.High = append(out.Low, float32(a)), append(out.High, float32(b))
	}
}

// failedAt is the part of the record that left the mask and stopped the test:
// from the first sample outside to the last one of the same excursion. It is
// empty when another record is shown.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-416
func (h *hdFill) failedAt(k *engine.Mask) [2]float64 {
	b := &h.u.cache.mask
	key := hdFailKey{h.key, h.s.st.MaskGen, h.s.st.MaskFail}
	if b.failOf == key {
		return b.failedAt
	}
	b.failOf, b.failedAt = key, [2]float64{}
	fails := h.c.maskFails()
	if len(fails) == 0 {
		return b.failedAt
	}
	last := &fails[len(fails)-1]
	m, codes := h.maskMap(k), h.f.Codes8(k.Ch)
	at := last.First + last.FailSample
	if !m.ok || at < 0 || at >= len(codes) || math.Abs(float64(last.First)+last.EdgeX-h.g.edgeX) > 1e-6 || int(codes[at]) != last.FailCode {
		return b.failedAt // another record is on the screen
	}
	end, gap := at, max(h.g.winCols/200, 2) // noise takes a sample back in between
	for i := at; i < len(codes) && i-end <= gap; i++ {
		if lo, hi, ok := m.codes(float64(i), float64(i+1)); ok && (codes[i] < lo || codes[i] > hi) {
			end = i
		}
	}
	b.failedAt = [2]float64{h.part(float64(at)), h.part(float64(end + 1))}
	return b.failedAt
}

// hdProgress reads "38/64" at the end of the panel's word on a build, the one
// place it is kept.
// TRLC-LINKS: REQ-DSO-403
func hdProgress(msg string) (got, of int) {
	msg = msg[strings.LastIndexByte(msg, ' ')+1:]
	a, b, ok := strings.Cut(msg, "/")
	num := func(t string) (n int) {
		for _, c := range t {
			if c < '0' || c > '9' || n > 1e6 {
				ok = false
				return 0
			}
			n = 10*n + int(c-'0')
		}
		return n
	}
	got, of = num(a), num(b)
	if !ok || of == 0 {
		return 0, 0
	}
	return got, of
}

// maskNote is why the captures of now are not compared with the mask, and what
// helps; "" when they are. A verdict on captures before would be believed of the
// trace on the screen.
// TRLC-LINKS: REQ-DSO-014, REQ-DSO-403
func (h *hdFill) maskNote() (note [2]string) {
	const again = "Build new"
	ch := allChans[h.v.Mask.Channel].t
	switch engine.MaskSkip(h.s.st.MaskWhy) {
	case "":
		return note
	case engine.MaskSkipChannel:
		return [2]string{join(ch, " is not captured"), "Switch it on"}
	case engine.MaskSkipAverage:
		return [2]string{"Averaging is on", "Switch it off"}
	case engine.MaskSkipRoll:
		return [2]string{"The trace rolls", "Time/div too long"}
	case engine.MaskSkipNoTrig:
		return [2]string{"No trigger", "Waits for one"}
	case engine.MaskSkipCoupling:
		return [2]string{join(ch, " coupling changed"), again}
	case engine.MaskSkipTrigger:
		return [2]string{"Trigger changed", again}
	case engine.MaskSkipTimebase:
		return [2]string{"Time/div changed", again}
	case engine.MaskSkipWindow:
		return [2]string{"Delay too long", "Set it nearer to 0"}
	}
	return [2]string{"Settings changed", again}
}

// extraMask is the verdict, from the counts beside it.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) extraMask(x *touchui.Extra) {
	m := &h.v.Mask
	switch m.Phase {
	case touchui.MaskNone:
		x.ID, x.Badge, x.Title, x.Colour = "mask", hdBadges[m.Channel], "Mask test", hdChanTokens[m.Channel]
		x.Word, x.Note = "No mask", [2]string{"Nothing is tested", "Tap: Build new"}
		return
	case touchui.MaskBuilding: // the run cell says how far it is
		x.Word = "–"
	case touchui.MaskPaused:
		x.Word = "Paused"
	case touchui.MaskTesting, touchui.MaskFailed:
		switch {
		case m.Failed > 0:
			x.Word, x.Bad = "Failed", true
		case m.Tested > 0:
			x.Word = "Passing"
		case h.s.st.MaskSkip > 0: // none can be compared: another trigger or time/div
			x.Word = "Skipping"
		default:
			x.Word = "No captures yet"
		}
	}
	x.ID, x.Badge, x.Title, x.Colour = "mask", hdBadges[m.Channel], "Mask test", hdChanTokens[m.Channel]
	why := ""
	if m.Phase == touchui.MaskBuilding {
		why = "is being built"
	}
	if m.Phase == touchui.MaskTesting && h.s.st.Running {
		if note := h.maskNote(); note[0] != "" {
			x.Word, x.Note, x.Bad = "Not testing", note, false
		} else if h.s.st.MaskCut {
			x.Note = [2]string{"Part of it is off range", "The rest is tested"}
		}
	}
	count := func(id string, n uint64) touchui.Value {
		v := h.difference(id, float64(n), "", why)
		v.Digits = hdDigitsCount
		return v
	}
	x.Values[0] = touchui.Labelled{Label: "Failures", Value: count("mask.failed", m.Failed)}
	x.Values[1] = touchui.Labelled{Label: "Passes", Value: count("mask.passed", m.Tested-m.Failed)}
	if n := h.s.st.MaskSkip; n > 0 && why == "" {
		x.Values[2] = touchui.Labelled{Label: "Skipped", Value: count("mask.skipped", uint64(n))}
	}
}
