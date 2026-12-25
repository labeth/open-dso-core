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

// A setting made during AUTO or a search for a bus ends it and stands, from
// the panel, a remote and the page alike. Each scope's app holds its own SCPI
// to it too.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-162, REQ-DSO-212, REQ-DSO-223
func TestASettingEndsAuto(t *testing.T) {
	for _, scope := range []string{"open-sds1000cml", "open-sds800xhd"} {
		raw, err := os.ReadFile(filepath.Join("testdata", "compositions", scope+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var fx struct{ Profile, Demo string }
		if err := json.Unmarshal(raw, &fx); err != nil {
			t.Fatal(err)
		}
		t.Run(scope, func(t *testing.T) { demotest.SettingsEndAuto(t, []byte(fx.Profile), []byte(fx.Demo), nil) })
	}
}
