// Package scopeapp is a scope's application: one composition every scope's
// main hands its board to (scopeapp.Run), so a main is the board plus one
// call. It brings the board up, builds the instrument state (the core's
// Model over the HAL, or the scope's own owner while that is not yet HAL
// terms), runs the owner loop and its fan-out, the UI model over the front
// panel, the display loop, SCPI on the LAN transports with the scope's
// dialect, the setup's persistence and the web server, writes the
// supervisor's health token, and on the end of its context saves what is
// pending and stops. What only one scope has enters as an Option, named for
// what it is; there are no modes (ADR-ONE-APP).
// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP
package scopeapp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/engine/fanout"
	"github.com/labeth/open-dso-core/faults"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/scopeweb"
	scpihost "github.com/labeth/open-dso-core/scpi/host"
	"github.com/labeth/open-dso-core/settings"
	"github.com/labeth/open-dso-core/streamview"
	"github.com/labeth/open-dso-core/uimodel/panel"
	"github.com/labeth/open-dso-core/webserver"
	"github.com/labeth/open-dso-core/webserver/wire"
)

// Options are what a scope adds to the composition. Every field may be
// left zero for a scope whose board is all HAL terms.
type Options struct {
	Logf func(format string, a ...any)
	// Mark logs a start-up stage (panel up, web up, frames); nil: logged
	// with the time since Run started.
	Mark func(stage string)
	// Product is the firmware line the SYS tab names; Version the app's
	// version the web reports.
	Product, Version string
	// Name is the product's name the web page and its capabilities give
	// ("": Product).
	Name string
	// MemoryLimit is the Go runtime's soft memory limit (0: none); a
	// GOMEMLIMIT in the environment wins.
	MemoryLimit int64
	// GCPercent is how much garbage the heap may gather, in percent of what
	// is live, before a collection (0: the runtime's 100); a GOGC in the
	// environment wins.
	GCPercent int

	// Defaults is the instrument's power-on state for the board's
	// channels; Check refuses a state without hardware (nil: none).
	// Both are the HAL path's: an Owner keeps its own.
	Defaults func(channels int) instrument.State
	Check    func(instrument.State) error
	// OnModel hears the instrument state once it is built, before the
	// owner loop starts: a scope that keeps state beside it (its DAC
	// codes, its projections of a setting) attaches to it there. The HAL
	// path's; nil: none.
	OnModel func(m *instrument.Model)
	// Publish hears every frame the core's owner loop publishes.
	Publish func(*sample.Frame)
	// SoftwareMask runs the mask test in software on every frame the
	// core's owner loop reads (engine.FrameMask, Env.Mask): for a board
	// whose hardware has no mask comparison.
	SoftwareMask bool
	// Owner is a scope's own acquisition owner, run in place of the core's
	// HAL loop until the scope is HAL terms throughout.
	Owner Owner

	// UI builds the UI model; nil: over the instrument state through the
	// board (panel.HALScope).
	UI func(env *Env) (*panel.Controller, error)
	// Input is the front panel the UI model takes its events from; nil:
	// the board's. It runs on its own goroutine when it has a Run(stop).
	Input panel.Input
	// Display is how the scope's display is drawn.
	Display Display

	// SCPI builds the SCPI engine with the scope's dialect; nil: none.
	SCPI func(env *Env) (SCPI, error)
	// SCPIHost names the LAN transports it is served on; a telnet
	// interface without a banner greets with the unit's vendor and model.
	SCPIHost scpihost.Config

	// Listen is the web server's address; "" serves none.
	Listen string
	// Serve hands the web server's handler to a host that serves it
	// itself (the browser demo's service worker), beside or instead of
	// Listen; nil: none.
	Serve func(h http.Handler)
	// Web builds the web scope; nil: the core's web scope over the board,
	// the instrument state and the UI model, with its capabilities.
	Web        func(env *Env) (webserver.Scope, error)
	WebOptions []webserver.Option
	// Touch is what the touch layout is told of its board. A scope with a
	// touch screen and no F-keys (panel.TouchFirst) has that layout: keys,
	// knobs and fingers go to it (Env.HD), and scopeapp draws it. It is asked
	// once the board is up; Display.Touch may give it a screen of its own.
	// Nil: software draws the traces and the fingers come from Input.
	Touch func(env *Env) panel.HDOptions

	// Settings is how the setup is kept.
	Settings Settings

	// Started hears the whole composition once every part runs.
	Started func(env *Env)
	// Describe states the values of the scope's own parts (an Owner's UI
	// model, display and web) in the composition's description
	// (Describe); nil: they are named only.
	Describe func(c *Composition)
	// Failed gives the board's error once it can capture no more in this
	// process (its worker is lost): the scope saves its setup, stops and Run
	// returns the error, for the supervisor to start it again. nil: none.
	Failed <-chan error
	// OnStop runs after the owner has stopped (a worker to close).
	OnStop func()
}

