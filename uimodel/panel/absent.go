// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"time"

	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// What this scope does not have, said where the user looks for it
// (REQ-DSO-313): the panel asks the engine and the hardware what they can
// do, never the model's name, and takes the reason from the scope's profile
// (its absent list) in the scope's own words.

// The features a profile names as absent for the panel (hal.Features).
const (
	featDeep   = "deep-memory" // the deep record memory
	featSound  = "sound"       // SOUND's gap-free audio stream
	featStream = "bus-stream"  // BUS's Stream view
	// featPrecision is the acquisition mode whose words the FPGA filters
	featPrecision = "precision"
)

// absentNamer is hardware that knows why the scope lacks a feature ("" it
// gives no reason, or has it).
type absentNamer interface{ AbsentFeature(name string) string }

// streamAbsentee is hardware that knows why it has no gap-free stream.
type streamAbsentee interface{ StreamAbsent() string }

// absentWhy is why this scope lacks feature name: the profile's words, a
// stream's own reason, or a general one; "" when it has it.
// TRLC-LINKS: REQ-DSO-313
func (s *sv) absentWhy(name string) string {
	switch name {
	case featSound:
		if s.hasSound {
			return ""
		}
	case featStream:
		if s.hasStream {
			return ""
		}
	}
	if a, ok := s.hw.(absentNamer); ok {
		if why := a.AbsentFeature(name); why != "" {
			return why
		}
	}
	if name == featDeep || name == featPrecision {
		return "" // a scope that says nothing records as its depth row reads, and filters
	}
	if a, ok := s.hw.(streamAbsentee); ok {
		if why := a.StreamAbsent(); why != "" {
			return why
		}
	}
	if name == featSound {
		return "this scope's engine has no audio stream"
	}
	return "this scope has no decoded stream; Packets decodes its captures"
}

// saysAbsent answers a knob in the view of a feature (SOUND, Stream) this
// scope lacks: a notice says why, and the knob changes nothing unseen.
// TRLC-LINKS: REQ-DSO-313, REQ-DSO-213
func (c *Controller) saysAbsent(name string) bool {
	why := c.snap().absentWhy(name)
	if why == "" {
		return false
	}
	c.toast(choose(name == featSound, "SOUND", "BUS Stream")+" is unavailable: "+why, 2500*time.Millisecond)
	return true
}

// acqInfoRows are the facts the instrument frame shows under the Memory
// depth row: the rate the scope samples at now and what its filters
// leave of the signal, and what it cannot offer.
// TRLC-LINKS: REQ-DSO-313
func acqInfoRows(s *sv, g geom) []wsview.Row {
	info := func(label, value string, rel bool) wsview.Row {
		return wsview.Row{Kind: wsview.Number, Info: true, Label: label, Value: value, Rel: rel, Gauge: -1}
	}
	rate := "—"
	at := g.sampleS
	if g.peak && g.storedS > 0 {
		at = g.storedS
	}
	if at > 0 {
		rate = qty(1/at, "S/s", 4)
	}
	out := []wsview.Row{info("Sample rate", rate, true)}
	if g.bandHz > 0 { // a zoom shows no more than that
		out = append(out, info("Bandwidth left", bandText(g.bandHz), true))
	}
	if s.absentWhy(featDeep) != "" {
		out = append(out, info("Deep SRAM", labelUnavailable, false))
	}
	snd, str := s.absentWhy(featSound) != "", s.absentWhy(featStream) != ""
	switch {
	case snd && str:
		out = append(out, info("Sound · BUS Stream", labelUnavailable, false))
	case snd:
		out = append(out, info("Sound", labelUnavailable, false))
	case str:
		out = append(out, info("BUS Stream", labelUnavailable, false))
	}
	return out
}

// Words the panel's keys and knob jobs share.
const (
	labelUnavailable = "Unavailable"
	labelUndo        = "Undo"
	labelDone        = "Done"
	labelCancel      = "Cancel"
	jobNone          = "no job here"
	ctlAdjustPush    = "Adjust push"
	tabIDView        = "view"
	labelZoom        = "Zoom"
	jobZoom          = "zoom"
)
