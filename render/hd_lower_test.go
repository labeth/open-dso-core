// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"fmt"
	"image"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/panel"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// hdAnyList gives a view of the Bus or the Measure workspace a list by chance:
// packets of every bus, near together or a few, with errors, cut, few or many.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413, REQ-DSO-414
func hdAnyList(r *rand.Rand, v *touchui.View) {
	switch {
	case v.State.Focus || v.State.Print:
	case v.State.Workspace == touchui.Bus:
		hdAnyPackets(r, v)
	case v.State.Workspace == touchui.Measure:
		hdAnyTable(r, v)
	}
}

// hdAnyBytes are n bytes in one of the ways that numbers are written.
// TRLC-LINKS: REQ-DSO-413
func hdAnyBytes(r *rand.Rand, n, format int) string {
	l := make([]string, n)
	for i := range l {
		x := r.Intn(256)
		if l[i] = fmt.Sprintf("%02X", x); format == 1 && x >= 32 && x < 127 {
			l[i] = "'" + string(rune(x)) + "'"
		}
	}
	return strings.Join(l, " ")
}

// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413
func hdAnyPackets(r *rand.Rand, v *touchui.View) {
	b := &v.Bus
	if r.Intn(6) == 0 {
		b.Empty = "No bus is set up"
		if r.Intn(2) == 0 {
			b.Protocol, b.Empty = "MIL-STD-1553", "No packets in this record"
		}
		b.Actions = []touchui.Control{{Kind: touchui.Action, Label: "Auto-detect", Off: []string{"", "It is looking for the bus"}[r.Intn(2)]}}
		return
	}
	*b = touchui.BusList{Protocol: []string{"I²C", "UART", "MIL-STD-1553"}[r.Intn(3)], ErrorsOnly: r.Intn(3) == 0}
	n, base := 1+r.Intn(48), []int{0, 0, 90, 5000, 99_960}[r.Intn(5)]
	b.Total = base + n + r.Intn(2)*r.Intn(900)
	format, address, rw, layer := r.Intn(2), r.Intn(4), r.Intn(2) == 0, r.Intn(2) == 0
	wide := v.Window[1] - v.Window[0]
	at, long := v.Window[0]+(r.Float64()-.3)*wide, wide*[]float64{.7, .1, .003}[r.Intn(3)]
	for i := range n {
		if at >= 1 {
			break
		}
		num := base + i + 1
		p := touchui.BusRow{Num: num, At: hdValue("bus."+strconv.Itoa(num)+".at", (at-v.Trigger.At)/wide*10*v.Time.Div.V, "s", 4), Cell: len(b.Cells)}
		p.At.Stale = r.Intn(20) == 0
		p.Data = hdAnyBytes(r, r.Intn(17), format)
		p.Address = []string{"", hdAnyBytes(r, 1, 0), "RT" + strconv.Itoa(r.Intn(32)), "1ABCDEF0"}[address]
		if rw && address == 1 {
			p.Direction = []string{"read", "write"}[r.Intn(2)]
		}
		if layer {
			p.Meaning = [2]string{"24xx EEPROM", "write " + hdAnyBytes(r, r.Intn(20), 0) + " at 0x0020"}
		}
		if b.ErrorsOnly || r.Intn(4) == 0 {
			b.Errors++
			p.Error = []string{"No answer", "Wrong bit stuffing", "Wrong CRC"}[r.Intn(3)]
			if p.Data == "" {
				p.Meaning[1] = "no device at 0x51"
			}
		}
		if at >= 0 && r.Intn(12) > 0 {
			p.Part = [2]float64{at, at + long}
			cells := r.Intn(20)
			for k := range cells {
				w := long / float64(cells)
				b.Cells = append(b.Cells, touchui.BusCell{
					Text: hdAnyBytes(r, 1, format), Kind: touchui.CellKind(r.Intn(6)), Part: [2]float64{at + float64(k)*w, at + float64(k+1)*w},
				})
			}
		} else {
			p.At.V, p.At.Why = math.NaN(), "not in this record"
		}
		p.Next = len(b.Cells)
		b.Rows = append(b.Rows, p)
		at += long * (1 + r.Float64())
	}
	if len(b.Rows) == 0 {
		b.Total, b.Errors, b.Empty = 40, 0, "No packet has an error"
		b.ErrorsOnly = true
		return
	}
	b.Errors += r.Intn(2) * r.Intn(b.Total-len(b.Rows)+1)
	b.Chosen = 1 + r.Intn(len(b.Rows))
	v.Knobs.Set(b.Rows[b.Chosen-1].At.ID, touchui.Adjust)
	if r.Intn(5) == 0 {
		b.Cut = "Cut by the record's ends"
	}
	b.Actions = []touchui.Control{{Kind: touchui.Action, Label: "Trigger on W 50 00 20", On: r.Intn(2)}, {Kind: touchui.Action, Label: "Trigger on no answer", Off: []string{"", "It looks for bytes only"}[r.Intn(2)]}, {Kind: touchui.Action, Label: "Next like this"}}[r.Intn(3):]
	if r.Intn(2) == 0 {
		v.Time.Zoomed = v.Time.Div
		v.Time.Zoomed.ID = "time.zoomed"
	}
}

