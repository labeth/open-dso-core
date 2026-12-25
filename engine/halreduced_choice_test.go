package engine

import (
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/sample"
)

// reducedFake is the fake as a scope that reads its picture reduced, its
// screen span samples.
type reducedFake struct {
	*halfake.Board
	span int64
}

func (b reducedFake) Profile() hal.Profile {
	p := b.Board.Profile()
	p.RawAccess.WholeMost = 100_000
	return p
}

func (b reducedFake) Readout() hal.Readout { return reducedFakeReadout{b.Board.Readout(), b.span} }

type reducedFakeReadout struct {
	hal.Readout
	span int64
}

func (r reducedFakeReadout) ScreenWindow(q hal.ScreenRequest) (hal.Window, error) {
	w := hal.Window{Role: hal.Main, StartSample: -r.span / 2, Span: r.span}
	if q.Envelope {
		w.Points, w.Want = 4000, sample.PeakPairs
	}
	return w, nil
}

// The choice of samples or an envelope for a live picture, over every need
// of samples, on both sides of samplesAlways, just after samples were read
// and long after.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-012, REQ-DSO-1003
func TestLiveEnvelopeChoice(t *testing.T) {
	for _, screen := range []int{250_000, 250_001} {
		b := reducedFake{halfake.New(halfake.Config{Channels: 4}), int64(screen)}
		sr, ok := b.Readout().(hal.ScreenReader)
		if !ok {
			t.Fatal("the fake places no screen window")
		}
		q := hal.ScreenRequest{PosFrac: .5}
		deep := 4*screen > samplesAlways
		for bits := range 32 {
			lease, eres, avg, bode, recent := bits&1 != 0, bits&2 != 0, bits&4 != 0, bits&8 != 0, bits&16 != 0
			x := &HALCycle{b: b, cfg: HALConfig{Bode: NewBode()}, eresLen: 1}
			if lease {
				x.need.Samples = 1
			}
			if eres {
				x.eresLen = 5
			}
			x.avg.on = avg
			x.cfg.Bode.on.Store(bode)
			if recent {
				x.lastRaw = time.Now()
			}
			want := false
			switch {
			case eres, lease:
			case !avg && !bode:
				want = true
			case deep:
				want = avg || recent
			}
			if got := x.liveEnvelope(sr, q, 4); got != want {
				t.Errorf("%d samples a channel, lease %v eres %v average %v bode %v just read %v: envelope %v", screen, lease, eres, avg, bode, recent, got)
			}
		}
	}
	// a scope that states no limit keeps its rule: a lease, the filter or the
	// average
	b := envBoard{Board: newWholeBoard(false).Board}
	x := &HALCycle{b: b, eresLen: 1}
	sr, ok := b.Readout().(hal.ScreenReader)
	if !ok {
		t.Fatal("the fake places no screen window")
	}
	if !x.liveEnvelope(sr, hal.ScreenRequest{}, 4) {
		t.Error("a small scope's plain picture is not an envelope")
	} else if x.need.Samples = 1; x.liveEnvelope(sr, hal.ScreenRequest{}, 4) {
		t.Error("a small scope's lease got an envelope")
	}
	// the average is of samples there too, not of an envelope's extremes
	x.need.Samples, x.avg.on = 0, true
	if x.liveEnvelope(sr, hal.ScreenRequest{}, 4) {
		t.Error("a small scope averages an envelope")
	}
}
