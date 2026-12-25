// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
)

// FillHUD fills what the display shows of the UI model: the shown channels,
// the views, decode, the workspace UI and its notices, the references,
// the cursors, super-resolution and the mask's line.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-211
func (c *Controller) FillHUD(hud *render.HUD) {
	s := c.snapLent()
	defer s.release()
	c.fillHUD(hud, s)
}

// fillHUD is FillHUD from a state read already taken.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-211
func (c *Controller) fillHUD(hud *render.HUD, s *sv) {
	d, v := c.displayAndView(s) // the display state and the workspace UI, of one read
	hud.Ch[0].Show, hud.Ch[1].Show, hud.ChanExplicit = d.ShowC1, d.ShowC2, true
	for ch, on := range d.ShowCh {
		if ch < len(hud.Ch) {
			hud.Ch[ch].Show = on
		}
	}
	hud.ShowMeas, hud.MeasItems = d.ShowMeas, d.MeasItems
	hud.ViewMode, hud.MathMode, hud.FFTSrc = d.ViewMode, d.MathMode, d.FFTSrc
	hud.MathCh, hud.XYCh = s.mathCh, s.xyCh
	hud.AutosetBusy, hud.AutosetMsg = d.AutosetBusy, d.AutosetMsg
	hud.Notice, hud.Remote = v.Notice, d.Remote
	if v.HasProgress {
		hud.Remote = "" // long work's own setting changes are not the user's
	}
	hud.UI = v
	hud.Match = render.MatchView(c.MatchEditor())
	hud.Zoom, hud.ZoomOff = d.Zoom, d.ZoomOff
	hud.Persist = d.Persist
	hud.DecProto, hud.DecBaud = d.DecProto, d.DecBaud
	hud.DecChA, hud.DecChB = d.DecChA, d.DecChB
	hud.DecCPOL, hud.DecCPHA, hud.DecLSB = d.DecCPOL, d.DecCPHA, d.DecLSB
	hud.DecParity, hud.DecInverted = d.DecParity, d.DecInverted
	hud.DecFormat, hud.DecDelayNs = d.DecFormat, d.DecDelayNs
	rv := c.RefView()
	for i := range 2 {
		hud.Ref[i], hud.RefShow[i] = rv[i].Ch, rv[i].Show
		hud.RefVdiv[i], hud.RefOff[i], hud.RefProbe[i] = rv[i].Vdiv, rv[i].Off, rv[i].Probe
		hud.RefTdivS[i], hud.RefPosFrac[i] = rv[i].TdivS, rv[i].PosFrac
	}
	hud.CurOn, hud.CurType, hud.CurSel = d.CurOn, d.CurType, d.CurSel
	hud.CurX, hud.CurY = d.CurX, d.CurY
	sv := c.SuperresView()
	hud.SRActive, hud.SRFocus, hud.SRStatus = sv.Active, sv.Focus, sv.Status
	hud.SRBits, hud.SRMean, hud.SRk = sv.Bits, sv.Mean, sv.K
	hud.SRTaken = sv.Taken
	hud.SRMean2, hud.SRAlign, hud.SRSampleS = sv.Mean2, sv.Align, sv.SampleS
	hud.SRGateLo, hud.SRGateHi, hud.SRN = sv.GateLo, sv.GateHi, sv.N
	hud.SRWinLo, hud.SRWinHi, hud.SRPeriod = sv.WinLo, sv.WinHi, sv.Period
	hud.MaskMsg = s.maskMsg
}

// HUD is the display's whole input for a scope whose instrument state is
// the core's: the timebase, trigger and run state from the controls, each
// channel's scale, probe, coupling and offset from the front end and the
// levels, the trigger level's marker and readout in volts, and FillHUD's
// part. chans is the scope's channel count.
// TRLC-LINKS: REQ-DSO-168
func (c *Controller) HUD(chans int) render.HUD {
	s := c.snapLent() // the one state read of the picture
	defer s.release()
	st := &s.st
	hud := render.HUD{
		TdivS: st.TdivS, TrigSrc: st.TrigSource, TrigRising: st.TrigRising,
		TrigType: st.TrigType, TrigQual: render.TrigQual(st.TrigQual), SerialArmed: st.SerialMode != 0, ZoneTrig: st.ZoneMode != 0,
		Running: st.Running, Norm: st.Norm, Single: st.Single, RecordS: st.RecordS,
		TrigPosFrac: st.TrigPosFrac, NumChans: min(max(chans, 1), render.MaxChans),
		ViewPending: st.ViewPending, Roll: st.Roll, RateNote: st.RateNote,
	}
	if st.Counter != nil {
		hud.Counter = st.Counter.Text()
	}
	for ch := range hud.NumChans {
		hud.Ch[ch] = render.Channel{VdivV: 1, Show: true}
	}
	if c.fe != nil {
		hud.Ladder = c.steps
		for ch := range min(hud.NumChans, c.nch) {
			hud.Ch[ch] = c.hudChannel(s, ch)
		}
	}
	hud.AcqTag = acqTag(st)
	c.fillHUDLevel(&hud, st)
	if st.Busy != "" && st.BusyMs >= 150 {
		hud.Busy, hud.BusyPct, hud.BusyPhase = st.Busy, st.BusyPct, int(st.BusyMs/250)
	}
	hud.MaskMode, hud.MaskPass, hud.MaskFail, hud.MaskSkip = st.MaskMode, st.MaskPass, st.MaskFail, st.MaskSkip
	hud.MaskStopped, hud.MaskWhy = st.MaskStopped, maskWhy(s)
	c.fillHUDWait(&hud, st)
	c.FillStreamHUD(&hud)
	c.fillHUD(&hud, s)
	c.fillHUDOverlays(&hud, s)
	c.fillHUDBode(&hud, st)
	return hud
}

// acqTag names the acquisition mode where it is not the plain one: "Avg 256",
// "ERes", "Peak", "Precision".
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-401
func acqTag(st *instrument.Stats) string {
	switch {
	case st.AcqMode == engine.AcqAverage:
		return join("Avg ", itoa(st.AvgCount))
	case st.AcqMode == engine.AcqPeak:
		return "Peak"
	case st.AcqMode == engine.AcqPrecision:
		return "Precision"
	case st.AcqMode == engine.AcqEres || st.EresLen > 1:
		return "ERes"
	}
	return ""
}
