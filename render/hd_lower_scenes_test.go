// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/labeth/open-dso-core/analysis"
	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// What the lists of the design's pictures hold: read from their records by the
// decoder and by the measurements that the firmware has.

// hdBusLines are the clock and the data line of ten packets at 100 kbit/s:
// a clock's date, a memory that is written and read, and an address that
// nobody has.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413
func hdBusLines() (line [2][]uint8) {
	const quarter = hdBusRate / 100e3 / 4 // samples
	const high, low = 201, 60
	at := 0
	put := func(scl, sda bool, quarters int) {
		for at += quarters; float64(len(line[0])) < float64(at)*quarter; {
			for i, on := range [2]bool{scl, sda} {
				x := uint8(low)
				if on {
					x = high
				}
				line[i] = append(line[i], x)
			}
		}
	}
	last := true
	bit := func(b bool) {
		put(false, last, 1)
		put(false, b, 1)
		put(true, b, 2)
		last = b
	}
	put(true, true, 80)
	for _, p := range [][]int{
		{0xD0, 0},
		{0xD1, 0x42, 0x17, 0x09},
		{0xA0, 0, 0x10},
		{0xA1, 0x12, 0x34, 0x56, 0x78},
		{0xA0, 0, 0x20, 0xA5, 0x5A},
		{0xA2},
		{0xA0, 0, 0x20},
		{0xA1, 0xA5, 0x5A},
		{0xD0, 0},
		{0xD1, 0x42},
	} {
		put(true, false, 2)
		last = false
		for i, v := range p {
			for k := 7; k >= 0; k-- {
				bit(v>>k&1 != 0)
			}
			bit(v == 0xA2 || v&1 != 0 && i == 0 && len(p) == 1 || p[0]&1 != 0 && i > 0 && i == len(p)-1)
		}
		put(false, last, 1)
		put(false, false, 1)
		put(true, false, 2)
		put(true, true, 48)
	}
	return line
}

// hdPackets are the packets of the bus record as the decoder reads them.
var hdPackets = sync.OnceValues(func() (decode.Result, []analysis.Packet) {
	line := hdBusLines()
	r := decode.I2C(line[0], line[1], 1/hdBusRate, decode.I2CCfg{Format: "hex"})
	return r, analysis.Packets(r, len(line[0]))
})

