// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"image"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/analysis"
	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/decode/synth"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// decodes sets the decoder as a detection found the bus.
// TRLC-LINKS: REQ-DSO-413
func (r *hdRig) decodes(res *decode.Result) {
	c := r.c
	c.mu.Lock()
	defer c.mu.Unlock()
	c.decProto, c.decBaud = framecalc.ProtoOf(res.Proto), res.Baud
	c.decChA, c.decChB = res.Roles.ChA, res.Roles.ChB
	c.decCPOL, c.decCPHA, c.decLSB = res.Roles.CPOL, res.Roles.CPHA, !res.Roles.MSB
	c.decParity, c.decInv, c.decBits = res.Parity, res.Inverted, res.FrameBits
}

// hdBusRecord is two lines' codes as a record.
// TRLC-LINKS: REQ-DSO-413
func hdBusRecord(c1, c2 []uint8, sampleS float64) *sample.Frame {
	return (&twoLineFrame{c1: c1, c2: c2, sampleS: sampleS}).frame()
}

// all walks the whole list, one choice after the other, and gives every row
// with its cells. It checks each view on the way.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func (r *hdRig) all(name string) (rows []touchui.BusRow, cells [][]touchui.BusCell) {
	r.t.Helper()
	v := r.fill()
	total := choose(v.Bus.ErrorsOnly, v.Bus.Errors, v.Bus.Total)
	seen := map[int]bool{}
	for k := 0; len(rows) < total && k <= total; k++ {
		for _, x := range v.Bus.Rows {
			if !seen[x.Num] {
				seen[x.Num] = true
				x.Address, x.Data, x.Meaning[1] = strings.Clone(x.Address), strings.Clone(x.Data), strings.Clone(x.Meaning[1])
				rows, cells = append(rows, x), append(cells, slices.Clone(v.Bus.Cells[x.Cell:x.Next]))
			}
		}
		last := v.Bus.Rows[len(v.Bus.Rows)-1].Num
		r.c.amu.Lock()
		r.c.ana.list.Select(last - 1)
		r.c.amu.Unlock()
		v = r.fill()
		r.agrees(name)
	}
	return rows, cells
}

// agrees holds that what the Bus workspace says in several places is one
// thing: list, header, dock cell, lane, plot.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func (r *hdRig) agrees(name string) {
	r.t.Helper()
	t, v := r.t, &r.v
	checkView(t, name, v)
	b := &v.Bus
	k := b2ic(v.Extra.Values[0].Label == "") // the rate stands first
	if v.Extra.Values[k].Label != "Packets" || v.Extra.Values[k+1].Label != "Errors" {
		t.Fatalf("%s: the dock says %+v", name, v.Extra.Values)
	}
	if b.Total > 0 && (v.Extra.Values[k].Value.V != float64(b.Total) || v.Extra.Values[k+1].Value.V != float64(b.Errors)) || v.Extra.Bad != (b.Errors > 0) {
		t.Errorf("%s: the dock says %+v, the list %d and %d", name, v.Extra.Values, b.Total, b.Errors)
	}
	if (b.Chosen == 0) != (len(b.Rows) == 0) || (len(b.Rows) == 0) != (b.Empty != "") {
		t.Errorf("%s: chosen %d of %d rows, %q", name, b.Chosen, len(b.Rows), b.Empty)
	}
	n := float64(max(framecalc.Valid(r.f), 1))
	for i := range b.Rows {
		x := &b.Rows[i]
		if x.Part == ([2]float64{}) {
			if x.At.Why == "" || x.Next != x.Cell {
				t.Errorf("%s: packet %d is not in the record and has a time or cells: %+v", name, x.Num, x)
			}
			continue
		}
		if p := v.Trigger.At + x.At.V/(r.f.SampleS*n); math.Abs(p-x.Part[0]) > 1e-9 {
			t.Errorf("%s: packet %d is at %g, its time says %g", name, x.Num, x.Part[0], p)
		}
		bad := 0
		at := x.Part[0] - 1/n
		for _, c := range b.Cells[x.Cell:x.Next] {
			if c.Part[0] < at-1.5/n || c.Part[1] > x.Part[1]+1/n+(x.Part[1]-x.Part[0])*.2 || c.Part[1] < c.Part[0] {
				t.Errorf("%s: packet %d at %v has the cell %+v after %g", name, x.Num, x.Part, c, at)
			}
			at = c.Part[0]
			bad += b2ic(c.Kind == touchui.CellBad || c.Kind == touchui.CellNoAnswer)
		}
		if x.Error == "" && bad > 0 {
			t.Errorf("%s: packet %d has no error in the list and %d in the lane", name, x.Num, bad)
		}
		if (x.Error == "No answer" || x.Error == "Byte error") && r.c.snap().decProto == framecalc.ProtoI2C && bad == 0 {
			t.Errorf("%s: packet %d has the error %q in the list only", name, x.Num, x.Error)
		}
		if t.Failed() {
			return
		}
	}
	if r.u.Near.On && b.Chosen > 0 {
		if p := b.Rows[b.Chosen-1].Part; p != ([2]float64{}) && r.u.Near.Step == 0 && r.u.Near.Pan == 0 &&
			(p[0] < v.Window[0]-1/n || p[1] > v.Window[1]+1/n) {
			t.Errorf("%s: packet %d at %v is not in the window %v", name, b.Rows[b.Chosen-1].Num, p, v.Window)
		}
	}
}

