// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"cmp"
	"image"
	"math"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/streamwire"
	"github.com/labeth/open-dso-core/uimodel"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The instrument frame (open-dso/docs/ux/design-system.md, "Native 800 ×
// 480 Non-Touch LCD"): a head with the workspace, the acquisition state and
// the trigger, timebase, rate and frame; a foot with the channels' scales,
// the trigger mode and the knobs' jobs; between them the workspace column
// and the rail of F1–F5 (a wider column of choices while a sheet is open). A
// workspace stacks a sub-bar, its data pane, the plot with its graticule
// inside the margins, and the Scope navigator.

// The frame's geometry (design-system.md).
const (
	shHeadH  = 24
	shFootH  = 24
	shRailW  = 36
	shKeysW  = 92
	shSubH   = 22
	shNavH   = 20
	shToolH  = shFootH // the knobs' jobs share the foot's row
	shTabsH  = 29
	shMarL   = 32
	shMarR   = 34
	shMarT   = 19
	shMarB   = 19
	shRowH   = 17 // a data pane's table row
	shSheetH = 34 // a sheet's row
)

// The frame's colours: tokens of the shared palette.
var (
	cPlot, cHead, cSub, cHeadLine, cFootLine, cRailBg             Color
	cRailLine, cRailFg, cEdge, cDivider, cFg, cDim                Color
	cAccent, cAccentInk, cRun, cStopped, cWait, cTrig             Color
	cPaneBg, cPaneLine, cToolLine, cToolFg, cToolKey, cTabFg      Color
	cTabOn, cPickBg, cPickFg, cPickEdge, cInfoBg, cInfoEdge       Color
	cInfoFg, cSlotEmpty, cGridMaj, cGridMinor, cCentre, cTrigZero Color
	cTrigLevel, cAxisC1, cAxisC2, cRuler, cBadgeInk               Color
	cNavEdge, cNavHandle, cCurLine, cCurBadge, cCurInk            Color
	cFFTCursor, cFFTMarkBg, cDangerFg, cWarnText, cSelBg          Color
	cSelEdge, cDisabledFg, cTitle, cDangerBg                      Color
)

// shellColours are the frame's colours in the skin shown (setSkin).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func shellColours() {
	cPlot = tok("plot")
	cHead = tok("lcd-bar")
	cSub = tok("lcd-bar2")
	cHeadLine = tok("lcd-line")
	cFootLine = tok("lcd-foot-line")
	cRailBg = tok("well")
	cRailLine = tok("rail-line")
	cRailFg = tok("rail-fg")
	cEdge = tok("edge")
	cDivider = tok("divider")
	cFg = tok("fg")
	cDim = tok("dim")
	cAccent = tok("accent")
	cAccentInk = tok("accent-ink")
	cTitle = cFg
	cRun = tok("run")
	cStopped = tok("stop")
	cWait = cFg // waiting is no alarm: amber is the trigger's
	cTrig = tok("trigger")
	cPaneBg = tok("pane-bg")
	cPaneLine = tok("pane-line")
	cToolLine = tok("tool-line")
	cToolFg = tok("tool-fg")
	cToolKey = tok("tool-key")
	cTabFg = tok("tab-fg")
	cTabOn = tok("tab-on")
	cPickBg = tok("pick-bg")
	cPickFg = tok("pick-fg")
	cPickEdge = tok("pick-edge")
	cInfoBg = tok("info-bg")
	cInfoEdge = tok("info-edge")
	cInfoFg = tok("info-fg")
	cSlotEmpty = tok("slot-empty")
	cGridMaj = tok("grid")
	cGridMinor = tok("grid-minor")
	cCentre = tok("centre")
	cTrigZero = tok("trig-zero")
	cTrigLevel = tok("trig-level")
	cAxisC1 = tok("axis-c1")
	cAxisC2 = tok("axis-c2")
	cRuler = tok("ruler")
	cBadgeInk = tok("badge-ink")
	cNavEdge = tok("nav-edge")
	cNavHandle = tok("nav-handle")
	cCurLine = tok("cursor")
	cCurBadge = tok("cursor-badge")
	cCurInk = tok("cursor-ink")
	cFFTCursor = tok("fft-cursor")
	cFFTMarkBg = tok("fft-mark-bg")
	cDangerFg = tok("danger-fg")
	cDangerBg = tok("danger-bg")
	cWarnText = tok("warn")
	cSelBg = tok("on-bg")
	cSelEdge = tok("on-edge")
	cDisabledFg = tok("slot-empty") // not in use now, yet read
	for _, ground := range [...]Color{cPlot, cPaneBg, cRailBg} {
		cDisabledFg = towards(cDisabledFg, cFg, ground, pillFloor)
	}
}

// shellGeo is where the frame puts things on one screen for one view: rows
// are [top, bottom) and columns [left, right).
type shellGeo struct {
	m              *Metrics
	wsW            int // the workspace column's width (the rail or the choices right of it)
	footT, toolT   int
	paneT, paneB   int                       // the data pane (paneB == paneT: none)
	cvT, cvB       int                       // the plot's canvas, margins included
	navT           int                       // the Scope navigator's top (0: none)
	gx, gy, gw, gh int                       // the graticule's rectangle: the plot window
	marL, marR     int                       // the plot's side margins
	noSub          bool                      // no sub-bar: the pane's own header carries its caption
	inPlot         bool                      // Scope's readings and status are written inside the plot
	meas           [MaxChans]*measure.Result // the traces' measurements, when the layout asked for them
	read           readPlace                 // where those are, clear of the traces (shell_readings.go)
	chosen         int                       // the rows of the measurements chosen beside them (shell_chosen.go)
	focus          bool                      // the plot takes the whole screen (Layout.Focus)
	noteT          int                       // the notes' own strip over the foot begins here (0: none, shell_notes.go)
	tight          bool                      // a Y-T plot: margins as wide as their numbers, the ruler and the T badges inside
}

// setMargins places the graticule inside the canvas with these margins.
// TRLC-LINKS: REQ-DSO-211
func (g *shellGeo) setMargins(l, r, t, b int) {
	g.marL, g.marR = l, r
	g.gx, g.gy = l, g.cvT+t
	g.gw = g.wsW - r - l
	g.gh = g.cvB - b - g.gy
}

// shellGeoOf lays the frame out on screen m for view v, strip rows left
// free over the foot.
// TRLC-LINKS: REQ-DSO-211
func shellGeoOf(m *Metrics, v *wsview.View, strip int) shellGeo {
	g := shellGeo{m: m, wsW: m.W - shRailW}
	if v.Sheet != nil || v.Confirm != nil || v.Keys != nil {
		g.wsW = m.W - shKeysW
	}
	g.footT = m.H - shFootH
	g.toolT = g.footT - strip
	g.paneT = shHeadH + shSubH
	if shellBusBare(v) || shellSpecBare(v) { // the pane carries its caption: no sub-bar
		g.paneT, g.noSub = shHeadH, true
	}
	g.paneB = g.paneT + shellPaneH(m, v, strip == 0)
	g.cvT, g.cvB = g.paneB, g.toolT
	if shellNav(v) {
		g.navT = g.toolT - shNavH
		g.cvB = g.navT
	}
	g.setMargins(shMarL, shMarR-1, shMarT, shMarB)
	return g
}

// shellBusBare: BUS shows its packet table with a plain caption (a count),
// which the table's header row carries; a warning or an error keeps the
// sub-bar.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-321
func shellBusBare(v *wsview.View) bool {
	b := v.Bus
	return b != nil && v.Sheet == nil && v.Confirm == nil && v.Picker == nil && v.Eye == nil && v.Visual == nil &&
		!b.Off && b.Error == "" && !b.Stream && b.CapCol == wsview.Text
}

