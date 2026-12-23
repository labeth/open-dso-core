// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

// Package wsview is the render snapshot of the task-workspace UI
// (ADR-TASK-WORKSPACES): everything the panel controller shows on the LCD,
// as plain data the renderer draws. It holds no logic, so the panel (which
// builds it) and the LCD (which draws it) share one definition.
package wsview

import (
	"github.com/labeth/open-dso-core/uimodel"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// WS identifies a workspace; F1..F5 select them in this order.
type WS int

// The five workspaces (REQ-DSO-211).
const (
	Scope WS = iota
	Bus
	Spectrum
	Measure
	Compare
)

// Count is the number of workspaces.
const Count = uimodel.WorkspaceCount

// Names are the workspaces' full names, Tags their 4-letter rail tags.
var (
	Names = [Count]string{"SCOPE", "BUS", "SPECTRUM", "MEASURE", "COMPARE"}
	Tags  = [Count]string{"SCOP", "BUS", "SPEC", "MEAS", "COMP"}
	// Short are the names for a rail column of five letters: no four-letter
	// stump, and SPECTRUM by what it first shows.
	Short = [Count]string{"Scope", "Bus", "FFT", "Meas", "Comp"}
	IDs   = [Count]string{"scope", "bus", "spectrum", "measure", "compare"}
)

// Workspace is w as the touch layout counts it (touchui.State.Workspace); a
// number that is no workspace is Scope.
// TRLC-LINKS: REQ-DSO-401
func (w WS) Workspace() touchui.Workspace {
	if w < 0 || w >= Count {
		return touchui.Scope
	}
	return touchui.Workspace(w)
}

// WSOf is the workspace w of the touch layout; a number that is no workspace
// is Scope.
// TRLC-LINKS: REQ-DSO-401
func WSOf(w touchui.Workspace) WS {
	if w >= Count {
		return Scope
	}
	return WS(w)
}

// Col is a semantic colour; the LCD maps it to its generated palette.
type Col uint8

// Semantic colours.
const (
	Text   Col = iota // body text
	Dim               // secondary text
	Amber             // the trigger/accent colour: active, selected, "what F-key again does"
	Stop              // errors, failures
	Run               // running / OK
	Warn              // warnings
	C1                // channel 1
	C2                // channel 2
	Math              // math trace
	SR                // super-res
	Mask              // mask overlay
	Screen            // the screen colour (dark drawing on an amber fill)
	Cursor            // cursors
	C3                // channel 3
	C4                // channel 4
)

// ChanCol is channel ch's colour, C1 first.
// TRLC-LINKS: REQ-DSO-211
func ChanCol(ch int) Col {
	switch ch {
	case 0:
		return C1
	case 1:
		return C2
	case 2:
		return C3
	}
	return C4
}

// Span is a run of text in one colour.
type Span struct {
	Text string
	Col  Col
}

// Seg is one tool-line entry: a knob or push and its job here.
type Seg struct{ Key, Job string }

// Fact is one named value of a pane's facts column ("Δt", "1.00 ms").
type Fact struct {
	Name, Value string
	Col         Col // the value's colour (0: Text)
}

// Layout tells the renderer how the screen is divided.
type Layout struct {
	MenuW            int  // right column: 30 = the pictogram rail, 116 = a menu's F-key column
	PlotTop          int  // first plot row (0 = full height)
	HideTraces       bool // the plot shows no live traces (sheet, eye diagram)
	HideBottom       bool // no bottom Vpp/f readouts
	HideMeas         bool // no MEAS boxes (the MEASURE pane shows them)
	HideViewCaptions bool // the analysis views' captions are in the pane
	Sheet            bool // a full-screen settings sheet is open
	// Shell is the instrument frame of open-dso/docs/ux (design-system.md,
	// "Native 800 × 480 Non-Touch LCD"): a head and a foot, the 30 px rail
	// (92 px of choices under a sheet), a sub-bar, the workspace's data pane,
	// the plot inside its axis margins, the Scope navigator and the tool row.
	// MenuW and PlotTop are then the renderer's own.
	Shell bool
	// Touch is the touch-first layout (a scope with a touch screen and no
	// F-keys): no rail and no F-key column; a bar of readouts on top that
	// open their sheets, a touch bar at the bottom (Bar), and a sheet as a
	// panel of touch-sized rows (render's touch geometry).
	Touch bool
	// HD is the touch layout with a drawer beside the plot (uimodel/touchui),
	// which replaces Touch. It stays false until that layout is complete;
	// nothing reads it before.
	HD bool
	// Focus (the non-touch frame): a Y-T plot takes the whole screen, the
	// bars, the rail and the margins away, until it is switched off.
	Focus bool
	// Skin is the colour skin (an index of design.Skins, 0 the default): it
	// changes colours, never the layout.
	Skin int
	// Typeface is the text's (an index of design.Typefaces, 0 the default):
	// it changes the letters' shapes, never the layout.
	Typeface int
}

// Btn is one button of the touch bar: its id (what a tap runs), its label,
// and how it is drawn.
type Btn struct {
	ID    string
	Label string
	Sel   bool // selected or lit (filled amber)
	Dim   bool // offered, nothing to do now
	Col   Col  // the label's colour when neither selected nor dim (0: Text)
}

// TouchBar is the touch-first layout's bottom bar: the workspaces, the
// workspace's views as a segmented control (or a menu's choices when one
// is up), and the actions the panel's keys also run.
type TouchBar struct {
	Views   []Btn  // the workspace's views, the active one selected
	Keys    []Btn  // a menu's choices (the picker, the match editor): they replace Views
	Actions []Btn  // right end: AUTO, RUN/STOP, SINGLE, Menu
	Zoom    string // "Zoom 10x" while the view is zoomed: a reset target over the plot ("" none)
}

// Box is a selection box being drawn on the plot, in screen pixels.
type Box struct{ X0, Y0, X1, Y1 int }

// Chooser is the touch sheet's list of choices for one row: an enum's
// options or a number's presets, each a large target.
type Chooser struct {
	Title string
	Opts  []Opt
	First int // the first option shown (a long list pages)
}

// Key is one F-key label: a choice in a menu (sheet, picker, editor).
type Key struct {
	Label, Value string
	Sel, Dim     bool
}

// Keys is the F-key text column of an open menu.
type Keys struct {
	Title string
	Top   int // first row of the column (30 under the sheet's tab strip, 12 for the picker)
	Items [5]Key
}

// Note is the short label beside the rail after a workspace key.
type Note struct {
	WS         WS
	Head, Text string
}

// Pane is a workspace's task pane frame: the header line.
type Pane struct {
	Title   string
	Caption string
	CapCol  Col
	Right   string
	Tool    []Seg  // the tool line
	Again   string // its amber right end: "F2 again: Eye diagram"
}

// View is one complete UI snapshot.
type View struct {
	WS       WS
	Layout   Layout
	Rail     bool  // draw the pictogram rail (workspace mode)
	RailNote *Note // nil when none is showing
	Single   bool  // the stopped record is a Single's
	Notice   string
	// TrigCh and TrigFreq are the trigger channel (0 = C1) and its frequency
	// ("1.00 kHz", "— Hz" with none to read), on every screen: Bus, Compare
	// and the focus view show it nowhere else. Draw it in the channel's
	// colour.
	TrigCh   int
	TrigFreq string
	// Stale: a running scope waits for a trigger (a Single armed, NORMAL
	// with none coming), so every reading on screen is of an earlier
	// capture: draw readings as dim as the trace.
	Stale bool
	// Progress is, with HasProgress, the share done (0 to 1) of the work
	// Notice names (a calibration): drawn as a bar under it.
	Progress    float64
	HasProgress bool
	Keys        *Keys // menu mode: the text column of choices
	Sheet       *Sheet
	Picker      *Picker // the BUS workspace byte picker (pane form)
	Scope       *ScopePane
	Bus         *BusPane
	Eye         *EyePane
	Visual      *VisualPane
	Spec        *SpecPane
	Meas        *MeasPane
	Cmp         *CmpPane
	Sound       *SoundPane
	Confirm     *Confirm  // a review before a write (the instrument frame): over everything but the head and foot
	Bar         *TouchBar // the touch-first layout's bottom bar
	Box         *Box      // a selection box being drawn (touch-first layout)
}

// VisualPane is BUS's Visual view: the frame's decode drawn as what the bus
// carries (the LCD draws it from the frame).
type VisualPane struct {
	Pane // its tool line and "F2 again" (the LCD draws the picture alone)
}

// ScopePane is SCOPE's chrome: its name in the top bar and the Adjust tag;
// under the instrument frame its tool row (Pane.Tool, Pane.Again).
type ScopePane struct {
	Pane
	AdjustTag string // "Adjust: Holdoff 2.00 ms"; "" when Adjust has no target
	Hot       bool   // just turned: draw it amber
}

// PacketMark is a decoded packet of the frame on screen, for the strip.
type PacketMark struct {
	I0, I1 int // sample span in the frame
	Sel    bool
	Match  bool
	Text   string // the bus layer's note ("" none)
	Err    bool   // an error in it: of the decode (a CRC, a NAK, a byte's framing or parity) or of the layer
	Num    int    // the packet's list number (0: none, the record's edge cut it)
	Bad    bool   // a byte of it was decoded with an error
}

// BusLine is one line of the packet list (a hex dump).
type BusLine struct {
	Num   int      // list number; 0 = a continuation line ("+")
	Sel   bool     // the selected packet
	Hex   []string // byte cells, "ER" for a framing error
	Err   []bool
	Str   string // the same bytes as text ('.' for non-printables)
	More  bool   // the packet is cut after this line (".." and ">")
	Bytes int    // byte count (first line only)
	Match string // the match bytes (amber), or Cut (dim)
	Cut   string
	Addr  string // the packet's address or ID ("24 W"; first line only)
	// Bad: the packet holds an error of any kind, one byte's framing or parity
	// (Err, with Fault empty) as much as a fault of the whole: its status is
	// not OK.
	Bad   bool
	Fault string // a fault of the packet as a whole ("CRC", "NAK"; red, every line)
	// Note is the bus layer's reading of the packet: with a layer each packet
	// takes one line, its note in place of the hex dump (the selected one's
	// bytes follow on continuation lines); NoteErr draws it as a fault.
	Note    string
	NoteErr bool
	Start   string // the packet's start from the trigger (first line only; "" unknown)
}

// BusPane is the BUS workspace's packet list.
type BusPane struct {
	Pane
	Stream bool   // the pane is the Stream view's
	Off    bool   // no bus decoded: Msg explains
	Msg    []Span // the explanation lines (big first line)
	Error  string // a decode error (shown in red)
	Hint   string // what to do about it ("" the general advice)
	Lines  []BusLine
	Up, Dn bool // more lines above / below
	// Marks are every packet of the record (thousands on a deep one): a
	// display's repaint check reads MarksGen, which changes with them.
	Marks    []PacketMark `sig:"-"`
	MarksGen uint64       `json:"-"`
	SelNum   int          // the list number of the selected packet (strip label)
	Empty    string
	Snapshot bool   // the list is the whole capture kept for a zoom
	Facts    []Fact // the bus and the selected packet, for the instrument frame's facts column
	Layer    string // the bus layer's name: the lines are its notes ("" none)
}

// EyePane is the BUS eye diagram: figures in the pane, the eye in the plot.
type EyePane struct {
	Pane
	Why       string // no eye yet: why (drawn in the plot)
	Figures   [3][4][2]string
	Cursor    string // "SAMPLE PT ... THRESHOLD ..." (amber)
	Warn      string // sample-limited warning (warn colour)
	Note      string // "< >: bounds ..." (dim)
	Grid      []uint32
	Cols      int // grid columns (2 UI)
	Rows      int // grid rows (the 8 divisions, top first)
	Max       uint32
	Ch        int    // the data line's channel (0 = C1)
	Box       [4]int // the eye opening in grid cells: c0, r0, c1, r1
	HasBox    bool
	SampleCol int     // the sample-point cursor's grid column
	ThreshRow int     // the threshold cursor's grid row
	SampleS   float64 // the folded record's sample interval (0 none yet): the head's rate in this view
	TimeLabel string
}

// SpecRow is one peak-table row (FFT) or sweep point (Bode).
type SpecRow struct {
	Num                    int
	Freq, Level, Rel, Harm string
	Sel                    bool
}

// SpecPane is SPECTRUM's peak table, readout and marker.
type SpecPane struct {
	Pane
	Bode      bool
	Heat      bool // the plot is the spectrogram
	Head      [4]string
	Rows      []SpecRow
	Empty     string
	Readout   []Span
	Marker    string // the MKR line (amber)
	TimeLabel string
	Ch        int // the FFT source (0 = C1)
	// The marker in the plot: frequency (Hz), level relative to the top peak
	// (dB, <= 0), and a dim delta reference.
	HasMark  bool
	MarkHz   float64
	MarkRel  float64
	MarkText string
	HasRef   bool
	RefHz    float64
	BodeIdx  int // Bode: the marked point (-1 none)
	BodeRef  int // Bode: the delta reference point (-1 none)
}

// SoundMeter is one channel's level meter in the SOUND view.
type SoundMeter struct {
	On     bool
	DB     float64 // RMS against the reference (the bar)
	PeakDB float64 // the peak's sine equivalent (the tick)
	Lines  []string
	Clip   bool
	Hot    bool // past a nominal level's 0 dB (not on the dBu and dBV scales)
}

// SoundPane is SPECTRUM's SOUND view (ADR-SOUND): the tuner, the two
// meters, the readout page the Adjust knob picks and the cycle trace.
type SoundPane struct {
	Pane
	Ch       int     // the tuned channel (0 = C1)
	HasPitch bool    //
	Note     string  // "A4"
	Cents    float64 // -50..50
	Hz       string  // "440.02 Hz"
	Sub      string  // the tuner's second line: "A4 = 440 Hz  clarity 0.98"
	Strobe   float64 // the strobe band's offset, 0..1
	Strip    []float32
	StripOK  []bool
	Meter    [2]SoundMeter
	RefName  string
	Page     string // the readout page's title
	PageNum  int
	Pages    int
	Lines    []Span
	// The cycle trace: the newest last (older ones dimmed), volts, between
	// TraceLo and TraceHi; TraceWhy says why there is none.
	Traces   [][]float32
	TraceLo  float64
	TraceHi  float64
	TraceWhy string
	TraceTop []Span // its readouts over the plot
	State    string // the stream's state when it is not streaming
	// Absent is why this scope has no SOUND ("" it has): the instrument
	// frame says so in place of the tuner.
	Absent string
	Tip    string // what the scope has in its place, and the keys that lead there
	// A take shown (STOP, a NORMAL or SINGLE trigger's) in place of the
	// cycle trace; nil while the stream is live.
	Take *SoundTake
}

// SoundTake is a SOUND take's window for the plot: per column the lowest
// and highest volts of each channel (each in its own lane, between its
// VLo and VHi), the trigger's
// place (0..1 across, -1 outside the window), where the window sits in the
// take (From..To of 0..1) and the lines above and below.
type SoundTake struct {
	Lo, Hi   [2][]float32
	VLo, VHi [2]float64
	TrigX    float64
	TrigCh   int
	From, To float64
	Title    string
	Hint     string
}

// StatRow is one MEASURE statistics row.
type StatRow struct {
	Name                         string
	Col                          Col
	Now, Mean, Min, Max, Sdev, N string
}

// MeasPane is MEASURE's statistics (or all values) and the cursor block.
type MeasPane struct {
	Pane
	All      bool
	Empty    bool
	Stats    []StatRow
	More     string
	AllRows  [18][5]string // param, C1..C4
	AllChans int           // the channel columns (0: two)
	AllN     int
	AllSplit int // the first column's rows (0: nine)
	Cursor   []Span
	MaskLine Span
	Facts    []Fact // the cursors, for the instrument frame's facts column
}

// CmpRow is one COMPARE row.
type CmpRow struct {
	Name       string
	Info       string
	InfoCol    Col
	Extra      string
	ExtraCol   Col
	Sel        bool
	Action     string
	Bar        bool // a stacking progress bar instead of Extra
	BarN       int
	BarOf      int
	BarNote    string
	BarNoteCol Col
}

// CmpPane is COMPARE's rows.
type CmpPane struct {
	Pane
	Rows [5]CmpRow
}

// PickTok is one byte of the byte picker.
type PickTok struct {
	Text  string // "55" or "ERR"
	Start bool   // a message starts here (drawn with a bar before it)
}

// Picker is the BUS byte picker: the bytes decoded on screen, the first byte
// to trigger on highlighted.
type Picker struct {
	Caption string
	Toks    []PickTok
	Cur     int // the first byte
	Count   int // the bytes picked, from Cur on: what F5 triggers on
	Lines   []Span
	Now     string
}

// RowKind is a sheet row's kind.
type RowKind uint8

// Sheet row kinds.
const (
	Enum   RowKind = iota // options written out, F-keys pick
	Number                // a value with a gauge: Down, Up, presets
	Action                // labelled actions run only from their F-key
	Bytes                 // the serial match (text entry)
	Slot                  // a setup memory slot
	Header                // a section header (no other fields)
)

// Opt is one option of an enum row.
type Opt struct {
	Text  string
	Sel   bool
	Quiet bool // selected but "off" or not in use: drawn grey, not amber
}

// Act is one action button of an action row.
type Act struct {
	Text  string
	Dim   bool
	Flash bool
}

// Row is one sheet row as drawn.
type Row struct {
	Kind   RowKind
	Info   bool   // a fact among the rows (the sample rate): shown, not chosen
	Header string // Header rows
	Label  string
	Rel    bool // in use (else drawn dim)
	Focus  bool
	Edit   bool
	// Enum
	Opts []Opt
	Meas [4]string // MEAS rows: the live C1..C4 values ("" = channel off)
	// Number
	Value string
	Digit int     // 1 + the byte of Value that is the digit Adjust turns, to be marked; 0: none (not edited digit by digit)
	Gauge float64 // 0..1
	// Action
	Acts   []Act
	Status string
	// Bytes / Slot
	Armed bool
	Used  bool
}

// Tab is one tab of the sheet's tab strip.
type Tab struct {
	Name   string
	Own    bool // one of the workspace's own tabs (drawn before the bar)
	Active bool
}

// Side is the panel right of the rows: the highlighted row explained.
type Side struct {
	Title string // sub-mode title (match editor, picker); "" for a row
	Label string
	Value string
	Digit int  // 1 + the byte of Value that is the digit Adjust turns, as Row.Digit; 0: none
	Big   bool // the value fits at scale 2
	Lines []Span
	Hints []Span
}

// Sub is a sub-mode box under the Match bytes row: the sheet's byte picker.
type Sub struct {
	Title string
	Toks  []PickTok
	Cur   int
	Count int // the bytes picked, from Cur on: what F5 triggers on
	Lines []Span
}

// TrigMark is the trigger for the sheet's small picture of the signal, whose
// channel may be off.
type TrigMark struct {
	Ch       int     // the source (0 = C1)
	HasLevel bool    // the running type triggers at Level (Edge): draw the line
	LevelDiv float64 // divisions above the centre, on the source's scale and offset
	Level    string  // "1.65 V", at the probe tip
	PosFrac  float64 // the trigger's place across the screen, 0..1
	Row      bool    // the highlighted row changes the level: draw the line and its value strong
	PosRow   bool    // the highlighted row changes the place
}

// Sheet is a full-screen settings sheet.
type Sheet struct {
	WSName    string
	Tabs      []Tab
	Rows      []Row
	Status    []Span // live status under the rows
	Guide     []Span // the Help page (SYS tab)
	Side      Side
	Hint      Span
	Sub       *Sub
	ThumbView int // the mini view: 0 Y-T, 1 X-Y, 2 FFT, 3 Bode, 4 spectrogram
	FFTCh     int
	Trig      *TrigMark // the trigger in the small picture (nil: no front end)
	// The touch panel: the first row shown (rows scroll under a finger),
	// a row's open chooser, and the menu's choices (a sub-mode's) as
	// buttons along its foot.
	Scroll int
	Choose *Chooser
	Keys   []Btn
}

// ConfirmRow is one line of a review: what the write touches.
type ConfirmRow struct {
	Label, Value string
	Col          Col // the value's colour (0: Text)
}

// Confirm is a review before a write that cannot be undone (a reference
// replaced, a setup overwritten): the resource and the consequence, Cancel
// on F1 and the labelled action on F5 (implementation.md, Compatibility
// decisions). Keys holds the F-keys' labels; the panel ignores the action
// until its key has been released since the review opened.
type Confirm struct {
	WSName string // the head's name
	Tabs   []Tab  // the sheet's tabs, the one the review belongs to active
	Rows   []ConfirmRow
	Title  string // the help box's title (the resource)
	Help   string // the consequence
	Keys   [5]Key
}
