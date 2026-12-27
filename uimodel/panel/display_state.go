// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"

	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel"
)

// Display-state accessors for the SCPI handler (scpi.Display): the panel
// controller owns the X-Y view, persistence and menu state that the SCPI
// display commands (XYDS/PESU/MENU) set and query, so wiring both surfaces to
// these methods keeps SCPI and the LCD showing the same truth. All state is
// guarded by the controller mutex — safe from the VXI-11 goroutine.

// ViewXY reports whether the device display is in the X-Y view (the DISPLAY
// menu "View" slot).
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) ViewXY() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.viewMode == 1
}

// SetViewXY enters (true) or leaves (false) the X-Y view. Leaving only
// returns to Y-T when X-Y is the current view — "X-Y display off" must not
// clobber an unrelated view (FFT/Bode/Spectrogram).
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) SetViewXY(on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if on {
		c.viewMode = viewXY
	} else if c.viewMode == viewXY {
		c.viewMode = viewYT
	}
	c.ui.views[c.ui.ws] = c.viewMode // the workspace remembers it
}

// PersistOn reports the display-persistence (afterglow) state.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) PersistOn() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.persist
}

// SetPersist sets the display persistence (the CHANNEL menu toggle).
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) SetPersist(on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.persist = on
}

// MenuOpen reports whether a menu is open: a settings sheet, the byte
// picker, the view list or the review before a write (SCPI MENU?).
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-212
func (c *Controller) MenuOpen() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ui.menuUp(c.now())
}

// SetMenuOpen is the SCPI MENU ON/OFF verb, as Menu On/Off does it: ON opens
// this workspace's sheet (where it was left), none behind a review before a
// write; OFF closes the sheet or the picker and cancels a review.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-212, REQ-DSO-306
func (c *Controller) SetMenuOpen(on bool) {
	c.mu.Lock()
	switch {
	case on && c.ui.confirm.kind != confirmNone: // it is a menu that is open
	case on && !c.ui.open && !c.ui.wpick:
		c.openWsSheetLocked()
	case !on:
		if cs := c.ui.confirm; cs.kind != confirmNone {
			c.ui.confirm = confirmState{}
			c.toastLocked(confirmCancelText(cs), confirmFor)
		}
		c.ui.vlist = false
		c.closePickLocked()
		c.closeSheetLocked()
	}
	c.mu.Unlock()
	c.afterInput()
}

// TraceOn reports whether a channel's trace is shown (the CH1/CH2 keys).
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) TraceOn(ch int) bool {
	if cs, ok := c.fe.(channelShower); ok {
		return cs.ChannelOn(c.chOf(ch))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.chDisp[c.chOf(ch)]
}

// SetTraceOn shows or hides a channel's trace (SCPI Cn:TRA), as its key does,
// lamp included.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) SetTraceOn(ch int, on bool) {
	_ = c.setChanShown(ch, on) // never fails
	c.pushLEDs()
}

// adoptQual takes the engine's qualifier parameters into the page's shadows
// (c.mu held), so a step starts from the values in effect. A zero report
// (an engine that does not publish them) keeps the shadows.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) adoptQual(st *instrument.Stats) {
	q := st.TrigQual
	if q.PulseLvl <= 0 {
		return
	}
	c.videoStd, c.videoLine, c.videoNeg = q.VideoStd, q.VideoLine, q.VideoNeg
	c.pulseLvl, c.pulseMin, c.pulseMax, c.pulseCond = q.PulseLvl, q.PulseMinNs, q.PulseMaxNs, q.PulseCond
	c.slopeLo, c.slopeHi, c.slopeMin, c.slopeMax, c.slopeCond = q.SlopeLo, q.SlopeHi, q.SlopeMinNs, q.SlopeMaxNs, q.SlopeCond
}

// CursorsOn reports whether the manual cursors are shown (SCPI CRMS?).
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) CursorsOn() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.curOn
}

// SetCursorsOn shows or hides the manual cursors (SCPI CRMS MANUAL/OFF).
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) SetCursorsOn(on bool) {
	c.mu.Lock()
	c.curOn = on
	c.mu.Unlock()
	c.pushLEDs()
}

// AddMeas puts measurement id ("pkpk") of channel ch on the display beside those
// chosen (SCPI PACU), as its row does; false for one the scope does not show.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-217
func (c *Controller) AddMeas(id string, ch int) bool {
	p := measIndex(id)
	if p < 0 || ch < 0 || ch >= c.nch {
		return false
	}
	chans := 1 << ch
	c.mu.Lock()
	has := false
	for _, it := range c.meas {
		if it.param == p {
			has = has || it.ch == ch
			chans |= 1 << it.ch
		}
	}
	c.mu.Unlock()
	if has {
		c.SetMeasOn(true) // where it is
		return true
	}
	c.setMeasParam(p, chans)
	return true
}

// SetMeasOn shows or hides the measurement panel.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) SetMeasOn(on bool) {
	c.mu.Lock()
	c.showMeas = on
	c.mu.Unlock()
	c.pushLEDs()
}

// CursorReadout is the manual cursors as the panel reads them on channel ch, for
// SCPI CRVA?: the same times and volts its readout shows, whatever the zoom, the
// pan or a time/div changed on a stopped record. The volts of the trace are NaN
// where there is none to read, or none at the settings of now.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-217
func (c *Controller) CursorReadout(ch int) uimodel.CursorReadout {
	s := c.snap()
	r := uimodel.CursorReadout{On: s.curOn, Trace: [2]float64{math.NaN(), math.NaN()}}
	if !r.On || ch < 0 || ch >= s.nch {
		return r
	}
	r.Time[0], r.Time[1] = cursorTimes(s)
	r.Level[0], r.Level[1] = cursorVolts(s, ch)
	if c.frameFn != nil {
		c.frameFn(func(f *sample.Frame) {
			if f == nil || !f.Reads(s.st.Running, s.st.ScaleGen) {
				return
			}
			if v, ok, _ := cursorTraceVolts(f, s); ok[ch] {
				r.Trace = v[ch]
			}
		})
	}
	return r
}
