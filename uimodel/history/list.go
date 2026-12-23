// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package history

// unnamed is what a step without a name is called. An empty name would read as
// "nothing to undo".
const unnamed = "Change"

// List is the undo list. It keeps its room, so nothing it does allocates.
//
// What the contract leaves open:
//
//   - A Turn stamped earlier than the step before it does not join it.
//   - A step without a name gets one, and joins nothing: two knobs without
//     names must not become one step.
//   - A step whose Undo or Redo is nil still moves over the bar.
//   - While a step's Undo or Redo runs, calls that would change the list do
//     nothing: setting the rows again is not a new change. If the function
//     panics, its step stays where it was.
//
// TRLC-LINKS: REQ-DSO-331
type List struct {
	done, undone pile
	busy         bool // a step's Undo or Redo is running
}

var _ History = (*List)(nil)

// New returns an empty list.
// TRLC-LINKS: REQ-DSO-331
func New() *List { return &List{} }

// Add takes a change that was made, see History.
// TRLC-LINKS: REQ-DSO-331
func (l *List) Add(s Step) {
	if l.busy {
		return
	}
	l.undone.clear()
	if s.Name == "" {
		s.Name, s.Turn = unnamed, false
	}
	if l.joins(&s) {
		last := &l.done.steps[0]
		last.To, last.Redo, last.At = s.To, s.Redo, s.At
		return
	}
	l.done.push(s)
}

// joins says whether s goes on with the newest step.
// TRLC-LINKS: REQ-DSO-331
func (l *List) joins(s *Step) bool {
	if l.done.n == 0 {
		return false
	}
	last := &l.done.steps[0]
	if !s.Turn || !last.Turn || s.Name != last.Name {
		return false
	}
	since := s.At.Sub(last.At)
	return since >= 0 && since <= JoinWithin
}

// Undo takes the newest step back, see History.
// TRLC-LINKS: REQ-DSO-331
func (l *List) Undo() (Step, bool) {
	if l.busy || l.done.n == 0 {
		return Step{}, false
	}
	l.run(l.done.steps[0].Undo)
	s := l.done.pop()
	l.undone.push(s)
	return s, true
}

// Redo does the last undone step again, see History.
// TRLC-LINKS: REQ-DSO-331
func (l *List) Redo() (Step, bool) {
	if l.busy || l.undone.n == 0 {
		return Step{}, false
	}
	l.run(l.undone.steps[0].Redo)
	s := l.undone.pop()
	l.done.push(s)
	return s, true
}

// BackTo undoes the steps 0 to i of done, see History.
// TRLC-LINKS: REQ-DSO-331
func (l *List) BackTo(i int) int {
	if l.busy || i < 0 || i >= l.done.n {
		return 0
	}
	for range i + 1 {
		l.Undo()
	}
	return i + 1
}

// Steps are both parts of the list, see History.
// TRLC-LINKS: REQ-DSO-331
func (l *List) Steps() (done, undone []Step) {
	return l.done.all(), l.undone.all()
}

// run calls a step's function with the list closed to changes.
// TRLC-LINKS: REQ-DSO-331
func (l *List) run(f func()) {
	if f == nil {
		return
	}
	l.busy = true
	defer func() { l.busy = false }()
	f()
}

// pile is one side of the bar "The settings now", the step beside it first.
// Room that is not used holds no step, so that what a dropped step's functions
// hold on to is released.
// TRLC-LINKS: REQ-DSO-331
type pile struct {
	steps [Limit]Step
	n     int
}

// push puts s beside the bar. In a full pile the farthest step falls off.
// TRLC-LINKS: REQ-DSO-331
func (p *pile) push(s Step) {
	p.n = min(p.n+1, Limit)
	copy(p.steps[1:p.n], p.steps[:])
	p.steps[0] = s
}

// pop takes the step beside the bar; the pile must have one.
// TRLC-LINKS: REQ-DSO-331
func (p *pile) pop() Step {
	s := p.steps[0]
	copy(p.steps[:], p.steps[1:p.n])
	p.n--
	p.steps[p.n] = Step{}
	return s
}

// clear forgets every step.
// TRLC-LINKS: REQ-DSO-331
func (p *pile) clear() {
	clear(p.steps[:p.n])
	p.n = 0
}

// all are the steps, without room behind them that an append could write to.
// TRLC-LINKS: REQ-DSO-331
func (p *pile) all() []Step { return p.steps[:p.n:p.n] }