// counts holds list and summaries against the packets of the decode itself:
// the whole ones and those the record cuts, which it counts.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func (r *hdRig) counts(name string) {
	t := r.t
	t.Helper()
	s := r.c.snap()
	res := framecalc.Decode(r.f, decodeParamsOf(s))
	var all []Packet
	whole, cuts := 0, 0
	if !res.OK { // the decoder does not vouch for what it saw
		res.Spans = nil
	}
	for _, p := range analysis.Packets(res, framecalc.Valid(r.f)) {
		whole += b2ic(p.Complete)
		all = append(all, p)
	}
	want, isCut := all, whole == 0 && len(all) > 0
	if whole > 0 { // of a cut one there is something to show
		want = slices.DeleteFunc(all, func(p Packet) bool { return !p.Complete && len(p.Bytes) == 0 && !p.HasAddr })
	}
	cuts = len(want) - whole
	r.u.ErrorsOnly = false
	v := r.fill()
	r.agrees(name)
	if len(want) == 0 && v.Bus.Total > 0 {
		r.clk.advance(hdOldAfter)
		v = r.fill()
	}
	if len(want) == 0 && v.Bus.Total > 0 { // nothing in this record: the last packets there were, as old ones
		for _, x := range v.Bus.Rows {
			if !x.At.Stale || x.Part != ([2]float64{}) {
				t.Errorf("%s: packet %+v of an older record is not marked", name, x)
			}
		}
		if !v.Extra.Values[0].Value.Stale || !v.Extra.Values[1].Value.Stale {
			t.Errorf("%s: the dock counts an older record's packets: %+v", name, v.Extra.Values)
		}
		return
	}
	if v.Bus.Total != len(want) || (v.Bus.Cut != "") != (cuts > 0) || !isCut && cuts > 0 && v.Bus.Cut != itoa(cuts)+" cut" {
		t.Fatalf("%s: %d packets listed (cut %q), the decode has %d whole and %d cut", name, v.Bus.Total, v.Bus.Cut, whole, cuts)
	}
	if isCut { // the pieces are listed, and none can be chosen
		return
	}
	rows, cells := r.all(name)
	errs := 0
	for i, x := range rows {
		p := &want[x.Num-1]
		errs += b2ic(x.Error != "")
		if (x.Error != "") != (p.Err != "" || slices.Contains(p.ByteErr, true)) {
			t.Errorf("%s: packet %d: error %q, the decode has %q %v", name, x.Num, x.Error, p.Err, p.ByteErr)
		}
		var data []string
		for _, y := range p.Bytes {
			data = append(data, fmt.Sprintf("%02X", y))
		}
		if len(data) > hdRowBytes {
			data = append(data[:hdRowBytes], "…")
		}
		if x.Data != strings.Join(data, " ") {
			t.Errorf("%s: packet %d reads %q, its bytes are %v", name, x.Num, x.Data, data)
		}
		if s.decProto == framecalc.ProtoI2C || s.decProto == framecalc.ProtoSPI {
			var lane []string
			for _, c := range cells[i] {
				if c.Kind == touchui.CellData {
					lane = append(lane, c.Text)
				}
			}
			if len(lane) > hdRowBytes {
				lane = append(lane[:hdRowBytes], "…")
			}
			if strings.Join(lane, " ") != x.Data {
				t.Errorf("%s: packet %d reads %q in the list and %q in the lane", name, x.Num, x.Data, lane)
			}
		}
	}
	if len(rows) != v.Bus.Total || errs != v.Bus.Errors {
		t.Errorf("%s: %d rows with %d errors, the header says %d and %d", name, len(rows), errs, v.Bus.Total, v.Bus.Errors)
	}
	r.u.ErrorsOnly = true
	if r.fill(); r.v.Bus.Errors != errs {
		t.Errorf("%s: %d errors, %d with errors only", name, errs, r.v.Bus.Errors)
	}
	only, _ := r.all(name + ", errors only")
	if len(only) != errs || slices.ContainsFunc(only, func(x touchui.BusRow) bool { return x.Error == "" }) {
		t.Errorf("%s: errors only lists %d of %d", name, len(only), errs)
	}
	r.u.ErrorsOnly = false
}

