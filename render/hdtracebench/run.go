// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package hdtracebench

import (
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// WantRate is the pictures a second at which software traces are quick
// enough (touchui.Board.FastTraces, the touch design's check U6), and
// WantShare the part of one core they may take at that rate: the rest is for
// the acquisition, the measurements and the decoder.
const (
	WantRate  = 25
	WantShare = 0.5
)

// The page of the scope's framebuffer.
const (
	pageW, pageH = 1024, 600
	// PageBytes is its size: 32 bits a pixel, rows without a gap.
	PageBytes = pageW * pageH * 4
)

// leastPictures is how many pictures of a scene are drawn whatever the time.
const leastPictures = 20

// Options are what Run may use.
type Options struct {
	// Page is the mapped framebuffer, PageBytes long; nil: ordinary memory,
	// which a copy reaches faster than a scope's screen.
	Page []byte
	// Back and Present are a display's own back buffer, PageBytes long, and
	// its way from there to the screen; without Present, Page is used.
	Back    []byte
	Present func() error
	// Each is the time a scene is drawn for; 0: two seconds.
	Each time.Duration
	// Least is how many pictures of a scene are drawn whatever the time; 0:
	// twenty.
	Least int
	// Scenes are the scenes drawn; nil: Scenes().
	Scenes []Scene
	// Next is told of every scene before it is made ready; false ends the run.
	Next func(Scene) bool
}

// Times are a scene's times a picture, medians but for Worst.
type Times struct {
	Scene  Scene
	Traces time.Duration // the four traces, with halo and afterglow
	// Picture is all of it: the interface around the plot, the plot's
	// ground, the traces, the copies to the screen.
	Picture time.Duration
	Worst   time.Duration // of twenty pictures the slowest one
	N       int
}

// Rate is the pictures a second one core draws, doing nothing else.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (t Times) Rate() float64 { return float64(time.Second) / float64(max(t.Picture, 1)) }

// Share is the part of a core that WantRate pictures a second take.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (t Times) Share() float64 { return WantRate / t.Rate() }

// Fast reports whether every scene but the stress ones is drawn within its
// share, its slowest pictures in the time of one.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func Fast(ts []Times) bool {
	for _, t := range ts {
		if !t.Scene.Stress && (t.Share() > WantShare || t.Worst > time.Second/WantRate) {
			return false
		}
	}
	return len(ts) > 0
}

// Run draws every scene for a while as the display does (a canvas, copied to
// the framebuffer's back buffer, copied to the screen), writes a table to w
// and returns the times.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func Run(w io.Writer, o Options) []Times {
	page := o.Page
	if len(page) < PageBytes {
		page = make([]byte, PageBytes)
	}
	each := o.Each
	if each <= 0 {
		each = 2 * time.Second
	}
	scenes := o.Scenes
	if scenes == nil {
		scenes = Scenes()
	}
	r := newRig(page, o)
	_, _ = fmt.Fprintf(w, "interface %s, ground %s, copy to the back buffer %s, copy to the screen %s\n\n",
		ms(r.ui), ms(r.median(r.ground)), ms(r.median(r.toBack)), ms(r.median(r.toPage)))
	_, _ = fmt.Fprintf(w, "%-22s %9s %9s %9s %9s %8s\n", "four channels", "traces", "picture", "1 in 20", "a second", "core")
	var out []Times
	for _, s := range scenes {
		if o.Next != nil && !o.Next(s) {
			break
		}
		t := r.scene(s, each)
		out = append(out, t)
		note := ""
		if s.Stress {
			note = "  (stress: not judged)"
		}
		_, _ = fmt.Fprintf(w, "%-22s %9s %9s %9s %9.0f %6.0f %%%s\n", s.Name, ms(t.Traces), ms(t.Picture), ms(t.Worst), t.Rate(), 100*t.Share(), note)
	}
	word := "NO"
	if Fast(out) {
		word = "YES"
	}
	_, _ = fmt.Fprintf(w, "\nfast enough: %s (wanted: %d pictures a second from at most %.0f %% of one core)\n", word, WantRate, 100*WantShare)
	return out
}

// ms is d in milliseconds.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func ms(d time.Duration) string { return fmt.Sprintf("%.2f ms", float64(d)/1e6) }

