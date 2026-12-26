// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"context"
	"math"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
)

// An envelope's extremes do not tell its record's mean and RMS. So while
// somebody shows one (instrument.LeaseMoments), and of a stopped record, with the
// edge windows but at most twice a second, a few raw stretches of the same capture are
// read, reduced at once to each channel's moments (measure.EnvelopeMoments) and
// let go: the frames carry four numbers a channel (sample.Trace.Moments), never
// samples. A window as short as the stretches together is read whole.

const (
	// stretchWindows stretches are read, one in each quarter of the screen's
	// window: the reads one round trip to the SDS1000's SRAM holds.
	stretchWindows = 4
	// stretchSamples is a stretch's acquired samples: half a burst of that SRAM
	// at two samples a word. A decimated word holds one: half as many. (With a
	// quarter of a burst a square wave's mean was off by a code.)
	stretchSamples = 4064
	// stretchLead is read before a stretch's first whole bucket, for the
	// samples its conditioning takes from the ends (dsp.PrecisionGuard).
	stretchLead = 32
	// stretchShare is the least time from one read to the next, in times its
	// own: an open page, which shows a mean at once, costs the scope at most a
	// hundredth of its captures.
	stretchShare = 99
	// stretchHaste is that for the first read at another setting, whose values
	// somebody waits for.
	stretchHaste = 15
	// stretchSoon and EdgeDetailEvery after it are when the second and third read
	// at a setting are due, whatever they cost: what the first one found, of the
	// first capture after the change, does not stand for seconds.
	stretchSoon = 50 * time.Millisecond
)

// momentCarry is the moments read last, carried to the frames until the next
// read, and when that may be.
type momentCarry struct {
	of    []sample.Moments // by channel
	next  time.Time        // of another setting
	again time.Time        // of the same one
	on    bool             // somebody asks for them (instrument.LeaseMoments)
	early int              // the reads so far at this setting, or since somebody asks, up to the third
	turn  uint64           // the reads so far: each goes elsewhere in its quarter
}

// readMoments reads the moments of envelope f, which window w read, as read
// number read. No samples to be had leaves none.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021
func (c *HALCycle) readMoments(ctx context.Context, f *sample.Frame, w hal.Window, read uint64) {
	m := &c.moments
	m.of = m.of[:0]
	start := time.Now()
	defer func() {
		now := time.Now()
		took := now.Sub(start)
		m.next = now.Add(stretchHaste * took)
		switch m.early = min(m.early+1, 3); m.early {
		case 1:
			m.again = now.Add(stretchSoon)
		case 2:
			m.again = now.Add(EdgeDetailEvery)
		default:
			m.again = start.Add(max(stretchShare*took, EdgeDetailEvery))
		}
	}()
	raw, buckets := c.rawContent(), f.Len()/2
	if w.Span <= 0 || buckets == 0 || c.plan.Content != 0 && !c.plan.Content.Has(raw) {
		return
	}
	per := float64(w.Span) / float64(buckets)
	ws, whole := c.stretches(w, per, raw)
	if len(ws) == 0 {
		return
	}
	on := c.cur.Request().Channels
	groups := [][]int{on}
	if c.b.Readout().Limits().ChannelsPerWindow == 1 {
		groups = groups[:0]
		for _, ch := range on {
			groups = append(groups, []int{ch})
		}
	}
	for _, chans := range groups {
		fs := make([]*sample.Frame, len(ws))
		for i := range ws {
			ws[i].Channels, fs[i] = chans, &sample.Frame{}
		}
		if err := c.b.Readout().Read(ctx, hal.ReadRequest{Record: c.from, Windows: ws}, fs, c.reading); err != nil {
			return
		}
		for _, ch := range chans {
			if got, ok := momentsOf(f, fs, ws, w.StartSample, per, ch, whole); ok {
				for len(m.of) <= ch {
					m.of = append(m.of, sample.Moments{})
				}
				got.Read, got.Averaged = read, c.avg.on
				m.of[ch] = got
			}
		}
	}
}

// stretches are the windows readMoments reads of w, whose buckets are per
// samples: all of it (whole), or one in each part.
// TRLC-LINKS: REQ-DSO-021
func (c *HALCycle) stretches(w hal.Window, per float64, raw sample.Content) (ws []hal.Window, whole bool) {
	long, n := int64(stretchSamples), stretchWindows
	if raw == sample.RawDecimated {
		long /= 2
	}
	if w.Span <= long*stretchWindows {
		return []hal.Window{{Role: hal.Stretch, StartSample: w.StartSample, Span: w.Span, Want: raw}}, true
	}
	if most := c.b.Readout().Limits().MaxWindows; most > 0 {
		n = min(n, most)
	}
	c.moments.turn++
	room := float64(w.Span - long)
	for k := range n {
		// the golden ratio's multiples fill a part evenly, in step with no signal
		_, at := math.Modf(float64(c.moments.turn*stretchWindows+uint64(k)) * (math.Phi - 1))
		from := int64(math.Round(math.Floor((float64(k)+at)/float64(n)*room/per)*per)) - stretchLead
		ws = append(ws, hal.Window{Role: hal.Stretch, StartSample: w.StartSample + max(from, 0), Span: long, Want: raw})
	}
	return ws, false
}

// momentsOf is channel ch's moments, of the stretches fs that windows ws read
// of envelope f, which starts at sample start.
// TRLC-LINKS: REQ-DSO-021
func momentsOf(f *sample.Frame, fs []*sample.Frame, ws []hal.Window, start int64, per float64, ch int, whole bool) (sample.Moments, bool) {
	var e measure.EnvelopeMoments
	if !whole {
		if env := traceOf(f, ch); env == nil || !e.Begin(env, per) {
			return sample.Moments{}, false
		}
	}
	for i, g := range fs {
		t := traceOf(g, ch)
		if t == nil || int64(t.Valid) != ws[i].Span || g.Content != ws[i].Want {
			return sample.Moments{}, false // a short read is not conditioned
		}
		if whole {
			return measure.SampleMoments(t, g.Cond.Guard)
		}
		e.Add(t, int(ws[i].StartSample-start), g.Cond.Guard)
	}
	return e.Moments(), true
}

// traceOf is frame f's trace of channel ch; nil when it carries none.
// TRLC-LINKS: REQ-DSO-021
func traceOf(f *sample.Frame, ch int) *sample.Trace {
	for i := range f.Traces {
		if t := &f.Traces[i]; t.Ch == ch && !t.Unread {
			return t
		}
	}
	return nil
}
