// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// spiBus is a 200 kHz SPI bus (CH1 data, CH2 clock) sending 48 69 20 55 AA
// 0F F0 0A every 420 us, as level at time t.
// TRLC-LINKS: REQ-DSO-214
func spiBus(t float64) (data, clock bool) {
	const period, half, idle = 420e-6, 2.5e-6, 20e-6
	msg := [...]byte{0x48, 0x69, 0x20, 0x55, 0xAA, 0x0F, 0xF0, 0x0A}
	t -= period * float64(int(t/period))
	k := int((t - idle) / half)
	if t < idle || k >= 16*len(msg) {
		return false, false
	}
	return msg[k/16]>>(7-k/2%8)&1 != 0, k%2 == 1
}

// spiFrame is the capture the engine publishes of spiBus at tdiv: the live
// envelope of 4096 points (peak pairs), or samples every sampleS.
// TRLC-LINKS: REQ-DSO-214
func spiFrame(seq uint64, tdiv, sampleS float64, envelope bool) *sample.Frame {
	return spiFrameFrom(seq, tdiv, sampleS, 0, envelope)
}

// spiFrameFrom is spiFrame of a record that begins at t0 of the signal.
// TRLC-LINKS: REQ-DSO-214
func spiFrameFrom(seq uint64, tdiv, sampleS, t0 float64, envelope bool) *sample.Frame {
	n := int(10 * tdiv / sampleS)
	if envelope {
		n, sampleS = 4096, 10*tdiv/4096
	}
	code := func(b bool) uint8 {
		if b {
			return 200
		}
		return 56
	}
	c1, c2 := make([]uint8, n), make([]uint8, n)
	at := func(t float64) [2]uint8 {
		d, k := spiBus(t0 + t)
		return [2]uint8{code(d), code(k)}
	}
	for i := range n {
		v := at(float64(i) * sampleS)
		c1[i], c2[i] = v[0], v[1]
	}
	for i := 0; envelope && i+1 < n; i += 2 { // a pair is a bucket's extremes, in the order they came
		first, last := at(float64(i)*sampleS), at(float64(i+2)*sampleS)
		mid := at(float64(i+1) * sampleS)
		for ch, c := range [2][]uint8{c1, c2} {
			c[i], c[i+1] = first[ch], last[ch]
			if first[ch] == last[ch] {
				c[i+1] = mid[ch]
			}
		}
	}
	f := &sample.Frame{
		Seq: seq, SampleS: sampleS, WinPoints: n, AcqDecim: 1, Snapshot: sample.Settings{TdivS: tdiv, DisplayedS: tdiv},
		Traces: []sample.Trace{
			{Ch: 0, Codes8: c1, Valid: n, Scale: sample.Scale{Zero: 128, PerCode: .04}, CodesPerDiv: 25},
			{Ch: 1, Codes8: c2, Valid: n, Scale: sample.Scale{Zero: 128, PerCode: .04}, CodesPerDiv: 25},
		},
	}
	if envelope {
		f.Content, f.Flags = sample.PeakPairs, sample.Ordered
	}
	return f
}

// spiCtl is a running scope at 50 us/div with spiBus set, in ws.
// TRLC-LINKS: REQ-DSO-214
func spiCtl(t *testing.T, ws wsview.WS) (*Controller, *namedLeaseEng, *time.Time) {
	t.Helper()
	eng := &namedLeaseEng{fakeEng: newEng()}
	c := newCtl(eng, &fakeFE{idx: [2]int{8, 8}}, testTdivs, 50e-6, t.Logf)
	now := time.Unix(1000, 0)
	c.mu.Lock()
	c.clock = func() time.Time { return now }
	c.decProto, c.decChA, c.decChB = framecalc.ProtoSPI, 1, 0
	c.mu.Unlock()
	eng.SetRunning(true)
	eng.SetTdiv(50e-6)
	c.switchWS(ws)
	eng.take()
	return c, eng, &now
}

// leased reports BUS's lease held.
// TRLC-LINKS: REQ-DSO-214
func leased(c *Controller) bool { return c.busRawHeld.Load() || c.busSampHeld.Load() }

// The live view decodes this bus at 50 us/div and not at 500: what the
// tests below stand on.
// TRLC-LINKS: REQ-DSO-214
func TestLiveViewOfTheSPIBus(t *testing.T) {
	c, _, _ := spiCtl(t, wsview.Bus)
	c.OnFrame(spiFrame(1, 50e-6, 0, true))
	if !c.ana.resOK || leased(c) {
		t.Fatalf("50 us/div: %q, leased %v", c.ana.res.Error, leased(c))
	}
	c.eng.SetTdiv(500e-6)
	c.OnFrame(spiFrame(2, 500e-6, 0, true))
	if c.ana.resOK || !leased(c) {
		t.Fatalf("500 us/div: ok %v (%q), leased %v", c.ana.resOK, c.ana.res.Text, leased(c))
	}
}

