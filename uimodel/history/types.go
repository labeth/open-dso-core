// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package history

import "time"

// Step is one change: a gesture, a turn of a knob, Auto setup.
// TRLC-LINKS: REQ-DSO-331
type Step struct {
	Name, From, To string // "CH2 position", "-3.00", "-6.00 V"
	At             time.Time
	Undo, Redo     func() // the controller's: set every row of the step
}

// History is what Undo's list shows.
// TRLC-LINKS: REQ-DSO-331
type History interface {
	Add(s Step) // joins the last step: same name, within 600 ms
	Undo() (Step, bool)
	Redo() (Step, bool)
	BackTo(i int) int // undoes steps 0..i, the newest being 0
	Steps() (done, undone []Step)
}
