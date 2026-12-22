// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The instrument frame (open-dso/docs/ux/design-system.md, "Native 800 ×
// 480 Non-Touch LCD"): a 28 px head with the workspace, the acquisition
// state and the trigger, timebase, rate and frame; a 26 px foot with the
// channels' scales and the trigger mode and depth; between them the
// workspace column and the 30 px rail of F1–F5 (a 92 px column of choices
// while a sheet is open). A workspace stacks a 25 px sub-bar, its data
// pane, the plot with its graticule inside L32/R34/T19/D19 margins, the
// Scope navigator and the 23 px tool row. A Layout without Shell keeps the
// older full-screen picture.

// The frame's geometry (design-system.md).
const (
	shHeadH  = 24
	shFootH  = 24
	shRailW  = 30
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
	cAccent, cAccentInk, cRun, cStopped, cPending, cTrig          Color
	cPaneBg, cPaneLine, cToolLine, cToolFg, cToolKey, cTabFg      Color
	cTabOn, cPickBg, cPickFg, cPickEdge, cInfoBg, cInfoEdge       Color
	cInfoFg, cSlotEmpty, cGridMaj, cGridMinor, cCentre, cTrigZero Color
	cTrigLevel, cAxisC1, cAxisC2, cRuler, cBadgeInk, cNavShade    Color
	cNavEdge, cNavFill, cNavHandle, cCurLine, cCurBadge, cCurInk  Color
	cRef, cFFTCursor, cFFTMarkBg, cDangerFg, cWarnText, cSelBg    Color
	cSelEdge, cDisabledFg, cTitle                                 Color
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
	if cTitle = cFg; sty.title {
		cTitle = cAccent
	}
	cRun = tok("run")
	cStopped = tok("stop")
	cPending = tok("pending")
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
	cNavShade = tok("nav-shade")
	cNavEdge = tok("nav-edge")
	cNavFill = tok("nav-fill")
	cNavHandle = tok("nav-handle")
	cCurLine = tok("cursor")
	cCurBadge = tok("cursor-badge")
	cCurInk = tok("cursor-ink")
	cRef = tok("ref")
	cFFTCursor = tok("fft-cursor")
	cFFTMarkBg = tok("fft-mark-bg")
	cDangerFg = tok("danger-fg")
	cWarnText = tok("warn")
	cSelBg = tok("on-bg")
	cSelEdge = tok("on-edge")
	cDisabledFg = tok("slot-empty")
}

// shellGeo is where the frame puts things on one screen for one view: rows
// are [top, bottom) and columns [left, right).
type shellGeo struct {
	m              *Metrics
	wsW            int // the workspace column's width (the rail or the choices right of it)
	footT, toolT   int
	paneT, paneB   int  // the data pane (paneB == paneT: none)
	cvT, cvB       int  // the plot's canvas, margins included
	navT           int  // the Scope navigator's top (0: none)
	gx, gy, gw, gh int  // the graticule's rectangle: the plot window
	marL, marR     int  // the plot's side margins
	noSub          bool // no sub-bar: the pane's own header carries its caption
	inPlot         bool // Scope's readings and status are written inside the plot
	focus          bool // the plot takes the whole screen (Layout.Focus)
	tight          bool // a Y-T plot: margins as wide as their numbers, the ruler and the T badges inside
}

// setMargins places the graticule inside the canvas with these margins.
// TRLC-LINKS: REQ-DSO-211
func (g *shellGeo) setMargins(l, r, t, b int) {
	g.marL, g.marR = l, r
	g.gx, g.gy = l, g.cvT+t
	g.gw = g.wsW - r - l
	g.gh = g.cvB - b - g.gy
}