// shellSpecBare: SPECTRUM shows its peak table, whose facts column carries
// the caption.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-321
func shellSpecBare(v *wsview.View) bool {
	return v.Spec != nil && v.Sheet == nil && v.Confirm == nil && v.Keys == nil && v.Picker == nil && v.Eye == nil &&
		v.Visual == nil && v.Sound == nil && v.Bus == nil
}

// shellNav: the view shows the Scope navigator (the record's overview).
// TRLC-LINKS: REQ-DSO-211
func shellNav(v *wsview.View) bool {
	return v.Sheet == nil && v.Confirm == nil && v.WS == wsview.Scope && v.Scope != nil && !v.Layout.HideTraces
}

// shellPaneH is the data pane's height a view takes (design-system.md
// `.ldat`): a header row and the table's rows; count as in paneHolder.rows.
// TRLC-LINKS: REQ-DSO-211
func shellPaneH(m *Metrics, v *wsview.View, count bool) int {
	rows := func(n int) int { return 8 + shRowH*(n+1) }
	fit := func(kind, need, least int) int {
		return rows(paneHold.rows(kind, min(max(need, least), 5), count))
	}
	switch {
	case v.Sheet != nil || v.Confirm != nil || v.WS == wsview.Scope:
		return 0
	case v.Picker != nil:
		return 64
	case v.Eye != nil:
		return rows(5)
	case v.Visual != nil:
		return 0
	case v.Bus != nil:
		if b := v.Bus; !b.Off && b.Error == "" { // as tall as its packets
			return fit(holdBus, len(b.Lines), 2)
		}
		if streamCounts(v.Bus) {
			return streamPaneH
		}
		if b := v.Bus; b.Error == "" && len(b.Msg) > 0 { // a message: as tall as its lines
			n := 0
			for i, s := range b.Msg {
				face, text := fSans, shText(s.Text)
				if i == 0 {
					face, text = fSansB, shHeading(text)
				}
				var lines [3]string
				n += wrapPx(text, m.W-shRailW-28, face, lines[:])
			}
			return min(rows(5), 8+4+18*n+6)
		}
		return rows(5)
	case v.Sound != nil:
		return min(m.H*5/8, 250) - shHeadH - shSubH + 12
	case v.Spec != nil:
		return fit(holdSpec, len(v.Spec.Rows), 3)
	case v.Meas != nil:
		if v.Meas.All {
			return rows(9) + 4
		}
		return fit(holdMeas, max(len(v.Meas.Stats), len(v.Meas.Facts)-1), 3)
	case v.Cmp != nil:
		return rows(5)
	}
	return 0
}

// The panes whose height follows their rows.
const (
	holdBus = iota
	holdSpec
	holdMeas
	holdKinds
)

// paneHold keeps a pane from jumping with its row count: it grows at once
// and shrinks only after holdFrames pictures in a row needed less.
var paneHold paneHolder

const holdFrames = 60

type paneHolder struct {
	mu    sync.Mutex
	kind  int
	n     int  // the rows held
	under int  // pictures in a row that needed fewer
	still bool // a picture is drawn again (DrawnWith): it does not count
}

// rows is the rows pane kind takes for a need of n; count says this is a new
// picture's first layout.
// TRLC-LINKS: REQ-DSO-321
func (h *paneHolder) rows(kind, n int, count bool) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case kind != h.kind || n >= h.n:
		h.kind, h.n, h.under = kind, n, 0
	default:
		if h.still || !count {
			break
		}
		if h.under++; h.under >= holdFrames {
			h.n, h.under = n, 0
		}
	}
	return h.n
}

// ResetShellHold forgets the held pane height: the next picture takes what
// it needs (a test's scenes are each their own).
// TRLC-LINKS: REQ-DSO-321
func ResetShellHold() {
	paneHold.mu.Lock()
	paneHold.kind, paneHold.n, paneHold.under = -1, 0, 0
	paneHold.mu.Unlock()
	readHold.mu.Lock()
	readHold.at, readHold.free = readBottom, 0
	readHold.mu.Unlock()
}

// ShellPlotColumns is how many columns the frame's plot draws on screen m:
// the graticule's width at its widest (a Y-T plot with no axis numbers).
// TRLC-LINKS: REQ-DSO-211
func ShellPlotColumns(m *Metrics) int { return m.W - shRailW - 2*shMarMin }

// ShellPlot is where the graticule of frame f's picture lies on screen m:
// what reads a trace back from a picture (a test) needs its divisions.
// TRLC-LINKS: REQ-DSO-211
func ShellPlot(m *Metrics, f *sample.Frame, hud HUD) (x, y, w, h int) {
	g := shellLayout(m, f, hud)
	return g.gx, g.gy, g.gw, g.gh
}

// shellLayout lays the frame out for one picture: shellGeoOf's bars and
// panes, then what the frame and the settings decide — the focus view, a
// Y-T plot's margins, Scope's readings inside the plot, the navigator only
// while the plot shows less than the record. f is the 8-bit view.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-321
func shellLayout(sm *Metrics, f *sample.Frame, hud HUD) shellGeo {
	g := shellLayoutOver(sm, f, hud, 0)
	if h := noteStripH(hud, g); h > 0 {
		g = shellLayoutOver(sm, f, hud, h)
		g.noteT = g.toolT
	}
	return g
}

// shellLayoutOver is shellLayout with strip rows left free over the foot.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-321
func shellLayoutOver(sm *Metrics, f *sample.Frame, hud HUD, strip int) shellGeo {
	ui := &hud.UI
	g := shellGeoOf(sm, ui, strip)
	switch {
	case ui.Layout.Focus && ui.Keys == nil && shellTight(hud):
		g = shellGeo{m: sm, wsW: sm.W, footT: sm.H, toolT: sm.H, cvB: sm.H, tight: true, focus: true}
		g.setMargins(0, 0, 0, 0)
	case shellTight(hud):
		switch {
		case ui.WS == wsview.Scope && ui.Scope != nil: // Scope's readings are inside the plot: no sub-bar
			g.inPlot = true
			g.paneT, g.paneB, g.cvT = shHeadH, shHeadH, shHeadH
		case g.noSub: // BUS's table: what needs saying is said inside the plot
			g.inPlot = true
		case (ui.WS == wsview.Measure || ui.WS == wsview.Compare) && shellPaneOf(ui) != nil && ui.Picker == nil && ui.Visual == nil:
			// the pane's rows say what the sub-bar said: a warning is said inside the plot
			g.inPlot, g.noSub = true, true
			g.paneT, g.paneB = shHeadH, g.paneB-shSubH
			g.cvT = g.paneB
		}
		if g.navT > 0 && !navNeeded(f, hud, g.wsW) { // the plot shows the whole record
			g.navT, g.cvB = 0, g.toolT
		}
		l, r := axisMargins(hud, g.m)
		g.setMargins(l, r, 1, 1)
		g.tight = true
		if g.inPlot && ui.WS == wsview.Scope {
			g.chosen = chosenRows(hud, g.gw-2*readEnd)
		}
		if g.inPlot && (ui.WS == wsview.Scope || inPlotSays(hud)) {
			if g.read = readHold.place(f, hud, &g, strip == 0); g.read == readStrip { // a trace runs through both rows: they get their own
				g.cvB -= shStatusH * readRows(hud, &g)
				g.setMargins(l, r, 1, 1)
			}
		}
	case ui.Sheet == nil && ui.Confirm == nil && ui.Eye == nil && !ui.Layout.HideTraces && !streamFullScreen(hud):
		if l, r, t, b, ok := viewMargins(hud); ok {
			g.setMargins(l, r, t, b)
		}
	}
	return g
}

// shRulerH is the room a ruler under a plot takes: a tick and its numbers.
const shRulerH = 16

