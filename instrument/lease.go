// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT

package instrument

import (
	"math"
	"time"
)

// RecordNeed is what a reader of live frames needs of their records beyond
// what the scope picks for the screen: a bus search, an FFT, an eye diagram
// or a bus decode reads samples, not the screen's points. The owner asks the
// board for the deepest of the needs leased now; none is a setting, so none
// is saved or reported as the instrument's state.
type RecordNeed struct {
	// Samples is the least samples across the screen (0: the scope's).
	Samples int
	// SampleS is the coarsest sample interval (0: none asked); the owner
	// turns it into samples across the screen at the timebase set.
	SampleS float64
	// FullRate asks for every converter sample, as deep as a record goes.
	FullRate bool
	// Enough says Samples (or SampleS) is all the reader reads (a bus search's quick
	// look, autoset): a record decimated to about Samples a screen serves
	// it as well as a deeper one, read sooner. Merged, it holds while every
	// lease says it.
	Enough bool
	// Turns says that the reader takes one record at a time, any at its need,
	// and leases again before each: the owner may give it records in turns
	// (RecordNeeds) and the scope's own between.
	Turns bool
}

// merge is the need that serves both n and o.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-010
func (n RecordNeed) merge(o RecordNeed) RecordNeed {
	if n == (RecordNeed{}) {
		return o
	}
	n.Enough, n.Turns = n.Enough && o.Enough, n.Turns && o.Turns
	n.Samples = max(n.Samples, o.Samples)
	if o.SampleS > 0 && (n.SampleS <= 0 || o.SampleS < n.SampleS) {
		n.SampleS = o.SampleS
	}
	n.FullRate = n.FullRate || o.FullRate
	return n
}

// lease is one holder's need and when it ends.
type lease struct {
	need RecordNeed
	at   time.Time // when it was asked for
	end  time.Time
}

// maxLease bounds a lease: a holder renews it while it reads, so a holder
// gone (a closed page) cannot keep deep records on.
const maxLease = 10 * time.Second

// Lease asks for records serving n for d from now as holder, replacing
// holder's earlier lease; d <= 0 ends it. A holder renews it while it
// reads.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-010
func (m *Model) Lease(holder string, n RecordNeed, d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d <= 0 {
		delete(m.leases, holder)
		return
	}
	if m.leases == nil {
		m.leases = map[string]lease{}
	}
	now := time.Now()
	m.leases[holder] = lease{need: n, at: now, end: now.Add(min(d, maxLease))}
}

// RecordNeed is the need of every lease current now.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-010
func (m *Model) RecordNeed() RecordNeed {
	_, all, _ := m.RecordNeeds()
	return all
}

// RecordNeeds is the need of every lease current now (all), that of those which
// take no turns (others), and when a reader in turns last asked for a record
// (OWNER); asked is zero when none does.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-010
func (m *Model) RecordNeeds() (others, all RecordNeed, asked time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for h, l := range m.leases {
		if !now.Before(l.end) {
			delete(m.leases, h)
			continue
		}
		n := l.need
		if n.Turns {
			n.Turns = false
			if l.at.After(asked) {
				asked = l.at
			}
		} else {
			others = others.merge(n)
		}
		all = all.merge(n)
	}
	return others, all, asked
}

// ViewSurfaces is how many surfaces lease view windows (engine.ViewSurfaces:
// the scope's zoom, the web page's).
const ViewSurfaces = 2

// ViewWindow is a surface's view window request: the stretch A..B, in
// screen widths from the trigger (the screen's middle on an untriggered
// frame), shown over Cols display columns.
type ViewWindow struct {
	A, B float64
	Cols int
}

// viewLease is a surface's request and until when it holds.
type viewLease struct {
	w   ViewWindow
	end time.Time
}

// LeaseView asks, for surface s, for the stretch w of the live frames at
// full detail for d from now (the owner reads it beside each live
// envelope); d <= 0, an empty stretch or fewer than two columns end the
// request. A surface's newest request wins.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021
func (m *Model) LeaseView(s int, w ViewWindow, d time.Duration) {
	if s < 0 || s >= ViewSurfaces {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if d <= 0 || !(w.B > w.A) || math.IsInf(w.B-w.A, 0) || w.Cols < 2 {
		m.views[s] = viewLease{}
		return
	}
	m.views[s] = viewLease{w: w, end: time.Now().Add(min(d, maxLease))}
}

// ViewLease is surface s's current view window request (OWNER); false when
// none holds.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021
func (m *Model) ViewLease(s int) (ViewWindow, bool) {
	if s < 0 || s >= ViewSurfaces {
		return ViewWindow{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	v := m.views[s]
	if v.end.IsZero() || !time.Now().Before(v.end) {
		return ViewWindow{}, false
	}
	return v.w, true
}
