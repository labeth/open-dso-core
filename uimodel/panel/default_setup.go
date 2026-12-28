// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"
)

// DefaultSetup returns the instrument to its power-on setup (DEFAULT SETUP key,
// SCPI *RST): AUTO and running on a rising CH1 edge at the middle
// of its signal (midLevel; 0 V without one), 500 us/div with the
// trigger centred, normal acquisition (16 averages, ERES length 15, precision
// at 31.25 MSa/s, roll chunked), both channels 1 V/div DC x1 at 0 V at
// full bandwidth and not inverted, and every overlay off (math, cursors, zoom, measurements, persistence,
// X-Y/FFT views, super-res, protocol decode with its bus settings and its
// stream, reference display, mask/zone/serial triggering, the frequency
// response on C1 / C2 with its points forgotten). The mask and zones are
// cleared and the serial trigger's match bytes and I2C address with them; no measurement stays
// chosen, the FFT analyses C1 and a master stacks 64 captures. Saved references
// and setups are kept, and the instrument's own preferences (screen saver,
// remote notices). The workspace UI is reset by the key's handler
// (defaultSetupUI), which shows SCOPE.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) DefaultSetup() {
	defer c.HoldReaders()()
	c.endWebCapture()
	c.srCancel("")
	c.eng.SetNorm(false)
	c.eng.SetTrigType(0)
	c.eng.SetTrigSlope(true)
	c.eng.SetTrigSource(0)
	c.eng.SetAcqMode(0)
	// the averaging count, ERES length, precision rate and roll mode too
	c.eng.SetAvgCount(16)
	c.eng.SetEresLen(instrument.DefaultEresLen)
	if e, ok := c.eng.(interface{ SetPrecisionRate(float64) float64 }); ok {
		e.SetPrecisionRate(powerOnPrecisionRateHz)
	}
	if e, ok := c.eng.(rollStreamer); ok {
		e.SetRollStream(false)
	}
	c.eng.SetMemDepth(0) // the scope chooses, as at power-on
	c.eng.SetHoldoff(0)
	c.clearMask()
	c.snd.dropArm()
	c.snd.update(func(s *SoundSettings) { *s = defaultSoundSettings() }) // SOUND's settings; its V/oct table and drift log stay
	if e, ok := c.eng.(interface{ SetZoneMode(int) }); ok {
		e.SetZoneMode(0)
	}
	if e, ok := c.eng.(interface{ SetZones([]instrument.Zone) }); ok {
		e.SetZones(nil)
	}
	if e, ok := c.eng.(interface{ SetSerialMode(int) }); ok {
		e.SetSerialMode(0)
	}
	if se := c.serialTrig(); se != nil { // no match bytes, any I2C address and direction
		p := se.SerialConfig()
		p.Bytes, p.Pattern, p.Addr, p.RW = nil, nil, -1, 2
		se.SetSerialParams(p)
	}
	c.resetQualifiers()
	if b, ok := c.eng.(interface {
		SetBodeMode(bool, int, int)
		ClearBode()
	}); ok { // the frequency response off, on C1 / C2, its points forgotten
		b.SetBodeMode(false, 0, 1)
		b.ClearBode()
	}
	c.eng.SetTrigPosFrac(0.5)
	for i, t := range c.tdivs {
		if t == 500e-6 {
			c.mu.Lock()
			c.tdivIdx = i
			c.mu.Unlock()
			c.eng.SetTdiv(t)
		}
	}
	if c.fe != nil {
		for ch := range c.nch {
			c.defaultChannel(ch)
		}
		// the level at 0 V until a capture shows the signal (here, not under the invert below: that runs only with
		// an inverter wired)
		c.lv.ResetTrigLevel()
	}
	if i := c.inverts(); i != nil { // the traces the right way up
		for ch := range c.nch {
			i.SetInverted(ch, false)
		}
	}
	c.eng.SetRunning(true)
	c.mu.Lock()
	c.chDisp = [maxChans]bool{true, true, true, true}
	if c.ui.touch { // as such a scope starts
		c.chDisp = [maxChans]bool{true}
	}
	c.showMeas, c.viewMode, c.mathMode, c.persist = false, 0, 0, false
	c.mathCh, c.xyCh = [2]int{0, 1}, [2]int{0, 1}
	c.curOn, c.curType, c.curSel = false, 0, 0
	c.curPend, c.curVCh = &cursorHome, 0
	c.zoom, c.zoomOff = 1, 0
	// the mask build and super-res's settings: a restart keeps them, so they
	// reset here like every other setting
	c.maskN, c.maskTol = 32, 1
	c.srCh, c.srK, c.srStopMode, c.srStopVal = 0, 32, 0, 4
	// no measurement chosen (MEASURE then measures Vpp and Freq), the FFT on C1
	// listing 8 peaks, a master of 64 captures, a stream stopped by an error
	c.meas, c.fftSrc, c.peakN, c.stackN = nil, 0, defPeaks, 64
	c.fftWin, c.fftLog = framecalc.Hann, false
	c.decTrig, c.decValue = 0, 0
	streaming := c.decMode == decModeStream
	c.decProto, c.decMode = 0, decModeView
	c.decGen++
	// the bus settings too: a bus found later would start with the last one's
	// bit rate (SENT with a Manchester rate)
	c.decBaud, c.decChA, c.decChB, c.decCPOL, c.decCPHA, c.decFormat = 115200, 0, 1, false, false, 0
	c.decLSB, c.auto = false, autoWatch{}
	c.decParity, c.decInv, c.decBits, c.decDataBaud = "", false, 0, 0
	c.decLayer, c.decLayerAddr, c.decLayerDir = "", -1, 0
	c.decDelayNs, c.decDelayAuto, c.decFine, c.spiEye = 0, false, false, decode.SPIEye{}
	c.spiEyeKey, c.spiEyeVotes = spiEyeK{}, decode.SPIEyeVotes{}
	for i := range c.refs {
		c.refs[i].show = false
	}
	c.mu.Unlock()
	if streaming {
		c.leaveStream() // RUN again once the stream's end has stopped the scope
	}
	c.syncDecodeView(false)
	c.pushShown()
	c.pushLEDs()
	if c.fe != nil {
		c.midLevelDue()
	}
}