// rig is the display Run draws on.
type rig struct {
	canvas *render.Image32
	back   []byte
	page   []byte
	show   func() error  // the display's own way to the screen; nil: page
	least  int           // pictures a scene, at least
	ui     time.Duration // the interface around a plot
}

// newRig times the interface: the touch layout's head, dock and
// drawer round a plot with no record in it.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func newRig(page []byte, o Options) *rig {
	r := &rig{canvas: render.NewImage32(&render.Metrics1024x600, hal.ARGB8888), back: o.Back, page: page[:PageBytes], show: o.Present, least: o.Least}
	if len(r.back) < PageBytes {
		r.back = make([]byte, PageBytes)
	}
	if r.least <= 0 {
		r.least = leastPictures
	}
	v, hd := around(), &render.HD{}
	r.ui = r.median(func() { hd.RenderHD(r.canvas, nil, v, true) })
	return r
}

// around is the interface beside a plot without a record: four channels, their
// readings and a drawer of settings.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func around() *touchui.View {
	val := func(id string, v float64, unit string) touchui.Value { return touchui.Value{ID: id, V: v, Unit: unit} }
	v := &touchui.View{
		State:   touchui.State{Drawer: true, On: [4]bool{true, true, true, true}, OwnColours: true},
		Run:     touchui.Run{State: touchui.Running},
		Time:    touchui.Timebase{Div: val("time.tdiv", 1e-3, "s"), Delay: val("time.trig_pos", 0, "s")},
		Memory:  touchui.Memory{Rate: val("acq.rate", 5e8, "Sa/s"), Depth: val("acq.depth", 1e6, "pts")},
		Trigger: touchui.Trigger{Type: "Edge", Mode: "Auto", Icon: "edge.rise", Level: val("trig.level", 0.5, "V"), At: 0.5},
		Window:  [2]float64{0, 1},
		Drawer:  touchui.Drawer{ID: "ch1", Title: "CH1"},
	}
	for ch := range v.Channels {
		c := &v.Channels[ch]
		c.Scale, c.Position, c.Coupling, c.Probe = val("ch.vdiv", 0.5, "V"), val("ch.pos", 0, "V"), "DC", "10×"
		c.Readings = [2]touchui.Value{val("meas.pkpk", 3.3, "V"), val("meas.freq", 1e3, "Hz")}
	}
	for i := range touchui.DrawerRows {
		v.Drawer.Rows = append(v.Drawer.Rows, touchui.Control{Row: "ch1.vdiv", Kind: touchui.Stepper, Label: "Scale " + string(rune('1'+i)), Value: v.Channels[0].Scale})
	}
	return v
}

// median is do's median time.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (r *rig) median(do func()) time.Duration {
	ts := make([]time.Duration, r.least)
	for i := range ts {
		t0 := time.Now()
		do()
		ts[i] = time.Since(t0)
	}
	slices.Sort(ts)
	return ts[len(ts)/2]
}

// ground paints the plot.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (r *rig) ground() { r.canvas.Fill(Ground) }

// toBack copies the canvas to the framebuffer's back buffer, as
// scopeapp's screen does.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (r *rig) toBack() { copy(r.back, r.canvas.Pix) }

// toPage copies the back buffer to the screen, as the board does. A display
// that fails to is not timed the worse for it: its owner sees the error.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (r *rig) toPage() {
	if r.show != nil {
		_ = r.show()
		return
	}
	copy(r.page, r.back)
}

// scene draws scene s for a time.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (r *rig) scene(s Scene, each time.Duration) Times {
	p := New(s)
	r.ground()
	p.Next(r.canvas) // the first picture finds its buffers
	var traces, whole []time.Duration
	for t0 := time.Now(); len(whole) < r.least || time.Since(t0) < each; {
		a := time.Now()
		r.ground()
		b := time.Now()
		p.Next(r.canvas)
		c := time.Now()
		r.toBack()
		r.toPage()
		traces = append(traces, c.Sub(b))
		whole = append(whole, time.Since(a)+r.ui)
	}
	slices.Sort(traces)
	slices.Sort(whole)
	return Times{Scene: s, Traces: traces[len(traces)/2], Picture: whole[len(whole)/2], Worst: whole[len(whole)*19/20], N: len(whole)}
}