// TRLC-LINKS: REQ-DSO-401, REQ-DSO-414
func hdAnyTable(r *rand.Rand, v *touchui.View) {
	names := [][3]string{{"Frequency", "freq", "Hz"}, {"Peak-peak", "pkpk", "V"}, {"+Width", "pwid", "s"}, {"Amplitude", "ampl", "V"}, {"Overshoot", "ovsh", "%"}, {"Mean", "mean", "V"}}
	m := &v.Measure
	for range r.Intn(41) {
		k, ch := names[r.Intn(len(names))], strconv.Itoa(1+r.Intn(4))
		id := "meas." + ch + "." + k[1]
		x := (r.Float64()*2 - 1) * math.Pow(10, float64(r.Intn(8)-4))
		if k[2] != "V" {
			x = math.Abs(x)
		}
		val := func(end string, f float64) touchui.Value { return hdValue(id+end, x*f, k[2], 5) }
		row := touchui.MeasureRow{ID: id, Name: k[0], Colour: "c" + ch, Now: val("", 1), Mean: val(".mean", 1.01), Minimum: val(".min", .9), Maximum: val(".max", 1.1), Spread: val(".dev", .01)}
		row.Now.Stale = r.Intn(9) == 0
		if r.Intn(4) == 0 {
			row.Now = hdNone(id, k[2], []string{"not periodic", "needs a faster time/div", "no full record"}[r.Intn(3)])
			if r.Intn(2) == 0 {
				row.Mean, row.Minimum = hdNone(id+".mean", k[2], "no signal"), hdNone(id+".min", k[2], "no signal")
				row.Maximum, row.Spread = hdNone(id+".max", k[2], "no signal"), hdNone(id+".dev", k[2], "no signal")
			}
		}
		m.Rows = append(m.Rows, row)
	}
	m.Captures = uint64(r.Intn(3)) * uint64(r.Intn(1e7))
	m.Actions = []touchui.Control{{Kind: touchui.Action, Label: "Remove"}, {Kind: touchui.Action, Label: "Reset statistics"}, {Kind: touchui.Action, Label: "Add"}}
	if len(m.Rows) == 0 {
		m.Actions[0].Off, m.Actions[1].Off = "Nothing is measured", "Nothing is measured"
		return
	}
	m.Chosen = 1 + r.Intn(len(m.Rows))
	c := &m.Rows[m.Chosen-1]
	v.Knobs.Set(c.ID, touchui.Adjust)
	a := v.Window[0] + (r.Float64()*1.4-.2)*(v.Window[1]-v.Window[0])
	b := a + []float64{0, .01, .3, 2}[r.Intn(4)]*(v.Window[1]-v.Window[0])
	lo, hi := r.Float64()*10-5, r.Float64()*10-5
	switch r.Intn(4) {
	case 0:
	case 1:
		v.Marks = append(v.Marks, touchui.Mark{Text: c.Name, Value: c.Now, Colour: c.Colour, From: [2]float64{a, lo}, To: [2]float64{b, hi}})
	case 2:
		v.Marks = append(v.Marks, touchui.Mark{Text: c.Name, Value: c.Now, Colour: c.Colour, From: [2]float64{a, lo}, To: [2]float64{b, lo}})
	default:
		for i, y := range [2]float64{max(lo, hi), min(lo, hi)} {
			v.Marks = append(v.Marks, touchui.Mark{Text: []string{"Maximum", "Minimum"}[i], Value: c.Now, Colour: c.Colour, Axis: touchui.LevelAxis, From: [2]float64{0, y}, To: [2]float64{1, y}})
		}
	}
}

