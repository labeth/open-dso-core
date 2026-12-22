// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"testing"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// What the display loop does every tick (HUD), every new frame (OnFrame) and
// every picture (render.Render), in the states a user leaves the scope in.
// go test ./uimodel/panel -run - -bench 'Frame(HUD|New|Picture|Publish|Lamps)' -benchmem

// frameState is a state the frame benchmarks run in.
type frameState struct {
	name  string
	frame *sample.Frame
	set   func(c *Controller, e *fakeEng, fe *stateFE)
}

// TRLC-LINKS: REQ-DSO-211
func frameStates() []frameState {
	bus := func(c *Controller, _ *fakeEng, _ *stateFE) {
		c.mu.Lock()
		c.decProto, c.decBaud, c.decChA, c.decChB = framecalc.ProtoUART, 9600, 0, 1
		c.mu.Unlock()
		c.switchWS(wsview.Bus)
	}
	uart := uartFrame([]string{"HELLO", "WORLD"}, 9600, 1e-3, 1e-6, 20000)
	tone := toneFrame("")
	return []frameState{
		{"scope", tone, func(*Controller, *fakeEng, *stateFE) {}},
		{"scopeAC", tone, func(_ *Controller, _ *fakeEng, fe *stateFE) { _ = fe.SetCoupling(0, 1); _ = fe.SetCoupling(1, 1) }},
		{"measure", tone, func(c *Controller, _ *fakeEng, _ *stateFE) { c.switchWS(wsview.Measure) }},
		{"measureAll", tone, func(c *Controller, _ *fakeEng, _ *stateFE) {
			c.switchWS(wsview.Measure)
			c.mu.Lock()
			c.ui.measAll = true
			c.mu.Unlock()
		}},
		{"bus", uart, bus},
		{"busEye", uart, func(c *Controller, e *fakeEng, fe *stateFE) {
			bus(c, e, fe)
			c.mu.Lock()
			c.ui.busEye = true
			c.mu.Unlock()
		}},
		{"sheet", tone, func(c *Controller, _ *fakeEng, _ *stateFE) { c.button(KeyTrigMenu) }},
		{"fft", tone, func(c *Controller, _ *fakeEng, _ *stateFE) { c.switchWS(wsview.Spectrum) }},
		{"compare", tone, func(c *Controller, _ *fakeEng, _ *stateFE) { c.switchWS(wsview.Compare) }},
		{"serialArmed", tone, func(_ *Controller, e *fakeEng, _ *stateFE) {
			e.set(func(st *instrument.Stats) { st.SerialMode = 1 })
			e.SetSerialParams(engine.SerialParams{Bytes: []int{0x55, 0xAA}})
		}},
	}
}

// open is a controller in the state, its frame analysed several times.
// TRLC-LINKS: REQ-DSO-211
func (st *frameState) open(b *testing.B) (*Controller, *sample.Frame) {
	b.Helper()
	c, fe := stateC(&testing.T{})
	eng, ok := c.eng.(*fakeEng)
	if !ok {
		b.Fatal("the panel's engine is not the fake one")
	}
	st.set(c, eng, fe)
	f := *st.frame
	f.Seq, f.ContentID = 1000, 1000
	for range 20 {
		f.Seq++
		f.ContentID++
		c.OnFrame(&f)
	}
	return c, &f
}

// TRLC-LINKS: REQ-DSO-168
func BenchmarkFrameHUD(b *testing.B) {
	for _, st := range frameStates() {
		b.Run(st.name, func(b *testing.B) {
			c, _ := st.open(b)
			b.ReportAllocs()
			for b.Loop() {
				c.HUD(2)
			}
		})
	}
}

// TRLC-LINKS: REQ-DSO-168
func BenchmarkFrameNew(b *testing.B) {
	for _, st := range frameStates() {
		b.Run(st.name, func(b *testing.B) {
			c, f := st.open(b)
			b.ReportAllocs()
			for b.Loop() {
				f.Seq++
				f.ContentID++
				c.OnFrame(f)
			}
		})
	}
}

// The whole frame: a new record analysed, the HUD built, the picture drawn.
// TRLC-LINKS: REQ-DSO-168
func BenchmarkFramePicture(b *testing.B) {
	for _, st := range frameStates() {
		b.Run(st.name, func(b *testing.B) {
			c, f := st.open(b)
			sf := render.NewImage565(&render.Metrics800x480)
			b.ReportAllocs()
			for b.Loop() {
				f.Seq++
				f.ContentID++
				c.OnFrame(f)
				hud := c.HUD(2)
				hud.SampleS, hud.Trigd = f.SampleS, true
				render.Render(sf, f, hud, true)
			}
		})
	}
}

// The picture alone, of a new record.
// TRLC-LINKS: REQ-DSO-168
func BenchmarkFrameRender(b *testing.B) {
	for _, st := range frameStates() {
		b.Run(st.name, func(b *testing.B) {
			c, f := st.open(b)
			sf := render.NewImage565(&render.Metrics800x480)
			hud := c.HUD(2)
			hud.SampleS, hud.Trigd = f.SampleS, true
			b.ReportAllocs()
			for b.Loop() {
				f.Seq++
				f.ContentID++
				render.Render(sf, f, hud, true)
			}
		})
	}
}

// The remote's snapshot (at most every syncPublishEvery, while a remote
// waits, and at each key).
// TRLC-LINKS: REQ-DSO-211
func BenchmarkFramePublish(b *testing.B) {
	for _, st := range frameStates() {
		b.Run(st.name, func(b *testing.B) {
			c, _ := st.open(b)
			b.ReportAllocs()
			for b.Loop() {
				c.publish()
			}
		})
	}
}

// The lamps' tick (the panel loop's).
// TRLC-LINKS: REQ-DSO-135
func BenchmarkFrameLamps(b *testing.B) {
	c, _ := stateC(&testing.T{})
	b.ReportAllocs()
	for b.Loop() {
		c.SyncLEDs()
	}
}
