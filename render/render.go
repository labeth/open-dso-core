// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"sync"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/streamwire"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// Colour palette (spec 07 §8). The col* variables in palette.go are tokens
// of open-dso-core/design's shared palette, the single source of truth for the
// web UI too, so the two surfaces cannot diverge (they did: the trigger colour
// was red on web but green here). Edit open-dso-core/design/tokens.json and run
// `go generate ./design` there.

// HUD is the UI-state snapshot the overlay renders alongside the frozen
// frame (spec 07 §6). It carries no capture state.
// TRLC-LINKS: REQ-DSO-021
type HUD struct {
	// Ch are the channels' settings, C1 first; NumChans of them exist (0 or
	// 1: C1 alone).
	Ch       [MaxChans]Channel
	NumChans int
	// Ladder is a channel's V/div steps behind its probe (nil: none known): a
	// record states the step it was taken at, and some are zooms of another
	// (HUD.taken).
	Ladder     func(ch int) []hal.Step
	TdivS      float64
	TrigSrc    int
	TrigRising bool
	TrigLvlDiv float64
	TrigLvlV   float64 // trigger level at the probe tip, volts
	// The trigger the FPGA decides when it is no plain edge: its type
	// (engine Stats.TrigType), the qualifier's figures, a serial match armed
	// (its units as text) and a zone trigger; the readout names it.
	TrigType      int
	TrigQual      TrigQual
	SerialArmed   bool
	SerialMatch   string
	ZoneTrig      bool
	Waiting       bool            // a trigger the FPGA decides armed, running, nothing published lately
	WaitS         float64         // seconds since the last frame came (running)
	CaptureFault  bool            // it runs, but no captures come: the picture is not live
	StreamOn      bool            // DECODE Auto in Stream mode
	Stream        streamwire.View // its state and counters
	StreamList    bool            // the transcript fills the screen
	StreamPage    streamwire.Page // the transcript lines to show
	Running, Norm bool
	ScaleGen      uint64  // the settings the readouts are of (sample.Frame.Reads)
	RecordS       float64 // the capture in progress fills this long a record (0 unknown)
	Single        bool
	Trigd         bool
	SampleS       float64 // per-sample seconds (frequency readout)
	// RecordHz is the record's sample rate a channel, whatever share of its
	// samples the display was given (0: 1/SampleS); RateNote is what
	// samples the channel that is off and so holds the one shown at the rate
	// of two ("bus trigger"; "" nothing).
	RecordHz    float64
	AcqName     string // what the record went through, beside its rate: "Avg 16 · 150 kHz" ("" nothing)
	RateNote    string
	TrigPosFrac float64 // horizontal trigger position, 0.5 = centre
	// ChanExplicit marks the channels' Show as the user's choice (the panel
	// set them), so all off draws none. Without it, all off means "unset"
	// and every channel is drawn.
	ChanExplicit bool
	ShowMeas     bool // on-device MEASURE readout boxes
	// MeasItems are the chosen readouts, "1:pkpk" (channel and parameter);
	// nil shows every parameter of each shown channel.
	MeasItems []string
	ViewMode  int // 0=Y-T 1=X-Y 2=FFT 3=BODE 4=SPECTROGRAM
	MathMode  int // 0 = off, 1 = A+B, 2 = A-B, 3 = B-A, 4 = A×B
	// MathCh and XYCh are the channels math combines (A, B) and X-Y plots
	// (X, Y); a pair of one channel twice (the zero value) is C1, C2.
	MathCh, XYCh     [2]int
	FFTSrc           int       // the FFT source channel (drawn on top; the SPECTRUM marker's)
	AutosetBusy      bool      // autoset sweep running → show a cancelable banner
	AutosetMsg       string    // banner text while AutosetBusy
	Notice           string    // a short notice (PRINT, workspace tools), "" when none
	Remote           string    // a remote change's one-line note, "" when none
	Match            MatchView // serial trigger match editor (full screen while open)
	Busy             string    // a frame is being read/processed (loading indicator); "" idle
	BusyPct          float64   // its progress 0..100, <0 unknown
	BusyPhase        int       // spinner step, advanced by the caller while busy
	ViewPending      bool      // stopped: the shown frame is about to be replaced at the new view
	Roll             bool      // the live view is rolling (slow timebase, AUTO)
	Zoom             int       // horizontal magnification (1 = none)
	ZoomOff          float64   // zoom-window pan offset (fraction of the record)
	Persist          bool      // display persistence (afterglow)
	DecProto         int       // framecalc's numbers: 0=off,2=UART,3=I2C,4=SPI ... 11=FlexRay, 12=LIN ... 31=Wiegand ... 53=IR multi (1, Auto, is a detection, never decoded)
	DecBaud          int
	DecChA, DecChB   int // channel roles (0=C1,1=C2)
	DecCPOL, DecCPHA bool
	DecLSB           bool                 // SPI least significant bit first
	DecParity        string               // Modbus RTU's framing ("": found by the decoder), a UART's ("": none)
	DecInverted      bool                 // the line rests low (framecalc.HasPolarity)
	DecDataBaud      int                  // the bit rate a CAN FD bus's data runs at (0: found by the decoder)
	DecDelayNs       float64              // SPI's data delay in use after the sampling edge (ns)
	DecFormat        int                  // byte display: 0=hex,1=ascii,2=both
	Ref              [2][MaxChans][]uint8 // saved reference waveforms (REF A/B) per channel, one code per column; nil if unset
	RefVdiv, RefOff  [2][MaxChans]float64 // [slot][channel] analog V/div and offset volts at the save
	RefProbe         [2][MaxChans]float64 // [slot][channel] the probe factor at the save (0: 1)
	RefTdivS         [2]float64           // [slot] the time/div at the save (0: as now)
	RefPosFrac       [2]float64           // [slot] where the trigger sat across the screen then
	RefShow          [2]bool

	// On-screen cursors: two X (time) and two Y (volts), positions as screen
	// fractions. CurType 0=X 1=Y; CurSel 0=A 1=B (the active one is highlighted).
	CurOn   bool
	CurType int
	CurSel  int
	CurX    [2]float64
	CurY    [2]float64

	// URL is the device's control-page address ("http://<ip>", with its port when
	// that is not 80, from the board) shown on the top bar so a taken-over scope tells the user
	// where its web UI lives. Empty (no network) renders nothing.
	URL string
	// Counter is the dedicated hardware frequency-counter readout; empty when absent.
	Counter string

	// UI is the task-workspace UI (ADR-TASK-WORKSPACES): the layout, the
	// rail, the workspace's pane, a settings sheet or the byte
	// picker. The zero View draws no UI over a full-screen plot.
	UI wsview.View

	// Super-res stack-and-crunch overlay (reference-locked). SRActive shows the
	// status HUD; SRFocus 3 (review) replaces the live trace with the stacked mean;
	// SRFocus 1/2 overlay the gate markers (active edge highlighted) for editing.
	SRActive  bool
	SRFocus   int // 0=watch, 1=gate-start, 2=gate-end, 3=review
	SRStatus  string
	SRBits    float64
	SRMean    []float32       // align-channel review trace on the L·K fine grid; -1 = gap (nil unless review)
	SRMean2   []float32       // the OTHER channel's review trace (stacked X-Y / dual FFT); -1 = gap
	SRTaken   [2]sample.Trace // the scales SRMean and SRMean2 were taken with (no words)
	SRAlign   int             // which scope channel SRMean is; SRMean2 is superres.Other(SRAlign)'s
	SRSampleS float64         // the stack's raw per-sample seconds (fine dt = SRSampleS/SRk)
	SRk       int
	SRGateLo  int
	SRGateHi  int
	SRN       int
	SRWinLo   int // the selected span the review renders — the frozen view, unchanged
	SRWinHi   int
	SRPeriod  int // >0: the stack is one period; tile it across the span

	// Zone trigger + mask testing overlay (engine-side capture qualification;
	// parity with the web card). Zones render edge-anchored; the mask renders
	// as its envelope boundary lines when the window geometry matches.
	ZoneMode       int
	Zones          []Zone
	MaskMode       int          // 0 off, 1 test, 2 stop-on-fail
	MaskTaken      sample.Trace // the mask's channel and how its codes were taken (engine.Mask.Taken)
	MaskCut        bool         // part of the mask lies past the range of the captures
	MaskLo, MaskHi []uint8
	MaskWin        int
	MaskPass       int64
	MaskFail       int64
	MaskSkip       int64
	MaskWhy        string // what keeps the mask test from comparing now ("" nothing)
	MaskStopped    bool
	MaskMsg        string // panel build/status line ("" when idle)
	ZoneSkip       int64  // zone-armed publishes that were untestable (env/roll)
	// The mask's timebase and sample interval, to draw it through time over a
	// frame sampled otherwise.
	MaskTdivS, MaskSampleS float64
	// MaskShift is how far right of its place now the trigger stood when the
	// mask was built, a fraction of the screen: the mask goes with the trigger.
	MaskShift float64

	// FRA / Bode plot (bode.go): the accumulated response curve, rendered when
	// ViewMode == 3. Parallel arrays sorted ascending by frequency.
	BodeFreq  []float64
	BodeGain  []float64
	BodePhase []float64
	// BodeRef, BodeDut are the response's reference and DUT channels (0 = C1).
	BodeRef, BodeDut int

	// Spectrogram ("FFT over time", spectrogram.go): the scrolling waterfall
	// image, accumulated by the LCD loop and blitted when ViewMode == 4.
	Spect *Spectrogram
}

