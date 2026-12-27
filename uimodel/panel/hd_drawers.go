// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/uimodel/touchui"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The touch layout's drawers. hdPlaces is the one table that says where a
// setting stands: each row of the settings sheets has one entry, a test walks
// the sheets and fails on a row with none or two. Rows that belong to a
// trigger type or a protocol share a slot and are there with it (when); every
// other row keeps its slot and is greyed, with the reason, when it is not in
// use. A slot whose row is not there stays empty, so that nothing below it
// moves.
//
// How a Control is read (the contract leaves these open):
//
//   - Options and On say what is shown in place of a number when there are
//     any: a Stepper through named steps, a Link's present choice, a text for
//     a number with a meaning of its own ("Off", "Any", "0x50").
//   - An Action or Remove with Options has a button for each, left to right; an
//     empty one is not to be had now. Without Options the row is one button.
//     hdActs gives what each button does.
//   - More has the words of the page it opens as its option and that page's
//     number in On.
//   - A Link whose Row is an Enum row opens the list drawer named by the row.
//   - What is the layout's own and no setting has a Row that begins with hdOwn.

// hdOwn begins the Row of a control that is the layout's own.
const hdOwn = "hd."

// The layout's own controls. hdOpen is followed by the drawer that opens.
const (
	hdOpen         = hdOwn + "open."
	hdFocus        = hdOwn + "focus"
	hdLock         = hdOwn + "lock"
	hdSpanKeys     = hdOwn + "span"
	hdWhichRef     = hdOwn + "reference"
	hdRefDrawn     = hdOwn + "reference.drawn"
	hdReadChan     = hdOwn + "channel"
	hdRemoveMeas   = hdOwn + "measure.remove"
	hdDrawTrigger  = "trigger"
	hdDrawTime     = "time"
	hdDrawAcquire  = "acquire"
	hdDrawTools    = "tools"
	hdDrawCursors  = "cursors"
	hdDrawDisplay  = "display"
	hdDrawMath     = "math"
	hdDrawRef      = "reference"
	hdDrawXY       = "xy"
	hdDrawSetups   = "setups"
	hdDrawSystem   = "system"
	hdDrawBus      = "bus"
	hdDrawFFT      = "fft"
	hdDrawBode     = "bode"
	hdDrawSound    = "sound"
	hdDrawMask     = "mask"
	hdDrawUndo     = "undo"
	hdDrawReadings = "readings"
	hdDrawChan     = "ch"
)

// The height of a drawer in rows of 61 px: 480 less a title of 47 leaves
// seven, the page row included. A place's slot counts the controls of its page;
// two tiles share a row. hdListLen is how many names a page of a list drawer
// holds, two beside each other.
const (
	hdDrawerRows = touchui.DrawerRows
	hdListLen    = 2 * (hdDrawerRows - 1)
)

// hdKindAuto lets a row's own kind decide the control's.
const hdKindAuto touchui.ControlKind = 255

// hdPlace is a control's place: drawer, page from 1, slot from 1.
type hdPlace struct {
	row        string
	drawer     string
	page, slot int
	label      string
	kind       touchui.ControlKind
	half       bool // a tile, beside the one before or after it
	when       bool // there only while the row is in use; others share its slot
	own        bool // not the row's place: a second control, or the layout's own
	fill       func(h *hdFill, ct *touchui.Control)
}

// hdDrawerDef is a drawer: its head and the names of its pages, which are
// what "More" says of them.
type hdDrawerDef struct {
	id, title, badge, colour string
	sub                      bool
	pages                    []string
}

// hdChosen is the token of a drawer without an owner.
const hdChosen = "chosen"

// hdDrawerDefs are the drawers in no order; those of the channels follow.
var hdDrawerDefs = map[string]*hdDrawerDef{
	hdDrawTrigger: {title: titleTrig, colour: "trigger", pages: []string{"Type, level, mode", "Limits, holdoff"}},
	hdDrawTime:    {title: "Time and delay", colour: hdChosen, pages: []string{""}},
	hdDrawAcquire: {title: "Acquire", colour: hdChosen, pages: []string{"Mode, memory", "Super-resolution", "Gate"}},
	hdDrawTools:   {title: "Tools", colour: hdChosen, pages: []string{""}},
	hdDrawCursors: {colour: hdChosen, sub: true, pages: []string{""}},
	hdDrawDisplay: {title: "Display", colour: hdChosen, sub: true, pages: []string{""}},
	hdDrawMath:    {title: "Math", colour: hdDrawMath, sub: true, pages: []string{""}},
	hdDrawRef:     {title: "Reference", colour: "ref", sub: true, pages: []string{""}},
	hdDrawXY:      {title: "X-Y", colour: hdChosen, sub: true, pages: []string{""}},
	hdDrawSetups:  {title: "Setups", colour: hdChosen, sub: true, pages: []string{"1 to 5", "6 to 11", "12 to 17", "18 to 20"}},
	hdDrawSystem:  {title: "System", colour: hdChosen, sub: true, pages: []string{""}},
	hdDrawBus:     {title: "Bus", colour: "bus", pages: []string{"Protocol, lines", "Framing", titleTrig, "Layer", "Stream"}},
	hdDrawFFT:     {title: "FFT", colour: hdChosen, pages: []string{"Peaks", "Window, span", "Other views"}},
	hdDrawBode:    {title: "Bode", colour: hdChosen, sub: true, pages: []string{""}},
	hdDrawSound:   {title: "Sound", colour: hdChosen, sub: true, pages: []string{"Tuner", "Trace, envelope", "V/oct, drift", "Take"}},
	hdDrawMask:    {title: "Mask", colour: hdChosen, pages: []string{"Test", "Build"}},
	hdDrawUndo:    {title: labelUndo, colour: hdChosen, pages: []string{""}},
	hdRowType:     {title: "Trigger type", colour: "trigger", sub: true},
	hdRowProto:    {title: "Protocol", colour: "bus", sub: true},
	hdRowLayer:    {title: "Layer", colour: "bus", sub: true},
}

// hdLists are the rows with more choices than a drawer row can show, each
// with a drawer of its own.
var hdLists = []string{hdRowType, hdRowProto, hdRowLayer}

// hdPlaces is every control's place, in the order of drawers, pages, slots.
var hdPlaces = slices.Concat(
	hdTriggerPlaces, hdChanPlaces(), hdTimePlaces, hdAcquirePlaces, hdToolPlaces, hdSetupPlaces(), hdBusPlaces,
	hdSpectrumPlaces, hdMaskPlaces, hdReadingPlaces(),
)

// hdAt is hdPlaces by drawer and page, made once.
var hdAt = map[string][][]*hdPlace{}

// init indexes the table of places and the drawers' ids.
// TRLC-LINKS: REQ-DSO-412
func init() {
	for ch := range maxChans {
		n := hdBadges[ch]
		hdDrawerDefs[hdChanDrawers[ch]] = &hdDrawerDef{
			title: "Channel " + n, badge: n, colour: hdChanTokens[ch], pages: []string{"Scale, coupling", "Bandwidth"},
		}
		hdDrawerDefs[hdReadDrawers[ch]] = &hdDrawerDef{
			title: "Readings", badge: n, colour: hdChanTokens[ch],
			pages: []string{"Time, amplitude", "Levels"},
		}
	}
	for id, d := range hdDrawerDefs {
		d.id = id
		hdAt[id] = make([][]*hdPlace, len(d.pages))
	}
	for i := range hdPlaces {
		p := &hdPlaces[i]
		hdAt[p.drawer][p.page-1] = append(hdAt[p.drawer][p.page-1], p)
	}
	for _, pages := range hdAt {
		for _, l := range pages {
			slices.SortStableFunc(l, func(a, b *hdPlace) int { return a.slot - b.slot })
		}
	}
}

// auto is a row's place with the look of its kind.
// TRLC-LINKS: REQ-DSO-412
func auto(row, drawer string, page, slot int, label string) hdPlace {
	return hdPlace{row: row, drawer: drawer, page: page, slot: slot, label: label, kind: hdKindAuto}
}

// typed is auto for a row that is there only while it is in use.
// TRLC-LINKS: REQ-DSO-412
func typed(row, drawer string, page, slot int, label string) hdPlace {
	p := auto(row, drawer, page, slot, label)
	p.when = true
	return p
}

// link is the layout's own row that opens drawer to.
// TRLC-LINKS: REQ-DSO-412
func link(to, drawer string, page, slot int, label string) hdPlace {
	return hdPlace{row: hdOpen + to, drawer: drawer, page: page, slot: slot, label: label, kind: touchui.Link, own: true}
}