// Every decoder, with traffic made for it: whole, cut at the record's start,
// with stretches of the line destroyed, with a long silence in it. The list,
// its header, the dock and the lane say the same of it, and what the decode
// holds.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func TestHDBusSaysOneThing(t *testing.T) {
	rnd := rand.New(rand.NewPCG(12, 413))
	r := newHDRig(t)
	r.c.hd.Store(&HD{c: r.c})
	r.workspace(touchui.Bus)
	protos, found, faults := map[string]bool{}, map[string]bool{}, 0
	for _, p := range synth.Protocols() {
		protos[p.Proto] = true
		for k, spec := range synth.Variants(p.Proto) {
			if testing.Short() && k > 0 {
				break
			}
			c1, c2, sampleS, _ := synthRecord(t, spec, 3)
			res, _ := decode.AutodetectFast(c1, c2, sampleS, "hex")
			if res.Proto != p.Proto {
				continue // another name is as good for this one; the decode's own tests say which
			}
			r.decodes(&res)
			for _, way := range []string{"whole", "cut", "damaged", "burst"} {
				a, b := slices.Clone(c1), slices.Clone(c2)
				switch way {
				case "cut":
					n := len(a) / 3 * (1 + rnd.IntN(8)) / 10
					a, b = a[n:], b[n:]
				case "damaged":
					for range 3 {
						i := rnd.IntN(len(a))
						for j := i; j < min(i+len(a)/150+1, len(a)); j++ {
							a[j] = choose(a[i] > 128, uint8(56), 200)
						}
					}
				case "burst":
					quiet, quiet2 := slices.Repeat([]uint8{a[0]}, len(a)), slices.Repeat([]uint8{b[0]}, len(b))
					a, b = slices.Concat(a, quiet, a), slices.Concat(b, quiet2, b)
				}
				name := fmt.Sprintf("%s, %s", spec, way)
				r.u.Near = hdNear{On: rnd.IntN(2) == 0}
				r.put(hdBusRecord(a, b, sampleS))
				r.counts(name)
				if r.v.Bus.Total > 0 {
					found[p.Proto] = true
				}
				faults += r.v.Bus.Errors
				if t.Failed() {
					return
				}
			}
		}
	}
	if len(found) < len(protos)*3/4 || faults < 10 {
		t.Errorf("packets of %d of %d protocols, %d errors: too few to say anything", len(found), len(protos), faults)
	}
}

// A clocked bus's rate stands in the dock as it was measured on the clock; a
// UART's speed is a setting, and is not passed off as a measurement.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func TestHDBusRateIsMeasured(t *testing.T) {
	r := newHDRig(t)
	r.workspace(touchui.Bus)
	set(t, r.c, "bus.protocol", "I2C")
	v := r.put(i2cEEPROMFrame())
	if x := v.Extra.Values[0]; x.Value.ID != "bus.rate" || x.Value.Unit != "bit/s" || math.Abs(x.Value.V-100e3) > 5e3 || v.Extra.Values[1].Label != "Packets" {
		t.Errorf("I2C: %+v", v.Extra)
	}
	set(t, r.c, "bus.protocol", "UART")
	set(t, r.c, "bus.baud", "115200")
	if v = r.put(uartFrame([]string{"hello", "abc"}, 115200, 1e-3, 1e-6, 20000)); v.Extra.Values[0].Label != "Packets" {
		t.Errorf("UART: %+v", v.Extra)
	}
}

// hdNoAnswer is an I2C record: writes of 00 20 A5 5A to 50 that are answered,
// and one to 51 that is not, a round every five messages.
// TRLC-LINKS: REQ-DSO-413
func hdNoAnswer(rounds int) *sample.Frame {
	const bt, dt = 10e-6, .5e-6
	n := int(float64(rounds)*5*(6*9+12)*bt/dt) + 400
	f := &twoLineFrame{c1: make([]uint8, n), c2: make([]uint8, n), sampleS: dt}
	bit := func(b bool) { f.seg(false, b, bt/2); f.seg(true, b, bt/2) }
	send := func(v int, nak bool) {
		for k := 7; k >= 0; k-- {
			bit(v>>k&1 == 1)
		}
		bit(nak)
	}
	f.seg(true, true, 5*bt)
	for k := range rounds * 5 {
		f.seg(true, false, bt/2)
		if k%5 == 3 {
			send(0x51<<1, true)
		} else {
			send(0x50<<1, false)
			for _, v := range []int{0, 0x20 + k%5, 0xA5, 0x5A} {
				send(v, false)
			}
		}
		f.seg(false, false, bt/2)
		f.seg(true, false, bt/2)
		f.seg(true, true, 6*bt)
	}
	for f.t < float64(n)*dt {
		f.seg(true, true, bt)
	}
	x := f.frame()
	x.Snapshot.TdivS = 0 // it says no time/div: a record of the settings now
	return x
}