// viewMargins are the margins of the views other than Y-T whose plot needs
// less than the frame's widest: each as wide as what is written in it.
// TRLC-LINKS: REQ-DSO-321
func viewMargins(hud HUD) (l, r, t, b int, ok bool) {
	switch hud.ViewMode {
	case 1: // X-Y: the axes' names are inside the plot
		return shMarMin, shMarMin, 2, 2, true
	case 2: // the spectrum: its dB numbers left, its frequencies under it
		return UIWidth("10 dB", fAxis) + 8, shMarMin, 9, shRulerH, true
	case 4: // the waterfall: its levels' colours and its age left, its frequencies under it
		return max(UIWidth("−100", fAxis)+sgKeyW+3, UIWidth("99 min", fAxis)) + 8, shMarMin, 3, shRulerH, true
	case 5: // sound: its plot's texts are inside it
		return shMarMin, shMarMin, 2, 2, true
	}
	return 0, 0, 0, 0, false
}

// renderShell is Render under the instrument frame.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211, REQ-DSO-309
func renderShell(sf Canvas, f *sample.Frame, hud HUD, persist []Layer) {
	fine := f != nil && (f.Wide() || hasPrecision(f))
	f = view8(f)
	sm := metricsOf(sf)
	ui := &hud.UI
	g := shellLayout(sm, f, hud)
	shellFocusShown.Store(g.focus)
	keepStrips(sf)
	W, foot := g.m.W, image.Rect(0, g.footT, g.m.W, g.footT+shFootH)
	switch {
	case g.focus:
		sf.Fill(cPlot)
	case ui.Confirm == nil && ui.Sheet == nil: // the bars, the column beside the plot and a sheet have grounds of their own
		fillRect(sf, 0, shHeadH, g.wsW, g.footT-shHeadH, cPlot)
	}

	acquiring := hud.Running && f != nil && f.Snapshot.TdivS > 0 && hud.TdivS > 0 &&
		math.Abs(f.Snapshot.TdivS-hud.TdivS) > 1e-9*hud.TdivS
	said := false // the notice is in the frame: no box
	pf := f       // the record drawn and read: none of this timebase yet while acquiring
	if acquiring {
		pf = nil
	}
	var over overText
	switch {
	case ui.Confirm != nil || ui.Sheet != nil:
		if t := drawStrip(sf, stSheet, image.Rect(0, shHeadH, W, g.m.H), func(sf Canvas) { drawShellCard(sf, f, hud, g) }); t != nil && !t.hole.Empty() {
			drawPreviewView(sf, f, hud, ui.Sheet, t.hole)
		}
		var keys *wsview.Keys
		if keys = ui.Keys; ui.Confirm != nil {
			keys = &wsview.Keys{Items: ui.Confirm.Keys}
		}
		drawKeysStrip(sf, keys, g)
	case g.focus:
		drawShellPlot(sf, pf, f, hud, g, fine, persist, acquiring, &over)
		cursorLines(sf, hud, g, &over)
		drawShellFocus(sf, pf, hud, g)
	default:
		drawShellPlot(sf, pf, f, hud, g, fine, persist, acquiring, &over)
		drawPaneStrip(sf, pf, hud, g)
		said = drawShellSub(sf, pf, hud, g, &over)
		cursorLines(sf, hud, g, &over)
		drawStrip(sf, stFoot, foot, func(sf Canvas) { drawShellFoot(sf, pf, hud, g, true) })
		if ui.Keys != nil {
			drawKeysStrip(sf, ui.Keys, g)
		} else {
			drawStrip(sf, stRail, image.Rect(W-shRailW, shHeadH, W, g.footT), func(sf Canvas) { drawShellRail(sf, ui.WS, g) })
		}
	}
	if !g.focus {
		drawStrip(sf, stHead, image.Rect(0, 0, W, shHeadH), func(sf Canvas) { drawShellHead(sf, pf, hud, g) })
	}
	drawShellNotes(sf, g, hud, said)
}

// drawShellFocus writes inside the focus view's plot what the bars said:
// the state, each shown channel's scale and the timebase, and the key that
// brings the frame back.
// TRLC-LINKS: REQ-DSO-321, REQ-DSO-304
func drawShellFocus(sf Canvas, f *sample.Frame, hud HUD, g shellGeo) {
	const y0, h = 3, 17
	y := textY(fSansB, y0, h)
	text, c, square := shellState(hud)
	var buf [48]byte
	room := g.m.W - UIWidth(focusBack, fSans) - 12 - 36 - 8 // up to the loading indicator
	freq := true
	for pass := range 3 { // measure, without the frequencies when they do not fit, then draw on a ground of that width
		draw := pass == 2
		x := 8
		put := func(s string, col Color, f Face) {
			if draw {
				UIText(sf, x, y, s, col, f)
			}
			x += UIWidth(s, f)
		}
		if draw {
			if square {
				fillRect(sf, x, y0+h/2-3, 7, 7, c)
			} else {
				fillDot7(sf, x, y0+h/2-3, c)
			}
		}
		x += 12
		put(text, c, fSansB)
		for ch := range hud.numChans() {
			ch0 := hud.Ch[ch]
			if !hud.shown(ch) || ch0.VdivV <= 0 {
				continue
			}
			x += 12
			b := append(append(buf[:0], chanLongName(ch)...), ' ')
			b = appendQ(b, ch0.VdivV*hal.ProbeFactor(ch0.Probe), "V/div", 3, true)
			if freq {
				b = appendFreq(append(b, "  "...), f, hud, ch)
			}
			put(bstr(b), readingColour(hud, ch), fSansB)
		}
		if hud.TdivS > 0 {
			x += 12
			put(bstr(appendQ(buf[:0], shownTdiv(f, hud, g.m), "s/div", 3, true)), cFg, fSansB)
		}
		freq = freq && x <= room
		if pass == 1 {
			fillRect(sf, 3, y0, x+2, h, cPlot)
		}
	}
	const back = focusBack
	w := UIWidth(back, fSans)
	fillRect(sf, g.m.W-w-12, y0, w+9, h, cPlot)
	UIText(sf, g.m.W-w-8, textY(fSans, y0, h), back, cDim, fSans)
	if hud.Busy != "" {
		drawFocusBusy(sf, hud)
	}
}

// focusBack names the key that brings the frame back.
const focusBack = "Display · frame"

// drawFocusBusy draws the loading indicator in the focus view, left of the
// key's name: the percentage, or a bar that travels when it is not known; not
// busy, the cell is cleared.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-321
func drawFocusBusy(sf Canvas, hud HUD) {
	const y0, h, w = 3, 17, 36
	x := metricsOf(sf).W - UIWidth(focusBack, fSans) - 12 - w
	fillRect(sf, x, y0, w, h, cPlot)
	switch {
	case hud.Busy == "":
	case hud.BusyPct < 0:
		fillRect(sf, x+(hud.BusyPhase&3)*(w/4), y0+h/2, w/4, 2, cFg)
	default:
		var buf [8]byte
		UITextRight(sf, x+w-4, textY(fSansB, y0, h), bstr(appendPct(buf[:0], hud.BusyPct)), cFg, fSansB)
	}
}

// ---- the head ----

// streamLive reports a decoded stream under way or starting: the instrument
// runs, though the display's captures are stopped for it.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-228
func streamLive(hud HUD) bool {
	return hud.StreamOn && (hud.Stream.State == streamwire.Streaming || hud.Stream.State == streamwire.Starting)
}

// shellState is the head's acquisition state: its text, colour and whether
// the marker is the stopped square. Waiting stays apart from triggered and
// a stopped record never reads as live (implementation.md, State rules); a
// stream is running, not stopped with the captures it stands in for.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211, REQ-DSO-304, REQ-DSO-315
func shellState(hud HUD) (text string, c Color, square bool) {
	switch {
	case hud.AutosetBusy:
		return "Autoset · searching", cWait, false
	case streamLive(hud) && hud.Stream.State == streamwire.Starting:
		return "Stream · starting", cWait, false
	case streamLive(hud):
		return "Running · stream", cRun, false
	case !hud.Running && hud.UI.Single:
		return "Stopped · single", cStopped, true
	case !hud.Running:
		return "Stopped", cStopped, true
	case hud.CaptureFault:
		return "No captures", cWait, false
	case hud.Single:
		return "Single · waiting", cWait, false
	case hud.Roll:
		return "Running · roll", cRun, false
	case hud.Waiting:
		return "Running · waiting", cWait, false
	case hud.Trigd:
		return "Running · triggered", cRun, false
	case hud.Norm:
		return "Running · waiting", cWait, false
	}
	return "Running · auto", cRun, false
}