// chanPair is a HUD channel pair: p's channels, C1 and C2 when p names
// one channel twice or one the HUD does not have.
// TRLC-LINKS: REQ-DSO-021
func (h HUD) chanPair(p [2]int) (a, b int) {
	n := h.numChans()
	if p[0] == p[1] || p[0] < 0 || p[1] < 0 || p[0] >= n || p[1] >= n {
		return 0, 1
	}
	return p[0], p[1]
}

// MaxChans is the most channels a HUD describes: the family's scopes have
// two or four. The HUD is copied by value through the drawing calls, so it
// stays no larger than they need.
const MaxChans = 4

// Channel is one channel's display settings.
type Channel struct {
	VdivV float64
	// Zoom magnifies the channel's codes about mid-scale: the SDS1000CML+'s
	// 2 and 5 mV detents are ×5/×2 display zooms of the 10 mV analog range
	// (0 means 1).
	Zoom  int
	Probe float64 // probe attenuation (1/10/100); 0 treated as ×1
	Cpl   int     // input coupling (dsp.CoupleDC/CoupleAC/CoupleGND)
	Inv   bool    // display-level trace invert (SCPI Cn:INVS)
	OffV  float64 // applied vertical offset volts (ground markers)
	Show  bool    // display enable
	BW    bool    // the 20 MHz limit is on

	own ownScale // the drawn record's, where it is not this one (HUD.taken)
}

// TrigQual is the pulse and slope qualifiers the trigger readout names
// (levels as fractions of the span, widths and times in ns, conditions
// any/<min/>max/in): the engine's own report, field for field.
type TrigQual struct {
	VideoStd   int     `json:"video_std"`
	VideoLine  int     `json:"video_line"`
	VideoNeg   bool    `json:"video_neg"`
	PulseLvl   float64 `json:"pulse_lvl"`
	PulseMinNs float64 `json:"pulse_min_ns"`
	PulseMaxNs float64 `json:"pulse_max_ns"`
	PulseCond  int     `json:"pulse_cond"`
	SlopeLo    float64 `json:"slope_lo"`
	SlopeHi    float64 `json:"slope_hi"`
	SlopeMinNs float64 `json:"slope_min_ns"`
	SlopeMaxNs float64 `json:"slope_max_ns"`
	SlopeCond  int     `json:"slope_cond"`
}

// Zone is one qualification rectangle the zone overlay draws. Times are
// seconds relative to the trigger edge; levels are volts.
type Zone struct {
	DtLoS, DtHiS float64
	VLo, VHi     float64 // volts at the probe tip
	Avoid        bool    // true: the frame must not enter the zone
	Ch           int     // 0 = C1, 1 = C2
}

// hline draws row y from x0 to x1 inclusive.
// TRLC-LINKS: REQ-DSO-021
func hline(sf Canvas, x0, x1, y int, c Color) {
	if fillSpan(sf, x0, y, x1+1, y+1, c) {
		return
	}
	for x := x0; x <= x1; x++ {
		sf.SetPixel(x, y, c)
	}
}

// drawLine is a Bresenham segment (spec 07 §6.2).
// TRLC-LINKS: REQ-DSO-021
func drawLine(sf Canvas, x0, y0, x1, y1 int, c Color) {
	dx := x1 - x0
	if dx < 0 {
		dx = -dx
	}
	dy := y1 - y0
	if dy < 0 {
		dy = -dy
	}
	sx, sy := 1, 1
	if x0 > x1 {
		sx = -1
	}
	if y0 > y1 {
		sy = -1
	}
	err := dx - dy
	// On screen end to end: write the pixels without the interface call and
	// per-pixel clip (a sparse trace is one segment per column).
	switch m := sf.(type) {
	case *Image565:
		if w, h := uint(m.w), uint(m.h); uint(x0) < w && uint(x1) < w && uint(y0) < h && uint(y1) < h {
			// The loop in line, not linePx: on 32-bit ARM a call passes its
			// arguments on the stack, and a sparse trace is a short segment
			// per column.
			px, p := m.pix, pack565(c)
			step := sy * m.s
			o := y0*m.s + x0
			for {
				px[o] = p
				if x0 == x1 && y0 == y1 {
					return
				}
				e2 := 2 * err
				if e2 > -dy {
					err -= dy
					x0 += sx
					o += sx
				}
				if e2 < dx {
					err += dx
					y0 += sy
					o += step
				}
			}
		}
	case *Image32:
		if w, h := uint(m.w), uint(m.h); uint(x0) < w && uint(x1) < w && uint(y0) < h && uint(y1) < h {
			linePx(m.pix, m.s, x0, y0, x1, y1, m.native(c))
			return
		}
	}
	for {
		sf.SetPixel(x0, y0, c)
		if x0 == x1 && y0 == y1 {
			return
		}
		e2 := 2 * err
		if e2 > -dy {
			err -= dy
			x0 += sx
		}
		if e2 < dx {
			err += dx
			y0 += sy
		}
	}
}

