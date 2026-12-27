// ENGMODEL-OWNER-UNIT: FU-DSO-SETTINGS

package settings

import (
	"testing"
	"time"
)

// A poll with nothing changed: the saver's steady state, once a second.
// TRLC-LINKS: REQ-DSO-293
func BenchmarkSaverStepSteady(b *testing.B) {
	cur := Settings{Version: Version, TdivS: 1e-3}
	s := NewSaver(FileKV{}, FileKey, func() Settings { return cur }, nil)
	s.save = func(Settings) error { return nil }
	s.step()
	for b.Loop() {
		s.step()
	}
}

// TRLC-LINKS: REQ-DSO-072
func BenchmarkSlotPath(b *testing.B) {
	n := 0
	for b.Loop() {
		_ = SlotFile(n % 20)
		n++
	}
}

// The saver still saves a change once it settles, and a change back to the
// saved state needs no save.
// TRLC-LINKS: REQ-DSO-293
func TestSaverSavesOnlyASettledChange(t *testing.T) {
	cur := Settings{Version: Version, TdivS: 1e-3}
	now := time.Unix(0, 0)
	saves := 0
	s := NewSaver(FileKV{}, FileKey, func() Settings { return cur }, nil)
	s.save = func(Settings) error { saves++; return nil }
	s.now = func() time.Time { return now }
	s.step()
	cur.TdivS = 2e-3
	for range 5 {
		now = now.Add(time.Second)
		s.step()
	}
	if saves != 1 {
		t.Fatalf("%d saves after a settled change, want 1", saves)
	}
	cur.TdivS = 5e-3
	now = now.Add(time.Second)
	s.step()
	cur.TdivS = 2e-3
	for range 5 {
		now = now.Add(time.Second)
		s.step()
	}
	if saves != 1 {
		t.Fatalf("%d saves after changing back to the saved setup, want 1", saves)
	}
}

// The SDS1000CML+'s slot files are setup00.json to setup99.json.
// TRLC-LINKS: REQ-DSO-072
func TestSlotFileNames(t *testing.T) {
	for n, want := range map[int]string{0: "setup00.json", 7: "setup07.json", 19: "setup19.json", 123: "setup123.json"} {
		if got := SlotFile(n); got != want {
			t.Fatalf("slot %d: %s, want %s", n, got, want)
		}
	}
}

// A primed saver sees a change made before its first poll.
// TRLC-LINKS: REQ-DSO-293
func TestSaverPrimedSeesAnEarlyChange(t *testing.T) {
	cur := Settings{Version: Version, TdivS: 1e-3}
	now := time.Unix(0, 0)
	saves := 0
	s := NewSaver(FileKV{}, FileKey, func() Settings { return cur }, nil)
	s.save = func(Settings) error { saves++; return nil }
	s.now = func() time.Time { return now }
	s.Prime()
	cur.TdivS = 2e-3 // before the first poll
	for range 5 {
		now = now.Add(time.Second)
		s.step()
	}
	if saves != 1 {
		t.Fatalf("%d saves of a change made before the first poll, want 1", saves)
	}
}

// A setup that goes on changing is written every saveRest at the most, the last
// change too, and the end of the run writes what is still owed at once.
// TRLC-LINKS: REQ-DSO-293
func TestSaverLeavesTheDiskAlone(t *testing.T) {
	cur := Settings{Version: Version, TdivS: 1}
	now := time.Unix(0, 0)
	saves, disk := 0, Settings{}
	s := NewSaver(FileKV{}, FileKey, func() Settings { return cur }, nil)
	s.save = func(x Settings) error { saves++; disk = x; return nil }
	s.now = func() time.Time { return now }
	s.step()
	for i := range 600 { // ten minutes, a change every four seconds
		if i%4 == 0 {
			cur.TdivS++
		}
		now = now.Add(time.Second)
		s.step()
	}
	if saves > 61 || saves < 40 {
		t.Errorf("%d writes in ten minutes", saves)
	}
	cur.TdivS++
	s.Flush()
	if disk != cur {
		t.Error("the end did not write the last change")
	}
}

// While an activity has the scope on settings of its own the saver writes none
// of them, however long they stand, and the end writes the user's last.
// TRLC-LINKS: REQ-DSO-293
func TestSaverLeavesSettingsThatAreNotTheUsers(t *testing.T) {
	cur := Settings{Version: Version, TdivS: 1e-3}
	own, now := true, time.Unix(0, 0)
	var disk []float64
	s := NewSaver(FileKV{}, FileKey, func() Settings { return cur }, nil)
	s.save = func(x Settings) error { disk = append(disk, x.TdivS); return nil }
	s.now = func() time.Time { return now }
	s.While(func() bool { return own })
	step := func(n int) {
		for range n {
			now = now.Add(time.Second)
			s.step()
		}
	}
	step(1)
	cur.TdivS = 2e-3 // the user's, not yet written
	step(1)
	own, cur.TdivS = false, 5e-6
	step(60)
	if len(disk) != 0 {
		t.Fatalf("written while they were not the user's: %v", disk)
	}
	s.Flush()
	if len(disk) != 1 || disk[0] != 2e-3 {
		t.Fatalf("the end wrote %v, want the user's last 2e-3", disk)
	}
	own, cur.TdivS = true, 2e-3 // put back
	step(20)
	if len(disk) != 1 {
		t.Fatalf("written again: %v", disk)
	}
	cur.TdivS = 1e-6 // what AUTO found is the user's once it has ended
	step(4)
	if len(disk) != 2 || disk[1] != 1e-6 {
		t.Fatalf("written %v, want 1e-6 last", disk)
	}
}

// An activity that begins while the setup is being read makes it nobody's.
// TRLC-LINKS: REQ-DSO-293
func TestSaverSeesAnActivityBeginInTheRead(t *testing.T) {
	cur, own := Settings{Version: Version, TdivS: 1e-3}, true
	var disk []float64
	begin := false
	s := NewSaver(FileKV{}, FileKey, func() Settings {
		if begin {
			own, cur.TdivS = false, 5e-6
		}
		return cur
	}, nil)
	s.save = func(x Settings) error { disk = append(disk, x.TdivS); return nil }
	s.While(func() bool { return own })
	s.step()
	begin = true
	s.step()
	s.Flush()
	if len(disk) != 0 {
		t.Fatalf("written: %v", disk)
	}
}