// tile is place p as a tile.
// TRLC-LINKS: REQ-DSO-412
func (p hdPlace) tile() hdPlace {
	p.half = true
	return p
}

// heading is a name over the controls below it.
// TRLC-LINKS: REQ-DSO-412
func heading(drawer string, page, slot int, label string) hdPlace {
	return hdPlace{drawer: drawer, page: page, slot: slot, label: label, kind: touchui.Heading, own: true}
}

// also is a second control of a row, or one of the layout's own.
// TRLC-LINKS: REQ-DSO-412
func also(row, drawer string, page, slot int, label string, kind touchui.ControlKind, fill func(*hdFill, *touchui.Control)) hdPlace {
	return hdPlace{row: row, drawer: drawer, page: page, slot: slot, label: label, kind: kind, own: true, fill: fill}
}

// as is place p with kind and fill of its own.
// TRLC-LINKS: REQ-DSO-412
func (p hdPlace) as(kind touchui.ControlKind, fill func(*hdFill, *touchui.Control)) hdPlace {
	p.kind, p.fill = kind, fill
	return p
}

// hdXYElsewhere says where X-Y is drawn: this screen has no picture of it yet.
// TRLC-LINKS: REQ-DSO-412
func hdXYElsewhere(h *hdFill, ct *touchui.Control) {
	if h.s.viewMode != viewXY { // the way back stays
		ct.Off = "It is on the web page"
	}
}

var hdTriggerPlaces = []hdPlace{
	auto(hdRowType, hdDrawTrigger, 1, 1, "Type").as(touchui.Link, nil),
	auto("trig.edge", hdDrawTrigger, 1, 2, "Source").as(touchui.Choice, hdTrigSource),
	also("trig.edge", hdDrawTrigger, 1, 3, "Slope", touchui.Choice, hdTrigSlope),
	auto(hdRowLevel, hdDrawTrigger, 1, 4, "Trigger level"),
	auto("trig.mode", hdDrawTrigger, 1, 5, "Mode"),
	auto("trig.force", hdDrawTrigger, 1, 6, titleTrig),
	typed("trig.pulse_when", hdDrawTrigger, 2, 1, "When the width is"),
	typed("trig.pulse_min", hdDrawTrigger, 2, 2, "At least").as(hdKindAuto, hdLimitName),
	typed("trig.pulse_max", hdDrawTrigger, 2, 3, "At most").as(hdKindAuto, hdLimitName),
	typed(hdRowPulseAt, hdDrawTrigger, 2, 4, "Width measured at"),
	typed("trig.slope_when", hdDrawTrigger, 2, 1, "When the edge takes"),
	typed("trig.slope_min", hdDrawTrigger, 2, 2, "At least").as(hdKindAuto, hdLimitName),
	typed("trig.slope_max", hdDrawTrigger, 2, 3, "At most").as(hdKindAuto, hdLimitName),
	typed("trig.slope_low", hdDrawTrigger, 2, 4, "Measured from"),
	typed("trig.slope_high", hdDrawTrigger, 2, 5, "Measured to"),
	typed("trig.video_std", hdDrawTrigger, 2, 1, "Standard"),
	typed("trig.video_line", hdDrawTrigger, 2, 2, "Line"),
	typed("trig.video_sync", hdDrawTrigger, 2, 3, "Sync"),
	also("", hdDrawTrigger, 2, 1, "", touchui.Text, hdNoLimits),
	auto(hdRowHoldoff, hdDrawTrigger, 2, 6, "Holdoff"),
}

// hdChanPlaces are the channels' drawers.
// TRLC-LINKS: REQ-DSO-412
func hdChanPlaces() (out []hdPlace) {
	for ch := range maxChans {
		d := hdChanDrawers[ch]
		id := func(s string) string { return d + "." + s }
		out = append(
			out,
			auto(id("vdiv"), d, 1, 1, "Scale"),
			auto(id("offset"), d, 1, 2, "Position"),
			auto(id("coupling"), d, 1, 3, "Coupling"),
			auto(id("probe"), d, 1, 4, "Probe"),
			// nothing to touch stands between the probe and the key that switches off
			also("", d, 1, 5, "Range used", touchui.Gauge, func(h *hdFill, ct *touchui.Control) { h.rangeUsed(ct, ch) }),
			auto(id("on"), d, 1, 6, "Channel").as(touchui.Remove, func(h *hdFill, ct *touchui.Control) {
				if !h.s.chDisp[ch] {
					ct.Kind = touchui.Action
				}
			}),
			auto(id("bwl"), d, 2, 1, "Bandwidth 20 MHz"),
			auto(id("invert"), d, 2, 2, "Invert"),
			also(id("offset"), d, 2, 3, "Zero position", touchui.Action, nil),
		)
	}
	return out
}

var hdTimePlaces = []hdPlace{
	auto(hdRowTdiv, hdDrawTime, 1, 1, "Time/div"),
	auto(hdRowTrigPos, hdDrawTime, 1, 2, "Delay"),
	also(hdRowTrigPos, hdDrawTime, 1, 3, "Trigger at", touchui.Action, nil),
	auto(hdRowZoom, hdDrawTime, 1, 4, "Zoom"),
	auto(hdRowZoomPos, hdDrawTime, 1, 5, "Zoom window at"),
	auto("time.roll", hdDrawTime, 1, 6, "Roll"),
}

var hdAcquirePlaces = []hdPlace{
	auto("acq.run", hdDrawAcquire, 1, 1, "Acquisition"),
	auto(rowAcqMode, hdDrawAcquire, 1, 2, "Mode").as(touchui.Choice, nil), // two rows
	typed("acq.averages", hdDrawAcquire, 1, 3, "Averages"),
	typed("acq.eres", hdDrawAcquire, 1, 3, "ERes length"),
	auto(hdRowDepth, hdDrawAcquire, 1, 4, "Memory"),
	auto("acq.superres", hdDrawAcquire, 2, 1, "Super-resolution"),
	auto("acq.sr_channel", hdDrawAcquire, 2, 2, "Channel"),
	auto("acq.sr_grid", hdDrawAcquire, 2, 3, "Time grid"),
	auto("acq.sr_stop", hdDrawAcquire, 2, 4, "Stop on"),
	auto("acq.sr_target", hdDrawAcquire, 2, 5, "Target"),
	auto("acq.sr_show", hdDrawAcquire, 2, 6, "Show"),
	auto("acq.sr_gate_start", hdDrawAcquire, 3, 1, "Gate start"),
	auto("acq.sr_gate_end", hdDrawAcquire, 3, 2, "Gate end"),
	auto("acq.sr_restart", hdDrawAcquire, 3, 3, "Restart"),
	also("", hdDrawAcquire, 3, 4, "", touchui.Text, func(h *hdFill, ct *touchui.Control) { ct.Label = h.s.srStatus }),
}

