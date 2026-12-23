// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"time"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// What every screen tells of the trigger: the frequency of its channel
// (View.TrigFreq), its level and place for the sheet's small picture
// (Sheet.Trig), and whether the readings are of now (View.Stale).

// trigFreqEvery is the least time between two measurements of the trigger
// channel for its frequency: a reading to be read, not a measurement a frame.
const trigFreqEvery = 250 * time.Millisecond

// trigFreq is the trigger channel's frequency as measured last.
type trigFreq struct {
	hz   float64 // 0: none to read
	ch   int
	at   time.Time
	owed bool // the frame on screen is newer than hz
}

// trigFreqFrame measures the trigger channel on frame f, at most every
// trigFreqEvery; a frame passed over is owed, and measured when it stays on
// the screen (a Single's, a stop's). c.amu held.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-014
func (c *Controller) trigFreqFrame(a *anaState, s *sv, f *sample.Frame) {
	src := s.chOf(s.st.TrigSource)
	if a.trig.ch == src && !a.trig.at.IsZero() && s.now.Sub(a.trig.at) < trigFreqEvery && !s.now.Before(a.trig.at) {
		a.trig.owed = true
		return
	}
	if staleFrame(s, f) {
		a.trig.owed = true // a channel just read may be flat in it
		return
	}
	a.trig = trigFreq{ch: src, at: s.now}
	if m := measureCh(&a.couple, f, s, src); m != nil && m.HasTiming {
		a.trig.hz = m.Freq
	}
}

// trigFreqOwed measures the frame on screen once its turn has come.
// TRLC-LINKS: REQ-DSO-211
func (c *Controller) trigFreqOwed(f *sample.Frame) {
	now := c.now()
	c.amu.Lock()
	due := c.ana.trig.owed && now.Sub(c.ana.trig.at) >= trigFreqEvery
	c.amu.Unlock()
	if !due {
		return
	}
	s := c.snapLent()
	defer s.release()
	c.amu.Lock()
	c.trigFreqFrame(&c.ana, s, f)
	c.amu.Unlock()
}

// trigFreqText is the trigger channel's frequency: the hardware counter's
// where it counts that channel, else the record's; "— Hz" without one.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-009
func (c *Controller) trigFreqText(s *sv) string {
	src := s.chOf(s.st.TrigSource)
	hz := 0.0
	if k := s.st.Counter; k != nil && k.Valid && k.Source == src {
		hz = k.FreqHz
	} else {
		c.amu.Lock()
		if c.ana.trig.ch == src {
			hz = c.ana.trig.hz
		}
		c.amu.Unlock()
	}
	if !(hz > 0) {
		return "— Hz"
	}
	return c.texts().q(hz, "Hz")
}

// readingsStale: the scope waits for a trigger, so what is on screen, trace
// and readings, is of an earlier capture: a Single armed, or a capture
// overdue in NORMAL.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-011
func (c *Controller) readingsStale(s *sv) bool {
	if !s.st.Running {
		return false
	}
	var hud render.HUD
	hud.SerialArmed, hud.ZoneTrig, hud.TrigType = s.st.SerialMode != 0, s.st.ZoneMode != 0, s.st.TrigType
	c.fillHUDWait(&hud, &s.st)
	return s.st.Single || hud.Waiting
}

// hudChannel is channel ch's scale, probe, coupling and offset for the
// drawing.
// TRLC-LINKS: REQ-DSO-168
func (c *Controller) hudChannel(s *sv, ch int) render.Channel {
	k := render.Channel{Show: true, VdivV: s.vert[ch].vdiv, Probe: s.probe[ch], Cpl: s.cpl[ch]}
	if z, ok := c.fe.(hudZoom); ok {
		k.Zoom = z.Zoom(ch)
	} else if k.VdivV > 0 {
		k.Zoom = max(1, s.vert[ch].zoom) // a step drawn zoomed from its analog range
	}
	if k.Cpl != dsp.CoupleAC { // AC removes the DC in software: the ground marker sits at centre
		k.OffV = c.lv.OffsetIn(ch, s.st)
	}
	return k
}

// trigMark is the trigger for the sheet's small picture.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) trigMark(s *sv) *wsview.TrigMark {
	if c.fe == nil {
		return nil
	}
	src := s.chOf(s.st.TrigSource)
	hud := render.HUD{NumChans: s.nch}
	hud.Ch[src] = c.hudChannel(s, src)
	st := s.st
	st.TrigSource = src
	c.fillHUDLevel(&hud, &st)
	pos := s.st.TrigPosFrac
	if !(pos > 0 && pos <= 1) {
		pos = 0.5
	}
	return &wsview.TrigMark{
		Ch: src, HasLevel: s.st.TrigType == 0 && s.st.SerialMode == 0, LevelDiv: hud.TrigLvlDiv, PosFrac: pos,
		Level: c.texts().q(hud.TrigLvlV, "V"), Row: curRow(&s.ui).id == "trig.level", PosRow: curRow(&s.ui).id == "time.trig_pos",
	}
}
