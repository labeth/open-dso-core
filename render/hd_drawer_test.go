// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/panel"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// hdRun800 is the simulated SDS800X HD: its profile and signals are the ones
// its repository ships.
// TRLC-LINKS: REQ-DSO-401
func hdRun800(t *testing.T) (*panel.Controller, *sample.Frame) {
	t.Helper()
	raw, err := os.ReadFile("../simdemo/testdata/compositions/open-sds800xhd.json")
	if err != nil {
		t.Fatal(err)
	}
	var c struct{ Profile, Demo string }
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	ui, f, channels := hdRunScope(t, []byte(c.Profile), []byte(c.Demo))
	if channels != 4 {
		t.Fatalf("%d channels", channels)
	}
	return ui, f
}

// hdSquash is s without spaces: a name may be broken into lines.
// TRLC-LINKS: REQ-DSO-401
func hdSquash(s string) string { return strings.NewReplacer(" ", "", "|", "").Replace(s) }

// hdRowRects are the places of a drawer's rows.
// TRLC-LINKS: REQ-DSO-401
func hdRowRects(v *touchui.View, fr *touchui.Frame) []image.Rectangle {
	return touchui.ControlRects(fr.Drawer, v.Drawer.Rows, nil)
}

// hdDrawerSays checks that an open drawer says all that its rows hold, each at
// its own target: the name, every choice, the value with its unit, and what a
// greyed row needs; and that nothing that looks like a button has no target,
// and no target looks like nothing.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-410, REQ-DSO-412
func hdDrawerSays(v *touchui.View, p *hdSeen) (faults []string) {
	say := func(format string, a ...any) { faults = append(faults, fmt.Sprintf(format, a...)) }
	targets := map[string]image.Rectangle{}
	for _, g := range p.hd.TargetsHD(v, nil) {
		if g.R.In(p.fr.Drawer) {
			targets[g.ID] = g.R
		}
	}
	if !strings.Contains(hdSquash(p.in(p.fr.Drawer)), hdSquash(v.Drawer.Title)) {
		say("the title %q is missing", v.Drawer.Title)
	}
	if v.Drawer.ID != touchui.TargetUndo {
		rects := hdRowRects(v, &p.fr)
		if len(rects) != len(v.Drawer.Rows) {
			say("%d of %d rows have a place", len(rects), len(v.Drawer.Rows))
		}
		for i := range rects {
			ct := &v.Drawer.Rows[i]
			if strings.HasPrefix(ct.Row, render.HDKeypadRow) {
				continue // its own test
			}
			has := func(r image.Rectangle, what, s string) {
				if !strings.Contains(hdSquash(p.in(r)), hdSquash(s)) {
					say("row %d (%s): %s %q is missing: %s", i+1, ct.Row, what, s, p.in(r))
				}
			}
			has(rects[i], "the name", ct.Label)
			said := false // once for all rows that need the same
			for k := range i {
				said = said || v.Drawer.Rows[k].Off == ct.Off
			}
			if off, ok := strings.CutSuffix(ct.Off, " or slower"); ok {
				_, off, _ = strings.Cut(off, "needs ")
				has(rects[i], "what it needs", "From "+off)
			} else if !said {
				has(rects[i], "what it needs", ct.Off)
			}
			if ct.Off != "" {
				continue // its value or its buttons may give their place to that
			}
			switch ct.Kind {
			case touchui.Choice, touchui.Action:
				for k, o := range ct.Options {
					want := o
					if t, ok := strings.CutPrefix(o, "CH"); ok && ct.Kind == touchui.Choice {
						want = t
					}
					r, ok := targets[touchui.TargetsPick[i][k]]
					if !ok && o != "" {
						say("row %d (%s): %q has no target", i+1, ct.Row, o)
						continue
					}
					if o != "" {
						has(r, "the choice", want)
					}
				}
			case touchui.Stepper:
				switch {
				case len(ct.Options) > 0:
					if ct.On > 0 {
						has(rects[i], "the step", ct.Options[ct.On-1])
					}
				case ct.Off != "":
				case ct.Value.Why != "":
					has(rects[i], "why there is none", ct.Value.Why)
				default:
					has(rects[i], "the unit", ct.Value.Unit)
				}
			case touchui.Link:
				switch {
				case ct.On == 0:
				case len(ct.Options) == 0: // a tool in use
					has(rects[i], "that it is on", "On")
				default:
					has(rects[i], "what is set", ct.Options[ct.On-1])
				}
			case touchui.Switch:
				if ct.Value.ID == "" && !ct.Half { // a tile has the slide alone
					has(rects[i], "the state", [2]string{"Off", "On"}[min(ct.On, 1)])
				}
			case touchui.More:
				if len(ct.Options) > 0 {
					has(rects[i], "the page", ct.Options[0])
				}
			case touchui.Remove, touchui.Gauge, touchui.Text, touchui.Heading:
			}
		}
	}
	for _, m := range p.marks {
		switch m.Kind {
		case "button", "chosen", "less", "more", "opens", "slide":
			n := 0
			for _, r := range targets {
				if m.R.In(r) {
					n++
				}
			}
			if n != 1 && m.R.In(p.fr.Drawer) {
				say("the %s at %v is in %d targets", m.Kind, m.R, n)
			}
		}
	}
	faults = append(faults, hdTouches(targets, p)...)
	for id, r := range targets {
		seen := p.in(r) != "" || id == touchui.TargetClose
		for _, m := range p.marks {
			seen = seen || m.R.In(r) && !m.R.Empty()
		}
		if !seen {
			say("nothing is drawn at target %s", id)
		}
	}
	return faults
}