// Settings is how the setup is kept across a restart: in the board's
// settings store under settings.FileKey, the numbered setups in its setups
// store. Every field may be nil.
type Settings struct {
	// Analog is the front end the setup collects and restores; nil: the
	// HAL scope's (the Model's channels).
	Analog settings.Analog
	// Extension is the board's part of the setup; nil: the level in volts
	// in the Model (settings.ModelLevel).
	Extension settings.Extension
	// SlotKey names slot n in the setups store; nil: its number.
	SlotKey func(n int) string
	// Controls is what the setup is collected from and restored through;
	// nil: the instrument state (Env.Controls). A scope whose UI model
	// runs over the HAL scope's engine keeps the engine's parts in its
	// setup (its record depth, its frequency-response channels, its roll
	// stream) by naming that engine.
	Controls func(env *Env) instrument.Controls
}

// Owner is a scope's own acquisition owner: its controls, the frames it
// publishes (the fan-out's one source) and its loop. Beats, when it has
// it, is the health token's heartbeat; with Published (fanout.Notifier) its
// frames reach the readers as they are published, not at the next 10 ms poll.
type Owner interface {
	instrument.Controls
	fanout.Source[sample.Frame]
	Run()                            // the owner loop, until Stop
	Stop(timeout time.Duration) bool // false: it did not stop in time
}

// SCPI is the scope's SCPI engine as the composition wires it.
type SCPI struct {
	// Exec runs one program message.
	Exec func(msg []byte) []byte
	// Report hears the instrument's refusals (a HAL scope's error queue).
	Report func(error)
	// BeforeSetting makes a command that changes a setting call fn first
	// (scpi.Engine.BeforeSetting); nil: none does.
	BeforeSetting func(fn func() error)
	// Setups wires *SAV/*RCL to the setup memory once it exists.
	Setups func(*panel.SharedSetups)
}

// Env is the composition as far as it is built, for the builders.
type Env struct {
	Board    hal.Board
	Identity hal.Identity
	Logf     func(format string, a ...any)
	Product  string
	Version  string
	// Name is the product's name the web gives (Options.Name).
	Name string
	// Model is the instrument state on the HAL path (nil with an Owner);
	// Controls is what every controller stages through.
	Model    *instrument.Model
	Controls instrument.Controls
	Frames   *fanout.Fanout[sample.Frame]
	// Records is the long records' memory of the HAL owner loop, for its
	// counts (nil beside a scope's own owner).
	Records *sample.Slots
	// HALScope is the UI model's view of the board (nil with an Owner).
	HALScope *panel.HALScope
	// Mask is the software mask test the owner loop runs (nil without
	// Options.SoftwareMask): the UI model, SCPI and the web drive it.
	Mask *engine.FrameMask
	// Bode is the frequency-response sweep the HAL owner loop measures on
	// its captures; nil beside a scope's own owner.
	Bode *engine.Bode
	// cycle is the HAL owner loop's cycle (nil beside a scope's own owner).
	cycle *engine.HALCycle
	UI    *panel.Controller
	HD    *panel.HD // the touch layout; nil on a scope with F-keys
	SCPI  SCPI
	// Setups is the setup memory the panel, SCPI and the web share (set
	// after the settings are restored).
	Setups *panel.SharedSetups
	// Web is the web server (set once it is built).
	Web *webserver.Server

	display *display
}

// MaskTest is the software mask test as the web scope takes it: nil (no
// part) without one.
// TRLC-LINKS: REQ-DSO-014
func (e *Env) MaskTest() scopeweb.MaskTest {
	if e.Mask == nil {
		return nil
	}
	return e.Mask
}

