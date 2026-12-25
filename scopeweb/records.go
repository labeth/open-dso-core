// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEWEB

package scopeweb

import (
	"bytes"
	"context"
	"errors"
	"time"

	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/webserver"
	"github.com/labeth/open-dso-core/webserver/wire"
)

// recordMin is the fewest samples a record served holds.
const recordMin = 1024

// Records takes whole sampled records: from the engine's record lease
// where it has one, else from the frames as they come.
// TRLC-LINKS: REQ-DSO-280
func (s *Scope) Records() (webserver.Records, bool) {
	return records{s}, s.cfg.Parts.RecordLease != nil || s.cfg.Board != nil
}

// records takes whole sampled records of every channel (the BUS Visual
// view: the live frames carry a screen's few thousand values, a record the
// memory's).
type records struct{ s *Scope }

// Take waits for a record captured after the call (the one in flight then
// may be of the screen before), sampled — no envelope — every sampleS or
// finer, leasing the engine's record samples meanwhile where it has the
// lease. A record that does not come is refused with why: the scope's
// state, not the server, keeps it.
// TRLC-LINKS: REQ-DSO-280
func (rs records) Take(ctx context.Context, want float64, wait time.Duration) (wire.Record, error) {
	s := rs.s
	lease := s.cfg.Parts.RecordLease
	var start uint64
	s.cfg.Frames.WithFrame(func(f *sample.Frame) {
		if f != nil {
			start = f.Seq
		}
	})
	deadline := time.Now().Add(wait)
	var rec wire.Record
	var scaleOff, scaleVpc [2]float64
	got := false
	renewed := time.Time{}
	for !got && time.Now().Before(deadline) && ctx.Err() == nil {
		if lease != nil && time.Since(renewed) > time.Second {
			lease(want, 3*time.Second)
			renewed = time.Now()
		}
		var liveOff, liveVpc [2]float64
		if s.twoChannel8() {
			liveOff, liveVpc = s.scales().Scales() // not under the fan-out's lock
		}
		s.cfg.Frames.WithFrame(func(f *sample.Frame) {
			if f == nil || f.Seq <= start+1 || f.Flags.Has(sample.Envelope) || f.Content == sample.PeakPairs || !(f.SampleS > 0) || f.SampleS > want*1.01 {
				return
			}
			if rec, got = s.recordOf(f); got && s.twoChannel8() {
				scaleOff, scaleVpc = s.taken(f, liveOff, liveVpc)
			}
		})
		if !got {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if !got {
		if _, running, _ := s.scales().Position(); !running {
			return wire.Record{}, errors.New("the scope is stopped: it captures no record (Run it)")
		}
		return wire.Record{}, errors.New("no record sampled that finely came in time: a waiting or streaming scope captures none, and the memory bounds the record (a slower timebase at this rate does not fit)")
	}
	if s.twoChannel8() {
		rec.Off, rec.Vpc = scaleOff, scaleVpc
	}
	return rec, nil
}

// recordOf is frame f's record: a two-channel 8-bit scope's two
// channels in C1 and C2, any other scope's every channel on the
// 8-bit view with its own scale. A record in the scope's record memory is held
// there, not copied (wire.Record.Release). False when it holds too few samples.
// TRLC-LINKS: REQ-DSO-280
func (s *Scope) recordOf(f *sample.Frame) (wire.Record, bool) {
	rec := wire.Record{Seq: f.Seq, SampleS: f.SampleS, TdivS: f.Snapshot.TdivS}
	codes := bytes.Clone
	if f.Lasting || f.Store.Held() {
		codes = func(c []byte) []byte { return c }
	}
	fill := manyInto
	if s.twoChannel8() {
		fill = twoInto
	}
	if !fill(&rec, f, codes) {
		return rec, false
	}
	if f.Lasting || f.Store.Held() {
		held := &sample.Frame{}
		held.KeepFor(f, sample.HeldByPage)
		rec.Release = held.Release
	}
	return rec, true
}

// twoInto puts a two-channel 8-bit scope's record in rec, its samples through
// codes. False when it holds too few.
// TRLC-LINKS: REQ-DSO-280
func twoInto(rec *wire.Record, f *sample.Frame, codes func([]byte) []byte) bool {
	n := f.Len()
	var c [2][]byte
	for ch := range c {
		if ch < len(f.Traces) && f.Traces[ch].Absent() {
			c[ch] = sample.FlatLine(n)
			continue
		}
		c[ch] = lineCodes(f, ch)
		n = min(n, len(c[ch]))
	}
	if n < recordMin {
		return false
	}
	rec.C1, rec.C2 = codes(c[0][:n]), codes(c[1][:n])
	return true
}

// manyInto is twoInto for any other scope: every channel with its own scale.
// TRLC-LINKS: REQ-DSO-280
func manyInto(rec *wire.Record, f *sample.Frame, codes func([]byte) []byte) bool {
	if len(f.Traces) == 0 || f.Len() < recordMin {
		return false
	}
	for i := range f.Traces {
		t := &f.Traces[i]
		if t.Unread {
			continue
		}
		v := t.View8()
		if len(v) < recordMin {
			return false
		}
		vpc, off := view8Scale(t)
		if t.Format.Storage != sample.U16 { // View8 of a wider converter's is its own
			v = codes(v)
		}
		rec.Chans = append(rec.Chans, wire.RecordChan{Ch: t.Ch, Codes: v, Vpc: vpc, Off: off})
	}
	return true
}
