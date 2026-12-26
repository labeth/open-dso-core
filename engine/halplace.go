// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"slices"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// Software never decides a trigger (ADR-SERIAL-HARDWARE-TRIGGER); on a
// board whose hardware edge trigger names its place only to a few samples
// (Profile.TriggerIndex) it checks the trigger the board pointed out on
// the record and places it on the level's crossing: an index with no
// crossing of the level in the trigger's direction near it (a comparator
// on raw codes firing on converter noise at a small signal's rail) is no
// trigger, shown untriggered in AUTO and waited past in NORMAL, and
// counted. A decimated record whose averages hide the crossing keeps the
// board's index, as does a trigger on a channel that is off, and one at the
// end of the samples read or beyond it (a trigger position off the screen):
// they cannot speak against it, and a SINGLE would wait without end. An envelope is checked, not placed: its buckets hold
// extremes, not samples in time order.

// placeSpan is the samples either side of the hardware index placeEdge
// reads: beyond the span the check and the placement look at.
const placeSpan = maxRefineSpan + 4

// reachLevel is level (a code) as the board's comparator holds it: one beyond
// the converters' range is held at its end, where a signal that leaves the
// screen on that side still fires it. beyond: it was, and no record shows a
// crossing of the level itself.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-016
func reachLevel(level float64) (code float64, beyond bool) {
	code = min(max(level, 0), 255)
	return code, code != level
}

// placeEdge checks and places frame f's hardware edge trigger; false: the
// record has no crossing at the index, and f is now untriggered. whole: a
// stopped record read whole. It is shown either way, and what its live picture
// was found to be stands; one a STOP landed in had none and is checked here.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-016
func (c *HALCycle) placeEdge(f *sample.Frame, whole bool) bool {
	if c.b.Profile().TriggerIndex <= 1 || c.cur.SerialMode != 0 || c.cur.Trigger.Type != instrument.TrigEdge ||
		!f.Status.Triggered || f.TriggerAt < 0 || f.TrigKind != sample.HardwareNode {
		return true
	}
	spec := c.cur.TriggerSpec()
	if len(spec.Stages) == 0 || spec.Stages[0].Node != hal.NodeEdge {
		return true
	}
	r := &c.stopped.at
	if whole && r.checked && r.noEdge {
		return dropTrigger(f, true)
	}
	st := spec.Stages[0]
	if !slices.Contains(c.cur.Request().Channels, st.Source.Index) {
		// the source is off: the board read none of its samples, and its
		// trace is placeChannels' flat stand-in, so there is nothing to
		// check the board's trigger on
		return true
	}
	var t *sample.Trace
	for i := range f.Traces {
		if f.Traces[i].Ch == st.Source.Index {
			t = &f.Traces[i]
		}
	}
	if t == nil || t.Absent() || t.Valid < 2 || !(t.Scale.PerCode > 0) {
		return true // the record holds nothing of the source (the one-channel mode's other channel)
	}
	// the samples about the index, the only ones the check and the
	// placement look at (triggerRefineSpan)
	n := t.Valid
	span := triggerRefineSpan
	if idx := c.b.Profile().TriggerIndex; c.plan.IndexStep > idx { // the same steps of the index, of more samples each
		span = min(span*c.plan.IndexStep/idx, maxRefineSpan)
	}
	if at := int(f.TriggerAt); at < span || at >= n-span {
		c.inst.NoteTrigger(false)
		return true // it stays where the board fired: beyond what was read
	}
	lo := max(0, min(int(f.TriggerAt)-placeSpan, n))
	hi := min(n, int(f.TriggerAt)+placeSpan+1)
	var discBuf [2*placeSpan + 1]uint8
	var qBuf [2*placeSpan + 1]uint16
	disc, q := discBuf[:hi-lo], qBuf[:hi-lo]
	for k := range disc {
		w := t.Word(lo + k)
		disc[k] = t.Format.Code8(w)
		q[k] = t.Format.Q88(w)
		if len(t.Precision) >= n {
			q[k] = t.Precision[lo+k]
		}
	}
	at := f.TriggerAt - float64(lo)
	level, beyond := reachLevel(128 + (t.Scale.Word(st.Levels.High)-float64(t.Format.Mid))/t.Format.Unit8())
	rising := st.Levels.Slope != hal.Falling
	envelope := f.Content == sample.PeakPairs || f.Flags.Has(sample.Envelope)
	confirmed := confirmEdge(disc, q, hi-lo, at, level, rising, envelope, span)
	if !confirmed && beyond {
		c.inst.NoteTrigger(false)
		return true // it stays where the board fired: at the rail the record need not show the crossing
	}
	if !confirmed && slowEdge(t, int(f.TriggerAt), n, level, rising) {
		c.inst.NoteTrigger(false)
		return true // it stays where the board fired: the level is passed near it, with no one crossing
	}
	if !confirmed && c.movedUnder(whole) {
		return true // the settings moved under the capture: the next one tells
	}
	if !confirmed && f.AcqDecim > 1 {
		c.inst.NoteTrigger(false)
		return true
	}
	switch {
	case whole:
	case confirmed:
		c.inst.NoteTrigger(false)
	default:
		c.inst.NoteFalseTrigger(c.falseTrigger(f, t, n, span, level, st))
	}
	if confirmed && !envelope {
		f.TriggerAt = float64(lo) + refineEdge(disc, q, hi-lo, at, level, rising, span)
	}
	if confirmed || whole && r.checked {
		return true
	}
	if whole {
		r.checked, r.noEdge = true, true
	}
	return dropTrigger(f, whole)
}

// dropTrigger makes f a frame that nothing triggered: false, placeEdge's answer. A
// whole record keeps its index, as a forced one does: its time zero is there.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-016
func dropTrigger(f *sample.Frame, whole bool) bool {
	f.Status.Triggered = false
	f.TrigKind, f.TrigNode = sample.Forced, ""
	if !whole {
		f.TriggerAt = -1
	}
	return false
}