// newBusHand is a hand at the Bus workspace with hdNoAnswer on the screen.
// TRLC-LINKS: REQ-DSO-413
func newBusHand(t *testing.T) *hdHand {
	t.Helper()
	r := newHDHand(t)
	set(t, r.c, "bus.protocol", "I2C")
	r.tap(touchui.TargetsHead[touchui.Bus])
	r.h.closeAll()
	r.show(hdNoAnswer(4))
	r.draw()
	if b := &r.v.Bus; b.Total != 20 || b.Errors != 4 {
		t.Fatalf("%d packets, %d errors, %q", b.Total, b.Errors, b.Empty)
	}
	return r
}

// chosen is the packet that is chosen, 0 none.
// TRLC-LINKS: REQ-DSO-413
func (r *hdHand) chosen() int {
	if r.v.Bus.Chosen == 0 {
		return 0
	}
	return r.v.Bus.Rows[r.v.Bus.Chosen-1].Num
}

// touch taps a place on the screen.
// TRLC-LINKS: REQ-DSO-413
func (r *hdHand) touch(at image.Point) {
	r.finger(0, at, true, true)
	r.later(50_000_000)
	r.finger(0, at, false, false)
	r.later(400_000_000)
}

// A packet is one selection from three sides: its row, its bytes in the lane,
// its trace. The plot goes to it; the trigger, the record and the list's times
// stay (T2).
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-405, REQ-DSO-413
func TestHDPacketFromThreeSides(t *testing.T) {
	r := newBusHand(t)
	at, tdiv, times := r.v.Trigger.At, r.v.Time.Div.V, map[int]float64{}
	for _, x := range r.v.Bus.Rows {
		times[x.Num] = x.At.V
	}
	whole := r.v.Window
	place := func(num, y int) image.Point {
		x := r.v.Bus.Rows[num-1].Part
		f := touchui.LayoutOf(r.v.State)
		mid := ((x[0]+x[1])/2 - r.v.Window[0]) / (r.v.Window[1] - r.v.Window[0])
		return image.Pt(f.Plot.Min.X+int(mid*float64(f.Plot.Dx())), y)
	}
	check := func(how string, num int) {
		t.Helper()
		if r.draw(); r.chosen() != num {
			t.Fatalf("%s: packet %d is chosen, not %d: %s", how, r.chosen(), num, r.says())
		}
		p := r.v.Bus.Rows[r.v.Bus.Chosen-1].Part
		if w := r.v.Window; p[0] < w[0] || p[1] > w[1] || w[1]-w[0] > (whole[1]-whole[0])/2 {
			t.Errorf("%s: the plot shows %v, the packet is at %v", how, w, p)
		}
		if r.v.Trigger.At != at || r.v.Time.Div.V != tdiv {
			t.Errorf("%s: the trigger or the time/div has moved", how)
		}
		for _, x := range r.v.Bus.Rows {
			if x.At.V != times[x.Num] {
				t.Errorf("%s: packet %d is at %g now, not %g", how, x.Num, x.At.V, times[x.Num])
			}
		}
		want := v2div(r.v.Window, whole, tdiv)
		if z := r.v.Time.Zoomed; z.ID != hdZoomedID || math.Abs(z.V-want) > 1e-9*want {
			t.Errorf("%s: the head says %+v, the plot shows %g a division", how, z, want)
		}
		mid := ((r.v.Window[0]+r.v.Window[1])/2 - at) * r.h.scr.seconds
		if d := r.v.Time.Delay; d.ID != hdNearID || math.Abs(d.V-mid) > 1e-9 {
			t.Errorf("%s: the head says %+v, the middle is at %g", how, d, mid)
		}
	}
	f := touchui.LayoutOf(r.v.State)
	b := touchui.ListRowBox(&f, &r.v, r.v.Bus.Chosen+2)
	row := r.v.Bus.Rows[r.v.Bus.Chosen+1].Num
	r.touch(image.Pt(500, (b.Min.Y+b.Max.Y)/2))
	check("by its row", row)
	r.key(KeyTdivPush)
	if r.v.Window != whole || r.v.Time.Zoomed.ID != "" {
		t.Fatalf("the push shows the whole record: %v, %s", r.v.Window, r.says())
	}
	f = touchui.LayoutOf(r.v.State)
	r.touch(place(9, (f.Lane.Min.Y+f.Lane.Max.Y)/2))
	check("by its bytes", 9)
	r.key(KeyTdivPush)
	r.touch(place(14, f.Plot.Max.Y-40))
	check("on the trace", 14)
	n := r.done()
	r.turn(KnobAdjust, 1)
	check("by the knob", 15)
	if r.done() != n {
		t.Error("choosing a packet is a step to undo")
	}
}