var hdToolPlaces = []hdPlace{
	heading(hdDrawTools, 1, 1, "View"),
	also(hdRowZoom, hdDrawTools, 1, 2, "Zoom", touchui.Switch, func(h *hdFill, ct *touchui.Control) { ct.On = b2ic(h.s.zoom > 1) }).tile(),
	link(hdDrawCursors, hdDrawTools, 1, 3, "").as(touchui.Link, func(h *hdFill, ct *touchui.Control) {
		ct.Label, ct.On = rowByID[hdRowCursors].label, b2ic(h.s.curOn)
	}).tile(),
	link(hdDrawDisplay, hdDrawTools, 1, 4, "Display").tile(),
	also(hdFocus, hdDrawTools, 1, 5, "Focus", touchui.Switch, func(h *hdFill, ct *touchui.Control) { ct.On = b2ic(h.u.Focus) }).tile(),
	heading(hdDrawTools, 1, 6, "Analyse"),
	link(hdDrawMath, hdDrawTools, 1, 7, "Math").as(touchui.Link, func(h *hdFill, ct *touchui.Control) { ct.On = b2ic(h.isOn(hdDrawMath)) }).tile(),
	link(hdDrawRef, hdDrawTools, 1, 8, "Reference").as(touchui.Link, func(h *hdFill, ct *touchui.Control) {
		ct.On = b2ic(h.isOn(hdRefIDs[0]) || h.isOn(hdRefIDs[1]))
	}).tile(),
	link(hdDrawXY, hdDrawTools, 1, 9, "X-Y").tile(),
	auto("sys.autoset", hdDrawTools, 1, 10, "Auto setup").tile(),
	heading(hdDrawTools, 1, 11, "Instrument"),
	auto("sys.print", hdDrawTools, 1, 12, "Picture").tile(),
	link(hdDrawSetups, hdDrawTools, 1, 13, "Setups").tile(),
	also(hdLock, hdDrawTools, 1, 14, "Lock touch", touchui.Switch, func(h *hdFill, ct *touchui.Control) { ct.On = b2ic(h.u.Locked) }).tile(),
	link(hdDrawSystem, hdDrawTools, 1, 15, "System").tile(),

	auto(hdRowCursors, hdDrawCursors, 1, 1, "Measure").as(hdKindAuto, hdCursorKind),
	typed(rowCursA, hdDrawCursors, 1, 2, "Cursor A"),
	typed(rowCursB, hdDrawCursors, 1, 3, "Cursor B"),
	typed("curs.active", hdDrawCursors, 1, 4, "Adjust moves"),
	also(hdSnap, hdDrawCursors, 1, 5, "Snap to edges", touchui.Switch, hdSnapFill),
	also(hdRowCursors, hdDrawCursors, 1, 6, "Cursors off", touchui.Remove, func(h *hdFill, ct *touchui.Control) {
		if !h.s.curOn {
			*ct = touchui.Control{Kind: touchui.Text}
		}
	}),

	auto("view.persist", hdDrawDisplay, 1, 1, "Persistence"),
	auto("sys.skin", hdDrawDisplay, 1, 2, "Colours"),
	auto("sys.mode", hdDrawDisplay, 1, 3, "Light"),
	auto("sys.cvd", hdDrawDisplay, 1, 4, "Colour-blind traces"),
	auto("sys.typeface", hdDrawDisplay, 1, 5, "Typeface"),
	auto("meas.readouts", hdDrawDisplay, 1, 6, "Readings on the plot"),

	auto(hdRowMath, hdDrawMath, 1, 1, "Operation"),
	auto("cmp.math_a", hdDrawMath, 1, 2, "First"),
	auto("cmp.math_b", hdDrawMath, 1, 3, "Second"),
	also(hdRowMath, hdDrawMath, 1, 4, "Math off", touchui.Remove, nil),

	also(hdWhichRef, hdDrawRef, 1, 1, "Which", touchui.Choice, hdWhich),
	also("", hdDrawRef, 1, 2, "", touchui.Text, hdRefInfo),
	hdRefPlace("cmp.show_a", 0, 3, "Show R1", hdKindAuto),
	hdRefPlace("cmp.show_b", 1, 3, "Show R2", hdKindAuto),
	hdRefPlace("cmp.store_a", 0, 4, "R1", hdKindAuto),
	hdRefPlace("cmp.store_b", 1, 4, "R2", hdKindAuto),
	also(hdRefDrawn, hdDrawRef, 1, 5, "Scale and place", touchui.Choice, hdDrawnAt),
	auto("cmp.clear_refs", hdDrawRef, 1, 6, "Clear R1 and R2").as(touchui.Remove, nil),

	also(hdRowView, hdDrawXY, 1, 1, "X-Y", touchui.Action, hdXYElsewhere),
	auto("view.xy_x", hdDrawXY, 1, 2, "Across"),
	auto("view.xy_y", hdDrawXY, 1, 3, "Up"),

	auto("sys.help", hdDrawSystem, 1, 1, "Help").as(hdKindAuto, func(_ *hdFill, ct *touchui.Control) { ct.Off = "It is on the web page" }),
	auto("sys.remote_notices", hdDrawSystem, 1, 2, "Remote notices"),
	auto("sys.saver", hdDrawSystem, 1, 3, "Screen saver"),
	auto("sys.screen_off", hdDrawSystem, 1, 4, "Screen off"),
	auto("sys.boot", hdDrawSystem, 1, 5, "Next start"),
}

// hdRefPlace is the place of a row of reference slot n, there while that
// reference is the one the drawer shows.
// TRLC-LINKS: REQ-DSO-412
func hdRefPlace(row string, n, slot int, label string, kind touchui.ControlKind) hdPlace {
	p := auto(row, hdDrawRef, 1, slot, label)
	p.kind, p.when = kind, true
	p.fill = func(h *hdFill, ct *touchui.Control) {
		if h.u.Reference != n {
			*ct = touchui.Control{Kind: touchui.Text}
		}
	}
	return p
}

// hdSetupPlaces are Default setup and the setup slots.
// TRLC-LINKS: REQ-DSO-412
func hdSetupPlaces() []hdPlace {
	out := []hdPlace{auto("sys.default", hdDrawSetups, 1, 1, "Default setup")}
	for n := 1; n <= setupSlots; n++ {
		at := n // Default setup is before the first
		out = append(out, auto("file.setup"+itoa(n), hdDrawSetups, 1+at/(hdDrawerRows-1), 1+at%(hdDrawerRows-1), "Setup "+itoa(n)))
	}
	return out
}

var hdBusPlaces = []hdPlace{
	auto(hdRowProto, hdDrawBus, 1, 1, "Protocol").as(touchui.Link, nil),
	auto("bus.auto_detect", hdDrawBus, 1, 2, "Auto-detect"),
	typed("bus.source", hdDrawBus, 1, 3, "Line"),
	typed("bus.scl", hdDrawBus, 1, 3, "SCL"),
	typed("bus.clk", hdDrawBus, 1, 3, "Clock"),
	typed("bus.sda", hdDrawBus, 1, 4, "SDA"),
	typed("bus.data", hdDrawBus, 1, 4, "Data"),
	typed("bus.baud", hdDrawBus, 1, 5, "Speed"),
	typed("bus.bit_rate", hdDrawBus, 1, 5, "Speed"),
	typed("bus.spi_clock", hdDrawBus, 1, 5, "Speed"),
	typed("bus.onewire_speed", hdDrawBus, 1, 5, "1-Wire speed"),
	auto("bus.strip_format", hdDrawBus, 1, 6, "Numbers"),
	typed("bus.parity", hdDrawBus, 2, 1, "Parity"),
	typed("bus.data_rate", hdDrawBus, 2, 1, "Data speed"),
	typed("bus.line", hdDrawBus, 2, 2, "Level at rest"),
	typed("bus.spi_mode", hdDrawBus, 2, 1, "Clock mode"),
	typed("bus.bit_order", hdDrawBus, 2, 2, "Bit order"),
	typed("bus.spi_delay", hdDrawBus, 2, 3, "Read after the edge"),
	auto("bus.receiver", hdDrawBus, 2, 4, "Receiver"),
	also("", hdDrawBus, 2, 5, "", touchui.Text, hdBusLevel),
	auto(hdDrawBus+".match", hdDrawBus, 3, 1, "Bytes to match"),
	auto(rowI2CAddr, hdDrawBus, 3, 2, "Address to match"),
	auto(rowI2CDir, hdDrawBus, 3, 3, "Direction to match"),
	auto("bus.trigger_on", hdDrawBus, 3, 4, "Trigger on the match").as(hdKindAuto, hdBusTrigger),
	auto(hdRowLayer, hdDrawBus, 4, 1, "Layer").as(touchui.Link, nil),
	auto(rowLayerAddr, hdDrawBus, 4, 2, "Only address"),
	auto("bus.layer_direction", hdDrawBus, 4, 3, "Only"),
	auto("bus.stream", hdDrawBus, 5, 1, "Stream"),
	auto("bus.stream_trigger", hdDrawBus, 5, 2, "Stream stops"),
	auto("bus.stream_value", hdDrawBus, 5, 3, "Stop value"),
	auto("bus.stream_mode", hdDrawBus, 5, 4, "Start"),
	auto("bus.stream_screen", hdDrawBus, 5, 5, "Stream shows"),
}

