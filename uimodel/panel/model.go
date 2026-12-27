// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/uimodel"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The settings model (REQ-DSO-212): every setting is a row of a sheet tab,
// declared once with its options or range, getter and setter. The LCD's
// full-screen sheets, the panel's F-keys and knobs, the phone remote's
// /api/sheets and the typed entry all use these rows, so a setting has one
// definition and one setter path whichever surface changes it.

// opt is one option of an enum row: its raw value and label.
type opt struct {
	v int
	t string
}

// preset is a labelled value a number row offers on an F-key.
type preset struct {
	t   string
	v   float64
	run func(c *Controller) error // nil: set v
}

// act is one action of an action row.
type act struct {
	id, t string
	dim   bool
	undo  string // its key in undo.go: pressed again it puts back what it replaced
	run   func(c *Controller) error
}

// row is one setting.
type row struct {
	id    string // stable id, e.g. "trig.level"
	label string
	help  string             // one line: what the setting does
	knob  string             // the knob or key that also changes it
	why   string             // what makes it relevant, for a dim row
	whyOf func(s *sv) string // why, for a row whose reason follows the state ("" falls back to why)
	hdr   string             // a section header drawn above the row
	kind  wsview.RowKind
	away  bool // not drawn, nor stopped at by Adjust, while it is not in use (on the instrument's frame)
	rel   func(s *sv) bool
	early bool // may be set before it is in use: what it needs is the next thing set

	// Enum
	opts  func(s *sv) []opt
	get   func(s *sv) int
	set   func(c *Controller, v int) error
	quick []int                             // the values on F1..F5 (default: the first five)
	long  func(s *sv) string                // the full value text for the side panel
	busy  func(s *sv) string                // the row's text while an action it started runs ("" when none)
	parse func(s *sv, t string) (int, bool) // typed values beyond the labels (a custom baud)

	// Number: val in unit; setN validates against lim and quantises like the
	// knob; stepN is one knob detent (or F-key Down/Up).
	unit    string
	val     func(s *sv) float64
	setN    func(c *Controller, v float64) error
	stepN   func(c *Controller, n int) error
	fmtN    func(v float64) string
	fmtS    func(s *sv, v float64) string // fmtN, for a row whose unit follows the state
	unitOf  func(s *sv) string            // unit, for a row whose unit follows the state
	text    func(s *sv) string            // the value as written, when more than its number
	lim     func(s *sv) (lo, hi float64)
	step    func(s *sv) float64   // one knob step in unit (0 = a ladder)
	ladder  func(s *sv) []float64 // the discrete values, when a ladder
	presets func(s *sv) []preset
	whole   bool // edited by its steps, not digit by digit (byDigits)

	// Action (and Slot)
	acts   func(s *sv) []act
	status func(s *sv) string

	// F4 while the row is edited: back to the factory value.
	def func(c *Controller) error

	meas int // MEAS parameter rows: index+1 into measParams (live values beside)
	slot int // FILE rows: the setup slot number
	// minChans: a row only a scope with at least this many channels has
	// (a choice between channels past two); 0 for every scope.
	minChans int
	// boot: a row only a scope whose board offers a boot target has.
	boot bool
	// touch: a row only a scope with the touch layout has.
	touch bool
}

// tab is one sheet tab.
type tab struct {
	id, name, title string
	key             string // the printed key that opens it
	rows            []*row
	home            int // the row the first opening lands on
}

// relevant reports whether r is in use now.
// TRLC-LINKS: REQ-DSO-212
func (r *row) relevant(s *sv) bool { return r.rel == nil || r.rel(s) }

// options returns an enum row's options.
// TRLC-LINKS: REQ-DSO-212
func (r *row) options(s *sv) []opt {
	if r.opts == nil {
		return nil
	}
	return r.opts(s)
}

// optIndex is the index of the current option, -1 when none matches.
// TRLC-LINKS: REQ-DSO-212
func (r *row) optIndex(s *sv) int {
	cur := r.get(s)
	for i, o := range r.options(s) {
		if o.v == cur {
			return i
		}
	}
	return -1
}

// valueText is the row's current value as written in the sheet.
// TRLC-LINKS: REQ-DSO-212
func (r *row) valueText(s *sv) string {
	if r.busy != nil {
		if t := r.busy(s); t != "" {
			return t
		}
	}
	switch r.kind {
	case wsview.Enum:
		cur := r.get(s)
		for _, o := range r.options(s) { // optIndex, the options built once
			if o.v == cur {
				return o.t
			}
		}
		return strconv.Itoa(cur)
	case wsview.Number:
		if r.text != nil {
			return r.text(s)
		}
		return r.format(s, r.val(s))
	case wsview.Bytes:
		return matchText(s)
	case wsview.Action, wsview.Slot:
		if r.status != nil {
			return r.status(s)
		}
	case wsview.Header: // a header has no value
	}
	return ""
}