// Quiet is the owner loop's quiet lock on a board that shares its core
// with the display (Budget.QuietAcquire): a scope's own web scope holds it
// while it serialises a reply, as the core's does; nil without one.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-295
func (e *Env) Quiet() QuietPacer {
	if e.cycle == nil {
		return nil
	}
	return quietOf(e.Board, e.cycle)
}

// Render draws the display's picture headless into dst.
// TRLC-LINKS: REQ-DSO-168
func (e *Env) Render(dst render.Canvas) { e.display.Render(dst) }

// Canvas is a fresh canvas the size of the display.
// TRLC-LINKS: REQ-DSO-168
func (e *Env) Canvas() render.Canvas { return e.display.canvas() }

// ScreenPNG is the display's picture as a PNG at its native size (the
// web's screen.png, a hardcopy): over a hardware renderer, the panel's
// picture read back; otherwise drawn headless.
// TRLC-LINKS: REQ-DSO-168
func (e *Env) ScreenPNG() []byte { return e.display.screenPNG() }

// debugRoutes are the web server's routes that explain the scope: the
// panel's page read back and, of a HAL scope, the last false triggers.
// TRLC-LINKS: REQ-DSO-295, REQ-DSO-161
func debugRoutes(env *Env) []webserver.Option {
	opts := []webserver.Option{webserver.WithPanelProof(env.display.panelProof)}
	if env.Model != nil {
		opts = append(opts, webserver.WithFalseTriggers(env.Model.FalseTriggers))
	}
	return opts
}

// webHeaderTimeout bounds a request's header only: the frame route parks a
// request up to 2 s (its long poll), so a global write timeout would kill
// every parked request; slow peers are bounded per response inside the
// handler (SetWriteDeadline).
const webHeaderTimeout = 10 * time.Second

// newWebServer is the HTTP server of h at listen.
// TRLC-LINKS: REQ-DSO-295
func newWebServer(listen string, h http.Handler) *http.Server {
	return &http.Server{Addr: listen, Handler: h, ReadHeaderTimeout: webHeaderTimeout}
}

// limitMemory sets the collector's limits o names, unless the environment does.
// TRLC-LINKS: REQ-DSO-295
func limitMemory(o Options) {
	if o.MemoryLimit > 0 && os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(o.MemoryLimit)
	}
	if o.GCPercent > 0 && os.Getenv("GOGC") == "" {
		debug.SetGCPercent(o.GCPercent)
	}
}

// marks is what the stages of the start are told to: Mark, or the log with the
// time since start.
// TRLC-LINKS: REQ-DSO-295
func (o *Options) marks(logf func(string, ...any), start time.Time) func(string) {
	if o.Mark != nil {
		return o.Mark
	}
	return func(stage string) { logf("start: %s at %v", stage, time.Since(start).Round(time.Millisecond)) }
}

// sayFault says on the screen that something of the program failed, once there
// is a panel.
// TRLC-LINKS: REQ-DSO-1101
func sayFault(ui *atomic.Pointer[panel.Controller]) {
	if c := ui.Load(); c != nil {
		c.Fault()
	}
}

// panelStuck reports a panel that a fault left locked: the health token stops,
// and the scope is started again.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-294
func panelStuck(ui *atomic.Pointer[panel.Controller]) bool {
	c := ui.Load()
	return c != nil && c.Stuck()
}

