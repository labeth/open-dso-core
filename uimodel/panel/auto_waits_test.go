// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// rollingEng is a scope on a protocol's FPGA image whose edge trigger rolls
// from 50 ms/div, as the SDS1000CML+: the roll keeps the image it started
// on, and a trigger set back to an edge gets the general one only on a
// faster timebase.
type rollingEng struct {
	*fakeEng
	protocol *bool // still on the protocol's image
}

// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func (e rollingEng) Snapshot() instrument.Stats {
	st := e.fakeEng.Snapshot()
	if st.SerialMode == 0 && st.TrigType == 0 && st.TdivS < 50e-3*0.999 {
		*e.protocol = false
	}
	st.Image = choose(*e.protocol, "frame", "general")
	return st
}

// AUTO from 50 ms/div with a protocol trigger's image loaded waits for no
// image the roll view keeps: it leaves the timebase first.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func TestAutoFromARollingTimebaseWaitsForNoImage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		wave := square(1e4, 0, 3.3)
		b := newSimBench(t, func(tt, _ float64, _ int) float64 { return wave(tt) })
		protocol := true
		b.c.eng = rollingEng{b.eng, &protocol}
		b.eng.set(func(st *instrument.Stats) { st.SerialMode = 1 })
		b.c.setTdivNearest(50e-3)
		if st := b.c.eng.Snapshot(); st.TdivS < 49e-3 || st.Image != "frame" {
			t.Fatalf("at %g s/div on the %q image: the test shows nothing", st.TdivS, st.Image)
		}
		t0 := time.Now()
		if _, ok := b.c.autosetSweep(make(chan struct{}), goalBus); !ok {
			t.Fatal("no signal found")
		}
		if d := time.Since(t0); d >= imageWait {
			t.Fatalf("the sweep took %v: it waited out the image", d)
		}
	})
}

// BUS's lease of deep records ends as AUTO starts, and a record still being
// decoded then takes none again: AUTO reads the records it asks for.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func TestAutoEndsTheBusLease(t *testing.T) {
	eng := &namedLeaseEng{fakeEng: newEng()}
	c := newCtl(eng, &fakeFE{idx: [2]int{8, 8}}, testTdivs, 500e-6, t.Logf)
	c.mu.Lock()
	c.decProto, c.ui.ws, c.ui.busEye = framecalc.ProtoFlexRay, wsview.Bus, true
	c.mu.Unlock()
	eng.take()
	c.holdBusLease(32e-9)
	c.leaseEyeRaw()
	if got := eng.take(); !slices.Equal(got, []string{"samples 3.2e-08 10s", "eye 3s"}) {
		t.Fatalf("leases %v: the test shows nothing", got)
	}
	c.mu.Lock()
	c.autosetBusy = true
	c.mu.Unlock()
	c.endBusRaw()
	c.endEyeRaw()
	if got := eng.take(); !slices.Equal(got, []string{"samples 0 0s", "eye 0s"}) {
		t.Fatalf("as AUTO starts: leases %v, want both ended", got)
	}
	c.holdBusLease(32e-9) // the decode in flight
	c.holdBusLease(0)
	c.leaseEyeRaw()
	if got := eng.take(); len(got) != 0 {
		t.Fatalf("a decode in flight leased %v while AUTO runs", got)
	}
	c.mu.Lock()
	c.autosetBusy = false
	c.mu.Unlock()
	c.holdBusLease(32e-9)
	if got := eng.take(); len(got) != 1 {
		t.Fatalf("after AUTO: leases %v, want BUS's again", got)
	}
}
