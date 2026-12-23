// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package history

import "time"

// JoinWithin is how close turns of one knob follow each other to be one step,
// Limit how many steps are kept; the oldest is dropped.
const (
	JoinWithin = 600 * time.Millisecond
	Limit      = 100
)

// Step is one change: a gesture, a turn of a knob, Auto setup.
//
//   - Name names one setting of one channel, because turns join by it: "CH2
//     position" and never "Position". An empty Name shows as "Change" and joins
//     nothing.
//   - Undo and Redo set the values that From and To show, never "one step
//     more": they may run long after, and in any order the list allows. A call of
//     the History from inside one of them does nothing.
//   - A step whose setting no longer applies (the bus has another protocol) is
//     the controller's to answer: its Undo sets what it can.
//   - A step that ends where it began stays in the list.
//
// TRLC-LINKS: REQ-DSO-407
type Step struct {
	Name, From, To string // "CH2 position", "-3.00", "-6.00 V"
	At             time.Time
	Turn           bool   // a knob's: it joins the turn before it. Two drags are two steps, however close
	Undo, Redo     func() // the controller's: set every row of the step
}

// History is what Undo's list shows. It belongs to one goroutine, the
// controller's. A gesture that was cancelled is never added.
// TRLC-LINKS: REQ-DSO-407
type History interface {
	// Add takes a change that was made. A Turn that is stamped before the newest
	// step joins nothing; any other joins the newest step when that is a Turn of
	// the same Name, at most JoinWithin before: the step keeps its From and Undo
	// and takes the new To, Redo and At. What was undone is forgotten.
	Add(s Step)
	// Undo takes the newest step back: it calls the step's Undo and returns the
	// step; false when there is none. A panic in it passes through.
	Undo() (Step, bool)
	// Redo does the last undone step again, in the same way.
	Redo() (Step, bool)
	// BackTo undoes the steps 0 to i of done, the newest being 0, newest first
	// and i included. It returns how many it undid: i+1, or 0 when there is no
	// step i, and then nothing changed.
	BackTo(i int) int
	// Steps are both parts of the list, each beginning at "The settings now":
	// done[0] is what Undo takes back, undone[0] what Redo does again. The
	// slices are the history's own and hold until the next call that changes it;
	// Steps allocates nothing.
	Steps() (done, undone []Step)
}