// stepLinePx draws the Bresenham segment from (x-1, y0) to (x, y1) directly
// into a w×h pixel page (rows s apart), pixel-identical to drawLine without
// the Bresenham loop or per-pixel bounds check.
// TRLC-LINKS: REQ-DSO-021
func stepLinePx[P pixel](px []P, s, w, h, x, y0, y1 int, c P) {
	if y1 >= y0 {
		mid := y0 + (y1-y0)>>1
		if x-1 >= 0 && x < w && y0 >= 0 && y1 < h {
			vlinePx(px, s, x-1, y0, mid, c)
			vlinePx(px, s, x, min(mid+1, y1), y1, c)
			return
		}
		vlineClip(px, s, w, h, x-1, y0, mid, c)
		vlineClip(px, s, w, h, x, min(mid+1, y1), y1, c)
		return
	}
	mid := y0 - (y0-y1)>>1
	if x-1 >= 0 && x < w && y1 >= 0 && y0 < h {
		vlinePx(px, s, x-1, mid, y0, c)
		vlinePx(px, s, x, y1, mid-1, c)
		return
	}
	vlineClip(px, s, w, h, x-1, mid, y0, c)
	vlineClip(px, s, w, h, x, y1, mid-1, c)
}

// linePx is drawLine on a page w pixels wide that holds both ends.
// TRLC-LINKS: REQ-DSO-021
func linePx[P pixel](px []P, w, x0, y0, x1, y1 int, c P) {
	dx, dy := absI(x1-x0), absI(y1-y0)
	sx, sy := 1, 1
	if x0 > x1 {
		sx = -1
	}
	if y0 > y1 {
		sy = -1
	}
	err := dx - dy
	step := sy * w
	o := y0*w + x0
	for {
		px[o] = c
		if x0 == x1 && y0 == y1 {
			return
		}
		e2 := 2 * err
		if e2 > -dy {
			err -= dy
			x0 += sx
			o += sx
		}
		if e2 < dx {
			err += dx
			y0 += sy
			o += step
		}
	}
}

// traceID names the record a trace draws: the frame's Seq and the channel's
// role, so a redraw of the same frame reuses what was read off the record
// (its column extremes, its mean). A zero seq never caches.
type traceID struct {
	seq uint64
	ch  int
}

// drawTraceID maps the record window onto plot p: nearest sample when
// interp is false, linear interpolation of REAL samples when true — never
// sinc, never a segment across a skipped column.
// TRLC-LINKS: REQ-DSO-021
func drawTraceID(sf Canvas, p plotArea, id traceID, sig []uint8, win int, xc float64, interp bool, col Color, posFrac float64, zoom ...int) {
	drawTraceHeld(sf, p, id, sig, nil, win, xc, interp, col, posFrac, zoom...)
}

// codeAt is sig's code at record position pos (len(sig) > 0) through the
// display's code table lut, linearly interpolated between the neighbours,
// with pos held to the record.
// TRLC-LINKS: REQ-DSO-021
func codeAt(sig []uint8, lut *[256]uint8, pos float64) float64 {
	n := len(sig)
	if pos < 0 {
		pos = 0
	} else if pos > float64(n-1) {
		pos = float64(n - 1)
	}
	i := int(pos)
	v := float64(lut[sig[i]])
	if i+1 < n {
		frac := pos - float64(i)
		v = v*(1-frac) + float64(lut[sig[i+1]])*frac
	}
	return v
}

// codeView is how a channel's raw codes are shown: coupled (AC moves them by
// shift), then inverted. Both map a code to a code, in order or in reverse,
// so they are applied to a table of the 256 codes and to a column's
// extremes, not to a copy of the record.
type codeView struct {
	cpl, shift int
	inv        bool
}

// table is the shown code of each raw code.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-096
func (v codeView) table() (lut [256]uint8) {
	for i := range lut {
		c := i
		switch v.cpl {
		case dsp.CoupleAC:
			c = min(max(i+v.shift, 0), 255)
		case dsp.CoupleGND:
			c = sample.Mid8
		}
		if v.inv {
			c = 255 - c
		}
		lut[i] = uint8(c)
	}
	return lut
}

// viewRows is codeRows for raw codes shown as v, worked out in buf unless
// they are shown as they are.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-096
func (p plotArea) viewRows(z lens, v codeView, buf *[256]int16) *[256]int16 {
	base := p.codeRows(z)
	if v.cpl == dsp.CoupleDC && !v.inv {
		return base
	}
	lut := v.table()
	for i := range buf {
		buf[i] = base[lut[i]]
	}
	return buf
}

// drawTraceHeld is drawTraceID with held marking samples (len(sig), or nil)
// that no capture covered: nothing is drawn there, and no line leads across.
// TRLC-LINKS: REQ-DSO-021
func drawTraceHeld(sf Canvas, p plotArea, id traceID, sig []uint8, held []bool, win int, xc float64, interp bool, col Color, posFrac float64, zoom ...int) {
	z := 1
	if len(zoom) > 0 && zoom[0] > 1 {
		z = zoom[0]
	}
	drawTraceXform(sf, p, id, sig, nil, held, win, xc, interp, col, posFrac, lens{z: float64(z)}, dsp.CoupleDC, false)
}

// drawTraceXform is drawTraceHeld for raw codes shown under coupling cpl and
// inverted when inv; AC removes the mean of dcSrc (nil: raw's own).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-096
func drawTraceXform(sf Canvas, p plotArea, id traceID, raw, dcSrc []uint8, held []bool, win int, xc float64, interp bool, col Color, posFrac float64, z lens, cpl int, inv bool) {
	if len(held) != len(raw) {
		held = nil
	}
	n := len(raw)
	if n == 0 {
		return
	}
	if !(posFrac >= 0 && posFrac <= 1) {
		posFrac = 0.5
	}
	view := codeView{cpl: cpl, inv: inv}
	if cpl == dsp.CoupleAC {
		if dcSrc == nil {
			dcSrc = raw
		}
		view.shift = dcShifts.of(id, dcSrc, dsp.DCShift)
	}
	// Anchor at posFrac; do NOT clamp `left`: the anchor stays exactly there even
	// when the record has no mid crossing, and off the record nothing is drawn,
	// as on the page.
	left := xc - float64(win)*posFrac
	if !interp && float64(win) > 1.5*float64(p.w) {
		drawDenseView(sf, p, id, raw, held, left, win, col, z, view)
		return
	}
	sc := getSpanScratch()
	defer spanScratchPool.Put(sc)
	w := min(p.w, MaxW)
	ys := sc.top[:w]
	fWin, fW := float64(win), float64(p.w)
	if interp {
		lut := view.table()
		for x := range ys {
			pos := left + float64(x)*fWin/fW
			ys[x] = int16(p.sy(z.of(codeAt(raw, &lut, pos)))) //nolint:gosec // a plot row
		}
	} else {
		var buf [256]int16
		rows := p.viewRows(z, view, &buf)
		for x := range ys {
			pos := left + float64(x)*fWin/fW
			i := int(pos)
			if pos < 0 {
				i = 0
			} else if i > n-1 {
				i = n - 1
			}
			ys[x] = rows[raw[i]]
		}
	}
	drawSteps(sf, ys, heldColumns(sc, held, n, left, fWin, fW, w), col, p.thick)
}