// longText is the side panel's large value.
// TRLC-LINKS: REQ-DSO-212
func (r *row) longText(s *sv) string {
	if r.long != nil {
		return r.long(s)
	}
	return r.valueText(s)
}

// quickOpts are the options on F1..F5.
// TRLC-LINKS: REQ-DSO-212
func (r *row) quickOpts(s *sv) []opt {
	all := r.options(s)
	if r.quick == nil {
		return all[:min(5, len(all))]
	}
	var out []opt
	for _, q := range r.quick {
		for _, o := range all {
			if o.v == q {
				out = append(out, o)
			}
		}
	}
	return out
}

// gauge places a number row's value in its range, 0..1.
// TRLC-LINKS: REQ-DSO-212
func (r *row) gauge(s *sv) float64 {
	v := r.val(s)
	if r.ladder != nil {
		l := r.ladder(s)
		best, bestD := 0, 0.0 // bestD: the best step's distance, kept
		for i := range l {
			if d := math.Abs(math.Log(l[i] / v)); i == 0 || d < bestD {
				best, bestD = i, d
			}
		}
		if len(l) > 1 {
			return float64(best) / float64(len(l)-1)
		}
		return 0
	}
	lo, hi := r.lim(s)
	if hi > lo {
		return min(max((v-lo)/(hi-lo), 0), 1)
	}
	return 0.5
}

// rangeText is a number row's range for the side panel and errors.
// TRLC-LINKS: REQ-DSO-212
func (r *row) rangeText(s *sv) string {
	lo, hi := r.lim(s)
	return r.format(s, lo) + " .. " + r.format(s, hi)
}

// format writes a number row's value v.
// TRLC-LINKS: REQ-DSO-212
func (r *row) format(s *sv, v float64) string {
	if r.fmtS != nil {
		return r.fmtS(s, v)
	}
	return r.fmtN(v)
}

// hidden reports a row left out of its sheet while it is not in use.
// TRLC-LINKS: REQ-DSO-212
func (r *row) hidden(s *sv) bool { return r.away && !r.relevant(s) }

// unitFor is a number row's unit now.
// TRLC-LINKS: REQ-DSO-212
func (r *row) unitFor(s *sv) string {
	if r.unitOf != nil {
		return r.unitOf(s)
	}
	return r.unit
}

// setEnum applies option v, refusing a value the row does not offer.
// TRLC-LINKS: REQ-DSO-212
func (r *row) setEnum(c *Controller, s *sv, v int) error {
	for _, o := range r.options(s) {
		if o.v == v {
			return r.set(c, v)
		}
	}
	if r.parse != nil { // a value between the options, where the row takes one typed
		if p, ok := r.parse(s, strconv.Itoa(v)); ok && p == v {
			return r.set(c, v)
		}
	}
	var names []string
	for _, o := range r.options(s) {
		names = append(names, o.t)
	}
	return fmt.Errorf("%s has no value %d (%s)", r.label, v, strings.Join(names, ", "))
}

// setNumber validates v against the row's range and applies it.
// TRLC-LINKS: REQ-DSO-212
func (r *row) setNumber(c *Controller, s *sv, v float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fmt.Errorf("%s: not a number", r.label)
	}
	lo, hi := r.lim(s)
	// a rounding allowance at each bound, scaled to that bound: one scaled to
	// the larger lets 0 through a 10 ns .. 10 s row
	if v < lo-1e-9*math.Abs(lo) || v > hi+1e-9*math.Abs(hi) {
		return fmt.Errorf("%s %s is outside %s", strings.ToLower(r.label), r.format(s, v), r.rangeText(s))
	}
	return r.setN(c, v)
}

// parseEnum finds the option a typed text names: its label (any case), its
// raw value, or a row-specific typed value.
// TRLC-LINKS: REQ-DSO-212
func (r *row) parseEnum(s *sv, text string) (int, error) {
	t := strings.TrimSpace(text)
	for _, o := range r.options(s) {
		if strings.EqualFold(o.t, t) {
			return o.v, nil
		}
	}
	if r.parse != nil {
		if v, ok := r.parse(s, t); ok {
			return v, nil
		}
	}
	for _, o := range r.options(s) {
		if strconv.Itoa(o.v) == t {
			return o.v, nil
		}
	}
	if err := ambiguousComma(t); err != nil { // "57,600" baud: say why, as a number row does
		return 0, fmt.Errorf("%s: %w", r.label, err)
	}
	var names []string
	for _, o := range r.options(s) {
		names = append(names, o.t)
	}
	return 0, fmt.Errorf("%s: %q is not one of %s", r.label, t, strings.Join(names, ", "))
}

