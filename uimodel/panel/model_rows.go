// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The sheet tabs and their rows (REQ-DSO-212): every setting the instrument
// has, in Settings Sheet's tabs. Where the prototype's catalogue differs from
// the instrument, the instrument wins: no trigger coupling and no fine V/div
// (the hardware has neither), and the real extras are rows too (pulse level,
// memory depth, roll mode, super-res channel and gate, decode stream,
// the extra decoders, mask frames and tolerance, the master).

// Tab indexes, in the standard order.
const (
	tabTrig = iota
	tabCh1
	tabCh2
	tabCh3 // the channel tabs past C2 show on a scope that has the channel
	tabCh4
	tabTime
	tabAcq
	tabView
	tabSnd
	tabMeas
	tabCurs
	tabCmp
	tabBus
	tabFile
	tabSys
	numTabs
)

// Tab ids the code names (the sheets' tabs are built in init), and the
// relevance reasons several rows share.
const (
	titleTrig   = "Trigger"
	tabIDTrig   = "trig"
	tabIDTime   = "time"
	tabIDMeas   = "meas"
	whySlope    = "Type = Slope"
	whyDecodeOn = "a Protocol (decode on)"
	// whyDecodedStream: the Stream rows on a scope with no decoded stream
	whyDecodedStream = "a scope with a decoded stream (this one decodes its captures)"
)

// Labels several rows, views and tool lines show, and the clear action's id.
const (
	labelAuto      = "Auto"
	labelClear     = "Clear"
	labelStats     = "Statistics"
	labelAllValues = "All values"
	labelPackets   = "Packets"
	labelStream    = "Stream"
	actClear       = "clear"
	actStore       = "store"
	actReplace     = "replace"
)

// Modbus RTU's framings (decParity; "" the bus's default).
const (
	parityEven = "even"
	parityOdd  = "odd"
	parityNone = "none"
)

var (
	onOff = []opt{{0, "Off"}, {1, "On"}}
	chans = []opt{{0, "CH1"}, {1, "CH2"}}
	// chNameOpts are channel choices named C1..C4 (the super-res and Bode rows').
	chNameOpts = []opt{{0, "C1"}, {1, "C2"}, {2, "C3"}, {3, "C4"}}
	// allChans are every channel the UI model serves, chanOpts a scope's.
	allChans = []opt{{0, "CH1"}, {1, "CH2"}, {2, "CH3"}, {3, "CH4"}}
)

// chNameChoices are the scope's channels as choices named C1..C4.
// TRLC-LINKS: REQ-DSO-212
func chNameChoices(s *sv) []opt { return chNameOpts[:min(max(s.nch, 2), len(chNameOpts))] }

// chanOpts are the scope's channels as a row's choices.
// TRLC-LINKS: REQ-DSO-212
func chanOpts(s *sv) []opt { return allChans[:min(max(s.nch, 1), len(allChans))] }

// edgeOpts are the trigger's source and slope choices: each channel's
// rising and falling edge.
var edgeOpts = []opt{{0, "C1 Rise"}, {1, "C1 Fall"}, {2, "C2 Rise"}, {3, "C2 Fall"}, {4, "C3 Rise"}, {5, "C3 Fall"}, {6, "C4 Rise"}, {7, "C4 Fall"}}

// edgeEither is the source and slope choice of channel 1's both edges; the
// other channels' follow. Only a scope whose trigger takes them has them.
const edgeEither = 2 * maxChans

// eitherOpts are edgeOpts with the both edges of the channels, by the number
// of channels.
var eitherOpts = func() (o [maxChans + 1][]opt) {
	for n := range o {
		o[n] = append(o[n], edgeOpts[:2*n]...)
		for ch := range n {
			o[n] = append(o[n], opt{edgeEither + ch, fmt.Sprintf("C%d Either", ch+1)})
		}
	}
	return o
}()

// edgeOf is the channel and the slope of source and slope choice v: 0 rising,
// 1 falling, 2 both.
// TRLC-LINKS: REQ-DSO-212
func edgeOf(v int) (ch, slope int) {
	if v >= edgeEither {
		return v - edgeEither, 2
	}
	return v / 2, v & 1
}

// edgeWith is the choice of channel ch and slope.
// TRLC-LINKS: REQ-DSO-212
func edgeWith(ch, slope int) int {
	if slope == 2 {
		return edgeEither + ch
	}
	return 2*ch + slope
}

// takesEither reports a trigger type that can wait for both edges, on a scope
// whose trigger takes them: the ones with a touch screen.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-212
func takesEither(s *sv) bool {
	t := instrument.TrigType(s.st.TrigType)
	return s.eitherEdge && s.ui.touch && s.st.SerialMode == 0 && (t == instrument.TrigEdge || t == instrument.TrigNthEdge)
}

// staticOpts is an options function for a row whose options never change.
// TRLC-LINKS: REQ-DSO-212
func staticOpts(o []opt) func(*sv) []opt { return func(*sv) []opt { return o } }

// measParam is one measurement parameter.
type measParam struct{ id, label, short, unit string }

// measParams are the parameters the MEAS tab offers (measure.Result's set).
// Saved setups hold a choice by its index here: the order stays. The short
// names are the web's (MEAS_ALL), as both surfaces' tables show them.
var measParams = []measParam{
	{measFreq, "Frequency", "Freq", "Hz"},
	{"pkpk", "Peak-peak", "Vpp", "V"},
	{measPeriod, "Period", "Period", "s"},
	{measDuty, "Duty", "Duty", "%"},
	{measRise, "Rise", "Rise", "s"},
	{measFall, "Fall", "Fall", "s"},
	{measPwid, "+Width", "+Width", "s"},
	{measNwid, "-Width", "-Width", "s"},
	{measAmpl, "Amplitude", "Vampl", "V"},
	{"max", "Maximum", "Vmax", "V"},
	{"min", "Minimum", "Vmin", "V"},
	{"top", "Top", "Vtop", "V"},
	{measBase, "Base", "Vbase", "V"},
	{measMean, "Mean", "Vmean", "V"},
	{"rms", "RMS", "Vrms", "V"},
	{"acrms", "AC RMS", "ACrms", "V"},
	{"ovsh", "Overshoot", "Overshoot", "%"},
	{measPrsh, "Preshoot", "Preshoot", "%"}, // last: saved setups keep the indexes before it
}

// measAllOrder is the all-values view's order, the web's (MEAS_ALL: its
// MEAS_CORE, then MEAS_MORE; measAllSplit rows in the first column).
var measAllOrder = []string{
	"pkpk", "max", "min", "mean", "rms", measFreq, measPeriod, "duty",
	"acrms", "top", "base", "ampl", "rise", "fall", "pwid", "nwid", "ovsh", "prsh",
}

// measAllSplit is the first column's row count in the all-values view: half
// of the 18, as on the web.
const measAllSplit = 9

// measIndex is a parameter's index in measParams (-1 unknown).
// TRLC-LINKS: REQ-DSO-212
func measIndex(id string) int {
	for i, p := range measParams {
		if p.id == id {
			return i
		}
	}
	return -1
}

// Measurement parameter indexes used by the workspaces.
const (
	mFreq = 0
	mPkpk = 1
)

var (
	sheetTabs [numTabs]*tab
	// rowsByShape[n][b][ti] are tab ti's rows on a scope of n channels, with
	// a boot target where b has 1 and the touch layout where it has 2.
	rowsByShape [maxChans + 1][4][numTabs][]*row
	rowByID     = map[string]*row{}
	rowTab      = map[string]int{}
)

// init builds the sheet tabs and indexes every row by its id (a duplicate
// id is a programming error).
// TRLC-LINKS: REQ-DSO-212
func init() {
	sheetTabs = [numTabs]*tab{
		{id: tabIDTrig, name: "TRIG", title: titleTrig, key: "Trig Menu", rows: trigRows()},
		{id: "ch1", name: "CH1", title: "Channel 1", key: "1", rows: chanRows(0)},
		{id: "ch2", name: "CH2", title: "Channel 2", key: "2", rows: chanRows(1)},
		{id: "ch3", name: "CH3", title: "Channel 3", key: "3", rows: chanRows(2)},
		{id: "ch4", name: "CH4", title: "Channel 4", key: "4", rows: chanRows(3)},
		{id: tabIDTime, name: "TIME", title: "Horizontal", key: "Hori Menu", rows: timeRows()},
		{id: "acq", name: "ACQ", title: "Acquire", key: "Acquire", rows: acqRows()},
		{id: tabIDView, name: "VIEW", title: "Display", key: "Display", rows: viewRows()},
		{id: "snd", name: "SOUND", title: "Sound: tuner, meters, readouts", rows: soundRows()},
		{id: tabIDMeas, name: "MEAS", title: "Measure", key: "Measure", rows: measRows(), home: 2},
		{id: "curs", name: "CURS", title: "Cursors", key: "Cursors", rows: cursRows()},
		{id: "cmp", name: "MATH/REF", title: "Math, references, mask, master", key: "Math or Ref", rows: cmpRows()},
		{id: "bus", name: "BUS", title: "Bus decode, serial trigger", key: "Utility", rows: busTabRows()},
		{id: "file", name: "FILE", title: "Setups", key: "Save/Recall", rows: fileRows()},
		{id: "sys", name: "SYS", title: "System and help", key: "Help", rows: sysRows()},
	}
	for n := 1; n <= maxChans; n++ {
		for b := range len(rowsByShape[n]) {
			for ti, t := range sheetTabs {
				for _, r := range t.rows {
					if (rowShape{nch: n, boot: b&1 != 0, touch: b&2 != 0}).has(r) {
						rowsByShape[n][b][ti] = append(rowsByShape[n][b][ti], r)
					}
				}
			}
		}
	}
	for ti, t := range sheetTabs {
		for _, r := range t.rows {
			if _, dup := rowByID[r.id]; dup {
				panic("panel: duplicate row " + r.id)
			}
			rowByID[r.id], rowTab[r.id] = r, ti
		}
	}
}

// tabShown reports whether tab ti is on a scope of nch channels: a channel
// tab only for a channel it has.
// TRLC-LINKS: REQ-DSO-212
func tabShown(ti, nch int) bool {
	return ti < tabCh1 || ti > tabCh4 || ti-tabCh1 < nch
}

// rowShape is what decides which rows a scope's sheets have: its channels
// whether its board offers a boot target, and whether it has the touch layout.
type rowShape struct {
	nch         int
	boot, touch bool
}

// has reports whether row r is on a scope of shape sh (its tab aside).
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-297
func (sh rowShape) has(r *row) bool {
	return r.minChans <= sh.nch && (!r.boot || sh.boot) && (!r.touch || sh.touch)
}

// rowShown reports whether row id is on a scope of shape sh.
// TRLC-LINKS: REQ-DSO-212
func rowShown(id string, sh rowShape) bool {
	ti, ok := rowTab[id]
	return ok && tabShown(ti, sh.nch) && sh.has(rowByID[id])
}

// tabRows are tab ti's rows on a scope of shape sh.
// TRLC-LINKS: REQ-DSO-212
func tabRows(ti int, sh rowShape) []*row {
	b := 0
	if sh.boot {
		b = 1
	}
	if sh.touch {
		b |= 2
	}
	return rowsByShape[min(max(sh.nch, 1), maxChans)][b][ti]
}

// tabIndex finds a tab by id.
// TRLC-LINKS: REQ-DSO-212
func tabIndex(id string) int {
	for i, t := range sheetTabs {
		if t.id == id {
			return i
		}
	}
	return -1
}

// rowIndex is r's index in its tab on a scope of shape sh.
// TRLC-LINKS: REQ-DSO-212
func rowIndex(id string, sh rowShape) int {
	for i, r := range tabRows(rowTab[id], sh) {
		if r.id == id {
			return i
		}
	}
	return 0
}

// ---- helpers ----

// notSerial reports a trigger that is not the serial trigger.
// TRLC-LINKS: REQ-DSO-212
func notSerial(s *sv) bool { return s.st.SerialMode == 0 }

// trigTypeIs is a relevance test for the rows of trigger type t.
// TRLC-LINKS: REQ-DSO-212
func trigTypeIs(t int) func(*sv) bool {
	return func(s *sv) bool { return s.st.SerialMode == 0 && s.st.TrigType == t }
}

// numRow builds a continuous number row.
// TRLC-LINKS: REQ-DSO-212
func numRow(id, label, unit string, val func(*sv) float64, lim func(*sv) (float64, float64), step func(*sv) float64,
	setN func(*Controller, float64) error, fmtN func(float64) string,
) *row {
	r := &row{id: id, label: label, kind: wsview.Number, unit: unit, val: val, lim: lim, step: step, setN: setN, fmtN: fmtN}
	r.stepN = func(c *Controller, n int) error {
		s := c.snap()
		lo, hi := r.lim(s)
		return r.setN(c, clampF(r.val(s)+float64(n)*r.step(s), lo, hi))
	}
	return r
}

// constStep is a fixed step for a number row.
// TRLC-LINKS: REQ-DSO-212
func constStep(v float64) func(*sv) float64 { return func(*sv) float64 { return v } }

// constLim is a fixed range for a number row.
// TRLC-LINKS: REQ-DSO-212
func constLim(lo, hi float64) func(*sv) (float64, float64) {
	return func(*sv) (float64, float64) { return lo, hi }
}

// siFmt formats a number row's value with an SI prefix and unit.
// TRLC-LINKS: REQ-DSO-212
func siFmt(unit string) func(float64) string { return func(v float64) string { return si(v, unit) } }

// nsLadderStep is cur n steps along the 1-2-5 ladder of pulse widths and
// slope times (10 ns..10 s).
// TRLC-LINKS: REQ-DSO-212
func nsLadderStep(cur float64, n int) float64 {
	for ; n > 0; n-- {
		cur = stepNs(cur, 1, false)
	}
	for ; n < 0; n++ {
		cur = stepNs(cur, -1, false)
	}
	return cur
}

// The limits a pulse or slope condition can use.
const (
	minLimit = 1 << iota
	maxLimit
)

// condLimits are the limits of the conditions Any, < min, > max, In range.
var condLimits = [4]int{0, minLimit, maxLimit, minLimit | maxLimit}

// usesLimit is a relevance test for a limit's row: its trigger type runs
// with a condition that reads the limit.
// TRLC-LINKS: REQ-DSO-212
func usesLimit(typ func(*sv) bool, limit int, cond func(*sv) int) func(*sv) bool {
	return func(s *sv) bool { return typ(s) && condLimits[cond(s)&3]&limit != 0 }
}

// timeQualLadder is 10 ns to 10 s in 1-2-5 steps.
var timeQualLadder = func() (l []float64) {
	for d := 10e-9; d <= 10.0001; d *= 10 {
		l = append(l, d, 2*d, 5*d)
	}
	return l[: len(l)-2 : len(l)-2]
}()