// Run is the scope's application on board b until ctx ends; it returns an
// error when the board does not come up.
// TRLC-LINKS: REQ-DSO-295
func Run(ctx context.Context, b hal.Board, o Options) error {
	start := time.Now()
	logf := o.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	logf, silence := logUntil(logf)
	defer silence()
	noCaptures := make(chan error, 1) // the token's writer gives the captures up, once
	ctx, over := untilFailed(ctx, o.Failed, noCaptures)
	defer over()
	var loops sync.WaitGroup // what ends by itself once stop closes
	var ui atomic.Pointer[panel.Controller]
	keep := faults.Keeper{Logf: logf, Shown: func() { sayFault(&ui) }} // a fault beside the captures: the rest goes on
	mark := o.marks(logf, start)
	limitMemory(o)

	id, err := b.Platform().BringUp(ctx)
	if err != nil {
		return err
	}
	logf("unit: %s %s serial %s", id.Vendor, id.Model, id.Serial)
	env := &Env{Board: b, Identity: id, Logf: logf, Product: o.Product, Version: o.Version, Name: cmp.Or(o.webName(), id.Model)}
	stop := ctx.Done()

	// The instrument and its owner loop.
	h := health{}
	token := &tokenWriter{logf: logf, mark: mark}
	env.Frames = fanout.NewFrames()
	if o.Owner != nil {
		env.Controls = o.Owner
		h.snap = o.Owner.Snapshot
		if bt, ok := o.Owner.(interface{ Beats() uint64 }); ok {
			h.beats = bt.Beats
		}
	} else {
		if o.Defaults == nil {
			return errors.New("scopeapp: a HAL scope needs its default state")
		}
		buildModel(env, o)
		h.snap = env.Model.Snapshot
	}
	var loop *engine.Loop
	restored := make(chan struct{}) // closed once the setup is restored: the first capture is of it
	loopDone := make(chan struct{}) // closed when the HAL owner loop has ended
	if o.Owner == nil {
		loop, env.cycle = engine.NewHALLoop(engine.HALConfig{Board: b, Instrument: env.Model, Logf: logf, Publish: o.Publish, Mask: env.Mask, Bode: env.Bode, Hold: restored, OnBeat: token.beaten})
		env.Records = env.cycle.Slots()
		// The heartbeat is the cycle's: its passes, its waits' polls and
		// the steps of its LONG work, so a stream, an image load or a long
		// NORMAL wait beats while it progresses, and a wedge does not.
		h.beats, h.wedged = env.cycle.Beats, func() bool { return loop.Wedged() || panelStuck(&ui) }
		h.failing, h.notice = env.cycle.Failing, env.Model.SetNotice
		h.end = noCaptures
	}
	if tok := b.Platform().Handover().HealthTok; tok != "" && h.beats != nil {
		token.path, token.h = tok, h
		keep.Loop(&loops, "the health token's writer", stop, func() { token.run(stop) })
	}
	if o.Owner != nil {
		keep.Go("the owner loop", o.Owner.Run)
		keep.Loop(&loops, "the pictures' fan-out", stop, func() { env.Frames.Run(o.Owner, stop) })
	} else {
		env.Model.SetFrames(env.Frames)
		keep.Loop(&loops, "the pictures' fan-out", stop, func() { env.Frames.Run(env.cycle, stop) })
		keep.Go("the owner loop", func() {
			defer close(loopDone)
			loop.Run(ctx)
		})
	}

	// The UI model over the front panel.
	if err := buildUI(env, o); err != nil {
		return err
	}
	ui.Store(env.UI)
	if env.Model != nil { // the board's refusals of a commit on the screen
		env.Model.OnRefused(env.UI.Refused)
	}
	in := o.Input
	if in == nil {
		in = b.Input()
	}
	if r, ok := in.(interface{ Run(stop <-chan struct{}) }); ok {
		keep.Loop(&loops, "the front panel's reader", stop, func() { r.Run(stop) })
	}
	keep.GoIn(&loops, "the panel", func() { env.UI.Run(stop, in) }) // it goes on by itself
	mark("panel up")

	// The display: built now, so SCPI's screen dump and the web's
	// screen.png draw it; it runs once SCPI is wired, which its HUD reads.
	env.display = newDisplay(env, o.Display)

	// SCPI with the scope's dialect.
	if err := startSCPI(ctx, env, o); err != nil {
		return err
	}
	scr, displayDone := startDisplay(env, o.Display, stop, keep)

	// The setup: restored now that every owner it reaches is up, then
	// saved on change and kept in the setup memory.
	resumed := resume(env, token)
	saver := restoreSettings(env, o.Settings)
	resumed()
	close(restored)
	if saver != nil {
		keep.Loop(&loops, "the settings' saver", stop, func() { saver.Run(stop) })
	}
	restoreRefs(env, stop, keep, &loops)

	// The web server.
	var srv *http.Server
	webOpts := slices.Clip(o.WebOptions)
	if o.MemoryLimit > 0 { // a scope with little memory
		mem := newMemWatch(env.Records)
		keep.Loop(&loops, "the watch on memory", stop, func() { mem.Run(stop) })
		keep.GoIn(&loops, "the program's pages", func() { keepProgram(stop, logf) })
		webOpts = append(webOpts, webserver.WithMemoryShort(mem.Short))
	}
	if env.Records != nil && env.Records.Stats().Slots > 0 {
		webOpts = append(webOpts, webserver.WithRecordSlots(func() any { return env.Records.Stats() }))
	}
	if o.Listen != "" || o.Serve != nil {
		sc, err := buildWeb(env, o)
		if err != nil {
			return err
		}
		ws := webserver.New(sc, append(webOpts, debugRoutes(env)...)...)
		env.Web = ws
		env.display.web.Store(ws)
		if o.Serve != nil {
			o.Serve(ws.Handler())
			if o.Listen == "" {
				mark("web up")
			}
		}
	}
	if o.Listen != "" {
		srv = newWebServer(o.Listen, env.Web.Handler())
		keep.Go("the web server", func() {
			logf("web ui listening on %s", o.Listen)
			mark("web up")
			// Only a listening server compresses its assets ahead: a host
			// that serves the handler itself (a service worker) forwards no
			// Accept-Encoding, so they would never be served compressed.
			keep.Go("the page's compression", webserver.Precompress)
			if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				logf("web server: %v", err)
			}
		})
	}

	if o.Started != nil {
		o.Started(env)
	}
	<-stop
	fault := token.ended(ctx)
	end := time.Now().Add(stopWait)
	panelDone := env.UI.End()
	if srv != nil {
		_ = srv.Close() // the process is ending: parked long polls are cut off, not waited for
	}
	if saver != nil {
		// An AUTO or a bus search puts the user's settings back first; one that
		// does not in time leaves the last ones seen before it.
		awaitEnd(panelDone, time.Now().Add(restoreWait), logf, "AUTO or a bus search")
		saver.Flush() // a change still inside the debounce window survives the restart
	}
	// Never leave the panel dark behind the screen saver.
	var s Screen
	select {
	case s = <-scr:
	case <-time.After(time.Until(end)):
		logf("WARNING: the display did not come up in time")
	}
	if s != nil {
		awaitEnd(displayDone, end, logf, "the display") // it may wait for an owner that hangs in a read
		if err := s.SetLight(true); err != nil {
			logf("display: backlight: %v", err)
		}
	}
	// The owner loop is what drives the board: its last pass and its
	// sessions' close come before a worker the board reads through goes
	// (OnStop); with it ended, a setting still made reaches no hardware.
	if o.Owner != nil {
		if !o.Owner.Stop(time.Until(end)) {
			logf("WARNING: engine did not stop in time")
		}
	} else {
		awaitEnd(loopDone, end, logf, "engine")
	}
	awaitEnd(panelDone, end, logf, "a panel search")
	loopsDone := make(chan struct{})
	keep.Go("the wait for the loops", func() { loops.Wait(); close(loopsDone) })
	awaitEnd(loopsDone, end, logf, "a loop")
	if o.OnStop != nil {
		o.OnStop()
	}
	return fault
}

