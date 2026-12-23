package history

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
	"time"
)

// t0 is when the tests begin; no test reads a clock.
var t0 = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

// bench is a made-up set of settings and a list that records their changes.
// TRLC-LINKS: REQ-DSO-407
type bench struct {
	*List
	set [4]int
	at  time.Time
}

// newBench starts with every setting at 0.
// TRLC-LINKS: REQ-DSO-407
func newBench() *bench { return &bench{List: New(), at: t0} }

// settingName is setting i's name in the list.
// TRLC-LINKS: REQ-DSO-407
func settingName(i int) string { return "setting " + strconv.Itoa(i) }

// change sets setting i to v after a pause and adds the step.
// TRLC-LINKS: REQ-DSO-407
func (b *bench) change(i, v int, turn bool, pause time.Duration) {
	old := b.set[i]
	b.at = b.at.Add(pause)
	b.set[i] = v
	b.Add(Step{
		Name: settingName(i), From: strconv.Itoa(old), To: strconv.Itoa(v), At: b.at, Turn: turn,
		Undo: func() { b.set[i] = old }, Redo: func() { b.set[i] = v },
	})
}

// all sets every setting at once, as Auto setup and Default setup do.
// TRLC-LINKS: REQ-DSO-407
func (b *bench) all(name string, to [4]int, pause time.Duration) {
	old := b.set
	b.at = b.at.Add(pause)
	b.set = to
	b.Add(Step{Name: name, At: b.at, Undo: func() { b.set = old }, Redo: func() { b.set = to }})
}

// wantCounts checks how many steps stand on each side of the bar.
// TRLC-LINKS: REQ-DSO-407
func wantCounts(t *testing.T, l *List, done, undone int) {
	t.Helper()
	d, u := l.Steps()
	if len(d) != done || len(u) != undone {
		t.Fatalf("%d done and %d undone, want %d and %d", len(d), len(u), done, undone)
	}
}

// Nothing was changed: nothing to undo, to redo or to go back to.
// TRLC-LINKS: REQ-DSO-407
func TestAnEmptyListDoesNothing(t *testing.T) {
	l := New()
	if s, ok := l.Undo(); ok || s.Name != "" {
		t.Errorf("Undo gave %q, %v", s.Name, ok)
	}
	if s, ok := l.Redo(); ok || s.Name != "" {
		t.Errorf("Redo gave %q, %v", s.Name, ok)
	}
	for _, i := range []int{-1, 0, 1, Limit} {
		if n := l.BackTo(i); n != 0 {
			t.Errorf("BackTo(%d) = %d", i, n)
		}
	}
	wantCounts(t, l, 0, 0)
}

// A Turn joins only a Turn of the same name, at most 600 ms after it.
// TRLC-LINKS: REQ-DSO-407
func TestWhatJoins(t *testing.T) {
	for _, c := range []struct {
		name        string
		first, next bool // turns
		other       bool // the second changes another setting
		pause       time.Duration
		want        int
	}{
		{"turn after turn at once", true, true, false, 0, 1},
		{"turn after turn, 599 ms", true, true, false, 599 * time.Millisecond, 1},
		{"turn after turn, 600 ms", true, true, false, 600 * time.Millisecond, 1},
		{"turn after turn, 1 ns more", true, true, false, 600*time.Millisecond + 1, 2},
		{"turn after a pause", true, true, false, time.Hour, 2},
		{"turn stamped earlier", true, true, false, -1, 2},
		{"turn of another setting", true, true, true, 0, 2},
		{"drag after drag", false, false, false, 0, 2},
		{"drag after turn", true, false, false, 0, 2},
		{"turn after drag", false, true, false, 0, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			b, second := newBench(), 0
			if c.other {
				second = 1
			}
			b.change(0, 1, c.first, 0)
			b.change(second, 2, c.next, c.pause)
			after := b.set
			wantCounts(t, b.List, c.want, 0)
			if n := b.BackTo(c.want - 1); n != c.want || b.set != [4]int{} {
				t.Errorf("BackTo undid %d of %d and left %v", n, c.want, b.set)
			}
			for range c.want {
				b.Redo()
			}
			if b.set != after {
				t.Errorf("redone: %v, want %v", b.set, after)
			}
		})
	}
}