// hdTouches checks where a finger finds the buttons of a drawer: no two areas
// have a place in common, and none goes farther beyond the button that is drawn
// than ButtonFree, so that a finger below "10×" does not switch the channel off.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func hdTouches(targets map[string]image.Rectangle, p *hdSeen) (faults []string) {
	for id, r := range targets {
		for other, q := range targets {
			if id < other && r.Overlaps(q) {
				faults = append(faults, fmt.Sprintf("the touch areas of %s %v and %s %v overlap", id, r, other, q))
			}
		}
		if !strings.HasPrefix(id, "pick:") && !strings.HasPrefix(id, "row:") {
			continue
		}
		box := image.Rectangle{}
		for _, m := range p.marks {
			if (m.Kind == "button" || m.Kind == "chosen") && m.R.In(r) {
				box = box.Union(m.R)
			}
		}
		if !box.Empty() && !r.In(box.Inset(-touchui.ButtonFree)) {
			faults = append(faults, fmt.Sprintf("the touch area of %s %v goes too far beyond its button %v", id, r, box))
		}
	}
	return faults
}

// Every page of every drawer of the 800, with every trigger type, protocol and
// layer, in every typeface: every text fits, and every row says all it holds
// at its own targets.
// TRLC-LINKS: REQ-DSO-324, REQ-DSO-401, REQ-DSO-403, REQ-DSO-410, REQ-DSO-412
func TestHDDrawersOfAWholeScope(t *testing.T) {
	ui, f := hdRun800(t)
	u, v := &panel.HDState{Frame: f, Layout: touchui.LayoutOf}, &touchui.View{}
	seen := map[string]bool{}
	kinds := map[touchui.ControlKind]int{}
	pages, rows := 0, 0
	walk := func(state string, ids ...string) {
		for _, id := range ids {
			for page := 1; ; page++ {
				u.Drawer, u.Page = id, page
				if ui.HDView(v, u); v.Drawer.Page != page || v.Drawer.ID != id {
					if page == 1 {
						t.Errorf("%s: no drawer %q", state, id)
					}
					break
				}
				d := &v.Drawer
				key := fmt.Sprint(d.ID, d.Title, d.Badge, d.Rows, v.Notice, v.Run.Word, v.Run.Note)
				if !seen[key] {
					seen[key] = true
					pages++
					rows += len(d.Rows)
					for i := range d.Rows {
						kinds[d.Rows[i].Kind]++
					}
					name := fmt.Sprintf("%s, %s page %d", state, id, page)
					for face := range design.Typefaces {
						v.Typeface = face
						p := hdSee(v, f, hal.XRGB8888)
						for _, x := range append(p.faults(), hdDrawerSays(v, &p)...) {
							t.Errorf("%s, %s: %s", name, design.Typefaces[face].Name, x)
						}
						if *hdLook != "" && face == 0 {
							file := strings.NewReplacer(" ", "_", ",", "", "/", "_").Replace(name)
							if err := os.WriteFile(filepath.Join(*hdLook, "800_"+file+".png"), render.EncodePNG(p.sf), 0o600); err != nil {
								t.Fatal(err)
							}
						}
					}
				}
				if page >= d.Pages {
					break
				}
			}
		}
	}
	options := func(id string) (l []int) {
		for _, tab := range ui.Sheets().Tabs {
			for i := range tab.Rows {
				if tab.Rows[i].ID == id {
					for _, o := range tab.Rows[i].Options {
						l = append(l, o.Value)
					}
				}
			}
		}
		if len(l) == 0 {
			t.Errorf("%s has no options", id)
		}
		return l
	}
	all := []string{
		"ch1", "ch2", "ch3", "ch4", "readings.1", "readings.2", "readings.3", "readings.4", "trigger", "trig.type", "time", "acquire", "tools", "cursors", "display", "math",
		"reference", "xy", "setups", "system", "bus", "bus.protocol", "bus.layer", "fft", "bode", "sound", "mask", "undo",
	}
	walk("at rest", all...)
	for i, key := range []string{"f2", "f3", "f4", "f5", "f1"} { // each at work: the FFT's drawer has a spectrum
		for _, down := range []bool{true, false} {
			ui.Input(hal.InputEvent{Source: hal.FromPanel, Kind: hal.KeyEvent, Key: key, Down: down})
		}
		f.Seq++
		ui.OnFrame(f)
		walk(fmt.Sprintf("workspace %d", (i+1)%5), all...)
		if key == "f3" && len(v.FFT.Levels) == 0 {
			t.Error("the FFT has no spectrum")
		}
	}
	set := func(id string, val int) {
		if r := ui.SheetSet(id, val, ""); !r.OK {
			t.Logf("%s %d: %s", id, val, r.Error)
		}
	}
	for _, k := range options("trig.type") {
		set("trig.type", k)
		walk(fmt.Sprintf("trigger type %d", k), "trigger", "trig.type")
	}
	for _, k := range options("bus.protocol") {
		set("bus.protocol", k)
		for _, l := range options("bus.layer") {
			set("bus.layer", l)
			walk(fmt.Sprintf("protocol %d, layer %d", k, l), "bus", "bus.layer")
		}
		walk(fmt.Sprintf("protocol %d", k), "bus.protocol", "trigger")
	}
	// Every choice of every other row once, and all that can be switched on.
	for _, tab := range ui.Sheets().Tabs {
		for i := range tab.Rows {
			r := &tab.Rows[i]
			if r.ID == "bus.protocol" || r.ID == "bus.layer" || r.ID == "trig.type" || r.ID == "sys.skin" || r.ID == "sys.typeface" || len(r.Options) > 12 {
				continue
			}
			for _, o := range r.Options {
				if ui.SheetSet(r.ID, o.Value, "").OK {
					walk(fmt.Sprintf("%s %d", r.ID, o.Value), all...)
				}
			}
		}
	}
	t.Logf("%d different pages, %d rows, kinds %v", pages, rows, kinds)
	for k := touchui.Stepper; k <= touchui.Heading; k++ {
		if kinds[k] == 0 {
			t.Errorf("no control of kind %d was seen", k)
		}
	}
}