// stopWait bounds the wait for all the scope's work when it stops, under the
// 3 s the supervisor gives the process.
const stopWait = 2 * time.Second

// restoreWait is the part of it the panel's work has to put the settings back
// before the setup is saved.
const restoreWait = time.Second

// awaitEnd waits until end for what closes done, and says what did not.
// TRLC-LINKS: REQ-DSO-295
func awaitEnd(done <-chan struct{}, end time.Time, logf func(string, ...any), what string) {
	select {
	case <-done:
		return
	case <-time.After(time.Until(end)):
	}
	select {
	case <-done: // ended while something else was waited for
	default:
		logf("WARNING: %s did not stop in time", what)
	}
}

// logUntil is logf until silence is called: what a request or a loop that
// outlasts Run would still say goes nowhere, Run's caller has let go of the
// log. silence waits for a line being written.
// TRLC-LINKS: REQ-DSO-295
func logUntil(logf func(string, ...any)) (until func(string, ...any), silence func()) {
	var mu sync.RWMutex
	over := false
	return func(format string, a ...any) {
			mu.RLock()
			defer mu.RUnlock()
			if !over {
				logf(format, a...)
			}
		}, func() {
			mu.Lock()
			over = true
			mu.Unlock()
		}
}

// buildModel builds the HAL path's instrument state from the scope's
// defaults over the board's trigger and ladder, with the owner's software
// mask and frequency response, and hands it to the scope (OnModel).
// TRLC-LINKS: REQ-DSO-295, REQ-DSO-008
func buildModel(env *Env, o Options) {
	b := env.Board
	m := instrument.New(o.Defaults(b.Profile().Channels), o.Check)
	// A trigger type no image of the board runs is refused when it is
	// chosen; one another image runs loads that image (hal.ImageChooser).
	m.SetTrigCaps(func() hal.TrigCaps { return hal.ReachableTrigCaps(b) })
	m.SetTimebases(b.Profile().Timebase.TdivS)
	m.OnTrigType(instrument.CarryTrigger)
	env.Model, env.Controls = m, m
	if o.SoftwareMask {
		env.Mask = engine.NewFrameMask()
	}
	env.Bode = engine.NewBode()
	if o.OnModel != nil {
		o.OnModel(m)
	}
}

