// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"strconv"

	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The rows of the scenes' drawers, as the panel makes them for a scope with
// the 800's profile (TestHDDrawersOfAWholeScope walks the panel's own), with
// the values of the scene's view: a drawer cannot say another than its picture.

// The short forms of the controls.
type (
	hdCtl  = touchui.Control
	hdCtls = []touchui.Control
)

var hdChs = []string{"CH1", "CH2", "CH3", "CH4"}

// hdStep is a stepper of a value, of a knob if it has one.
// TRLC-LINKS: REQ-DSO-401
func hdStep(label string, v touchui.Value, knob touchui.Knob) hdCtl {
	return hdCtl{Row: v.ID, Kind: touchui.Stepper, Label: label, Value: v, Knob: knob}
}

// hdPick is a choice; on counts from 1.
// TRLC-LINKS: REQ-DSO-401
func hdPick(row, label string, on int, names ...string) hdCtl {
	return hdCtl{Row: row, Kind: touchui.Choice, Label: label, Options: names, On: on}
}

// hdNames is a stepper through names.
// TRLC-LINKS: REQ-DSO-401
func hdNames(row, label string, on int, names ...string) hdCtl {
	return hdCtl{Row: row, Kind: touchui.Stepper, Label: label, Options: names, On: on}
}

// hdTurn is a switch.
// TRLC-LINKS: REQ-DSO-401
func hdTurn(row, label string, on int) hdCtl {
	return hdCtl{Row: row, Kind: touchui.Switch, Label: label, On: on}
}

// hdDo is an action.
// TRLC-LINKS: REQ-DSO-401
func hdDo(row, label string, names ...string) hdCtl {
	return hdCtl{Row: row, Kind: touchui.Action, Label: label, Options: names}
}

// hdTake is an action that takes something away.
// TRLC-LINKS: REQ-DSO-401
func hdTake(row, label string) hdCtl { return hdCtl{Row: row, Kind: touchui.Remove, Label: label} }

// hdGo is a link, with what is set there.
// TRLC-LINKS: REQ-DSO-401
func hdGo(row, label string, set ...string) hdCtl {
	return hdCtl{Row: row, Kind: touchui.Link, Label: label, Options: set, On: len(set)}
}

// hdMore is the page row of the page before page, of two; of the second one when
// page is 1.
// TRLC-LINKS: REQ-DSO-401
func hdMore(page int, what string) hdCtl {
	if page == 1 {
		return hdCtl{Kind: touchui.More, Label: "Page 2 of 2"}
	}
	return hdCtl{Kind: touchui.More, Label: "Page 1 of 2", On: page, Options: []string{what}}
}

// hdOff is c greyed, with what it needs.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func hdOff(c hdCtl, why string) hdCtl {
	c.Off = why
	return c
}

// hdTile is c as a tile: half a row wide.
// TRLC-LINKS: REQ-DSO-401
func hdTile(c hdCtl) hdCtl {
	c.Half = true
	return c
}

var hdEmptyRow = hdCtl{Kind: touchui.Text}

