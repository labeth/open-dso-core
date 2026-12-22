// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package hdtracebench

import (
	"io"
	"slices"
	"strings"
	"testing"
	"time"
)

// The benchmark draws every scene onto the page it is given and says whether
// they were quick enough.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-326
func TestRun(t *testing.T) {
	if testing.Short() {
		t.Skip("draws a deep record")
	}
	page := make([]byte, PageBytes)
	var out strings.Builder
	ts := Run(&out, Options{Page: page, Each: time.Millisecond})
	if len(ts) != len(Scenes()) || !strings.Contains(out.String(), "fast enough: ") {
		t.Fatalf("%d scenes measured:\n%s", len(ts), out.String())
	}
	for _, x := range ts {
		if x.N < leastPictures || x.Traces <= 0 || x.Picture < x.Traces || x.Worst < x.Picture || !strings.Contains(out.String(), x.Scene.Name) {
			t.Errorf("%s: %+v", x.Scene.Name, x)
		}
	}
	lit := 0
	for _, b := range page {
		if b != 0 {
			lit++
		}
	}
	if lit < PageBytes/4 {
		t.Fatalf("%d bytes of the page were drawn", lit)
	}
}

// A display's own back buffer and way to the screen are used, a chosen scene
// alone is drawn, and Next can end the run.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-326
func TestRunOnADisplay(t *testing.T) {
	back, shown := make([]byte, PageBytes), 0
	o := Options{
		Back: back, Present: func() error { shown++; return nil }, Each: time.Nanosecond, Least: 2,
		Scenes: Scenes()[:2], Next: func(s Scene) bool { return s.Name == Scenes()[0].Name },
	}
	ts := Run(io.Discard, o)
	if len(ts) != 1 || ts[0].N != 2 {
		t.Fatalf("%d scenes: %+v", len(ts), ts)
	}
	if shown < 2 || !slices.ContainsFunc(back, func(b byte) bool { return b != 0 }) {
		t.Errorf("the display showed %d pictures of its own back buffer", shown)
	}
}

// The verdict counts the time a picture takes and the slowest ones, and leaves
// the stress scenes out.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-326
func TestFast(t *testing.T) {
	ok := Times{Picture: 19 * time.Millisecond, Worst: 39 * time.Millisecond}
	slow := Times{Picture: 21 * time.Millisecond, Worst: 22 * time.Millisecond}
	jerky := Times{Picture: 5 * time.Millisecond, Worst: 41 * time.Millisecond}
	stress := Times{Scene: Scene{Stress: true}, Picture: time.Second, Worst: time.Second}
	for _, c := range []struct {
		ts   []Times
		want bool
	}{{nil, false}, {[]Times{ok}, true}, {[]Times{ok, stress}, true}, {[]Times{ok, slow}, false}, {[]Times{ok, jerky}, false}} {
		if got := Fast(c.ts); got != c.want {
			t.Errorf("%v: fast %v, want %v", c.ts, got, c.want)
		}
	}
	if r := ok.Rate(); r < 52 || r > 53 {
		t.Errorf("19 ms a picture are %.1f a second", r)
	}
}
