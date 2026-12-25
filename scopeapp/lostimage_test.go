// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
)

// lostImageBoard is a board with two FPGA images; while dead no load works.
type lostImageBoard struct {
	tokenBoard
	im *lostImages
}

type lostImages struct {
	mu            sync.Mutex
	want, current string
	dead          bool
	loads         int
}

// TRLC-LINKS: REQ-DSO-231, REQ-DSO-304
func (b lostImageBoard) Images() (hal.Images, bool) { return b.im, true }

// TRLC-LINKS: REQ-DSO-231, REQ-DSO-304
func (im *lostImages) Provides() []hal.ImageSet {
	return []hal.ImageSet{{Name: "general", Features: []string{"general"}}, {Name: "qualifier", Features: []string{"qualify"}}}
}

// TRLC-LINKS: REQ-DSO-231, REQ-DSO-304
func (im *lostImages) Current() hal.ImageSet {
	im.mu.Lock()
	defer im.mu.Unlock()
	return hal.ImageSet{Name: im.current, Features: []string{im.current}}
}

// TRLC-LINKS: REQ-DSO-231, REQ-DSO-304
func (im *lostImages) Choose(hal.TriggerSpec, bool) []string {
	im.mu.Lock()
	defer im.mu.Unlock()
	return []string{im.want}
}

// TRLC-LINKS: REQ-DSO-231, REQ-DSO-304
func (im *lostImages) Load(_ context.Context, f []string) error {
	im.mu.Lock()
	defer im.mu.Unlock()
	im.loads++
	if im.dead {
		return errors.New("the load failed")
	}
	im.current = "general"
	if len(f) > 0 {
		im.current = f[0]
	}
	return nil
}

// An FPGA without an image is told as captures that do not come, not as a scope
// that is held up, through the pauses between its loads too; the notice goes and
// captures come once a load works.
// TRLC-LINKS: REQ-DSO-231, REQ-DSO-294, REQ-DSO-304
func TestALostImageIsToldAsNoCaptures(t *testing.T) {
	im := &lostImages{want: "general", current: "general"}
	b := lostImageBoard{tokenBoard{quietBoard{halfake.New(halfake.Config{})}, filepath.Join(t.TempDir(), "app.health")}, im}
	var mu sync.Mutex
	var log []string
	env, stop, ended := startScope(t, b, nil, func(f string, _ ...any) {
		mu.Lock()
		defer mu.Unlock()
		log = append(log, f)
	})
	waitFor(t, "a capture", func() bool { return env.Model.Snapshot().Published > 0 })
	im.mu.Lock()
	im.want, im.dead = "qualify", true
	im.mu.Unlock()
	env.Model.SetZones([]instrument.Zone{{DtLoS: -1e-6, DtHiS: 1e-6, VLo: -1, VHi: 1}})
	env.Model.SetZoneMode(instrument.ZoneTrigger)
	told := false
	for end := time.Now().Add(time.Minute); ; time.Sleep(5 * time.Millisecond) {
		st := env.Model.Snapshot()
		if st.Notice == noticeStands {
			t.Fatal("a lost image is told as a scope that is held up")
		}
		if told && !st.CaptureFault {
			t.Fatal("the notice goes while the image is still lost")
		}
		told = told || st.CaptureFault && st.Notice == noticeFailing
		im.mu.Lock()
		loads := im.loads
		im.mu.Unlock()
		if told && loads >= 8 { // the fourth round, two loads each: its pause is the longest yet
			break
		}
		if time.Now().After(end) {
			t.Fatalf("after a minute and %d loads the scope says %q", loads, st.Notice)
		}
	}
	n := env.Model.Snapshot().Published
	im.mu.Lock()
	im.dead = false
	im.mu.Unlock()
	for end := time.Now().Add(time.Minute); ; time.Sleep(5 * time.Millisecond) {
		if st := env.Model.Snapshot(); !st.CaptureFault && st.Notice == "" && st.Published > n {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the image loads again, and no captures come")
		}
	}
	stop()
	if err := ended(); err != nil {
		t.Error(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if s := strings.Join(log, "\n"); strings.Contains(s, "stands still in") {
		t.Error("the loop is said to stand still")
	}
}