// webName is the name the web gives the product.
// TRLC-LINKS: REQ-DSO-295
func (o Options) webName() string {
	if o.Name != "" {
		return o.Name
	}
	return o.Product
}

// startSCPI builds the SCPI engine with the scope's dialect, hands it the
// instrument's refusals and serves it on the scope's transports.
// TRLC-LINKS: REQ-DSO-024, REQ-DSO-295
func startSCPI(ctx context.Context, env *Env, o Options) error {
	if o.SCPI == nil {
		return nil
	}
	s, err := o.SCPI(env)
	if err != nil {
		return err
	}
	env.SCPI = s
	if s.Report != nil && env.Model != nil {
		env.Model.OnRefused(s.Report)
	}
	if s.BeforeSetting != nil {
		s.BeforeSetting(env.UI.SettingComes)
	}
	if s.Exec == nil {
		return nil
	}
	cfg := o.SCPIHost
	if cfg.Telnet != "" && cfg.Banner == "" {
		cfg.Banner = "Welcome to the SCPI instrument '" + env.Identity.Vendor + " " + env.Identity.Model + "'"
	}
	if _, err := scpihost.Serve(ctx, s.Exec, cfg, env.Logf); err != nil {
		env.Logf("scpi: %v", err)
	}
	return nil
}

// halStream gives the UI model of a HAL scope BUS's Stream view: over the
// board's own decoded streams (hal.Session, ADR-HAL-BOARD-SESSIONS), else
// over the board's stream of codes (ADR-HAL-DECODED-STREAM-OVER-CODES).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func halStream(env *Env) {
	if s, ok := hal.SessionOf(env.Board); ok {
		if x, ok := s.(interface{ StreamSource() streamview.Source }); ok {
			env.UI.SetDecodeStream(streamview.New(x.StreamSource(), env.Logf))
			return
		}
	}
	if env.cycle != nil && env.cycle.DecodesStreams() {
		env.UI.SetDecodeStream(streamview.New(streamview.HALSource{C: env.cycle}, env.Logf))
	}
}

// buildUI builds the UI model and wires it to the frames and the screen.
// TRLC-LINKS: REQ-DSO-295
func buildUI(env *Env, o Options) error {
	if env.Model != nil {
		// the scope's own UI model, if it builds one, drives the same view
		env.HALScope = halScope(env)
	}
	if o.UI != nil {
		pc, err := o.UI(env)
		if err != nil {
			return err
		}
		env.UI = pc
	} else {
		if env.Model == nil {
			return errors.New("scopeapp: a scope with its own owner builds its UI model")
		}
		s := env.HALScope
		env.UI = panel.New(s.Engine(), s.Analog(), s.Levels(), s.Hardware(), s.Tdivs(), env.Model.State().TimeDivS, env.Logf)
		halStream(env)
	}
	pc := env.UI
	pc.SetFrameSource(env.Frames.WithFrame)
	if bt, ok := hal.BootTargetOf(env.Board); ok {
		pc.SetBootTarget(bt) // the SYS sheet's Next boot row
	}
	spec := env.Board.Profile().Display
	if spec.W <= 0 || spec.H <= 0 {
		return nil
	}
	m := metricsFor(spec)
	pc.SetScreen(m.W, m.H)
	return enableTouch(env, o)
}

// enableTouch gives a scope with a touch screen and no F-keys its touch
// layout, before the panel runs.
// TRLC-LINKS: REQ-DSO-401
func enableTouch(env *Env, o Options) error {
	if !panel.TouchFirst(env.Board.Profile()) {
		return nil
	}
	var opt panel.HDOptions
	if o.Touch != nil {
		opt = o.Touch(env)
	}
	hd, err := env.UI.EnableHD(opt)
	if err != nil {
		return fmt.Errorf("scopeapp: %w", err)
	}
	env.HD = hd
	return nil
}