// timeQualRow is a pulse-width or slope-time row: seconds, 10 ns..10 s,
// stepped on the 1-2-5 ladder, typed values exact.
// TRLC-LINKS: REQ-DSO-212
func timeQualRow(id, label string, val func(*sv) float64, setNs func(*Controller, float64) error) *row {
	r := &row{
		id: id, label: label, kind: wsview.Number, unit: "s", fmtN: siFmt("s"),
		val:  func(s *sv) float64 { return val(s) * 1e-9 },
		lim:  constLim(10e-9, 10),
		step: constStep(0),
		setN: func(c *Controller, v float64) error { return setNs(c, v*1e9) },
	}
	r.stepN = func(c *Controller, n int) error { return setNs(c, nsLadderStep(val(c.snap()), n)) }
	r.ladder = func(*sv) []float64 { return timeQualLadder }
	return r
}

// ---- TRIG ----

var condOpts = []opt{{0, "Any"}, {1, "< min"}, {2, "> max"}, {3, "In range"}}

// holdoffLadder is the holdoff the knob and Down/Up step through, up to the
// board's longest (holdoffSteps): Off, then 1-2-5 steps, so 200 ms or 5 s are
// reached by the knob, not only typed.
var holdoffLadder = []float64{0, 100e-6, 200e-6, 500e-6, 1e-3, 2e-3, 5e-3, 10e-3, 20e-3, 50e-3, 100e-3, 200e-3, 500e-3, 1, 2, 5, 10, 20, 50, 100}

// holdoffMost is the longest holdoff the board takes.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-212
func holdoffMost(st *instrument.Stats) float64 {
	if st.HoldoffMostS > 0 {
		return st.HoldoffMostS
	}
	return instrument.MaxHoldoffS
}

// holdoffSteps is holdoffLadder up to most, which ends it.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-212
func holdoffSteps(most float64) []float64 {
	n := sort.SearchFloat64s(holdoffLadder, most*(1-1e-6))
	return append(slices.Clone(holdoffLadder[:n]), most)
}

// trigRows are the TRIG tab's rows.
// TRLC-LINKS: REQ-DSO-212
func trigRows() []*row {
	edge := &row{
		id: "trig.edge", label: "Source/slope", kind: wsview.Enum,
		help: "Channel the trigger watches and its edge in one choice. Pulse trigger: Rise = positive pulse.",
		knob: "The Level knob moves the level; its push = 50 % of the signal.",
		rel:  notSerial, why: "Type other than Serial (Serial uses the BUS lines)",
		opts: func(s *sv) []opt {
			n := min(max(s.nch, 1), maxChans)
			if takesEither(s) {
				return eitherOpts[n]
			}
			return edgeOpts[:2*n]
		},
		get: func(s *sv) int {
			return edgeWith(s.chOf(s.st.TrigSource), choose(s.st.TrigEither, 2, b2ic(!s.st.TrigRising)))
		},
		set: func(c *Controller, v int) error {
			ch, slope := edgeOf(v)
			c.eng.SetTrigSource(c.chOf(ch))
			if slope != 2 {
				c.eng.SetTrigSlope(slope == 0)
				return nil
			}
			e, ok := c.eng.(interface{ SetTrigEither() error })
			if !ok {
				return errors.New("this scope's trigger takes one edge, rising or falling")
			}
			return e.SetTrigEither()
		},
	}
	edge.def = func(c *Controller) error { return edge.set(c, 0) }

	level := numRow("trig.level", "Level", "V", func(s *sv) float64 { return s.trigV },
		func(s *sv) (float64, float64) { return s.trigLo, s.trigHi }, func(s *sv) float64 { return s.trigStep },
		func(c *Controller, v float64) error { return c.setTrigLevelV(v) }, siFmt("V"))
	level.help = "Voltage the trigger source must cross. (Type = Pulse takes the same level; Slope measures between two of its own, % of the swing.)"
	level.knob = "Also the Level knob (any time); its push = 50 % of the signal."
	level.rel, level.why = notSerial, "Type other than Serial"
	level.stepN = func(c *Controller, n int) error { return c.stepTrigLevel(n) }
	level.presets = func(*sv) []preset {
		return []preset{{t: "0 V", v: 0}, {t: "50 %", run: func(c *Controller) error { c.setTrigMid(); return nil }}}
	}
	level.def = func(c *Controller) error { return c.zeroTrigLevel() }

	mode := &row{
		id: "trig.mode", label: "Mode", kind: wsview.Enum,
		help: "Auto free-runs when nothing triggers; Normal waits for a trigger.",
		knob: "Single waits as Normal does; Run after it brings back the mode set here.",
		opts: staticOpts([]opt{{0, labelAuto}, {1, "Normal"}}),
		get:  func(s *sv) int { return b2ic(s.st.Norm) },
		set:  func(c *Controller, v int) error { return c.setNorm(v == 1) },
		def:  func(c *Controller) error { return c.setNorm(false) },
	}
	typ := &row{
		id: "trig.type", label: "Type", kind: wsview.Enum,
		help: "What triggers: an edge, a pulse width, an edge speed, a video line or decoded bus bytes.",
		knob: "Serial uses the bytes and bus of the BUS tab (or pick them in the BUS workspace).",
		opts: trigTypeOpts,
		get:  trigTypeRow,
		set:  func(c *Controller, v int) error { return c.setTrigType(v) },
		def:  func(c *Controller) error { return c.setTrigType(0) },
	}
	holdoff := &row{
		id: "trig.holdoff", label: "Holdoff", kind: wsview.Number, unit: "s",
		help: "Minimum time between triggers; steadies bursts.",
		val:  func(s *sv) float64 { return s.st.HoldoffS },
		lim:  func(s *sv) (float64, float64) { return 0, holdoffMost(&s.st) }, step: constStep(0),
		setN: func(c *Controller, v float64) error { return c.setHoldoff(v) },
		fmtN: func(v float64) string {
			if v == 0 {
				return "Off"
			}
			return si(v, "s") // a negative one typed reads as itself in the refusal
		},
		ladder: func(s *sv) []float64 { return holdoffSteps(holdoffMost(&s.st)) },
		presets: func(*sv) []preset {
			return []preset{{t: "Off", v: 0}, {t: "100 us", v: 100e-6}, {t: "1 ms", v: 1e-3}}
		},
		def: func(c *Controller) error { return c.setHoldoff(0) },
	}
	holdoff.stepN = func(c *Controller, n int) error {
		st := c.eng.Snapshot()
		v, steps := st.HoldoffS, holdoffSteps(holdoffMost(&st))
		for ; n > 0; n-- {
			v = nextHoldoff(steps, v, 1, false)
		}
		for ; n < 0; n++ {
			v = nextHoldoff(steps, v, -1, false)
		}
		return c.setHoldoff(v)
	}
	force := &row{
		id: "trig.force", label: "Force trigger", kind: wsview.Action,
		help: "Trigger once now (also the Force key).",
		acts: func(*sv) []act { return []act{{id: "force", t: "Force now", run: (*Controller).force}} },
	}

	isPulse, isSlope, isVideo := trigTypeIs(1), trigTypeIs(2), trigTypeIs(3)
	pulseWhen := &row{
		id: "trig.pulse_when", label: "Pulse when", kind: wsview.Enum, hdr: "PULSE  (used when Type = Pulse)",
		help: "Which pulse widths trigger.", rel: isPulse, why: "Type = Pulse", opts: staticOpts(condOpts),
		get: func(s *sv) int { return int(s.pulse[3]) & 3 },
		set: func(c *Controller, v int) error { return c.editPulse(func() { c.pulseCond = v & 3 }, false) },
		def: func(c *Controller) error { return c.editPulse(func() { c.pulseCond = 0 }, false) },
	}
	pulseLevel := numRow("trig.pulse_level", "Pulse level", "%", func(s *sv) float64 { return math.Round(s.pulse[0] * 100) },
		constLim(100*instrument.MinLevelFrac, 100*instrument.MaxLevelFrac), constStep(5),
		func(c *Controller, v float64) error {
			c.placePulse()
			return c.editPulse(func() { c.pulseLvl = v / 100 }, false)
		}, fmtPct)
	pulseLevel.help, pulseLevel.rel, pulseLevel.why = "Where on the pulse its width is measured, % of the signal's swing. It is the one level a pulse trigger has: Level sets it in volts, this in % of the swing, the last set counts.", isPulse, "Type = Pulse"
	pulseLevel.def = func(c *Controller) error { return pulseLevel.setN(c, 50) }
	pulseMin := timeQualRow("trig.pulse_min", "Min width", func(s *sv) float64 { return s.pulse[1] },
		func(c *Controller, ns float64) error { return c.editPulse(func() { c.pulseMin = ns }, false) })
	pulseMin.help, pulseMin.rel, pulseMin.why = "Pulses shorter than this trigger (In range: the least width).", usesLimit(isPulse, minLimit, func(s *sv) int { return int(s.pulse[3]) }), "Pulse when = < min or In range"
	pulseMin.presets = func(*sv) []preset {
		return []preset{{t: "100 ns", v: 100e-9}, {t: "1 us", v: 1e-6}, {t: "10 us", v: 10e-6}}
	}
	pulseMin.def = func(c *Controller) error { return pulseMin.setN(c, 100e-9) }
	pulseMax := timeQualRow("trig.pulse_max", "Max width", func(s *sv) float64 { return s.pulse[2] },
		func(c *Controller, ns float64) error { return c.editPulse(func() { c.pulseMax = ns }, true) })
	pulseMax.help, pulseMax.rel, pulseMax.why = "Pulses longer than this trigger (In range: the most width).", usesLimit(isPulse, maxLimit, func(s *sv) int { return int(s.pulse[3]) }), "Pulse when = > max or In range"
	pulseMax.presets = func(*sv) []preset {
		return []preset{{t: "1 us", v: 1e-6}, {t: "10 us", v: 10e-6}, {t: "100 us", v: 100e-6}}
	}
	pulseMax.def = func(c *Controller) error { return pulseMax.setN(c, 1e-6) }

	slopeWhen := &row{
		id: "trig.slope_when", label: "Edge time when", kind: wsview.Enum, hdr: "SLOPE  (used when Type = Slope)",
		help: "Which transition times trigger.", rel: isSlope, why: whySlope, opts: staticOpts(condOpts),
		get: func(s *sv) int { return int(s.slope[4]) & 3 },
		set: func(c *Controller, v int) error { return c.editSlope(func() { c.slopeCond = v & 3 }, false, false) },
		def: func(c *Controller) error { return c.editSlope(func() { c.slopeCond = 0 }, false, false) },
	}
	slopeMin := timeQualRow("trig.slope_min", "Min time", func(s *sv) float64 { return s.slope[2] },
		func(c *Controller, ns float64) error { return c.editSlope(func() { c.slopeMin = ns }, false, false) })
	slopeMin.help, slopeMin.rel, slopeMin.why = "Edges quicker than this trigger (In range: the least time).", usesLimit(isSlope, minLimit, func(s *sv) int { return int(s.slope[4]) }), "Edge time when = < min or In range"
	slopeMin.presets = func(*sv) []preset {
		return []preset{{t: "10 ns", v: 10e-9}, {t: "100 ns", v: 100e-9}, {t: "1 us", v: 1e-6}}
	}
	slopeMin.def = func(c *Controller) error { return slopeMin.setN(c, 100e-9) }
	slopeMax := timeQualRow("trig.slope_max", "Max time", func(s *sv) float64 { return s.slope[3] },
		func(c *Controller, ns float64) error { return c.editSlope(func() { c.slopeMax = ns }, false, true) })
	slopeMax.help, slopeMax.rel, slopeMax.why = "Edges slower than this trigger (In range: the most time).", usesLimit(isSlope, maxLimit, func(s *sv) int { return int(s.slope[4]) }), "Edge time when = > max or In range"
	slopeMax.presets = func(*sv) []preset {
		return []preset{{t: "20 ns", v: 20e-9}, {t: "200 ns", v: 200e-9}, {t: "2 us", v: 2e-6}}
	}
	slopeMax.def = func(c *Controller) error { return slopeMax.setN(c, 1e-6) }
	slopeLow := numRow("trig.slope_low", "Low level", "%", func(s *sv) float64 { return math.Round(s.slope[0] * 100) },
		constLim(100*instrument.MinLevelFrac, 100*instrument.MaxLevelFrac), constStep(5),
		func(c *Controller, v float64) error { return c.editSlope(func() { c.slopeLo = v / 100 }, false, false) }, fmtPct)
	slopeLow.help, slopeLow.rel, slopeLow.why = "Lower threshold, % of the signal swing.", isSlope, whySlope
	slopeLow.presets = func(*sv) []preset { return []preset{{t: "10 %", v: 10}, {t: "20 %", v: 20}, {t: "30 %", v: 30}} }
	slopeLow.def = func(c *Controller) error { return slopeLow.setN(c, 20) }
	slopeHigh := numRow("trig.slope_high", "High level", "%", func(s *sv) float64 { return math.Round(s.slope[1] * 100) },
		constLim(100*instrument.MinLevelFrac, 100*instrument.MaxLevelFrac), constStep(5),
		func(c *Controller, v float64) error { return c.editSlope(func() { c.slopeHi = v / 100 }, true, false) }, fmtPct)
	slopeHigh.help, slopeHigh.rel, slopeHigh.why = "Upper threshold, % of the signal swing.", isSlope, whySlope
	slopeHigh.presets = func(*sv) []preset { return []preset{{t: "70 %", v: 70}, {t: "80 %", v: 80}, {t: "90 %", v: 90}} }
	slopeHigh.def = func(c *Controller) error { return slopeHigh.setN(c, 80) }

	videoStd := &row{
		id: "trig.video_std", label: "Standard", kind: wsview.Enum, hdr: "VIDEO  (used when Type = Video)",
		help: "Video standard of the input.", rel: isVideo, why: "Type = Video",
		opts: staticOpts([]opt{{0, "PAL"}, {1, "NTSC"}}),
		get:  func(s *sv) int { return s.video[0] & 1 },
		set:  func(c *Controller, v int) error { return c.editVideo(func() { c.videoStd = v & 1 }) },
		def:  func(c *Controller) error { return c.editVideo(func() { c.videoStd = 0 }) },
	}
	videoLine := numRow("trig.video_line", "Line", "", func(s *sv) float64 { return float64(s.video[1]) },
		func(s *sv) (float64, float64) { return 0, float64(instrument.VideoLines(s.video[0])) }, constStep(1),
		func(c *Controller, v float64) error { return c.editVideo(func() { c.videoLine = int(math.Round(v)) }) },
		func(v float64) string { return strconv.Itoa(int(math.Round(v))) })
	videoLine.help, videoLine.rel, videoLine.why = "Video line to trigger on (0: any): up to 625 with PAL, 525 with NTSC.", isVideo, "Type = Video"
	videoLine.presets = func(*sv) []preset { return []preset{{t: "1", v: 1}, {t: "10", v: 10}, {t: "100", v: 100}} }
	videoLine.def = func(c *Controller) error { return videoLine.setN(c, 0) }
	videoSync := &row{
		id: "trig.video_sync", label: "Sync", kind: wsview.Enum,
		help: "Sync pulse polarity.", rel: isVideo, why: "Type = Video",
		opts: staticOpts([]opt{{0, "Positive"}, {1, "Negative"}}),
		get:  func(s *sv) int { return s.video[2] },
		set:  func(c *Controller, v int) error { return c.editVideo(func() { c.videoNeg = v == 1 }) },
		def:  func(c *Controller) error { return c.editVideo(func() { c.videoNeg = true }) },
	}
	for _, r := range []*row{pulseWhen, pulseLevel, pulseMin, pulseMax, slopeWhen, slopeMin, slopeMax, slopeLow, slopeHigh, videoStd, videoLine, videoSync} {
		r.away = true // another type's settings, and a limit its condition does not use, only push the type's own off the screen
	}
	return []*row{
		edge, level, mode, typ, holdoff, force, pulseWhen, pulseLevel, pulseMin, pulseMax,
		slopeWhen, slopeMin, slopeMax, slopeLow, slopeHigh, videoStd, videoLine, videoSync,
	}
}

