// ENGMODEL-OWNER-UNIT: FU-DSO-SETTINGS

package settings

import (
	"testing"
	"time"
)

// A reference stored between the last poll and the stop is stored.
// TRLC-LINKS: REQ-DSO-138
func TestAReferenceStoredAtTheStopIsKept(t *testing.T) {
	kv, src, stop, done := &refsKV{}, &refsSrc{}, make(chan struct{}), make(chan struct{})
	go func() { WatchRefs(kv, src, time.Hour, stop, t.Logf); close(done) }()
	time.Sleep(50 * time.Millisecond) // it has read the count
	src.refs.Slots[0] = RefSlot{Has: true, Cols: [][]byte{{1}}, VdivV: []float64{1}}
	src.gen.Add(1)
	close(stop)
	<-done
	if r, ok := LoadRefs(kv, t.Logf); !ok || !r.Slots[0].Has {
		t.Error("the reference is lost")
	}
}