// startDisplay brings the screen up and runs the display loop on its own
// goroutine; the screen (nil without one) comes back on the first channel
// once it is known, and the second closes when the loop has ended.
// TRLC-LINKS: REQ-DSO-168
func startDisplay(env *Env, cfg Display, stop <-chan struct{}, keep faults.Keeper) (<-chan Screen, <-chan struct{}) {
	out := make(chan Screen, 1)
	done := make(chan struct{})
	const name = "the display"
	keep.Go(name, func() {
		defer close(done)
		if env.HD != nil && cfg.Touch != nil {
			out <- nil // it has no Screen
			if scr, err := cfg.Touch(); err != nil {
				env.Logf("display: disabled: %v", err)
			} else {
				keep.Again(name, stop, func() { env.display.runTouch(stop, scr) })
			}
			return
		}
		open := cfg.Open
		if open == nil {
			open = func() (Screen, error) { return openBoardScreen(env.Board) }
		}
		scr, err := open()
		if err != nil || scr == nil {
			env.Logf("display: disabled: %v", err)
			out <- nil
			return
		}
		out <- scr
		if env.HD != nil {
			keep.Again(name, stop, func() { env.display.runTouch(stop, plainTouch{scr}) })
			return
		}
		keep.Again(name, stop, func() { env.display.run(stop, scr) })
	})
	return out, done
}

// restoreRefs puts the stored references back (settings.RefsKey, a store
// of their own beside the setup file) and stores them on every change
// until stop.
// TRLC-LINKS: REQ-DSO-138
func restoreRefs(env *Env, stop <-chan struct{}, keep faults.Keeper, loops *sync.WaitGroup) {
	st := env.Board.Storage()
	if st == nil {
		return
	}
	kv := st.Settings()
	if kv == nil {
		return
	}
	if r, ok := settings.LoadRefs(kv, env.Logf); ok {
		env.UI.ApplyRefs(r)
		env.Logf("settings: references restored from %s", keyName(kv, settings.RefsKey))
	}
	keep.Loop(loops, "the references' saver", stop, func() { settings.WatchRefs(kv, env.UI, refsPoll, stop, env.Logf) })
}

// refsPoll is how often the references are checked for a change to store.
const refsPoll = 2 * time.Second

// keyName is where key lives in kv, for the log.
// TRLC-LINKS: REQ-DSO-295
func keyName(kv hal.KV, key string) string {
	if n, ok := kv.(interface{ Name(string) string }); ok {
		return n.Name(key)
	}
	return key
}

// restoreSettings restores the setup in the board's settings store
// through the same setters the panel and the web use (a missing or corrupt
// file is a start with the defaults), wires the setup memory and returns
// the saver of later changes; nil without a store.
// TRLC-LINKS: REQ-DSO-089, REQ-DSO-293
func restoreSettings(env *Env, o Settings) *settings.Saver {
	st := env.Board.Storage()
	if st == nil {
		return nil
	}
	fe, ext := o.Analog, o.Extension
	if fe == nil && env.HALScope != nil {
		fe = env.HALScope.Settings()
	}
	if ext == nil && env.Model != nil {
		ext = settings.ModelLevel{Model: env.Model}
	}
	ctl := env.Controls
	if o.Controls != nil {
		ctl = o.Controls(env)
	}
	collect := func() settings.Settings {
		s := settings.Collect(ctl, fe, env.UI, ext)
		s.Scope = env.Name
		return s
	}
	apply := func(s settings.Settings) {
		defer env.UI.HoldReaders()()
		s, from := s.Foreign(env.Name)
		if from != "" { // a file carried over
			env.Logf("settings: a setup of %s: its trigger level and memory depth are not taken", from)
			env.UI.Notice("Setup of another scope: check the trigger level")
		}
		settings.Apply(s, ctl, fe, env.UI, ext, env.Logf)
	}
	kv := st.Settings()
	var saver *settings.Saver
	if kv != nil {
		key, newer := settings.OwnKey(kv, settings.FileKey)
		if newer {
			env.Logf("settings: %s: %v — kept as it is", keyName(kv, settings.FileKey), settings.ErrNewer)
			env.UI.Notice("The saved settings are of a newer version: kept for it, not used")
		}
		if s, ok := settings.Load(kv, key, env.Logf); ok {
			apply(s)
			env.Logf("settings: restored %s", keyName(kv, key))
		} else {
			env.Logf("settings: no saved setup at %s — defaults", keyName(kv, key))
		}
		saver = settings.NewSaver(kv, key, collect, env.Logf)
		saver.While(env.UI.SettingsOwn)
		saver.Prime()
	}
	// The numbered setups (*SAV/*RCL, the SAVE/RECALL key), through the
	// same collect and apply as the restore; SCPI and the web save and
	// recall through the panel, so its FILE rows and lamp follow them.
	if setups, ok := st.Setups(); ok && setups != nil {
		env.UI.SetSetupMemory(settings.Slots{KV: setups, Key: o.SlotKey, Collect: collect, Apply: apply})
	}
	env.Setups = env.UI.SharedSetups()
	if env.SCPI.Setups != nil {
		env.SCPI.Setups(env.Setups)
	}
	return saver
}