// Lists by chance, in every typeface: every text fits, lies on no other and
// under no sign; no byte and no number is cut within; every key and row stands
// where a finger meets it.
// TRLC-LINKS: REQ-DSO-324, REQ-DSO-401, REQ-DSO-410, REQ-DSO-411, REQ-DSO-413, REQ-DSO-414
func TestHDListsFit(t *testing.T) {
	r := rand.New(rand.NewSource(12))
	for i := range 600 {
		v, f := hdAnyView(r)
		if v.State.Focus || v.State.Print || v.State.Workspace != touchui.Bus && v.State.Workspace != touchui.Measure {
			continue
		}
		v.Typeface = i % len(design.Typefaces)
		p := hdSee(v, f, hal.XRGB8888)
		for _, x := range p.faults() {
			t.Errorf("view %d: %s", i, x)
		}
		hdListTruth(t, fmt.Sprintf("view %d", i), v, &p)
	}
}

// hdListTruth holds a list as it is drawn against its view.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-413, REQ-DSO-414
func hdListTruth(t *testing.T, name string, v *touchui.View, p *hdSeen) {
	t.Helper()
	l := p.fr.List
	if l.Empty() {
		return
	}
	for _, x := range p.runs { // a run of hex breaks nowhere but at its end, after a whole byte
		if strings.HasSuffix(x.S, " ") && x.Ink.In(l) {
			for w := range strings.FieldsSeq(x.S) {
				if len(w) == 1 && (w[0] >= '0' && w[0] <= '9' || w[0] >= 'A' && w[0] <= 'F') {
					t.Errorf("%s: %q is cut within a byte", name, x.S)
				}
			}
		}
	}
	head := p.in(image.Rect(l.Min.X, l.Min.Y, l.Max.X, l.Min.Y+touchui.ListHeadH))
	has := func(want string) {
		if !strings.Contains(head, want) {
			t.Errorf("%s: the header says %q, not %q", name, head, want)
		}
	}
	rows, chosen := len(v.Measure.Rows), v.Measure.Chosen
	if v.State.Workspace == touchui.Bus {
		rows, chosen = len(v.Bus.Rows), v.Bus.Chosen
		if chosen > 0 {
			has(fmt.Sprintf("Packet %d of %d|", v.Bus.Rows[chosen-1].Num, v.Bus.Total))
		}
		if v.Bus.Errors == 1 {
			has("1 error|")
		} else if v.Bus.Errors > 1 {
			has(fmt.Sprintf("%d errors|", v.Bus.Errors))
		}
	} else if chosen > 0 {
		has(fmt.Sprintf("Row %d of %d|", chosen, rows))
	}
	if chosen == 0 {
		return
	}
	if touchui.ListRowBox(&p.fr, v, chosen).Dy() < touchui.ListRowH(v.State.Workspace, true)-5 {
		t.Errorf("%s: row %d is chosen and not in sight", name, chosen)
	}
	targets := map[string]image.Rectangle{}
	for _, g := range p.hd.TargetsHD(v, nil) {
		if g.Area == gesture.Button {
			targets[g.ID] = g.R
		}
	}
	for i, ct := range touchui.ListActions(v) {
		k := touchui.ListKey(&p.fr, v, i)
		if targets[touchui.TargetsAct[i]] != k {
			t.Errorf("%s: key %q is at %v, its target at %v", name, ct.Label, k, targets[touchui.TargetsAct[i]])
		}
		if k.Empty() {
			continue
		}
		if says := strings.ReplaceAll(p.in(k), "|", " "); strings.TrimSpace(says) != ct.Label {
			t.Errorf("%s: key %q says %q", name, ct.Label, says)
		}
	}
	for n := touchui.ListFirst(&p.fr, v); n <= rows; n++ {
		b := touchui.ListRowBox(&p.fr, v, n)
		if b.Dy() < touchui.ListRowH(v.State.Workspace, n == chosen)-5 {
			break
		}
		says := p.in(b)
		if v.State.Workspace == touchui.Bus {
			q := &v.Bus.Rows[n-1]
			want := strconv.Itoa(q.Num)
			if q.Num < 10 {
				want = "0" + want
			}
			if !strings.Contains("|"+says, "|"+want+"|") {
				t.Errorf("%s: row %d of packet %s says %q", name, n, want, says)
			}
			for _, x := range []string{q.Address, q.Direction, q.Error} {
				if x != "" && !strings.Contains(says, x+"|") {
					t.Errorf("%s: row %d does not say %q: %s", name, n, x, says)
				}
			}
			continue
		}
		q := &v.Measure.Rows[n-1]
		if !strings.Contains(says, q.Name+"|") || q.Now.Why != "" && !strings.Contains(says, q.Now.Why+"|") {
			t.Errorf("%s: row %d is %s, %s: %s", name, n, q.Name, q.Now.Why, says)
		}
	}
}