var hdSpectrumPlaces = []hdPlace{
	// the table of the peaks has the first touchui.PeakSlots places
	auto("view.fft_source", hdDrawFFT, 1, 5, "Source"),
	auto("view.marker", hdDrawFFT, 1, 6, "Marker"),
	also(hdRowZoom, hdDrawFFT, 2, 1, "Span", touchui.Stepper, hdSpanStepper),
	also(hdRowZoomPos, hdDrawFFT, 2, 2, "Centre", touchui.Stepper, hdCentreStepper),
	auto(hdRowWindow, hdDrawFFT, 2, 3, "Window"),
	auto(hdRowLog, hdDrawFFT, 2, 4, "Frequency axis"),
	auto(hdRowSecond, hdDrawFFT, 2, 5, "Second marker"),
	also(hdSpanKeys, hdDrawFFT, 2, 6, "Show", touchui.Action, hdSpanChoices),
	auto(hdRowView, hdDrawFFT, 3, 1, "View"),
	link(hdDrawBode, hdDrawFFT, 3, 3, "Bode"),
	link(hdDrawSound, hdDrawFFT, 3, 4, "Sound"),
	auto("view.peaks", hdDrawFFT, 3, 5, "Peaks listed"),

	auto("view.bode_ref", hdDrawBode, 1, 1, "Reference"),
	auto("view.bode_dut", hdDrawBode, 1, 2, "Measured"),
	auto("view.bode_clear", hdDrawBode, 1, 3, "Points").as(touchui.Remove, nil),

	auto("snd.ch", hdDrawSound, 1, 1, "Channel"),
	auto("snd.a4", hdDrawSound, 1, 2, "A4"),
	auto("snd.range", hdDrawSound, 1, 3, "Range"),
	auto("snd.slow", hdDrawSound, 1, 4, "Smoothing"),
	auto("snd.ref", hdDrawSound, 1, 5, "Meter 0 dB"),
	auto("snd.page", hdDrawSound, 1, 6, "Readout"),
	auto("snd.cycles", hdDrawSound, 2, 1, "Cycles drawn"),
	auto("snd.ab_in", hdDrawSound, 2, 2, "A/B input"),
	auto("snd.env", hdDrawSound, 2, 3, "Envelope of"),
	auto("snd.gate", hdDrawSound, 2, 4, "Envelope trigger"),
	auto("snd.gate_v", hdDrawSound, 2, 5, "Trigger level"),
	auto("snd.adsr", hdDrawSound, 2, 6, "Capture"),
	auto("snd.voct_auto", hdDrawSound, 3, 1, "V/oct points"),
	auto("snd.voct", hdDrawSound, 3, 2, "V/oct table"),
	auto("snd.drift", hdDrawSound, 3, 3, "Drift log"),
	auto("snd.drift_clear", hdDrawSound, 3, 4, "Drift points").as(touchui.Remove, nil),
	auto("snd.pre", hdDrawSound, 4, 1, "Before the trigger"),
	auto("snd.post", hdDrawSound, 4, 2, "After the trigger"),
	auto("snd.trig_gate", hdDrawSound, 4, 3, "Take trigger"),
}

var hdMaskPlaces = []hdPlace{
	auto(hdRowTol, hdDrawMask, 1, 1, "Tolerance").as(touchui.Stepper, nil),
	auto(hdRowMask, hdDrawMask, 1, 2, "When it fails"),
	also(hdRowMask, hdDrawMask, 1, 3, "Pause", touchui.Action, nil),
	auto("cmp.counters", hdDrawMask, 1, 4, "Reset counts"),
	auto(hdRowBuild, hdDrawMask, 1, 5, "Build new").as(touchui.Action, func(h *hdFill, ct *touchui.Control) {
		if h.s.maskBusy {
			ct.Kind = touchui.Remove
		}
	}),
	auto("cmp.clear_mask", hdDrawMask, 1, 6, "Clear mask").as(touchui.Remove, nil),
	auto("cmp.mask_frames", hdDrawMask, 2, 1, "Captures to build"),
	auto("cmp.master_depth", hdDrawMask, 2, 2, "Captures to average"),
	auto("cmp.stack_master", hdDrawMask, 2, 3, "Build from average"),
}

// hdReadingsPage is how many measurements the first page of the Readings drawer
// has, as tiles: the channel's row and the page row are on it too. The second
// has the rest and the two buttons for all.
const hdReadingsPage = 2 * (hdDrawerRows - 2)

// hdReadingPlaces are the Readings drawers, one a channel. A measurement's row
// is one row for all channels: its place is that of channel 1's drawer, and
// the others' show the same row for their channel.
// TRLC-LINKS: REQ-DSO-412
func hdReadingPlaces() (out []hdPlace) {
	for ch := range maxChans {
		d := hdReadDrawers[ch]
		for page := range (len(measParams)-1)/hdReadingsPage + 1 {
			out = append(out, also(hdReadChan, d, page+1, 1, "Channel", touchui.Choice, func(h *hdFill, ct *touchui.Control) {
				ct.Options, ct.On = hdBadges[:h.s.nch], ch+1
			}))
		}
		for i, m := range measParams {
			id := "meas." + m.id
			p := auto(id, d, i/hdReadingsPage+1, i%hdReadingsPage+2, hdMeasName(i)).tile().as(touchui.Switch, func(h *hdFill, ct *touchui.Control) {
				ct.On = b2ic(rowByID[id].get(h.s)&(1<<ch) != 0)
				ct.Value = h.reading(ch, i)
			})
			p.own = ch > 0
			out = append(out, p)
		}
		last := len(measParams) - hdReadingsPage + 2
		stats := auto("meas.stats", d, 2, last, "Reset statistics").tile()
		clearAll := auto("meas.clear", d, 2, last+1, "Remove all").tile().as(touchui.Remove, nil)
		stats.own, clearAll.own = ch > 0, ch > 0
		out = append(out, stats, clearAll)
	}
	return out
}

// hdLabels are the choices' words where the sheets' are others: by row, then
// by the sheets' word.
var hdLabels = map[string]map[string]string{
	"trig.pulse_when": hdCondWords, "trig.slope_when": hdCondWords,
	hdRowMask:          {"Test": "Go on", "Stop on fail": "Stop"},
	rowAcqMode:         {"Peak": "Peak detect"},
	hdRowType:          {"Pulse": "Pulse width", "I2C": "I²C", "Serial": "Bus bytes"},
	hdRowProto:         {"I2C": "I²C", "Manch": "Manchester", "1553": "MIL-1553", "ARINC": "ARINC 429"},
	"snd.page":         {"MODULATION": "Modulation", "ENVELOPE": "Envelope", "HARMONICS": "Harmonics", "V/OCT": "V/oct"},
	"snd.trig_gate":    {"TRIG": titleTrig},
	"bus.strip_format": {"Hex+String": "Both"},
	hdRowWindow:        {"Rectangular": "Rect."}, // the plot says it in full
}

// hdCondWords are the words of a time condition.
var hdCondWords = map[string]string{"< min": "Shorter", "> max": "Longer", "In range": "Between"}

// hdActLabels are the buttons' words where the sheets' are others, by row and
// action.
var hdActLabels = map[string]string{
	"trig.force/force": "Force now", "sys.autoset/autoset": "Auto setup", "sys.default/default": "Default setup",
	"sys.print/print": "Picture", "cmp.counters/reset": "Reset counts", "cmp.build_mask/build": "Build new",
	"cmp.clear_mask/clear": "Clear mask", "cmp.clear_refs/clear": "Clear R1 and R2", "meas.stats/zero": "Reset statistics",
	"meas.clear/clear": "Remove all", "view.bode_clear/clear": "Clear the points", "snd.drift_clear/clear": "Clear drift points",
	"view.marker/home": "Marker to largest peak", "cmp.stack_master/stack": "Build from average", "cmp.stack_master/cancel": "Stop averaging",
	"bus.stream_mode/stream": "Start the stream", "sys.help/workspace": "Here", "sys.help/sheets": "Settings", "sys.help/knobs": "Knobs",
}

// hdDimWhy says why a row's only button cannot be used, by the row.
var hdDimWhy = map[string]string{
	"sys.print": "No USB stick output here", "acq.sr_restart": "Needs Super-resolution on", "meas.clear": "None is chosen",
	"cmp.clear_refs": "There is no reference", "cmp.clear_mask": "There is no mask", "bus.auto_detect": "It is looking for the bus", "bus.stream_mode": "The stream runs",
	hdRowMath: "Math is off", hdRowCursors: hdCursorsOff,
	hdRowMask: "There is no mask", "cmp.counters": "There is no mask",
}