// v2div is the time/div of a window, of a whole one's.
// TRLC-LINKS: REQ-DSO-413
func v2div(w, whole [2]float64, tdiv float64) float64 {
	return tdiv * (w[1] - w[0]) / (whole[1] - whole[0])
}

// The horizontal knobs, a drag and a pinch change the window about the packet
// while there is one, never the record's settings; turned out to the whole
// record the knob sets the time/div again.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-408, REQ-DSO-413
func TestHDWindowAboutThePacket(t *testing.T) {
	r := newBusHand(t)
	r.turn(KnobAdjust, 3)
	before, w := r.h.settings(), r.v.Window
	width := func() float64 { return r.v.Window[1] - r.v.Window[0] }
	r.turn(KnobTdiv, 1)
	if !(width() < w[1]-w[0]) || r.v.Knobs.Of(hdZoomedID) != touchui.Horizontal {
		t.Errorf("clockwise: %v from %v, %s", r.v.Window, w, r.says())
	}
	at := r.v.Window
	r.turn(KnobHorizPos, 2)
	if !(r.v.Window[0] < at[0]) || math.Abs(width()-(at[1]-at[0])) > 1e-12 {
		t.Errorf("position: %v from %v", r.v.Window, at)
	}
	for range 60 {
		r.turn(KnobHorizPos, 9)
	}
	if r.v.Window[0] < -1e-12 {
		t.Errorf("the window left the record: %v", r.v.Window)
	}
	end := r.v.Window
	r.turn(KnobHorizPos, -1)
	if !(r.v.Window[0] > end[0]) {
		t.Errorf("one step back from the end: %v from %v", r.v.Window, end)
	}
	r.key(KeyHorizPosPush)
	if math.Abs(r.v.Window[0]-at[0]) > 1e-12 {
		t.Errorf("pushed: %v, want %v", r.v.Window, at)
	}
	f := touchui.LayoutOf(r.v.State)
	mid := image.Pt((f.Plot.Min.X+f.Plot.Max.X)/2, (f.Plot.Min.Y+f.Plot.Max.Y)/2)
	r.two(mid.Sub(image.Pt(60, 0)), mid.Add(image.Pt(60, 0)), image.Pt(80, 0), image.Pt(80, 0))
	if r.draw(); !(r.v.Window[0] < at[0]) {
		t.Errorf("two fingers to the right: %v from %v", r.v.Window, at)
	}
	r.same(before, "about a packet")
	for k := 0; r.v.Time.Zoomed.ID != ""; k++ {
		if r.turn(KnobTdiv, -1); k > len(hdNearFactors) {
			t.Fatal("the window does not end")
		}
	}
	if r.v.Knobs.Of(hdRowTdiv) != touchui.Horizontal {
		t.Error("the knob's mark is not on the time/div")
	}
	r.same(before, "the whole record again")
	r.turn(KnobTdiv, -1)
	if r.v.Time.Div.V <= before.Inst.TimeDivS {
		t.Errorf("then the knob turns the time/div: %g", r.v.Time.Div.V)
	}
}

// What the trigger key says is what is set, byte for byte, with dots where the
// packet goes on; a condition that the
// trigger does not have is a key that says why; Next like this is the last.
// TRLC-LINKS: REQ-DSO-413
func TestHDTriggerOnAPacket(t *testing.T) {
	r := newBusHand(t)
	r.turn(KnobAdjust, -40)
	for _, want := range []struct {
		num  int
		says []string
		cfg  engine.SerialParams
	}{
		{1, []string{"Trigger on W 50 00 20…", "Next like this"}, engine.SerialParams{Addr: 0x50, RW: 0, Bytes: []int{0, 0x20}}},
		{4, []string{"Trigger on 0x51 write", "Trigger on no answer", "Next like this"}, engine.SerialParams{Addr: 0x51, RW: 0}},
	} {
		r.turn(KnobAdjust, want.num-r.chosen())
		var got []string
		for _, c := range r.v.Bus.Actions {
			got = append(got, c.Label)
		}
		if !slices.Equal(got, want.says) {
			t.Fatalf("packet %d offers %q", want.num, got)
		}
		n := r.done()
		r.tap(touchui.TargetsAct[0])
		p := r.c.serialTrig().SerialConfig()
		if r.c.eng.Snapshot().SerialMode == 0 || p.Addr != want.cfg.Addr || p.RW != want.cfg.RW || !slices.Equal(p.Bytes, want.cfg.Bytes) || len(p.Pattern) != 0 {
			t.Errorf("%q set %+v: %s", got[0], p, r.says())
		}
		if r.done() != n+1 || r.v.Bus.Actions[0].On != 1 {
			t.Errorf("%d steps, the key %+v", r.done()-n, r.v.Bus.Actions[0])
		}
	}
	n := r.done()
	r.tap(touchui.TargetsAct[1])
	if r.done() != n || !r.v.Notice.Refusal || r.v.Notice.Line2 == "" {
		t.Errorf("no answer: %d steps, %s", r.done()-n, r.says())
	}
	r.h.undo()
	if p := r.c.serialTrig().SerialConfig(); p.Addr != 0x50 {
		t.Errorf("undone: %+v", p)
	}
	// stopped, the trigger offers to run and wait
	r.turn(KnobAdjust, -40)
	if r.c.eng.Snapshot().Running {
		r.key(KeyRunStop)
	}
	r.turn(KnobAdjust, 1)
	r.tap(touchui.TargetsAct[0])
	if r.v.Notice.Act != hdRunWait {
		t.Fatalf("no offer to run: %s", r.says())
	}
	r.tap(touchui.TargetNotice)
	if st := r.c.eng.Snapshot(); !st.Running || !st.Norm {
		t.Errorf("run and wait: running %v, Normal %v", st.Running, st.Norm)
	}
}

