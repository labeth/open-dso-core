// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERVISOR-AGENT

package agent

import (
	"encoding/json"
	"os"
	"sync"

	"github.com/labeth/open-dso-core/supervisor/slots"
)

// State is the persisted agent state on the USB stick. TakenOver is written
// BEFORE the factory kill: if the agent dies mid-takeover, its respawned
// successor must immediately re-acquire the watchdog (an unserviced watchdog
// warm-resets the SoC and drops the USB/OTA path — spec 01 §4.1).
// TRLC-LINKS: REQ-DSO-104
type State struct {
	TakenOver    bool `json:"taken_over"`
	AutoTakeover bool `json:"auto_takeover"`
}

// TRLC-LINKS: REQ-DSO-104
type stateFile struct {
	mu   sync.Mutex
	path string
	s    State
	// disk is what the file is known to hold (loaded or last written), so a
	// no-change update skips an fsync'd rewrite on the stick; nil when that is
	// not known: there is no file that reads, or a write of it failed. The
	// agent is the file's only writer.
	disk *State
}

// TRLC-LINKS: REQ-DSO-104
func loadState(path string) *stateFile {
	sf := &stateFile{path: path}
	if b, err := os.ReadFile(path); err == nil { //nolint:gosec // path is the configured state file
		if json.Unmarshal(b, &sf.s) == nil {
			disk := sf.s
			sf.disk = &disk
		}
	}
	return sf
}

// TRLC-LINKS: REQ-DSO-104
func (sf *stateFile) get() State {
	sf.mu.Lock()
	defer sf.mu.Unlock()
	return sf.s
}

// update applies fn and persists the result. A write that fails leaves the
// state as it was: the agent acts on the state it has (the supervisor
// reclaims the bus once taken over), so a taken_over the stick does not hold
// must not be acted on - the watchdog would go unpetted after a takeover
// that reported failure.
// TRLC-LINKS: REQ-DSO-104
func (sf *stateFile) update(fn func(*State)) error {
	sf.mu.Lock()
	defer sf.mu.Unlock()
	next := sf.s
	fn(&next)
	if sf.disk != nil && next == *sf.disk {
		sf.s = next
		return nil
	}
	if err := sf.write(next); err != nil {
		sf.disk = nil
		return err
	}
	sf.s, sf.disk = next, &next
	return nil
}

// write persists s durably (slots.WriteText).
//
// The state lives on the VFAT stick, and the operator's next step after
// `untakeover` is often a mains power cycle a few seconds later -- without
// the sync the write sits in the page cache (default 30 s writeback) and the
// OLD state boots (the agent comes back taken_over=true and kills the factory
// app).
// TRLC-LINKS: REQ-DSO-104
func (sf *stateFile) write(s State) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return slots.WriteText(sf.path, string(b)+"\n")
}
