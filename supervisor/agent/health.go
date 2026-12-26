// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERVISOR-AGENT

package agent

import (
	"os"
	"sync"
	"time"
)

// healthWatcher implements the agent side of the spec 01 §4.2 health-file
// contract. The app writes/touches the token file at OTA_HEALTH_PATH; the
// watcher tracks *change*, not absolute mtime age, because the device clock
// is unreliable. Staleness is judged on a monotonic clock:
//
//   - first change after launch  => healthyOnce (the app reached >=3 coherent
//     frames; it must NOT write the token at launch, so seeing it change means
//     genuine capture)
//   - no change for > staleness while the process lives => stale => relaunch
//
// TRLC-LINKS: REQ-DSO-105
type healthWatcher struct {
	path string

	mu          sync.Mutex
	lastSig     healthSig
	lastChange  time.Time // monotonic
	healthyOnce bool
	started     time.Time
	lastPoll    time.Time // when the token was last looked at
	lastContent []byte
}

// pollMost is the time between two polls that counts against the app. The
// supervisor's loop polls every 500 ms; one that comes later was kept from the
// core itself (a unit busy as a whole), and the app no less.
const pollMost = time.Second

// healthSig is the token's stat identity; seen marks that it was read once.
// TRLC-LINKS: REQ-DSO-105
type healthSig struct {
	mod, size int64
	seen      bool
}

// TRLC-LINKS: REQ-DSO-105
func newHealthWatcher(path string) *healthWatcher {
	// Remove any stale token from a previous run: the first-report gate is
	// only meaningful if the file starts absent.
	_ = os.Remove(path)
	return &healthWatcher{path: path, started: time.Now()}
}

// poll checks the token once; call every ~500ms.
// TRLC-LINKS: REQ-DSO-105
func (h *healthWatcher) poll() {
	h.notePoll(time.Now())
	fi, err := os.Stat(h.path)
	if err != nil {
		return // not written yet (or removed)
	}
	sig := healthSig{fi.ModTime().UnixNano(), fi.Size(), true}
	// mtime granularity can be coarse; include a content sample so a same-
	// second rewrite still counts as a change.
	var buf [256]byte
	content := readPrefixInto(h.path, buf[:])
	h.mu.Lock()
	defer h.mu.Unlock()
	if sig != h.lastSig || string(content) != string(h.lastContent) {
		h.lastSig = sig
		h.lastContent = append(h.lastContent[:0], content...)
		h.lastChange = time.Now()
		h.healthyOnce = true
	}
}

// notePoll counts the time since the last poll against the token's age,
// pollMost at most.
// TRLC-LINKS: REQ-DSO-105
func (h *healthWatcher) notePoll(now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if gap := now.Sub(h.lastPoll); !h.lastPoll.IsZero() && gap > pollMost {
		h.lastChange = h.lastChange.Add(gap - pollMost)
	}
	h.lastPoll = now
}

// TRLC-LINKS: REQ-DSO-105
type healthStatus struct {
	HealthyOnce bool          `json:"healthy_once"`
	SinceChange time.Duration `json:"-"`
	SinceMS     int64         `json:"since_change_ms"`
	Token       string        `json:"token,omitempty"`
}

// TRLC-LINKS: REQ-DSO-105
func (h *healthWatcher) status() healthStatus {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := healthStatus{HealthyOnce: h.healthyOnce, Token: string(h.lastContent)}
	if h.healthyOnce {
		s.SinceChange = time.Since(h.lastChange).Truncate(time.Millisecond)
		s.SinceMS = s.SinceChange.Milliseconds()
	}
	return s
}

// verdict returns (healthy, reason). grace = deadline for the FIRST report;
// staleness = max quiet interval afterwards.
// TRLC-LINKS: REQ-DSO-105
func (h *healthWatcher) verdict(grace, staleness time.Duration) (bool, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.healthyOnce {
		if time.Since(h.started) > grace {
			return false, "no first health report within grace"
		}
		return true, "waiting first report"
	}
	if time.Since(h.lastChange) > staleness {
		return false, "health token stale"
	}
	return true, "ok"
}

// TRLC-LINKS: REQ-DSO-105
func readPrefixInto(path string, buf []byte) []byte {
	f, err := os.Open(path) //nolint:gosec // path is the configured health token
	if err != nil {
		return nil
	}
	m, _ := f.Read(buf) // a short or failed read is a changed or absent sample, judged as such
	_ = f.Close()       // read-only: a close error loses nothing
	return buf[:m]
}