// Next like this goes round the packets that the condition fits, and round
// those with the same fault.
// TRLC-LINKS: REQ-DSO-413
func TestHDNextLikeThis(t *testing.T) {
	r := newBusHand(t)
	r.turn(KnobAdjust, -40)
	last := func() { r.tap(touchui.TargetsAct[len(r.v.Bus.Actions)-1]) }
	for _, want := range []int{6, 11, 16, 1} {
		if last(); r.chosen() != want {
			t.Fatalf("packet %d, want %d", r.chosen(), want)
		}
	}
	r.turn(KnobAdjust, 3)
	for _, want := range []int{9, 14, 19, 4} {
		if last(); r.chosen() != want {
			t.Fatalf("packet %d without an answer, want %d", r.chosen(), want)
		}
	}
	r.tap(touchui.TargetErrors)
	if len(r.v.Bus.Rows) != 4 || r.chosen() != 4 || !strings.Contains(r.says(), "16 without errors hidden") {
		t.Errorf("errors only: %d rows, packet %d, %s", len(r.v.Bus.Rows), r.chosen(), r.says())
	}
	for _, want := range []int{9, 14, 19, 19} {
		if r.turn(KnobAdjust, 1); r.chosen() != want {
			t.Fatalf("errors only: packet %d, want %d", r.chosen(), want)
		}
	}
	r.tap(touchui.TargetErrors)
	if len(r.v.Bus.Rows) != 20 || r.chosen() != 19 {
		t.Errorf("all again: %d rows, packet %d", len(r.v.Bus.Rows), r.chosen())
	}
}

// Without a bus the pane has the one key that finds it.
// TRLC-LINKS: REQ-DSO-413
func TestHDDetectFromThePane(t *testing.T) {
	r := newHDHand(t)
	r.tap(touchui.TargetsHead[touchui.Bus])
	r.draw()
	if b := &r.v.Bus; b.Protocol != "" || len(b.Actions) != 1 || b.Actions[0].Label != "Auto-detect" {
		t.Fatalf("%+v", r.v.Bus)
	}
	r.tap(touchui.TargetsAct[0])
	if s := r.says(); !strings.Contains(s, "bus") && !strings.Contains(s, "Bus") {
		t.Errorf("Auto-detect says %q", s)
	}
}

// manyPackets gives the rig a list of n packets, an error in every tenth.
// TRLC-LINKS: REQ-DSO-413
func (r *hdRig) manyPackets(n int) {
	c := r.c
	c.amu.Lock()
	defer c.amu.Unlock()
	a := &c.ana
	ps := make([]Packet, n)
	spans := make([]decode.Span, 0, 6*n)
	valid := framecalc.Valid(r.f)
	for i := range ps {
		at := i * valid / n
		ps[i] = Packet{I0: at, I1: at, Bytes: []byte{byte(i >> 16), byte(i >> 8), byte(i), 0x5A}, ByteErr: make([]bool, 4), Addr: 0x50, HasAddr: true, Complete: true}
		if i%10 == 9 {
			ps[i].Err = analysis.FaultNAK
		}
		spans = append(spans, decode.Span{I0: at, I1: at, Text: "50", Kind: "addr", Val: 0x50})
		for _, b := range ps[i].Bytes {
			spans = append(spans, decode.Span{I0: at, I1: at, Text: decode.FmtByte(int(b), "hex"), Kind: "data", Val: int(b)})
		}
	}
	a.res = decode.Result{OK: true, Proto: "i2c", Spans: spans, SPB: 10}
	a.live, a.resOK, a.busKey = ps, true, a.key
	a.list.Replace(ps)
}