// shellWSName is the head's name: the open sheet's tab, else the
// workspace's.
// TRLC-LINKS: REQ-DSO-211
func shellWSName(ui *wsview.View) string {
	if ui.Sheet != nil {
		for _, t := range ui.Sheet.Tabs {
			if t.Active {
				return tabTitle(t.Name)
			}
		}
	}
	if ui.Confirm != nil && ui.Confirm.WSName != "" {
		return shHeading(ui.Confirm.WSName)
	}
	return shHeading(wsview.Names[clampI(int(ui.WS), 0, wsview.Count-1)])
}

// The head's fields right of the address, each in a slot as wide as its
// widest text, so no figure moves a divider or its neighbour.
type headSlots struct {
	rateDiv, tdivDiv int // the dividers left of the rate and of the time/div
	modeX            int // where the acquisition mode's name starts
	tdivR            int // the time/div's right edge
	trigR            int // the trigger's right edge
	trigL            int // where an edge trigger's source starts
	freqR            int // the frequency's right edge, left of the trigger
	freqL            int
}

// headSlotsOf are the head's slots on screen m, with room beside the rate for
// the acquisition mode's name.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-333
func headSlotsOf(m *Metrics, mode string) (h headSlots) {
	pad := 9
	if mode != "" { // its name needs the room
		pad = 5
	}
	h.rateDiv = m.W - 9 - UIWidth("888.8 MS/s/ch", fSansB) - pad
	if mode != "" {
		h.rateDiv -= UIWidth(mode, fSansB) + pad
		h.modeX = h.rateDiv + pad
	}
	h.tdivR = h.rateDiv - pad
	h.tdivDiv = h.tdivR - UIWidth("88.8 ms/div", fSansB) - pad
	h.trigR = h.tdivDiv - pad
	h.trigL = h.trigR - UIWidth("−8.88 mV", fSansB) - trigValueX
	h.freqR = h.trigL - pad
	h.freqL = h.freqR - UIWidth("CH1 8.88 MHz", fSansB)
	return h
}

// trigValueX is where an edge trigger's level starts, from its source's name:
// the name, the slope's arrow and their gaps.
const trigValueX = 47

// drawShellHead draws the head: name, state, then in fixed slots the
// frequency, the trigger, the time a division, and the sample rate.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211, REQ-DSO-304, REQ-DSO-333
func drawShellHead(sf Canvas, f *sample.Frame, hud HUD, g shellGeo) {
	W := g.m.W
	fillRect(sf, 0, 0, W, shHeadH-1, cHead)
	hline(sf, 0, W-1, shHeadH-1, cHeadLine)
	y := textY(fSansB, 0, shHeadH-1)
	x := UIText(sf, 9, y, shellWSName(&hud.UI), cTitle, fSansB) + 10
	text, c, square := shellState(hud)
	cy := (shHeadH - 1) / 2
	if square {
		fillRect(sf, x, cy-3, 7, 7, c)
	} else {
		fillDot7(sf, x, cy-3, c)
	}
	h := headSlotsOf(g.m, hud.AcqName)
	a := addrSlotOf(hud, h, x)
	if a.short {
		text = shortState(text)
	}
	stateR := UIText(sf, x+12, y, text, c, fSansB)

	var buf [96]byte
	vline(sf, h.rateDiv, shHeadH/2-7, shHeadH/2+6, cDivider)
	vline(sf, h.tdivDiv, shHeadH/2-7, shHeadH/2+6, cDivider)
	if hz := headRate(hud); hz > 0 {
		b := appendQ(buf[:0], hz, "S/s", 4, true) // "1 GS/s", "1.024 MS/s"
		if headSampled(hud) > 1 {
			b = append(b, "/ch"...) // what each of them has
		}
		UITextRight(sf, W-9, y, bstr(b), cFg, fSansB)
	}
	if hud.AcqName != "" {
		UIText(sf, h.modeX, y, hud.AcqName, cWait, fSansB)
	}
	if hud.TdivS > 0 {
		UITextRight(sf, h.tdivR, y, bstr(appendQ(buf[:0], shownTdiv(f, hud, g.m), "s/div", 3, true)), cFg, fSansB)
	}

	freq, slotR := headFreq(hud), a.r
	if tag := appendTrigTag(buf[:0], hud); len(tag) > 0 { // a trigger that is no plain edge
		left := a.textR + 8 // what the trigger's words may take begins there
		if freq && UIWidth(bstr(tag), fSansB) > h.trigR-h.trigL {
			h.freqL = left // the frequency stands beside the address
			left += UIWidth("CH1 8.88 MHz", fSansB) + 8
		}
		s := fitText(bstr(tag), h.trigR-left, fSansB)
		UITextRight(sf, h.trigR, y, s, cTrig, fSansB)
		slotR = min(slotR, h.trigR-UIWidth(s, fSansB)-8)
	} else {
		UIText(sf, h.trigL, y, chanLongName(hud.TrigSrc), cTrig, fSansB)
		drawSlope(sf, h.trigL+30, cy-4, hud.TrigRising, cTrig)
		UIText(sf, h.trigL+trigValueX, y, bstr(appendQ(buf[:0], hud.TrigLvlV, "V", 3, false)), cTrig, fSansB)
	}
	if freq && h.freqL > stateR+8 {
		drawHeadFreq(sf, f, hud, h.freqL, y)
		slotR = min(slotR, h.freqL-addrGap)
	}
	slotB := stateR + addrGap
	slotL := max(a.l, slotB)
	shellSlotL.Store(int32(slotL)) //nolint:gosec // G115: a screen's column
	shellSlotR.Store(int32(slotR)) //nolint:gosec // G115: a screen's column
	shellSlotB.Store(int32(slotB)) //nolint:gosec // G115: a screen's column
	drawShellSlot(sf, hud, slotB, slotL, slotR)
}

// headFreq: the head tells the signal's frequency, which SCOPE's readings and
// SOUND's tuner tell themselves.
// TRLC-LINKS: REQ-DSO-311, REQ-DSO-333
func headFreq(hud HUD) bool {
	ui := &hud.UI
	return ui.Sound == nil && (ui.WS != wsview.Scope || ui.Sheet != nil || ui.Confirm != nil)
}

// freqChan is the channel whose frequency is told: the trigger's source, or
// the first shown when that one is not.
// TRLC-LINKS: REQ-DSO-333
func freqChan(hud HUD) int {
	if hud.TrigSrc >= 0 && hud.TrigSrc < hud.numChans() && hud.shown(hud.TrigSrc) {
		return hud.TrigSrc
	}
	for ch := range hud.numChans() {
		if hud.shown(ch) {
			return ch
		}
	}
	return -1
}

// drawHeadFreq writes the frequency at x: "CH1 1.00 kHz", dimmed while it is
// read from the record before the trigger armed.
// TRLC-LINKS: REQ-DSO-304, REQ-DSO-311, REQ-DSO-333
func drawHeadFreq(sf Canvas, f *sample.Frame, hud HUD, x, y int) {
	var buf [40]byte
	if ch, v := hud.UI.TrigCh, hud.UI.TrigFreq; v != "" { // the panel's: the counter's, and of a hidden source too
		b := append(append(buf[:0], chanLongName(ch)...), ' ')
		UIText(sf, x, y, bstr(append(b, v...)), readingColour(hud, ch), fSansB)
		return
	}
	ch := freqChan(hud)
	if ch < 0 {
		return
	}
	b := append(append(buf[:0], chanLongName(ch)...), ' ')
	UIText(sf, x, y, bstr(appendFreq(b, f, hud, ch)), readingColour(hud, ch), fSansB)
}