// heldColumns marks in sc.bot the columns (1) whose sample is held, or that lie
// off the record's n samples; nil for none.
// TRLC-LINKS: REQ-DSO-021
func heldColumns(sc *spanScratch, held []bool, n int, left, fWin, fW float64, w int) []int16 {
	if held == nil && !offRecord(left, fWin, n) {
		return nil
	}
	at := sc.bot[:w]
	for x := range at {
		pos := left + float64(x)*fWin/fW
		at[x] = 0
		if pos <= -1 || pos >= float64(n) || held != nil && held[max(int(pos), 0)] {
			at[x] = 1
		}
	}
	return at
}

// offRecord reports a window of win samples from left on that shows more than
// a sample past an end of a record of n.
// TRLC-LINKS: REQ-DSO-021
func offRecord(left, win float64, n int) bool { return left <= -1 || left+win >= float64(n+1) }

// drawSteps joins the columns' rows ys, one segment a column; a column marked
// in held (nil: none) stays empty, and no segment leads to or from it. thick
// adds a second stroke a row lower, a column right when steep.
// TRLC-LINKS: REQ-DSO-021
func drawSteps(sf Canvas, ys, held []int16, col Color, thick bool) {
	switch m := sf.(type) {
	case *Image565:
		stepsPx(m.pix, m.s, m.w, m.h, ys, held, pack565(col), thick)
		return
	case *Image32:
		stepsPx(m.pix, m.s, m.w, m.h, ys, held, m.native(col), thick)
		return
	}
	for x, v := range ys {
		y, c := int(v), col
		if held != nil && held[x] != 0 {
			continue
		}
		if x == 0 || held != nil && held[x-1] != 0 {
			sf.SetPixel(x, y, c)
			continue
		}
		prevY := int(ys[x-1])
		drawLine(sf, x-1, prevY, x, y, c)
		if thick {
			if dy := y - prevY; dy > 1 || dy < -1 {
				drawLine(sf, x, prevY, x+1, y, c)
			} else {
				drawLine(sf, x-1, prevY+1, x, y+1, c)
			}
		}
	}
}

// stepsPx is drawSteps on a w×h page of pixels px whose rows lie s apart.
// TRLC-LINKS: REQ-DSO-021
func stepsPx[P pixel](px []P, s, w, h int, ys, held []int16, c P, thick bool) {
	prevY := 0
	for x, v := range ys {
		y := int(v)
		if held != nil && held[x] != 0 {
			continue
		}
		switch dy := y - prevY; {
		case x == 0 || held != nil && held[x-1] != 0:
			if x < w && y >= 0 && y < h {
				px[y*s+x] = c
			}
		case !thick:
			stepLinePx(px, s, w, h, x, prevY, y, c)
		case dy > 1 || dy < -1:
			stepLinePx(px, s, w, h, x, prevY, y, c)
			stepLinePx(px, s, w, h, x+1, prevY, y, c)
		default:
			stepLinePx(px, s, w, h, x, prevY, y, c)
			stepLinePx(px, s, w, h, x, prevY+1, y+1, c)
		}
		prevY = y
	}
}

// acquiringLines is what the screen says while no frame of the timebase
// on screen has come: a record filling, or, with a trigger armed that the
// FPGA decides and nothing come for a while, the trigger it waits for and
// how long, and after a few seconds what to try. A capture of a slow
// timebase takes its record's time; one that waits for a trigger takes as
// long as the signal does to hold it, and a screen that only said
// ACQUIRING did not tell the two apart.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-206
func acquiringLines(hud HUD) []string {
	if !hud.Waiting {
		msg := "ACQUIRING"
		if hud.RecordS >= 1 {
			msg += "  " + fmtTdiv(hud.RecordS) + " record"
		}
		return []string{msg}
	}
	what := fmt.Sprintf("C%d %s %s edge", hud.TrigSrc+1, map[bool]string{true: "rising", false: "falling"}[hud.TrigRising], fmtVolt(hud.TrigLvlV))
	hint := "No edge crosses the level: set it inside the signal (Trig Menu) or press AUTO."
	switch {
	case hud.SerialArmed:
		m := hud.SerialMatch
		if m == "" {
			m = "any unit"
		}
		what = "serial match " + m
		hint = "No match in the signal at this timebase yet: press AUTO to find the bus again."
	case hud.ZoneTrig:
		what = "zones on C" + strconv.Itoa(hud.TrigSrc+1)
		hint = "No edge passes every zone: check the zones (COMPARE) or the level."
	case hud.TrigType != 0:
		what = trigTag(hud)
		hint = "Nothing in the signal meets the condition: check it in the Trig Menu."
	}
	lines := []string{"WAITING FOR TRIGGER", fmt.Sprintf("the FPGA's %s, %.0f s", what, hud.WaitS)}
	if hud.WaitS >= waitHintS {
		lines = append(lines, hint)
	}
	return lines
}

// waitHintS is how long a trigger waits before the screen suggests what to
// try.
const waitHintS = 5

// drawDenseView draws a record, its raw codes shown as v, that has more
// samples than columns as each column's min..max, joined to its neighbour.
// One point per column drops everything between: a stopped 1 M-sample record
// at 100 us/div would show one sample in 1250, so a captured glitch would not
// be drawn. Columns beyond the record are left empty, as drawTrace does.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-096
func drawDenseView(sf Canvas, p plotArea, id traceID, sig []uint8, held []bool, left float64, win int, col Color, z lens, v codeView) {
	cols := getDenseCols()
	defer denseColsPool.Put(cols)
	denseColumns(cols, id, sig, left, win, p.w)
	var buf [256]int16
	drawDenseCols(sf, p, cols, p.viewRows(z, v, &buf), v.inv, held, len(sig), left, win, col)
}

