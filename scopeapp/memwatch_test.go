// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"testing"
	"time"
)

// The watch gives memory back once the kernel runs low, not at every look,
// and stays short until there is enough again.
// TRLC-LINKS: REQ-DSO-295
func TestTheMemoryWatchBacksOff(t *testing.T) {
	var free, garbage uint64
	known, given := true, 0
	m := &memWatch{free: func() (uint64, bool) { return free, known }, giveUp: func() { given++; free += garbage }}
	at := time.Now()
	for i, c := range []struct {
		free  uint64
		after time.Duration
		short bool
		given int
	}{
		{20 << 20, 0, false, 0},
		{10 << 20, time.Second, false, 0}, // between the marks: as before
		{7 << 20, time.Second, true, 1},
		{2 << 20, time.Second, true, 1}, // it has just collected
		{10 << 20, 3 * time.Second, true, 2},
		{13 << 20, time.Second, false, 2},
	} {
		at, free = at.Add(c.after), c.free
		m.look(at)
		if m.Short() != c.short || given != c.given {
			t.Errorf("look %d at %d MB: short %v, %d collections; want %v, %d", i, c.free>>20, m.Short(), given, c.short, c.given)
		}
	}
	// garbage alone is no shortage: it is collected before anyone is refused
	at, free, garbage = at.Add(time.Hour), 7<<20, 20<<20
	if m.look(at); m.Short() || given != 3 {
		t.Errorf("short %v after %d collections with garbage to collect", m.Short(), given)
	}
	free, known = 0, false
	m.look(at.Add(time.Hour))
	if m.Short() {
		t.Error("short where the free memory is not known")
	}
}

// Short of memory the scope keeps less, before the garbage is collected, and has
// it back only once there was enough for a while.
// TRLC-LINKS: REQ-DSO-295
func TestTheMemoryWatchHasTheScopeKeepLess(t *testing.T) {
	free, lean, at := uint64(7<<20), false, time.Now()
	m := &memWatch{
		free: func() (uint64, bool) { return free, true },
		lean: func(on bool) { lean = on },
		giveUp: func() {
			if free += 10 << 20; !lean {
				t.Error("collected before anything was given up")
			}
		},
	}
	for i, c := range []struct {
		after time.Duration
		lean  bool
	}{{0, true}, {time.Second, true}, {leanRest, false}} {
		at = at.Add(c.after)
		if m.look(at); lean != c.lean {
			t.Errorf("look %d: lean %v", i, lean)
		}
	}
}

// TRLC-LINKS: REQ-DSO-295
func TestMemFreeOfAMeminfo(t *testing.T) {
	for _, c := range []struct {
		cache, mapped, shared string
		want                  uint64
	}{
		{"18160", "16000", "2160", 1468},  // the programs' code: not to be had
		{"60000", "16000", "2000", 43468}, // a saved file's pages are
		{"100", "16000", "0", 1468},
	} {
		doc := "MemTotal:  125436 kB\nMemFree:  1468 kB\nCached:  " + c.cache + " kB\nMapped: " + c.mapped + " kB\nShmem: " + c.shared + " kB\n"
		if n, ok := memFree([]byte(doc)); !ok || n != c.want<<10 {
			t.Errorf("cache %s, mapped %s: %d kB, %v; want %d", c.cache, c.mapped, n>>10, ok, c.want)
		}
	}
	if _, ok := memFree([]byte("nothing here\n")); ok {
		t.Error("a free memory out of nothing")
	}
}