// appendFreq appends channel ch's frequency in record f, "— Hz" without one.
// TRLC-LINKS: REQ-DSO-311, REQ-DSO-333
func appendFreq(b []byte, f *sample.Frame, hud HUD, ch int) []byte {
	if hud.reads(f) {
		if m := chanMeasure(f, hud, ch); m != nil && m.HasTiming {
			return appendQ(b, m.Freq, "Hz", 3, false)
		}
	}
	return append(b, "— Hz"...)
}

// appendTrigTag appends a trigger that is no plain edge in words, its
// condition left out when the slot has no room for it: "SPI · any byte",
// "UART · 55 AA", "CH2 pulse < 5 ns"; nothing for an edge.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-333
func appendTrigTag(b []byte, hud HUD) []byte {
	if hud.SerialArmed {
		name := "Bus"
		if n := hud.DecProto; n > 0 && n < len(protoNames) && protoNames[n] != "" {
			name = protoNames[n]
		}
		return uimodel.AppendMatch(append(append(b, name...), " · "...), hud.SerialMatch)
	}
	q := &hud.TrigQual
	kind, cond, lo, hi := "", 0, 0.0, 0.0
	switch {
	case hud.ZoneTrig:
		kind = " zone"
	case hud.TrigType == 1:
		kind, cond, lo, hi = " pulse", q.PulseCond, q.PulseMinNs, q.PulseMaxNs
	case hud.TrigType == 2:
		kind, cond, lo, hi = " slope", q.SlopeCond, q.SlopeMinNs, q.SlopeMaxNs
	case hud.TrigType == 3:
		if b = append(b, chanLongName(hud.TrigSrc)...); q.VideoLine <= 0 { // 0 is any of them
			return append(b, " video · every line"...)
		}
		return appendInt(append(b, " video line "...), q.VideoLine)
	default:
		return b
	}
	b = append(append(b, chanLongName(hud.TrigSrc)...), kind...)
	n := len(b)
	switch cond {
	case 1:
		b = appendQ(append(b, " < "...), lo*1e-9, "s", 3, true)
	case 2:
		b = appendQ(append(b, " > "...), hi*1e-9, "s", 3, true)
	case 3:
		b = appendQ(append(b, ' '), lo*1e-9, "s", 3, true)
		b = appendQ(append(b, "–"...), hi*1e-9, "s", 3, true)
	}
	if UIWidth(bstr(b), fSansB) > trigTagW {
		return b[:n]
	}
	return b
}

// trigTagW is the room a trigger in words has.
const trigTagW = 150

// headRate is the record's sample rate a channel, not the share of it the
// display was given; 0 unknown. The eye's figures are of the record folded,
// which may not be the one on the screen: its rate stands there.
// TRLC-LINKS: REQ-DSO-211
func headRate(hud HUD) float64 {
	if e := hud.UI.Eye; e != nil && e.SampleS > 0 {
		return 1 / e.SampleS
	}
	if hud.RecordHz > 0 || hud.SampleS <= 0 {
		return hud.RecordHz
	}
	return 1 / hud.SampleS
}

// headSampled is how many channels are sampled at that rate: those shown,
// and the one that is off and still sampled (RateNote; the foot says why).
// TRLC-LINKS: REQ-DSO-211
func headSampled(hud HUD) int {
	n := 0
	for ch := range hud.numChans() {
		if hud.shown(ch) {
			n++
		}
	}
	if n == 1 && hud.RateNote != "" {
		n++
	}
	return n
}

// divider draws a 14 px divider at column x centred on row cy.
// TRLC-LINKS: REQ-DSO-211
func divider(sf Canvas, x, cy int) { vline(sf, x, cy-7, cy+6, cDivider) }

// fillDot7 draws the 7 px state circle with its top-left at (x, y).
// TRLC-LINKS: REQ-DSO-211
func fillDot7(sf Canvas, x, y int, c Color) {
	for r, span := range [7][2]int{{2, 4}, {1, 5}, {0, 6}, {0, 6}, {0, 6}, {1, 5}, {2, 4}} {
		hline(sf, x+span[0], x+span[1], y+r, c)
	}
}

// drawSlope draws the trigger slope's 9×9 arrow with its top-left at
// (x, y): rising up to the right, falling down to the right.
// TRLC-LINKS: REQ-DSO-021
func drawSlope(sf Canvas, x, y int, rising bool, c Color) {
	if rising {
		drawLine(sf, x, y+8, x+8, y, c)
		drawLine(sf, x+1, y+8, x+8, y+1, c)
		hline(sf, x+4, x+8, y, c)
		vline(sf, x+8, y, y+4, c)
		return
	}
	drawLine(sf, x, y, x+8, y+8, c)
	drawLine(sf, x+1, y, x+8, y+7, c)
	hline(sf, x+4, x+8, y+8, c)
	vline(sf, x+8, y+4, y+8, c)
}

// chanLongName is "CH1".."CH4".
// TRLC-LINKS: REQ-DSO-021
func chanLongName(ch int) string {
	if ch >= 0 && ch < len(chanLongNames) {
		return chanLongNames[ch]
	}
	return "CH?"
}

var chanLongNames = [...]string{"CH1", "CH2", "CH3", "CH4"}

// ---- the foot ----

// drawShellFoot draws the foot. In a workspace (ws): each channel's scale
// and coupling (or Off) left, the trigger mode and the depth right, and
// between them the knobs' jobs with their pushes and the workspace key's next
// view. Short of room the depth goes, then the scales are written shorter: a
// push that is not told is not found. Under a sheet or a review the row is
// theirs: only its ground is drawn.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211, REQ-DSO-213, REQ-DSO-309, REQ-DSO-315, REQ-DSO-333
func drawShellFoot(sf Canvas, f *sample.Frame, hud HUD, g shellGeo, ws bool) {
	W, t := g.m.W, g.footT
	if !ws {
		fillRect(sf, 0, t+1, W, shFootH-1, cSub)
		hline(sf, 0, W-1, t, cToolLine)
		return
	}
	fillRect(sf, 0, t+1, W, shFootH-1, cHead)
	hline(sf, 0, W-1, t, cFootLine)
	y := textY(fSansB, t+1, shFootH-1)
	cy := t + shFootH/2
	var dbuf, abuf [64]byte
	depth, again := "", ""
	if f != nil {
		if n := cmp.Or(max(f.Depth, 0), f.Len()); n > 0 {
			depth = bstr(appendDepth(dbuf[:0], n))
		}
	}
	mode := trigModeName(hud)
	pn := shellPaneOf(&hud.UI)
	var segs []wsview.Seg
	if pn != nil {
		segs = pn.Tool
		if pn.Again != "" {
			again = bstr(againText(abuf[:0], pn.Again))
		}
	}
	const pad = 9
	need := 2*pad + toolSegsW(segs, hud) + UIWidth(mode, fSansB) + pad
	if again != "" {
		need += UIWidth(again, fSans) + 12
	}
	dw := 0
	if depth != "" {
		dw = UIWidth(depth, fSans) + 2*pad
	}
	short := 0
	for short < 3 && footChans(nil, hud, 9, y, cy, short)+need+dw > W-pad {
		switch n := len(segs) - 1; {
		case dw > 0:
			depth, dw = "", 0
		case short == 2 && n > 0 && segs[n].Key == "Zoom": // a third knob's job, which its own key tells too
			need -= toolSegsW(segs, hud) - toolSegsW(segs[:n], hud)
			segs = segs[:n]
		default:
			short++
		}
	}
	x := footChans(sf, hud, 9, y, cy, short)
	xr := W - pad
	if depth != "" {
		xr = UITextRight(sf, xr, y, depth, cFg, fSans) - pad
		divider(sf, xr, cy)
		xr -= pad
	}
	xr = UITextRight(sf, xr, y, mode, cFg, fSansB) - pad
	if pn == nil {
		return
	}
	divider(sf, x, cy)
	divider(sf, xr, cy)
	x, xr = x+pad, xr-pad
	if again != "" {
		xr = UITextRight(sf, xr, y, again, cToolFg, fSans) - 12
	}
	drawToolSegs(sf, x, xr, y, cy, segs, hud)
}