// shellGeoOf lays the frame out on screen m for view v.
// TRLC-LINKS: REQ-DSO-211
func shellGeoOf(m *Metrics, v *wsview.View) shellGeo {
	g := shellGeo{m: m, wsW: m.W - shRailW}
	if v.Sheet != nil || v.Confirm != nil || v.Keys != nil {
		g.wsW = m.W - shKeysW
	}
	g.footT = m.H - shFootH
	g.toolT = g.footT
	g.paneT = shHeadH + shSubH
	if shellBusBare(v) || shellSpecBare(v) { // the pane carries its caption: no sub-bar
		g.paneT, g.noSub = shHeadH, true
	}
	g.paneB = g.paneT + shellPaneH(m, v)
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
		!b.Off && b.Error == "" && !b.Stream && b.Pane.CapCol == wsview.Text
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
// `.ldat`): a header row and the table's rows.
// TRLC-LINKS: REQ-DSO-211
func shellPaneH(m *Metrics, v *wsview.View) int {
	rows := func(n int) int { return 8 + shRowH*(n+1) }
	fit := func(kind, need, least int) int { return rows(paneHold.rows(kind, min(max(need, least), 5))) }
	switch {
	case v.Sheet != nil || v.Confirm != nil || v.WS == wsview.Scope:
		return 0
	case v.Picker != nil:
		return rows(5)
	case v.Eye != nil:
		return rows(5)
	case v.Visual != nil:
		return 0
	case v.Bus != nil:
		if b := v.Bus; !b.Off && b.Error == "" { // as tall as its packets
			return fit(holdBus, len(b.Lines), 2)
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
	n     int // the rows held
	under int // pictures in a row that needed fewer
}

// rows is the rows pane kind takes for a need of n.
// TRLC-LINKS: REQ-DSO-321
func (h *paneHolder) rows(kind, n int) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case kind != h.kind || n >= h.n:
		h.kind, h.n, h.under = kind, n, 0
	default:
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
}

// ShellPlotColumns is how many columns the frame's plot draws on screen m:
// the graticule's width at its widest (a Y-T plot with no axis numbers).
// TRLC-LINKS: REQ-DSO-211
func ShellPlotColumns(m *Metrics) int { return m.W - shRailW - 2*shMarMin }

// shellLayout lays the frame out for one picture: shellGeoOf's bars and
// panes, then what the frame and the settings decide — the focus view, a
// Y-T plot's margins, Scope's readings inside the plot, the navigator only
// while the plot shows less than the record. f is the 8-bit view.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-321
func shellLayout(sm *Metrics, f *sample.Frame, hud HUD) shellGeo {
	ui := &hud.UI
	g := shellGeoOf(sm, ui)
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
		return UIWidth("-80", fAxis) + 8, shMarMin, 9, shRulerH, true
	case 4: // the waterfall: new and old left, its frequencies under it
		return UIWidth("new", fAxis) + 8, shMarMin, 3, shRulerH, true
	case 5: // sound: its plot's texts are inside it
		return shMarMin, shMarMin, 2, 2, true
	}
	return 0, 0, 0, 0, false
}

// renderShell is Render under the instrument frame.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211, REQ-DSO-309
func renderShell(sf Canvas, f *sample.Frame, hud HUD, live bool, persist []Layer) {
	fine := f != nil && (f.Wide() || hasPrecision(f))
	f = view8(f)
	sm := metricsOf(sf)
	ui := &hud.UI
	g := shellLayout(sm, f, hud)
	shellFocusShown.Store(g.focus)
	sf.Fill(cPlot)

	acquiring := hud.Running && f != nil && f.Snapshot.TdivS > 0 && hud.TdivS > 0 &&
		math.Abs(f.Snapshot.TdivS-hud.TdivS) > 1e-9*hud.TdivS
	said := false // the notice is in the frame: no box
	switch {
	case ui.Confirm != nil:
		drawShellFoot(sf, f, hud, g, false)
		drawShellConfirm(sf, f, hud, g)
	case ui.Sheet != nil:
		drawShellFoot(sf, f, hud, g, false)
		said = drawShellSheet(sf, f, hud, g)
	case g.focus:
		pf := f
		if acquiring {
			pf = nil
		}
		drawShellPlot(sf, pf, f, hud, g, fine, live, persist, acquiring)
		drawShellFocus(sf, hud, g)
	default:
		pf := f
		if acquiring {
			pf = nil
		}
		drawShellPlot(sf, pf, f, hud, g, fine, live, persist, acquiring)
		drawShellPane(sf, f, hud, g)
		said = drawShellSub(sf, f, hud, g)
		x, xr := drawShellFoot(sf, f, hud, g, true)
		drawShellTool(sf, hud, g, x, xr)
		if ui.Keys != nil {
			drawShellKeys(sf, ui.Keys, g)
		} else {
			drawShellRail(sf, ui.WS, g)
		}
	}
	if !g.focus {
		drawShellHead(sf, f, hud, g)
	}
	switch {
	case hud.AutosetBusy && !g.focus, said: // the head and the sub-bar say it
	case hud.Notice != "" && ui.HasProgress:
		drawShellNotice(sf, g, hud.Notice, ui.Progress, true)
	case hud.Notice != "":
		drawShellNotice(sf, g, hud.Notice, 0, false)
	}
	if hud.Remote != "" {
		drawShellRemote(sf, g, hud.Remote)
	}
}

// drawShellFocus writes inside the focus view's plot what the bars said:
// the state, each shown channel's scale and the timebase, and the key that
// brings the frame back.
// TRLC-LINKS: REQ-DSO-321, REQ-DSO-304
func drawShellFocus(sf Canvas, hud HUD, g shellGeo) {
	const y0, h = 3, 17
	y := textY(fSansB, y0, h)
	text, c, square := shellState(hud)
	var buf [48]byte
	for pass := range 2 { // measure, then draw on a ground of that width
		draw := pass == 1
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
			b = appendQ(b, ch0.VdivV*max(ch0.Probe, 1), "V/div", 3, true)
			put(bstr(b), chanColor(ch), fSansB)
		}
		if hud.TdivS > 0 {
			x += 12
			put(bstr(appendQ(buf[:0], hud.TdivS/float64(max(hud.Zoom, 1)), "s/div", 3, true)), cFg, fSansB)
		}
		if !draw {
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
		fillRect(sf, x+(hud.BusyPhase&3)*(w/4), y0+h/2, w/4, 2, cTrig)
	default:
		var buf [8]byte
		UITextRight(sf, x+w-4, textY(fSansB, y0, h), bstr(appendPct(buf[:0], hud.BusyPct)), cTrig, fSansB)
	}
}

// ---- the head ----

// shellState is the head's acquisition state: its text, colour and whether
// the marker is the stopped square. Waiting stays apart from triggered and
// a stopped record never reads as live (implementation.md, State rules).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211, REQ-DSO-304, REQ-DSO-315
func shellState(hud HUD) (text string, c Color, square bool) {
	switch {
	case hud.AutosetBusy:
		return "Autoset · searching", cPending, false
	case !hud.Running && hud.UI.Single:
		return "Stopped · single", cStopped, true
	case !hud.Running:
		return "Stopped", cStopped, true
	case hud.Single:
		return "Single · waiting", cPending, false
	case hud.Roll:
		return "Running · roll", cRun, false
	case hud.Waiting:
		return "Running · waiting", cPending, false
	case hud.Trigd:
		return "Running · triggered", cRun, false
	case hud.Norm:
		return "Running · waiting", cPending, false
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
				return strings.ToUpper(tabTitle(t.Name))
			}
		}
	}
	if ui.Confirm != nil && ui.Confirm.WSName != "" {
		return ui.Confirm.WSName
	}
	return wsview.Names[clampI(int(ui.WS), 0, wsview.Count-1)]
}