// Scrolling a list of 100 000 packets allocates nothing: neither the choice, nor
// the view after it, nor its picture, a few at a time or far, all of them or the errors only.
// TRLC-LINKS: REQ-DSO-413, REQ-DSO-416
func TestHDScrollingAllocatesNothing(t *testing.T) {
	r := newHDRig(t)
	r.workspace(touchui.Bus)
	set(t, r.c, "bus.protocol", "I2C")
	r.put(i2cEEPROMFrame())
	const n = 100_000
	r.manyPackets(n)
	base := LeastAllocs(r.c.ReadState)
	r.u.Near = hdNear{On: true}
	paint, page, targets := &render.HD{}, render.NewImage32(&render.Metrics1024x600, hal.XRGB8888), make([]gesture.Target, 0, render.HDTargets)
	for _, only := range []bool{false, true} {
		r.u.ErrorsOnly = only
		for _, step := range []int{1, 7, 13_331} {
			at := 0
			scroll := func() {
				at = (at + step) % n
				r.c.amu.Lock()
				r.c.ana.list.Select(at)
				r.c.amu.Unlock()
				r.c.HDView(&r.v, &r.u)
				paint.RenderHD(page, r.f, &r.v, true)
				targets = paint.TargetsHD(&r.v, targets[:0])
			}
			for range 8 { // the room grows to what a window needs
				scroll()
			}
			if a := testing.AllocsPerRun(200, scroll); a > base {
				t.Errorf("errors only %v, %d packets a step: %g allocations", only, step, a-base)
			}
			if b := &r.v.Bus; b.Total != n || b.Errors != n/10 || !only && b.Rows[b.Chosen-1].Num != at+1 || only && b.Rows[b.Chosen-1].Num%10 != 0 {
				t.Fatalf("at %d: %d of %d, %d errors", at+1, b.Rows[b.Chosen-1].Num, b.Total, b.Errors)
			}
		}
	}
}

// The texts of the picture before stay as they were while the next is made, and
// those of a copy for a page for good.
// TRLC-LINKS: REQ-DSO-413, REQ-DSO-416
func TestHDTextsKeepUntilTheNextPicture(t *testing.T) {
	r := newHDRig(t)
	r.workspace(touchui.Bus)
	set(t, r.c, "bus.protocol", "I2C")
	r.put(i2cEEPROMFrame())
	r.manyPackets(2000)
	for _, copied := range []bool{false, true} {
		r.u.copied = copied
		type kept struct{ got, want string }
		var olds [][]kept
		for at := 0; at < 1990; at += 97 {
			r.c.amu.Lock()
			r.c.ana.list.Select(at)
			r.c.amu.Unlock()
			for _, l := range olds[max(0, len(olds)-choose(copied, len(olds), 1)):] {
				for _, k := range l {
					if k.got != k.want {
						t.Fatalf("copied %v: %q has become %q", copied, k.want, k.got)
					}
				}
			}
			var l []kept
			for _, x := range r.fill().Bus.Rows {
				i := x.Num - 1
				want := fmt.Sprintf("%02X %02X %02X 5A", byte(i>>16), byte(i>>8), byte(i))
				if x.Data != want || x.At.ID != "bus."+strconv.Itoa(x.Num)+".at" || x.Address != "50" {
					t.Fatalf("row %+v, want %q", x, want)
				}
				l = append(l, kept{x.Data, strings.Clone(x.Data)})
			}
			olds = append(olds, l)
		}
	}
}

