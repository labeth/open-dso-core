// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"testing"
	"time"

	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/webserver"
)

// The panel comes first, a page open or not: while it falls behind the
// engine's frames on a busy core the engine is paced (to 20 frames a second at
// most), and the pace comes off once the display keeps up.
// TRLC-LINKS: REQ-DSO-168
func TestDisplayGovPace(t *testing.T) {
	run := func(fps float64) instrument.Stats { return instrument.Stats{Running: true, FPS: fps} }
	g := newDisplayGov()
	for _, c := range []struct {
		what           string
		fps, lcd, busy float64
		drawing        bool
		want           time.Duration
	}{
		{"behind a busy engine", 40, 20, 0.99, true, longestPace},
		{"keeping up", 45, 45, 0.99, true, 0},
		{"behind a busy engine", 55, 15, 0.99, true, longestPace},
		{"the core waiting", 31, 20, 0.70, true, 0},
		{"behind a busy engine", 55, 15, 0.99, true, longestPace},
		{"screen off or saver: it draws nothing on purpose", 60, 0, 0.99, false, 0},
	} {
		for range 200 {
			g.step(run(c.fps), c.lcd, c.busy, c.drawing)
		}
		if g.pace != c.want {
			t.Fatalf("%s: pace %v, want %v", c.what, g.pace, c.want)
		}
	}
	g.step(run(55), 15, 0.99, true)
	g.step(instrument.Stats{}, 0, 1, true)
	if *g != *newDisplayGov() {
		t.Fatalf("stopped: %+v", *g)
	}
	if longestPace > time.Second/20 {
		t.Fatalf("paced below 20 Hz: %v", longestPace)
	}
}

// On a busy core a page gets a frame for every second picture, between 10 and
// 25 a second; a core with time to spare, or no pictures to draw, gives it 25.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-163
func TestDisplayGovPage(t *testing.T) {
	st := instrument.Stats{Running: true, FPS: 45}
	for _, c := range []struct {
		lcd, busy float64
		drawing   bool
		want      time.Duration
	}{
		{40, 0.99, true, 50 * time.Millisecond},
		{25, 0.99, true, 80 * time.Millisecond},
		{52, 0.99, true, webserver.FramePace},
		{8, 0.99, true, slowestPage},
		{0, 0.99, true, slowestPage},
		{8, 0.50, true, webserver.FramePace},
		{0, 0.99, false, webserver.FramePace},
	} {
		g := newDisplayGov()
		for range 100 {
			g.step(st, c.lcd, c.busy, c.drawing)
		}
		if d := g.page - c.want; d < -time.Millisecond || d > time.Millisecond {
			t.Errorf("%v pictures/s, core %v, drawing %v: a page's frame every %v, want %v", c.lcd, c.busy, c.drawing, g.page, c.want)
		}
	}
}

// cpuTimes reads /proc/stat's first line: every time summed, idle and
// iowait apart; anything else is refused.
// TRLC-LINKS: REQ-DSO-168
func TestCPUTimes(t *testing.T) {
	total, idle, ok := cpuTimes([]byte("cpu  100 2 30 400 5 6 7 0 0 0\ncpu0 100 2 30 400 5 6 7 0 0 0\n"))
	if !ok || total != 550 || idle != 405 {
		t.Fatalf("total %d idle %d ok %v, want 550 405 true", total, idle, ok)
	}
	for _, bad := range []string{"", "intr 1 2 3", "cpu  1 2\n"} {
		if _, _, ok := cpuTimes([]byte(bad)); ok {
			t.Fatalf("%q read as cpu times", bad)
		}
	}
}