// hdRowsOf are the rows of a page of drawer id in the state of v.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func hdRowsOf(v *touchui.View, id string, page int) hdCtls {
	key := id + "/" + strconv.Itoa(page)
	at := v.Trigger.Source + 1
	k := &v.Channels[0]
	pulse := v.Trigger.Type == "Pulse width"
	cur := func(i int) touchui.Value {
		if i < len(v.Marks) {
			return v.Marks[i].Value
		}
		return touchui.Value{}
	}
	switch key {
	case "ch1/1":
		used := hdValue("range.1", k.Used*100, "%", 2)
		return hdCtls{
			hdStep("Scale", k.Scale, touchui.Vertical),
			{Kind: touchui.Gauge, Label: "Range used", Value: used},
			hdStep("Position", k.Position, touchui.Vertical), hdPick("ch1.coupling", "Coupling", 1, "DC", "AC", "GND"),
			hdPick("ch1.probe", "Probe", 2, "1×", "10×", "100×"), hdTake("ch1.on", "Channel off"), hdMore(2, "Bandwidth, invert"),
		}
	case "ch1/2":
		return hdCtls{
			hdTurn("ch1.bwl", "Bandwidth 20 MHz", 0), hdOff(hdTurn("ch1.invert", "Invert", 0), "This scope cannot invert"),
			hdDo("ch1.offset", "Zero position"), hdEmptyRow, hdEmptyRow, hdEmptyRow, hdMore(1, "Scale, coupling"),
		}
	case "trigger/1":
		side := hdPick("trig.edge", "Slope", 1, "Rising", "Falling")
		if pulse {
			side = hdPick("trig.edge", "Pulse", 1, "High", "Low")
		}
		mode := 1
		if v.Trigger.Mode == "Normal" {
			mode = 2
		}
		return hdCtls{
			hdGo("trig.type", "Type", v.Trigger.Type), hdPick("trig.edge", "Source", at, "1", "2", "3", "4"), side,
			hdStep("Trigger level", v.Trigger.Level, touchui.Vertical), hdPick("trig.mode", "Mode", mode, "Auto", "Normal"),
			hdDo("trig.force", "Trigger", "Level 50 %", "Force now"), hdMore(2, "Limits, holdoff"),
		}
	case "trigger/2":
		off := hdNames("trig.holdoff", "Holdoff", 1, "Off")
		if !pulse {
			return hdCtls{{Kind: touchui.Text, Label: "An edge has no limits"}, hdEmptyRow, hdEmptyRow, hdEmptyRow, hdEmptyRow, off, hdMore(1, "Type, level, mode")}
		}
		return hdCtls{
			hdNames("trig.pulse_when", "When the width is", 4, "Any", "Shorter", "Longer", "Between"),
			hdStep("Shortest", hdValue("trig.pulse_min", 1e-6, "s", 3), touchui.Adjust), hdStep("Longest", hdValue("trig.pulse_max", 4e-6, "s", 3), 0),
			hdStep("Width measured at", hdValue("trig.pulse_level", 50, "%", 3), 0), hdEmptyRow, off, hdMore(1, "Type, level, mode"),
		}
	case "trig.type/1":
		return hdCtls{hdPick("trig.type", "", 1, "Edge", "Pulse width", "Slope", "Video", "Window", "Interval", "Dropout", "Runt", "Pattern", "Bus bytes")}
	case "time/1":
		zoom := hdNames("time.zoom", "Zoom", 1, "Off", "2×", "5×", "10×", "20×", "50×")
		zoom.Value = hdValue("time.zoom", 1, "×", 3)
		return hdCtls{
			hdStep("Time/div", v.Time.Div, touchui.Horizontal), hdStep("Delay", v.Time.Delay, touchui.Horizontal),
			hdDo("time.trig_pos", "Trigger at", "Centre", "Left"), zoom,
			hdOff(hdStep("Zoom window at", hdValue("time.zoom_pos", 0, "%", 3), 0), "Needs Zoom on"),
			hdOff(hdPick("time.roll", "Roll", 1, "Chunked", "Stream"), "No roll here"),
		}
	case "acquire/1":
		return hdCtls{
			hdPick("acq.run", "Acquisition", 1, "Run", "Stop", "Single"), hdPick("acq.mode", "Mode", 1, "Normal", "Average", "ERes", "Peak detect"),
			hdNames("acq.depth", "Memory", 6, "Auto", "10 kS", "100 kS", "1 MS", "10 MS", "50 MS"),
			hdTurn("acq.ets", "Equivalent time", 0), hdMore(2, "Super-resolution"),
		}
	case "tools/1":
		head := func(name string) hdCtl { return hdCtl{Kind: touchui.Heading, Label: name} }
		return hdCtls{
			head("View"), hdTile(hdTurn("time.zoom", "Zoom", 0)), hdTile(hdGo("hd.open.cursors", "Cursors")), hdTile(hdGo("hd.open.display", "Display")), hdTile(hdTurn("hd.focus", "Focus", 0)),
			head("Analyse"), hdTile(hdGo("hd.open.math", "Math")), hdTile(hdGo("hd.open.reference", "Reference")), hdTile(hdGo("hd.open.xy", "X-Y")), hdTile(hdDo("sys.autoset", "Auto setup")),
			head("Instrument"), hdTile(hdDo("sys.print", "Picture")), hdTile(hdGo("hd.open.setups", "Setups")), hdTile(hdTurn("hd.lock", "Lock touch", 0)), hdTile(hdGo("hd.open.system", "System")),
		}
	case "math/1":
		return hdCtls{
			hdPick("cmp.math", "Operation", 2, "1 + 2", "1 − 2", "2 − 1", "1 × 2"), hdPick("cmp.math_a", "First", 1, hdChs...),
			hdPick("cmp.math_b", "Second", 2, hdChs...), hdTake("cmp.math", "Math off"),
		}
	case "reference/1":
		return hdCtls{
			hdPick("hd.reference", "Which", 1, "R1", "R2"),
			{Kind: touchui.Text, Label: "CH1, 5.00 µs/div"},
			hdTurn("cmp.show_a", "Show R1", 1),
			hdDo("cmp.store_a", "R1", "Replace", "Recall"), hdTake("cmp.clear_refs", "Clear R1 and R2"),
		}
	case "readings.1/1":
		l := hdCtls{hdPick("hd.channel", "Channel", 1, "1", "2", "3", "4")}
		m := hdMeasured(hdBuckFrame(), 0)
		for _, r := range []struct {
			id, name, unit string
			v              float64
			digits         int
		}{
			{"freq", "Frequency", "Hz", m.Freq, 5},
			{"period", "Period", "s", 1 / m.Freq, 4},
			{"pkpk", "Peak-peak", "V", m.Vpp, 4},
			{"rms", "RMS", "V", m.Vrms, 4},
			{"mean", "Mean", "V", m.Vmean, 4},
			{"ampl", "Amplitude", "V", m.Vampl, 4},
			{"max", "Maximum", "V", m.Vmax, 4},
			{"min", "Minimum", "V", m.Vmin, 4},
			{"duty", "Duty", "%", m.Duty, 4},
			{"rise", "Rise time", "s", m.RiseS, 4},
		} {
			c := hdTurn("meas."+r.id, r.name, 0)
			c.Value = hdValue("meas.1."+r.id, r.v, r.unit, r.digits)
			for i := range k.Readings {
				if k.Readings[i].ID == c.Value.ID {
					c.On, c.Value = 1, k.Readings[i]
				}
			}
			l = append(l, hdTile(c))
		}
		return append(l, hdMore(2, "Levels, overshoot"))
	case "setups/1":
		return hdCtls{
			hdDo("sys.default", "Default setup"),
			hdPick("hd.setup", "", 1, "Setup 1", "Empty 2", "Empty 3", "Empty 4", "Empty 5", "Empty 6", "Empty 7", "Empty 8"),
			hdDo("file.setup1", "Setup 1", "Replace", "Recall"), hdMore(2, "Setups 9 to 16"),
		}
	case "cursors/1":
		on := 2
		if len(v.Marks) > 1 && !v.Marks[1].Active {
			on = 1
		}
		return hdCtls{
			hdPick("curs.mode", "Measure", 1, "Time", "Volts"), hdStep("Cursor A", cur(0), 0), hdStep("Cursor B", cur(1), touchui.Adjust),
			hdPick("curs.active", "Adjust moves", on, "Cursor A", "Cursor B"), hdTake("curs.mode", "Cursors off"),
		}
	case "fft/1": // the table of the peaks has the first places
		l := make(hdCtls, touchui.PeakSlots, touchui.DrawerRows)
		for i := range l {
			l[i] = hdEmptyRow
		}
		return append(l, hdPick("view.fft_source", "Source", 1, hdChs...), hdDo("view.marker", "Marker to largest peak"), hdMore(2, "Window, span"))
	case "mask/1":
		none := v.Mask.Phase == touchui.MaskNone
		off := func(c hdCtl) hdCtl {
			if none {
				return hdOff(c, "There is no mask")
			}
			return c
		}
		tol := hdNames("cmp.mask_tol", "Tolerance", 2, "± 0.24 div", "± 0.32 div", "± 0.48 div", "± 0.80 div")
		when := 2
		if none {
			when = 0
		}
		return hdCtls{
			tol, hdPick("cmp.mask", "When it fails", when, "Go on", "Stop"), off(hdDo("cmp.mask", "Continue")), off(hdDo("cmp.counters", "Reset counts")),
			hdDo("cmp.build_mask", "Build new"), off(hdTake("cmp.clear_mask", "Clear mask")), hdMore(2, "Build"),
		}
	case "mask/2":
		return hdCtls{
			hdPick("cmp.mask_frames", "Captures to build", 3, "16", "32", "64", "128"), hdNames("cmp.master_depth", "Captures to average", 3, "16", "32", "64", "128", "256"),
			hdDo("cmp.stack_master", "Build from average"), hdEmptyRow, hdEmptyRow, hdEmptyRow, hdMore(1, "Test"),
		}
	case "bus/1":
		return hdBusRows(v)
	}
	return nil
}