// chanShort names a channel where there is no room for "CH1".
var chanShort = [MaxChans]string{"1:", "2:", "3:", "4:"}

// footChans writes each channel's scale, coupling and probe from x and
// returns the first free column; with no canvas it only measures. short
// writes less: 1 the volts a division without "/div", 2 no plain coupling,
// 3 the channel's number alone, no bandwidth limit and no invert. The reason a channel that is off is sampled
// stays: in every workspace it is why the rate is halved.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-315, REQ-DSO-333
func footChans(sf Canvas, hud HUD, x, y, cy, short int) int {
	put := func(s string, c Color, f Face) {
		if sf != nil {
			UIText(sf, x, y, s, c, f)
		}
		x += UIWidth(s, f)
	}
	var buf [48]byte
	for ch := range hud.numChans() {
		if ch > 0 {
			if sf != nil {
				divider(sf, x, cy)
			}
			x += 9
		}
		col := chanColor(ch)
		if short < 3 || ch >= len(chanShort) {
			put(chanLongName(ch), col, fSansB)
		} else {
			put(chanShort[ch], col, fSansB)
		}
		x += 7 - min(short, 3)
		c := hud.Ch[ch]
		if !hud.shown(ch) {
			put("Off", col, fSansB)
			if hud.RateNote != "" && hud.numChans() == 2 { // off the screen, and sampled still
				put(" · ", cDim, fSans)
				put(hud.RateNote, cDim, fSans)
			}
			x += 9
			continue
		}
		unit, dot := "V/div", " · "
		if short > 0 {
			unit, dot = "V", " "
		}
		probe := hal.ProbeFactor(c.Probe)
		b := appendQ(buf[:0], c.VdivV*probe, unit, 3, true)
		if cpl := cplName(c.Cpl); short < 2 || cpl != "DC" {
			b = append(append(b, dot...), cpl...)
		}
		if probe != 1 { // 1× is the plain case: unsaid
			b = append(b, dot...)
			b = appendProbe(b, probe)
			b = append(b, "×"...)
		}
		if short < 3 && c.BW {
			b = append(append(b, dot...), "BW"...)
		}
		if short < 3 && c.Inv {
			b = append(append(b, dot...), "Inv"...)
		}
		put(bstr(b), col, fSansB)
		x += 9
	}
	return x
}

// trigModeName is the trigger mode the foot names: Auto, Normal or Single.
// TRLC-LINKS: REQ-DSO-021
func trigModeName(hud HUD) string {
	switch {
	case hud.Single || !hud.Running && hud.UI.Single:
		return "Single"
	case hud.Norm:
		return "Normal"
	}
	return "Auto"
}

// cplName is a coupling's name.
// TRLC-LINKS: REQ-DSO-021
func cplName(mode int) string {
	switch strings.TrimSpace(cplTag(mode)) {
	case "AC":
		return "AC"
	case "GND":
		return "GND"
	}
	return "DC"
}

// ---- the rail ----

// railKeyRows are the F-key rows' bounds: midway between the keys' centres
// on the bezel (Metrics.SoftkeyY), so each label sits beside its key.
// TRLC-LINKS: REQ-DSO-211
func railKeyRows(m *Metrics) (b [6]int) {
	b[0] = shHeadH
	for i := 1; i < 5; i++ {
		b[i] = (m.SoftkeyY[i-1] + m.SoftkeyY[i]) / 2
	}
	b[5] = m.H - shFootH
	return b
}

// railShort are the workspaces' rail tags (design-system.md).
var railShort = wsview.Short

// fKeyNames are "F1".."F5".
var fKeyNames = [5]string{"F1", "F2", "F3", "F4", "F5"}

// railInkL and railInkR are the columns of the rail its letters keep to: two
// clear on each side, between the rail's line and the screen's edge.
const railInkL, railInkR = 3, shRailW - 2

// drawShellRail draws the five workspace keys, the active one filled.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-309
func drawShellRail(sf Canvas, active wsview.WS, g shellGeo) {
	x0 := g.m.W - shRailW
	rows := railKeyRows(g.m)
	fillRect(sf, x0, shHeadH, shRailW, g.footT-shHeadH, cRailBg)
	vline(sf, x0, shHeadH, g.footT-1, cRailLine)
	for i := range 5 {
		t, b := rows[i], rows[i+1]
		fg, fg2 := cRailFg, cRailFg
		if wsview.WS(i) == active {
			switch sty.sel {
			case selBar:
				fillRect(sf, x0+1, t, shRailW-1, b-t-1, cSelBg)
				fillRect(sf, x0+1, b-4, shRailW-1, 3, cAccent) // under the tag: at its side it would touch the letters
				fg, fg2 = cPickFg, cPickFg
			case selSoft:
				fillRound(sf, x0+1, t+3, shRailW-1, b-t-7, cSelBg, cRailBg)
				fg, fg2 = cPickFg, cPickFg
			case selFrame, selBlock:
				fillRect(sf, x0+1, t, shRailW-1, b-t-1, cAccent)
				fg, fg2 = cAccentInk, cAccentInk
			}
		}
		if i < 4 {
			hline(sf, x0+1, g.m.W-1, b-1, cEdge)
		}
		cy := g.m.SoftkeyY[i]
		uiTextWithin(sf, x0+railInkL, x0+railInkR, cy-16, fKeyNames[i], fg, fSansB)
		uiTextWithin(sf, x0+railInkL, x0+railInkR, cy, railShort[i], fg2, fAxis)
	}
}

// ---- the sub-bar and the tool row ----

// drawShellSub draws the sub-bar (over: as in drawShellPlot): in Scope each channel's two key readings
// (Off when it is hidden), a status in the middle and the span right; in
// the other workspaces the pane's title, caption and range. A notice takes
// the middle for its time; it reports whether it was drawn there (a long
// one, or one with a progress bar, needs the box over the plot).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211, REQ-DSO-311
func drawShellSub(sf Canvas, f *sample.Frame, hud HUD, g shellGeo, over *overText) bool {
	if g.inPlot {
		return drawShellInPlot(sf, f, hud, g, over)
	}
	if g.noSub {
		return false
	}
	t := shHeadH
	fillRect(sf, 0, t, g.wsW, shSubH-1, cSub)
	hline(sf, 0, g.wsW-1, t+shSubH-1, cPaneLine)
	y := textY(fSansB, t, shSubH-1)
	cy := t + shSubH/2
	ui := &hud.UI
	pn := shellPaneOf(ui)
	scope := pn == nil || ui.WS == wsview.Scope
	var buf [96]byte
	right := ""
	if pn != nil && pn.Right != "" {
		right = shText(pn.Right)
		if _, n, ok := strings.Cut(right, " UI folded from "); ok { // the table has the count
			right = n
		}
	} else {
		whole := hud
		if hud.ViewMode == 1 { // X-Y plots the whole record, whatever the zoom
			whole.Zoom = 1
		}
		right = bstr(appendSpan(buf[:0], whole))
	}
	xr := UITextRight(sf, g.wsW-9, y, fitText(right, 260, fSans), cFg, fSans) - 12
	x := 9
	if !scope {
		x = UIText(sf, 9, y, shellPaneTitle(ui, pn), cTitle, fSansB) + 12
	} else {
		x = drawSubReadings(sf, f, hud, 9, y, cy, nil, &g.meas)
	}
	mid := func(msg string, c Color) {
		msg = fitText(msg, xr-x, fSansB)
		w := UIWidth(msg, fSansB)
		at := min(max((g.wsW-w)/2, x), xr-w) // the bar's middle, beside its neighbours
		if scope {
			at = (x + xr - w) / 2
		}
		UIText(sf, at, y, msg, c, fSansB)
	}
	note := shellStatusNote(hud)
	notice := ""
	if g.noteT == 0 {
		notice = shortNote(hud)
	}
	switch {
	case notice != "" && UIWidth(notice, fSansB) <= xr-x:
		mid(notice, cFg)
		return true
	case note != "" && xr-x > 40:
		mid(note, cWait)
	case scope && !hud.Running && ui.Single && f != nil && f.Seq > 0 && xr-x > 40:
		b := appendInt(append(buf[:0], "Single captured · frame "...), int(f.Seq%1_000_000))
		mid(bstr(b), cFg)
	case !scope && pn.Caption != "":
		c := cFg
		if pn.CapCol != wsview.Text {
			c = inkOf(pn.CapCol)
		}
		mid(shText(pn.Caption), c)
	case hud.CurOn && ui.Meas == nil && hud.ViewMode == 0: // Measure's pane reads the cursors out
		mid(bstr(cursorReadout(buf[:0], f, hud, g.m)), cFg)
	}
	return false
}