// drawShellHead draws the head: name, state, then right-aligned the
// trigger, timebase, sample rate and frame.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211, REQ-DSO-304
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
	UIText(sf, x+12, y, text, c, fSansB)
	drawShellSlot(sf, hud, g.m)

	var buf [48]byte
	xr := W - 9
	if hz := headRate(hud); hz > 0 {
		b, n := buf[:0], headSampled(hud)
		if n > 1 {
			b = append(appendInt(b, n), "× "...)
		}
		b = appendQ(b, hz, "S/s", 4, true) // "1 GS/s", "1.024 MS/s"
		xr = UITextRight(sf, xr, y, bstr(b), cFg, fMonoB) - 9
		xr = headDivider(sf, xr) - 9
	}
	if hud.TdivS > 0 {
		b := appendQ(buf[:0], hud.TdivS, "s/div", 3, true)
		xr = UITextRight(sf, xr, y, bstr(b), cFg, fMonoB) - 9
		xr = headDivider(sf, xr) - 9
	}
	// the trigger: source, slope and level, or the qualified trigger's tag
	if tag := trigTag(hud); tag != "" {
		tag, w := shText(tag), xr-(W-800+shSlotR)-8
		if first, last := strings.IndexByte(tag, ' '), strings.LastIndexByte(tag, ' '); hud.TrigType != 0 && !hud.SerialArmed && last > first && UIWidth(tag, fSansB) > w {
			tag = tag[:first] + tag[last:] // its type and source rather than a cut condition
		}
		UITextRight(sf, xr, y, fitText(tag, w, fSansB), cTrig, fSansB)
		return
	}
	b := appendQ(buf[:0], hud.TrigLvlV, "V", 3, false)
	xr = UITextRight(sf, xr, y, bstr(b), cTrig, fSansB) - 8
	xr -= 9
	drawSlope(sf, xr, cy-4, hud.TrigRising, cTrig)
	xr -= 6
	UITextRight(sf, xr, y, chanLongName(hud.TrigSrc), cTrig, fSansB)
}

