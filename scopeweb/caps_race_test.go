// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEWEB

package scopeweb_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine/fanout"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/scopeweb"
	"github.com/labeth/open-dso-core/webserver/wire"
)

// A slow capabilities build (reading an older user calibration before a newer
// one is installed) must never revert s.caps.hash or stamp the stale document
// with a higher caps_gen than the newer document.
// TRLC-LINKS: REQ-DSO-164
func TestCapsGenNeverRevertsOnConcurrentCapsEdit(t *testing.T) {
	b := halfake.New(halfake.Config{})
	st := instrument.State{TimeDivS: 1e-6, Running: true, Channels: []hal.Channel{
		{On: true, VoltsDiv: 1, Probe: 1, Impedance: 1e6},
		{On: true, VoltsDiv: 1, Probe: 1, Impedance: 1e6},
	}}
	m := instrument.New(st, nil)
	fo := fanout.NewFrames()

	var calVal atomic.Int32
	calVal.Store(1)
	var gateArmed atomic.Bool
	enteredA := make(chan struct{})
	releaseA := make(chan struct{})

	sc := scopeweb.New(scopeweb.Config{
		Board: b, Instrument: m, Frames: fo, Version: "test", Product: "open-dso test",
		CapsEdit: func(c *wire.Caps) {
			v := calVal.Load()
			c.Vertical.ChainF3Hz = float64(v) * 1e6
			if gateArmed.CompareAndSwap(true, false) {
				close(enteredA)
				<-releaseA
			}
		},
	})

	d0 := sc.CapsDocument()
	if d0.Gen != 1 || d0.Vertical.ChainF3Hz != 1e6 {
		t.Fatalf("initial caps = (gen=%d, f3=%g), want (1, 1e6)", d0.Gen, d0.Vertical.ChainF3Hz)
	}

	gateArmed.Store(true)
	doneA := make(chan wire.Caps, 1)
	go func() { doneA <- sc.CapsDocument() }()
	<-enteredA

	calVal.Store(2)
	doneB := make(chan wire.Caps, 1)
	go func() { doneB <- sc.CapsDocument() }()

	// Before the fix, B does not wait for A and completes immediately with gen=2
	// before A resumes and overwrites hash with the stale doc at gen=3.
	var docB wire.Caps
	gotB := false
	select {
	case docB = <-doneB:
		gotB = true
	case <-time.After(30 * time.Millisecond):
	}
	close(releaseA)

	docA := <-doneA
	if !gotB {
		docB = <-doneB
	}
	docC := sc.CapsDocument()

	if docA.Vertical.ChainF3Hz != 1e6 || docB.Vertical.ChainF3Hz != 2e6 || docC.Vertical.ChainF3Hz != 2e6 {
		t.Fatalf("unexpected chain_f3_hz: A=%g B=%g C=%g", docA.Vertical.ChainF3Hz, docB.Vertical.ChainF3Hz, docC.Vertical.ChainF3Hz)
	}
	if docA.Gen >= docB.Gen {
		t.Fatalf("stale caps A got gen=%d >= newer caps B gen=%d", docA.Gen, docB.Gen)
	}
	if docC.Gen != docB.Gen {
		t.Fatalf("caps hash reverted: C got gen=%d after B gen=%d with identical state", docC.Gen, docB.Gen)
	}
}