// shellPlotLast is the last row of the plot's traces: the graticule's, or
// the row over the decode strip while a bus is decoded under the plot.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-214
func shellPlotLast(hud HUD, g shellGeo) int {
	p := fullPlotOf(winMetrics(g.m, g.gw, g.gh))
	if !hud.UI.Layout.HideTraces && decodeStrip(hud) {
		p = p.aboveStrip()
	}
	return p.last()
}

// shellStatusNote is the sub-bar's status: Autoset at work, a trigger
// waiting on a record kept from before, an armed Single.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-304
func shellStatusNote(hud HUD) string {
	switch {
	case hud.AutosetBusy:
		if hud.AutosetMsg != "" {
			if hud.AutosetMsg == "AUTOSET..." { // the banner's word at the start of a sweep
				return "Searching for a stable edge"
			}
			return shText(hud.AutosetMsg)
		}
		return "Searching for a stable edge"
	case !hud.Running:
		return ""
	case hud.Single:
		return "Armed · previous frame"
	case hud.Waiting || hud.Norm && !hud.Trigd && !hud.Roll:
		return "No crossing · previous frame"
	}
	return ""
}

// shellPending: the record on screen is from before the trigger now armed
// (waiting, or a Single armed): its traces are dimmed so it is not read as
// the new event.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-304
func shellPending(hud HUD) bool {
	return hud.Running && (hud.Single || hud.Waiting || hud.Norm && !hud.Trigd && !hud.Roll || hud.AutosetBusy)
}

// appendSpan appends the time the screen shows, "5 ms"; zoomed, the zoom and
// the time it magnifies a part of, so that no reader takes one for the
// other: "Zoom 10× of 5 ms".
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-310, REQ-DSO-331
func appendSpan(b []byte, hud HUD) []byte {
	if z := hud.Zoom; z > 1 {
		b = append(b, "Zoom "...)
		b = appendInt(b, z)
		b = append(b, "× of "...)
	}
	return appendQ(b, hud.TdivS*10, "s", 3, true)
}

// shellPaneOf is the view's pane header (nil: Scope's or none).
// TRLC-LINKS: REQ-DSO-211
func shellPaneOf(v *wsview.View) *wsview.Pane {
	switch {
	case v.Picker != nil:
		return &pickerPane
	case v.Bus != nil:
		return &v.Bus.Pane
	case v.Eye != nil:
		return &v.Eye.Pane
	case v.Visual != nil:
		return &v.Visual.Pane
	case v.Spec != nil:
		return &v.Spec.Pane
	case v.Meas != nil:
		return &v.Meas.Pane
	case v.Cmp != nil:
		return &v.Cmp.Pane
	case v.Sound != nil:
		return &v.Sound.Pane
	case v.Scope != nil:
		return &v.Scope.Pane
	}
	return nil
}

// pickerPane is the byte picker's sub-bar and knob jobs: both knobs turn to
// the first byte, so one entry says it; their pushes differ.
var pickerPane = wsview.Pane{
	Right: "Menu · back",
	Tool:  []wsview.Seg{{Key: "Adjust or Position", Job: "First byte"}, {Key: "Adjust push", Job: "trigger on them"}, {Key: "Position push", Job: "trigger to centre"}},
}

// againText is "F2 again: Eye diagram" as the tool row says it: "F2 again ·
// Eye diagram".
// TRLC-LINKS: REQ-DSO-211
func againText(b []byte, s string) []byte {
	s = shText(s)
	if i := strings.Index(s, ": "); i >= 0 {
		b = append(b, s[:i]...)
		b = append(b, " · "...)
		n := len(b)
		b = append(b, s[i+2:]...)
		if n < len(b) && b[n] >= 'a' && b[n] <= 'z' {
			b[n] -= 'a' - 'A'
		}
		return b
	}
	return append(b, s...)
}

// pushSign stands for a push of the knob named before it.
const pushSign = "⤓"

// segPush: the entry is the push of the knob before it; a knob's name with
// "push" in it is that push alone ("Adjust push").
// TRLC-LINKS: REQ-DSO-213, REQ-DSO-333
func segPush(s wsview.Seg) (name string, push bool) {
	if s.Key == keyPushName {
		return "", true
	}
	if name, ok := strings.CutSuffix(s.Key, " push"); ok {
		return name, true
	}
	return s.Key, false
}

// drawToolSegs draws the knobs' jobs between x and xr: each knob bold, its
// job after it, and a push's job after the push's sign. A knob without room
// is left out with its push, the last one first.
// TRLC-LINKS: REQ-DSO-213, REQ-DSO-333
func drawToolSegs(sf Canvas, x, xr, y, cy int, segs []wsview.Seg, hud HUD) {
	for len(segs) > 0 && toolSegsW(segs, hud) > xr-x {
		n := len(segs) - 1
		for n > 0 && segs[n].Key == keyPushName {
			n--
		}
		if n == 0 {
			break
		}
		segs = segs[:n]
	}
	for i, s := range segs {
		name, push := segPush(s)
		var buf [64]byte
		if name != "" {
			if i > 0 {
				x += 9
				divider(sf, x, cy)
				x += 10
			}
			x = UIText(sf, x, y, shText(name), cToolKey, fSansB) + 6
		} else {
			x += 7
		}
		if push {
			x = UIText(sf, x, y, pushSign, cToolKey, fSans) + 3
		}
		x = UIText(sf, x, y, fitText(bstr(toolJob(buf[:0], s, hud)), max(xr-x, 0), fSans), cToolFg, fSans)
	}
}

// toolSegsW is the width drawToolSegs takes.
// TRLC-LINKS: REQ-DSO-213, REQ-DSO-333
func toolSegsW(segs []wsview.Seg, hud HUD) int {
	w := 0
	for i, s := range segs {
		name, push := segPush(s)
		var buf [64]byte
		if name != "" {
			if i > 0 {
				w += 19
			}
			w += UIWidth(shText(name), fSansB) + 6
		} else {
			w += 7
		}
		if push {
			w += UIWidth(pushSign, fSans) + 3
		}
		w += UIWidth(bstr(toolJob(buf[:0], s, hud)), fSans)
	}
	return w
}