// headRate is the record's sample rate a channel, not the share of it the
// display was given; 0 unknown.
// TRLC-LINKS: REQ-DSO-211
func headRate(hud HUD) float64 {
	if hud.RecordHz > 0 || hud.SampleS <= 0 {
		return hud.RecordHz
	}
	return 1 / hud.SampleS
}

// headSampled is how many channels are sampled at that rate: those shown,
// and the hidden one something still reads (RateNote; the foot says what).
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

// headDivider draws a bar's 14 px divider ending at column xr and returns
// its column.
// TRLC-LINKS: REQ-DSO-211
func headDivider(sf Canvas, xr int) int {
	vline(sf, xr, shHeadH/2-7, shHeadH/2+6, cDivider)
	return xr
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
// and coupling (or Off) left, the trigger mode and the depth right; it
// returns the columns between them, where the knobs' jobs go. Under a sheet
// or a review the row is theirs: only its ground is drawn.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211, REQ-DSO-315
func drawShellFoot(sf Canvas, f *sample.Frame, hud HUD, g shellGeo, ws bool) (x, xr int) {
	W, t := g.m.W, g.footT
	if !ws {
		fillRect(sf, 0, t+1, W, shFootH-1, cSub)
		hline(sf, 0, W-1, t, cToolLine)
		return 0, 0
	}
	fillRect(sf, 0, t+1, W, shFootH-1, cHead)
	hline(sf, 0, W-1, t, cFootLine)
	y := textY(fSansB, t+1, shFootH-1)
	cy := t + shFootH/2
	x = 9
	var buf [48]byte
	for ch := range hud.numChans() {
		if ch > 0 {
			divider(sf, x, cy)
			x += 9
		}
		col := chanColor(ch)
		x = UIText(sf, x, y, chanLongName(ch), col, fSansB) + 7
		c := hud.Ch[ch]
		if !hud.shown(ch) {
			x = UIText(sf, x, y, "Off", col, fSansB)
			if hud.RateNote != "" && hud.numChans() == 2 { // off the screen, and sampled still
				x = UIText(sf, x, y, " · ", cDim, fSans)
				x = UIText(sf, x, y, hud.RateNote, cDim, fSans)
			}
			x += 9
			continue
		}
		probe := max(c.Probe, 1)
		b := appendQ(buf[:0], c.VdivV*probe, "V/div", 3, true)
		b = append(b, " · "...)
		b = append(b, cplName(c.Cpl)...)
		if probe != 1 { // 1× is the plain case: unsaid
			b = append(b, " · "...)
			b = appendNum(b, probe, 0)
			b = append(b, "×"...)
		}
		x = UIText(sf, x, y, bstr(b), col, fSansB) + 9
	}
	xr = W - 9
	depth := 0
	if f != nil {
		depth = f.Depth
		if depth <= 0 {
			depth = f.Len()
		}
	}
	if depth > 0 {
		xr = UITextRight(sf, xr, y, bstr(appendDepth(buf[:0], depth)), cFg, fSans) - 9
		divider(sf, xr, cy)
		xr -= 9
	}
	xr = UITextRight(sf, xr, y, trigModeName(hud), cTrig, fSansB) - 9
	return x, xr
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
var railShort = [wsview.Count]string{"SCP", "BUS", "FFT", "MEA", "CMP"}

// fKeyNames are "F1".."F5".
var fKeyNames = [5]string{"F1", "F2", "F3", "F4", "F5"}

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
				fillRect(sf, x0+1, t, 3, b-t-1, cAccent)
				fg, fg2 = cPickFg, cPickFg
			case selSoft:
				fillRect(sf, x0+3, t+3, shRailW-6, b-t-7, cSelBg)
				roundOff(sf, x0+3, t+3, shRailW-6, b-t-7)
				fg, fg2 = cPickFg, cPickFg
			default:
				fillRect(sf, x0+1, t, shRailW-1, b-t-1, cAccent)
				fg, fg2 = cAccentInk, cAccentInk
			}
		}
		if i < 4 {
			hline(sf, x0+1, g.m.W-1, b-1, cEdge)
		}
		cy := g.m.SoftkeyY[i]
		UITextMid(sf, x0+shRailW/2+1, cy-16, fKeyNames[i], fg, fSansB)
		UITextMid(sf, x0+shRailW/2+1, cy, railShort[i], fg2, fAxis)
	}
}

