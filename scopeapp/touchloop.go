// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"runtime"
	"time"

	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/panel"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// TouchScreen is where the touch layout's pictures go. A board whose FPGA draws
// traces under the picture has one of its own (Display.Touch), as the plane and
// the picture over it must change together.
type TouchScreen interface {
	// Begin gives the canvas for a picture of frame f. Where f has the FPGA
	// draw the traces, its plot is left transparent.
	Begin(f *touchui.Frame) render.Canvas
	// Show puts up the picture drawn for f; again asks for another one soon.
	Show(f *touchui.Frame) (again bool, err error)
	// Blank puts up a black screen (the light goes off next).
	Blank()
	// Light switches the backlight.
	Light(on bool) error
	// Plane reports whether anything but software draws traces.
	Plane() bool
}

// plainTouch is the touch layout on any screen: software draws it all.
type plainTouch struct{ scr Screen }

// Begin implements TouchScreen.
// TRLC-LINKS: REQ-DSO-401
func (p plainTouch) Begin(*touchui.Frame) render.Canvas { return p.scr.Canvas() }

// Show implements TouchScreen.
// TRLC-LINKS: REQ-DSO-401
func (p plainTouch) Show(*touchui.Frame) (bool, error) { p.scr.Present(); return false, nil }

// Blank implements TouchScreen.
// TRLC-LINKS: REQ-DSO-401
func (p plainTouch) Blank() { p.scr.Canvas().Fill(render.RGB(0, 0, 0)); p.scr.Present() }

// Light implements TouchScreen.
// TRLC-LINKS: REQ-DSO-401
func (p plainTouch) Light(on bool) error { return p.scr.SetLight(on) }

// Plane implements TouchScreen.
// TRLC-LINKS: REQ-DSO-402
func (p plainTouch) Plane() bool { return false }

// touchLayout is the layout's controller: panel.HD.
type touchLayout interface {
	View(v *touchui.View, f *sample.Frame)
	Shown(targets []gesture.Target)
	Changes() uint64
}

// touchModel is what the loop asks of the UI model.
type touchModel interface {
	OnFrame(f *sample.Frame)
	Screen() panel.Screen
	HUD(chans int) render.HUD
}

// touchFrames are the frames: fanout.Fanout.
type touchFrames interface {
	WithFrame(fn func(*sample.Frame))
}

// The loop's times.
const (
	touchTick    = 15 * time.Millisecond  // a new record or a change is seen
	touchPicture = 40 * time.Millisecond  // the least from one picture to the next
	touchStill   = 200 * time.Millisecond // the most while nothing seems to change: a notice, the clock
	touchRest    = 500 * time.Millisecond // the most a single processor rests from a picture
	touchLiveFor = 300 * time.Millisecond // a record this young is live
	touchMaxHits = render.HDTargets

	touchPlaneUp = 250 * time.Millisecond // a plane shown this long has the record that came
	touchSteady  = 3 * time.Second        // records no further apart come steadily
)

// asleep is the frame of a screen without a plane.
var asleep = touchui.Frame{Traces: touchui.BySoftware}

// touchLoop is the touch layout's drawing loop: the view to a picture over its
// plane, and what can be hit in it back to the controller. The fingers, keys
// and knobs are the controller's, on the panel's goroutine; this one is run by
// a goroutine of its own.
type touchLoop struct {
	ui    touchModel
	hd    touchLayout
	scr   TouchScreen
	paint render.HD
	chans int // the scope's channels
	logf  func(string, ...any)

	view    touchui.View
	at      touchui.Frame // where it stands
	targets []gesture.Target
	draw    func(*sample.Frame) // g.drawFrame, once: a method value allocates
	saver   func(*sample.Frame) // g.drawSaver

	mode    panel.Screen
	slept   time.Time // when the saver began
	step    int       // the saver's picture, from 1; 0: none yet
	lit     bool
	due     bool      // something changed since the last picture
	changes uint64    // the controller's, at the last picture
	drawn   time.Time // when the last picture was
	rest    time.Time // no pass before it
	now     time.Time
	seq     uint64
	fresh   time.Time // when seq was new
	paints  int       // pictures drawn

	// A plane draws a record as it is captured, and only while it is shown.
	// One that came while software drew is missing on it (Single, a stop in
	// another workspace): software draws that one too. Records that come
	// steadily are handed to the plane.
	planeAt time.Time // since when the plane is shown; zero: it is not
	missed  bool      // the record is not on the plane
	misses  int       // how many came like that, one soon after the other
}

// newTouchLoop is the loop over the parts of env's scope.
// TRLC-LINKS: REQ-DSO-401
func newTouchLoop(ui touchModel, hd touchLayout, scr TouchScreen, chans int, logf func(string, ...any)) *touchLoop {
	g := &touchLoop{
		ui: ui, hd: hd, scr: scr, chans: chans, logf: logf, lit: true, due: true,
		targets: make([]gesture.Target, 0, touchMaxHits),
	}
	g.draw, g.saver = g.drawFrame, g.drawSaver
	return g
}