// buildWeb is the web scope: the scope's, or the core's over the board,
// the instrument state and the UI model.
// TRLC-LINKS: REQ-DSO-295
func buildWeb(env *Env, o Options) (webserver.Scope, error) {
	if o.Web != nil {
		return o.Web(env)
	}
	if env.Model == nil {
		return nil, errors.New("scopeapp: a scope with its own owner builds its web scope")
	}
	cfg := scopeweb.Config{
		Board: env.Board, Instrument: env.Model, Frames: env.Frames, Version: env.Version, Product: env.Name, UI: env.UI,
		Setups: WebSetups{env.Setups}, Parts: WebParts(env), Screen: env.ScreenPNG,
	}
	if env.HD != nil {
		cfg.Drawers = panel.NewTouchPage(env.UI, env.HD)
	}
	// A reply's serialisation waits out the owner's record reads on a board
	// that shares its core, as a picture does.
	if env.cycle != nil {
		if q := quietOf(env.Board, env.cycle); q != nil {
			cfg.Quiet = q
		}
	}
	return scopeweb.New(cfg).WithCaps(), nil
}

// WebParts are the parts of the core's own that a HAL scope's web scope
// serves beside the board: the frequency response measured beside the
// owner loop, and the client decode of the board's own decoded streams.
// TRLC-LINKS: REQ-DSO-295
func WebParts(env *Env) scopeweb.Parts {
	var p scopeweb.Parts
	if env.HALScope != nil {
		p.Bode = env.HALScope.Bode()
		p.Leases = halLeases{env.HALScope.Engine()}
	}
	if env.Model != nil && env.HALScope != nil {
		p.Serial = halSerial{env.Model}
		if env.Board.Profile().Triggers.Has(hal.NodeZone) { // the zones in the instrument state
			p.Zones = env.Model
		}
	}
	p.Masks = env.MaskTest()
	if env.cycle != nil && env.cycle.Streams() {
		p.Sound, p.SoundTakes = env.cycle, env.cycle
	}
	if s, ok := hal.SessionOf(env.Board); ok {
		if cd, ok := s.(scopeweb.ClientDecoder); ok { // a page decodes the board's digital stream
			p.ClientDecode = cd
		}
	}
	return p
}

// WebSetups is the setup memory the panel and SCPI share as the web's
// setups (the top bar's Setups): one memory, whoever saves.
type WebSetups struct{ *panel.SharedSetups }

// SetupSlots says what each slot holds.
// TRLC-LINKS: REQ-DSO-219
func (w WebSetups) SetupSlots() []wire.SetupSlot {
	var out []wire.SetupSlot
	for _, s := range w.Slots() {
		out = append(out, wire.SetupSlot{Slot: s.Slot, Used: s.Used, Summary: s.Summary})
	}
	return out
}

// halScope is the UI model's view of env's board through its instrument
// state, with the owner loop's mask test, frequency response, cycle and,
// where the board streams, audio stream.
// TRLC-LINKS: REQ-DSO-135
func halScope(env *Env) *panel.HALScope {
	s := panel.NewHALScope(env.Model, env.Board, env.Product).WithMask(env.Mask).WithBode(env.Bode)
	if env.cycle != nil {
		s.WithCycle(env.cycle)
		if env.cycle.Streams() {
			s.WithSound(env.cycle)
		}
	}
	return s
}
