// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"bytes"
	"math"
	"sync"
	"testing"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/sample"
)

// forgetRecords empties everything kept between redraws of the traces.
// TRLC-LINKS: REQ-DSO-021
func forgetRecords() {
	dcShifts.slot = [recordSlots]struct {
		key recordKey[uint8]
		v   int
	}{}
	qMeans.slot = [recordSlots]struct {
		key recordKey[uint16]
		v   float64
	}{}
	denseCache8.slot = [recordSlots]struct {
		key  denseKey[uint8]
		cols denseCols[uint8]
	}{}
	denseCache16.slot = [recordSlots]struct {
		key  denseKey[uint16]
		cols denseCols[uint16]
	}{}
	mathCache.key = mathKey{}
	codeRowCache.e = [4]*codeRowEntry{}
}

// deepFrame is a two-channel record of n samples, seed varying its content;
// fine gives it precision words.
// TRLC-LINKS: REQ-DSO-021
func deepFrame(n int, seq uint64, seed float64, fine bool) *sample.Frame {
	f := &sample.Frame{Seq: seq, WinPoints: n, TriggerAt: float64(n)/2 + 0.3, SampleS: 1e-9}
	for ch := range 2 {
		tr := sample.Trace{Ch: ch, Codes8: make([]uint8, n), Valid: n}
		if fine {
			tr.Precision = make([]uint16, n)
		}
		for i := range n {
			v := 140 + 45*math.Sin(float64(i)*0.013*(seed+float64(ch))) + 30*math.Cos(float64(i)*0.0007+seed)
			tr.Codes8[i] = uint8(v)
			if fine {
				tr.Precision[i] = uint16(v * 256)
			}
		}
		f.Traces = append(f.Traces, tr)
	}
	return f
}

// cacheScene is what one picture is drawn from.
type cacheScene struct {
	f   *sample.Frame
	hud HUD
	m   *Metrics
}

// draw is the scene's pixels.
// TRLC-LINKS: REQ-DSO-021
func (s *cacheScene) draw() []byte {
	measMu.Lock() // the readouts refresh by the clock: here, at every draw
	clear(measSlots[:])
	measMu.Unlock()
	sf := NewImage565(s.m)
	Render(sf, s.f, s.hud, true)
	return sf.Pix
}