// The joined step keeps its From and Undo and takes the new To, Redo and At,
// so a chain of turns may last longer than 600 ms.
// TRLC-LINKS: REQ-DSO-407
func TestALongTurnIsOneStep(t *testing.T) {
	b := newBench()
	b.set[0] = 7
	for v := 8; v <= 30; v++ {
		b.change(0, v, true, JoinWithin)
	}
	wantCounts(t, b.List, 1, 0)
	done, _ := b.Steps()
	if s := done[0]; s.From != "7" || s.To != "30" || !s.At.Equal(b.at) || !s.Turn {
		t.Errorf("the step says %s to %s at %v, turn %v", s.From, s.To, s.At, s.Turn)
	}
	if s, ok := b.Undo(); !ok || s.From != "7" || b.set[0] != 7 {
		t.Errorf("undone %v from %s: %d", ok, s.From, b.set[0])
	}
	if s, ok := b.Redo(); !ok || s.To != "30" || b.set[0] != 30 {
		t.Errorf("redone %v to %s: %d", ok, s.To, b.set[0])
	}
}

// Another setting between two turns parts them: the list keeps their order.
// TRLC-LINKS: REQ-DSO-407
func TestAChangeBetweenTurnsPartsThem(t *testing.T) {
	b := newBench()
	b.change(0, 1, true, 0)
	b.change(1, 1, true, 0)
	b.change(0, 2, true, 0)
	wantCounts(t, b.List, 3, 0)
}

// A turn after Undo joins the step that is the newest then, and undoing it
// still gives back what that step found.
// TRLC-LINKS: REQ-DSO-407
func TestATurnAfterUndoJoinsTheStepAtTheBar(t *testing.T) {
	b := newBench()
	b.change(0, 1, true, 0)
	b.change(1, 5, false, 0)
	b.Undo()
	b.change(0, 3, true, 100*time.Millisecond)
	wantCounts(t, b.List, 1, 0)
	b.Undo()
	if b.set != [4]int{} {
		t.Errorf("undone: %v", b.set)
	}
}

// A new change forgets what was undone, also when it joins.
// TRLC-LINKS: REQ-DSO-407
func TestAddForgetsWhatWasUndone(t *testing.T) {
	for _, turn := range []bool{false, true} {
		b := newBench()
		b.change(0, 1, true, 0)
		b.change(1, 1, false, 0)
		b.change(2, 1, false, 0)
		b.BackTo(1)
		wantCounts(t, b.List, 1, 2)
		b.change(0, 9, turn, 0)
		wantCounts(t, b.List, map[bool]int{false: 2, true: 1}[turn], 0)
		if _, ok := b.Redo(); ok || b.set != [4]int{9} {
			t.Errorf("turn %v: a forgotten step came back: %v", turn, b.set)
		}
	}
}

// BackTo undoes i+1 steps, newest first; without a step i it changes nothing.
// TRLC-LINKS: REQ-DSO-407
func TestBackTo(t *testing.T) {
	const steps = 5
	for i := -2; i <= steps+1; i++ {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			l, order := New(), []int{}
			for k := range steps {
				l.Add(Step{Name: strconv.Itoa(k), Undo: func() { order = append(order, k) }})
			}
			want := 0
			if i >= 0 && i < steps {
				want = i + 1
			}
			if n := l.BackTo(i); n != want {
				t.Fatalf("BackTo(%d) = %d, want %d", i, n, want)
			}
			wantCounts(t, l, steps-want, want)
			if !slices.Equal(order, []int{4, 3, 2, 1, 0}[:want]) {
				t.Errorf("undone in the order %v", order)
			}
		})
	}
}

// Both parts begin at the bar: done[0] is what Undo takes back, undone[0] what
// Redo does again. Undo and Redo return the step they moved.
// TRLC-LINKS: REQ-DSO-407
func TestStepsBeginAtTheBar(t *testing.T) {
	b := newBench()
	for i := range 4 {
		b.change(i, 1, false, 0)
	}
	b.BackTo(1)
	done, undone := b.Steps()
	if done[0].Name != settingName(1) || done[1].Name != settingName(0) ||
		undone[0].Name != settingName(2) || undone[1].Name != settingName(3) {
		t.Fatalf("done %q, %q; undone %q, %q", done[0].Name, done[1].Name, undone[0].Name, undone[1].Name)
	}
	if s, ok := b.Redo(); !ok || s.Name != settingName(2) {
		t.Errorf("Redo gave %q, %v", s.Name, ok)
	}
	if s, ok := b.Undo(); !ok || s.Name != settingName(2) {
		t.Errorf("Undo gave %q, %v", s.Name, ok)
	}
}

