// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package touchui

import (
	"image"
	"unicode/utf8"
)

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
	Print               bool    // the picture that is saved (32): Focus's plot and no key; it wins over Focus
	Panned              bool    // the cut mark was tapped: a still plot shows its end instead of its beginning
	Extra               bool    // a cell beside the channels
	On                  [4]bool // channels
	SplitRow            int     // where this workspace's divider was dragged; 0: default. The controller keeps one for each workspace
	OwnColours          bool    // design.Skin.OwnTraces: the FPGA's fixed colours do not serve, software draws
	Old                 bool    // the record drawn is an old one, or was taken with other settings: the FPGA can neither dim nor scale it, software draws
	Fit                 DrawerFit
	Board               Board
}

// The places in Frame.HeadCells. The workspaces' tabs come first, at their
// Workspace's number.
const (
	HeadRun = iota + 5
	HeadTrigger
	HeadTime
	HeadMemory // a Notice stands here: Frame.Notice
	HeadUndo   // at one place in every state, and nothing else ever stands there
	HeadPicture
	HeadLeave // HeadPicture and HeadLeave are Focus's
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
//
// A cell or key is as large as its target. What can be dragged on the plot
// depends on values and is no part of a Frame: GripsOf has it, for renderer
// and hit test alike.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402, REQ-DSO-416
type Frame struct {
	Head, Plot, Drawer, Dock image.Rectangle
	Overview                 image.Rectangle // zoom, FFT's time strip
	Bar                      image.Rectangle // between Overview and Plot: Zoom's factor and Off, FFT's span
	Notice                   image.Rectangle // where a Notice stands, never over a key
	Lane, List               image.Rectangle // bytes; packets or measurements
	Cut                      image.Rectangle // the mark "2 div hidden"; there when Divisions is 8. CutMark says where it stands beside the grips
	Ruler                    int             // rows at the plot's foot that are the time ruler's alone; 0: it is written on the traces
	From                     float64         // time divisions hidden before Plot.Min.X; not 0 only when Panned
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
	ID     string  // "meas.1.pkpk", "trig.level"; "": no value belongs here
	V      float64 // NaN when there is a Why
	Unit   string
	Digits int    // significant ones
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

// The rows of a drawer: a title, then DrawerRows places of DrawerRowH, of which
// a Half control takes the left or the right half. A Heading is a line of its
// own, DrawerHeadH high; three of them have room beside six rows. A drawer of
// several pages has its page row in the last place. MostControls is how many
// controls a page can have.
const (
	DrawerTitleH = 47
	DrawerRowH   = 61
	DrawerRows   = 7
	DrawerHeadH  = 20
	MostControls = 16
)

// Control is one row of a drawer.
//
//   - A Choice has one button per option; On counts from 1, 0 is none. More than
//     four, or four with long names, stand two beside each other (Height).
//   - A Half one is a tile: it stands beside the one before or after it.
//   - A Switch has On 0 or 1.
//   - An Action or Remove without Options is one button, Label. With Options it
//     is one button per option, and an option "" is a button that cannot be
//     used now and keeps its place.
//   - A Link's Row is the row whose list it opens, or the layout's own
//     "hd.open." and the drawer's id.
//   - A Stepper whose Value has a Why shows that in place of the number.
//   - More has the names of the page it goes to in Options[0], its number in On.
//   - A Text without a Label is an empty place.
//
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
	Half    bool
	Typed   bool  // a tap on the value opens the keypad
	Px      int   // its height, 0: DrawerRowH a row
	Unfit   uint8 // a bit a button: it cannot be had now, and stays in its place with its name
}

// Has reports whether button k can be had now: it has a name, and is not unfit.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func (c *Control) Has(k int) bool {
	return k >= len(c.Options) || c.Options[k] != "" && c.Unfit>>k&1 == 0
}

// longName is how many letters the longest of four names beside each other can
// have.
const longName = 5

// LongNames reports whether four options have no room beside each other, in the
// widest typeface: they take two rows, or a Stepper goes through them.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-410
func LongNames(options []string) bool {
	for _, s := range options {
		if len(options) == 4 && utf8.RuneCountInString(s) > longName {
			return true
		}
	}
	return false
}

// Height is how many of a drawer's DrawerRows the control takes.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func (c *Control) Height() int {
	if c.Kind == Choice && (len(c.Options) > 4 || LongNames(c.Options)) {
		return (len(c.Options) + 1) / 2
	}
	return 1
}

// ControlRects appends to out where the controls of drawer r stand, rows from
// the top; renderer and hit test have it from here. What has no room is not
// there: the panel makes no such page.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412, REQ-DSO-416
func ControlRects(r image.Rectangle, rows []Control, out []image.Rectangle) []image.Rectangle {
	y, right := r.Min.Y+DrawerTitleH, false
	mid := (r.Min.X + r.Max.X) / 2
	for i := range rows {
		ct := &rows[i]
		if right && !ct.Half { // nothing stands beside the last one
			y, right = y+DrawerRowH, false
		}
		h := ct.Height() * DrawerRowH
		if ct.Px > 0 {
			h = ct.Px
		}
		if ct.Kind == Heading {
			h = DrawerHeadH
		}
		b := image.Rect(r.Min.X, y, r.Max.X, y+h)
		switch {
		case ct.Half && right:
			b.Min.X = mid
		case ct.Half:
			b.Max.X = mid
		}
		if b.Max.Y > r.Max.Y || i >= MostControls {
			break
		}
		out = append(out, b)
		if right = ct.Half && !right; !right {
			y += h
		}
	}
	return out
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
	More    // the page row
	Heading // a name over the controls below it
)

// Drawer is an open drawer, one page of it; without an ID none is open.
// TRLC-LINKS: REQ-DSO-401
type Drawer struct {
	ID, Title, Badge, Colour string // Colour: a token's name
	Sub                      bool   // back arrow in place of the cross
	Page, Pages              int
	Rows                     []Control
}

// NoticeLines is how many lines of a long notice stand below the head,
// NoticeLineH how high one is.
const (
	NoticeLines = 4
	NoticeLineH = 17
)

// Notice stands in Frame.Notice, the memory cell's place in the head; without
// an ID there is none. A long one goes on below the head.
// TRLC-LINKS: REQ-DSO-417
type Notice struct {
	ID           string // one of the design's notices (its section 7)
	Line1, Line2 string
	More         [NoticeLines]string // what the head has no room for (NoticeRest)
	Refusal      bool
	Act          string // what a tap runs; "": nothing
}

// NoticeRest is where the lines of a long notice stand that the head has no room
// for: under it, over the plot, never over a drawer. It is empty for a short one.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-417
func NoticeRest(f *Frame, n *Notice) image.Rectangle {
	lines := 0
	for lines < len(n.More) && n.More[lines] != "" {
		lines++
	}
	if n.ID == "" || lines == 0 || f.Notice.Empty() {
		return image.Rectangle{}
	}
	right := f.Notice.Max.X
	if !f.Drawer.Empty() {
		right = min(right, f.Drawer.Min.X)
	}
	return image.Rect(right-f.Notice.Dx(), f.Notice.Max.Y, right, f.Notice.Max.Y+lines*NoticeLineH+8)
}
