package instrument

import (
	"testing"
	"time"
)

// Leases that each read only their samples merge to a need that is all
// they read; one reader that is not makes the merged need not all.
// TRLC-LINKS: REQ-DSO-010
func TestRecordNeedEnoughMerges(t *testing.T) {
	m := New(State{}, nil)
	m.Lease("sample", RecordNeed{Samples: 8192, Enough: true}, time.Second)
	m.Lease("search", RecordNeed{Samples: 32768, Enough: true}, time.Second)
	if n := m.RecordNeed(); !n.Enough || n.Samples != 32768 {
		t.Fatalf("two quick looks merged to %+v", n)
	}
	m.Lease("spectrum", RecordNeed{Samples: 16384}, time.Second)
	if n := m.RecordNeed(); n.Enough || n.Samples != 32768 {
		t.Fatalf("with a spectrum: %+v", n)
	}
}