// hdWhy says why a row cannot be used, where the sheets' reason does not fit
// after "Needs", by the row.
var hdWhy = map[string]string{
	"acq.averages": "Needs Average mode", "acq.eres": "Needs ERes mode", "acq.depth": "Time/div sets it here",
	hdRowZoomPos: "Needs Zoom on", rowCursA: hdCursorsOff, rowCursB: hdCursorsOff, "curs.active": hdCursorsOff,
	"trig.edge": "The bus is the source", hdRowLevel: "The bus's bytes decide", "acq.sr_show": "Needs Super-resolution on",
	"acq.sr_gate_start": "Needs Super-resolution on", "acq.sr_gate_end": "Needs Super-resolution on",
	"bus.strip_format": "Needs a protocol", hdDrawBus + ".match": "Needs a protocol", "bus.trigger_on": "Needs a protocol",
	rowI2CAddr: "Needs I²C", rowI2CDir: "Needs I²C", "bus.receiver": "Needs UART, I²C or SPI", "bus.stream_value": "Needs On value", hdRowLayer: "This protocol has no layers",
	rowLayerAddr: "Needs the Address filter", "bus.layer_direction": "Needs the Address filter",
	"cmp.show_a": "R1 is empty", "cmp.show_b": "R2 is empty", "view.marker": "Needs the FFT",
}

// hdOptsKey is all that the choices, buttons and their words depend on. When
// it changes they are made again; a test holds that it is enough.
type hdOptsKey struct {
	nch, depth, wantDepth, proto, baud, stopMode, maskMode, viewMode  int
	band, layer, adsr                                                 string
	mathCh                                                            [2]int
	tolCpd                                                            float64
	probe                                                             [maxChans]float64
	srActive, noMeas, maskBusy, maskSet, stacking, streams, detecting bool
	hardcopy, zoomed, mathOn, curOn, serial, noPeak                   bool
	refHas                                                            [2]bool
	slots                                                             [setupSlots + 1]bool
	on                                                                [maxChans]bool
}

// hdOptsKeyOf is the key now.
// TRLC-LINKS: REQ-DSO-416
func hdOptsKeyOf(s *sv) hdOptsKey {
	return hdOptsKey{
		nch: s.nch, depth: s.st.MemDepth, wantDepth: s.memDepth, proto: s.decProto, baud: s.decBaud, stopMode: s.srStopMode,
		maskMode: s.st.MaskMode, viewMode: s.viewMode, adsr: s.sndRow.adsr, band: s.st.BandKind, layer: s.decLayer, mathCh: s.mathCh,
		tolCpd: s.cpdOf(s.st.TrigSource), srActive: s.srActive, noMeas: len(s.meas) == 0, maskBusy: s.maskBusy,
		maskSet: s.st.MaskSet, stacking: s.stacking, streams: s.decMode == decModeStream, detecting: s.ui.busDetecting,
		hardcopy: s.hasHardcopy, zoomed: s.zoom > 1, mathOn: s.mathMode != 0, curOn: s.curOn, serial: s.hasSerial, noPeak: s.st.PeakWhy != "",
		refHas: s.refHas, slots: s.slotUsed, on: s.chDisp, probe: s.probe,
	}
}

// hdOpts are a row's choices or buttons in the touch layout's words, made
// once for a key.
type hdOpts struct {
	labels []string
	vals   []int // the choices' values
	dim    bool  // the only button, or every one, cannot be used
	unfit  uint8 // the buttons that cannot be used now, a bit each
	rel    bool  // the row's relevance, of the one row whose test allocates
}

// opts gives row r's choices (kinds of choice) or buttons.
// TRLC-LINKS: REQ-DSO-412, REQ-DSO-416
func (h *hdFill) opts(r *row, buttons bool) *hdOpts {
	c := &h.u.cache
	if c.opts == nil || c.optsKey != h.optsKey {
		c.opts, c.acts, c.optsKey = map[string]*hdOpts{}, map[string]*hdOpts{}, h.optsKey
	}
	m := c.opts
	if buttons {
		m = c.acts
	}
	o := m[r.id]
	if o == nil {
		if buttons {
			o = hdButtons(h.s, r)
		} else {
			o = hdChoices(h.s, r)
		}
		m[r.id] = o
	}
	return o
}

// hdChoices are row r's choices now.
// TRLC-LINKS: REQ-DSO-412
func hdChoices(s *sv, r *row) *hdOpts {
	o := &hdOpts{rel: r.relevant(s)}
	if d, ok := s.hw.(interface{ Deepest() int }); ok && r.id == hdRowDepth {
		o.labels, o.vals = hdDepths(d.Deepest(), s.memDepth)
		return o
	}
	list := r.options(s)
	if r.id == hdRowProto {
		list = hdCommonFirst(list)
	}
	for _, x := range list {
		if x.v == 0 && (r.id == hdRowMath || r.id == hdRowMask || r.id == hdRowCursors) {
			continue // off is a button of its own
		}
		o.labels, o.vals = append(o.labels, hdChoiceWord(s, r.id, x)), append(o.vals, x.v)
		if x.t == noPeakHere {
			o.unfit |= 1 << (len(o.vals) - 1)
		}
	}
	return o
}

// hdCommon are the protocols that most look for, which the list begins with.
var hdCommon = []int{
	framecalc.ProtoOff, framecalc.ProtoAuto, framecalc.ProtoUART, framecalc.ProtoI2C, framecalc.ProtoSPI, framecalc.ProtoCAN, framecalc.ProtoLIN,
}

// hdCommonFirst are the protocols with the common ones first and the others
// after them in the sheets' order.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func hdCommonFirst(l []opt) []opt {
	l = slices.Clone(l)
	place := func(o opt) int {
		if i := slices.Index(hdCommon, o.v); i >= 0 {
			return i
		}
		return len(hdCommon)
	}
	slices.SortStableFunc(l, func(a, b opt) int { return place(a) - place(b) })
	return l
}

// hdRowDepth is the row of the record's depth.
const hdRowDepth = "acq.depth"

// rowAcqMode is the acquisition mode's row.
const rowAcqMode = "acq.mode"

// hdDepths are the depths to choose on a scope that plans its records: its own
// choice, the decades up to its deepest, that, and the one that is set.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-412
func hdDepths(deepest, now int) (labels []string, vals []int) {
	vals = append(vals, 0)
	for n := 10_000; n < deepest; n *= 10 {
		vals = append(vals, n)
	}
	vals = append(vals, max(deepest, 0), max(now, 0))
	slices.Sort(vals)
	vals = slices.Compact(vals)
	for _, n := range vals {
		v := touchui.Value{V: float64(n), Unit: "S", Digits: 3}
		if n%1000 == 0 && n < 1_000_000 || n%1_000_000 == 0 { // 10 kS, not 10.0 kS
			whole := n
			for whole >= 1000 {
				whole /= 1000
			}
			v.Digits = len(itoa(whole))
		}
		labels = append(labels, choose(n == 0, labelAuto, render.HDValueText(&v)))
	}
	return labels, vals
}

// hdChoiceWord is choice x of row id in the touch layout's words.
// TRLC-LINKS: REQ-DSO-412
func hdChoiceWord(s *sv, id string, x opt) string {
	if w, ok := hdLabels[id][x.t]; ok {
		return w
	}
	switch {
	case id == hdRowMath:
		a, b := itoa(s.chOf(s.mathCh[0])+1), itoa(s.chOf(s.mathCh[1])+1)
		return hdMathWord(x.v, a, b)
	case id == hdRowTol:
		return hdTolWord(x.v)
	case strings.HasPrefix(x.t, "-") && len(x.t) > 1:
		return hdMinus + x.t[1:]
	case hdNamesChannel(x.t):
		n := len(x.t) - 1
		return x.t[:n] + "H" + x.t[n:]
	case id == "acq.sr_grid":
		return strings.TrimPrefix(x.t, "x") + hdTimes
	case id == hdRowZoom, strings.HasSuffix(id, ".probe"):
		return strings.TrimSuffix(x.t, "x") + choose(strings.HasSuffix(x.t, "x"), hdTimes, "")
	}
	return x.t
}

// hdNamesChannel reports whether t is or ends with a channel in the sheets'
// short form, "C1", which the touch layout writes CH1.
// TRLC-LINKS: REQ-DSO-412
func hdNamesChannel(t string) bool {
	n := len(t)
	return n >= 2 && t[n-2] == 'C' && t[n-1] >= '1' && t[n-1] <= '4' && (n == 2 || t[n-3] == ' ')
}

// hdMathWord is an operation of channels a and b.
// TRLC-LINKS: REQ-DSO-412
func hdMathWord(mode int, a, b string) string {
	switch mode {
	case 1:
		return join(a, " + ", b)
	case 2:
		return join(a, " ", hdMinus, " ", b)
	case 3:
		return join(b, " ", hdMinus, " ", a)
	case 4:
		return join(a, " ", hdTimes, " ", b)
	}
	return ""
}

