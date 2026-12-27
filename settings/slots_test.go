// ENGMODEL-OWNER-UNIT: FU-DSO-SETTINGS

package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A saved slot recalls the setup it stored; an empty slot errors.
// TRLC-LINKS: REQ-DSO-072, REQ-DSO-089
func TestSlotsSaveRecall(t *testing.T) {
	cur := Settings{TdivS: 200e-6}
	var applied Settings
	s := Slots{KV: FileKV{Dir: t.TempDir()}, Key: SlotFile, Collect: func() Settings { return cur }, Apply: func(v Settings) { applied = v }}
	if err := s.SaveSetup(1); err != nil {
		t.Fatal(err)
	}
	cur.TdivS = 1e-3
	if err := s.RecallSetup(1); err != nil || applied.TdivS != 200e-6 {
		t.Fatalf("recall: %v, tdiv %g", err, applied.TdivS)
	}
	if err := s.RecallSetup(2); err == nil {
		t.Fatal("recalled an empty slot")
	}
}

// The screen saver is the instrument's: a saved setup, slot or named file,
// leaves it out, and recalling one that has it (written by hand) leaves the
// screen saver as it is. The settings file keeps it.
// TRLC-LINKS: REQ-DSO-221, REQ-DSO-072
func TestSetupsLeaveTheScreenSaver(t *testing.T) {
	cur := Settings{TdivS: 200e-6, Screen: Screen{Set: true, SaverMin: 5, OffMin: 30}}
	var applied Settings
	dir := t.TempDir()
	s := Slots{KV: FileKV{Dir: dir}, Key: SlotFile, Collect: func() Settings { return cur }, Apply: func(v Settings) { applied = v }}
	if err := s.SaveSetup(3); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSetupFile("bench.json"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"setup03.json", "bench.json"} {
		st, ok := LoadFile(filepath.Join(dir, name), nil)
		raw, _ := os.ReadFile(filepath.Join(dir, name))
		if !ok || st.Screen != (Screen{}) || strings.Contains(string(raw), "screen") {
			t.Fatalf("%s keeps the screen saver: %+v\n%s", name, st.Screen, raw)
		}
	}
	hand := Settings{TdivS: 1e-3, Screen: Screen{Set: true, SaverMin: 1, OffMin: 5}}
	if err := SaveFile(filepath.Join(dir, "setup04.json"), hand); err != nil {
		t.Fatal(err)
	}
	if err := s.RecallSetup(4); err != nil || applied.TdivS != 1e-3 || applied.Screen.Set {
		t.Fatalf("recall: %v, applied %+v", err, applied)
	}
	if err := s.RecallSetupFile("setup04.json"); err != nil || applied.Screen.Set {
		t.Fatalf("recall by name: %v, applied %+v", err, applied)
	}
	path := filepath.Join(dir, "scope-settings.json")
	if err := SaveFile(path, cur); err != nil {
		t.Fatal(err)
	}
	if st, ok := LoadFile(path, nil); !ok || st.Screen != cur.Screen {
		t.Fatalf("the settings file lost the screen saver: %+v", st.Screen)
	}
}

// A recall that fails says why: empty only for a slot with nothing in it; a
// damaged file and one that cannot be read are said, and nothing is applied.
// TRLC-LINKS: REQ-DSO-072, REQ-DSO-089
func TestARecallThatFailsSaysWhy(t *testing.T) {
	dir, applied := t.TempDir(), 0
	s := Slots{KV: FileKV{Dir: dir}, Key: SlotFile, Apply: func(Settings) { applied++ }}
	if err := os.WriteFile(filepath.Join(dir, SlotFile(2)), []byte("{ torn"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, SlotFile(3)), 0o700); err != nil { // reads as an error, not as absent
		t.Fatal(err)
	}
	for n, want := range map[int]string{1: "setup 1 is empty", 2: "setup 2 is damaged", 3: "setup 3 could not be read"} {
		if err := s.RecallSetup(n); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("setup %d: %v, want %q", n, err, want)
		}
	}
	if applied != 0 {
		t.Errorf("%d setups applied", applied)
	}
}