// ---- CH1 / CH2 ----

// chanRows are channel ch's tab rows.
// TRLC-LINKS: REQ-DSO-212
func chanRows(ch int) []*row {
	p := fmt.Sprintf("ch%d.", ch+1)
	C := fmt.Sprintf("CH%d", ch+1)
	hasFE := func(s *sv) bool { return s.fe }
	coupling := &row{
		id: p + "coupling", label: "Coupling", kind: wsview.Enum,
		help: "DC, AC (blocks DC) or ground.", rel: hasFE, why: "an analog front end",
		opts: staticOpts([]opt{{dsp.CoupleDC, "DC"}, {dsp.CoupleAC, "AC"}, {dsp.CoupleGND, "GND"}}),
		get:  func(s *sv) int { return s.cpl[ch] },
		set:  func(c *Controller, v int) error { return c.setCoupling(ch, v) },
		def:  func(c *Controller) error { return c.setCoupling(ch, dsp.CoupleDC) },
	}
	probe := &row{
		id: p + "probe", label: "Probe", kind: wsview.Enum,
		help: "Probe attenuation; scales every reading.", knob: "Readouts, V/div and offset scale with the probe.",
		rel: hasFE, why: "an analog front end",
		opts: func(s *sv) []opt {
			if probeChoice(s.probe[ch]) != otherProbe {
				return probeOpts
			}
			// a factor picked on the page or set by a host, among them while it is in use
			return append(slices.Clip(probeOpts), opt{otherProbe, join(probeText(s.probe[ch]), "x")})
		},
		get: func(s *sv) int { return probeChoice(s.probe[ch]) },
		set: func(c *Controller, v int) error {
			if v == otherProbe {
				return nil // the one it has
			}
			return c.setProbe(ch, v)
		},
		def: func(c *Controller) error { return c.setProbe(ch, 1) },
	}
	vdiv := &row{
		id: p + "vdiv", label: "V/div", kind: wsview.Number, unit: "V", whole: true,
		help: "Vertical scale of the channel.", knob: "Also the " + C + " V/DIV knob (clockwise toward mV).",
		rel: hasFE, why: "an analog front end",
		val:  func(s *sv) float64 { return s.vdivTip(ch) },
		fmtN: siFmt("V"),
		lim: func(s *sv) (float64, float64) {
			l := s.tipLadder(ch)
			if len(l) == 0 { // a channel the scope does not have
				return 0, 0
			}
			return l[0], l[len(l)-1]
		},
		step:   constStep(0),
		ladder: func(s *sv) []float64 { return s.tipLadder(ch) },
		stepN:  func(c *Controller, n int) error { return c.stepVdiv(ch, n) },
		def: func(c *Controller) error {
			return c.setVdivPos(ch, ladderPos(c.ladder(ch), defaultVdivV))
		},
	}
	vdiv.setN = func(c *Controller, v float64) error { return c.setVdivPos(ch, nearestLadder(vdiv.ladder(c.snap()), v)) }
	offset := &row{
		id: p + "offset", label: "Offset", kind: wsview.Number, unit: "V",
		help: "Vertical position of the channel (volts).", knob: "Also the " + C + " Position knob; its push = 0 V.",
		rel: hasFE, why: "an analog front end",
		val:  func(s *sv) float64 { return s.offV[ch] * s.probe[ch] },
		fmtN: func(v float64) string { return sgnSI(v, "V") },
		lim: func(s *sv) (float64, float64) {
			r := s.offRange[ch] * s.probe[ch]
			return -r, r
		},
		step:    func(s *sv) float64 { return panelOffsetStepDiv * s.vdivTip(ch) },
		setN:    func(c *Controller, v float64) error { return c.setOffsetTip(ch, v) },
		stepN:   func(c *Controller, n int) error { return c.stepOffset(ch, n) },
		presets: func(*sv) []preset { return []preset{{t: "0 V", v: 0}} },
		def:     func(c *Controller) error { return c.setOffsetTip(ch, 0) },
	}
	bwl := chanSwitchRow(p+"bwl", "BW limit 20M", "Bandwidth limit: smoother, less noise.",
		func(s *sv) bool { return s.hasBWL }, "a front end with the 20 MHz limit",
		func(s *sv) bool { return s.bwl[ch] }, func(c *Controller, on bool) error { return c.setBWL(ch, on) })
	invert := chanSwitchRow(p+"invert", "Invert", "Display the channel upside down: the level, a bus's threshold, cursors, math and measurements are in the inverted volts, all that is shown or set. The bus reads the same bytes, and SCPI WF? sends the signal's own volts.",
		func(s *sv) bool { return s.hasInv }, "the display invert",
		func(s *sv) bool { return s.inv[ch] }, func(c *Controller, on bool) error { return c.setInvert(ch, on) })
	on := &row{
		id: p + "on", label: "Channel", kind: wsview.Enum,
		help: "Show or hide the channel's trace.", knob: "The " + strconv.Itoa(ch+1) + " key switches the channel on or off; its V/DIV push opens this tab.",
		opts: staticOpts(onOff),
		get:  func(s *sv) int { return b2ic(s.chDisp[ch]) },
		set:  func(c *Controller, v int) error { return c.setChanShown(ch, v == 1) },
		def:  func(c *Controller) error { return c.setChanShown(ch, true) },
	}
	return []*row{coupling, probe, vdiv, offset, bwl, invert, on}
}

// ---- TIME ----

// timeRows are the TIME tab's rows.
// TRLC-LINKS: REQ-DSO-212
func timeRows() []*row {
	tdiv := &row{
		id: "time.tdiv", label: "Time/div", kind: wsview.Number, unit: "s", whole: true,
		help: "Seconds per horizontal division.", knob: "No sheet open: the S/DIV knob (clockwise toward nS).",
		val:    func(s *sv) float64 { return s.st.TdivSet() }, // asked for: the engine takes it at its next capture
		fmtN:   siFmt("s"),
		step:   constStep(0),
		ladder: func(s *sv) []float64 { return s.tdivs },
		lim: func(s *sv) (float64, float64) {
			if len(s.tdivs) == 0 {
				return 0, 0
			}
			return s.tdivs[0], s.tdivs[len(s.tdivs)-1]
		},
		stepN: func(c *Controller, n int) error { return c.stepTdiv(n) },
	}
	tdiv.setN = func(c *Controller, v float64) error { return c.setTdivIdx(nearestLadder(c.tdivs, v)) }
	tdiv.def = func(c *Controller) error { return tdiv.setN(c, 500e-6) }
	pos := numRow("time.trig_pos", "Trigger pos", "%", func(s *sv) float64 {
		return math.Round(finiteOr(s.st.TrigPosFrac) * 100)
	}, constLim(0, 100), constStep(1), func(c *Controller, v float64) error { return c.setTrigPos(v / 100) }, fmtPct)
	pos.help = "Where the trigger sits across the screen (50 % = centre)."
	pos.knob = "The Position knob, its push = centre: everywhere but in SPECTRUM's Sound view and in a menu."
	pos.presets = func(*sv) []preset {
		return []preset{{t: "Centre", run: (*Controller).centreTrigger}, {t: "10 %", v: 10}, {t: "90 %", v: 90}}
	}
	pos.def = (*Controller).centreTrigger
	zoom := &row{
		id: "time.zoom", label: labelZoom, kind: wsview.Enum,
		help: "Magnify a window of the record.",
		knob: "The S/DIV push (Zoom) toggles the zoom; S/DIV then sets the factor (clockwise = more zoom).",
		opts: staticOpts([]opt{{1, "Off"}, {2, "2x"}, {5, "5x"}, {10, "10x"}, {20, "20x"}, {50, "50x"}}),
		get:  func(s *sv) int { return max(s.zoom, 1) },
		set:  func(c *Controller, v int) error { return c.setZoom(v) },
		def:  func(c *Controller) error { return c.setZoom(1) },
	}
	pan := numRow("time.zoom_pos", "Zoom pos", "%", func(s *sv) float64 { return math.Round(s.zoomOff*1000) / 10 },
		constLim(-50, 50), constStep(2), func(c *Controller, v float64) error { return c.setZoomOff(v / 100) },
		func(v float64) string { return fmtPct(math.Round(v*10) / 10) })
	pan.help = "Move the zoom window along the record (% of the record from the trigger)."
	pan.knob = "Zoomed: the Position knob. In BUS Packets the window follows Adjust to its packet."
	pan.rel, pan.why = func(s *sv) bool { return s.zoom > 1 }, "Zoom on"
	pan.presets = func(*sv) []preset { return []preset{{t: "On trigger", v: 0}} }
	pan.def = func(c *Controller) error { return c.setZoomOff(0) }
	roll := &row{
		id: "time.roll", label: "Roll mode", kind: wsview.Enum,
		help: "How the trace scrolls at 10 ms/div and slower: chunked (instant) or a gap-free stream.",
		rel:  func(s *sv) bool { return s.st.TdivSet() >= s.hw.RollMinTdivS()*0.999 }, why: "Time/div 10 ms or slower",
		opts: staticOpts([]opt{{0, "Chunked"}, {1, labelStream}}),
		get:  func(s *sv) int { return b2ic(s.st.RollStream) },
		set:  func(c *Controller, v int) error { return c.setRollStream(v == 1) },
		def:  func(c *Controller) error { return c.setRollStream(false) },
	}
	return []*row{tdiv, pos, zoom, pan, roll}
}

// ---- ACQ ----

// directOnly runs a setting the SRAM image does not have (the
// decimated memory depth) only on the direct-capture image; on SRAM it
// refuses without an engine command.
// TRLC-LINKS: REQ-DSO-212
func directOnly(c *Controller, set func()) error {
	if c.eng.Snapshot().BandKind == "sram" {
		return errors.New("not on the SRAM capture image")
	}
	set()
	return nil
}

// chanSwitchRow is an Off/On channel row: relevant where rel holds (why
// names what it needs), on reads it and set switches it, Off its default.
// TRLC-LINKS: REQ-DSO-212
func chanSwitchRow(id, label, help string, rel func(*sv) bool, why string, on func(*sv) bool, set func(*Controller, bool) error) *row {
	return &row{
		id: id, label: label, kind: wsview.Enum, help: help, rel: rel, why: why,
		opts: staticOpts(onOff),
		get:  func(s *sv) int { return b2ic(on(s)) },
		set:  func(c *Controller, v int) error { return set(c, v == 1) },
		def:  func(c *Controller) error { return set(c, false) },
	}
}

// noPeakHere is peak detect among the modes where it is not to be had
// (Stats.PeakWhy); choosing it says why.
const noPeakHere = "Peak (not here)"

// peakNoteLine is Stats.PeakNote as the help of the mode says it.
// TRLC-LINKS: REQ-DSO-012, REQ-DSO-212
func peakNoteLine(note string) string { return "Peak now: " + note + "." }

// acqRows are the ACQ tab's rows: the acquisition, super-res and run
// control.
// TRLC-LINKS: REQ-DSO-212
func acqRows() []*row {
	isSRAM := func(s *sv) bool { return s.st.BandKind == "sram" }
	mode := &row{
		id: rowAcqMode, label: "Mode", kind: wsview.Enum,
		help: "Normal, averaging, enhanced resolution, peak detect or precision. Precision keeps 16-bit samples of the chosen rate: 3 dB down at 0.26 of it, and no edge overshoots.",
		opts: func(s *sv) []opt {
			o := []opt{{0, "Normal"}, {1, "Average"}, {2, "ERes"}, {engine.AcqPeak, "Peak"}}
			if s.st.PeakWhy != "" {
				o[3].t = noPeakHere
			}
			if isSRAM(s) && s.absentWhy(featPrecision) == "" {
				o = append(o, opt{4, "Precision"})
			}
			return o
		},
		get: func(s *sv) int {
			return s.st.AcqRuns() // the choice stays for a setting that has it
		},
		parse: func(_ *sv, t string) (int, bool) { return engine.AcqPeak, strings.EqualFold(t, "Peak") }, // not here: setAcqMode says why
		set:   func(c *Controller, v int) error { return c.setAcqMode(v) },
		def:   func(c *Controller) error { return c.setAcqMode(0) },
	}
	avg := &row{
		id: "acq.averages", label: "Averages", kind: wsview.Enum,
		help: "Captures laid on each other at the trigger: their mean, then a running mean once that many are in. The head and Bandwidth left say how much of the signal's bandwidth remains. Picking a count also selects Average.",
		knob: "Picking a count sets Mode = Average. 256: Position < >.",
		rel:  func(s *sv) bool { return s.st.AcqMode == engine.AcqAverage }, why: "Mode = Average (picking a count sets it)",
		opts:  staticOpts([]opt{{4, "4"}, {16, "16"}, {32, "32"}, {64, "64"}, {128, "128"}, {256, "256"}}),
		get:   func(s *sv) int { return s.st.AvgCount },
		quick: []int{4, 16, 32, 64, 128},
		set: func(c *Controller, v int) error {
			c.eng.SetAvgCount(v)
			if c.eng.Snapshot().AcqMode != engine.AcqAverage {
				c.eng.SetAcqMode(engine.AcqAverage)
			}
			return nil
		},
		def: func(c *Controller) error { c.eng.SetAvgCount(16); return nil }, // the count only, not the mode
	}
	eres := &row{
		id: "acq.eres", label: "ERes length", kind: wsview.Enum,
		help: "Samples meant into one: less noise, and less bandwidth the longer the length and the slower the time/div. The head and Bandwidth left say how much remains. Picking a length also selects ERes.",
		knob: "Picking a length sets Mode = ERes.",
		rel:  func(s *sv) bool { return s.st.AcqMode == 2 }, why: "Mode = ERes (picking a length sets it)",
		opts:  staticOpts([]opt{{3, "3"}, {7, "7"}, {15, "15"}, {31, "31"}, {63, "63"}}),
		get:   func(s *sv) int { return s.st.EresLen },
		quick: []int{3, 7, 15, 31, 63},
		set: func(c *Controller, v int) error {
			c.eng.SetEresLen(v)
			if c.eng.Snapshot().AcqMode != 2 {
				c.eng.SetAcqMode(2)
			}
			return nil
		},
		def: func(c *Controller) error { c.eng.SetEresLen(instrument.DefaultEresLen); return nil },
	}
	avg.early, eres.early = true, true // picking one sets its mode
	depth := &row{
		id: "acq.depth", label: "Memory depth", kind: wsview.Enum,
		help: "Decimated record depth: frame rate against detail.",
		rel:  func(s *sv) bool { return !isSRAM(s) }, why: "the direct-capture image (on SRAM the timebase sets the depth)",
		// On the SRAM image the timebase sets the record's depth: the row
		// names it, not the direct path's unused setting (6k beside 1M).
		opts: func(s *sv) []opt {
			if isSRAM(s) {
				if s.st.MemDepth <= 0 { // not reported yet
					return []opt{{s.st.MemDepth, "Auto"}}
				}
				return []opt{{s.st.MemDepth, depthText(s.st.MemDepth) + " (auto)"}}
			}
			o := []opt{{0, "Auto"}, {2048, "2k"}, {6144, "6k"}, {14336, "14k"}, {20480, "20k"}}
			if !slices.ContainsFunc(o, func(x opt) bool { return x.v == s.memDepth }) && s.memDepth > 0 {
				// a depth the scope started with (or SCPI set) is shown and can
				// be picked back
				o = append(o, opt{s.memDepth, depthText(s.memDepth)})
			}
			return o
		},
		get: func(s *sv) int {
			if isSRAM(s) {
				return s.st.MemDepth
			}
			return s.memDepth
		},
		set: func(c *Controller, v int) error { return directOnly(c, func() { c.eng.SetMemDepth(v) }) },
		def: func(c *Controller) error { return directOnly(c, func() { c.eng.SetMemDepth(0) }) },
	}
	run := &row{
		id: "acq.run", label: "Acquisition", kind: wsview.Enum, hdr: "RUN CONTROL",
		help: "Run continuously, Stop (freeze), or Single: Normal mode, one capture, then stop.",
		knob: "Also the Run/Stop and Single keys.",
		opts: staticOpts([]opt{{0, "Run"}, {1, "Stop"}, {2, "Single"}}),
		get: func(s *sv) int {
			switch {
			case s.st.Single && s.st.Running:
				return 2
			case s.st.Running:
				return 0
			}
			return 1
		},
		set: func(c *Controller, v int) error { return c.setRun(v) },
		def: func(c *Controller) error { return c.setRun(0) },
	}
	rows := append([]*row{mode, avg, eres, depth}, superResRows()...)
	return append(rows, run)
}

