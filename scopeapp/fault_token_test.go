// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"bytes"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/faults"
	"github.com/labeth/open-dso-core/instrument"
)

// A fault in the token's writer costs one token: the next pass writes, and the
// scope can end in order.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-1101
func TestAFaultInTheTokensWriterCostsOneToken(t *testing.T) {
	var fail atomic.Bool
	fail.Store(true)
	w := &tokenWriter{
		path: filepath.Join(t.TempDir(), "app.health"), logf: t.Logf, mark: func(string) {},
		h: health{
			snap: func() instrument.Stats {
				if fail.Swap(false) {
					panic("a fault in the counters")
				}
				return instrument.Stats{}
			},
			beats: func() uint64 { return 5 },
		},
	}
	stop := make(chan struct{})
	var loops sync.WaitGroup
	faults.Keeper{Logf: t.Logf}.Loop(&loops, "the health token's writer", stop, func() { w.run(stop) })
	waitFor(t, "token after the fault", func() bool { n, _ := token(w.path); return n > 0 })
	ended := make(chan struct{})
	go func() { defer close(ended); _ = w.ended(t.Context()) }()
	waitFor(t, "end", func() bool {
		select {
		case <-ended:
			return true
		default:
			return false
		}
	})
	close(stop)
	loops.Wait()
}

// faultyDisk fails once.
type faultyDisk struct {
	bytes.Buffer
	failed bool
}

func (d *faultyDisk) Write(b []byte) (int, error) {
	if !d.failed {
		d.failed = true
		panic("a fault in the disk")
	}
	return d.Buffer.Write(b)
}

// A fault as the log is written does not make the scope's end wait for a write
// that has ended.
// TRLC-LINKS: REQ-DSO-295, REQ-DSO-1101
func TestAFaultInTheLogIsNotWaitedFor(t *testing.T) {
	l := newLog(&faultyDisk{}, 0)
	l.Printf("a line")
	func() {
		defer func() { _ = recover() }()
		l.write()
	}()
	from := time.Now()
	if l.Flush(20 * time.Second); time.Since(from) > 10*time.Second {
		t.Error("the end of the log waits for a write that failed")
	}
}