// drawDenseCols draws columns' extremes at their codes' rows, each column
// joined to the last value of the one before; one of held samples alone, or off
// the record's n samples, is left empty. inv: rows descend with the
// code, not ascend, so a column's largest code is its lowest row.
// TRLC-LINKS: REQ-DSO-021
func drawDenseCols(sf Canvas, p plotArea, cols *denseCols[uint8], rows *[256]int16, inv bool, held []bool, n int, left float64, win int, col Color) {
	sc := getSpanScratch()
	defer spanScratchPool.Put(sc)
	w := min(p.w, MaxW)
	top, bot := sc.top[:w], sc.bot[:w]
	last := int16(p.m.H - 1) //nolint:gosec // a screen height fits int16
	mn, mx, end := cols.mn[:w], cols.mx[:w], cols.last[:w]
	if inv {
		mn, mx = mx, mn
	}
	prevY := rows[mx[0]] // the first column joins nothing: a row of its own
	gap, gaps := false, held != nil || offRecord(left, float64(win), n)
	for x := range w {
		if gaps {
			if columnHeld(held, n, left, win, p.w, x) {
				gap = true
				top[x], bot[x] = 1, 0 // empty
				continue
			}
			if gap { // nor does the first after a gap
				prevY, gap = rows[mx[x]], false
			}
		}
		yTop, yBot := min(rows[mx[x]], prevY), max(rows[mn[x]], prevY)
		top[x], bot[x] = max(yTop, 0), min(yBot, last)
		prevY = rows[end[x]]
	}
	if p.thick {
		widenEdges(top[:w], bot[:w])
	}
	if p.thick { // a row lower: flat runs read two pixels; edges stay one column, so dense bursts keep their gaps
		for x := range w {
			if top[x] <= bot[x] {
				bot[x] = min(bot[x]+1, last)
			}
		}
	}
	fillSpans(sf, top, bot, col)
}

// widenEdges makes a lone steep edge two columns wide, as wide as the flat
// runs are high; an edge followed by another within two columns stays one,
// so dense bursts keep their gaps.
// TRLC-LINKS: REQ-DSO-021
func widenEdges(top, bot []int16) {
	const steep, flat = 6, 1
	for x := 0; x+2 < len(top) && x+2 < len(bot); x++ {
		if bot[x+1] < top[x+1] {
			continue // a gap: it stays empty
		}
		if bot[x]-top[x] >= steep && bot[x+1]-top[x+1] <= flat && bot[x+2]-top[x+2] <= flat {
			x++
			top[x], bot[x] = min(top[x], top[x-1]), max(bot[x], bot[x-1])
		}
	}
}

// spanScratch is a plot's per-column spans, and a row of RGB565: MaxW columns each,
// too big to clear on the stack for every trace a frame. Every column a
// caller uses it writes first.
type spanScratch struct {
	top, bot [MaxW]int16
	n16      [MaxW]uint16
}

var spanScratchPool = sync.Pool{New: func() any { return new(spanScratch) }}

// getSpanScratch takes a scratch from the pool, which only ever holds
// *spanScratch.
// TRLC-LINKS: REQ-DSO-021
func getSpanScratch() *spanScratch {
	if sc, ok := spanScratchPool.Get().(*spanScratch); ok {
		return sc
	}
	return new(spanScratch)
}

// spanBlock is how many columns fillSpans fills as one block.
const spanBlock = 128

// fillSpans draws column x from row top[x] to bot[x] in colour col, nothing
// where bot[x] is above top[x]. A fast signal's columns all span most of the
// trace: written down each column a pixel lies a row (1600 bytes) from the
// last, and the cache misses cost an LCD frame 14 ms on the scope. The rows all
// of a block's columns cover are copied a row at a time instead (3 ms), the
// ragged ends drawn a column at a time.
// TRLC-LINKS: REQ-DSO-021
func fillSpans(sf Canvas, top, bot []int16, col Color) { fillSpansFrom(sf, 0, top, bot, col) }

// fillSpansFrom is fillSpans for the columns from x0 (not negative) on.
// TRLC-LINKS: REQ-DSO-021
func fillSpansFrom(sf Canvas, x0 int, top, bot []int16, col Color) {
	switch m := sf.(type) {
	case *Image565:
		if x0 < m.w {
			fillSpansPx(m.pix[x0:], m.s, m.w-x0, m.h, top, bot, pack565(col))
		}
	case *Image32:
		if x0 < m.w {
			fillSpansPx(m.pix[x0:], m.s, m.w-x0, m.h, top, bot, m.native(col))
		}
	default:
		for x := range top {
			vline(sf, x0+x, int(top[x]), int(bot[x]), col)
		}
	}
}

// fillSpansPx is fillSpans on a w×h page of pixels px.
// TRLC-LINKS: REQ-DSO-021
func fillSpansPx[P pixel](px []P, s, w, h int, top, bot []int16, c P) {
	vl := func(x, y0, y1 int) {
		if x < w {
			vlinePx(px, s, x, max(y0, 0), min(y1, h-1), c)
		}
	}
	var line [spanBlock]P
	lined := false
	for x0 := 0; x0 < len(top); x0 += spanBlock {
		x1 := min(x0+spanBlock, len(top))
		cTop, cBot := int16(0), int16(h-1) //nolint:gosec // a screen height fits int16
		for x := x0; x < x1; x++ {
			cTop, cBot = max(cTop, top[x]), min(cBot, bot[x])
		}
		if cBot-cTop < 8 {
			if denseBlock(px, s, w, h, top[x0:x1], bot[x0:x1], c, x0) {
				continue
			}
			for x := x0; x < x1; x++ {
				vl(x, int(top[x]), int(bot[x]))
			}
			continue
		}
		if !lined {
			for i := range line {
				line[i] = c
			}
			lined = true
		}
		for r := int(cTop); r <= int(cBot); r++ {
			copy(px[r*s+x0:r*s+x1], line[:x1-x0])
		}
		for x := x0; x < x1; x++ {
			vl(x, int(top[x]), int(cTop)-1)
			vl(x, int(cBot)+1, int(bot[x]))
		}
	}
}

// denseBlock fills a block of columns starting at x0 a row at a time when
// they cover most of the rows between their extremes (a fast signal's ragged
// columns), and reports whether it did: a row costs a compare a column but
// its stores are sequential, where a column's each wait on a cache line.
// TRLC-LINKS: REQ-DSO-021
func denseBlock[P pixel](px []P, s, w, h int, top, bot []int16, c P, x0 int) bool {
	nb := len(top)
	if nb > spanBlock || x0+nb > w {
		return false
	}
	var t0, ht [spanBlock]int32
	rTop, rBot, cover := int32(h), int32(-1), 0 //nolint:gosec // a screen height fits int32
	for i := range nb {
		a, b := max(int32(top[i]), 0), min(int32(bot[i]), int32(h-1)) //nolint:gosec // a screen height fits int32
		if a > b {                                                    // empty: a first row no row reaches
			t0[i], ht[i] = 1<<20, 0
			continue
		}
		t0[i], ht[i] = a, b-a
		rTop, rBot = min(rTop, a), max(rBot, b)
		cover += int(b - a + 1)
	}
	if rBot < rTop || 2*cover < int(rBot-rTop+1)*nb {
		return false
	}
	for r := rTop; r <= rBot; r++ {
		spanRow(px[int(r)*s+x0:int(r)*s+x0+nb], t0[:nb], ht[:nb], c, r)
	}
	return true
}