// superResRows are the ACQ tab's super-res rows.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-140
func superResRows() []*row {
	srOn := func(s *sv) bool { return s.srActive || s.srSeeding }
	sr := &row{
		id: "acq.superres", label: "Super-res", kind: wsview.Enum, hdr: "SUPER-RES  (stacking for extra vertical bits)",
		help: "Stack matching captures of the frame on screen for extra vertical bits (freeze one with Single first).",
		opts: staticOpts(onOff),
		get:  func(s *sv) int { return b2ic(s.srActive || s.srSeeding) },
		set: func(c *Controller, v int) error {
			if v == 1 {
				return c.srArm()
			}
			c.srCancel("cancelled")
			return nil
		},
		def: func(c *Controller) error { c.srCancel("cancelled"); return nil },
	}
	srCh := &row{
		id: "acq.sr_channel", label: "Channel", kind: wsview.Enum,
		help: "The channel the stack aligns on.", opts: chNameChoices,
		get: func(s *sv) int { return s.srCh },
		set: func(c *Controller, v int) error {
			c.mu.Lock()
			c.srCh = c.chOf(v)
			c.mu.Unlock()
			c.srRearm()
			return nil
		},
	}
	srCh.def = func(c *Controller) error { return srCh.set(c, 0) }
	srGrid := &row{
		id: "acq.sr_grid", label: "Grid", kind: wsview.Enum,
		help: "Fine time-grid factor.", opts: staticOpts([]opt{{8, "x8"}, {16, "x16"}, {32, "x32"}, {64, "x64"}}),
		get: func(s *sv) int { return s.srK },
		set: func(c *Controller, v int) error {
			c.mu.Lock()
			c.srK = v
			c.mu.Unlock()
			c.srRearm()
			return nil
		},
	}
	srGrid.def = func(c *Controller) error { return srGrid.set(c, 32) }
	srStop := &row{
		id: "acq.sr_stop", label: "Stop on", kind: wsview.Enum,
		help: "What ends the stacking: extra bits, a stack count, a time, or a session of FPGA records.",
		opts: staticOpts([]opt{{0, "Bits"}, {1, "Stacks"}, {2, "Time"}, {srStopFPGA, "FPGA rec"}, {srStopFPGAMatch, "FPGA+match"}}),
		get:  func(s *sv) int { return s.srStopMode },
		set: func(c *Controller, v int) error {
			return c.srSetStop(v)
		},
	}
	srStop.def = func(c *Controller) error { return srStop.set(c, 0) }
	srTarget := &row{
		id: "acq.sr_target", label: "Target", kind: wsview.Number,
		help: "The stop target: bits gained, stacks, seconds or FPGA records.",
		val:  func(s *sv) float64 { return s.srStopVal },
		lim:  func(s *sv) (float64, float64) { return srTargetLimits(s.srStopMode) },
		step: func(s *sv) float64 { return []float64{0.5, 50, 10, 10, 10}[clampInt(s.srStopMode, 0, 4)] },
		fmtN: g3,
		setN: func(c *Controller, v float64) error {
			c.mu.Lock()
			c.srStopVal = v
			c.mu.Unlock()
			return nil
		},
	}
	srTarget.stepN = func(c *Controller, n int) error {
		s := c.snap()
		lo, hi := srTarget.lim(s)
		return srTarget.setN(c, clampF(s.srStopVal+float64(n)*srTarget.step(s), lo, hi))
	}
	srTarget.def = func(c *Controller) error {
		s := c.snap()
		return srTarget.setN(c, []float64{4, 500, 60, 20, 20}[clampInt(s.srStopMode, 0, 4)])
	}
	gate := func(end bool) *row {
		id, label := "acq.sr_gate_start", "Gate start"
		if end {
			id, label = "acq.sr_gate_end", "Gate end"
		}
		r := &row{
			id: id, label: label, kind: wsview.Number, unit: "",
			help: "The stacked span, in samples of the frame (Auto: the screen window).",
			knob: "SCOPE: Adjust keeps tuning it against the full-width trace.",
			rel:  func(s *sv) bool { return s.srActive && !s.srFPGABusy && s.srN > 0 }, why: "Super-res on",
			val: func(s *sv) float64 {
				if end {
					if s.srManHi >= 0 {
						return float64(s.srManHi)
					}
					return float64(s.srGateHi)
				}
				if s.srManLo >= 0 {
					return float64(s.srManLo)
				}
				return float64(s.srGateLo)
			},
			lim:     func(s *sv) (float64, float64) { return 0, float64(max(s.srN, 8)) },
			step:    constStep(4),
			fmtN:    func(v float64) string { return strconv.Itoa(int(v)) },
			presets: func(*sv) []preset { return []preset{{t: labelAuto, run: (*Controller).srAutoGate}} },
			def:     (*Controller).srAutoGate,
		}
		r.setN = func(c *Controller, v float64) error { return c.srSetGate(end, int(math.Round(v))) }
		r.stepN = func(c *Controller, n int) error {
			s := c.snap()
			return c.srSetGate(end, int(r.val(s))+4*n)
		}
		return r
	}
	srShow := &row{
		id: "acq.sr_show", label: "Show", kind: wsview.Enum,
		help: "The live trace with the gate, or the stacked trace (review).", rel: srOn, why: "Super-res on",
		opts: staticOpts([]opt{{0, "Live"}, {1, "Stack"}}),
		get:  func(s *sv) int { return b2ic(s.srFocus == 3) },
		set: func(c *Controller, v int) error {
			c.mu.Lock()
			defer c.mu.Unlock()
			if !c.srActive {
				return errors.New("super-res is off")
			}
			c.srFocus = 3 * (v & 1)
			return nil
		},
	}
	srRestart := &row{
		id: "acq.sr_restart", label: "Restart", kind: wsview.Action,
		help: "Start the stack over (FPGA modes: run a session).",
		acts: func(s *sv) []act {
			if s.srStopMode >= srStopFPGA {
				return []act{{id: "run", t: "Run FPGA", run: (*Controller).srFPGARun}}
			}
			return []act{{id: "restart", t: "Restart stack", dim: !s.srActive, run: func(c *Controller) error { c.srReqReset(); return nil }}}
		},
		status: func(s *sv) string { return s.srStatus },
	}
	return []*row{sr, srCh, srGrid, srStop, srTarget, gate(false), gate(true), srShow, srRestart}
}

// ---- VIEW ----

// viewRows are the VIEW tab's rows.
// TRLC-LINKS: REQ-DSO-212
func viewRows() []*row {
	view := &row{
		id: "view.view", label: "View", kind: wsview.Enum,
		help: "Time view, X-Y, spectrum (FFT), frequency response (Bode), waterfall (spectrogram) or SOUND (tuner, meters, readouts).",
		knob: "F1 again in SCOPE: Y-T / X-Y. F3 again in SPECTRUM: choose FFT, Waterfall, Bode or Sound.",
		opts: staticOpts([]opt{{viewYT, "Y-T"}, {viewXY, "X-Y"}, {viewFFT, "FFT"}, {viewBode, "Bode"}, {viewSpectrogram, "Waterfall"}, {viewSound, "Sound"}}),
		get:  func(s *sv) int { return s.viewMode },
		set:  func(c *Controller, v int) error { return c.setView(v) },
		def:  func(c *Controller) error { return c.setView(viewYT) },
	}
	src := &row{
		id: "view.fft_source", label: "FFT source", kind: wsview.Enum,
		help: "The channel the spectrum, the SPECTRUM peak table and the spectrogram analyse.",
		knob: "The FFT view draws both shown channels; this one on top.",
		opts: chanOpts,
		get:  func(s *sv) int { return s.fftSrc },
		set: func(c *Controller, v int) error {
			c.mu.Lock()
			c.fftSrc = c.chOf(v)
			c.mu.Unlock()
			return nil
		},
	}
	src.def = func(c *Controller) error { return src.set(c, 0) }
	win := &row{
		id: "view.fft_window", label: "FFT window", kind: wsview.Enum,
		help: "Hann: for most signals. Flat top: a tone's level right to 0.1 dB, close tones run together. Rectangular: parts two close tones, or a burst inside the record; other tones spread.",
		knob: "Its name stands beside RBW, the bandwidth one point takes in: 1.5 bins with Hann, 3.8 Flat top, 1 Rectangular.",
		opts: staticOpts(labelOpts(framecalc.WindowNames[:])),
		get:  func(s *sv) int { return int(s.fftWin) },
		set: func(c *Controller, v int) error {
			w := framecalc.Window(clampInt(v, 0, int(framecalc.NumWindows)-1))
			c.mu.Lock()
			c.fftWin = w
			c.mu.Unlock()
			framecalc.SetSpectrumWindow(w)
			return nil
		},
	}
	win.def = func(c *Controller) error { return win.set(c, int(framecalc.Hann)) }
	logs := &row{
		id: hdRowLog, label: "FFT axis", kind: wsview.Enum, touch: true,
		help: "The spectrum's frequency axis: linear, or logarithmic with the same room for each decade.",
		opts: staticOpts([]opt{{0, "Linear"}, {1, "Log"}}),
		get:  func(s *sv) int { return b2ic(s.fftLog) },
		set: func(c *Controller, v int) error {
			c.mu.Lock()
			c.fftLog = v != 0
			c.mu.Unlock()
			return nil
		},
	}
	logs.def = func(c *Controller) error { return logs.set(c, 0) }
	second := &row{
		id: hdRowSecond, label: "Second marker", kind: wsview.Enum, touch: true,
		help: "A second marker R on the spectrum, at the marker's place when it is switched on: the marker is then read against it.",
		opts: staticOpts(onOff),
		get:  func(s *sv) int { return b2ic(s.ui.specRefSet) },
		set:  func(c *Controller, v int) error { return c.setSecond(v != 0) },
	}
	second.def = func(c *Controller) error { return second.set(c, 0) }
	peaks := numRow("view.peaks", "Peaks listed", "", func(s *sv) float64 { return float64(s.peakN) },
		constLim(1, maxPeaks), constStep(1),
		func(c *Controller, v float64) error {
			c.mu.Lock()
			c.peakN = clampInt(int(math.Round(v)), 1, maxPeaks)
			c.mu.Unlock()
			return nil
		},
		func(v float64) string { return strconv.Itoa(int(math.Round(v))) })
	peaks.help = "How many of the strongest peaks the SPECTRUM peak table lists and the marker steps through (FFT and spectrogram)."
	peaks.knob = "The table shows " + strconv.Itoa(specTableRows) + " at a time, following the marker."
	peaks.presets = func(*sv) []preset {
		return []preset{{t: "8", v: defPeaks}, {t: "16", v: 16}, {t: "32", v: 32}, {t: "64", v: maxPeaks}}
	}
	peaks.def = func(c *Controller) error { return peaks.setN(c, defPeaks) }
	persist := &row{
		id: "view.persist", label: "Persistence", kind: wsview.Enum,
		help: "Keep old traces fading on screen (Y-T).",
		opts: staticOpts(onOff),
		get:  func(s *sv) int { return b2ic(s.persist) },
		set: func(c *Controller, v int) error {
			c.SetPersist(v == 1)
			return nil
		},
		def: func(c *Controller) error { c.SetPersist(false); return nil },
	}
	bodeRef := bodeChanRow("view.bode_ref", "Bode REF", "The frequency response's reference: the channel on the DUT's input.", false)
	bodeDut := bodeChanRow("view.bode_dut", "Bode DUT", "The frequency response's measured channel: the DUT's output.", true)
	bodeClear := &row{
		id: "view.bode_clear", label: "Bode points", kind: wsview.Action,
		help: "Forget the frequency-response points measured so far (a new DUT or sweep).",
		acts: func(*sv) []act { return []act{{id: actClear, t: labelClear, run: (*Controller).bodeClear}} },
		status: func(s *sv) string {
			return fmt.Sprintf("%d %s", s.st.BodePoints, plural(s.st.BodePoints, "point"))
		},
	}
	marker := &row{
		id: "view.marker", label: "Marker", kind: wsview.Action,
		help: "Put the SPECTRUM marker back on the largest peak, following it (Bode: on the newest point, following the sweep).",
		knob: "Adjust steps it peak to peak; pushed (fine marker), bin by bin.",
		rel: func(s *sv) bool {
			return s.viewMode == viewFFT || s.viewMode == viewSpectrogram || s.viewMode == viewBode
		},
		why: "a SPECTRUM view",
		acts: func(s *sv) []act {
			t := "Largest peak"
			if s.viewMode == viewBode {
				t = "Follow sweep"
			}
			return []act{{id: "home", t: t, run: func(c *Controller) error { c.specLargest(); return nil }}}
		},
		status: func(s *sv) string {
			switch {
			case s.viewMode == viewBode && s.ui.bodeIdx >= 0:
				return "on a point"
			case s.viewMode == viewBode:
				return "follows the sweep"
			case s.ui.specFSet:
				return "set by hand"
			}
			return "on the largest peak"
		},
	}
	xyX := pairRow("view.xy_x", "X-Y across", "The channel X-Y plots across.", func(c *Controller) *[2]int { return &c.xyCh }, func(s *sv) [2]int { return s.xyCh }, 0)
	xyY := pairRow("view.xy_y", "X-Y up", "The channel X-Y plots up.", func(c *Controller) *[2]int { return &c.xyCh }, func(s *sv) [2]int { return s.xyCh }, 1)
	return append([]*row{view, src, win, logs, second, peaks, xyX, xyY, persist, bodeRef, bodeDut, bodeClear, marker}, lookRows()...)
}

