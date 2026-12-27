// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel"
)

// RefCols is a reference's width: the points it is stored at, one per
// column of an 800-column plot; a renderer stretches them across its own.
const RefCols = 800

// refWave is a saved snapshot of the channels as they were drawn, overlaid
// dim for comparison (parity with the web REF A/B): the RefCols points of the
// screen at the save — the bench "save a good trace, tweak, compare". It keeps
// the volts and the times it was saved at: Vdiv/Off are each channel's analog
// V/div and offset then, tdiv and posFrac the timebase and the trigger's place,
// so a later change of either redraws it at the same volts and times.
// TRLC-LINKS: REQ-DSO-138
type refWave struct {
	cs        [maxChans][]uint8 // each channel's columns, nil for one it did not hold
	vdiv, off [maxChans]float64
	tdiv      float64           // the timebase it was stored at
	posFrac   float64           // where the trigger sat across the screen then
	probe     [maxChans]float64 // each channel's probe factor then (1 without a front end)
	cpd       [maxChans]float64 // each channel's codes a division then (0: defaultCodesPerDiv)
	has       bool
	show      bool
	own       bool     // drawn at the scale and place it was stored at, not at its channel's (the touch layout)
	setup     cmpSetup // the setup it was stored at, for AUTO in COMPARE
	gen       uint64   // names this store (a web page reloads the slot when it changes)
	at        time.Time
}

// RefExport is uimodel.RefExport.
type RefExport = uimodel.RefExport

// ChanValues is uimodel.ChanValues.
type ChanValues = uimodel.ChanValues

// RefSetup is uimodel.RefSetup.
type RefSetup = uimodel.RefSetup

// RefTag is uimodel.RefTag.
type RefTag = uimodel.RefTag

// RefWave is the render-side view of a saved reference.
// TRLC-LINKS: REQ-DSO-138
type RefWave struct {
	Ch        [maxChans][]uint8 // per channel: RefCols display codes, nil if the channel was absent
	Vdiv, Off [maxChans]float64 // per channel: analog V/div and offset volts at the save
	Probe     [maxChans]float64 // per channel: the probe factor at the save
	TdivS     float64           // the time/div at the save
	PosFrac   float64           // where the trigger sat across the screen then
	Show      bool
}

// captureRef snapshots the current screen into reference slot (0=A, 1=B):
// the same window the LCD draws (trigger at the trigger position, one point
// per column), not the frame's record from its start. Saving a stopped full
// record kept its first samples, which the overlay then drew as a flat line.
// Nothing is stored of a capture made before the last change of a running
// scope's settings: its codes are no volts at the scale of now.
// TRLC-LINKS: REQ-DSO-138
func (c *Controller) captureRef(slot int) error {
	err := errors.New("no frame to store")
	if c.frameFn == nil || slot < 0 || slot > 1 {
		return err
	}
	st := c.eng.Snapshot()
	c.frameFn(func(f *sample.Frame) {
		switch {
		case f != nil && st.Running && otherCapture(&st, f):
			err = errors.New("still acquiring at these settings: store again")
		case c.captureRefFrom(f, slot):
			err = nil
		}
	})
	return err
}