// Appending to what Steps returned does not write into the list.
// TRLC-LINKS: REQ-DSO-407
func TestAnAppendToStepsStaysOutside(t *testing.T) {
	b := newBench()
	b.change(0, 1, false, 0)
	done, undone := b.Steps()
	_, _ = append(done, Step{Name: "x"}), append(undone, Step{Name: "x"})
	wantNothingLeftBehind(t, b.List)
}

// The list keeps 100 steps; the oldest falls off and its change stays. A turn
// that joins drops none.
// TRLC-LINKS: REQ-DSO-407
func TestTheOldestStepFallsOff(t *testing.T) {
	const more = 7
	b := newBench()
	for v := 1; v <= Limit+more; v++ {
		b.change(0, v, true, time.Second)
		wantCounts(t, b.List, min(v, Limit), 0)
	}
	b.change(0, 1000, true, 0)
	wantCounts(t, b.List, Limit, 0)
	done, _ := b.Steps()
	if s := done[Limit-1]; s.From != strconv.Itoa(more) || s.To != strconv.Itoa(more+1) {
		t.Errorf("the oldest step goes from %s to %s", s.From, s.To)
	}
	if n := b.BackTo(Limit); n != 0 || b.set[0] != 1000 {
		t.Errorf("BackTo(%d) undid %d", Limit, n)
	}
	if n := b.BackTo(Limit - 1); n != Limit || b.set[0] != more {
		t.Errorf("undid %d, down to %d; want %d, down to %d", n, b.set[0], Limit, more)
	}
	wantCounts(t, b.List, 0, Limit)
	for range Limit {
		b.Redo()
	}
	if _, ok := b.Redo(); ok || b.set[0] != 1000 {
		t.Errorf("redone: %d", b.set[0])
	}
}

// A step without a name gets one, and two of them are never one step: they may
// be two knobs.
// TRLC-LINKS: REQ-DSO-407
func TestNoStepIsWithoutAName(t *testing.T) {
	l := New()
	l.Add(Step{At: t0, Turn: true})
	l.Add(Step{At: t0, Turn: true})
	l.Add(Step{At: t0, Turn: true, Name: unnamed})
	wantCounts(t, l, 3, 0)
	done, _ := l.Steps()
	for i := range done {
		if done[i].Name != unnamed {
			t.Errorf("step %d is called %q", i, done[i].Name)
		}
	}
}

// A step whose Undo or Redo is nil moves over the bar and does not crash. That
// is also how a step passes whose setting cannot be set any more: its function
// does nothing, and the steps beyond it stay within reach.
// TRLC-LINKS: REQ-DSO-407
func TestAStepThatDoesNothingIsPassed(t *testing.T) {
	b := newBench()
	b.change(0, 1, false, 0)
	b.Add(Step{Name: "no functions"})
	b.change(1, 1, false, 0)
	if n := b.BackTo(2); n != 3 || b.set != [4]int{} {
		t.Fatalf("undid %d, left %v", n, b.set)
	}
	for range 3 {
		if _, ok := b.Redo(); !ok {
			t.Fatal("a step is missing")
		}
	}
	if b.set != [4]int{1, 1} {
		t.Errorf("redone: %v", b.set)
	}
}

// Setting the rows again is not a new change: a step's function that calls the
// list changes nothing in it.
// TRLC-LINKS: REQ-DSO-407
func TestAStepsFunctionCannotChangeTheList(t *testing.T) {
	l, calls := New(), 0
	meddle := func() {
		calls++
		l.Add(Step{Name: "echo"})
		if _, ok := l.Undo(); ok {
			t.Error("Undo within a step")
		}
		if _, ok := l.Redo(); ok {
			t.Error("Redo within a step")
		}
		if n := l.BackTo(0); n != 0 {
			t.Error("BackTo within a step")
		}
	}
	for _, name := range []string{"a", "b", "c"} {
		l.Add(Step{Name: name, Undo: meddle, Redo: meddle})
	}
	l.BackTo(1)
	wantCounts(t, l, 1, 2)
	l.Redo()
	wantCounts(t, l, 2, 1)
	if calls != 3 {
		t.Errorf("%d calls, want 3", calls)
	}
	l.Add(Step{Name: "d"})
	wantCounts(t, l, 3, 0)
}