// hdTolWord is mask tolerance i: up and down in divisions, across in samples.
// TRLC-LINKS: REQ-DSO-412
func hdTolWord(i int) string {
	t := maskTols[clampInt(i, 0, len(maskTols)-1)]
	return join("± ", fixed(float64(t[1])/defaultCodesPerDiv, 2), " div")
}

// hdButtons are row r's buttons now.
// TRLC-LINKS: REQ-DSO-412
func hdButtons(s *sv, r *row) *hdOpts {
	o := &hdOpts{dim: true}
	for _, a := range hdActs(s, r) {
		w, ok := hdActLabels[r.id+"/"+a.id]
		if !ok {
			w = a.t
		}
		if !a.dim {
			o.dim = false
		}
		o.labels = append(o.labels, w)
	}
	if len(o.labels) > 1 {
		for i, a := range hdActs(s, r) {
			if a.dim {
				o.unfit |= 1 << i
			}
		}
	}
	return o
}

// hdActs are what the buttons of an Action or Remove control with row r do,
// left to right: the row's own actions, or what the touch layout has a button
// for and the sheets do with a choice, a preset or a push.
// TRLC-LINKS: REQ-DSO-412
func hdActs(s *sv, r *row) []act {
	one := func(id, t string, dim bool, run func(*Controller) error) []act {
		return []act{{id: id, t: t, dim: dim, run: run}}
	}
	pick := func(v int) func(*Controller) error { return func(c *Controller) error { return r.set(c, v) } }
	switch r.id {
	case "trig.force":
		half := act{id: "half", t: "Level 50 %", dim: !notSerial(s), run: func(c *Controller) error { c.setTrigMid(); return nil }}
		return append([]act{half}, r.acts(s)...)
	case hdRowTrigPos:
		return []act{
			{id: "centre", t: "Centre", run: (*Controller).centreTrigger},
			{id: "left", t: "Left", run: func(c *Controller) error { return r.setN(c, 10) }},
		}
	case hdRowZoom:
		if s.zoom > 1 {
			return one("off", "Zoom off", false, pick(1))
		}
		return one("on", "Zoom", false, pick(hdZoomFactor(s)))
	case hdRowMath:
		return one("off", "Math off", s.mathMode == 0, pick(0))
	case hdRowCursors:
		return one("off", "Cursors off", !s.curOn, pick(0))
	case hdRowMask:
		if s.st.MaskMode != 0 {
			return one("pause", "Pause", false, pick(0))
		}
		return one("continue", "Continue", !s.st.MaskSet, func(c *Controller) error { // as it was before the pause
			c.mu.Lock()
			mode := max(c.maskGoOn, 1)
			c.mu.Unlock()
			return r.set(c, mode)
		})
	case "sys.autoset": // a tile of one button: the undo is the Undo drawer's
		return r.acts(s)[:1]
	case "cmp.counters":
		a := r.acts(s)
		a[0].dim = !s.st.MaskSet
		return a
	case hdRowBuild:
		if s.maskBusy {
			return one("stop", "Stop, keep none", false, (*Controller).clearMaskAction)
		}
	case hdRowView:
		if s.viewMode == viewXY {
			return one("time", "Back to time", false, pick(viewYT))
		}
		return one("xy", "Show X-Y", false, pick(viewXY))
	}
	if tab, name, _ := strings.Cut(r.id, "."); hdDrawerDefs[tab] != nil && strings.HasPrefix(tab, hdDrawChan) {
		switch name {
		case "offset":
			return one("zero", "Zero position", false, r.def)
		case "on":
			if v := r.get(s); v != 0 {
				return one("off", "Channel off", false, pick(0))
			}
			return one("on", "Channel on", false, pick(1))
		}
	}
	if r.acts == nil {
		return nil
	}
	return r.acts(s)
}

// hdZoomFactor is the factor Zoom goes to: the one it had last.
// TRLC-LINKS: REQ-DSO-412
func hdZoomFactor(s *sv) int {
	if z := s.ui.zoomLast; z > 1 {
		return z
	}
	return 10
}

// option is the value of row r that choice n (from 1) on page of its
// control stands for; page counts for a list drawer only, else it is 1. ok is
// false when there is no such choice.
// TRLC-LINKS: REQ-DSO-412
func (h *hdFill) option(r *row, page, n int) (v int, ok bool) {
	o := h.opts(r, false)
	i := n - 1 + (max(page, 1)-1)*hdListLen
	if n < 1 || i >= len(o.vals) {
		return 0, false
	}
	return o.vals[i], true
}

// drawer fills the open drawer's page.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func (h *hdFill) drawer() {
	def := h.def
	if def == nil {
		return
	}
	d := &h.v.Drawer
	if def == &hdPadDef {
		h.u.Pad.Fill(d)
		return
	}
	d.ID, d.Title, d.Badge, d.Colour, d.Sub = def.id, def.title, def.badge, def.colour, def.sub
	switch def.id {
	case hdDrawCursors:
		d.Title = rowByID[hdRowCursors].label
		if h.s.curOn && h.s.curType == 1 { // whose volts they read
			d.Badge = hdBadges[h.s.chOf(h.s.curVCh)]
		}
	case hdDrawMask:
		d.Badge = hdBadges[h.s.chOf(h.s.st.TrigSource)]
	case hdDrawTrigger:
		d.Badge = hdBadges[h.v.Trigger.Source]
	}
	if def.pages == nil {
		h.list(d, rowByID[def.id])
		return
	}
	if def.id == hdDrawSetups && !h.page {
		h.setups(d)
		return
	}
	d.Pages = len(def.pages)
	d.Page = clampInt(h.u.Page, 1, d.Pages)
	places := hdAt[def.id][d.Page-1]
	slot := 1
	for i := 0; i < len(places); {
		p := places[i]
		for ; slot < p.slot; slot++ {
			d.Rows = append(d.Rows, touchui.Control{Kind: touchui.Text, Half: p.half})
		}
		// the rows that share a slot: the one in use, else an empty place
		ct := touchui.Control{Kind: touchui.Text}
		for ; i < len(places) && places[i].slot == slot; i++ {
			if ct.Kind == touchui.Text && ct.Label == "" {
				ct = h.control(places[i])
			}
		}
		ct.Half = p.half
		d.Rows = append(d.Rows, ct)
		slot++
	}
	h.pageRow(d, def.pages)
}

// pageRow adds the page row to a drawer of several pages, in the last slot:
// More, on the last page Back.
// TRLC-LINKS: REQ-DSO-412
func (h *hdFill) pageRow(d *touchui.Drawer, pages []string) {
	if d.Pages < 2 {
		return
	}
	n, right := 1, false
	for i := range d.Rows {
		if right = d.Rows[i].Half && !right; !right { // the first of two tiles takes no row yet
			n += d.Rows[i].Height()
		}
	}
	for n += b2ic(right); n < hdDrawerRows; n++ {
		d.Rows = append(d.Rows, touchui.Control{Kind: touchui.Text})
	}
	// it leads both ways, and ends at the ends
	ct := touchui.Control{Kind: touchui.More, Label: h.pageWord(d.Page, d.Pages), On: (d.Page + 1) % (d.Pages + 1)}
	if pages != nil && ct.On > 0 {
		ct.Options = pages[ct.On-1 : ct.On]
	}
	d.Rows = append(d.Rows, ct)
}

// pageWord says which page of how many is open.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func (h *hdFill) pageWord(n, of int) string {
	c := &h.u.cache
	if at := [2]int{n, of}; c.pageAt != at {
		c.pageAt, c.pageText = at, join("Page ", itoa(n), " of ", itoa(of))
	}
	return c.pageText
}

// hdNextPage is what the name of a list's next page was made of.
type hdNextPage struct {
	row     string
	at, all int
}