// spanRow writes row r's pixels of the columns covering it. Out of line so
// the tables are registers, not reloaded from the caller's frame.
// TRLC-LINKS: REQ-DSO-021
//
//go:noinline
func spanRow[P pixel](row []P, t0, ht []int32, c P, r int32) {
	t0, ht = t0[:len(row)], ht[:len(row)]
	for i := range row {
		if uint32(r-t0[i]) <= uint32(ht[i]) { //nolint:gosec // unsigned: 0 <= r-t0 <= ht in one compare
			row[i] = c
		}
	}
}

// floorInt is int(math.Floor(v)) for the sample positions of a plot column:
// math.Floor is a software routine on this ARM and these run per column per
// frame. Out of int32 range, or NaN, it defers to math.Floor.
// TRLC-LINKS: REQ-DSO-021
func floorInt(v float64) int {
	if !(v > -1<<31 && v < 1<<31) {
		return int(math.Floor(v))
	}
	i := int(v)
	if float64(i) > v {
		i--
	}
	return i
}

// columnHeld reports whether every sample of plot column x is held (held nil:
// none is), or the column lies off the record's n samples.
// TRLC-LINKS: REQ-DSO-021
func columnHeld(held []bool, n int, left float64, win, w, x int) bool {
	a := floorInt(left + float64(x)*float64(win)/float64(w))
	b := max(floorInt(left+float64(x+1)*float64(win)/float64(w)), a+1)
	if a >= n || b <= 0 {
		return true
	}
	if held == nil {
		return false
	}
	for _, h := range held[max(a, 0):min(b, n)] {
		if !h {
			return false
		}
	}
	return true
}

// drawEnvelopeAt is drawEnvelope at another time/div than the envelope's own,
// whose columns are its screen s: each plot column has the extremes of those it
// covers, one beyond them nothing.
// TRLC-LINKS: REQ-DSO-021
func drawEnvelopeAt(sf Canvas, p plotArea, mn, mx []uint8, s framecalc.Screen, col Color, z lens) {
	n, w := min(s.Valid, len(mn), len(mx)), min(p.w, MaxW)
	if n <= 0 || w <= 0 {
		return
	}
	sc := getSpanScratch()
	defer spanScratchPool.Put(sc)
	rows := p.codeRows(z)
	per := float64(s.Valid) * s.Stretch() / float64(p.w)
	left := s.Pos * (float64(s.Valid) - per*float64(p.w))
	for x := range w {
		sc.top[x], sc.bot[x] = 1, 0 // nothing drawn
		a := floorInt(left + float64(x)*per)
		b := max(floorInt(left+float64(x+1)*per), a+1)
		if a, b = max(a, 0), min(b, n); a < b {
			y0, y1 := rows[slices.Max(mx[a:b])], rows[slices.Min(mn[a:b])]
			sc.top[x], sc.bot[x] = min(y0, y1), max(y0, y1)
		}
	}
	fillSpans(sf, sc.top[:w], sc.bot[:w], col)
}

// drawEnvelope fills each column min→max (spec 07 §6.3): every pixel lies
// between a real captured min and max, magnified about mid-scale by the
// channel's display zoom like drawTrace.
// TRLC-LINKS: REQ-DSO-021
func drawEnvelope(sf Canvas, p plotArea, mn, mx []uint8, cols int, col Color, z lens) {
	if p.w <= 0 {
		return
	}
	sc := getSpanScratch()
	defer spanScratchPool.Put(sc)
	top, bot := &sc.top, &sc.bot
	w := min(p.w, MaxW)
	rows := p.codeRows(z)
	lim := min(cols, len(mn), len(mx))
	at := steps(max(cols, 0), p.w)
	for x := range w {
		if c := at.v; c < lim {
			yTop, yBot := rows[mx[c]], rows[mn[c]]
			if yTop > yBot {
				yTop, yBot = yBot, yTop
			}
			top[x], bot[x] = yTop, yBot
		} else {
			top[x], bot[x] = 1, 0 // nothing drawn
		}
		at.next()
	}
	fillSpans(sf, top[:w], bot[:w], col)
}

// codesPerDiv is frame f's codes a division on the 8-bit view: the first
// trace's that states one (a channel switched off states none), or an
// 8-bit converter's when none does.
// TRLC-LINKS: REQ-DSO-021
func codesPerDiv(f *sample.Frame) float64 {
	if f != nil {
		for i := range f.Traces {
			if f.Traces[i].CodesPerDiv > 0 {
				return f.Traces[i].CodesPerDiv8()
			}
		}
	}
	return defaultCodesPerDiv
}

// frameValid clamps a frame's valid-sample count into range (shared by the
// alternate-view renderers below).
// TRLC-LINKS: REQ-DSO-021
func frameValid(f *sample.Frame) int {
	valid := min(max(f.Len(), 1), f.Codes8Len())
	return valid
}

// invertCodes mirrors a code slice about the display centre (127.5): the
// display-level INVS transform v' = 255 − v, matching the web draw path
// byte-for-byte. Returns a fresh slice — the input may be the shared fan-out
// frame. All that is seen follows it (math, X-Y, the navigator, measurements);
// the record and the bus decoder keep the acquired polarity (see the Cn:INVS
// handler).
// TRLC-LINKS: REQ-DSO-021
func invertCodes(sig []uint8) []uint8 {
	out := make([]uint8, len(sig))
	for i, v := range sig {
		out[i] = 255 - v
	}
	return out
}

// ---- value formatting (spec 07 §10.0): 3 sig figs, ASCII suffixes ----

// siUnit is one prefix row for siScale (high→low).
// TRLC-LINKS: REQ-DSO-021
type siUnit struct {
	scale  float64
	suffix string
}

var (
	voltUnits = []siUnit{{1, "V"}, {1e-3, "mV"}}
	freqUnits = []siUnit{{1e6, "MHz"}, {1e3, "kHz"}, {1, "Hz"}}
	timeUnits = []siUnit{{1, "s"}, {1e-3, "ms"}, {1e-6, "us"}, {1e-9, "ns"}}
)

// fillRect paints a solid rectangle (clipped to the surface).
// TRLC-LINKS: REQ-DSO-021
func fillRect(sf Canvas, x, y, w, h int, c Color) {
	if fillSpan(sf, x, y, x+w, y+h, c) {
		return
	}
	for yy := y; yy < y+h; yy++ {
		for xx := x; xx < x+w; xx++ {
			sf.SetPixel(xx, yy, c)
		}
	}
}

// strokeRect draws a 1 px rectangle outline.
// TRLC-LINKS: REQ-DSO-021
func strokeRect(sf Canvas, x, y, w, h int, c Color) {
	if w <= 0 || h <= 0 {
		return
	}
	hline(sf, x, x+w-1, y, c)
	hline(sf, x, x+w-1, y+h-1, c)
	vline(sf, x, y, y+h-1, c)
	vline(sf, x+w-1, y, y+h-1, c)
}