// If a step's function panics, the step stays on its side and the list works
// on.
// TRLC-LINKS: REQ-DSO-407
func TestAPanicLeavesTheStepInPlace(t *testing.T) {
	l, broken := New(), true
	fail := func() {
		if broken {
			panic("board gone")
		}
	}
	l.Add(Step{Name: "a", Undo: fail, Redo: fail})
	try := func(f func() (Step, bool)) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Error("the panic was swallowed")
			}
		}()
		f()
	}
	try(l.Undo)
	wantCounts(t, l, 1, 0)
	broken = false
	l.Undo()
	broken = true
	try(l.Redo)
	wantCounts(t, l, 0, 1)
	broken = false
	if _, ok := l.Redo(); !ok {
		t.Error("the list stayed closed")
	}
}

// Nothing the list does allocates: a turn that joins, a step in a full list,
// undo, redo, going back and reading the steps.
// TRLC-LINKS: REQ-DSO-407
func TestTheListAllocatesNothing(t *testing.T) {
	f := func() {}
	turn := Step{Name: "CH1 scale", From: "1.00 V", To: "2.00 V", At: t0, Turn: true, Undo: f, Redo: f}
	drag := Step{Name: "CH1 position", At: t0, Undo: f, Redo: f}
	l := New()
	for range Limit {
		l.Add(drag)
	}
	l.Add(turn)
	for _, c := range []struct {
		name string
		do   func()
	}{
		{"joining turn", func() { turn.At = turn.At.Add(time.Millisecond); l.Add(turn) }},
		{"steps", func() { l.Steps() }},
		{"undo and redo", func() { l.Undo(); l.Redo() }},
		{"back and forth", func() {
			for range l.BackTo(Limit - 1) {
				l.Redo()
			}
		}},
		{"new step", func() { l.Add(drag) }},
	} {
		if n := testing.AllocsPerRun(100, c.do); n != 0 {
			t.Errorf("%s: %v allocations", c.name, n)
		}
		wantCounts(t, l, Limit, 0)
	}
}

// wantNothingLeftBehind checks that no step is kept outside the two parts, and
// that together they never exceed the limit.
// TRLC-LINKS: REQ-DSO-407
func wantNothingLeftBehind(t *testing.T, l *List) {
	t.Helper()
	if l.done.n+l.undone.n > Limit {
		t.Fatalf("%d steps", l.done.n+l.undone.n)
	}
	for _, p := range []*pile{&l.done, &l.undone} {
		for i := p.n; i < Limit; i++ {
			if s := &p.steps[i]; s.Name != "" || s.Undo != nil || s.Redo != nil {
				t.Fatalf("a dropped step is kept: %q", s.Name)
			}
		}
	}
}

// was is a step in the reference model: whole copies of the settings, oldest
// step first, and a bar.
// TRLC-LINKS: REQ-DSO-407
type was struct {
	name          string
	setting       int // -1: all of them
	turn          bool
	at            time.Time
	before, after [4]int
}

// model is what the list must do, written as plainly as possible.
// TRLC-LINKS: REQ-DSO-407
type model struct {
	line []was
	bar  int // steps before it are done
}

// add is the contract of Add.
// TRLC-LINKS: REQ-DSO-407
func (m *model) add(w *was) {
	m.line = m.line[:m.bar]
	if m.bar > 0 {
		last := &m.line[m.bar-1]
		gap := w.at.Sub(last.at)
		if w.turn && last.turn && w.name == last.name && gap >= 0 && gap <= 600*time.Millisecond {
			last.after, last.at = w.after, w.at
			return
		}
	}
	m.line = append(m.line, *w)
	if len(m.line) > 100 {
		m.line = m.line[1:]
	}
	m.bar = len(m.line)
}

// now is what the settings must be: those of the step the bar stands at.
// TRLC-LINKS: REQ-DSO-407
func (m *model) now(start [4]int) [4]int {
	switch {
	case m.bar > 0:
		return m.line[m.bar-1].after
	case len(m.line) > 0:
		return m.line[0].before
	}
	return start
}

// compare checks the settings, and every step's name and values on both sides.
// TRLC-LINKS: REQ-DSO-407
func (m *model) compare(t *testing.T, b *bench) {
	t.Helper()
	if want := m.now([4]int{}); b.set != want {
		t.Fatalf("settings %v, want %v", b.set, want)
	}
	done, undone := b.Steps()
	if len(done) != m.bar || len(undone) != len(m.line)-m.bar {
		t.Fatalf("%d done, %d undone; want %d, %d", len(done), len(undone), m.bar, len(m.line)-m.bar)
	}
	for i := range m.line {
		w, got := &m.line[i], &Step{}
		if i < m.bar {
			got = &done[m.bar-1-i]
		} else {
			got = &undone[i-m.bar]
		}
		from, to := "", ""
		if w.setting >= 0 {
			from, to = strconv.Itoa(w.before[w.setting]), strconv.Itoa(w.after[w.setting])
		}
		if got.Name != w.name || got.From != from || got.To != to || !got.At.Equal(w.at) || got.Turn != w.turn {
			t.Fatalf("step %d is %q %s to %s, want %q %s to %s", i, got.Name, got.From, got.To, w.name, from, to)
		}
	}
	wantNothingLeftBehind(t, b.List)
}