// nearestLadder snaps v to the closest ladder value (log distance).
// TRLC-LINKS: REQ-DSO-212
func nearestLadder(l []float64, v float64) int {
	best := 0
	for i := range l {
		if math.Abs(math.Log(l[i]/v)) < math.Abs(math.Log(l[best]/v)) {
			best = i
		}
	}
	return best
}

// ---- the state snapshot rows read ----

// measItem is one chosen measurement: a channel and a parameter.
type measItem struct {
	ch    int // 0 = C1
	param int // index into measParams
}

// maxMeasItems is how many readouts fit beside the trace.
const maxMeasItems = 12

// sv is one consistent read of everything the rows and panes show. It is
// taken with c.mu held only to copy the controller's fields; engine and
// front-end reads use their own thread-safe getters. Rows read sv alone, so
// building a view never re-enters c.mu.
type sv struct {
	eitherEdge bool        // the trigger takes both edges of a signal
	ctl        *Controller // whose state it is (nil: made by hand)
	now        time.Time
	st         instrument.Stats
	hw         Hardware
	snd        SoundSettings // SOUND's settings
	sndRow     soundRowInfo  // and what its rows show

	fe       bool
	nch      int               // the scope's channels
	vert     [maxChans]vstep   // each channel's V/div step
	offRange [maxChans]float64 // each channel's offset range (±) at the BNC
	probe    [maxChans]float64
	cpl      [maxChans]int
	offV     [maxChans]float64 // requested input-referred offset volts
	// cpd is each channel's codes a division on the 8-bit view the
	// analysis reads, as the last frame stated it (defaultCodesPerDiv
	// before one).
	cpd    [maxChans]float64
	hasBWL bool
	bwl    [maxChans]bool
	hasInv bool
	inv    [maxChans]bool
	trigV  float64 // the trigger level at the probe tip
	// trigSaved is the trigger level as the board keeps it: equal for equal
	// levels, set or not.
	trigSaved instrument.TrigLevelSaved
	trigLo    float64 // the level's range (the code window), tip volts
	trigHi    float64
	trigStep  float64 // one Level knob step, tip volts
	trigGrid  float64 // one step of the board's level grid, tip volts

	hasSerial bool
	serial    engine.SerialParams

	chDisp            [maxChans]bool
	captured          [maxChans]bool // on, or off and still sampled for a two-line bus trigger
	showMeas, persist bool
	viewMode          int
	mathMode          int
	mathCh, xyCh      [2]int // math's operands, X-Y's axes (channels)
	zoom              int
	zoomOff           float64
	tdivs             []float64
	memDepth          int // the depth asked for: on the SRAM images the one in use (Stats.MemDepth) follows the timebase

	decProto, decBaud, decChA, decChB int
	decDataBaud                       int // CAN FD's, 0: found
	busFound                          busFound
	decCPOL, decCPHA, decLSB          bool
	decParity                         string
	decInv                            bool
	decBits                           int
	decLayer                          string
	decLayerAddr, decLayerDir         int
	decDelayNs                        float64 // SPI's data delay set by hand (ns)
	decDelayAuto, decFine             bool
	spiEye                            decode.SPIEye
	decAuto                           bool // the settings are what Auto filled in
	autoUndo                          bool // the Autoset row offers its undo
	modeGuess                         bool // among them an SPI mode the record did not tell
	decFormat                         int
	decMode, decTrig, decValue        int
	streamList                        bool
	hasStream                         bool
	hasSound                          bool // the engine has an audio stream
	streamStopped                     bool
	streamMode                        string // a stream's own mode, as it ran ("" none)

	curOn          bool
	curType        int
	curSel         int
	curX, curY     [2]float64 // the cursors' screen fractions now (beyond 0..1 off the screen)
	curT, curV     [2]float64 // their times from the trigger (s) and volts as curVCh shows them
	curVCh         int
	records        float64 // the record's length in screens (0: no frame yet)
	refHas         [2]bool
	refShow        [2]bool
	refC2          [2]bool    // the reference holds C2 too
	refTdiv        [2]float64 // the timebase it was stored at
	srActive       bool
	srSeeding      bool
	srFocus        int
	srCh, srK      int
	srStopMode     int
	srStopVal      float64
	srStatus       string
	srManLo        int
	srManHi        int
	srGateLo       int
	srGateHi       int
	srN            int
	srFPGABusy     bool
	maskN, maskTol int
	maskBusy       bool
	maskMsg        string
	meas           []measItem // the controller's own list: never changed in place, replaced whole or appended to
	fftSrc         int
	fftWin         framecalc.Window
	fftLog         bool
	peakN          int
	stackN         int
	stacking       bool
	slotUsed       [setupSlots + 1]bool
	slotSum        [setupSlots + 1]string
	remoteNotices  bool
	boot           bool   // the board offers a boot target
	bootNext       int    // its next power-up: bootOpen or bootVendor
	autoBusy       bool   // AUTO runs (its sweep's frames need no spectrum)
	saverMin       int    // the Screen saver row (minutes, 0 = off)
	skin           int    // the Colours, Mode and Colour-blind rows (an index of design.Skins)
	typeface       int    // the Typeface row (an index of design.Typefaces)
	offMin         int    // the Screen off row
	screen         Screen // what the LCD shows now
	hasHardcopy    bool
	pulse          [4]float64 // level frac, min ns, max ns, cond
	slope          [5]float64 // lo, hi, min ns, max ns, cond
	video          [3]int     // std, line, neg
	ui             uiState
}