// drawTraces draws the views' traces. Persistence: when on (Y-T only,
// non-envelope), the traces go onto a separate layer that decays each frame,
// then composite over the fresh graticule — an afterglow that catches
// jitter/glitches. The layer is owned by the caller (LCD loop); nil disables
// it (screenshot path, tests).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211
func drawTraces(sf Canvas, p plotArea, f *sample.Frame, hud HUD, pb Layer) {
	persisting := pb != nil && hud.Persist && hud.ViewMode == 0 && f != nil && !f.Flags.Has(sample.Envelope) && f.Codes8Len() > 0
	traceTarget := sf
	if persisting {
		pb.FadeToBlack()
		traceTarget = pb
	}
	// A light skin's layer is kept inverted (a trace fades to white, not to
	// black, and an empty layer is black in every skin): it is turned over
	// for the drawing alone.
	light := persisting && skin.light
	if light {
		invertLayer(pb)
	}
	drawViews(sf, traceTarget, p, f, hud)
	if light {
		invertLayer(pb)
		blitInverted(sf, pb)
		return
	}
	if persisting { // composite the decayed trace layer over the graticule
		if l, ok := sf.(Layer); ok {
			l.BlitBright(pb)
		}
	}
}

// Render draws one complete picture into the back buffer: the instrument
// frame (renderShell) in the colours of the view's skin. The touch layout has a
// picture of its own (HD).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211, REQ-DSO-322
func Render(sf Canvas, f *sample.Frame, hud HUD, persist ...Layer) {
	drawing.Lock()
	defer drawing.Unlock()
	draw(sf, f, hud, persist)
}

// Aside draws a picture beside the display's own, a screenshot: the
// readouts and the places the display's next picture is drawn with stay as they
// were.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-168
func Aside(sf Canvas, f *sample.Frame, hud HUD) {
	drawing.Lock()
	defer drawing.Unlock()
	var now DrawnWith
	now.take()
	defer now.put(false)
	draw(sf, f, hud, nil)
}

// drawing is held while a picture is drawn: what one is drawn with (DrawnWith)
// is the package's, and a screenshot is drawn on a request's goroutine.
var drawing sync.Mutex

// TRLC-LINKS: REQ-DSO-021
func draw(sf Canvas, f *sample.Frame, hud HUD, persist []Layer) {
	useSkin(&hud.UI.Layout)
	defer skin.RUnlock()
	renderShell(sf, f, hud.taken(view8(f)), persist)
}

// srReview reports a super-resolution stack that is looked at, in every view.
// TRLC-LINKS: REQ-DSO-021
func srReview(hud HUD) bool { return hud.SRFocus == 3 && len(hud.SRMean) > 0 }

// drawViews draws the plot's content for the view: the transcript, the
// super-res review, X-Y, FFT, Bode, spectrogram, or the Y-T traces with
// their overlays.
// TRLC-LINKS: REQ-DSO-021
func drawViews(sf, traceTarget Canvas, p plotArea, f *sample.Frame, hud HUD) {
	// X-Y / FFT only make sense on per-sample (native/decimated) frames — an
	// envelope/roll frame has no paired samples or usable spectrum, so fall
	// through to the Y-T envelope rendering (matches the web, which gates these).
	switch {
	case streamFullScreen(hud):
		drawStream(sf, p, hud)
	case srReview(hud):
		// Review the super-resolved stack in the SELECTED view, so FFT and X-Y
		// operate on the crunched (extra-bit, K× fine-grid) trace — not just Y-T.
		// Bode (3) / Spectrogram (4) are sweep/time-evolving views with no meaning
		// for a frozen stack, so they fall back to the Y-T super-res trace.
		switch hud.ViewMode {
		case 1:
			drawSuperresXY(sf, p, hud)
		case 2:
			drawSuperresFFT(sf, p, hud)
		default:
			drawSuperresTrace(traceTarget, p, hud)
		}
	case hud.ViewMode == 1 && f != nil && !f.Flags.Has(sample.Envelope) && f.Codes8Len() > 0:
		drawXY(sf, p, f, hud)
	case hud.ViewMode == 2 && f != nil && !f.Flags.Has(sample.Envelope) && f.Codes8Len() > 0:
		drawFFT(sf, p, f, hud)
	case hud.ViewMode == 3:
		drawBode(sf, p, hud)
	case hud.ViewMode == 5:
		drawSoundTrace(sf, p, hud.UI.Sound)
	case hud.ViewMode == 4:
		drawSpectrogramMark(sf, p, hud.Spect, hud.UI.Spec)
	case f != nil && f.Codes8Len() > 0:
		drawYT(sf, traceTarget, p, f, hud)
	}
	if hud.StreamOn && !streamFullScreen(hud) && hud.Stream.State != streamwire.Idle {
		drawStreamStrip(sf, p, hud)
	}
}

// drawYT draws the Y-T view: the traces (or a live envelope's bands), C1
// on top, and their overlays.
// TRLC-LINKS: REQ-DSO-021
func drawYT(sf, traceTarget Canvas, p plotArea, f *sample.Frame, hud HUD) {
	valid := frameValid(f)
	if f.Flags.Has(sample.Envelope) && f.Min8Len() > 0 {
		drawEnvelopes(sf, p, f, hud)
		return
	}
	win, xc, posFrac := traceWindow(f, hud, valid)
	drawZoneMask(traceTarget, p, f, hud, win, xc, posFrac)
	// Zoomed into a live envelope: the frame's view window holds the
	// zoomed part at full detail, where the screen's buckets are too coarse.
	view, vwin, vxc, zoomed := zoomView(f, hud, valid)
	for ch := hud.numChans() - 1; ch >= 0; ch-- {
		if hud.shown(ch) && len(f.Codes8(ch)) >= valid {
			drawChan(traceTarget, p, f, hud, ch, valid, ytWindow{win, xc, posFrac}, ytWindow{vwin, vxc, posFrac}, view, zoomed)
		}
	}
	if hud.MathMode != 0 {
		drawMath(traceTarget, p, f, hud, win, xc, posFrac)
	}
	drawRefs(traceTarget, p, f, hud)
	if hud.DecProto != 0 && p.m.window {
		drawShellDecode(sf, p, f, hud, win, xc, posFrac)
	} else if hud.DecProto != 0 {
		drawDecode(sf, p, f, hud, win, xc, posFrac)
	}
}

// drawEnvelopes draws a live envelope frame's bands, C1 on top.
// TRLC-LINKS: REQ-DSO-021
func drawEnvelopes(sf Canvas, p plotArea, f *sample.Frame, hud HUD) {
	for ch := hud.numChans() - 1; ch >= 0; ch-- {
		mn, mx := f.Min8(ch), f.Max8(ch)
		if !hud.shown(ch) || len(mn) == 0 {
			continue
		}
		if hud.Ch[ch].Inv { // INVS mirrors the band: min'=inv(max), max'=inv(min)
			mn, mx = invertCodes(mx), invertCodes(mn)
		}
		if stretched(f, hud) {
			drawEnvelopeAt(sf, p, mn, mx, screenOf(f, hud, f.Min8Len()), p.chanCol(ch), hud.Ch[ch].lens(p.cpd))
			continue
		}
		drawEnvelope(sf, p, mn, mx, f.Min8Len(), p.chanCol(ch), hud.Ch[ch].lens(p.cpd))
	}
}