// captureRefFrom stores frame f's screen into reference slot (0=A, 1=B); the
// master stores the averaged frame it is handed, inside the frame lock. It
// reports whether the frame could be stored.
// TRLC-LINKS: REQ-DSO-138, REQ-DSO-218
func (c *Controller) captureRefFrom(f *sample.Frame, slot int) bool {
	if slot < 0 || slot > 1 {
		return false
	}
	st := c.eng.Snapshot()
	r := refWave{has: true, show: true, tdiv: st.TdivS}
	var cpl [maxChans]int
	for ch := range c.nch {
		r.vdiv[ch], r.probe[ch] = 1, 1
	}
	if c.fe != nil {
		for ch := range c.nch {
			r.vdiv[ch] = c.fe.RangeV(ch)
			r.probe[ch] = hal.ProbeFactor(c.fe.ProbeFactor(ch))
			cpl[ch] = c.fe.Coupling(ch)
			if cpl[ch] == dsp.CoupleDC { // as the HUD draws it: a coupled trace about the centre
				r.off[ch] = c.lv.OffsetIn(ch, st)
			}
		}
	}
	posFrac := st.TrigPosFrac
	if !(posFrac >= 0 && posFrac <= 1) {
		posFrac = .5
	}
	if f == nil || f.Codes8Len() == 0 || f.Flags.Has(sample.Envelope) {
		return false
	}
	valid := min(max(f.Len(), 1), f.Codes8Len())
	win := f.WinPoints
	if win <= 0 || win > valid {
		win = valid
	}
	if f.Snapshot.TdivS > 0 { // the screen of the record's own time/div, whatever is set since
		r.tdiv = f.Snapshot.TdivS
	}
	xc := f.TriggerAt
	if xc < 0 {
		xc = float64(valid) / 2
	}
	left := xc - float64(win)*posFrac
	r.posFrac = posFrac
	for ch := range c.nch {
		if ch < len(f.Traces) {
			r.cpd[ch] = codesPerDiv8(&f.Traces[ch])
			c.refTaken(f, &r, ch, cpl[ch])
		}
		if ch < len(f.Traces) && f.Traces[ch].Unread { // no samples: its line is nobody's signal
			continue
		}
		if codes := f.Codes8(ch); len(codes) >= valid {
			r.cs[ch] = screenColumns(dsp.CoupleDisplay(codes[:valid], cpl[ch]), left, win, f.Flags.Has(sample.Interp))
		}
	}
	r.setup = c.takeSetup()
	r.at = c.now()
	c.mu.Lock()
	c.refGen++
	r.gen = c.refGen
	r.own = c.refs[slot].own
	c.refs[slot] = r
	c.mu.Unlock()
	return true
}

// refTaken gives reference r of frame f the scale and offset channel ch was
// taken with: its volts, whatever was set since.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-138
func (c *Controller) refTaken(f *sample.Frame, r *refWave, ch, cpl int) {
	if !(r.cpd[ch] > 0) {
		return
	}
	vpc, off := r.vdiv[ch]/r.cpd[ch]*r.probe[ch], r.off[ch]*r.probe[ch]
	v, o := c.takenScale(f, ch, r.probe[ch], vpc, off)
	if v == vpc && o == off {
		return
	}
	r.vdiv[ch] = v * r.cpd[ch] / r.probe[ch]
	if cpl == dsp.CoupleDC {
		r.off[ch] = o / r.probe[ch]
	}
}

// codesPerDiv is channel ch's codes a division at the store.
// TRLC-LINKS: REQ-DSO-138
func (r *refWave) codesPerDiv(ch int) float64 {
	if r.cpd[ch] > 0 {
		return r.cpd[ch]
	}
	return defaultCodesPerDiv
}

// screenColumns samples sig at the LCD trace's column positions (drawTrace):
// the record's nearest end beyond it, linear interpolation when interp.
// TRLC-LINKS: REQ-DSO-138
func screenColumns(sig []uint8, left float64, win int, interp bool) []uint8 {
	n := len(sig)
	out := make([]uint8, RefCols)
	last := float64(n - 1)
	if !interp { // nearest sample: the column's start, no blend
		for x := range out {
			pos := min(max(left+float64(x)*float64(win)/RefCols, 0), last)
			out[x] = sig[int(pos)] // uint8(float64(c) + .5) is c
		}
		return out
	}
	for x := range out {
		pos := min(max(left+float64(x)*float64(win)/RefCols, 0), last)
		i := int(pos)
		v := float64(sig[i])
		if i+1 < n {
			frac := pos - float64(i)
			v = v*(1-frac) + float64(sig[i+1])*frac
		}
		out[x] = uint8(v + .5)
	}
	return out
}