// hdBusRows is the bus drawer's first page for the view's protocol.
// TRLC-LINKS: REQ-DSO-401
func hdBusRows(v *touchui.View) hdCtls {
	numbers, more := hdPick("bus.strip_format", "Numbers", 1, "Hex", "String", "Hex+String"), hdMore(2, "Framing")
	find := hdDo("bus.auto_detect", "Auto-detect")
	proto := v.Bus.Protocol
	if proto == "" {
		return hdCtls{hdGo("bus.protocol", "Protocol", "Off"), find, hdEmptyRow, hdEmptyRow, hdEmptyRow, hdOff(numbers, "Needs a protocol"), more}
	}
	l := hdCtls{hdGo("bus.protocol", "Protocol", proto), find}
	switch proto {
	case "I²C":
		l = append(l, hdPick("bus.scl", "SCL", 2, hdChs...), hdPick("bus.sda", "SDA", 1, hdChs...), hdEmptyRow)
	case "SPI":
		speed := hdNames("bus.spi_clock", "Speed", 1, "Auto")
		l = append(l, hdPick("bus.clk", "Clock", 1, hdChs...), hdPick("bus.data", "Data", 2, hdChs...), speed)
	case "UART":
		l = append(l, hdPick("bus.source", "Line", 1, hdChs...), hdEmptyRow, hdNames("bus.baud", "Speed", 3, "9k6", "19k2", "115k2", "921k6"))
	}
	return append(l, numbers, more)
}