// hdKindSheets are drawers with every kind of control in all its states.
// TRLC-LINKS: REQ-DSO-401
func hdKindSheets() []hdCtls {
	volts := func(x float64) touchui.Value { return hdValue("ch1.vdiv", x, "V", 3) }
	reading := func(id string, on int, val touchui.Value) hdCtl {
		c := hdTurn("meas."+id, "Pulse width, high", on)
		val.ID = "meas.1." + id
		c.Value = val
		return c
	}
	named := func(c hdCtl, name string) hdCtl {
		c.Label = name
		return c
	}
	gauge := func(x float64, why string) hdCtl {
		val := hdValue("range.2", x, "%", 2)
		val.Why = why
		return hdCtl{Kind: touchui.Gauge, Label: "Range used", Value: val}
	}
	none := hdStep("Peak at", hdNone("x", "Hz", "no peak in the span"), 0)
	return []hdCtls{
		{
			hdStep("Scale", volts(5), touchui.Vertical), hdStep("Delay", hdValue("time.trig_pos", -123.456e-6, "s", 6), touchui.Horizontal),
			hdStep("Longest", hdValue("a", 4e-6, "s", 3), touchui.Adjust), hdStep("Baud", hdValue("b", 921600, "bit/s", 6), 0), none,
			hdOff(hdStep("Zoom window at", hdValue("c", -12.5, "%", 3), 0), "Needs Zoom on"), hdOff(none, "Needs the FFT"),
		},
		{
			hdNames("d", "Colours", 1, "Leaf", "Flint", "Birch"), hdNames("d", "View", 2, "Y-T", "Spectrogram", "Sound"), hdNames("d", "Meter 0 dB", 3, "dBu", "dBV", "Eurorack 10 Vpp"),
			hdNames("d", "Tolerance", 2, "± 0.24 div", "± 0.32 div", "± 0.48 div"), hdNames("d", "Zoom", 0, "Off", "2×"), hdNames("d", "Address", 1, "Any"),
			hdOff(hdNames("d", "Stop on", 5, "Bits", "Stacks", "Time", "FPGA rec", "FPGA+match"), "Needs Super-resolution on"),
		},
		{
			hdPick("e", "Coupling", 0, "DC", "AC", "GND"), hdPick("trig.edge", "Source", 3, "1", "2", "3", "4"), hdPick("trig.edge", "Slope", 2, "Rising", "Falling"),
			hdPick("e", "Mode", 4, "Normal", "Average", "ERes", "Peak detect"), hdOff(hdPick("trig.edge", "Slope", 1, "Rising", "Falling"), "Needs an edge"),
			hdOff(hdPick("e", "First", 2, hdChs...), "Math is off"),
		},
		{hdPick("trig.type", "", 2, "Edge", "Pulse width", "Slope", "Video", "Window", "Interval", "Dropout", "Runt", "Pattern", "Qualified", "Nth edge", "Delay"), hdMore(2, "")},
		{hdPick("trig.type", "", 1, "Setup/hold", "I²C", "SPI", "UART", "CAN", "LIN"), hdOff(hdPick("bus.layer", "", 1, "None", "SPI flash (MOSI)", "DS28EA00/DS18B20", "AD7910/20 ADC (MISO)", "1-Wire ROM"), "This protocol has no layers")},
		{
			hdTurn("f", "Super-resolution", 0), hdTurn("f", "Super-resolution", 1), hdOff(hdTurn("f", "Invert", 0), "This scope cannot invert"), hdOff(hdTurn("f", "Invert", 1), "This scope cannot invert"),
			hdTurn("f", "Clicks", 1), hdOff(hdTurn("f", "Lock touch", 0), "Needs a touch screen"), hdMore(3, "Pictures, setups, system"),
		},
		{
			reading("freq", 1, hdValue("", 99998, "Hz", 5)), reading("pkpk", 1, hdNone("", "V", "clipped")), reading("pwid", 0, hdValue("", -5e-10, "s", 4)),
			reading("nwid", 0, hdNone("", "s", "needs a faster time/div")), reading("max", 0, hdValue("", 1e-9, "V", 4)), hdMore(1, "Frequency, edges"),
		},
		{
			hdDo("g", "Default setup"), hdOff(hdDo("g", "Reset counts"), "There is no mask"), hdDo("g", "Setup 2", "Save", ""), hdDo("g", "V/oct table", "Take", "Undo", "Clear"),
			hdOff(hdDo("g", "Setup 3", "Save", "Recall"), "Needs a USB stick"), hdOff(hdDo("g", "Picture"), "No USB stick output here"),
		},
		{
			hdTake("h", "Channel off"), hdOff(hdTake("h", "Clear mask"), "There is no mask"), hdGo("i", "Type", "Pulse width"), hdGo("i", "Bode"),
			hdOff(hdGo("i", "Layer", "None"), "This protocol has no layers"), hdOff(hdGo("i", "Bode"), "Needs two channels"),
		},
		{
			gauge(0, ""), gauge(50, ""), gauge(100, ""), gauge(math.NaN(), "no record"),
			{Kind: touchui.Text, Label: "R1 is empty"},
			{Kind: touchui.Text, Label: "Hold the knob to go back to the first setting of all, which is the default"},
			hdMore(1, "Mode, memory"),
		},
		{
			{Kind: touchui.Heading, Label: "View"},
			hdTile(hdDo("time.zoom", "Zoom")), hdTile(hdGo("hd.open.cursors", "Cursors")), hdTile(hdTurn("hd.focus", "Focus", 1)), hdTile(hdTurn("hd.focus", "Focus", 0)),
			{Kind: touchui.Heading, Label: "Analyse"},
			hdTile(hdOff(hdGo("hd.open.xy", "X-Y"), "Needs two channels")), hdTile(hdOff(hdTurn("hd.lock", "Lock touch", 0), "Needs a touch screen")),
			hdTile(hdOff(hdDo("sys.autoset", "Auto setup"), "It is running")), hdTile(hdDo("sys.print", "Save picture")),
		},
		{
			hdTile(named(reading("freq", 1, hdValue("", 99998, "Hz", 5)), "Frequency")), hdTile(named(reading("pkpk", 1, hdNone("", "V", "clipped")), "Peak-peak")),
			hdTile(named(reading("pwid", 0, hdValue("", -5e-10, "s", 4)), "+Width")), hdTile(named(reading("nwid", 0, hdNone("", "s", "needs a faster time/div")), "−Width")),
			hdTile(hdDo("meas.stats", "Reset statistics")), hdTile(hdTake("meas.clear", "Remove all")),
			hdNames("d", "When the width is", 4, "Any", "Shorter", "Longer", "Between"),
		},
	}
}

