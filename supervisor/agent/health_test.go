// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERVISOR-AGENT

package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TRLC-LINKS: REQ-DSO-105
func TestHealthWatcherFirstReportGate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.health")
	h := newHealthWatcher(path)

	// No token yet: healthy while within grace, unhealthy past it.
	if ok, _ := h.verdict(100*time.Millisecond, time.Second); !ok {
		t.Error("should be healthy within grace before first report")
	}
	h.started = time.Now().Add(-time.Second) // simulate grace elapsed
	if ok, why := h.verdict(100*time.Millisecond, time.Second); ok {
		t.Errorf("should be unhealthy after grace with no report; why=%q", why)
	}
}

// TRLC-LINKS: REQ-DSO-105
func TestHealthWatcherLivenessAndStaleness(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.health")
	h := newHealthWatcher(path)

	// App writes the token (first genuine capture).
	if err := os.WriteFile(path, []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.poll()
	if !h.status().HealthyOnce {
		t.Fatal("first token change should mark healthy_once")
	}
	if ok, _ := h.verdict(time.Second, 200*time.Millisecond); !ok {
		t.Error("fresh token should be healthy")
	}

	// Token goes stale (no change) past the staleness window.
	h.lastChange = time.Now().Add(-time.Second)
	if ok, why := h.verdict(time.Second, 200*time.Millisecond); ok {
		t.Errorf("stale token should be unhealthy; why=%q", why)
	}

	// App touches the token again with new content -> healthy again.
	if err := os.WriteFile(path, []byte("2"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.poll()
	if ok, _ := h.verdict(time.Second, 200*time.Millisecond); !ok {
		t.Error("re-touched token should be healthy again")
	}
}

// TRLC-LINKS: REQ-DSO-105
func TestHealthWatcherIgnoresPreexistingToken(t *testing.T) {
	// A token left from a previous run must be removed so the first-report
	// gate is meaningful (spec 01 §4.2: do not rubber-stamp a wedged boot).
	path := filepath.Join(t.TempDir(), "app.health")
	if err := os.WriteFile(path, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := newHealthWatcher(path)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("newHealthWatcher must remove a pre-existing token")
	}
	if h.status().HealthyOnce {
		t.Error("should not be healthy from a leftover token")
	}
}

// Time the supervisor itself was kept from the core does not age the token: a
// unit busy as a whole kept the app from it no less.
// TRLC-LINKS: REQ-DSO-105
func TestHealthWatcherOwnDelayIsNoStaleness(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.health")
	h := newHealthWatcher(path)
	if err := os.WriteFile(path, []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.poll()
	h.lastPoll, h.lastChange = time.Now().Add(-10*time.Second), time.Now().Add(-10*time.Second)
	h.poll()
	if ok, why := h.verdict(time.Second, 3*time.Second); !ok {
		t.Errorf("one late poll condemns the app: %s", why)
	}
	h.lastPoll, h.lastChange = time.Now(), time.Now().Add(-4*time.Second)
	h.poll()
	if ok, _ := h.verdict(time.Second, 3*time.Second); ok {
		t.Error("a token stale over timely polls is taken as fresh")
	}
}

// The status names milliseconds and gives them.
// TRLC-LINKS: REQ-DSO-105
func TestHealthStatusIsInMilliseconds(t *testing.T) {
	h := newHealthWatcher(filepath.Join(t.TempDir(), "app.health"))
	h.healthyOnce, h.lastChange = true, time.Now().Add(-1500*time.Millisecond)
	raw, err := json.Marshal(h.status())
	if err != nil {
		t.Fatal(err)
	}
	var st map[string]any
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	if ms, _ := st["since_change_ms"].(float64); ms < 1500 || ms > 60000 {
		t.Errorf("1.5 s is %v in %s", st["since_change_ms"], raw)
	}
}