// ---- the sub-bar and the tool row ----

// drawShellSub draws the sub-bar: in Scope each channel's two key readings
// (Off when it is hidden), a status in the middle and the span right; in
// the other workspaces the pane's title, caption and range. A notice takes
// the middle for its time; it reports whether it was drawn there (a long
// one, or one with a progress bar, needs the box over the plot).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211, REQ-DSO-311
func drawShellSub(sf Canvas, f *sample.Frame, hud HUD, g shellGeo) bool {
	if g.inPlot {
		return drawShellInPlot(sf, f, hud, g)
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
		x = UILabel(sf, 9, y, shellPaneTitle(ui, pn), cTitle, fSansB) + 12
	} else {
		x = drawSubReadings(sf, f, hud, 9, y, cy, false)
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
	if hud.Notice != "" && !ui.HasProgress && !hud.AutosetBusy {
		notice = shText(hud.Notice)
	}
	switch {
	case notice != "" && UIWidth(notice, fSansB) <= xr-x:
		mid(notice, cAccent)
		return true
	case note != "" && xr-x > 40:
		mid(note, cTrig)
	case scope && !hud.Running && ui.Single && f != nil && f.Seq > 0 && xr-x > 40:
		b := appendInt(append(buf[:0], "Single captured · frame "...), int(f.Seq%1_000_000)) //nolint:gosec // a display count
		mid(bstr(b), cAccent)
	case !scope && pn.Caption != "":
		c := cAccent
		if pn.CapCol != wsview.Text {
			c = colorOf(pn.CapCol)
		}
		mid(shText(pn.Caption), c)
	case hud.CurOn && ui.Meas == nil && hud.ViewMode == 0: // Measure's pane reads the cursors out
		mid(bstr(cursorReadout(buf[:0], hud, g.m)), cFg)
	}
	return false
}

// drawShellInPlot writes Scope's sub-bar inside the plot, in one row over
// the ruler: the channels' readings left, the zoomed span right, and a
// status, notice or the cursors' readout between them. It reports whether a
// notice was written.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-311, REQ-DSO-321
func drawShellInPlot(sf Canvas, f *sample.Frame, hud HUD, g shellGeo) bool {
	// one row over the ruler, clear of the badges at the plot's two ends
	const h, end = shStatusH - 1, 24
	y0 := g.gy + shellPlotLast(hud, g) - 14 - shStatusH // over the ruler, which is over the decoded bytes
	y := textY(fSansB, y0, h)
	xl := g.gx + end
	ui := &hud.UI
	if ui.WS == wsview.Scope {
		fillRect(sf, xl-3, y0, subReadingsW(hud, true)+4, h, cPlot)
		xl = drawSubReadings(sf, f, hud, xl, y, y0+h/2, true) + 8
	}
	xr := g.gx + g.gw - end
	var buf [96]byte
	if s := bstr(appendSpan(buf[:0], hud)); hud.Zoom > 1 && UIWidth(s, fSans)+14 <= xr-xl {
		w := UIWidth(s, fSans)
		fillRect(sf, xr-w-3, y0, w+6, h, cPlot)
		UITextRight(sf, xr, textY(fSans, y0, h), s, cFg, fSans)
		xr -= w + 14
	}
	right := func(msg string, c Color) bool { // right of the readings
		if xr-xl < 60 {
			return false
		}
		msg = fitText(msg, xr-xl, fSansB)
		w := UIWidth(msg, fSansB)
		fillRect(sf, xr-w-4, y0, w+8, h, cPlot)
		UITextRight(sf, xr, y, msg, c, fSansB)
		return true
	}
	note := shellStatusNote(hud)
	pn := shellPaneOf(ui)
	switch {
	case hud.Notice != "" && !ui.HasProgress && !hud.AutosetBusy && UIWidth(shText(hud.Notice), fSansB) <= xr-xl:
		return right(shText(hud.Notice), cAccent)
	case note != "":
		right(note, cTrig)
	case ui.WS != wsview.Scope && pn != nil && pn.Caption != "" && pn.CapCol != wsview.Text: // a pane's warning
		right(shText(pn.Caption), colorOf(pn.CapCol))
	case ui.WS != wsview.Scope: // the pane reads the rest out
	case !hud.Running && ui.Single && f != nil && f.Seq > 0:
		b := appendInt(append(buf[:0], "Single captured · frame "...), int(f.Seq%1_000_000)) //nolint:gosec // a display count
		right(bstr(b), cAccent)
	case hud.CurOn && hud.ViewMode == 0:
		right(bstr(cursorReadout(buf[:0], hud, g.m)), cFg)
	}
	return false
}

// shellPlotLast is the last row of the plot's traces: the graticule's, or
// the row over the decode strip while a bus is decoded under the plot.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-214
func shellPlotLast(hud HUD, g shellGeo) int {
	p := plotOf(winMetrics(g.m, g.gw, g.gh), wsview.Layout{})
	if !hud.UI.Layout.HideTraces && decodeStrip(hud) {
		p = p.aboveStrip()
	}
	return p.last()
}

// subReadingsW is the width drawSubReadings takes.
// TRLC-LINKS: REQ-DSO-311
func subReadingsW(hud HUD, shownOnly bool) int {
	w := 0
	for ch := range hud.numChans() {
		if shownOnly && !hud.shown(ch) {
			continue
		}
		if w > 0 {
			w += 9
		}
		w += UIWidth(chanLongName(ch), fSansB) + 8 + UIWidth("888 mVpp", fSansB) + 8 + UIWidth("888 MHz", fSansB) + 8
	}
	return w
}

// drawSubReadings draws Scope's readings: each channel's Vpp and frequency,
// or Off; it returns the first free column.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-311
func drawSubReadings(sf Canvas, f *sample.Frame, hud HUD, x0, y, cy int, shownOnly bool) int {
	var buf [48]byte
	x := x0
	// fixed cells: a reading that changes width moves nothing beside it
	vw, fw := UIWidth("888 mVpp", fSansB), UIWidth("888 MHz", fSansB)
	for ch := range hud.numChans() {
		if shownOnly && !hud.shown(ch) {
			continue
		}
		if x > x0 {
			divider(sf, x, cy)
			x += 9
		}
		col := chanColor(ch)
		x = UIText(sf, x, y, chanLongName(ch), col, fSansB) + 8
		if !hud.shown(ch) {
			UIText(sf, x, y, "Off", col, fSansB)
			x += vw + 8 + fw + 8
			continue
		}
		var m *measure.Result
		if f != nil && f.Len() > 0 {
			m = chanMeasure(f, hud, ch)
		}
		vpp, hz := "— Vpp", "— Hz"
		b := buf[:0]
		if m != nil {
			b = appendQ(b, m.Vpp, "Vpp", 3, false)
			n := len(b)
			vpp = bstr(b[:n])
			if m.HasTiming {
				b = appendQ(b, m.Freq, "Hz", 3, false)
				hz = bstr(b[n:])
			}
		}
		UIText(sf, x, y, vpp, col, fSansB)
		x += vw + 8
		UIText(sf, x, y, hz, col, fSansB)
		x += fw + 8
	}
	return x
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

// appendSpan appends the visible time span and zoom: "5 ms · 1×".
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-310
func appendSpan(b []byte, hud HUD) []byte {
	z := max(hud.Zoom, 1)
	b = appendQ(b, hud.TdivS*10/float64(z), "s", 3, true)
	if z == 1 && hud.ViewMode == 1 {
		return b
	}
	b = append(b, " · "...)
	b = appendInt(b, z)
	return append(b, "×"...)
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

// pickerPane is the byte picker's sub-bar and knob jobs.
var pickerPane = wsview.Pane{
	Right: "Menu · back",
	Tool:  []wsview.Seg{{Key: "Adjust", Job: "First byte"}, {Key: "push", Job: "trigger on it"}, {Key: "Position", Job: "First byte"}},
}

// drawShellTool draws the knobs' jobs in the foot's columns x..xr: Adjust
// and Position, and right the workspace key's next view. Short of room the
// pushes go first, then the next view.
// TRLC-LINKS: REQ-DSO-213, REQ-DSO-309
func drawShellTool(sf Canvas, hud HUD, g shellGeo, x, xr int) {
	pn := shellPaneOf(&hud.UI)
	if pn == nil || xr-x < 60 {
		return
	}
	t := g.footT
	y := textY(fSans, t+1, shFootH-1)
	cy := t + shFootH/2
	divider(sf, x, cy)
	divider(sf, xr, cy)
	x, xr = x+9, xr-9
	if pn.Again != "" {
		var buf [64]byte
		again := bstr(againText(buf[:0], pn.Again))
		if aw := UIWidth(again, fSans) + 12; toolSegsW(pn.Tool, false, hud) <= xr-x-aw {
			UITextRight(sf, xr, y, again, cAccent, fSans)
			xr -= aw
		}
	}
	drawToolSegs(sf, x, xr, y, cy, pn.Tool, hud)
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

// drawToolSegs draws the knobs' jobs between x and xr: each knob bold, its
// job after it, a push's job after a dot; pushes are left out first when
// the row is short of room.
// TRLC-LINKS: REQ-DSO-213
func drawToolSegs(sf Canvas, x, xr, y, cy int, segs []wsview.Seg, hud HUD) {
	pushes := true
	if toolSegsW(segs, true, hud) > xr-x {
		pushes = false
	}
	first := true
	for i, s := range segs {
		push := s.Key == "push"
		if push && !pushes {
			continue
		}
		if push {
			if i == 0 {
				continue
			}
			x = UIText(sf, x, y, " · push ", cDim, fSans)
			x = UIText(sf, x, y, shText(s.Job), cToolFg, fSans)
			continue
		}
		var buf [64]byte
		job := toolJob(buf[:0], s, hud)
		if kw := UIWidth(shText(s.Key), fSansB); x+kw > xr || !first && x+19+kw+6+UIWidth(bstr(job), fSans) > xr {
			return // a knob whose job would be cut is left out, but the first
		}
		if !first {
			x += 9
			divider(sf, x, cy)
			x += 10
		}
		first = false
		x = UIText(sf, x, y, shText(s.Key), cToolKey, fSansB) + 6
		x = UIText(sf, x, y, fitText(bstr(job), max(xr-x, 0), fSans), cToolFg, fSans)
	}
}

// toolSegsW is the width drawToolSegs takes.
// TRLC-LINKS: REQ-DSO-213
func toolSegsW(segs []wsview.Seg, pushes bool, hud HUD) int {
	w := 0
	for i, s := range segs {
		var buf [64]byte
		switch {
		case s.Key == "push" && (!pushes || i == 0):
		case s.Key == "push":
			w += UIWidth(" · push ", fSans) + UIWidth(shText(s.Job), fSans)
		default:
			w += 19 + UIWidth(shText(s.Key), fSansB) + 6 + UIWidth(bstr(toolJob(buf[:0], s, hud)), fSans)
		}
	}
	if w >= 19 {
		w -= 19 // the first has no divider before it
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

// ---- notices ----

// drawShellNotice draws a notice over the top of the plot, with a progress
// bar under it when it has one.
// TRLC-LINKS: REQ-DSO-021
func drawShellNotice(sf Canvas, g shellGeo, msg string, done float64, bar bool) {
	maxW := min(g.wsW-80, 560)
	var lines [4]string
	n := wrapPx(shText(msg), maxW-24, fSans, lines[:])
	w := 0
	for _, l := range lines[:n] {
		w = max(w, UIWidth(l, fSans))
	}
	w += 24
	h := 12 + 18*n
	if bar {
		h += 12
		w = max(w, 260)
	}
	x := (g.wsW - w) / 2
	y := shHeadH + shSubH + 10
	if top := g.cvT + 26; g.paneB > g.paneT && top+h < g.cvB { // over the plot, not the pane's table
		y = top
	}
	fillRect(sf, x, y, w, h, cInfoBg)
	strokeRect(sf, x, y, w, h, cInfoEdge)
	fillRect(sf, x, y, 2, h, cTrig)
	for i, l := range lines[:n] {
		UIText(sf, x+14, y+5+18*i, l, cFg, fSans)
	}
	if bar {
		by := y + h - 14
		fillRect(sf, x+14, by, w-28, 6, cPaneBg)
		fillRect(sf, x+14, by, int(float64(w-28)*min(max(done, 0), 1)), 6, cAccent)
	}
}

// drawShellRemote draws a remote change's note at the bottom of the plot.
// TRLC-LINKS: REQ-DSO-021
func drawShellRemote(sf Canvas, g shellGeo, msg string) {
	msg = fitText(shText(msg), g.wsW-60, fSans)
	w := UIWidth(msg, fSans) + 24
	x, y := (g.wsW-w)/2, g.toolT-30
	fillRect(sf, x, y, w, 22, cInfoBg)
	strokeRect(sf, x, y, w, 22, cInfoEdge)
	UIText(sf, x+12, textY(fSans, y, 22), msg, cInfoFg, fSans)
}

// wrapPx wraps s into lines no wider than w in face f, at most len(out);
// it returns how many.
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
			if s[i] == ' ' && UIWidth(s[:i], f) <= w {
				cut = i
				break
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
		return "Spectrogram"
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

// The head's status slot: the loading indicator while a frame is read or
// processed, else the device's address, right-aligned between the state
// and the trigger readout. shellSlotShown records that the last picture
// was the frame's, so RedrawStatusSlot (given only the busy state) turns
// the indicator in the frame's head.
const shSlotL, shSlotR = 240, 440

var shellSlotShown atomic.Bool

// shellFocusShown records that it was the focus view's, which has no head.
var shellFocusShown atomic.Bool

// shSlotMid splits the slot: the loading percentage left of it, the page's
// address right, each in its own cell so neither hides the other.
const shSlotMid = 286

// drawShellSlot draws the head's status slot: the page's address, and
// while a frame is read a progress bar under it with the percentage beside
// it (a bar that travels when the progress is not known).
// TRLC-LINKS: REQ-DSO-168
func drawShellSlot(sf Canvas, hud HUD, m *Metrics) {
	r := m.W - (800 - shSlotR)
	if u := hud.URL; u != "" {
		if UIWidth(u, fSans) > r-shSlotMid-2 { // the address whole rather than its scheme
			u = strings.TrimPrefix(u, "http://")
		}
		UITextRight(sf, r, textY(fSans, 0, shHeadH-1), fitText(u, r-shSlotMid-2, fSans), cDim, fSans)
	}
	if hud.Busy == "" {
		return
	}
	const y, h = shHeadH - 4, 2
	x0, w := shSlotMid+2, r-shSlotMid-2
	fillRect(sf, x0, y, w, h, cDivider)
	if hud.BusyPct < 0 {
		seg := w / 4
		fillRect(sf, x0+(hud.BusyPhase&3)*seg, y, seg, h, cTrig)
		return
	}
	fillRect(sf, x0, y, int(math.Round(min(hud.BusyPct, 100)/100*float64(w))), h, cTrig)
	var buf [8]byte
	UITextRight(sf, shSlotMid-6, textY(fSansB, 0, shHeadH-1), bstr(appendPct(buf[:0], hud.BusyPct)), cTrig, fSansB)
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
	m := metricsOf(sf)
	r := m.W - (800 - shSlotR)
	fillRect(sf, shSlotL, 0, r-shSlotL+1, shHeadH-1, cHead)
	drawShellSlot(sf, hud, m)
}