// srcVdiv is a channel's displayed V/div at the probe tip.
// TRLC-LINKS: REQ-DSO-212
func (s *sv) vdivTip(ch int) float64 {
	ch = s.chOf(ch)
	return s.vert[ch].vdiv * s.probe[ch]
}

// tipLadder is channel ch's V/div ladder at the probe tip; none for a
// channel the scope does not have. It is read when a row asks: the V/div
// rows alone show it, and the front end builds it anew at each call.
// TRLC-LINKS: REQ-DSO-212
func (s *sv) tipLadder(ch int) []float64 {
	if s.ctl == nil || ch < 0 || ch >= s.nch {
		return nil
	}
	return s.ctl.tipLadder(ch)
}

// chOf is channel number x on this scope: x itself for one of its
// channels, any other number wrapped onto them (on two channels, x's low
// bit, as the two-channel model always read a channel number).
// TRLC-LINKS: REQ-DSO-212
func (s *sv) chOf(x int) int { return chMod(x, s.nch) }

// chMod is x wrapped onto n channels.
// TRLC-LINKS: REQ-DSO-212
func chMod(x, n int) int {
	if n <= 0 { // a state read without its scope: two channels
		n = 2
	}
	n = min(n, maxChans)
	return (x%n + n) % n
}

// cpdOf is channel ch's codes a division on the 8-bit view.
// TRLC-LINKS: REQ-DSO-216
func (s *sv) cpdOf(ch int) float64 {
	if v := s.cpd[s.chOf(ch)]; v > 0 {
		return v
	}
	return defaultCodesPerDiv
}

// found is what the decoder found of the bus the settings name.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214
func (s *sv) found() busFound { return s.busFound.of(s.decProto, s.decBaud, s.decChA, s.decInv) }

// matchTokens is the serial trigger's match as editor tokens.
// TRLC-LINKS: REQ-DSO-214
func matchTokens(s *sv) []string {
	if !s.hasSerial {
		return nil
	}
	return tokensOf(s.serial)
}

// matchText is the match as its row has it, to be read and sent back: its
// tokens ("SOF 55 ERR"), or "any byte" where every one will do.
// TRLC-LINKS: REQ-DSO-214
func matchText(s *sv) string {
	toks := matchTokens(s)
	if matchWords(toks) == uimodel.AnyByte {
		return uimodel.AnyByte
	}
	return join1(toks)
}

// matchWords is a match's tokens in words (uimodel.AppendMatch, as the head
// writes them): "55 AA", or "any byte".
// TRLC-LINKS: REQ-DSO-214
func matchWords(toks []string) string {
	var buf [internMax]byte
	b := buf[:0]
	for i, t := range toks {
		if i > 0 {
			b = append(b, ' ')
		}
		b = append(b, t...)
	}
	return intern(uimodel.AppendMatch(nil, string(b)))
}

// bothChannels names every channel of a scope with n: "both channels" on
// two, "all channels" past them.
// TRLC-LINKS: REQ-DSO-217
func bothChannels(n int) string {
	if n <= 2 {
		return "both channels"
	}
	return "all channels"
}