// powerOnPrecisionRateHz is the engine's precision rate at power-on.
const powerOnPrecisionRateHz = 31.25e6

// powerOnLimitNs is the pulse-width and slope-time limits at power-on.
var powerOnLimitNs = [2]float64{100, 1000}

// resetQualifiers puts the pulse, slope and video settings back to their
// power-on values, on the panel and in the engine: DEFAULT SETUP must not keep
// a pulse width of "> 13 us" from before.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) resetQualifiers() {
	c.mu.Lock()
	c.pulseLvl, c.pulseMin, c.pulseMax, c.pulseCond = 0.5, powerOnLimitNs[0], powerOnLimitNs[1], 0
	c.slopeLo, c.slopeHi, c.slopeMin, c.slopeMax, c.slopeCond = 0.2, 0.8, powerOnLimitNs[0], powerOnLimitNs[1], 0
	c.videoStd, c.videoLine, c.videoNeg = 0, 0, true
	c.mu.Unlock()
	c.eng.SetPulseParams(0.5, powerOnLimitNs[0], powerOnLimitNs[1], 0)
	c.placePulse()
	c.eng.SetSlopeParams(0.2, 0.8, powerOnLimitNs[0], powerOnLimitNs[1], 0)
	c.eng.SetVideoParams(0, 0, true)
}

// defaultChannel is Default setup's front end for channel ch: 1 V/div, DC,
// a 1x probe, no offset and full bandwidth.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) defaultChannel(ch int) {
	if err := c.fe.SetVdivV(ch, defaultVdivV); err != nil {
		c.logf("panel: default setup V/div: %v", err)
	}
	if err := c.fe.SetCoupling(ch, dsp.CoupleDC); err != nil {
		c.logf("panel: default setup coupling: %v", err)
	}
	c.fe.SetProbe(ch, 1)
	c.lv.SetOffset(ch, 0)
	b, ok := c.fe.(bwLimiter)
	if !ok {
		return
	}
	if err := b.SetBWL(ch, false); err != nil { // full bandwidth (it stayed limited)
		c.logf("panel: default setup BW limit: %v", err)
	}
}