// pairRow is role k of a channel pair's row (math's operands, X-Y's axes):
// a choice between channels, on a scope with more than two (on two the pair
// is C1 and C2).
// TRLC-LINKS: REQ-DSO-212
func pairRow(id, label, help string, pair func(*Controller) *[2]int, get func(*sv) [2]int, k int) *row {
	r := &row{
		id: id, label: label, kind: wsview.Enum, help: help + " The other keeps its channel, or takes this one's.",
		minChans: 3, opts: chanOpts,
		get: func(s *sv) int { return get(s)[k] },
		set: func(c *Controller, v int) error { return c.setPairCh(pair(c), k, v) },
	}
	r.def = func(c *Controller) error { return r.set(c, k) }
	return r
}

// mathOpts are the Math row's choices, named for the channels it combines.
// TRLC-LINKS: REQ-DSO-212
func mathOpts(s *sv) []opt {
	return mathOptsBy[chMod(s.mathCh[0], maxChans)][chMod(s.mathCh[1], maxChans)]
}

// mathOptsBy are the Math row's choices for each pair of channels, made once.
var mathOptsBy = func() (o [maxChans][maxChans][]opt) {
	for i := range o {
		for j := range o[i] {
			a, b := fmt.Sprintf("C%d", i+1), fmt.Sprintf("C%d", j+1)
			o[i][j] = []opt{{0, "Off"}, {1, a + "+" + b}, {2, a + "-" + b}, {3, b + "-" + a}, {4, a + "x" + b}}
		}
	}
	return o
}()

// bodeChanRow is the Bode reference or DUT channel row: the engine's own
// setting, which the web's selectors set too, so the Bode view arms the
// channels chosen on either surface. Picking the other row's channel swaps
// the two.
// TRLC-LINKS: REQ-DSO-066
func bodeChanRow(id, label, help string, dut bool) *row {
	r := &row{
		id: id, label: label, kind: wsview.Enum, help: help,
		knob: "Bode measures with these. In SPECTRUM: " + viewWay(wsview.Spectrum, viewName(viewBode)) + ".",
		opts: chNameChoices,
		get: func(s *sv) int {
			if dut {
				return s.chOf(s.st.BodeDut)
			}
			return s.chOf(s.st.BodeRef)
		},
		set: func(c *Controller, v int) error { return c.setBodeChannel(dut, c.chOf(v)) },
	}
	r.def = func(c *Controller) error { return c.setBodeChannel(dut, b2ic(dut)) }
	return r
}

// ---- MEAS ----

var measOpts = []opt{{0, "Off"}, {1, "C1"}, {2, "C2"}, {3, "Both"}}

// measOptsN are a measurement's channel choices on a scope with more than
// two: each channel alone, or all of them (bit n is channel n+1).
var measOptsN = [maxChans + 1][]opt{
	3: {{0, "Off"}, {1, "C1"}, {2, "C2"}, {4, "C3"}, {7, "All"}},
	4: {{0, "Off"}, {1, "C1"}, {2, "C2"}, {4, "C3"}, {8, "C4"}, {15, "All"}},
}

// measChanOpts are the MEAS rows' choices on this scope.
// TRLC-LINKS: REQ-DSO-217
func measChanOpts(s *sv) []opt {
	if s.nch > 2 && s.nch <= maxChans {
		return measOptsN[s.nch]
	}
	return measOpts
}

// measRows are the MEAS tab's rows.
// TRLC-LINKS: REQ-DSO-066
func measRows() []*row {
	readouts := &row{
		id: "meas.readouts", label: "Readouts", kind: wsview.Enum,
		help: "Show the chosen measurements on SCOPE's Y-T picture, beside each channel's Vpp and frequency.",
		opts: staticOpts(onOff),
		get:  func(s *sv) int { return b2ic(s.showMeas) },
		set: func(c *Controller, v int) error {
			c.SetMeasOn(v == 1)
			return nil
		},
		def: func(c *Controller) error { c.SetMeasOn(false); return nil },
	}
	clearRow := &row{
		id: "meas.clear", label: "Clear all", kind: wsview.Action,
		help: "Remove every chosen measurement.",
		acts: func(s *sv) []act {
			return []act{{id: actClear, t: "Clear all", dim: len(s.meas) == 0, run: func(c *Controller) error { c.clearMeas(); return nil }}}
		},
		status: func(s *sv) string { return fmt.Sprintf("%d of at most %d", len(s.meas), maxMeasItems) },
	}
	stats := &row{
		id: "meas.stats", label: labelStats, kind: wsview.Action,
		help: "Start the MEASURE statistics over (they also start over when a setting changes).",
		acts: func(*sv) []act {
			return []act{{id: "zero", t: "Zero", run: func(c *Controller) error { c.statsReset(); return nil }}}
		},
	}
	rows := []*row{readouts, clearRow, stats}
	for i, p := range measParams {
		r := &row{
			id: "meas." + p.id, label: p.label, kind: wsview.Enum, meas: i + 1,
			help: "Show the " + strings.ToLower(p.label) + " of CH1, CH2 or both in the readouts and the MEASURE statistics.",
			opts: measChanOpts,
			get: func(s *sv) int {
				v := 0
				for _, it := range s.meas {
					if it.param == i {
						v |= 1 << it.ch
					}
				}
				return v
			},
			set: func(c *Controller, v int) error { c.setMeasParam(i, v); return nil },
			def: func(c *Controller) error { c.setMeasParam(i, 0); return nil },
		}
		rows = append(rows, r)
	}
	return rows
}

// ---- CURS ----

// cursRows are the CURS tab's rows.
// TRLC-LINKS: REQ-DSO-066
func cursRows() []*row {
	mode := &row{
		id: "curs.mode", label: "Cursors", kind: wsview.Enum,
		help: "Off, two time cursors or two voltage cursors.",
		knob: "SCOPE and MEASURE: Adjust moves a cursor, its push takes the other one.",
		opts: staticOpts([]opt{{0, "Off"}, {1, "Time"}, {2, "Volts"}}),
		get: func(s *sv) int {
			if !s.curOn {
				return 0
			}
			return 1 + s.curType
		},
		set: func(c *Controller, v int) error { c.setCursorMode(v); return nil },
		def: func(c *Controller) error { c.setCursorMode(0); return nil },
	}
	on := func(s *sv) bool { return s.curOn }
	pos := func(k int) *row {
		name := "a"
		if k == 1 {
			name = "b"
		}
		r := &row{
			id: "curs." + name, label: "Cursor " + strings.ToUpper(name), kind: wsview.Number,
			help: "The cursor's time from the trigger, or its volts. It stays on the signal: a timebase, V/div or offset change moves it on the screen, not off its time or level.",
			rel:  on, why: "Cursors on",
			unitOf: func(s *sv) string {
				if s.curType == 1 {
					return "V"
				}
				return "s"
			},
			val: func(s *sv) float64 {
				if s.curType == 1 {
					return s.curV[k]
				}
				return s.curT[k]
			},
			text: func(s *sv) string { return cursorText(s, k) },
			lim:  cursorRange,
			step: func(s *sv) float64 { // a hundredth of the screen
				lo, hi := cursorRange(s)
				return (hi - lo) / 100
			},
			fmtS: func(s *sv, v float64) string {
				if s.curType == 1 {
					return si(v, "V")
				}
				return si(v, "s")
			},
			setN: func(c *Controller, v float64) error { c.setCursorAt(k, v); return nil },
			presets: func(*sv) []preset {
				return []preset{
					{t: "Centre", run: func(c *Controller) error { c.centreCursor(k); return nil }},
					{t: "At trigger", run: func(c *Controller) error { c.cursorAtTrigger(k); return nil }},
				}
			},
			def: func(c *Controller) error { c.centreCursor(k); return nil },
		}
		r.stepN = func(c *Controller, n int) error { // a step a detent, accelerated by a fast spin
			s := c.snap()
			lo, hi := r.lim(s)
			return r.setN(c, clampF(r.val(s)+float64(n)*r.step(s), lo, hi))
		}
		r.knob = "SCOPE and MEASURE: Adjust moves it (its push: the other cursor); click by click is fine, a quick turn coarse."
		return r
	}
	active := &row{
		id: "curs.active", label: "Adjust moves", kind: wsview.Enum,
		help: "The cursor Adjust moves in SCOPE and MEASURE; its push swaps them there.",
		rel:  on, why: "Cursors on",
		opts: staticOpts([]opt{{0, "Cursor A"}, {1, "Cursor B"}}),
		get:  func(s *sv) int { return s.curSel },
		set: func(c *Controller, v int) error {
			c.mu.Lock()
			c.curSel = v & 1
			c.mu.Unlock()
			return nil
		},
		def: func(c *Controller) error {
			c.mu.Lock()
			c.curSel = 0
			c.mu.Unlock()
			return nil
		},
	}
	return []*row{mode, pos(0), pos(1), active}
}

// cursorText is a cursor's signal time or volts and where the screen shows
// it: "+1.2us (4.2div)", "+3ms (right)" off the screen.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-217
func cursorText(s *sv, k int) string {
	d, at := cursorDiv(s, k), ""
	if s.curType == 1 {
		switch {
		case d < 0:
			at = "below"
		case d > 8:
			at = "above"
		}
	} else {
		switch {
		case d < 0:
			at = "left"
		case d > 10:
			at = "right"
		}
	}
	if at == "" {
		at = strconv.FormatFloat(d, 'f', 1, 64) + "div"
	}
	if s.curType == 1 {
		return sgnSI(s.curV[k&1], "V") + " (" + at + ")"
	}
	return sgnSI(s.curT[k&1], "s") + " (" + at + ")"
}

// cursorRange is the times (or the voltage cursors' channel's volts) the
// screen spans now.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-217
func cursorRange(s *sv) (lo, hi float64) {
	if s.curType == 1 {
		a, b := cursorVoltAt(s, 1, s.curVCh), cursorVoltAt(s, 0, s.curVCh)
		return min(a, b), max(a, b)
	}
	return cursorTimeAt(s, 0), cursorTimeAt(s, 1)
}

// cursorDiv is a cursor's position in divisions (beyond the screen's when
// its signal time or level is off the screen).
// TRLC-LINKS: REQ-DSO-212
func cursorDiv(s *sv, k int) float64 {
	if s.curType == 1 {
		return math.Round((1-s.curY[k])*800) / 100
	}
	return math.Round(s.curX[k]*1000) / 100
}

// ---- MATH/REF (COMPARE) ----

// maskTolNames label the mask tolerance presets (±samples / ±codes).
// TRLC-LINKS: REQ-DSO-212
func maskTolOpts(s *sv) []opt {
	var o []opt
	cpd := s.cpdOf(s.st.TrigSource)
	for i, t := range maskTols {
		if cpd == defaultCodesPerDiv {
			o = append(o, opt{i, fmt.Sprintf("%dpt/%dcd", t[0], t[1])})
			continue
		}
		o = append(o, opt{i, fmt.Sprintf("%dpt/%.2gdiv", t[0], float64(t[1])/defaultCodesPerDiv)})
	}
	return o
}

// stackDepths are the master's stack depths (captures averaged).
var stackDepths = []int{16, 32, 64, 128, 256}