// pauses are the gaps between two changes, close to the limit on both sides.
var pauses = [...]time.Duration{
	0, time.Millisecond, 300 * time.Millisecond, 600 * time.Millisecond,
	600*time.Millisecond + 1, 5 * time.Second, -time.Millisecond, 100 * time.Millisecond,
}

// act does what two bytes say, to the list and to the model.
// TRLC-LINKS: REQ-DSO-407
func act(t *testing.T, b *bench, m *model, op, arg byte) {
	t.Helper()
	before, pause := b.set, pauses[arg&7]
	switch op % 16 {
	case 10, 11:
		_, ok := b.Undo()
		if ok != (m.bar > 0) {
			t.Fatalf("Undo says %v with %d steps", ok, m.bar)
		}
		m.bar = max(m.bar-1, 0)
	case 12, 13:
		_, ok := b.Redo()
		if ok != (m.bar < len(m.line)) {
			t.Fatalf("Redo says %v with %d steps", ok, len(m.line)-m.bar)
		}
		m.bar = min(m.bar+1, len(m.line))
	case 14:
		i, want := int(arg%128)-2, 0
		if i >= 0 && i < m.bar {
			want = i + 1
		}
		if n := b.BackTo(i); n != want {
			t.Fatalf("BackTo(%d) = %d, want %d", i, n, want)
		}
		m.bar -= want
	case 15:
		v := int(arg >> 3)
		b.all("Auto setup", [4]int{v, v + 1, v + 2, v + 3}, pause)
		m.add(&was{name: "Auto setup", setting: -1, at: b.at, before: before, after: b.set})
	default: // 0 to 7 a turn, 8 and 9 a drag
		i, turn := int(op>>4)%4, op%16 < 8
		b.change(i, int(arg>>3), turn, pause)
		m.add(&was{name: settingName(i), setting: i, turn: turn, at: b.at, before: before, after: b.set})
	}
}

// play runs a track of actions against the model, then undoes all and redoes
// all: the same settings.
// TRLC-LINKS: REQ-DSO-407
func play(t *testing.T, track []byte) {
	t.Helper()
	b, m := newBench(), &model{}
	for ; len(track) >= 2; track = track[2:] {
		act(t, b, m, track[0], track[1])
		m.compare(t, b)
	}
	for m.bar < len(m.line) {
		act(t, b, m, 12, 0)
	}
	end := b.set
	for m.bar > 0 {
		act(t, b, m, 10, 0)
		m.compare(t, b)
	}
	for m.bar < len(m.line) {
		act(t, b, m, 12, 0)
		m.compare(t, b)
	}
	if b.set != end {
		t.Fatalf("undo all, redo all: %v, want %v", b.set, end)
	}
}

// T8 of the touch design: a step names the values that were really set, and
// undo gives them back, for any order of changes, Undo, Redo and BackTo. Half
// of the tracks mostly add, so that the list runs full.
// TRLC-LINKS: REQ-DSO-407
func TestAnyTrackAgreesWithTheModel(t *testing.T) {
	for seed := range uint64(80) {
		r := rand.New(rand.NewPCG(seed, 5))
		track := make([]byte, 2*400)
		for i := range track {
			track[i] = byte(r.IntN(256))
			if i%2 == 0 && seed%2 == 0 && r.IntN(20) > 0 {
				track[i] = track[i]&0xf0 | byte(r.IntN(10))
			}
		}
		play(t, track)
		if t.Failed() {
			t.Fatalf("seed %d", seed)
		}
	}
}

// Any bytes are a track.
// TRLC-LINKS: REQ-DSO-407
func FuzzList(f *testing.F) {
	f.Add([]byte{0, 8, 0, 17, 10, 0, 12, 0})
	f.Add([]byte{0, 8, 24, 16, 15, 80, 14, 3, 0, 31, 13, 0})
	f.Fuzz(play)
}