// TestRedrawAfterAnyChangeIsAFreshDraw changes one input at a time between
// two draws and compares the second with a draw that kept nothing: a trace
// left over from before the change is the worst picture a scope can show.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-096
func TestRedrawAfterAnyChangeIsAFreshDraw(t *testing.T) {
	const n = 12000
	changes := []struct {
		name string
		same bool // may leave the picture as it was
		do   func(s *cacheScene)
	}{
		{"nothing", true, func(*cacheScene) {}},
		{"a new record", false, func(s *cacheScene) { s.f = deepFrame(n, 2, 2, s.f.Precision(0) != nil) }},
		{"a new record in the same buffers", false, func(s *cacheScene) {
			g := deepFrame(n, 2, 2, s.f.Precision(0) != nil)
			s.f.Seq = 2
			for ch := range 2 {
				copy(s.f.Traces[ch].Codes8, g.Traces[ch].Codes8)
				copy(s.f.Traces[ch].Precision, g.Traces[ch].Precision)
			}
		}},
		{"another record of the same Seq", false, func(s *cacheScene) { s.f = deepFrame(n, 1, 2, s.f.Precision(0) != nil) }},
		{"a shorter record", false, func(s *cacheScene) { s.f.SetLen(n * 3 / 4) }},
		{"precision words come or go", true, func(s *cacheScene) {
			g := deepFrame(n, 1, 1, s.f.Precision(0) == nil)
			for ch := range 2 {
				s.f.Traces[ch].Precision = g.Traces[ch].Precision
			}
		}},
		{"one channel's words go", true, func(s *cacheScene) { s.f.Traces[1].Precision = nil }},
		{"held samples", false, func(s *cacheScene) {
			h := make([]bool, n)
			for i := n / 4; i < n/2; i++ {
				h[i] = true
			}
			s.f.Traces[0].Held = h
			s.f.Flags.Set(sample.Roll, true)
		}},
		{"interpolated", true, func(s *cacheScene) { s.f.Flags.Set(sample.Interp, true) }},
		{"codes a division", false, func(s *cacheScene) { s.f.Traces[0].CodesPerDiv = 40 }},
		{"the trigger's place", false, func(s *cacheScene) { s.f.TriggerAt += 333.25 }},
		{"the window", false, func(s *cacheScene) { s.f.WinPoints = n / 2 }},
		{"C1 AC", false, func(s *cacheScene) { s.hud.Ch[0].Cpl = dsp.CoupleAC }},
		{"C1 GND", false, func(s *cacheScene) { s.hud.Ch[0].Cpl = dsp.CoupleGND }},
		{"C2 AC", false, func(s *cacheScene) { s.hud.Ch[1].Cpl = dsp.CoupleAC }},
		{"C1 inverted", false, func(s *cacheScene) { s.hud.Ch[0].Inv = true }},
		{"C1 magnified", false, func(s *cacheScene) { s.hud.Ch[0].Zoom = 2 }},
		{"C1 V/div", false, func(s *cacheScene) { s.hud.Ch[0].VdivV = 0.7 }},
		{"C2 V/div", false, func(s *cacheScene) { s.hud.Ch[1].VdivV = 0.3 }},
		{"C1 probe", false, func(s *cacheScene) { s.hud.Ch[0].Probe = 10 }},
		{"C2 offset", false, func(s *cacheScene) { s.hud.Ch[1].OffV = 0.4 }},
		{"C1 off", false, func(s *cacheScene) { s.hud.Ch[0].Show, s.hud.ChanExplicit = false, true }},
		{"math mode", false, func(s *cacheScene) { s.hud.MathMode = 2 }},
		{"math product", false, func(s *cacheScene) { s.hud.MathMode = 4 }},
		{"math off", false, func(s *cacheScene) { s.hud.MathMode = 0 }},
		{"time zoom", false, func(s *cacheScene) { s.hud.Zoom = 3 }},
		{"pan", true, func(s *cacheScene) { s.hud.Zoom, s.hud.ZoomOff = 3, 0.21 }},
		{"trigger position", false, func(s *cacheScene) { s.hud.TrigPosFrac = 0.3 }},
		{"a menu beside the plot", false, func(s *cacheScene) { s.hud.UI.Layout.MenuW = 30 }},
		{"a pane above the plot", false, func(s *cacheScene) { s.hud.UI.Layout.PlotTop = 120 }},
		{"the decode strip", false, func(s *cacheScene) { s.hud.DecProto, s.hud.DecBaud = 1, 115200 }},
		{"the instrument frame", false, func(s *cacheScene) { s.hud.UI.Layout.Shell = true }},
		{"another screen", false, func(s *cacheScene) { s.m = &Metrics1024x600 }},
	}
	for _, fine := range []bool{false, true} {
		for _, start := range []struct {
			name string
			do   func(h *HUD)
		}{
			{"DC", func(*HUD) {}},
			{"AC inverted", func(h *HUD) {
				h.Ch[0].Cpl, h.Ch[0].Inv = dsp.CoupleAC, true
				h.Ch[1].Cpl = dsp.CoupleAC
			}},
		} {
			for _, c := range changes {
				mk := func() *cacheScene {
					h := defaultHUD()
					h.Ch[0].Show, h.Ch[1].Show, h.NumChans = true, true, 2
					h.MathMode, h.Zoom, h.TrigPosFrac = 1, 1, 0.5
					start.do(&h)
					return &cacheScene{f: deepFrame(n, 1, 1, fine), hud: h, m: m800}
				}
				s := mk()
				forgetRecords()
				before := s.draw()
				if !bytes.Equal(s.draw(), before) {
					t.Fatalf("fine %v, %s: the redraw differs from the draw", fine, start.name)
				}
				c.do(s)
				got := s.draw()
				forgetRecords()
				if !bytes.Equal(got, s.draw()) {
					t.Errorf("fine %v, %s, then %s: the redraw is not a fresh draw's", fine, start.name, c.name)
				}
				if start.name == "DC" && !c.same && bytes.Equal(got, before) {
					t.Errorf("fine %v, then %s: the picture did not change", fine, c.name)
				}
			}
		}
	}
}

