// ENGMODEL-OWNER-UNIT: FU-DSO-SETTINGS

package settings

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strconv"

	"github.com/labeth/open-dso-core/hal"
)

// Slots is numbered setup memory (SCPI *SAV/*RCL, the panel's SAVE/RECALL)
// in a scope's setups store, so saved setups survive a restart. Collect and
// Apply are the same paths the boot restore and the saver use. Key names
// slot n in the store (nil: its number, "1"); a named setup (SCPI STPN) is
// stored under its file name where the store keeps names.
// TRLC-LINKS: REQ-DSO-072, REQ-DSO-089
type Slots struct {
	KV      hal.KV
	Key     func(n int) string
	Collect func() Settings
	Apply   func(Settings)
}

// SlotFile is the SDS1000CML+'s slot n: setup03.json beside the settings
// file.
// TRLC-LINKS: REQ-DSO-072, REQ-DSO-089
func SlotFile(n int) string {
	d := strconv.Itoa(n)
	if n >= 0 && n < 10 {
		d = "0" + d
	}
	return "setup" + d + ".json"
}

// key is slot n's key.
// TRLC-LINKS: REQ-DSO-072, REQ-DSO-089
func (s Slots) key(n int) string {
	if s.Key == nil {
		return strconv.Itoa(n)
	}
	return s.Key(n)
}

// SaveSetup stores the current setup in slot n.
// TRLC-LINKS: REQ-DSO-072, REQ-DSO-089
func (s Slots) SaveSetup(n int) error { return s.SetupWriter(n)() }

// SetupWriter takes the current setup now; the function returned stores it in
// slot n, which takes a stick's time.
// TRLC-LINKS: REQ-DSO-072, REQ-DSO-089
func (s Slots) SetupWriter(n int) func() error {
	if s.Collect == nil {
		return func() error { return errors.New("setup memory unavailable") }
	}
	st := s.setup()
	return func() error {
		err := Save(s.KV, s.key(n), st)
		if errors.Is(err, ErrNewer) {
			return fmt.Errorf("setup slot %d is kept: %w", n, err)
		}
		return err
	}
}

// RecallSetup applies the setup stored in slot n; an empty slot is an error.
// TRLC-LINKS: REQ-DSO-072, REQ-DSO-089
func (s Slots) RecallSetup(n int) error {
	return s.recall(s.key(n), "setup "+strconv.Itoa(n), fmt.Sprintf("setup %d is empty", n))
}

// recall applies the setup under key, or says why name cannot be: none is the
// reason where nothing is stored, and only there.
// TRLC-LINKS: REQ-DSO-072, REQ-DSO-089
func (s Slots) recall(key, name, none string) error {
	if s.Apply == nil || s.KV == nil {
		return errors.New("setup memory unavailable")
	}
	raw, err := s.raw(key)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return errors.New(none)
	case err != nil:
		return fmt.Errorf("%s could not be read: %w", name, err)
	}
	st, err := Parse(raw)
	if errors.Is(err, ErrNewer) { // it stays as it is for that version
		return fmt.Errorf("%s was %w", name, err)
	}
	if err != nil {
		keepBad(s.KV, key, raw, func(string, ...any) {})
		return fmt.Errorf("%s is damaged or of another version: %w", name, err)
	}
	st.Screen = Screen{} // the screen saver is the instrument's
	s.Apply(st)
	return nil
}

// raw is what is stored under key, fs.ErrNotExist where nothing is.
// TRLC-LINKS: REQ-DSO-089
func (s Slots) raw(key string) ([]byte, error) {
	if r, ok := s.KV.(reader); ok {
		return r.Read(key)
	}
	if b, ok := s.KV.Get(key); ok {
		return b, nil
	}
	return nil, fs.ErrNotExist
}

// CurrentSetup is the setup a save would write now (the panel's Save/Recall
// lamp compares it with the one last saved or recalled).
// TRLC-LINKS: REQ-DSO-136
func (s Slots) CurrentSetup() Settings {
	if s.Collect == nil {
		return Settings{}
	}
	return s.setup()
}

// setup is the current setup as a setup memory keeps it: without the
// instrument's screen saver.
// TRLC-LINKS: REQ-DSO-221
func (s Slots) setup() Settings {
	st := s.Collect()
	st.Screen = Screen{}
	return st
}

// PeekSetup reads slot n without applying it (the panel's FILE rows show
// what each slot holds).
// TRLC-LINKS: REQ-DSO-072, REQ-DSO-089
func (s Slots) PeekSetup(n int) (Settings, bool) {
	return Load(s.KV, s.key(n), nil)
}

// SaveSetupFile stores the current setup as a named file (SCPI STPN). The
// name is a bare file name the caller has validated.
// TRLC-LINKS: REQ-DSO-072, REQ-DSO-089
func (s Slots) SaveSetupFile(name string) error {
	return s.SetupFileWriter(name)()
}

// SetupFileWriter is SetupWriter for a named file.
// TRLC-LINKS: REQ-DSO-072, REQ-DSO-089
func (s Slots) SetupFileWriter(name string) func() error {
	if s.Collect == nil || name != filepath.Base(name) {
		return func() error { return errors.New("setup file unavailable") }
	}
	st := s.setup()
	return func() error {
		err := Save(s.KV, name, st)
		if errors.Is(err, ErrNewer) {
			return fmt.Errorf("setup file %s is kept: %w", name, err)
		}
		return err
	}
}

// RecallSetupFile applies a setup file stored by SaveSetupFile (SCPI RCPN).
// TRLC-LINKS: REQ-DSO-072, REQ-DSO-089
func (s Slots) RecallSetupFile(name string) error {
	if name != filepath.Base(name) {
		return errors.New("setup file unavailable")
	}
	return s.recall(name, "setup file "+name, "no setup file "+name)
}
