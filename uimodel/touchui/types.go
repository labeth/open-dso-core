// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package touchui

import "image"

// DrawerFit is THE layout switch: how the plot makes room for a drawer.
// TRLC-LINKS: REQ-DSO-326
type DrawerFit uint8

// The two ways to make room for a drawer.
const (
	Squeezed DrawerFit = iota // default: ten divisions in 804 columns
	Still                     // fallback: eight of the ten stay where they are
)

// Drawing says who draws the traces.
// TRLC-LINKS: REQ-DSO-326
type Drawing uint8

// Who draws the traces.
const (
	ByFPGA Drawing = iota
	BySoftware
)

// Board is what this scope can do; scopeapp fills it once at start.
// TRLC-LINKS: REQ-DSO-326
type Board struct {
	NarrowPlane bool // the FPGA draws ten divisions in 804 columns (check U2)
	FastTraces  bool // software traces are quick enough (check U6)
}

// State is all the layout may depend on. No measured value is in it.
// TRLC-LINKS: REQ-DSO-325, REQ-DSO-334
type State struct {
	Workspace           uint8 // wsview.WS
	Drawer, Focus, Zoom bool
	Extra               bool    // a cell beside the channels
	On                  [4]bool // channels
	SplitRow            int     // where the divider was dragged; 0: default
	LightPlot           bool    // a skin the FPGA's fixed colours do not suit
	Fit                 DrawerFit
	Board               Board
}

// Frame is where everything stands. Renderer, hit test and board read it.
// TRLC-LINKS: REQ-DSO-325, REQ-DSO-326
type Frame struct {
	Head, Plot, Drawer, Dock image.Rectangle
	Overview                 image.Rectangle // zoom, FFT's time strip; empty: none
	Lane, List               image.Rectangle // bytes; packets or measurements
	Divisions                int             // time divisions in sight: 10, or 8
	Traces                   Drawing
	Cells                    []image.Rectangle // dock: CH1-CH4, extra, Tools
	Wide                     bool              // dock cells with two readings
}

// Value is one reading or setting. Everything that shows it shows this one;
// a place with less room rounds it, and measures nothing itself.
// TRLC-LINKS: REQ-DSO-327
type Value struct {
	ID     string // "meas.1.pkpk", "trig.level"
	V      float64
	Unit   string
	Digits int
	Seq    uint64 // the capture it was measured on
	Why    string // why there is none ("not periodic"); "": there is one
	Stale  bool
}

// Knob is which knob turns a value now.
// TRLC-LINKS: REQ-DSO-332
type Knob uint8

// The knobs a value can carry the mark of.
const (
	NoKnob Knob = iota
	Vertical
	Horizontal
	Adjust
)

// Control is one row of a drawer.
// TRLC-LINKS: REQ-DSO-325, REQ-DSO-336
type Control struct {
	Row     string // the setting's id in uimodel/panel's rows ("ch1.scale")
	Kind    ControlKind
	Label   string
	Value   Value
	Options []string
	On      int // chosen option, switch state
	Knob    Knob
	Off     string // why it cannot be used now; "": it can
}

// ControlKind is how a row is drawn and used.
// TRLC-LINKS: REQ-DSO-325
type ControlKind uint8

// The kinds of control.
const (
	Stepper ControlKind = iota
	Choice
	Switch
	Action
	Remove // takes something away: outlined, error words
	Link
	Gauge
	Text
	More // the page row
)

// Drawer is an open drawer, one page of it.
// TRLC-LINKS: REQ-DSO-325
type Drawer struct {
	ID, Title, Badge, Colour string // Colour: a token's name
	Sub                      bool   // back arrow in place of the cross
	Page, Pages              int
	Rows                     []Control
}

// Notice stands in the memory cell's place in the head.
// TRLC-LINKS: REQ-DSO-341
type Notice struct {
	ID           string // one of the design's notices (its section 7)
	Line1, Line2 string
	Refusal      bool
	Act          string // what a tap runs; "": nothing
}

// View is one picture's worth of state, built by the panel and drawn by render.
// TRLC-LINKS: REQ-DSO-325, REQ-DSO-327, REQ-DSO-328
type View struct {
	State   State
	Trigger Trigger
	Window  [2]float64 // the part of the record the plot shows, 0 to 1
	Drawer  *Drawer
	Notice  *Notice
	Dock    [4][2]Value // places 1 and 2 of each channel
	Knobs   map[string]Knob
	Undo    string // the step Undo takes back; "": nothing
}

// Trigger is the trigger that is set, for the head, the tags and the drawer.
// TRLC-LINKS: REQ-DSO-327
type Trigger struct {
	Type, Mode, Icon string
	Source           int
	Level            Value
	AtS              float64 // its place in the record; a selection never moves it
}