// The texts of the lists can be read in every skin on their grounds.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-401, REQ-DSO-413, REQ-DSO-414
func TestHDListsInEverySkin(t *testing.T) {
	for _, s := range hdSceneList(t) {
		if w := s.view.State.Workspace; w != touchui.Bus && w != touchui.Measure {
			continue
		}
		for skin := range design.Skins {
			v := *s.view
			v.Skin = skin
			p := hdSee(&v, s.f, hal.XRGB8888)
			for _, x := range p.runs {
				if x.Ink.Empty() || !x.Ink.In(p.fr.List.Union(p.fr.Lane)) {
					continue
				}
				ground := p.sf.At(x.Ink.Min.X-3, (x.Ink.Min.Y+x.Ink.Max.Y)/2)
				least := 4.5
				if s := hdOffLabel(&v, x.S); s {
					least = 2 // a key that cannot be used
				}
				if got := render.HDContrast(x.Color, ground); got < least {
					t.Errorf("%s, %s: %q has a contrast of %.2f", design.Skins[skin].Name, s.name, x.S, got)
				}
			}
		}
	}
}

// hdOffLabel reports a text that is of a key that cannot be used.
// TRLC-LINKS: REQ-DSO-413
func hdOffLabel(v *touchui.View, s string) bool {
	for _, ct := range touchui.ListActions(v) {
		if ct.Off != "" && strings.Contains(ct.Label, s) {
			return true
		}
	}
	return false
}

// hdSynthBus is a record of a protocol's traffic, three times over, as an
// 8-bit scope reads it. hurt destroys a stretch of it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413
func hdSynthBus(t *testing.T, s synth.Spec, hurt bool, seq uint64) *sample.Frame {
	t.Helper()
	b, err := synth.Make(s, 0)
	if err != nil {
		t.Fatal(err)
	}
	idle := b.Period / 10
	if b.Continuous {
		idle = 0
	}
	n := 0 // three times over at the least, and as long as a time/div is
	tdiv := 0.
	for e := -9; n == 0; e++ {
		for _, k := range [3]float64{1, 2, 5} {
			if tdiv = k * math.Pow(10, float64(e)); n == 0 && 10*tdiv >= (b.Period+idle)*3 {
				n = int(math.Round(10 * tdiv * b.NaturalSR))
				break
			}
		}
	}
	f := &sample.Frame{
		Seq: seq, WinPoints: n, TriggerAt: float64(n) / 2, SourcePtp: 150, SampleS: 1 / b.NaturalSR, CaptureS: 1 / b.NaturalSR, Depth: n, Content: sample.RawFullRate,
		Snapshot: sample.Settings{TdivS: tdiv}, Status: sample.Status{Triggered: true},
	}
	for ch := range 2 {
		c := make([]uint8, n)
		if ch < len(b.Lines) {
			w := b.Lines[ch].Wave(b.Period + idle)
			for i := range c {
				c[i] = uint8(math.Round(56 + 144*w.At(float64(i)/b.NaturalSR)))
			}
		}
		if hurt {
			for i := n / 2; i < n/2+n/200+1; i++ {
				c[i] = 256 - 1 - c[i]
			}
		}
		f.Traces = append(f.Traces, sample.Trace{Ch: ch, Codes8: c, Valid: n, CodesPerDiv: 25, Format: sample.CodeFormat{Storage: sample.U8, Bits: 8, Mid: sample.Mid8}, Scale: sample.Scale{Zero: sample.Mid8, PerCode: .02}})
	}
	return f
}

