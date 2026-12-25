// ENGMODEL-OWNER-UNIT: FU-DSO-SETTINGS

package settings

import (
	"bytes"
	"sync"
	"testing"
)

// Saves of one key at once leave one of the values whole.
// TRLC-LINKS: REQ-DSO-089
func TestSavesAtOnceLeaveAWholeFile(t *testing.T) {
	kv := FileKV{Dir: t.TempDir()}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for range 10 {
				if err := kv.Put("k", bytes.Repeat([]byte{byte('a' + i)}, 4096*(i+1))); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	b, _ := kv.Get("k")
	if len(b) == 0 || len(b) != 4096*int(b[0]-'a'+1) || len(bytes.Trim(b, string(b[:1]))) != 0 {
		t.Errorf("%d bytes, from %q", len(b), b[:min(len(b), 8)])
	}
}
