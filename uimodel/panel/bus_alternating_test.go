// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/touchui"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// alternatingI2C are records of a 100 kHz bus on which three messages take turns,
// 50 W 10, 68 W 10 and 50 R 12 34 (SCL on CH1), each record begun at its own time
// in the traffic.
// TRLC-LINKS: REQ-DSO-214
func alternatingI2C(t *testing.T, begins ...float64) []*sample.Frame {
	t.Helper()
	const sr, n, tdiv = 5e6, 10000, 200e-6 // 2 ms: some six messages
	var ts []synth.I2CTransfer
	for range 8 {
		ts = append(ts, synth.I2CTransfer{Addr: 0x50, Data: []int{0x10}}, synth.I2CTransfer{Addr: 0x68, Data: []int{0x10}},
			synth.I2CTransfer{Addr: 0x50, Read: true, Data: []int{0x12, 0x34}})
	}
	bus := synth.I2CBus(100e3, sr, ts, nil)
	scl, sda := bus.A.Codes(), bus.B.Codes()
	var fs []*sample.Frame
	for _, at := range begins {
		from := int(at * sr)
		if from+n > len(scl) {
			t.Fatalf("no traffic at %g s", at)
		}
		fs = append(fs, &sample.Frame{
			WinPoints: n, TriggerAt: n / 2, SampleS: 1 / sr,
			Snapshot: sample.Settings{TdivS: tdiv}, Status: sample.Status{Triggered: true},
			Traces: []sample.Trace{{Codes8: scl[from : from+n], Valid: n}, {Ch: 1, Codes8: sda[from : from+n], Valid: n}},
		})
	}
	return fs
}

// lanePackets are the packets of the record on screen as the decode lane shows
// them, from the decoder's own spans: the address, the bytes and the start.
// TRLC-LINKS: REQ-DSO-214
func lanePackets(c *Controller, marks []wsview.PacketMark) (said []string) {
	c.amu.Lock()
	defer c.amu.Unlock()
	for _, m := range marks {
		addr, dir := "", ""
		var hex []string
		for _, sp := range c.ana.res.Spans {
			switch {
			case sp.I0 < m.I0 || sp.I1 > m.I1:
			case sp.Kind == "addr":
				addr = hex2(byte(sp.Val))
			case sp.Kind == "rw":
				dir = " " + sp.Text
			case sp.Kind == "data":
				hex = append(hex, hex2(byte(sp.Val)))
			}
		}
		if m.Num > 0 {
			said = append(said, fmt.Sprintf("%d: %s%s %s at %s", m.Num, addr, dir, strings.Join(hex, " "), packetStart(m.I0, c.ana.g)))
		}
	}
	return said
}

// On a bus whose messages take turns each capture begins with another of them. The
// list is of the capture on screen, as the decode lane is: the same packets in the
// same order, each with its own start.
// TRLC-LINKS: REQ-DSO-214
func TestPacketListIsOfTheRecordOnScreen(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	c.mu.Lock()
	c.decProto, c.decChA, c.decChB = framecalc.ProtoI2C, 0, 1
	c.mu.Unlock()
	c.switchWS(wsview.Bus)
	first := map[string]bool{}
	for i, f := range alternatingI2C(t, 0, 0.35e-3, 0.7e-3, 1.1e-3, 1.45e-3, 0.02e-3, 0.02e-3, 1.8e-3) {
		r.show(f)
		p := c.View().Bus
		var list []string
		for _, l := range p.Lines {
			list = append(list, fmt.Sprintf("%d: %s %s at %s", l.Num, l.Addr, strings.Join(l.Hex, " "), l.Start))
		}
		lane := lanePackets(c, p.Marks)
		if len(lane) < 4 || strings.Join(list, "\n") != strings.Join(lane, "\n") {
			t.Errorf("capture %d: the list\n%s\nthe lane\n%s", i, strings.Join(list, "\n"), strings.Join(lane, "\n"))
		}
		if len(list) > 0 {
			first[strings.SplitN(list[0], " at", 2)[0]] = true
		}
	}
	if !t.Failed() && len(first) < 3 {
		t.Errorf("the captures begin with %v: not with each message", first)
	}
}

// The touch layout's list is of the record on screen as well: every row has its
// place in it.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-403
func TestHDPacketListIsOfTheRecordOnScreen(t *testing.T) {
	r := newHDRig(t)
	r.workspace(touchui.Bus)
	set(t, r.c, "bus.protocol", "I2C")
	for i, f := range alternatingI2C(t, 0, 0.35e-3, 0.7e-3, 1.1e-3) {
		r.put(f)
		rows := r.fill().Bus.Rows
		r.c.amu.Lock()
		live := slices.DeleteFunc(slices.Clone(r.c.ana.live), func(p Packet) bool { return !p.Complete && !p.HasAddr && len(p.Bytes) == 0 }) // nothing of it to show
		r.c.amu.Unlock()
		if len(live) < 4 || len(rows) != len(live) {
			t.Fatalf("capture %d: %d rows of %d packets", i, len(rows), len(live))
		}
		for k, x := range rows {
			if x.Address != hex2(byte(live[k].Addr)) || x.Direction != choose(live[k].Read, "read", "write") || x.At.Why != "" {
				t.Errorf("capture %d, row %d: %s %s %q, the lane has %02X", i, k+1, x.Address, x.Direction, x.At.Why, live[k].Addr)
			}
		}
	}
}
