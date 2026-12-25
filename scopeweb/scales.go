// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEWEB

package scopeweb

import (
	"math"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/webserver/wire"
)

// scales is how the codes read: the scope's own, or the
// shared one over the frames and the instrument state.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164
func (s *Scope) scales() Scales {
	if s.cfg.Scales != nil {
		return s.cfg.Scales
	}
	return stateScales{s}
}

// state is the instrument state; the zero state without an instrument.
// TRLC-LINKS: REQ-DSO-164
func (s *Scope) state() instrument.State {
	if s.cfg.Instrument == nil {
		return instrument.State{}
	}
	return s.cfg.Instrument.State()
}

// viewState runs fn on the instrument state without a copy of it
// (instrument.Model.View); on the zero state without an instrument.
// TRLC-LINKS: REQ-DSO-164
func (s *Scope) viewState(fn func(*instrument.State)) {
	if s.cfg.Instrument == nil {
		fn(new(instrument.State))
		return
	}
	s.cfg.Instrument.View(fn)
}

// stateScales are the scales of the newest frame's traces, with the
// instrument state's couplings, probes, inversion and trigger position.
type stateScales struct{ s *Scope }

// Scales are each channel's volts a code and offset on the 8-bit view, as
// the newest frame's traces carry them (1 V/div at 25 codes before the
// first frame).
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164
func (v stateScales) Scales() (off, vpc [2]float64) {
	v.s.cfg.Frames.WithFrame(func(f *sample.Frame) { off, vpc = frameScales(f) })
	return off, vpc
}

// frameScales are stateScales.Scales of frame f, nil before the first.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164
func frameScales(f *sample.Frame) (off, vpc [2]float64) {
	vpc = [2]float64{1.0 / 25, 1.0 / 25}
	if f == nil {
		return off, vpc
	}
	for ch := range vpc {
		if ch >= len(f.Traces) {
			break
		}
		if t := &f.Traces[ch]; t.Scale.PerCode != 0 {
			vpc[ch], off[ch] = view8Scale(t)
		}
	}
	return off, vpc
}

// view8Scale is a trace's volts a step of the 8-bit view and its offset:
// volts = (code8 − 128)·vpc − off.
// TRLC-LINKS: REQ-DSO-163
func view8Scale(t *sample.Trace) (vpc, off float64) {
	vpc = t.Scale.PerCode * t.Format.Unit8()
	off = (t.Scale.Zero-float64(t.Format.Mid))*t.Scale.PerCode + t.Scale.OffsetV
	return vpc, off
}

// ladderScales is a Scales that knows its front end's V/div steps, behind the
// probe factor of now: with them a record reads at the settings it was taken
// with. A Scales without it reads every record at the settings of now.
type ladderScales interface {
	Ladder(ch int) []hal.Step
}

// codesPerDiv2 is the codes a division of a two-channel 8-bit scope.
const codesPerDiv2 = 25

// taken gives each channel's offset and volts a code of frame f: those the
// record was taken with where they are not off and vpc, the settings' of now
// (hal.ScaleOf). A setting changed since moves the picture, not the volts.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-163
func (s *Scope) taken(f *sample.Frame, off, vpc [2]float64) (ownOff, ownVpc [2]float64) {
	ls, ok := s.cfg.Scales.(ladderScales)
	if !ok || f == nil {
		return off, vpc
	}
	ownOff, ownVpc = off, vpc
	for ch := range min(len(f.Traces), len(off)) {
		ownOff[ch], ownVpc[ch] = hal.ScaleOf(&f.Traces[ch], codesPerDiv2, ls.Ladder(ch), s.cfg.Scales.Probe(ch), off[ch], vpc[ch])
	}
	return ownOff, ownVpc
}

// placed is trace t's scale behind the probe factor of now, and that scale as
// the page draws it on the divisions of channel setting c: a record taken
// with another V/div or offset lies where its volts are now.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-163
func placed(t *sample.Trace, on wire.TraceScale, c hal.Channel) (own sample.Scale, drawn wire.TraceScale) {
	own, drawn = t.Scale, on
	if t.Probe > 0 && c.Probe > 0 && t.Probe != c.Probe {
		k := c.Probe / t.Probe
		own.PerCode, own.OffsetV = own.PerCode*k, own.OffsetV*k
		drawn.PerCodeV, drawn.OffV = on.PerCodeV*k, on.OffV*k
	}
	if !(c.VoltsDiv > 0) || drawn.PerCodeV == 0 || !(drawn.CodesPerDiv > 0) {
		return own, drawn
	}
	now := c.VoltsDiv / drawn.CodesPerDiv
	if math.Abs(math.Abs(drawn.PerCodeV)-now) <= .005*now && math.Abs(drawn.OffV-c.OffsetV) <= .005*c.VoltsDiv {
		return own, drawn
	}
	drawn.Zero += (drawn.OffV - c.OffsetV) / drawn.PerCodeV
	drawn.CodesPerDiv = c.VoltsDiv / math.Abs(drawn.PerCodeV)
	drawn.OffV = c.OffsetV
	return own, drawn
}

// Coupling is a software coupling of channel ch; a coupling the front end
// makes with a relay needs no display transform.
// TRLC-LINKS: REQ-DSO-163
func (v stateScales) Coupling(ch int) int {
	c := hal.DC
	v.s.viewState(func(st *instrument.State) {
		if ch < len(st.Channels) {
			c = st.Channels[ch].Coupling
		}
	})
	if c == hal.DC || v.s.cfg.Board == nil {
		return 0
	}
	for _, o := range v.s.cfg.Board.FrontEnd().Couplings(ch) {
		if o.Coupling == c && o.Software {
			return int(c)
		}
	}
	return 0
}

// Probe is channel ch's probe factor (1 when not set).
// TRLC-LINKS: REQ-DSO-163
func (v stateScales) Probe(ch int) float64 {
	st := v.s.state()
	if ch < len(st.Channels) {
		return probeFactor(st.Channels[ch].Probe)
	}
	return 1
}

// Inverted is the first two channels' inversion.
// TRLC-LINKS: REQ-DSO-163
func (v stateScales) Inverted() (inv [2]bool) {
	v.s.viewState(func(st *instrument.State) {
		for ch := range min(2, len(st.Channels)) {
			inv[ch] = st.Channels[ch].Invert
		}
	})
	return inv
}

// Position is the trigger's place on the screen from the delay, whether
// the scope runs and whether its sweep is a single shot.
// TRLC-LINKS: REQ-DSO-163
func (v stateScales) Position() (pos float64, running, single bool) {
	divs := v.s.divsH()
	v.s.viewState(func(st *instrument.State) {
		pos, running, single = posFrac(st, divs), st.Running, st.Running && st.Single
	})
	return pos, running, single
}

// divsH is the graticule's divisions across (10 by default).
// TRLC-LINKS: REQ-DSO-163
func (s *Scope) divsH() float64 {
	if d := s.profile().Display.DivsH; d > 0 {
		return float64(d)
	}
	return 10
}

// posFrac is the trigger's place on the screen (0 left, 1 right) for a
// state's delay: the screen centre sits DelayS after the trigger.
// TRLC-LINKS: REQ-DSO-163
func posFrac(st *instrument.State, divs float64) float64 {
	if !(st.TimeDivS > 0) {
		return 0.5
	}
	return 0.5 - st.DelayS/(divs*st.TimeDivS)
}

// probeFactor is a channel's probe attenuation: 1 when none is set.
// TRLC-LINKS: REQ-DSO-163
func probeFactor(p float64) float64 {
	if p > 0 {
		return p
	}
	return 1
}