// Every decoder's traffic, through the panel onto the screen, in every
// typeface: beside a drawer and without, about the packet and whole, with the
// errors only: every text fits, and lane, list, header, dock and head agree.
// TRLC-LINKS: REQ-DSO-324, REQ-DSO-401, REQ-DSO-403, REQ-DSO-410, REQ-DSO-413, REQ-DSO-416
func TestHDDrawsEveryBus(t *testing.T) {
	ui, _, _ := hdRunDemo(t)
	for _, down := range []bool{true, false} {
		ui.Input(hal.InputEvent{Source: hal.FromPanel, Kind: hal.KeyEvent, Key: "f2", Down: down})
	}
	if _, err := ui.EnableHD(panel.HDOptions{}); err != nil {
		t.Fatal(err)
	}
	listed, bad, told, seq := 0, 0, 0, uint64(100)
	for _, pr := range synth.Protocols() {
		spec := synth.Variants(pr.Proto)[0]
		id := framecalc.ProtoOf(pr.Proto)
		if r := ui.SheetSet("bus.protocol", id, ""); !r.OK {
			t.Errorf("%s: %s", pr.Proto, r.Error)
			continue
		}
		had := 0
		for _, hurt := range []bool{false, true} {
			seq++
			f := hdSynthBus(t, spec, hurt, seq)
			if r := ui.SheetSet("time.tdiv", f.Snapshot.TdivS, ""); !r.OK {
				t.Logf("%s: time/div %g: %s", spec, f.Snapshot.TdivS, r.Error)
			}
			ui.OnFrame(f)
			for k := range 6 {
				u, v := &panel.HDState{Frame: f, Layout: touchui.LayoutOf}, &touchui.View{}
				u.Near.On, u.ErrorsOnly = k%2 == 1, k == 4
				if k >= 2 && k < 5 {
					u.Drawer, u.Page = "bus", k-1
				}
				if k == 5 {
					u.Split[touchui.Bus] = 600 // as much trace, and as few rows, as there can be
				}
				ui.HDView(v, u)
				v.Typeface = (k + id) % len(design.Typefaces)
				p := hdSee(v, f, hal.XRGB8888)
				name := fmt.Sprintf("%s, hurt %t, %d", spec, hurt, k)
				for _, x := range p.faults() {
					t.Errorf("%s: %s", name, x)
				}
				hdListTruth(t, name, v, &p)
				if v.Time.Div.V == f.Snapshot.TdivS && k != 5 { // else the engine has not followed: a low plot has too few numbers
					hdTruth(t, name, v, &p)
					told++
				}
				had = max(had, len(v.Bus.Rows))
				bad += v.Bus.Errors
				if *hdLook != "" && k < 2 {
					if err := os.WriteFile(filepath.Join(*hdLook, fmt.Sprintf("bus_%s_%t_%d.png", pr.Proto, hurt, k)), render.EncodePNG(p.sf), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
		if had > 0 {
			listed++
		}
	}
	t.Logf("%d of %d protocols listed, %d errors, %d rulers", listed, len(synth.Protocols()), bad, told)
	if listed < len(synth.Protocols())*3/4 || bad == 0 || told < 100 {
		t.Error("too few to say anything")
	}
}

// Every measurement of two channels, chosen in turn, of signals of every kind:
// table, marks on the trace, header and dock in every typeface.
// TRLC-LINKS: REQ-DSO-324, REQ-DSO-401, REQ-DSO-403, REQ-DSO-410, REQ-DSO-411, REQ-DSO-414
func TestHDDrawsEveryMeasurement(t *testing.T) {
	ui, _, _ := hdRunDemo(t)
	for _, down := range []bool{true, false} {
		ui.Input(hal.InputEvent{Source: hal.FromPanel, Kind: hal.KeyEvent, Key: "f4", Down: down})
	}
	if _, err := ui.EnableHD(panel.HDOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"freq", "pkpk", "period", "duty", "rise", "fall", "pwid", "nwid", "ampl", "max", "min", "top", "base", "mean", "rms", "acrms", "ovsh", "prsh"} {
		if r := ui.SheetSet("meas."+id, 3, ""); !r.OK {
			t.Fatalf("%s: %s", id, r.Error)
		}
	}
	const n = 20000
	r := rand.New(rand.NewSource(14))
	shapes := map[string]func(i int) float64{
		"sine":   func(i int) float64 { return 60 * math.Sin(float64(i)/300) },
		"square": func(i int) float64 { return 50 - 100*float64(i/400%2) },
		"slow":   func(i int) float64 { return 50 * min(max(math.Sin(float64(i)/3000)*3, -1), 1) },
		"burst":  func(i int) float64 { return float64(i/4000%2) * 40 * math.Sin(float64(i)/20) },
		"pulse":  func(i int) float64 { return 90*float64(max(1-i%7000, 0)) - 20 },
		"dc":     func(int) float64 { return 30 },
		"noise":  func(int) float64 { return r.NormFloat64() * 2 },
		"clip":   func(i int) float64 { return min(max(300*math.Sin(float64(i)/500), -128), 127) },
	}
	marked := 0
	for name, shape := range shapes {
		f := &sample.Frame{
			Seq: uint64(1000 + marked), WinPoints: n, TriggerAt: n / 2, SampleS: 1e-7, CaptureS: 1e-7, Depth: n, Content: sample.RawFullRate,
			Snapshot: sample.Settings{TdivS: n * 1e-8}, Status: sample.Status{Triggered: true},
		}
		for ch := range 2 {
			c := make([]uint8, n)
			for i := range c {
				c[i] = uint8(128 + math.Round(shape(i)/float64(1+ch)))
			}
			f.Traces = append(f.Traces, sample.Trace{Ch: ch, Codes8: c, Valid: n, CodesPerDiv: 25, Format: sample.Format8, Scale: sample.Scale{Zero: sample.Mid8, PerCode: .02}})
		}
		for range 3 { // statistics of three captures
			f.Seq++
			ui.OnFrame(f)
		}
		u, v := &panel.HDState{Frame: f, Layout: touchui.LayoutOf}, &touchui.View{}
		ui.SheetSet("time.tdiv", f.Snapshot.TdivS, "")
		for k := 0; ; k++ {
			ui.HDView(v, u)
			if v.State.Workspace != touchui.Measure {
				t.Fatalf("the workspace is %d", v.State.Workspace)
			}
			if k >= len(v.Measure.Rows) {
				break
			}
			u.Measure = v.Measure.Rows[k].ID
			u.Drawer = []string{"", "", "readings.1"}[k%3]
			ui.HDView(v, u)
			v.Typeface = k % len(design.Typefaces)
			p := hdSee(v, f, hal.XRGB8888)
			what := name + ", " + u.Measure
			for _, x := range p.faults() {
				t.Errorf("%s: %s", what, x)
			}
			hdListTruth(t, what, v, &p)
			hdTruth(t, what, v, &p)
			row := &v.Measure.Rows[k]
			if row.Now.Why != "" && len(v.Marks) > 0 {
				t.Errorf("%s: no value (%s), and marks for it", what, row.Now.Why)
			}
			for _, m := range v.Marks {
				marked++
				if m.From[0] >= v.Window[0] && m.From[0] <= v.Window[1] && m.From[1] > -3.9 && m.From[1] < 3.9 && !strings.Contains(p.in(p.fr.Plot), m.Text+"|") {
					t.Logf("%s: no room on the plot for the name %q", what, m.Text)
				}
			}
			if *hdLook != "" {
				if err := os.WriteFile(filepath.Join(*hdLook, "meas_"+name+"_"+u.Measure+".png"), render.EncodePNG(p.sf), 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if marked < 100 {
		t.Errorf("only %d marks", marked)
	}
}