// RefsExport is both reference slots for the web app (GET /api/refs).
// TRLC-LINKS: REQ-DSO-138, REQ-DSO-218
func (c *Controller) RefsExport() [2]RefExport {
	// the page reads a reference's codes at 25 a division about 128 (its
	// volts per code are the V/div over 25): a trace stored on another 8-bit
	// view (a 12-bit converter's, 30 a division) is restated on that one
	ints := func(b []uint8, cpd float64) []int {
		if b == nil {
			return nil
		}
		k := 1.0
		if cpd > 0 && cpd != 25 {
			k = 25 / cpd
		}
		out := make([]int, len(b))
		for i, v := range b {
			out[i] = int(v)
			if k != 1 {
				out[i] = 128 + int(math.Round((float64(v)-128)*k))
			}
		}
		return out
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var out [2]RefExport
	for i, r := range c.refs {
		if r.has {
			e := RefExport{
				Has: true, Show: r.show, Gen: r.gen, At: r.at.UnixMilli(), Cols: RefCols, C1: ints(r.cs[0], r.cpd[0]), C2: ints(r.cs[1], r.cpd[1]),
				C3: ints(r.cs[2], r.cpd[2]), C4: ints(r.cs[3], r.cpd[3]), TdivS: r.tdiv, PosFrac: r.posFrac,
			}
			n := max(c.nch, 2)
			e.Vdiv, e.Off, e.Probe = make(ChanValues, n), make(ChanValues, n), make(ChanValues, n)
			for ch := range n {
				p := hal.ProbeFactor(r.probe[ch])
				e.Vdiv[ch], e.Off[ch], e.Probe[ch] = r.vdiv[ch]*p, r.off[ch]*p, p
			}
			if s := r.setup; s.has {
				e.Setup = &RefSetup{TdivS: s.tdiv, PosFrac: s.posFrac, TrigSrc: s.trigSrc, Rising: s.rising, Vdiv: make(ChanValues, n)}
				for ch := range n {
					e.Setup.Vdiv[ch] = s.vert[ch].rng * e.Probe[ch]
				}
			}
			out[i] = e
		}
	}
	return out
}

// RefTags says what each reference slot holds (the status's Refs).
// TRLC-LINKS: REQ-DSO-227
func (c *Controller) RefTags() [2]RefTag {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out [2]RefTag
	for i, r := range c.refs {
		out[i] = RefTag{Has: r.has, Show: r.has && r.show, Gen: r.gen}
	}
	return out
}

// RefAction stores ("store" an empty one, "replace" a stored one), shows ("show"), hides ("hide") or deletes
// ("clear") reference slot 0 (A) or 1 (B) for a web page, as the phone's
// COMPARE rows do: the LCD, the page and the phone show the same REF A/B.
// TRLC-LINKS: REQ-DSO-227
func (c *Controller) RefAction(slot int, op string) SetResult {
	if slot < 0 || slot > 1 {
		return SetResult{Error: "no reference slot " + strconv.Itoa(slot)}
	}
	n := string(rune('a' + slot))
	switch op {
	case actStore, actReplace, actClear:
		return c.SheetAction("cmp.store_"+n, op)
	case "show", "hide":
		return c.SheetSet("cmp.show_"+n, b2ic(op == "show"), "")
	}
	return SetResult{Error: fmt.Sprintf("no reference action %q: store, replace, show, hide or clear", op)}
}

// RefView returns a copy-free snapshot of both reference slots for the renderer
// (the slices are immutable once captured).
// TRLC-LINKS: REQ-DSO-138
func (c *Controller) RefView() [2]RefWave {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out [2]RefWave
	for i, r := range c.refs {
		if r.has {
			out[i] = RefWave{Ch: r.cs, Vdiv: r.vdiv, Off: r.off, Probe: r.probe, TdivS: r.tdiv, PosFrac: r.posFrac, Show: r.show}
		}
	}
	return out
}

// cmpSetup is the setup a reference or a mask was taken at, so AUTO in
// COMPARE (REQ-DSO-224) can put the live trace back on it: the timebase and
// trigger position, each channel's detent and offset, and the trigger.
type cmpSetup struct {
	has       bool
	tdiv      float64
	posFrac   float64
	vert      [maxChans]vstep // each channel's V/div step
	offReq    [maxChans]float64
	trigLevel instrument.TrigLevelSaved
	trigSrc   int
	rising    bool
	trigType  int // instrument.TrigType; a serial trigger is kept as an edge
}

// takeSetup reads the setup in use.
// TRLC-LINKS: REQ-DSO-138, REQ-DSO-224
func (c *Controller) takeSetup() cmpSetup {
	st := c.eng.Snapshot()
	s := cmpSetup{
		has: true, tdiv: st.TdivSet(), posFrac: st.TrigPosFrac, trigLevel: c.lv.SaveTrigLevelIn(st),
		trigSrc: c.chOf(st.TrigSource), rising: st.TrigRising, trigType: st.TrigType,
	}
	if st.SerialMode != 0 {
		s.trigType = 0
	}
	if c.fe != nil {
		for ch := range c.nch {
			s.vert[ch], s.offReq[ch] = c.vstepOf(ch), c.fe.OffsetReqV(ch)
		}
	}
	return s
}

// applySetup puts the scope back on setup s, running in AUTO trigger mode as
// the autoset leaves it.
// TRLC-LINKS: REQ-DSO-224
func (c *Controller) applySetup(s cmpSetup) {
	c.eng.SetNorm(false)
	c.eng.SetRunning(true)
	c.mu.Lock()
	c.norm, c.running = false, true
	c.mu.Unlock()
	if st := c.eng.Snapshot(); st.SerialMode != 0 || st.TrigType != s.trigType {
		c.setTrigTypeIndex(st, halTypeBase+s.trigType)
	}
	c.setTdivNearest(s.tdiv)
	_ = c.setTrigPos(finiteOr(s.posFrac))
	if c.fe != nil {
		for ch := range c.nch {
			c.setVdivV(ch, s.vert[ch].vdiv)
			c.lv.SetOffset(ch, s.offReq[ch])
		}
	}
	c.eng.SetTrigSource(s.trigSrc)
	c.eng.SetTrigSlope(s.rising)
	c.lv.RestoreTrigLevel(s.trigLevel)
	c.pushLEDs()
}

// noteMaskSetup keeps the setup a mask was installed at, with the engine's
// mask generation that names it.
// TRLC-LINKS: REQ-DSO-139, REQ-DSO-224
func (c *Controller) noteMaskSetup() {
	s := c.takeSetup()
	gen := c.eng.Snapshot().MaskGen
	c.mu.Lock()
	c.maskSetup, c.maskSetupGen = s, gen
	c.mu.Unlock()
}

// compareAuto is AUTO in COMPARE with something to compare against: the
// setup of the mask built here when it is still the one installed, else of
// REF A, else of REF B, so the live trace sits on it. It says what it took;
// ok is false with none (AUTO then frames as in SCOPE).
// TRLC-LINKS: REQ-DSO-224
func (c *Controller) compareAuto() (string, bool) {
	st := c.eng.Snapshot()
	c.mu.Lock()
	var s cmpSetup
	name := ""
	switch {
	case st.MaskSet && c.maskSetup.has && c.maskSetupGen == st.MaskGen:
		s, name = c.maskSetup, "the mask's"
	case c.refs[0].has && c.refs[0].setup.has:
		s, name = c.refs[0].setup, "REF A's"
	case c.refs[1].has && c.refs[1].setup.has:
		s, name = c.refs[1].setup, "REF B's"
	}
	c.mu.Unlock()
	if !s.has {
		return "", false
	}
	c.applySetup(s)
	note := fmt.Sprintf("AUTO (COMPARE): %s setup, %s/div", name, si(c.eng.Snapshot().TdivSet(), "s"))
	if c.fe != nil {
		note += fmt.Sprintf(", C1 %s/div, C2 %s/div", si(c.vdivAt(0), "V"), si(c.vdivAt(1), "V"))
	}
	return note, true
}