// runTouch draws the touch layout on scr until stop.
// TRLC-LINKS: REQ-DSO-401
func (d *display) runTouch(stop <-chan struct{}, scr TouchScreen) {
	newTouchLoop(d.env.UI, d.env.HD, scr, d.chans, d.env.Logf).run(d.env.Frames, stop)
}

// run is the loop until stop. The light is on when it ends.
// TRLC-LINKS: REQ-DSO-401
func (g *touchLoop) run(frames touchFrames, stop <-chan struct{}) {
	t := time.NewTicker(touchTick)
	defer t.Stop()
	defer g.setLight(true) // after a fault too: the loop that begins again takes it for on
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			if now := time.Now(); !now.Before(g.rest) {
				g.pass(frames, now)
				g.rest = restAfter(now, time.Now(), runtime.GOMAXPROCS(0))
			}
		}
	}
}

// restAfter is when the next pass may begin after one from start to end. On a
// single processor (the browser's) a slow picture leaves as much time to
// everybody else as it took: capture and the web page would starve.
// TRLC-LINKS: REQ-DSO-401
func restAfter(start, end time.Time, processors int) time.Time {
	if processors > 1 {
		return end
	}
	return end.Add(min(end.Sub(start), touchRest))
}

// pass draws a picture when one is due.
// TRLC-LINKS: REQ-DSO-401
func (g *touchLoop) pass(frames touchFrames, now time.Time) {
	if m := g.ui.Screen(); m != g.mode {
		g.mode, g.due, g.slept, g.step = m, true, now, 0
		if m == panel.ScreenOff {
			g.scr.Blank()
			g.planeAt = time.Time{}
			g.setLight(false)
		}
	}
	g.now = now
	switch g.mode {
	case panel.ScreenOff:
		return
	case panel.ScreenSaver:
		if step := 1 + int(now.Sub(g.slept)/render.SaverStep); step != g.step {
			g.step = step
			frames.WithFrame(g.saver)
		}
	case panel.ScreenOn:
		if now.Sub(g.drawn) < touchPicture {
			return
		}
		frames.WithFrame(g.draw)
	}
	g.setLight(true) // after its picture is up
}

// drawFrame draws the record f, nil before the first, if there is anything
// new to see. It runs under the frames' lock.
// TRLC-LINKS: REQ-DSO-402
func (g *touchLoop) drawFrame(f *sample.Frame) {
	if f != nil && f.Seq != g.seq {
		g.arrived()
		g.seq, g.fresh, g.due = f.Seq, g.now, true
	}
	n := g.hd.Changes()
	if !g.due && n == g.changes && g.now.Sub(g.drawn) < touchStill {
		return
	}
	g.due, g.changes, g.drawn = false, n, g.now
	if f != nil {
		g.ui.OnFrame(f)
	}
	g.hd.View(&g.view, f)
	if !g.scr.Plane() {
		g.view.State.OwnColours = true // nobody else draws the traces
	} else {
		g.notOnPlane()
	}
	g.at = touchui.LayoutOf(g.view.State)
	g.paint.RenderHD(g.scr.Begin(&g.at), f, &g.view, f != nil && g.now.Sub(g.fresh) < touchLiveFor)
	g.show(&g.at)
	g.targets = g.paint.TargetsHD(&g.view, g.targets[:0])
	g.hd.Shown(g.targets)
	g.paints++
}

// arrived notes whether the plane has the record that is new now.
// TRLC-LINKS: REQ-DSO-402
func (g *touchLoop) arrived() {
	g.missed = g.planeAt.IsZero() || g.now.Sub(g.planeAt) < touchPlaneUp
	switch {
	case !g.missed:
		g.misses = 0
	case g.now.Sub(g.fresh) > touchSteady:
		g.misses = 1
	default:
		g.misses++
	}
}

// notOnPlane has software draw a record that the plane does not have, while it
// is held or no other follows it soon.
// TRLC-LINKS: REQ-DSO-402
func (g *touchLoop) notOnPlane() {
	s := &g.view.State
	if s.Old {
		g.misses = 0 // the wait for the next one is no steady run
	}
	if g.missed && (g.misses < 2 || g.view.Run.State == touchui.Stopped) {
		s.OwnColours = true
	}
}

// drawSaver draws the screen saver's picture, which no plane is under.
// TRLC-LINKS: REQ-DSO-401
func (g *touchLoop) drawSaver(f *sample.Frame) {
	render.DrawSaver(g.scr.Begin(&asleep), f, g.ui.HUD(g.chans), g.step-1)
	g.show(&asleep)
}

// show puts the picture up.
// TRLC-LINKS: REQ-DSO-401
func (g *touchLoop) show(at *touchui.Frame) {
	again, err := g.scr.Show(at)
	if err != nil {
		g.logf("touch layout: %v", err)
	}
	g.due = g.due || again
	switch {
	case at.Traces != touchui.ByFPGA:
		g.planeAt = time.Time{}
	case g.planeAt.IsZero() && !again:
		g.planeAt = g.now
	}
}

// setLight switches the panel's light.
// TRLC-LINKS: REQ-DSO-401
func (g *touchLoop) setLight(on bool) {
	if on == g.lit {
		return
	}
	if err := g.scr.Light(on); err != nil {
		g.logf("touch layout: backlight: %v", err)
	}
	g.lit = on
}