// cmpRows are the MATH/REF tab's rows.
// TRLC-LINKS: REQ-DSO-212
func cmpRows() []*row {
	mathRow := &row{
		id: "cmp.math", label: "Math", kind: wsview.Enum,
		help: "Show a computed trace from both channels.",
		knob: "COMPARE workspace: the MATH row, Adjust push = next.",
		opts: mathOpts,
		get:  func(s *sv) int { return s.mathMode },
		set:  func(c *Controller, v int) error { return c.setMath(v) },
		def:  func(c *Controller) error { return c.setMath(0) },
	}
	store := func(i int) *row {
		n := "AB"[i : i+1]
		return &row{
			id: "cmp.store_" + strings.ToLower(n), label: "Store Ref " + n, kind: wsview.Action,
			help: "Store the screen as reference " + n + " and show it (COMPARE: the REF " + n + " row push), or delete it.",
			acts: func(s *sv) []act {
				return []act{
					// a stored one is replaced by its own action, never by a store that knew nothing of it
					{id: choose(s.refHas[i], actReplace, actStore), t: choose(s.refHas[i], "Replace", "Store now"), undo: undoStore + n, run: func(c *Controller) error { return c.storeRefAct(i) }},
					{id: actClear, t: labelClear, dim: !s.refHas[i], undo: undoClear + n, run: func(c *Controller) error { return c.clearRefUndo(i) }},
				}
			},
			status: func(s *sv) string {
				if !s.refHas[i] {
					return "empty"
				}
				what := "holds C1"
				if s.refC2[i] {
					what = "holds C1 and C2"
				}
				return what + " at " + si(s.refTdiv[i], "s") + "/div"
			},
		}
	}
	show := func(i int) *row {
		n := "AB"[i : i+1]
		r := &row{
			id: "cmp.show_" + strings.ToLower(n), label: "Show Ref " + n, kind: wsview.Enum,
			help: "Display the stored reference " + n + ".",
			rel:  func(s *sv) bool { return s.refHas[i] }, why: "Ref " + n + " stored",
			opts: staticOpts(onOff),
			get:  func(s *sv) int { return b2ic(s.refShow[i]) },
			set:  func(c *Controller, v int) error { return c.showRef(i, v == 1) },
		}
		return r
	}
	sa, sb := store(0), store(1)
	sa.hdr = "REFERENCES"
	clearRow := &row{
		id: "cmp.clear_refs", label: "Clear refs", kind: wsview.Action, help: "Delete both references.",
		acts: func(s *sv) []act {
			return []act{{id: actClear, t: "Clear A + B", dim: !s.refHas[0] && !s.refHas[1], undo: undoClear, run: (*Controller).clearRefsUndo}}
		},
	}
	maskMode := &row{
		id: "cmp.mask", label: "Mask test", kind: wsview.Enum, hdr: "MASK TEST",
		help: "Count captures that leave the mask, and optionally stop on the first.",
		knob: "COMPARE workspace: the MASK row's push steps Off, count, stop on fail; it keeps the mask.",
		opts: staticOpts([]opt{{0, "Off"}, {1, "Test"}, {2, "Stop on fail"}}),
		get:  func(s *sv) int { return s.st.MaskMode },
		set:  func(c *Controller, v int) error { return c.setMaskMode(v) },
		def:  func(c *Controller) error { return c.setMaskMode(0) },
	}
	build := &row{
		id: "cmp.build_mask", label: "Build mask", kind: wsview.Action,
		help: "Make a mask around the trigger source's live captures (the frames and tolerance below).",
		acts: func(s *sv) []act {
			return []act{{id: "build", t: "Build now", dim: s.maskBusy, run: func(c *Controller) error { c.maskBuildStart(); return nil }}}
		},
		status: func(s *sv) string {
			// the build's progress, or why it failed: the phone reads the
			// reason here, not only on the LCD
			msg := strings.TrimPrefix(s.maskMsg, "MASK: ")
			switch {
			case s.maskBusy && strings.HasPrefix(msg, "building"):
				return msg
			case s.maskBusy:
				return "building"
			case s.st.MaskSet:
				return "ready"
			case strings.HasPrefix(msg, "build failed"):
				return msg
			}
			return "none"
		},
	}
	clearMask := &row{
		id: "cmp.clear_mask", label: "Clear mask", kind: wsview.Action,
		help: "Remove the mask: its test goes off, its counts and captured failures are zeroed, and a build or master under way stops.",
		acts: func(s *sv) []act {
			return []act{{id: actClear, t: labelClear, dim: !s.st.MaskSet && !s.maskBusy && !s.stacking, run: (*Controller).clearMaskAction}}
		},
	}
	frames := &row{
		id: "cmp.mask_frames", label: "Build frames", kind: wsview.Enum,
		help: "Captures a mask build gathers.", opts: staticOpts([]opt{{16, "16"}, {32, "32"}, {64, "64"}, {128, "128"}}),
		get: func(s *sv) int { return s.maskN },
		set: func(c *Controller, v int) error {
			c.mu.Lock()
			c.maskN = v
			c.mu.Unlock()
			return nil
		},
	}
	frames.def = func(c *Controller) error { return frames.set(c, 32) }
	tol := &row{
		id: "cmp.mask_tol", label: "Tolerance", kind: wsview.Enum,
		help: "The mask's margin: +/- samples across, +/- codes up and down.", opts: maskTolOpts,
		get: func(s *sv) int { return s.maskTol },
		set: func(c *Controller, v int) error {
			c.mu.Lock()
			c.maskTol = clampInt(v, 0, len(maskTols)-1)
			c.mu.Unlock()
			return nil
		},
	}
	tol.def = func(c *Controller) error { return tol.set(c, 1) }
	counters := &row{
		id: "cmp.counters", label: "Counters", kind: wsview.Action, help: "Zero the pass/fail counts.",
		acts: func(*sv) []act { return []act{{id: "reset", t: "Reset", run: (*Controller).resetMaskCounters}} },
		status: func(s *sv) string {
			return fmt.Sprintf("pass %d  fail %d", s.st.MaskPass, s.st.MaskFail) + maskSkipText(s) + notTesting(s)
		},
	}
	depthOpts := func(*sv) []opt {
		var o []opt
		for _, n := range stackDepths {
			o = append(o, opt{n, strconv.Itoa(n)})
		}
		return o
	}
	depth := &row{
		id: "cmp.master_depth", label: "Master depth", kind: wsview.Enum, hdr: "MASTER",
		help: "Captures a master averages (COMPARE: F5 again stacks it).",
		opts: depthOpts,
		get:  func(s *sv) int { return s.stackN },
		set: func(c *Controller, v int) error {
			c.mu.Lock()
			c.stackN = v
			c.mu.Unlock()
			return nil
		},
	}
	depth.def = func(c *Controller) error { return depth.set(c, 64) }
	master := &row{
		id: "cmp.stack_master", label: "Stack master", kind: wsview.Action,
		help: "Average the trigger source into REF A, build the mask from it, then test raw captures (COMPARE: F5 again).",
		acts: func(s *sv) []act {
			if s.stacking {
				return []act{{id: "cancel", t: labelCancel, run: func(c *Controller) error { c.stackCancel("", false); return nil }}}
			}
			return []act{{id: "stack", t: "Stack now", run: (*Controller).stackMasterAct}}
		},
		status: func(s *sv) string {
			if s.stacking {
				return "stacking"
			}
			if s.ui.hasMaster {
				return fmt.Sprintf("REF A: %d x C%d", s.ui.masterN, s.ui.masterSrc+1)
			}
			return "none"
		},
	}
	mathA := pairRow("cmp.math_a", "Math A", "The first channel math combines.", func(c *Controller) *[2]int { return &c.mathCh }, func(s *sv) [2]int { return s.mathCh }, 0)
	mathB := pairRow("cmp.math_b", "Math B", "The second channel math combines.", func(c *Controller) *[2]int { return &c.mathCh }, func(s *sv) [2]int { return s.mathCh }, 1)
	return []*row{mathRow, mathA, mathB, sa, show(0), sb, show(1), clearRow, maskMode, build, clearMask, frames, tol, counters, depth, master}
}

// ---- BUS ----

// protoOpts are the decoders, the serial trigger takes every one, and Auto:
// not a decoder but the detection that picks one and fills in its settings
// (last, so Position < > steps through the decoders without detecting).
var protoOpts = []opt{
	{framecalc.ProtoOff, "Off"},
	{framecalc.ProtoUART, "UART"},
	{framecalc.ProtoI2C, "I2C"},
	{framecalc.ProtoSPI, "SPI"},
	{framecalc.ProtoManchester, "Manch"},
	{framecalc.ProtoSENT, "SENT"},
	{framecalc.ProtoCAN, "CAN"},
	{framecalc.ProtoMIL1553, "1553"},
	{framecalc.ProtoARINC429, "ARINC"},
	{framecalc.ProtoUSB, "USB"},
	{framecalc.ProtoFlexRay, "FlexRay"},
	{framecalc.ProtoLIN, "LIN"},
	{framecalc.ProtoDMX, "DMX512"},
	{framecalc.ProtoMIDI, "MIDI"},
	{framecalc.ProtoModbus, "Modbus"},
	{framecalc.ProtoOneWire, "1-Wire"},
	{framecalc.ProtoWS281x, "WS281x"},
	{framecalc.ProtoDHT, "DHT"},
	{framecalc.ProtoCEC, "CEC"},
	{framecalc.ProtoJ1850, "J1850"},
	{framecalc.ProtoIRNEC, "IR NEC"},
	{framecalc.ProtoIRSIRC, "IR Sony"},
	{framecalc.ProtoIRRC5, "IR RC-5"},
	{framecalc.ProtoIRRC6, "IR RC-6"},
	{framecalc.ProtoDALI, "DALI"},
	{framecalc.ProtoUSBPD, "USB PD"},
	{framecalc.ProtoSPDIF, "S/PDIF"},
	{framecalc.ProtoPS2, "PS/2"},
	{framecalc.ProtoSWD, "SWD"},
	{framecalc.ProtoMDIO, "MDIO"},
	{framecalc.ProtoWiegand, "Wiegand"},
	{framecalc.ProtoQuad, "Quadrature"},
	{framecalc.ProtoStepper, "Stepper"},
	{framecalc.ProtoPWM, "PWM"},
	{framecalc.ProtoRCEncode, "RC encode"},
	{framecalc.ProtoOOK, "OOK"},
	{framecalc.ProtoMiller, "Miller"},
	{framecalc.ProtoMorse, "Morse"},
	{framecalc.ProtoDCF77, "DCF77"},
	{framecalc.ProtoEM4100, "EM4100"},
	{framecalc.ProtoEM4305, "EM4305"},
	{framecalc.ProtoT55xx, "T55xx"},
	{framecalc.ProtoSWIM, "SWIM"},
	{framecalc.ProtoSDQ, "SDQ"},
	{framecalc.ProtoPJDL, "PJON"},
	{framecalc.ProtoDSI, "DSI"},
	{framecalc.ProtoQi, "Qi"},
	{framecalc.ProtoSDCard, "SD card"},
	{framecalc.ProtoPDI, "PDI"},
	{framecalc.ProtoCJTAG, "cJTAG"},
	{framecalc.ProtoMaple, "Maple"},
	{framecalc.ProtoCaliper, "Caliper"},
	{framecalc.ProtoIRMP, "IR multi"},
	{framecalc.ProtoAuto, labelAuto},
}

// protoName names a protocol number.
// TRLC-LINKS: REQ-DSO-214
func protoName(p int) string {
	for _, o := range protoOpts {
		if o.v == p {
			return o.t
		}
	}
	return "?"
}

// bitRates are the Bit rate row's knob steps: the rates the bit-rate buses
// run at.
var bitRates = []float64{10e3, 12.5e3, 50e3, 100e3, 125e3, 250e3, 500e3, 1e6, 1.5e6, 2e6, 2.5e6, 5e6, 10e6}

// standardRate is a bit rate a detection measured, moved onto the Bit rate
// row's rate within 3 % of it, as a UART's baud is (a 1 Mbit/s Manchester bus
// measures 998 kb/s on one record, a 500 kbit/s CAN bus 509 kb/s); otherwise
// it stands.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-222
func standardRate(rate int) int {
	for _, r := range bitRates {
		if math.Abs(float64(rate)-r) <= 0.03*r {
			return int(r)
		}
	}
	return rate
}

// bauds are the standard UART rates the Baud row writes out.
var bauds = []int{1200, 2400, 4800, 9600, 19200, 38400, 57600, 115200, 230400, 460800, 921600}

// rateProto reports a protocol whose bit rate is a setting (DecBaud).
// TRLC-LINKS: REQ-DSO-214
func rateProto(p int) bool {
	switch p {
	case framecalc.ProtoManchester, framecalc.ProtoCAN, framecalc.ProtoMIL1553, framecalc.ProtoARINC429,
		framecalc.ProtoUSB, framecalc.ProtoFlexRay:
		return true
	}
	return false
}

// lineProto reports a single-line protocol (one channel: the Source row).
// TRLC-LINKS: REQ-DSO-214
func lineProto(p int) bool {
	return p != framecalc.ProtoOff && p != framecalc.ProtoAuto && !framecalc.TwoLine(p)
}

// baudProto reports a protocol whose rate is a UART's (the Baud row): UART,
// LIN and Modbus RTU.
// TRLC-LINKS: REQ-DSO-214
func baudProto(p int) bool {
	return p == framecalc.ProtoUART || p == framecalc.ProtoLIN || p == framecalc.ProtoModbus
}

// clockedProto reports a protocol on a clock and a data line (the CLK and
// DATA rows): SPI, PS/2, SWD, MDIO and Wiegand (D0 and D1).
// TRLC-LINKS: REQ-DSO-214
func clockedProto(p int) bool { return framecalc.TwoLine(p) && p != framecalc.ProtoI2C }

// defaultRate is a protocol's usual bit rate, seeded when it is chosen.
// TRLC-LINKS: REQ-DSO-214
func defaultRate(p int) int {
	switch p {
	case framecalc.ProtoCAN:
		return 500000
	case framecalc.ProtoMIL1553, framecalc.ProtoManchester:
		return 1000000
	case framecalc.ProtoARINC429:
		return 100000
	case framecalc.ProtoUSB:
		return 1500000
	case framecalc.ProtoFlexRay:
		return 10000000
	}
	if r, ok := protoRates[p]; ok {
		return r
	}
	return 115200
}

// protoRates are the usual rates of the protocols beyond the first ten: the
// bit rate a hardware matcher needs (the clocked ones' clock, the pulse
// codes' bit), seeded when one is chosen and filled in by Auto.
var protoRates = map[int]int{
	framecalc.ProtoLIN: 19200, framecalc.ProtoDMX: 250000, framecalc.ProtoMIDI: 31250,
	framecalc.ProtoModbus: 19200, framecalc.ProtoOneWire: 16300, framecalc.ProtoWS281x: 800000, framecalc.ProtoDHT: 10000,
	framecalc.ProtoCEC: 417, framecalc.ProtoJ1850: 10400, framecalc.ProtoIRNEC: 889, framecalc.ProtoIRSIRC: 1667,
	framecalc.ProtoIRRC5: 562, framecalc.ProtoIRRC6: 1126, framecalc.ProtoDALI: 1200, framecalc.ProtoUSBPD: 300000,
	framecalc.ProtoSPDIF: 3072000, framecalc.ProtoPS2: 12500, framecalc.ProtoSWD: 1000000, framecalc.ProtoMDIO: 2500000,
	framecalc.ProtoWiegand: 1000,
	// an encoder's, a stepper's and a PWM's steps or periods a second, an RC
	// code's short pulse, Oregon's bit, a Morse unit, the DCF77 second, a
	// tag's bit (RF/64), a reader's field, the clocked buses' clocks, the IR
	// codes' unit
	framecalc.ProtoQuad: 1000, framecalc.ProtoStepper: 1000, framecalc.ProtoPWM: 1000, framecalc.ProtoRCEncode: 2857,
	framecalc.ProtoOOK: 1024, framecalc.ProtoMiller: 106000, framecalc.ProtoMorse: 17, framecalc.ProtoDCF77: 1,
	framecalc.ProtoEM4100: 1953, framecalc.ProtoEM4305: 125000, framecalc.ProtoT55xx: 125000, framecalc.ProtoSWIM: 363636,
	framecalc.ProtoSDQ: 98425, framecalc.ProtoPJDL: 22727, framecalc.ProtoDSI: 600, framecalc.ProtoQi: 2000,
	framecalc.ProtoSDCard: 400000, framecalc.ProtoPDI: 1000000, framecalc.ProtoCJTAG: 1000000, framecalc.ProtoMaple: 2000000,
	framecalc.ProtoCaliper: 12500, framecalc.ProtoIRMP: 1786,
}

// i2cMatchRows are the address and the direction of the I2C transactions the
// serial trigger takes.
// TRLC-LINKS: REQ-DSO-214
func i2cMatchRows(serialBus func(*sv) bool) (addr, dir *row) {
	addr = numRow(rowI2CAddr, "I2C address", "", func(s *sv) float64 {
		if !s.hasSerial {
			return -1
		}
		return float64(s.serial.Addr)
	}, constLim(-1, 127), constStep(1), func(c *Controller, v float64) error { return c.setI2CAddr(int(math.Round(v))) },
		func(v float64) string {
			if v == -1 {
				return "Any"
			}
			return hexText(v)
		})
	addr.whole = true // written in hex
	addr.help = "The I2C address the serial trigger requires (Any: every address)."
	addr.rel, addr.why = func(s *sv) bool { return serialBus(s) && s.decProto == framecalc.ProtoI2C }, "Protocol = I2C"
	addr.presets = func(*sv) []preset { return []preset{{t: "Any", v: -1}} }
	addr.def = func(c *Controller) error { return c.setI2CAddr(-1) }
	dir = &row{
		id: rowI2CDir, label: "I2C direction", kind: wsview.Enum,
		help: "The I2C transactions the serial trigger takes: writes to the device, reads from it, or either.",
		rel:  addr.rel, why: addr.why,
		opts: staticOpts([]opt{{2, "Either"}, {0, "Write"}, {1, "Read"}}),
		get: func(s *sv) int {
			if !s.hasSerial {
				return 2
			}
			return s.serial.RW
		},
		set: func(c *Controller, v int) error { return c.setI2CDir(v) },
		def: func(c *Controller) error { return c.setI2CDir(2) },
	}
	return addr, dir
}

// isSPI reports SPI as the decoder.
// TRLC-LINKS: REQ-DSO-214
func isSPI(s *sv) bool { return s.decProto == framecalc.ProtoSPI }