// Every kind of control in all its states, drawn as it was accepted; every
// text of them fits in every typeface and says what the row holds.
// TRLC-LINKS: REQ-DSO-324, REQ-DSO-401, REQ-DSO-403, REQ-DSO-410, REQ-DSO-412
func TestHDControls(t *testing.T) {
	for i, rows := range hdKindSheets() {
		v, f := buck(func(v *touchui.View) {
			v.State.Drawer = true
			v.Channels[1].Clipped = i == 9
			v.Drawer = touchui.Drawer{ID: "test", Title: "Controls " + string(rune('a'+i)), Colour: "chosen", Page: 1, Pages: 1, Rows: rows}
		})
		if v.Channels[1].Clipped {
			v.Channels[1].Readings[1] = hdNone("meas.2.pkpk", "V", "clipped")
		}
		for face := range design.Typefaces {
			v.Typeface = face
			p := hdSee(v, f, hal.XRGB8888)
			for _, x := range append(p.faults(), hdDrawerSays(v, &p)...) {
				if v.Channels[1].Clipped && strings.Contains(x, `the unit "%"`) {
					continue
				}
				t.Errorf("sheet %d, %s: %s", i, design.Typefaces[face].Name, x)
			}
		}
		for _, skin := range hdSkins {
			s := hdScene{name: fmt.Sprintf("controls_%d", i), view: v, f: f}
			got := hdPNG(t, hdCrop(hdDraw(&s, hdSkinNo(t, skin), 0), touchui.LayoutOf(v.State).Drawer))
			if *hdLook != "" {
				if err := os.WriteFile(filepath.Join(*hdLook, skin+"_"+s.name+".png"), got, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			rendertest.Check(t, filepath.Join("testdata", "hd", skin), s.name, got, rendertest.MaxDiffPixels, *updateGolden)
		}
	}
}

// hdCrop is a part of a picture.
// TRLC-LINKS: REQ-DSO-401
func hdCrop(sf *render.Image32, r image.Rectangle) *render.Image32 {
	m := render.Metrics1024x600
	m.W, m.H = r.Dx(), r.Dy()
	out := render.NewImage32(&m, hal.XRGB8888)
	for y := range m.H {
		for x := range m.W {
			out.SetPixel(x, y, sf.At(r.Min.X+x, r.Min.Y+y))
		}
	}
	return out
}

// Whatever a drawer holds, it is drawn within the drawer, and never twice
// otherwise; and the drawing neither stops nor asks for memory.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-410, REQ-DSO-416
func FuzzHDDrawer(f *testing.F) {
	for i := range int64(40) {
		f.Add(i)
	}
	f.Add(int64(85)) // rows below the drawer's foot
	f.Fuzz(func(t *testing.T, seed int64) {
		r := rand.New(rand.NewSource(seed))
		words := []string{"", " ", "Type", "a/b", "Ω", "±", "− 5 V", "12 kHz", "CH1", "CH9", "1", "Hex+String", "a word of many letters", strings.Repeat("W", 60), "/", "+", "  two  ", "\xff", "日本"}
		units := []string{"", "V", "V²", "s", "Hz", "bit/s", "%", "×", "°", "dB", "dBV", "S/s", "div", "codes"} // a unit is never cut: these are all there are
		word := func() string { return words[r.Intn(len(words))] }
		number := func() float64 {
			return []float64{0, 1, -1, 1e-15, 1e300, -1e300, math.NaN(), math.Inf(1), math.Inf(-1), r.NormFloat64() * 1e3}[r.Intn(10)]
		}
		v, fr := buck(func(v *touchui.View) { v.State.Drawer = true })
		v.Typeface = r.Intn(7) - 1
		d := &v.Drawer
		*d = touchui.Drawer{ID: []string{"x", "undo", "ch1"}[r.Intn(3)], Title: word(), Badge: word(), Colour: []string{"c1", "trigger", "chosen", "nothing"}[r.Intn(4)], Sub: r.Intn(2) == 0}
		for range r.Intn(10) {
			c := touchui.Control{
				Row:  []string{"", "hd.channel", "trig.edge", "trig.type", "hd.keypad", "hd.keypad.0", "hd.keypad.unit", "hd.keypad.edit", "hd.focus"}[r.Intn(9)],
				Kind: touchui.ControlKind(r.Intn(13)), Label: word(), On: r.Intn(20) - 3, Knob: touchui.Knob(r.Intn(5)),
				Value: touchui.Value{ID: []string{"", "meas.1.freq", "range.1", "range.9", "meas.9.x"}[r.Intn(5)], V: number(), Unit: units[r.Intn(len(units))], Digits: r.Intn(12) - 1}, Half: r.Intn(3) == 0,
			}
			if r.Intn(3) == 0 {
				c.Off = word()
			}
			if r.Intn(4) == 0 {
				c.Value.Why = word()
			}
			for range r.Intn(15) {
				c.Options = append(c.Options, word())
			}
			d.Rows = append(d.Rows, c)
		}
		v.Undo.Top = r.Intn(40) - 5
		for range r.Intn(30) {
			v.Undo.Undone = append(v.Undo.Undone, touchui.UndoStep{Name: word(), From: word(), To: word(), Age: number()})
			v.Undo.Done = append(v.Undo.Done, touchui.UndoStep{Name: word(), From: word(), To: word(), Age: number()})
		}
		sf, hd := render.NewImage32(&render.Metrics1024x600, hal.XRGB8888), &render.HD{}
		runs, _ := render.HDSee(func() { hd.RenderHD(sf, fr, v, false) })
		box := touchui.LayoutOf(v.State).Drawer
		for _, x := range runs {
			if x.Ink.Overlaps(box) && !x.Ink.In(box) {
				t.Errorf("%q at %v leaves the drawer %v", x.S, x.Ink, box)
			}
		}
	})
}

// ---- the keypad ----

// Every number that can be typed is taken exactly, with every unit; one that is
// not between the limits is refused and stays.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-409
func TestHDKeypadTypes(t *testing.T) {
	speed := render.HDKeypadOf{Title: "Speed", Colour: "bus", Was: hdValue("bus.bit_rate", 500e3, "bit/s", 3), Min: 100, Max: 10e6}
	least := hdScalePad
	least.Was.Unit, least.Min, least.Max = "s", 1.0000000000000001e-07, 1.0000000000000002e-06 // as the panel works them out
	count := render.HDKeypadOf{Title: "Peaks listed", Colour: "chosen", Was: hdValue("view.peaks", 8, "", 3), Min: 1, Max: 20}
	part := render.HDKeypadOf{Title: "Zoom window at", Colour: "chosen", Was: hdValue("time.zoom_pos", 0, "%", 3), Min: -50, Max: 50, Default: render.HDPadDefault}
	for _, x := range []struct {
		of      render.HDKeypadOf
		keys    string // one key each, a unit's name as one
		want    float64
		refused string
	}{
		{hdScalePad, "2 . 5 V", 2.5, ""},
		{hdScalePad, "2 . 5 mV", 0, "Too small"},
		{hdScalePad, "5 mV", 5e-3, ""},
		{hdScalePad, "1 0 0 V", 100, ""},
		{hdScalePad, "1 0 0 . 1 V", 0, "Too large"},
		{hdScalePad, "V", 0, "Type a number first"},
		{hdScalePad, "1 . 2 .", 0, "It has a point"},
		{hdScalePad, ". 5 V", .5, ""},
		{hdScalePad, "0 0 7 V", 7, ""},
		{hdScalePad, "0 V", 0, "Too small"},
		{hdScalePad, "± 5 V", 5, ""},
		{hdScalePad, "1 2 Delete V", 1, ""},
		{hdScalePad, "1 Delete V", 0, "Type a number first"},
		{hdScalePad, "1 2 3 4 5 6 7 8 9 0", 0, "9 figures at most"},
		{hdDelayPad, "2 3 0 µs", 230e-6, ""},
		{hdDelayPad, "± 2 5 0 µs", -250e-6, ""},
		{hdDelayPad, "± 2 5 1 µs", 0, "Too small"},
		{hdDelayPad, "± ± 1 s", 1, ""},
		{hdDelayPad, "± 0 s", 0, ""},
		{hdDelayPad, "± Delete 5 ns", 5e-9, ""},
		{hdDelayPad, "0 . 1 ns", .1e-9, ""},
		{speed, "1 1 5 . 2 kbit/s", 115200, ""},
		{speed, "1 1 Mbit/s", 0, "Too large"},
		{least, "1 0 0 ns", 1.0000000000000001e-07, ""},
		{least, "1 µs", 1e-6, ""},
		{least, "9 9 ns", 0, "Too small"},
		{count, "1 2 Enter", 12, ""},
		{part, "± 1 2 . 5 %", -12.5, ""},
	} {
		t.Run(x.of.Title+" "+x.keys, func(t *testing.T) {
			k := render.NewHDKeypad(x.of)
			var end render.HDTyped
			for key := range strings.FieldsSeq(x.keys) {
				if end != (render.HDTyped{}) {
					t.Fatal("it ended early")
				}
				k, end = hdPress(k, key)
			}
			got, done := end.V, end.Done
			var d touchui.Drawer
			k.Fill(&d)
			show := &d.Rows[0]
			if done != (x.want != 0 || x.keys == "± 0 s") || got != x.want || math.Signbit(got) != math.Signbit(x.want) {
				t.Errorf("%g, %t; want %g", got, done, x.want)
			}
			if show.Off != x.refused {
				t.Errorf("it says %q, want %q", show.Off, x.refused)
			}
			v, f := buck(func(v *touchui.View) { v.State.Drawer, v.Drawer = true, d })
			for face := range design.Typefaces {
				v.Typeface = face
				p := hdSee(v, f, hal.XRGB8888)
				for _, e := range append(p.faults(), hdDrawerSays(v, &p)...) {
					t.Errorf("%s: %s", design.Typefaces[face].Name, e)
				}
				if !strings.Contains(p.in(p.fr.Drawer), show.Options[0]) || show.Label != "" && !strings.Contains(p.in(p.fr.Drawer), show.Label) ||
					!strings.Contains(p.in(p.fr.Drawer), show.Off) {
					t.Errorf("the display says %s, not %q %q %q", p.in(hdRowRects(v, &p.fr)[0]), show.Label, show.Options[0], show.Off)
				}
			}
		})
	}
}

// The limits are told exactly, and a refusal goes with the next key.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-409
func TestHDKeypadLimits(t *testing.T) {
	for _, x := range []struct {
		lo, hi float64
		unit   string
		want   string
	}{
		{5e-3, 100, "V", "5 mV to 100 V"},
		{-250e-6, 10, "s", "−250 µs to 10 s"},
		{-12.345, 12.345, "V", "−12.345 V to 12.345 V"},
		{0, 1.2e6, "Hz", "0 Hz to 1.2 MHz"},
		{1, 256, "", "1 to 256"},
		{-50, 50, "%", "−50 % to 50 %"},
		{1e-7, 20e-3, "s", "100 ns to 20 ms"},
		{.5, 1000, "s", "500 ms to 1 ks"},
		{1200, 921600, "bit/s", "1.2 kbit/s to 921.6 kbit/s"},
	} {
		k := render.NewHDKeypad(render.HDKeypadOf{Was: hdValue("", 1, x.unit, 3), Min: x.lo, Max: x.hi})
		var d touchui.Drawer
		if k.Fill(&d); d.Rows[0].Options[0] != x.want {
			t.Errorf("%q, want %q", d.Rows[0].Options[0], x.want)
		}
	}
	k := render.NewHDKeypad(hdScalePad)
	if _, end := hdPress(k, render.HDPadDefault); !end.Default || end.Done {
		t.Errorf("Default gives %+v", end)
	}
	k, _ = hdPress(k, "V")
	was := k
	k, _ = hdPress(k, "7")
	if was.Fill(&touchui.Drawer{}); was == k {
		t.Error("a key changes the keypad that is being drawn")
	}
	var d touchui.Drawer
	if k.Fill(&d); d.Rows[0].Off != "" || d.Rows[0].Label != "7" {
		t.Errorf("after a key it says %q, %q", d.Rows[0].Off, d.Rows[0].Label)
	}
	for _, bad := range []struct {
		row string
		at  int
	}{{"", 0}, {"hd.keypad", 0}, {"hd.keypad.789", 3}, {"hd.keypad.789", -1}, {"hd.keypad.0", 2}, {"ch1.vdiv", 0}} {
		if n, end := k.Press(bad.row, bad.at); n != k || end != (render.HDTyped{}) {
			t.Errorf("%q %d did something", bad.row, bad.at)
		}
	}
	if k.Fill(&d); d.Rows[0].Label != "7" {
		t.Errorf("a tap beside the keys typed %q", d.Rows[0].Label)
	}
	if n := testing.AllocsPerRun(20, func() { k.Fill(&d) }); n > 0 {
		t.Errorf("filling the drawer takes %g allocations", n)
	}
}

// The hex keypad types an address, and bytes in pairs; it says what is wrong,
// and eight bytes fit with their key words in every typeface.
// TRLC-LINKS: REQ-DSO-324, REQ-DSO-401, REQ-DSO-403, REQ-DSO-409
func TestHDKeypadTypesHex(t *testing.T) {
	for _, x := range []struct {
		of      render.HDKeypadOf
		keys    string
		want    render.HDTyped
		refused string
	}{
		{hdAddressPad, "5 0 Set", render.HDTyped{Done: true, V: 0x50}, ""},
		{hdAddressPad, "8 0 Set", render.HDTyped{}, "Too large"},
		{hdAddressPad, "7 F F", render.HDTyped{}, "2 figures at most"},
		{hdAddressPad, "Set", render.HDTyped{}, "Type a figure first"},
		{hdAddressPad, "Any", render.HDTyped{Default: true}, ""},
		{hdAddressPad, "1 Delete 3 Set", render.HDTyped{Done: true, V: 3}, ""},
		{hdBytesPad, "5 5 ? ? A 0 Set", render.HDTyped{Done: true, Text: "55 ?? A0"}, ""},
		{hdBytesPad, "5 5 A Set", render.HDTyped{}, "A byte has two figures"},
		{hdBytesPad, strings.Repeat("D ", 16) + "Set", render.HDTyped{Done: true, Text: strings.TrimSpace(strings.Repeat("DD ", 8))}, ""},
		{hdBytesPad, "0 1 2 3 4 5 6 7 8 9 A B C D E F 0", render.HDTyped{}, "16 figures at most"},
	} {
		k, end := render.NewHDKeypad(x.of), render.HDTyped{}
		for key := range strings.FieldsSeq(x.keys) {
			k, end = hdPress(k, key)
		}
		var d touchui.Drawer
		if k.Fill(&d); end != x.want || d.Rows[0].Off != x.refused {
			t.Errorf("%s: %+v, %q; want %+v, %q", x.keys, end, d.Rows[0].Off, x.want, x.refused)
		}
		v, f := buck(func(v *touchui.View) { v.State.Drawer, v.Drawer = true, d })
		for face := range design.Typefaces {
			v.Typeface = face
			p := hdSee(v, f, hal.XRGB8888)
			for _, e := range append(p.faults(), hdDrawerSays(v, &p)...) {
				t.Errorf("%s, %s: %s", x.keys, design.Typefaces[face].Name, e)
			}
			if all := p.in(p.fr.Drawer); !strings.Contains(all, d.Rows[0].Label) || !strings.Contains(all, d.Rows[0].Options[0]) {
				t.Errorf("%s: the display says %s", x.keys, p.in(hdRowRects(v, &p.fr)[0]))
			}
		}
	}
}

// Whatever is pressed: what ends is within the limits, and what is shown is
// what ends.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-409
func FuzzHDKeypad(f *testing.F) {
	f.Add([]byte{12, 7, 30, 31})
	f.Fuzz(func(t *testing.T, keys []byte) {
		for _, of := range []render.HDKeypadOf{hdScalePad, hdDelayPad} {
			k := render.NewHDKeypad(of)
			rows := []string{"hd.keypad", "hd.keypad.789", "hd.keypad.456", "hd.keypad.123", "hd.keypad.0", "hd.keypad.unit", "hd.keypad.edit"}
			for _, b := range keys {
				next, x := k.Press(rows[int(b)%len(rows)], int(b)/len(rows)%5)
				if x.Done && (x.V < of.Min || x.V > of.Max || math.IsNaN(x.V)) {
					t.Fatalf("%g is not in %g to %g", x.V, of.Min, of.Max)
				}
				k = next
			}
		}
	})
}

// ---- colours ----

// Every word in a drawer can be read on what it stands on, in every skin; what
// is greyed is weaker, and still there.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-401, REQ-DSO-409
func TestHDDrawersCanBeRead(t *testing.T) {
	least, grey := 99.0, 99.0
	look := func(name string, v *touchui.View, f *sample.Frame) {
		for skin := range design.Skins {
			v.Skin = skin
			v.State.OwnColours = design.Skins[skin].OwnTraces()
			off := render.HDPalette(skin)["off"]
			p := hdSee(v, f, hal.XRGB8888)
			for _, x := range p.runs {
				if x.Ink.Empty() || !x.Ink.In(p.fr.Drawer) {
					continue
				}
				on := map[render.Color]int{}
				ground, most := render.Color(0), 0
				for _, y := range [2]int{x.Ink.Min.Y - 1, x.Ink.Max.Y} { // the lines above and below the word
					for at := x.Ink.Min.X; at < x.Ink.Max.X; at++ {
						c := p.sf.At(at, y)
						if on[c]++; on[c] > most {
							ground, most = c, on[c]
						}
					}
				}
				c := render.HDContrast(x.Color, ground)
				if x.Color == off {
					grey = min(grey, c)
					if c < 3 {
						t.Errorf("%s, %s: the greyed %q has a contrast of %.2f", name, design.Skins[skin].Name, x.S, c)
					}
					continue
				}
				floor := 4.5
				if len(x.S) == 1 && x.S >= "1" && x.S <= "4" { // a channel's number: bold, and design's floor for one
					floor = 3
				} else {
					least = min(least, c)
				}
				if c < floor {
					t.Errorf("%s, %s: %q has a contrast of %.2f", name, design.Skins[skin].Name, x.S, c)
				}
			}
		}
	}
	for i, rows := range hdKindSheets() {
		v, f := buck(func(v *touchui.View) {
			v.State.Drawer = true
			v.Channels[1].Clipped = i == 9
			v.Drawer = touchui.Drawer{ID: "test", Title: "Controls", Badge: "1", Colour: "c1", Rows: rows}
		})
		look(fmt.Sprintf("controls %d", i), v, f)
	}
	for _, s := range hdSceneList(t) {
		if slices.Contains([]string{"04_keypad", "keypad_refused", "06_undo", "07_trigger", "19_bus_i2c", "15_math"}, s.name) {
			v := *s.view
			look(s.name, &v, s.f)
		}
	}
	t.Logf("the weakest word has %.2f, the weakest greyed one %.2f", least, grey)
}

// ---- memory ----

// A steady picture of any drawer asks for no memory.
// TRLC-LINKS: REQ-DSO-416
func TestHDDrawersAllocateNothing(t *testing.T) {
	check := func(name string, v *touchui.View, f *sample.Frame) {
		for face := range design.Typefaces {
			v.Typeface = face
			sf, hd := render.NewImage32(&render.Metrics1024x600, hal.XRGB8888), &render.HD{}
			out := make([]gesture.Target, 0, render.HDTargets)
			draw := func() {
				hd.RenderHD(sf, f, v, true)
				out = hd.TargetsHD(v, out[:0])
			}
			draw()
			if n := testing.AllocsPerRun(3, draw); n > 0 {
				t.Errorf("%s, %s: %g allocations", name, design.Typefaces[face].Name, n)
			}
		}
	}
	for i, rows := range hdKindSheets() {
		v, f := buck(func(v *touchui.View) {
			v.State.Drawer = true
			v.Drawer = touchui.Drawer{ID: "test", Title: "Controls", Badge: "1", Colour: "c1", Rows: rows}
		})
		check(fmt.Sprintf("controls %d", i), v, f)
	}
	for _, s := range hdSceneList(t) {
		if s.view.State.Drawer {
			v := *s.view
			check(s.name, &v, s.f)
		}
	}
}