// hdPad opens the keypad on a value and presses a key for each letter typed.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-409
func hdPad(of render.HDKeypadOf, typed string) func(v *touchui.View) {
	return func(v *touchui.View) {
		k := render.NewHDKeypad(of)
		for _, r := range typed {
			k, _ = hdPress(k, string(r))
		}
		v.State.Drawer = true
		k.Fill(&v.Drawer)
	}
}

// hdPress presses the key with that name.
// TRLC-LINKS: REQ-DSO-409
func hdPress(k *render.HDKeypad, key string) (*render.HDKeypad, render.HDTyped) {
	var d touchui.Drawer
	k.Fill(&d)
	for _, r := range d.Rows[1:] {
		for i, o := range r.Options {
			if o == key {
				return k.Press(r.Row, i)
			}
		}
	}
	return k, render.HDTyped{}
}

// The keypads of the pictures: a scale, and a delay.
var hdScalePad, hdDelayPad = render.HDKeypadOf{
	Title: "Scale", Badge: "1", Colour: "c1", Was: hdValue("ch1.vdiv", 5, "V", 3), Min: 5e-3, Max: 100, Default: render.HDPadDefault,
}, render.HDKeypadOf{
	Title: "Delay", Colour: "chosen", Was: hdValue("time.trig_pos", 0, "s", 3), Min: -250e-6, Max: 10, Default: render.HDPadDefault,
}

// The hex keypads: an address, and the bytes to match.
var hdAddressPad, hdBytesPad = render.HDKeypadOf{
	Title: "Address", Colour: "bus", Was: touchui.Value{Why: "Any"}, Max: 0x7F, Default: "Any", Hex: 2, Text: "Any",
}, render.HDKeypadOf{
	Title: "Bytes to match", Colour: "bus", Hex: 16, Bytes: true, Default: "Any", Text: "55 ?? A0",
}
