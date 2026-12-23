// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package touchui

import "image"

// Workspace is which workspace is on the screen, in the order of the head's
// tabs. It is wsview.WS under this layout's names: wsview.WS.Workspace and
// wsview.WSOf convert.
// TRLC-LINKS: REQ-DSO-401
type Workspace uint8

// The workspaces.
const (
	Scope   Workspace = iota
	Bus               // wsview.Bus
	FFT               // wsview.Spectrum
	Measure           // wsview.Measure
	Mask              // wsview.Compare
)

// DrawerFit is THE layout switch: how the plot makes room for a drawer. In a
// State it is a wish, not the answer: Squeezed (the zero value) lets LayoutOf
// decide from the board's facts, Still forces the fallback (a test, a
// picture). The answer is Frame.Divisions, 10 or 8.
//
// LayoutOf decides so, for a drawer beside Scope or Mask without Focus and
// Zoom, the only states that can be still:
//
//	NarrowPlane  FastTraces  the drawer  traces (own-colour skin: software)
//	yes          any         squeezed    FPGA, 804 columns
//	no           yes         squeezed    software
//	no           also no     still       FPGA, 1000 columns, the last 196 covered
//
// Bus, Measure, FFT, Zoom and Focus are drawn by software on every board and
// are always squeezed. The skin never counts: State.OwnColours changes
// Frame.Traces, and with it perhaps the pictures a second, and no rectangle.
// TRLC-LINKS: REQ-DSO-323, REQ-DSO-402
type DrawerFit uint8

// The two ways to make room for a drawer.
const (
	Squeezed DrawerFit = iota // ten divisions in 804 columns, if the board can
	Still                     // fallback: eight of the ten stay where they are
)

// Drawing says who draws the traces.
// TRLC-LINKS: REQ-DSO-402
type Drawing uint8

// Who draws the traces.
const (
	ByFPGA Drawing = iota
	BySoftware
)

// Board is what this scope is known to do; scopeapp fills it once at start. A
// fact is true only once the unit check has shown it on a unit. Not checked is
// false, and so is checked and failed: the scope then does what is safe in
// both cases. A board that does not report NarrowPlane never writes the
// narrow width to its registers.
// TRLC-LINKS: REQ-DSO-402
type Board struct {
	NarrowPlane bool // the FPGA draws ten divisions in 804 columns (check U2)
	FastTraces  bool // software traces are quick enough (check U6)
}

// State is all the layout may depend on. No measured value is in it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-410
type State struct {
	Workspace           Workspace
	Drawer, Focus, Zoom bool
	Extra               bool    // a cell beside the channels
	On                  [4]bool // channels
	SplitRow            int     // where the divider was dragged; 0: default
	OwnColours          bool    // design.Skin.OwnTraces: the FPGA's fixed colours do not serve, software draws
	Fit                 DrawerFit
	Board               Board
}

// The places in Frame.HeadCells. The workspaces' tabs come first, at their
// Workspace's number.
const (
	HeadRun = iota + 5
	HeadTrigger
	HeadTime
	HeadMemory // a Notice stands here
	HeadUndo
	HeadCount
)

// The places in Frame.Cells. The channels come first, CH1 at 0.
const (
	CellExtra = iota + 4
	CellTools
	CellCount
)

// Frame is where everything stands. Renderer, hit test and board read it. An
// empty rectangle is a thing that is not there. It holds no slice, so that
// LayoutOf allocates nothing and two frames can be compared.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402, REQ-DSO-416
type Frame struct {
	Head, Plot, Drawer, Dock image.Rectangle
	Overview                 image.Rectangle // zoom, FFT's time strip
	Lane, List               image.Rectangle // bytes; packets or measurements
	Cut                      image.Rectangle // the mark "2 div hidden"; there when Divisions is 8
	Divisions                int             // time divisions in sight: 10, or 8
	DivPx                    float64         // a time division's width; Plot may end within one
	Traces                   Drawing
	HeadCells                [HeadCount]image.Rectangle
	Cells                    [CellCount]image.Rectangle
	Wide                     bool // dock cells with two readings
}

// Value is one reading or setting. Everything that shows it shows this one;
// a place with less room rounds it, and measures nothing itself. A setting has
// the id of its row in uimodel/panel ("ch1.vdiv", "time.tdiv", "trig.level"), a
// reading "meas.", the channel and the measurement.
// TRLC-LINKS: REQ-DSO-403
type Value struct {
	ID     string // "meas.1.pkpk", "trig.level"; "": no value belongs here
	V      float64
	Unit   string
	Digits int
	Seq    uint64 // the capture it was measured on
	Why    string // why there is none ("not periodic"); "": there is one
	Stale  bool
}

// Knob is which knob turns a value now.
// TRLC-LINKS: REQ-DSO-408
type Knob uint8

// The knobs a value can carry the mark of.
const (
	NoKnob Knob = iota
	Vertical
	Horizontal
	Adjust
)

// Control is one row of a drawer.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
type Control struct {
	Row     string // the setting's id in uimodel/panel's rows ("ch1.vdiv")
	Kind    ControlKind
	Label   string
	Value   Value
	Options []string
	On      int // chosen option, switch state
	Knob    Knob
	Off     string // why it cannot be used now; "": it can
}

// ControlKind is how a row is drawn and used.
// TRLC-LINKS: REQ-DSO-401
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

// Drawer is an open drawer, one page of it; without an ID none is open.
// TRLC-LINKS: REQ-DSO-401
type Drawer struct {
	ID, Title, Badge, Colour string // Colour: a token's name
	Sub                      bool   // back arrow in place of the cross
	Page, Pages              int
	Rows                     []Control
}

// Notice stands in the memory cell's place in the head; without an ID there is
// none.
// TRLC-LINKS: REQ-DSO-417
type Notice struct {
	ID           string // one of the design's notices (its section 7)
	Line1, Line2 string
	Refusal      bool
	Act          string // what a tap runs; "": nothing
}
