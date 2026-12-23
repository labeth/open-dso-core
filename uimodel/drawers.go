// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package uimodel

// The touch layout's drawers as a web page shows them (GET /api/drawers):
// the same drawers, names, choices, units and reasons as on the scope's
// screen, every number as the text the page writes. The page makes no text of
// its own from a value.

// Drawers is every drawer of the scope, in the page's order.
type Drawers struct {
	Drawers []Drawer `json:"drawers"`
	// Done and Undone are the page's own changes, the newest first: what
	// Undo takes back and what Redo does again. A change made at the scope is
	// in neither.
	Done   []DrawerStep `json:"done"`
	Undone []DrawerStep `json:"undone"`
	// Busy says what runs and holds the settings meanwhile; "": nothing.
	Busy string `json:"busy,omitempty"`
}

// Drawer is one drawer with all its pages.
type Drawer struct {
	ID     string       `json:"id"`
	Title  string       `json:"title"`
	Colour string       `json:"colour"` // a colour token's name
	Pages  []DrawerPage `json:"pages"`
}

// DrawerPage is one page of a drawer; Name is "" where there is only one.
type DrawerPage struct {
	Name     string          `json:"name,omitempty"`
	Controls []DrawerControl `json:"controls"`
}

// The kinds of a drawer's controls on the page.
const (
	DrawerStepper = "stepper" // a number, or one of Options: less, more, Typed: typed
	DrawerChoice  = "choice"  // one button an option
	DrawerSwitch  = "switch"  // On 0 or 1; Text is a reading beside it
	DrawerAction  = "action"  // one button an option; an empty one cannot be used now
	DrawerRemove  = "remove"  // an action that takes something away
	DrawerList    = "list"    // one of Options, a long list
	DrawerBytes   = "bytes"   // typed bytes
	DrawerLink    = "link"    // opens the drawer To
	DrawerGauge   = "gauge"   // Text, and Part of the whole
	DrawerText    = "text"    // Label alone
)

// DrawerControl is one row of a drawer. Row is the setting's id and with the
// slot names the control: some settings have two.
type DrawerControl struct {
	Slot    int      `json:"slot"`
	Row     string   `json:"row,omitempty"`
	Kind    string   `json:"kind"`
	Label   string   `json:"label,omitempty"`
	Text    string   `json:"text,omitempty"` // the value with its unit, or why there is none
	None    bool     `json:"none,omitempty"` // Text is why there is no value
	Stale   bool     `json:"stale,omitempty"`
	Part    float64  `json:"part,omitempty"` // a gauge's, 0 to 1
	Options []string `json:"options,omitempty"`
	On      int      `json:"on,omitempty"`  // the option that is on, from 1; 0: none
	Off     string   `json:"off,omitempty"` // why it cannot be used now
	To      string   `json:"to,omitempty"`
	Typed   bool     `json:"typed,omitempty"` // it takes typed text
}

// DrawerStep is one change in the page's undo list.
type DrawerStep struct {
	Name string `json:"name"`
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

// The operations of a DrawerCall.
const (
	DrawerOpChoose = "choose" // option N, from 1; a switch's 0 or 1
	DrawerOpStep   = "step"   // N steps, up or down
	DrawerOpText   = "text"   // Text as typed
	DrawerOpPress  = "press"  // button N, from 1
	DrawerOpUndo   = "undo"   // N of the page's own steps
	DrawerOpRedo   = "redo"
)

// DrawerCall is one use of a control (POST /api/drawers). Drawer, Page, Slot
// and Row say which; when that place holds another row by now, nothing is
// done.
type DrawerCall struct {
	Op        string `json:"op"`
	Drawer    string `json:"drawer"`
	Page      int    `json:"page"`
	Slot      int    `json:"slot"`
	Row       string `json:"row"`
	N         int    `json:"n"`
	Text      string `json:"text"`
	Reference int    `json:"reference"` // the reference the page shows, 0 or 1
}

// DrawerResult is the answer: whether it was done, what Undo now takes back
// of it, and all drawers after it.
type DrawerResult struct {
	OK      bool        `json:"ok"`
	Error   string      `json:"error,omitempty"`
	Notice  string      `json:"notice,omitempty"` // what the scope says to it
	Step    *DrawerStep `json:"step,omitempty"`
	Autoset bool        `json:"autoset,omitempty"` // it started or stopped Auto setup
	Drawers
}
