package simdemo_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/simdemo/demotest"
)

// AUTO in Bus names every protocol of the catalog on each scope's composition,
// whether its captures come ten a second or two seconds apart.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223, REQ-DSO-256
func TestAutoNamesEveryProtocol(t *testing.T) {
	for _, x := range []struct {
		scope string
		pace  time.Duration
	}{
		{"open-sds1000cml", 100 * time.Millisecond},
		{"open-sds1000cml", 2 * time.Second},
		{"open-sds800xhd", 100 * time.Millisecond},
		{"open-sds800xhd", 2 * time.Second}, // as its app under the container's emulated ARM on a loaded computer
	} {
		if testing.Short() && x.pace > time.Second {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("testdata", "compositions", x.scope+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var fx struct{ Profile, Demo string }
		if err := json.Unmarshal(raw, &fx); err != nil {
			t.Fatal(err)
		}
		t.Run(x.scope, func(t *testing.T) { demotest.AutoNames(t, []byte(fx.Profile), []byte(fx.Demo), x.pace) })
	}
}