// A deep record's live picture is an envelope no bus is read from. The list, the
// lane and the dock keep the last result meanwhile, each packet at its time, and
// say that it is old when no samples come for a second; the F-key interface's
// readers are not touched.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func TestHDBusKeepsItsResultOnAnEnvelope(t *testing.T) {
	r := newBusHand(t)
	var was []float64
	for _, x := range r.v.Bus.Rows {
		was = append(was, x.At.V)
	}
	env := sample.Frame{
		WinPoints: 8000, TriggerAt: 4000, SampleS: 1e-6, SourcePtp: 100, Content: sample.PeakPairs,
		Snapshot: r.f.Snapshot, Status: sample.Status{Triggered: true},
		Traces: []sample.Trace{{Codes8: hdPulses(8000, 2, 1, 50, 200), Valid: 8000}, {Ch: 1, Codes8: hdPulses(8000, 2, 1, 50, 200), Valid: 8000}},
	}
	r.show(&env)
	b := &r.v.Bus
	if b.Total != 20 || b.Errors != 4 || len(b.Rows) != 20 || r.v.Extra.Values[1].Value.V != 20 {
		t.Fatalf("on an envelope: %d packets, %d errors, %q, dock %+v", b.Total, b.Errors, b.Empty, r.v.Extra.Values)
	}
	part := func(at float64) float64 { return (4000 + at/1e-6) / 8000 }
	for i, x := range b.Rows {
		if x.At.Stale || x.At.Why != "" || x.Next == x.Cell || x.At.V != was[i] || math.Abs(x.Part[0]-part(was[i])) > 1e-9 {
			t.Fatalf("packet %d while the samples are fetched: %+v, was at %g", x.Num, x, was[i])
		}
	}
	checkView(t, "envelope", &r.v)
	r.clk.advance(hdOldAfter / 2)
	r.show(&env)
	if x := b.Rows[0]; x.At.Stale {
		t.Fatal("half a second flickers")
	}
	r.clk.advance(hdOldAfter / 2)
	r.show(&env)
	for _, x := range b.Rows {
		if !x.At.Stale || x.Part != ([2]float64{}) || x.At.Why == "" {
			t.Fatalf("packet %d of an older record: %+v", x.Num, x)
		}
	}
	checkView(t, "old envelope", &r.v)
	r.show(hdNoAnswer(3))
	if b.Total != 15 && b.Total != 20 { // the list stands while the messages repeat
		t.Errorf("samples again: %d packets", b.Total)
	}
	if st := r.c.eng.Snapshot(); st.SerialMode != int(instrument.TrigEdge) {
		t.Error("the trigger has changed")
	}
}

// A bus trigger the board refuses is not shown as set: the head, the packet's
// key and the drawer say that nothing triggers, and a notice says why, once.
// A wait (the levels being learned) is no refusal.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-403, REQ-DSO-413
func TestHDBusTriggerRefused(t *testing.T) {
	const why = "it compares one byte"
	r := newBusHand(t)
	set(t, r.c, "bus.trigger_on", "On")
	key := func() touchui.Control {
		r.open(hdDrawBus, 3)
		for _, ct := range r.v.Drawer.Rows {
			if ct.Row == "bus.trigger_on" {
				return ct
			}
		}
		t.Fatalf("no key in %+v", r.v.Drawer.Rows)
		return touchui.Control{}
	}
	says := func(backend string) string {
		r.m.SetBackends(instrument.Backends{Trigger: "hardware", Serial: backend})
		r.later(100 * time.Millisecond)
		return r.says()
	}

	for _, b := range []string{"hardware", "none: learning the signal levels on C1"} {
		if n := says(b); strings.Contains(n, "No bus trigger") || r.v.Trigger.Type != "I²C bytes" {
			t.Errorf("%s: notice %q, head %q", b, n, r.v.Trigger.Type)
		}
		if ct := key(); ct.Off != "" || ct.On != 1 {
			t.Errorf("%s: key %+v, want On", b, ct)
		}
	}
	if n := says("none: " + why); n != "No bus trigger | "+why {
		t.Errorf("notice %q", n)
	}
	if r.v.Trigger.Type != "No trigger" {
		t.Errorf("the head says %q for a trigger that does not run", r.v.Trigger.Type)
	}
	if ct := key(); ct.Off != why || ct.On != 0 {
		t.Errorf("key %+v, want Off with the reason", ct)
	}
	r.h.u.notice = hdNotice{}
	says("none: learning the signal levels on C1")
	if n := says("none: " + why); strings.Contains(n, "No bus trigger") {
		t.Errorf("said again: %q", n)
	}
}

// The threshold found is in the volts shown, where the lines stand on the screen: of the
// other sign on an inverted channel, whose bus reads the same bytes.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func TestHDThresholdIsInTheVoltsShown(t *testing.T) {
	r := newBusHand(t)
	found := func() (v float64) {
		r.open(hdDrawBus, 2)
		r.draw()
		for i := range r.v.Drawer.Rows {
			if l, ok := strings.CutPrefix(r.v.Drawer.Rows[i].Label, "Threshold "); ok {
				if _, err := fmt.Sscanf(strings.ReplaceAll(l, "\u2212", "-"), "%g", &v); err != nil {
					t.Fatalf("%q: %v", l, err)
				}
				return v
			}
		}
		t.Fatal("no threshold")
		return 0
	}
	packets, up := r.v.Bus.Total, found()
	r.inv.on[r.c.snap().chOf(r.c.snap().decChA)] = true
	if down := found(); up == 0 || down != -up {
		t.Errorf("the threshold is at %g V, inverted at %g V", up, down)
	}
	if r.v.Bus.Total != packets {
		t.Errorf("%d packets, inverted %d", packets, r.v.Bus.Total)
	}
}