// toolJob is a knob's job as the row shows it, capitalised; the trigger
// position with its place: "Trigger position 50%".
// TRLC-LINKS: REQ-DSO-213
func toolJob(b []byte, s wsview.Seg, hud HUD) []byte {
	job := shText(s.Job)
	if job == "" {
		return b
	}
	if s.Key == keyPushName { // it goes on from the knob's job
		return append(b, job...)
	}
	if job[0] >= 'a' && job[0] <= 'z' {
		b = append(b, job[0]-'a'+'A')
		b = append(b, job[1:]...)
	} else {
		b = append(b, job...)
	}
	if job == "nothing to tune" {
		return append(b[:len(b)-len(job)], "No job here"...)
	}
	if s.Key == "Position" && job == "zoom position" { // zoomed in: the knob moves the view
		return append(b[:len(b)-len(job)], "Pan"...)
	}
	if s.Key == "Position" && job == "trigger position" {
		b = append(b[:len(b)-len(job)], "Trigger "...)
		b = appendInt(b, int(math.Round(hud.TrigPosFrac*100)))
		b = append(b, '%')
	}
	return b
}

// wrapPx wraps s into lines no wider than w in face f, at most len(out);
// it returns how many. No line ends inside a value or a match
// (uimodel.Breakable) unless that alone is wider than w.
// TRLC-LINKS: REQ-DSO-021
func wrapPx(s string, w int, f Face, out []string) int {
	n := 0
	for s != "" && n < len(out) {
		if UIWidth(s, f) <= w {
			out[n] = s
			return n + 1
		}
		cut := -1
		for i := len(s) - 1; i > 0; i-- {
			if s[i] != ' ' || UIWidth(s[:i], f) > w {
				continue
			}
			if uimodel.Breakable(s, i) {
				cut = i
				break
			}
			if cut < 0 || !uimodel.Whole(s, cut) && uimodel.Whole(s, i) { // a name wider than w with its value: between the two
				cut = i
			}
		}
		if cut < 0 {
			out[n] = fitText(s, w, f)
			return n + 1
		}
		out[n] = s[:cut]
		s = s[cut+1:]
		n++
	}
	if s != "" && n > 0 {
		out[n-1] = fitText(out[n-1]+" "+s, w, f)
	}
	return n
}

// shellPaneTitle is the sub-bar's title: the view the workspace shows
// (design-system.md: Packets, Peaks, Statistics, All values, Difference).
// TRLC-LINKS: REQ-DSO-211
func shellPaneTitle(v *wsview.View, pn *wsview.Pane) string {
	switch {
	case v.Picker != nil:
		return "Pick bytes"
	case v.Eye != nil:
		return "Eye diagram"
	case v.Visual != nil:
		return "Visual"
	case v.Bus != nil && streamPane(v.Bus):
		return "Stream"
	case v.Bus != nil:
		return "Packets"
	case v.Sound != nil:
		return "Sound"
	case v.Spec != nil && v.Spec.Bode:
		return "Bode"
	case v.Spec != nil && v.Spec.Heat:
		return "Waterfall"
	case v.Spec != nil:
		return "Peaks"
	case v.Meas != nil && v.Meas.All:
		return "All values"
	case v.Meas != nil:
		return "Statistics"
	case v.Cmp != nil:
		return "Compare"
	}
	return pn.Title
}

// addrGap is the room left and right of the address's slot.
const addrGap = 6

// addrSlot is the address's place in the head.
type addrSlot struct {
	l, r  int  // from its first column to the end of its room
	textR int  // where the address ends, l without one
	short bool // the state is said in one word, for the address's room
}

// addrSlotOf is where the address stands with the head's slots h and the
// state's mark at stateX: at the same column in every workspace, on every
// state, with room for the loading's percentage left of it. Where a mode's name
// takes that room the state is said in one word, and where that is not enough
// the percentage gives way: the address is whole, with its scheme and its port.
// TRLC-LINKS: REQ-DSO-168
func addrSlotOf(hud HUD, h headSlots, stateX int) (a addrSlot) {
	const widest = "http://255.255.255.255:8080"
	w := UIWidth(hud.URL, fSans)
	name := max(stateX, 9+UIWidth("Spectrum", fSansB)+10) + 12 // the longest name's state
	pct := addrGap + UIWidth("100%", fSansB) + addrGap
	a.r = h.freqL - addrGap
	lead := name + UIWidth("Running · triggered", fSansB) + pct
	if one := name + UIWidth("Triggered", fSansB); w > 0 && lead+w > a.r && one+addrGap+w <= a.r {
		lead, a.short = one+pct, true
	}
	a.l = max(lead, a.r-UIWidth(widest, fSans))
	if a.l+w > a.r {
		a.l = a.r - w
	}
	a.textR = a.l + w
	return a
}

// shortState is the state text in one word.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-304
func shortState(text string) string {
	switch text {
	case "Autoset · searching":
		return "Autoset"
	case "Stream · starting":
		return "Starting"
	case "Running · stream":
		return "Stream"
	case "Stopped · single":
		return "Stopped"
	case "Single · waiting":
		return "Single"
	case "Running · roll":
		return "Roll"
	case "Running · waiting":
		return "Waiting"
	case "Running · triggered":
		return "Triggered"
	case "Running · auto":
		return "Running"
	case "No captures":
		return "No capture"
	}
	return text
}

// The head's status slot: the device's address between the state and the
// trigger readout, and the loading while a frame is read or processed.

// shellSlotR is the slot's right edge in the last head drawn.
var shellSlotR atomic.Int32

// shellSlotL is where the address starts in the last head drawn.
var shellSlotL atomic.Int32

// shellSlotB is the left end of the loading's room in the last head drawn, right
// of the state's words.
var shellSlotB atomic.Int32

// shellFocusShown records that it was the focus view's, which has no head.
var shellFocusShown atomic.Bool

// drawShellSlot draws the head's status slot: the page's address, and
// while a frame is read a progress bar under it with the percentage left of
// it (a bar that travels when the progress is not known). The address stands
// whole, as it is typed into a browser, or not at all: a part of it opens no
// page. The address has the room from l to r, the loading from b: the
// percentage goes before the bar, and only the bar where the address leaves it no
// room; without an address, only the percentage where both do not fit.
// TRLC-LINKS: REQ-DSO-168
func drawShellSlot(sf Canvas, hud HUD, b, l, r int) {
	u := hud.URL
	if u != "" && UIWidth(u, fSans) <= r-l {
		UIText(sf, l, textY(fSans, 0, shHeadH-1), u, cDim, fSans)
	} else {
		u = ""
	}
	if hud.Busy == "" {
		return
	}
	const y, h, least = shHeadH - 4, 2, 24
	mid, pct := l, UIWidth("100%", fSansB)
	fits := b+pct+addrGap <= l
	if !fits && u == "" || r-mid < least {
		mid, fits = b+pct+addrGap, true
	}
	if mid-addrGap > r {
		return
	}
	x0, w := mid, max(r-mid, 0)
	fillRect(sf, x0, y, w, h, cDivider)
	if hud.BusyPct < 0 {
		seg := w / 4
		fillRect(sf, x0+(hud.BusyPhase&3)*seg, y, seg, h, cFg)
		return
	}
	fillRect(sf, x0, y, int(math.Round(min(hud.BusyPct, 100)/100*float64(w))), h, cFg)
	if !fits {
		return
	}
	var buf [8]byte
	UITextRight(sf, mid-addrGap, textY(fSansB, 0, shHeadH-1), bstr(appendPct(buf[:0], hud.BusyPct)), cFg, fSansB)
}

// appendPct appends a loading percentage, 100 at most: "42%".
// TRLC-LINKS: REQ-DSO-168
func appendPct(b []byte, pct float64) []byte {
	return append(appendInt(b, int(math.Round(min(pct, 100)))), '%')
}

// redrawShellSlot clears the head's slot and draws it again.
// TRLC-LINKS: REQ-DSO-168
func redrawShellSlot(sf Canvas, hud HUD) {
	if shellFocusShown.Load() {
		drawFocusBusy(sf, hud)
		return
	}
	l, r := int(shellSlotL.Load()), int(shellSlotR.Load())
	b := int(shellSlotB.Load())
	x0 := min(l, b)
	fillRect(sf, x0, 0, r-x0+1, shHeadH-1, cHead)
	drawShellSlot(sf, hud, b, l, r)
}