// hdList fills the list of packets, packet chosen the chosen one, and moves the
// window to it: div seconds a division.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-413
func hdList(chosen int, div float64, onlyErrors bool) func(v *touchui.View) {
	return func(v *touchui.View) {
		res, all := hdPackets()
		part := func(i int) float64 { return float64(i) / hdBusN }
		v.Trigger.At = part(all[4].I0)
		b := touchui.BusList{Protocol: "I²C", Total: len(all), ErrorsOnly: onlyErrors}
		for n, p := range all {
			bad := p.Err != ""
			if bad {
				b.Errors++
			} else if onlyErrors {
				continue
			}
			num := strconv.Itoa(n + 1)
			r := touchui.BusRow{
				Num: n + 1, At: hdValue("bus."+num+".at", float64(p.I0-all[4].I0)/hdBusRate, "s", 4), Address: fmt.Sprintf("%02X", p.Addr),
				Direction: "write", Data: strings.Trim(fmt.Sprintf("% X", p.Bytes), "[]"), Part: [2]float64{part(p.I0), part(p.I1 + 1)}, Cell: len(b.Cells),
			}
			if p.Read {
				r.Direction = "read"
			}
			if p.Addr == 0x50 {
				r.Meaning = [2]string{"24xx EEPROM", "read " + r.Data}
				if !p.Read {
					if r.Meaning[1] = "set address 0x" + fmt.Sprintf("%X", p.Bytes[:2]); len(p.Bytes) > 2 {
						r.Meaning[1] = fmt.Sprintf("write % X at 0x%X", p.Bytes[2:], p.Bytes[:2])
					}
				}
			}
			if bad {
				r.Error, r.Meaning[1] = "No answer", "no device at 0x"+r.Address
			}
			for _, s := range res.Spans {
				if s.I0 < p.I0 || s.I1 > p.I1 || s.Kind == "start" || s.Kind == "stop" {
					continue
				}
				c := touchui.BusCell{Text: s.Text, Part: [2]float64{part(s.I0), part(s.I1 + 1)}}
				switch s.Kind {
				case "addr":
					c.Kind = touchui.CellAddress
				case "rw":
					c.Kind = touchui.CellDirection
				case "ack":
					c.Kind = touchui.CellAck
				case "nak":
					if c.Kind = touchui.CellDirection; bad {
						c.Kind = touchui.CellNoAnswer
					}
				}
				if s.I1-s.I0 < 50 { // noted at one clock: a bit is 50 samples
					c.Part = [2]float64{b.Cells[len(b.Cells)-1].Part[1], b.Cells[len(b.Cells)-1].Part[1] + part(50)}
				}
				b.Cells = append(b.Cells, c)
			}
			r.Next = len(b.Cells)
			b.Rows = append(b.Rows, r)
			if n+1 == chosen {
				b.Chosen = len(b.Rows)
				b.Actions = []touchui.Control{
					{Row: "hd.trigger", Kind: touchui.Action, Label: "Trigger on W 50 00 20"}, {Row: "hd.next", Kind: touchui.Action, Label: "Next like this"},
				}
				if bad {
					b.Actions = []touchui.Control{
						{Row: "hd.trigger", Kind: touchui.Action, Label: "Trigger on 0x51 write", On: 1},
						{Row: "hd.trigger.error", Kind: touchui.Action, Label: "Trigger on no answer", Off: "It looks for bytes only"},
						{Row: "hd.next", Kind: touchui.Action, Label: "Next like this"},
					}
				}
				mid, wide := (r.Part[0]+r.Part[1])/2, div*10*hdBusRate/hdBusN
				v.Window = [2]float64{mid - wide/2, mid + wide/2}
				v.Time.Zoomed = hdValue("time.zoomed", div, "s", 3)
				v.Time.Delay = hdValue("time.near", (mid-v.Trigger.At)*hdBusN/hdBusRate, "s", 3)
			}
		}
		v.Bus = b
		extra(touchui.Extra{ID: "bus", Badge: "B", Title: "I²C", Colour: "bus", Bad: true, Values: [3]touchui.Labelled{
			{Value: hdValue("bus.rate", 100e3, "bit/s", 3)},
			{Label: "Packets", Value: hdValue("bus.packets", float64(b.Total), "", 9)},
			{Label: "Errors", Value: hdValue("bus.errors", float64(b.Errors), "", 9)},
		}})(v)
	}
}

// hdLongList is a list of a hundred thousand packets about its middle, as the
// panel gives it: 48 of them, all on the plot, each with its bytes.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413, REQ-DSO-416
func hdLongList(v *touchui.View) {
	const rows, first, cells = 48, 49977, 6
	b := &v.Bus
	of := v.Bus.Rows[4]
	bytes := v.Bus.Cells[of.Cell:of.Next]
	b.Rows, b.Cells, b.Total, b.Errors, b.Chosen = nil, nil, 100_000, 10_000, rows/2
	wide := (v.Window[1] - v.Window[0]) / rows
	for i := range rows {
		r, num := of, first+i
		at := v.Window[0] + float64(i)*wide
		r.Num, r.At = num, hdValue("bus."+strconv.Itoa(num)+".at", (at-v.Trigger.At)*hdBusN/hdBusRate, "s", 4)
		r.Part, r.Cell = [2]float64{at, at + .9*wide}, len(b.Cells)
		if num%10 == 0 {
			r.Error = "Wrong CRC"
		}
		for k := range cells {
			c := bytes[k]
			c.Part = [2]float64{at + float64(k)*.15*wide, at + float64(k+1)*.15*wide}
			b.Cells = append(b.Cells, c)
		}
		r.Next = len(b.Cells)
		b.Rows = append(b.Rows, r)
	}
	v.Extra.Values[1].Value.V, v.Extra.Values[2].Value.V = float64(b.Total), float64(b.Errors)
}