// list fills a drawer that is the list of row r's choices.
// TRLC-LINKS: REQ-DSO-412
func (h *hdFill) list(d *touchui.Drawer, r *row) {
	o := h.opts(r, false)
	d.Pages = max(1, (len(o.labels)+hdListLen-1)/hdListLen)
	d.Page = clampInt(h.u.Page, 1, d.Pages)
	from := (d.Page - 1) * hdListLen
	to := min(from+hdListLen, len(o.labels))
	ct := touchui.Control{Row: r.id, Kind: touchui.Choice, Options: o.labels[from:to]}
	if i := slices.Index(o.vals[from:to], h.choiceOf(r)); i >= 0 {
		ct.On = i + 1
	}
	c := &h.u.cache
	if at := (hdNextPage{r.id, to, len(o.labels)}); c.nextAt != at {
		c.nextAt, c.next[0] = at, ""
		if to < len(o.labels) {
			c.next[0], _, _ = strings.Cut(o.labels[to], " (")
			if utf8.RuneCountInString(c.next[0]) <= 11 {
				c.next[0] = join("Next: ", c.next[0])
			}
		}
	}
	if r.id == hdRowLayer && !o.rel {
		ct.Off = hdWhy[hdRowLayer]
	}
	if ct.Off != "" { // names that cannot be chosen are no list
		d.Pages, d.Page = 1, 1
		d.Rows = append(d.Rows, touchui.Control{Kind: touchui.Text, Label: ct.Off})
		return
	}
	d.Rows = append(d.Rows, ct)
	h.pageRow(d, nil)
	if ct := &d.Rows[len(d.Rows)-1]; ct.Kind == touchui.More && c.next[0] != "" { // the next page's first name
		ct.Options = c.next[:]
	}
}

// hdWhichSetup is the choice of the setup that the drawer's keys are for.
const hdWhichSetup = hdOwn + "setup"

// hdSetupsPage is how many setups a page of their drawer has.
const hdSetupsPage = 2 * (hdDrawerRows - 3)

// setups fills the drawer of the setups: Default setup, the slots by name or as
// empty, and what can be done with the chosen one. (A page of a phone has room
// for the keys of each, hdSetupPlaces.)
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func (h *hdFill) setups(d *touchui.Drawer) {
	d.Pages = (setupSlots + hdSetupsPage - 1) / hdSetupsPage
	d.Page = clampInt(h.u.Page, 1, d.Pages)
	from := (d.Page - 1) * hdSetupsPage
	to := min(from+hdSetupsPage, setupSlots)
	c := &h.u.cache
	if c.setupsOf != h.s.slotUsed || c.setups[0] == "" {
		c.setupsOf = h.s.slotUsed
		for i := range c.setups {
			c.setups[i] = join(choose(h.s.slotUsed[i+1], "Setup ", "Empty "), itoa(i+1))
		}
	}
	names := touchui.Control{Row: hdWhichSetup, Kind: touchui.Choice, Options: c.setups[from:to]}
	keys := touchui.Control{Kind: touchui.Text, Label: "Choose a setup"}
	if n := h.u.Slot; n > from && n <= to {
		names.On = n - from
		keys = h.control(&hdPlace{row: hdSetupIDs[n], kind: hdKindAuto, label: hdSetupNames[n]})
		if !h.s.slotUsed[n] { // there is nothing to recall
			keys.Label, keys.Options = hdSetupSaves[n], nil
		}
	}
	d.Rows = append(d.Rows, h.control(hdAt[hdDrawSetups][0][0]), names, keys)
	h.pageRow(d, nil)
	if ct := &d.Rows[len(d.Rows)-1]; to < setupSlots {
		ct.Options = hdSetupRanges[d.Page : d.Page+1]
	}
}

// hdSetupRanges are the setups on each page of their drawer: "9 to 16".
var hdSetupRanges = func() (out []string) {
	for from := 1; from <= setupSlots; from += hdSetupsPage {
		out = append(out, "Setups "+itoa(from)+" to "+itoa(min(from+hdSetupsPage-1, setupSlots)))
	}
	return out
}()

// The setups' rows, their names, and what the key of an empty one says.
var hdSetupIDs, hdSetupNames, hdSetupSaves = func() (id, name, save [setupSlots + 1]string) {
	for n := 1; n <= setupSlots; n++ {
		id[n], name[n], save[n] = "file.setup"+itoa(n), "Setup "+itoa(n), "Save in "+itoa(n)
	}
	return id, name, save
}()

// choiceOf is the value of a choice row, the trigger's type as the head has
// it: an armed bus trigger is none of a HAL scope's types.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) choiceOf(r *row) int {
	if r.id == hdRowType && h.s.st.SerialMode != 0 {
		return trigSerial
	}
	return r.get(h.s)
}

// control is the control at place p; a Text without words is an empty place.
// TRLC-LINKS: REQ-DSO-412
func (h *hdFill) control(p *hdPlace) touchui.Control {
	ct := &h.ct // not of its own: it goes to functions of the table
	*ct = touchui.Control{Row: p.row, Kind: p.kind, Label: p.label}
	r := rowByID[p.row]
	if r == nil { // the layout's own
		if p.fill != nil {
			p.fill(h, ct)
		}
		return *ct
	}
	kept := p.drawer == hdDrawRef || p.drawer == hdDrawCursors && h.page // greyed, where others leave
	if !rowShown(r.id, h.shape) || p.when && !r.relevant(h.s) && !kept {
		return touchui.Control{Kind: touchui.Text}
	}
	h.look(ct, r)
	if p.fill != nil {
		p.fill(h, ct)
	}
	if ct.Kind == touchui.Text { // another row has the slot now
		return *ct
	}
	if ct.Off == "" {
		ct.Off = h.whyOff(r)
	}
	return *ct
}

// look gives ct the kind, the value and the choices of row r.
// TRLC-LINKS: REQ-DSO-412
func (h *hdFill) look(ct *touchui.Control, r *row) {
	switch {
	case ct.Kind == touchui.Action || ct.Kind == touchui.Remove || r.kind == wsview.Action || r.kind == wsview.Slot:
		if ct.Kind == hdKindAuto {
			ct.Kind = touchui.Action
		}
		o := h.opts(r, true)
		switch {
		case len(o.labels) == 1:
			ct.Label = o.labels[0]
		default:
			ct.Options, ct.Unfit = o.labels, o.unfit
		}
		if o.dim {
			ct.Off = hdDimWhy[r.id]
			if ct.Off == "" {
				ct.Off = "Not now"
			}
		}
	case r.kind == wsview.Number:
		ct.Kind, ct.Value = touchui.Stepper, h.setting(r)
		if t := h.numberWord(r); t != "" {
			ct.Options, ct.On = h.text(t), 1
		}
		ct.Typed = hdTyped(r)
	case r.kind == wsview.Bytes:
		ct.Kind, ct.Options, ct.On = touchui.Link, h.text(h.matchWord()), 1
	default:
		h.chooser(ct, r)
	}
}

// hdTyped reports whether a tap on row r's number opens the keypad; its dotted
// line says so.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-409
func hdTyped(r *row) bool { return r.kind == wsview.Number && r.lim != nil }

// chooser gives ct the choices of Enum row r.
// TRLC-LINKS: REQ-DSO-412
func (h *hdFill) chooser(ct *touchui.Control, r *row) {
	o := h.opts(r, false)
	at := slices.Index(o.vals, h.choiceOf(r)) + 1
	if ct.Kind == hdKindAuto {
		switch {
		case len(o.vals) == 2 && o.labels[0] == onOff[0].t && o.labels[1] == onOff[1].t:
			ct.Kind = touchui.Switch
		case len(o.vals) <= 4 && !touchui.LongNames(o.labels):
			ct.Kind = touchui.Choice
		default:
			ct.Kind = touchui.Stepper
		}
	}
	switch ct.Kind { //nolint:exhaustive // default: the choices and the one that is on
	case touchui.Switch:
		ct.On = b2ic(r.get(h.s) != 0)
	case touchui.Link:
		ct.On = 1
		switch {
		case r.id == hdRowType:
			ct.Options = h.text(h.v.Trigger.Type)
		case at > 0:
			ct.Options = o.labels[at-1 : at]
		default:
			ct.On = 0
		}
	default:
		ct.Options, ct.On, ct.Unfit = o.labels, at, o.unfit
		if ct.Kind == touchui.Stepper {
			ct.Value = h.setting(r)
		}
	}
}

// text is t as a control's options, in the room the state keeps for them.
// TRLC-LINKS: REQ-DSO-416
func (h *hdFill) text(t string) []string {
	c := &h.u.cache
	if h.texts >= len(c.texts) {
		return []string{t}
	}
	c.texts[h.texts] = t
	h.texts++
	return c.texts[h.texts-1 : h.texts : h.texts]
}