// spiRows are SPI's own rows: its clock mode and its bit order.
// TRLC-LINKS: REQ-DSO-214
func spiRows() (spiMode, bitOrder *row) {
	spiMode = &row{
		id: "bus.spi_mode", label: "SPI mode", kind: wsview.Enum, help: "Clock polarity and phase (CPOL, CPHA).",
		rel: isSPI, why: "Protocol = SPI", opts: staticOpts([]opt{{0, "0"}, {1, "1"}, {2, "2"}, {3, "3"}}),
		get: func(s *sv) int { return b2ic(s.decCPOL)<<1 | b2ic(s.decCPHA) },
		set: func(c *Controller, v int) error {
			c.mu.Lock()
			c.decCPOL, c.decCPHA = v&2 != 0, v&1 != 0
			c.auto = autoWatch{} // set by hand
			c.mu.Unlock()
			c.syncSerialBus()
			return nil
		},
	}
	bitOrder = &row{
		id: "bus.bit_order", label: "Bit order", kind: wsview.Enum, help: "Which bit of an SPI word comes first.",
		rel: isSPI, why: "Protocol = SPI", opts: staticOpts([]opt{{0, "MSB first"}, {1, "LSB first"}}),
		get: func(s *sv) int { return b2ic(s.decLSB) },
		set: func(c *Controller, v int) error {
			c.mu.Lock()
			c.decLSB = v == 1
			c.auto = autoWatch{} // set by hand
			c.mu.Unlock()
			c.syncSerialBus()
			return nil
		},
	}
	bitOrder.def = func(c *Controller) error { return bitOrder.set(c, 0) }
	return spiMode, bitOrder
}

// busTabRows are the BUS tab's rows: the decoder, its stream, the lines,
// the serial trigger's match and the layers.
// TRLC-LINKS: REQ-DSO-214
func busTabRows() []*row {
	decOn := func(s *sv) bool { return s.decProto != framecalc.ProtoOff }
	proto := &row{
		id: "bus.protocol", label: "Protocol", kind: wsview.Enum,
		help:  "Protocol decoder for the bus on the inputs. Auto detects the bus once and fills in the protocol and its settings.",
		knob:  "F1..F5 hold Off, Auto, UART, I2C, SPI; Position < > reaches every decoder. Auto again detects again.",
		opts:  staticOpts(protoOpts),
		quick: []int{framecalc.ProtoOff, framecalc.ProtoAuto, framecalc.ProtoUART, framecalc.ProtoI2C, framecalc.ProtoSPI},
		get:   func(s *sv) int { return s.decProto },
		// the decoder in use stays until Auto fills in what it found: the row,
		// the phone and the web say a detection runs, not the old decoder
		busy: func(s *sv) string {
			if s.ui.busDetecting {
				return "Auto: detecting..."
			}
			return ""
		},
		long: func(s *sv) string {
			switch {
			case s.ui.busDetecting:
				return "Auto: detecting..."
			case s.decAuto:
				return protoName(s.decProto) + " (Auto)"
			}
			return protoName(s.decProto)
		},
		set: func(c *Controller, v int) error { return c.setDecProto(v) },
		def: func(c *Controller) error { return c.setDecProto(framecalc.ProtoOff) },
	}
	format := &row{
		id: "bus.strip_format", label: "Strip format", kind: wsview.Enum,
		help: "Format of the decode strip under the trace: Hex, String (text) or both. The BUS packet list always shows hex and string.",
		knob: "Set here only (default Hex).",
		rel:  decOn, why: whyDecodeOn,
		opts: staticOpts([]opt{{0, "Hex"}, {1, "String"}, {2, "Hex+String"}}),
		get:  func(s *sv) int { return s.decFormat },
		set: func(c *Controller, v int) error {
			c.mu.Lock()
			c.decFormat = mod3(v)
			c.mu.Unlock()
			return nil
		},
	}
	format.def = func(c *Controller) error { return format.set(c, 0) }
	baudOpts := func(s *sv) []opt {
		var o []opt
		std := false
		for _, b := range bauds {
			o = append(o, opt{b, baudName(b)})
			std = std || b == s.decBaud
		}
		if !std && s.decBaud > 0 && baudProto(s.decProto) {
			o = append(o, opt{s.decBaud, baudName(s.decBaud)})
			slices.SortFunc(o, func(a, b opt) int { return a.v - b.v }) // in its place: < and > go through them in order
		}
		return o
	}
	baud := &row{
		id: "bus.baud", label: "Baud", kind: wsview.Enum, hdr: "UART AND LINE BUSES",
		help: "UART, LIN or Modbus RTU bit rate.", knob: "F1..F5 hold the common rates; Position < > reaches all; typed entry takes any rate.",
		rel: func(s *sv) bool { return baudProto(s.decProto) }, why: "Protocol = UART, LIN or Modbus",
		opts:  baudOpts,
		quick: []int{9600, 19200, 38400, 57600, 115200},
		get:   func(s *sv) int { return s.decBaud },
		long:  func(s *sv) string { return fmt.Sprintf("%d baud", s.decBaud) },
		parse: func(_ *sv, t string) (int, bool) {
			v, err := parseNumber(t, "Bd")
			if err != nil || v < 50 || v > maxDecBaud {
				return 0, false
			}
			return int(math.Round(v)), true
		},
		set: func(c *Controller, v int) error { return c.setDecBaud(v) },
		def: func(c *Controller) error { return c.setDecBaud(115200) },
	}
	rate := numRow("bus.bit_rate", "Bit rate", "bit/s", func(s *sv) float64 { return float64(s.decBaud) },
		constLim(1000, 20e6), constStep(0), func(c *Controller, v float64) error { return c.setDecBaud(int(math.Round(v))) },
		func(v float64) string { return si(v, "bit/s") })
	rate.help = "Bit rate of Manchester, CAN, MIL-1553, ARINC 429, USB (1.5 or 12 Mbit/s) or FlexRay."
	rate.rel, rate.why = func(s *sv) bool { return rateProto(s.decProto) }, "a bit-rate protocol"
	rate.ladder = func(*sv) []float64 { return bitRates }
	rate.stepN = func(c *Controller, n int) error {
		l := rate.ladder(nil)
		i := nearestLadder(l, math.Max(1, rate.val(c.snap())))
		return c.setDecBaud(int(l[clampInt(i+n, 0, len(l)-1)]))
	}
	rate.def = func(c *Controller) error { return c.setDecBaud(defaultRate(c.snap().decProto)) }
	line := &row{
		id: "bus.source", label: "Source", kind: wsview.Enum,
		help: "Channel carrying the line.", rel: func(s *sv) bool { return lineProto(s.decProto) }, why: "a single-line protocol",
		opts: chanOpts,
		get:  func(s *sv) int { return s.decChA },
		set:  func(c *Controller, v int) error { return c.setDecRole(true, v) },
		def:  func(c *Controller) error { return c.setDecRole(true, 0) },
	}
	isI2C := func(s *sv) bool { return s.decProto == framecalc.ProtoI2C }
	scl := &row{
		id: "bus.scl", label: "SCL", kind: wsview.Enum, hdr: "I2C", help: "I2C clock channel.",
		rel: isI2C, why: "Protocol = I2C", opts: chanOpts,
		get: func(s *sv) int { return s.decChA },
		set: func(c *Controller, v int) error { return c.setDecRole(true, v) },
	}
	sda := &row{
		id: "bus.sda", label: "SDA", kind: wsview.Enum, help: "I2C data channel.",
		rel: isI2C, why: "Protocol = I2C", opts: chanOpts,
		get: func(s *sv) int { return s.decChB },
		set: func(c *Controller, v int) error { return c.setDecRole(false, v) },
	}
	isClocked := func(s *sv) bool { return clockedProto(s.decProto) }
	clk := &row{
		id: "bus.clk", label: "CLK", kind: wsview.Enum, hdr: "SPI AND CLOCKED BUSES",
		help: "Clock channel: SPI CLK, PS/2 CLK, SWD SWCLK, MDIO MDC, SD CLK, PDI_CLK, cJTAG TCKC, Maple SDCKA, caliper CLK; Wiegand D0; an encoder's A, a stepper's STEP.",
		rel:  isClocked, why: "Protocol = SPI or a clocked two-line bus", opts: chanOpts,
		get: func(s *sv) int { return s.decChA },
		set: func(c *Controller, v int) error { return c.setDecRole(true, v) },
	}
	data := &row{
		id: "bus.data", label: "DATA", kind: wsview.Enum,
		help: "Data channel: SPI DATA, PS/2 DATA, SWD SWDIO, MDIO MDIO, SD CMD, PDI_DATA, cJTAG TMSC, Maple SDCKB, caliper DATA; Wiegand D1; an encoder's B, a stepper's DIR.",
		rel:  isClocked, why: "Protocol = SPI or a clocked two-line bus", opts: chanOpts,
		get: func(s *sv) int { return s.decChB },
		set: func(c *Controller, v int) error { return c.setDecRole(false, v) },
	}
	spiMode, bitOrder := spiRows()
	serialBus := func(s *sv) bool { return s.hasSerial && s.decProto != framecalc.ProtoOff }
	match := &row{
		id: "bus.match", label: "Match bytes", kind: wsview.Bytes, hdr: "SERIAL TRIGGER",
		help: "Bytes the serial trigger waits for: hex like 55 AA, A? = one nibble, ?? = any byte, ERR = a framing error.",
		knob: "From screen: pick bytes you see decoded.",
		rel:  serialBus, why: "a Protocol (decode on); the match can be preset", early: true,
		def: func(c *Controller) error { return c.setMatchTokens(nil) },
	}
	arm := &row{
		id: "bus.trigger_on", label: "Trigger on it", kind: wsview.Enum,
		help: "On: trigger type Serial, firing on the match with the protocol above.",
		rel:  serialBus, why: whyDecodeOn,
		opts: staticOpts(onOff),
		get:  func(s *sv) int { return b2ic(s.st.SerialMode != 0) },
		set: func(c *Controller, v int) error {
			if v == 1 {
				return c.armSerial()
			}
			if c.eng.Snapshot().SerialMode != 0 {
				c.setTrigTypeIndex(c.eng.Snapshot(), 0)
			}
			return nil
		},
	}
	arm.def = func(c *Controller) error { return arm.set(c, 0) }
	addr, dir := i2cMatchRows(serialBus)
	parity := parityRow()
	rows := append([]*row{proto, format}, streamRows()...)
	rows = append(rows, baud, rate, dataRateRow(), oneWireRow(), parity, lineRow(), line, scl, sda, clk, data, spiMode, bitOrder)
	rows = append(rows, spiTimingRows(isSPI)...)
	rows = append(rows, busDetectRow())
	rows = append(rows, layerRows()...)
	return append(rows, match, arm, addr, dir, receiverRow())
}

// dataRateRow is the BUS tab's data rate row: the bit rate a CAN FD bus
// switches to for its data, on Auto the one the frames' CRCs check at.
// TRLC-LINKS: REQ-DSO-214
func dataRateRow() *row {
	opts := []opt{{0, labelAuto}}
	for _, b := range decode.CANDataBauds() {
		opts = append(opts, opt{b, si(float64(b), "bit/s")})
	}
	r := &row{
		id: "bus.data_rate", label: "Data rate", kind: wsview.Enum,
		help: "Bit rate a CAN FD bus switches to for a frame's data. Auto finds it among the usual rates by the frames' CRCs; frames at a rate it does not find read DATA RATE?",
		rel:  func(s *sv) bool { return s.decProto == framecalc.ProtoCAN }, why: "Protocol = CAN",
		opts: staticOpts(opts),
		get:  func(s *sv) int { return s.decDataBaud },
		long: func(s *sv) string {
			switch f := s.busFound; {
			case s.decDataBaud > 0:
				return si(float64(s.decDataBaud), "bit/s")
			case f.proto == s.decProto && f.baud == s.decBaud && f.dataBaud > 0:
				return labelAuto + ": " + si(float64(f.dataBaud), "bit/s")
			}
			return labelAuto
		},
		set: func(c *Controller, v int) error {
			c.mu.Lock()
			c.decDataBaud = v
			c.auto = autoWatch{} // set by hand
			c.mu.Unlock()
			c.syncSerialBus()
			return nil
		},
	}
	r.parse = func(_ *sv, t string) (int, bool) { // "5M", "5 Mb/s"
		v, err := parseNumber(t, "bit/s")
		i := slices.IndexFunc(opts, func(o opt) bool { return o.v > 0 && float64(o.v) == v })
		return int(v), err == nil && i >= 0
	}
	r.def = func(c *Controller) error { return r.set(c, 0) }
	return r
}

// parityRow is the BUS tab's parity row (Modbus RTU's framing, a UART's
// parity bit).
// TRLC-LINKS: REQ-DSO-214
func parityRow() *row {
	parity := &row{
		id: "bus.parity", label: "Parity", kind: wsview.Enum,
		help: "Modbus RTU character framing: even parity (the standard), odd, or none with two stop bits; Auto reads it off the frames' CRCs. A UART's parity bit (Auto: none).",
		rel:  func(s *sv) bool { return s.decProto == framecalc.ProtoModbus || s.decProto == framecalc.ProtoUART }, why: "Protocol = Modbus or UART",
		opts: staticOpts([]opt{{0, labelAuto}, {1, "Even"}, {2, "Odd"}, {3, "None"}}),
		get: func(s *sv) int {
			return map[string]int{parityEven: 1, parityOdd: 2, parityNone: 3}[s.decParity]
		},
		set: func(c *Controller, v int) error {
			c.mu.Lock()
			c.decParity = []string{"", parityEven, parityOdd, parityNone}[clampInt(v, 0, 3)]
			c.auto = autoWatch{} // set by hand
			c.mu.Unlock()
			c.syncSerialBus()
			return nil
		},
	}
	parity.def = func(c *Controller) error { return parity.set(c, 0) }
	return parity
}

// oneWireRow is the speed the 1-Wire decoder and trigger start at: Auto finds
// it, or it is set here.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-222
func oneWireRow() *row {
	speed := &row{
		id: "bus.onewire_speed", label: "1-Wire speed", kind: wsview.Enum,
		help: "Standard, or Overdrive for a bus that already runs at the fast speed. An Overdrive Skip or Match ROM on the bus is followed by itself.",
		rel:  func(s *sv) bool { return s.decProto == framecalc.ProtoOneWire }, why: "Protocol = 1-Wire",
		opts: staticOpts([]opt{{0, "Standard"}, {1, "Overdrive"}}),
		get:  func(s *sv) int { return b2ic(framecalc.OneWireOverdrive(s.decBaud)) },
		set: func(c *Controller, v int) error {
			return c.setDecBaud(choose(v == 1, decode.OneWireOverdriveBaud, defaultRate(framecalc.ProtoOneWire)))
		},
	}
	speed.def = func(c *Controller) error { return speed.set(c, 0) }
	return speed
}