// hdNoPacket is a bus that is set up and has read nothing.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413
func hdNoPacket(proto string) func(v *touchui.View) {
	return func(v *touchui.View) {
		hdNoBus(v)
		v.Bus.Protocol, v.Bus.Empty = proto, "No packets in this record"
	}
}

// hdTable fills the table of measurements: eleven of the four channels, each
// measured on 24 parts of the record as on so many captures.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-414
func hdTable(v *touchui.View) {
	f := hdBuckFrame()
	const captures = 24
	part := func(k int) *sample.Frame {
		g := *f
		a := k * (hdN - 2*hdWin) / (captures - 1)
		g.Traces = append([]sample.Trace(nil), f.Traces...)
		for ch := range g.Traces {
			g.Traces[ch].Codes16 = f.Traces[ch].Codes16[a : a+2*hdWin]
		}
		return &g
	}
	var parts [captures]*sample.Frame
	for k := range parts {
		parts[k] = part(k)
	}
	for _, m := range []struct {
		ch             int
		id, name, unit string
	}{
		{0, "freq", "Frequency", "Hz"},
		{0, "pkpk", "Peak-peak", "V"},
		{0, "rise", "Rise time", "s"},
		{0, "ovsh", "Overshoot", "%"},
		{1, "freq", "Frequency", "Hz"},
		{1, "pkpk", "Peak-peak", "V"},
		{1, "rise", "Rise time", "s"},
		{2, "freq", "Frequency", "Hz"},
		{2, "pkpk", "Peak-peak", "V"},
		{3, "freq", "Frequency", "Hz"},
		{3, "pkpk", "Peak-peak", "V"},
	} {
		of := func(g *sample.Frame) float64 {
			r := hdMeasured(g, m.ch)
			return map[string]float64{"freq": r.Freq, "pkpk": r.Vpp, "rise": r.RiseS, "ovsh": r.Overshoot}[m.id]
		}
		id := "meas." + strconv.Itoa(m.ch+1) + "." + m.id
		lo, hi, sum, sq := math.Inf(1), math.Inf(-1), 0., 0.
		for k := range captures {
			x := of(parts[k])
			lo, hi, sum, sq = min(lo, x), max(hi, x), sum+x, sq+x*x
		}
		now, mean := of(f), sum/captures
		val := func(end string, x float64) touchui.Value { return hdValue(id+end, x, m.unit, 5) }
		v.Measure.Rows = append(v.Measure.Rows, touchui.MeasureRow{
			ID: id, Name: m.name, Colour: "c" + strconv.Itoa(m.ch+1), Now: val("", now), Mean: val(".mean", mean),
			Minimum: val(".min", min(lo, now)), Maximum: val(".max", max(hi, now)), Spread: val(".dev", math.Sqrt(max(sq/captures-mean*mean, 0))),
		})
	}
	v.Measure.Chosen, v.Measure.Captures = 3, captures
	v.Measure.Actions = []touchui.Control{{Kind: touchui.Action, Label: "Remove"}, {Kind: touchui.Action, Label: "Reset statistics"}, {Kind: touchui.Action, Label: "Add"}}
	const tau, top = 18e-9, 12.
	at := func(part float64) [2]float64 {
		return [2]float64{.5 - tau*math.Log(1-part)*hdRate/hdN, hdBuck[0].ground + part*top/hdBuck[0].vdiv}
	}
	v.Marks = append(v.Marks, touchui.Mark{Text: "Rise time", Value: v.Measure.Rows[2].Now, From: at(.1), To: at(.9), Colour: "c1"})
}

// The bus record holds what the pictures say of it.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func TestHDBusScene(t *testing.T) {
	r, all := hdPackets()
	if !r.OK || len(all) != 10 {
		t.Fatalf("%d packets, %s", len(all), r.Error)
	}
	for i, p := range all {
		if bad := p.Err != ""; bad != (i == 5) || !p.Complete {
			t.Errorf("packet %d: %+v", i+1, p)
		}
	}
}