// numberWord is what a number row says in place of its number, "" when the
// number is to be shown.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) numberWord(r *row) string {
	s := h.s
	v := r.val(s)
	switch r.id {
	case hdRowHoldoff:
		return choose(v == 0, onOff[0].t, "")
	case rowI2CAddr, rowLayerAddr:
		if v < 0 {
			return "Any"
		}
		return hdHex(int(v))
	case "bus.stream_value":
		return hdHex(int(v))
	case "bus.spi_clock":
		return choose(v <= 0, labelAuto, "")
	case "bus.spi_delay":
		return choose(s.decDelayAuto, labelAuto, "")
	}
	return ""
}

// hdHex is n as the hex rows write it.
// TRLC-LINKS: REQ-DSO-403
func hdHex(n int) string {
	const digits = "0123456789ABCDEF"
	var buf [18]byte
	i := len(buf)
	for k := 0; k < 2 || n > 0; k++ {
		i--
		buf[i] = digits[n&15]
		n >>= 4
	}
	i -= 2
	buf[i], buf[i+1] = '0', 'x'
	return intern(buf[i:])
}

// matchWord is the serial trigger's match as the sheets write it, made again
// when it changes.
// TRLC-LINKS: REQ-DSO-416
func (h *hdFill) matchWord() string {
	c := &h.u.cache
	p := h.s.serial
	if c.matchMade && c.matchHas == h.s.hasSerial && slices.Equal(c.match.Bytes, p.Bytes) && slices.Equal(c.match.Pattern, p.Pattern) && c.match.Proto == p.Proto {
		return c.matchText
	}
	c.matchMade, c.matchHas, c.match, c.matchText = true, h.s.hasSerial, p, matchText(h.s)
	c.match.Bytes, c.match.Pattern = slices.Clone(p.Bytes), slices.Clone(p.Pattern)
	if c.matchText == "any byte" {
		c.matchText = "Any byte"
	}
	return c.matchText
}

// whyOff is why row r cannot be used now, "" when it can.
// TRLC-LINKS: REQ-DSO-412
func (h *hdFill) whyOff(r *row) string {
	s := h.s
	if r.id == hdRowLayer { // its own test makes the list of layers
		return choose(h.opts(r, false).rel, "", hdWhy[r.id])
	}
	if r.relevant(s) {
		return ""
	}
	if r.id == "time.roll" {
		from := s.hw.RollMinTdivS()
		if !(from > 0) || math.IsInf(from, 1) {
			return "No roll here"
		}
		return join("Roll needs ", qty(from, hdUnitS, hdDigitsSet), "/div or slower")
	}
	if r.whyOf != nil {
		if w := r.whyOf(s); w != "" {
			w, _, _ = strings.Cut(w, " (") // what a sheet has the room to add
			w = strings.TrimPrefix(w, "a scope with ")
			return join("Needs ", w)
		}
	}
	if w := hdWhy[r.id]; w != "" {
		return w
	}
	if strings.HasSuffix(r.id, ".invert") {
		return "This scope cannot invert"
	}
	return join("Needs ", r.why)
}

// hdTrigSource is the source of row trig.edge, a source and a slope in one.
// TRLC-LINKS: REQ-DSO-403
func hdTrigSource(h *hdFill, ct *touchui.Control) {
	ct.Options, ct.On = hdBadges[:h.s.nch], h.v.Trigger.Source+1
}

// hdSlopes are the slopes, and a pulse's polarities.
var (
	hdSlopes     = []string{"Rising", "Falling", "Either"} // the third where the trigger takes it
	hdPolarities = []string{"High", "Low"}
)

// hdTrigSlope is the slope of row trig.edge, for a pulse its polarity.
// TRLC-LINKS: REQ-DSO-403
func hdTrigSlope(h *hdFill, ct *touchui.Control) {
	_, slope := edgeOf(rowByID[hdRowEdge].get(h.s))
	ct.Options, ct.On = hdSlopes[:choose(takesEither(h.s) || slope == 2, 3, 2)], 1+slope
	if h.s.st.SerialMode == 0 && h.s.st.TrigType == int(instrument.TrigPulse) {
		ct.Label, ct.Options = "Pulse", hdPolarities
	}
}

// hdNoLimits says so where a type has no limits to set.
// TRLC-LINKS: REQ-DSO-412
func hdNoLimits(h *hdFill, ct *touchui.Control) {
	switch {
	case hdSerialRefused(&h.s.st) != "":
		ct.Label = "It cannot run: see the Bus drawer"
	case h.s.st.SerialMode != 0:
		ct.Label = "Its bytes are in the Bus drawer"
	case h.s.st.TrigType == int(instrument.TrigEdge):
		ct.Label = "An edge has no limits"
	default:
		ct.Label = "This type's limits cannot be set here"
	}
}

// hdBusTrigger shows the bus trigger off, and says why, where the board refuses
// the one that is armed: nothing triggers then.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-412
func hdBusTrigger(h *hdFill, ct *touchui.Control) {
	if why := hdSerialRefused(&h.s.st); why != "" {
		ct.On, ct.Off = 0, why
	}
}

// hdLimitName says which way a width's limit goes: with one limit it is what the
// condition says, with two the lower and the upper one.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func hdLimitName(h *hdFill, ct *touchui.Control) {
	when := rowByID[choose(strings.HasPrefix(ct.Row, "trig.slope"), "trig.slope_when", "trig.pulse_when")]
	o := h.opts(when, false)
	if i := slices.Index(o.vals, when.get(h.s)); i >= 0 {
		switch o.labels[i] {
		case hdCondWords["< min"]:
			ct.Label = "Shorter than"
		case hdCondWords["> max"]:
			ct.Label = "Longer than"
		}
	}
}

// hdCursorKind shows the kinds of cursors as a choice, not as a switch.
// TRLC-LINKS: REQ-DSO-412
func hdCursorKind(_ *hdFill, ct *touchui.Control) { ct.Kind = touchui.Choice }

// rangeUsed is the gauge of a channel's drawer.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) rangeUsed(ct *touchui.Control, ch int) {
	d := h.channel(ch)
	why := ""
	switch {
	case !h.s.chDisp[ch]:
		why = hdOff
	case h.f == nil || !d.ok:
		why = hdNoRecord
	}
	ct.Value = h.measured(hdRangeIDs[ch], d.used*100, "%", 2, why)
}

// hdRangeIDs are the ids of the gauges.
var hdRangeIDs = [maxChans]string{"range.1", "range.2", "range.3", "range.4"}

// hdRefNames are the references.
var hdRefNames = []string{"R1", "R2"}

// hdWhich is which reference the drawer shows.
// TRLC-LINKS: REQ-DSO-412
func hdWhich(h *hdFill, ct *touchui.Control) {
	ct.Options, ct.On = hdRefNames, clampInt(h.u.Reference, 0, 1)+1
}

// hdRefPlaces are where a reference is drawn: with its channel, so that its
// volts can be read off the same ruler, or as it was stored, so that the channel
// can be moved and scaled apart from it.
var hdRefPlaces = []string{"With channel", "As stored"}

// hdDrawnAt is the choice between them.
// TRLC-LINKS: REQ-DSO-138, REQ-DSO-401, REQ-DSO-412
func hdDrawnAt(h *hdFill, ct *touchui.Control) {
	i := clampInt(h.u.Reference, 0, 1)
	if !h.s.refHas[i] {
		ct.Off = join(hdRefNames[i], " is empty")
	}
	h.c.mu.Lock()
	ct.Options, ct.On = hdRefPlaces, 1+b2ic(h.c.refs[i].own)
	h.c.mu.Unlock()
}

// hdRefInfo says what the reference holds.
// TRLC-LINKS: REQ-DSO-403
func hdRefInfo(h *hdFill, ct *touchui.Control) {
	i := clampInt(h.u.Reference, 0, 1)
	if !h.s.refHas[i] {
		ct.Label = join(hdRefNames[i], " is empty")
		return
	}
	ct.Label = join("Stored at ", qty(h.s.refTdiv[i], hdUnitS, hdDigitsSet), "/div")
}

// hdProtoWord is protocol p's name in the touch layout's words.
// TRLC-LINKS: REQ-DSO-403
func hdProtoWord(p int) string {
	n := protoName(p)
	if w, ok := hdLabels[hdRowProto][n]; ok {
		return w
	}
	return n
}

// hdThreshold is the row Adjust turns while the bus is set up: a UART's
// speed. The decoders find a bus's threshold themselves (hdBusLevel), so no
// other protocol has one to turn.
// TRLC-LINKS: REQ-DSO-408
func hdThreshold(s *sv) string {
	if s.decProto == framecalc.ProtoUART {
		return "bus.baud"
	}
	return ""
}