// drawChan draws channel ch's trace: coupled and inverted for the display,
// over the record window rec, or over zw from the view window when the
// screen is zoomed into a live envelope.
// TRLC-LINKS: REQ-DSO-021
func drawChan(traceTarget Canvas, p plotArea, f *sample.Frame, hud HUD, ch, valid int, rec, zw ytWindow, view *sample.Frame, zoomed bool) {
	c := hud.Ch[ch]
	if !zoomed && p.fine {
		if q := f.Precision(ch); len(q) >= valid && valid > 0 {
			drawFineTraceID(traceTarget, p, traceID{seq: f.Seq, ch: 1 + ch}, q[:valid], heldOf(f, valid), rec.win, rec.xc, f.Flags.Has(sample.Interp), p.chanCol(ch), rec.posFrac, c.lens(p.cpd), c.Cpl, c.Inv)
			return
		}
	}
	raw := f.Codes8(ch)[:valid]
	if zoomed {
		vraw := view.Codes8(ch)[:view.Len()]
		drawTraceXform(traceTarget, p, traceID{seq: f.Seq, ch: zoomTraceID + ch}, vraw, raw, nil, zw.win, zw.xc, false, p.chanCol(ch), zw.posFrac, c.lens(p.cpd), c.Cpl, c.Inv)
		return
	}
	drawTraceXform(traceTarget, p, traceID{seq: f.Seq, ch: 1 + ch}, raw, raw, heldOf(f, valid), rec.win, rec.xc, f.Flags.Has(sample.Interp), p.chanCol(ch), rec.posFrac, c.lens(p.cpd), c.Cpl, c.Inv)
}

// zoomTraceID is the first trace ID of the channels' zoomed views (1 + ch
// for the record's).
const zoomTraceID = 1 + MaxChans

// ytWindow is a record window on the plot: its width in samples, centre and
// the anchor's place across the plot (traceWindow's three).
type ytWindow struct {
	win         int
	xc, posFrac float64
}

// traceWindow is the sample window the Y-T plot shows: win samples with the
// trigger crossing xc at posFrac of the screen; zoomed, win/zoom samples
// centred on the panned crossing; of a record of another time/div those the
// screen lasts now (framecalc.Screen). An uncentred frame (TriggerAt -1: flat, or
// forced in AUTO) has its middle in the middle of its own screen, never an edge
// made up from noise, which would jitter a flat line.
// TRLC-LINKS: REQ-DSO-021
func traceWindow(f *sample.Frame, hud HUD, valid int) (win int, xc, posFrac float64) {
	s := screenOf(f, hud, valid)
	xc, span, posFrac := s.Window()
	win = int(math.Round(span))
	if s.Stretch() < 1 {
		win = max(win, 8) // as a zoom's; the axis tells the samples drawn (shownSpan)
	}
	return win, xc, posFrac
}

// screenOf is the screen the Y-T plot is of frame f's valid samples.
// TRLC-LINKS: REQ-DSO-021
func screenOf(f *sample.Frame, hud HUD, valid int) framecalc.Screen {
	return framecalc.Screen{
		Valid: valid, Cols: f.WinPoints, Edge: f.TriggerAt, Pos: hud.TrigPosFrac, Tdiv: f.Snapshot.TdivS, Now: hud.TdivS,
		Zoom: hud.Zoom, Off: hud.ZoomOff,
	}
}

// stretched reports a record drawn at another time/div than its own.
// TRLC-LINKS: REQ-DSO-021
func stretched(f *sample.Frame, hud HUD) bool { return screenOf(f, hud, 0).Stretch() != 1 }

// ViewWindow is the stretch of envelope frame f that the plot shows magnified,
// zoomed or stopped and turned to a faster time/div, in the frame's own screen
// widths from its trigger, or from its middle without one: what the engine
// reads again at full detail. ok is false when the plot shows the envelope as
// it is.
// TRLC-LINKS: REQ-DSO-021
func ViewWindow(f *sample.Frame, hud HUD) (a, b float64, ok bool) {
	if f == nil || f.WinPoints <= 0 || f.Len() <= 0 {
		return 0, 0, false
	}
	s := screenOf(f, hud, f.Len())
	if hud.Zoom <= 1 && (hud.Running || s.Stretch() >= 1) {
		return 0, 0, false
	}
	at, span, pos := s.Window()
	if s.Zoom > 1 { // not the whole samples a zoom is drawn in
		span = float64(f.WinPoints) / float64(s.Zoom) * s.Stretch()
	}
	from := f.TriggerAt
	if from < 0 {
		from = float64(f.Len()) / 2
	}
	own := float64(min(f.WinPoints, f.Len()))
	return (at - span*pos - from) / own, (at + span*(1-pos) - from) / own, true
}

// TRLC-LINKS: REQ-DSO-021
func absI(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// numChans is how many channels the HUD describes, C1 at least.
// TRLC-LINKS: REQ-DSO-021
func (h HUD) numChans() int { return min(max(h.NumChans, 1), MaxChans) }

// shown is channel ch's display enable. All off means "unset" (show every
// channel) unless the panel set the flags: then the user hid them all and
// none is drawn.
// TRLC-LINKS: REQ-DSO-021
func (h HUD) shown(ch int) bool {
	if ch < 0 || ch >= MaxChans {
		return false
	}
	if !h.ChanExplicit {
		set := false
		for _, c := range h.Ch {
			set = set || c.Show
		}
		if !set {
			return true
		}
	}
	return h.Ch[ch].Show
}

// heldOf is a roll frame's held samples over its valid prefix; nil otherwise.
// TRLC-LINKS: REQ-DSO-021
func heldOf(f *sample.Frame, valid int) []bool {
	if len(f.Held(0)) < valid {
		return nil
	}
	return f.Held(0)[:valid]
}

// zoomView is the frame's view window when it covers the zoomed part of a live
// envelope frame, and where it lies: vwin of its values span the plot, the
// place xc is at being vxc.
// TRLC-LINKS: REQ-DSO-021
func zoomView(f *sample.Frame, hud HUD, valid int) (view *sample.Frame, vwin int, vxc float64, ok bool) {
	v := f.Detail(sample.RoleView(0))
	if hud.Zoom <= 1 && !stretched(f, hud) || v == nil || f.Content != sample.PeakPairs || v.Frame.Len() < 2 || !(v.To > v.From) {
		return nil, 0, 0, false
	}
	win, xc, pos := traceWindow(f, hud, valid)
	za, zb := xc-float64(win)*pos, xc+float64(win)*(1-pos)
	if tol := float64(win) / 100; v.From > za+tol || v.To < zb-tol {
		return nil, 0, 0, false // a view of another stretch (the zoom just moved)
	}
	per := float64(v.Frame.Len()) / (v.To - v.From) // its values per frame value
	vwin = int(math.Round(float64(win) * per))
	return v.Frame, min(max(vwin, 2), v.Frame.Len()), (xc - v.From) * per, true
}