// A frame captured at the time per division before is no reason to lease
// sampled records at the one set: BUS opened, a setup put back or the scope
// started right after a change judged the 500 us/div envelope under the
// 50 us/div key, and read whole records from then on, at 4 a second.
// TRLC-LINKS: REQ-DSO-214
func TestFrameOfTheTimebaseBeforeLeasesNothing(t *testing.T) {
	for name, open := range map[string]func(c *Controller){
		"BUS opened": func(c *Controller) { c.switchWS(wsview.Bus) },
		"Default Setup back": func(c *Controller) {
			c.switchWS(wsview.Bus)
			_ = c.defaultSetupKey("again")
			_ = c.defaultSetupKey("again")
		},
		"a setup restored": func(c *Controller) {
			u := c.saveState()
			u.ui.ws = wsview.Bus
			c.restoreState(u)
		},
	} {
		c, _, _ := spiCtl(t, wsview.Scope)
		open(c)
		if s := c.snap(); s.ui.ws != wsview.Bus || s.st.TdivS != 50e-6 || !s.st.Running {
			t.Fatalf("%s: workspace %v, %g s/div, running %v", name, s.ui.ws, s.st.TdivS, s.st.Running)
		}
		c.OnFrame(spiFrame(1, 500e-6, 0, true)) // in the pipeline as the settings changed
		if leased(c) {
			t.Errorf("%s: the frame of the timebase before leased records", name)
		}
		for i := range 5 {
			c.OnFrame(spiFrame(uint64(2+i), 50e-6, 0, true))
		}
		if !c.ana.resOK || leased(c) {
			t.Errorf("%s: ok %v, leased %v at a timebase whose live view decodes", name, c.ana.resOK, leased(c))
		}
	}
}

// A lease does not outlive its reason: the live view proves it again after
// two seconds, then less and less often, and BUS left forgets it.
// TRLC-LINKS: REQ-DSO-214
func TestBusLeaseIsProvedAgain(t *testing.T) {
	c, _, now := spiCtl(t, wsview.Bus)
	coarse := spiFrame(1001, 50e-6, 0, true) // no other test's frame: a decode is kept by the number
	coarse.Traces[0].Codes8, coarse.Traces[1].Codes8 = spiFrame(1, 500e-6, 0, true).Codes8(0), spiFrame(1, 500e-6, 0, true).Codes8(1)
	c.OnFrame(coarse) // the view was too coarse, whatever made it so
	if !leased(c) {
		t.Fatal("an unresolved live view leased nothing")
	}
	c.OnFrame(spiFrame(2, 50e-6, 32e-9, false))
	if !c.ana.resOK || !leased(c) {
		t.Fatalf("a sampled frame: ok %v (%s), leased %v", c.ana.resOK, c.ana.res.Error, leased(c))
	}
	if p := c.busPane(c.snap()); !saysReads(p) {
		t.Errorf("facts %+v do not say why the pictures come slower", p.Facts)
	}
	*now = now.Add(leaseRetryFirst)
	c.OnFrame(spiFrame(3, 50e-6, 32e-9, false))
	if leased(c) {
		t.Fatal("the lease stood on unproved")
	}
	c.OnFrame(spiFrame(4, 50e-6, 0, true))
	if !c.ana.resOK || leased(c) {
		t.Fatalf("the live view: ok %v, leased %v", c.ana.resOK, leased(c))
	}
	if p := c.busPane(c.snap()); saysReads(p) {
		t.Errorf("facts %+v on the live view", p.Facts)
	}
	// where the live view cannot resolve the bus it is not tried: the
	// packets would only blink
	c.eng.SetTdiv(500e-6)
	c.OnFrame(spiFrame(5, 500e-6, 0, true))
	for i := range 5 {
		*now = now.Add(2 * leaseRetryMax)
		c.OnFrame(spiFrame(uint64(6+i), 500e-6, 512e-9, false))
		if !c.ana.resOK || !leased(c) {
			t.Fatalf("500 us/div: ok %v (%s), leased %v", c.ana.resOK, c.ana.res.Error, leased(c))
		}
	}
	c.switchWS(wsview.Scope)
	c.OnFrame(spiFrame(20, 500e-6, 0, true))
	if leased(c) || c.ana.rawKey != "" {
		t.Fatalf("BUS left: leased %v, key %q", leased(c), c.ana.rawKey)
	}
}

// The live view tried again and still too coarse waits twice as long each
// time, to a minute.
// TRLC-LINKS: REQ-DSO-214
func TestLeaseRetryBacksOff(t *testing.T) {
	a, now := &anaState{}, time.Unix(1000, 0)
	for _, sec := range []int{2, 4, 8, 16, 32, 60, 60} {
		want := time.Duration(sec) * time.Second
		a.leaseBegun("k", 1e-6, now)
		if a.rawWait != want {
			t.Fatalf("wait %v, want %v", a.rawWait, want)
		}
		a.rawKey = ""
	}
	if a.leaseBegun("other", 1e-6, now); a.rawWait != leaseRetryFirst {
		t.Fatalf("other settings wait %v", a.rawWait)
	}
}

// A record that begins inside a byte decodes a byte of its own before the
// packet; the sheet's summary and the packet list count the same bytes.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-214
func TestSheetSummaryCountsTheListsBytes(t *testing.T) {
	c, _, _ := spiCtl(t, wsview.Bus)
	c.eng.SetTdiv(100e-6)
	c.OnFrame(spiFrameFrom(1, 100e-6, 32e-9, 275e-6, false)) // inside a burst: its tail, then two whole ones
	if n := len(c.ana.res.Bytes); n <= 16 {
		t.Fatalf("%d bytes decoded: the record holds no cut byte", n)
	}
	rows, _ := busRows(&c.ana)
	if len(rows) != 3 || rows[0].Complete || len(rows[1].Bytes) != 8 || len(rows[2].Bytes) != 8 {
		t.Fatalf("list %+v", rows)
	}
	count, text := listedPackets(c.ana.res, rows, c.ana.live, false)
	if count != "3 packets, 1 cut, 16 bytes in the whole ones" || text != "48 69 20 55 AA 0F F0 0A 48 69 20 55 AA 0F F0 0A" {
		t.Errorf("summary %q, %q", count, text)
	}
}

// saysReads reports that BUS says which records its pictures are read from.
// TRLC-LINKS: REQ-DSO-214
func saysReads(p *wsview.BusPane) bool {
	return slices.ContainsFunc(p.Facts, func(f wsview.Fact) bool { return f.Name == "Decodes" && strings.HasSuffix(f.Value, " records") })
}