// streamRows are the BUS tab's decode stream rows.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-228
func streamRows() []*row {
	isAuto := func(s *sv) bool { return serialProto(s.decProto) && s.hasStream }
	// a scope with no decoded stream: the rows wait for none of the settings
	noStream := func(s *sv) string {
		if !s.hasStream {
			return whyDecodedStream
		}
		return ""
	}
	stream := &row{
		id: "bus.stream", label: labelStream, kind: wsview.Enum,
		help: "Decode the bus continuously into a transcript (Stream mode says how), with the settings below: BUS's Stream view, which On shows and Off leaves.",
		knob: "In BUS: " + viewWay(wsview.Bus, labelStream) + " starts it; another view ends it. Run/Stop stops and restarts a stream.",
		rel:  isAuto, why: whyDecodeOn,
		opts: staticOpts(onOff),
		get:  func(s *sv) int { return b2ic(s.decMode == decModeStream) },
		set:  func(c *Controller, v int) error { return c.setStreamMode(v == 1) },
		def:  func(c *Controller) error { return c.setStreamMode(false) },
	}
	streamTrig := &row{
		id: "bus.stream_trigger", label: "Stream stops", kind: wsview.Enum,
		help: "What ends a stream: Run/Stop by hand (errors are counted and the stream goes on), a value, or a decode error.", rel: isAuto, why: whyDecodeOn,
		opts: staticOpts([]opt{{0, "By hand"}, {1, "On value"}, {2, "On error"}}),
		get:  func(s *sv) int { return s.decTrig },
		set: func(c *Controller, v int) error {
			c.mu.Lock()
			c.decTrig = mod3(v)
			c.mu.Unlock()
			return nil
		},
	}
	streamTrig.def = func(c *Controller) error { return streamTrig.set(c, 0) }
	stream.whyOf, streamTrig.whyOf = noStream, noStream
	streamMode := &row{
		id: "bus.stream_mode", label: "Stream mode", kind: wsview.Action,
		help: "How the bus streams: gap-free from the FPGA's decoded events, gap-free from software decode of the " +
			"continuous stream (the buses on the symbol trigger, slow enough for it), or captures of back-to-back records " +
			"that miss what lies between them (the fast ones), with the share of the signal time read.",
		rel: isAuto, why: whyDecodeOn,
		acts: func(s *sv) []act {
			return []act{{
				id: "stream", t: labelStream, dim: s.decMode == decModeStream,
				run: func(c *Controller) error { return c.setStreamMode(true) },
			}}
		},
		status: streamModeText,
	}
	streamVal := numRow("bus.stream_value", "Stream value", "", func(s *sv) float64 { return float64(s.decValue) },
		constLim(0, streamValueMax), constStep(1), func(c *Controller, v float64) error {
			c.mu.Lock()
			c.decValue = clampInt(int(math.Round(v)), 0, streamValueMax)
			c.mu.Unlock()
			return nil
		}, hexText)
	streamMode.whyOf = noStream
	streamVal.whole = true // written in hex
	streamVal.help = "The decoded unit that ends a stream (Stream stops = On value): a byte, a MIL-1553, MDIO or Wiegand word, an ARINC 429 word's 19-bit data field, an S/PDIF sample."
	streamVal.rel, streamVal.why = func(s *sv) bool { return isAuto(s) && s.decTrig == 1 }, "Stream stops = On value"
	streamVal.def = func(c *Controller) error { return streamVal.setN(c, 0) }
	streamScreen := &row{
		id: "bus.stream_screen", label: "Stream shows", kind: wsview.Enum,
		help: "A stopped stream: its record's waveform, or the transcript list (Adjust, once pushed, scrolls it).",
		knob: "S/DIV push (Zoom) in BUS Stream switches them.",
		rel:  func(s *sv) bool { return isAuto(s) && s.decMode == decModeStream && s.streamStopped }, why: "a stopped stream",
		opts: staticOpts([]opt{{0, "Wave"}, {1, "List"}}),
		get:  func(s *sv) int { return b2ic(s.streamList) },
		set: func(c *Controller, v int) error {
			s := c.snap()
			if !isAuto(s) || s.decMode != decModeStream || !s.streamStopped {
				return errors.New("only a stopped stream shows its list: stream a bus and stop it first")
			}
			if b2ic(s.streamList) != v {
				c.toggleStreamList()
			}
			return nil
		},
	}
	return []*row{stream, streamTrig, streamVal, streamMode, streamScreen}
}

// hexText writes a whole number as the hex rows do: 0x50, and -0x02 for a
// negative one typed (it reads as itself in the refusal, not as 0x-2).
// TRLC-LINKS: REQ-DSO-212
func hexText(v float64) string {
	n := int(math.Round(v))
	if n < 0 {
		return fmt.Sprintf("-0x%02X", -n)
	}
	return fmt.Sprintf("0x%02X", n)
}

// baudName is a baud as the row writes it: 115k2, 9k6, 1k2.
// TRLC-LINKS: REQ-DSO-214
func baudName(b int) string {
	if b >= 1000 && b%1000 != 0 && b%100 == 0 {
		return fmt.Sprintf("%dk%d", b/1000, b%1000/100)
	}
	if b >= 1000 && b%1000 == 0 {
		return fmt.Sprintf("%dk", b/1000)
	}
	return strconv.Itoa(b)
}

// depthText is a record depth as the rows write it: 1M, 20k, 512.
// TRLC-LINKS: REQ-DSO-212
func depthText(n int) string {
	switch {
	case n >= 1<<20 && n%(1<<20) == 0:
		return fmt.Sprintf("%dM", n>>20)
	case n >= 1024 && n%1024 == 0:
		return fmt.Sprintf("%dk", n>>10)
	}
	return strconv.Itoa(n)
}

// busDetectRow is the BUS tab's explicit Auto-detect: entering BUS detects
// nothing, so this (or the BUS pane's Adjust push, or AUTO in BUS) is how a
// detection starts. Its help warns of the time/div first and names the
// manual route.
// TRLC-LINKS: REQ-DSO-214
func busDetectRow() *row {
	return &row{
		id: "bus.auto_detect", label: "Auto-detect", kind: wsview.Action,
		help: "Detect the bus on CH1/CH2 and fill in the protocol and its settings. It may change the time/div " +
			"(restored when no bus is found). By hand instead: set Protocol, the lines and the rate above.",
		acts: func(s *sv) []act {
			return []act{{id: "detect", t: "Auto-detect", dim: s.ui.busDetecting, run: func(c *Controller) error {
				if !c.snap().ui.busDetecting {
					c.autoDecodeBus()
				}
				return nil
			}}}
		},
		status: func(s *sv) string {
			switch {
			case s.ui.busDetecting:
				return "Detecting..."
			case s.ui.busFailed:
				return "No bus found"
			}
			return "Ready"
		},
	}
}

// ---- FILE ----

// fileRows are the FILE tab's setup slots.
// TRLC-LINKS: REQ-DSO-212
func fileRows() []*row {
	var rows []*row
	for n := 1; n <= setupSlots; n++ {
		rows = append(rows, &row{
			id: fmt.Sprintf("file.setup%d", n), label: fmt.Sprintf("Setup %2d", n), kind: wsview.Slot, slot: n,
			help: fmt.Sprintf("Setup memory %d: Save stores the workspace and every setting but the colours, the typeface, the screen saver and the mask (over a used slot, Replace asks first). Recall restores them, not a waveform.", n),
			acts: func(s *sv) []act {
				return []act{
					{id: "save", t: choose(s.slotUsed[n], "Replace", "Save"), run: func(c *Controller) error { return c.saveSlotAct(n) }},
					{id: "recall", t: "Recall", dim: !s.slotUsed[n], undo: undoRecall + strconv.Itoa(n), run: func(c *Controller) error { return c.recallSlot(n) }},
				}
			},
			status: func(s *sv) string {
				if !s.slotUsed[n] {
					return "empty"
				}
				return s.slotSum[n]
			},
		})
	}
	return rows
}

// ---- SYS ----

var guideNames = []string{"Workspace", "Sheets", "Keys"}

// labelOpts are choices numbered in the order of their labels.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-324
func labelOpts(labels []string) []opt {
	o := make([]opt, len(labels))
	for i, l := range labels {
		o[i] = opt{i, l}
	}
	return o
}

// skinName is skin n's name as the settings file and the status have it, ""
// for the first.
// TRLC-LINKS: REQ-DSO-322
func skinName(n int) string {
	if n <= 0 || n >= len(design.Skins) {
		return ""
	}
	return design.Skins[n].Name
}

// typefaceName is typeface n's name, likewise.
// TRLC-LINKS: REQ-DSO-324
func typefaceName(n int) string {
	if n <= 0 || n >= len(design.Typefaces) {
		return ""
	}
	return design.Typefaces[n].Name
}

// lookRows are the VIEW tab's rows of how the screen and the web page look:
// the colour scheme, its mode, the colour-blind traces and the typeface, each
// on its own.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-324
func lookRows() []*row {
	// a choice of the skin changes one of its parts and leaves the others
	skin := func(id, label, help string, labels []string, get func(design.Skin) int, with func(design.Skin, int) int) *row {
		r := &row{
			id: id, label: label, kind: wsview.Enum, help: help,
			opts: staticOpts(labelOpts(labels)),
			get:  func(s *sv) int { return get(design.Skins[s.skin]) },
			set: func(c *Controller, v int) error {
				c.mu.Lock()
				c.skin = with(design.Skins[c.skin], v)
				c.mu.Unlock()
				return nil
			},
		}
		r.def = func(c *Controller) error { return r.set(c, get(design.Skins[c.defLook.Skin])) }
		return r
	}
	faces := make([]string, len(design.Typefaces))
	for i, t := range design.Typefaces {
		faces[i] = t.Label
	}
	face := &row{
		id: "sys.typeface", label: "Typeface", kind: wsview.Enum,
		help: "The letters of this screen. Any typeface goes with any colours, and the layout stays.",
		opts: staticOpts(labelOpts(faces)),
		get:  func(s *sv) int { return s.typeface },
		long: func(s *sv) string { // the one that goes with the colours, said and never set
			scheme := design.Skins[s.skin].Scheme
			own := design.TypefaceIndex(design.SchemeTypefaces[scheme])
			if own == s.typeface {
				return faces[own] + " · goes with " + design.Schemes[scheme]
			}
			return faces[s.typeface] + " · " + design.Schemes[scheme] + " goes with " + faces[own]
		},
		set: func(c *Controller, v int) error {
			c.mu.Lock()
			c.typeface = v
			c.mu.Unlock()
			return nil
		},
	}
	face.def = func(c *Controller) error { return face.set(c, c.defLook.Typeface) }
	return []*row{
		skin("sys.skin", "Colours", "The colour scheme of this screen and the web page. The channels keep their colours, the layout stays.", design.Schemes,
			func(k design.Skin) int { return k.Scheme }, func(k design.Skin, v int) int { return design.SkinOf(v, k.Mode, k.CVD) }),
		skin("sys.mode", "Mode", "Day is for a bright room, Dark room for a dim one, High contrast for the most legible text.", design.Modes,
			func(k design.Skin) int { return k.Mode }, func(k design.Skin, v int) int { return design.SkinOf(k.Scheme, v, k.CVD) }),
		skin("sys.cvd", "Colour-blind traces", "Traces and marks a red-green colour-blind user tells apart, in every scheme and mode.", []string{onOff[0].t, onOff[1].t},
			func(k design.Skin) int { return b2ic(k.CVD) }, func(k design.Skin, v int) int { return design.SkinOf(k.Scheme, k.Mode, v == 1) }),
		face,
	}
}

// sysRows are the SYS tab's rows.
// TRLC-LINKS: REQ-DSO-212
func sysRows() []*row {
	help := &row{
		id: "sys.help", label: "Help", kind: wsview.Action,
		help: "The guide below: this workspace, the sheets, or the knobs and lamps (also the Help key).",
		acts: func(*sv) []act {
			var a []act
			for i, t := range guideNames {
				a = append(a, act{id: []string{"workspace", "sheets", "knobs"}[i], t: t, run: func(c *Controller) error {
					c.mu.Lock()
					c.ui.guide = i
					c.mu.Unlock()
					return nil
				}})
			}
			return a
		},
		status: func(s *sv) string { return guideNames[clampInt(s.ui.guide, 0, 2)] + " below" },
	}
	printRow := &row{
		id: "sys.print", label: "Print screen", kind: wsview.Action,
		help: "Save a screenshot to the U-disk (also the Print key).",
		acts: func(s *sv) []act {
			return []act{{id: "print", t: "Save PNG", dim: !s.hasHardcopy, run: func(c *Controller) error { c.printScreen(); return nil }}}
		},
	}
	auto := &row{
		id: "sys.autoset", label: "Autoset", kind: wsview.Action,
		help: "Find the signals and set scales and trigger (also the Auto key). Undo puts the settings of before back, until one is changed.",
		acts: func(s *sv) []act {
			return []act{
				{id: "autoset", t: "Run autoset", run: func(c *Controller) error { c.runAuto(); return nil }},
				{id: "undo", t: "Undo", dim: !s.autoUndo, undo: undoAuto, run: (*Controller).undoAutoset},
			}
		},
	}
	def := &row{
		id: "sys.default", label: "Default setup", kind: wsview.Action,
		help: "Factory settings and colours; saved setups and references are kept. The Default Setup key keeps the colours.",
		acts: func(*sv) []act {
			return []act{{id: "default", t: "Factory reset", undo: undoDefault, run: func(c *Controller) error { return c.factoryResetKey() }}}
		},
	}
	remote := &row{
		id: "sys.remote_notices", label: "Remote notices", kind: wsview.Enum,
		help: "A one-line note on this screen when the phone remote changes a setting.",
		opts: staticOpts(onOff),
		get:  func(s *sv) int { return b2ic(s.remoteNotices) },
		set: func(c *Controller, v int) error {
			c.mu.Lock()
			c.remoteNotices = v == 1
			c.mu.Unlock()
			return nil
		},
	}
	remote.def = func(c *Controller) error { return remote.set(c, 1) }
	saver := &row{
		id: "sys.saver", label: "Screen saver", kind: wsview.Enum,
		help:  "With no input this long, only a small live scope drifts over black, so nothing burns in. A key wakes it.",
		opts:  staticOpts(minuteOpts(saverMins)),
		quick: saverQuick,
		get:   func(s *sv) int { return s.saverMin },
		set: func(c *Controller, v int) error {
			c.mu.Lock()
			c.saverMin = oneOf(v, saverMins, defSaverMin)
			c.mu.Unlock()
			return nil
		},
	}
	saver.def = func(c *Controller) error { return saver.set(c, defSaverMin) }
	off := &row{
		id: "sys.screen_off", label: "Screen off", kind: wsview.Enum,
		help:  "With no input this long, the screen goes black and its backlight off. A key wakes it.",
		opts:  staticOpts(minuteOpts(offMins)),
		quick: offQuick,
		get:   func(s *sv) int { return s.offMin },
		set: func(c *Controller, v int) error {
			c.mu.Lock()
			c.offMin = oneOf(v, offMins, defOffMin)
			c.mu.Unlock()
			return nil
		},
	}
	off.def = func(c *Controller) error { return off.set(c, defOffMin) }
	return []*row{help, printRow, auto, def, remote, saver, off, bootRow()}
}