// TestZoomedViewAfterAnyChange is TestRedrawAfterAnyChangeIsAFreshDraw zoomed
// into a live envelope, where the trace is the frame's view window and its AC
// coupling is by the whole record's mean.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-096
func TestZoomedViewAfterAnyChange(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(s *cacheScene, v *sample.Detail)
	}{
		{"AC", func(s *cacheScene, _ *sample.Detail) { s.hud.Ch[0].Cpl = dsp.CoupleAC }},
		{"GND", func(s *cacheScene, _ *sample.Detail) { s.hud.Ch[0].Cpl = dsp.CoupleGND }},
		{"inverted", func(s *cacheScene, _ *sample.Detail) { s.hud.Ch[0].Inv = true }},
		{"a new view", func(s *cacheScene, v *sample.Detail) {
			s.f.Seq = 2
			for i := range v.Frame.Codes8(0) {
				v.Frame.Codes8(0)[i] ^= 0x20
			}
		}},
		{"AC and a new record under the same view", func(s *cacheScene, _ *sample.Detail) {
			s.hud.Ch[0].Cpl = dsp.CoupleAC
			s.draw()
			s.f.Seq = 2
			for i := range s.f.Codes8(0) {
				s.f.Codes8(0)[i] += 30
			}
		}},
		{"zoomed out", func(s *cacheScene, _ *sample.Detail) { s.hud.Zoom = 1 }},
	} {
		f, v := zoomFrame(120)
		setView(f, v)
		h := defaultHUD()
		h.TdivS, h.Zoom, h.TrigPosFrac = 200e-6, 50, 0.5
		s := &cacheScene{f: f, hud: h, m: m800}
		if _, _, _, ok := zoomView(f, h, frameValid(f)); !ok {
			t.Fatal("the scene does not draw the view window")
		}
		forgetRecords()
		before := s.draw()
		c.do(s, v)
		got := s.draw()
		forgetRecords()
		if !bytes.Equal(got, s.draw()) {
			t.Errorf("then %s: the redraw is not a fresh draw's", c.name)
		}
		if bytes.Equal(got, before) {
			t.Errorf("then %s: the picture did not change", c.name)
		}
	}
}

// TestConcurrentRendersKeepTheirPictures draws from several goroutines at
// once, as the display and a screen grab do, each with settings of its own
// over the same frame: none shows another's window or coupling.
// TRLC-LINKS: REQ-DSO-021
func TestConcurrentRendersKeepTheirPictures(t *testing.T) {
	for k, fine := range []bool{false, true} {
		f := deepFrame(8000, uint64(9+k), 1, fine)
		scenes := make([]*cacheScene, 6)
		want := make([][]byte, len(scenes))
		for i := range scenes {
			h := defaultHUD()
			h.Ch[0].Show, h.Ch[1].Show, h.NumChans = true, true, 2
			h.MathMode, h.Zoom, h.TrigPosFrac = 1+i%4, 1+i%3, 0.5
			h.Ch[0].Cpl, h.Ch[1].Inv = i%3, i%2 == 1
			scenes[i] = &cacheScene{f: f, hud: h, m: m800}
			forgetRecords()
			want[i] = scenes[i].draw()
		}
		var wg sync.WaitGroup
		for i := range scenes {
			wg.Go(func() {
				for range 12 {
					if !bytes.Equal(scenes[i].draw(), want[i]) {
						t.Errorf("fine %v: scene %d drew another's picture", fine, i)
						return
					}
				}
			})
		}
		wg.Wait()
	}
}

// TestStepsAreTheQuotients holds the stepped i*num/den to the division, for
// every plot width there is and records from none to the deepest: past a
// 32-bit int's product too.
// TRLC-LINKS: REQ-DSO-021
func TestStepsAreTheQuotients(t *testing.T) {
	dens := []int{1, 2, 3, 7, sgCols, sgRows}
	for _, m := range []*Metrics{&Metrics800x480, &Metrics1024x600, &Metrics1280x800} {
		for _, w := range []int{m.W, m.W - 1, m.W - 30, m.W - 116, m.W - 117, ShellPlotColumns(m), ShellPlotColumns(m) - 1} {
			dens = append(dens, w)
		}
	}
	nums := []int{1<<20 - 1, 1 << 20, 1<<24 + 7, 1<<31 - 1}
	for n := range 4200 {
		nums = append(nums, n)
	}
	for _, den := range dens {
		for _, num := range nums {
			s := steps(num, den)
			for i := range den + 1 {
				if want := int64(i) * int64(num) / int64(den); int64(s.v) != want {
					t.Fatalf("%d*%d/%d: %d, want %d", i, num, den, s.v, want)
				}
				if i < den {
					s.next()
				}
			}
		}
	}
}
