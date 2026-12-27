// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package touchui

import "time"

// View is one picture's worth of state, built by the panel and drawn by
// render. One View is kept and filled again for every picture: Reset empties
// it and keeps the slices' room, the builder appends, so that a steady picture
// allocates nothing. It belongs to the goroutine that draws; what is drawn
// from it is drawn before the next Reset. The strings are the panel's own and
// are built only when they change.
//
// Two axes are used on the plot. Along the time axis a place is a part of the
// record, 0 its start and 1 its end. Up and down it is in divisions from the
// centre line, up positive.
//
// An index that can be absent is a number that counts from 1, 0 being none.
// A channel is counted from 0, as everywhere in this module.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-404, REQ-DSO-416
type View struct {
	State    State
	Skin     int           // an index of design.Skins
	Typeface int           // an index of design.Typefaces
	Persist  time.Duration // how long a trace stays; 0: one picture
	Seq      uint64        // the capture that is drawn; a Value with another is stale
	Clock    string        // date and time, for the picture that is saved; "": the scope does not know them
	Lit      string        // the target under a finger, "" none: it is drawn lit
	FirstRun bool          // nothing was set yet and no signal seen: the plot offers Auto setup (FirstKey)

	Run     Run
	Trigger Trigger
	Time    Timebase
	Memory  Memory
	Window  [2]float64 // the part of the record the plot shows; below 0 or above 1 where there is no record. Of ten divisions it has Frame.Seen
	Zoomed  [2]float64 // the part the zoom plot shows; both 0: no zoom
	Factor  Value      // the zoom's

	Selected int // the channel the vertical knobs turn
	Channels [4]Channel
	Extra    Extra
	Lines    []Line // maths and references that are on
	Marks    []Mark // cursors, measurement marks, flags; grips of their own
	Drag     Dragged

	Drawer Drawer
	Notice Notice
	Knobs  KnobMarks
	Undo   UndoList

	Bus     BusList
	Measure MeasureTable
	FFT     Spectrum
	Mask    MaskTest
}

// Reset empties v for the next picture and keeps the room of its slices.
// TRLC-LINKS: REQ-DSO-416
func (v *View) Reset() {
	*v = View{
		Lines:   v.Lines[:0],
		Marks:   v.Marks[:0],
		Drawer:  Drawer{Rows: v.Drawer.Rows[:0]},
		Undo:    UndoList{Done: v.Undo.Done[:0], Undone: v.Undo.Undone[:0]},
		Bus:     BusList{Rows: v.Bus.Rows[:0], Cells: v.Bus.Cells[:0], Actions: v.Bus.Actions[:0]},
		Measure: MeasureTable{Rows: v.Measure.Rows[:0], Actions: v.Measure.Actions[:0]},
		FFT:     Spectrum{Peaks: v.FFT.Peaks[:0], Levels: v.FFT.Levels[:0]},
		Mask:    MaskTest{Low: v.Mask.Low[:0], High: v.Mask.High[:0], Left: v.Mask.Left[:0]},
	}
}

// RunState is what the acquisition does.
// TRLC-LINKS: REQ-DSO-401
type RunState uint8

// The run states, in the head's words.
const (
	Stopped RunState = iota
	Running
	Waiting // for a trigger, in Normal or Single
	Busy    // Auto setup, a long read, a calibration
)

// Run is the head's run cell.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
type Run struct {
	State RunState
	Word  string // what to say for the state: "Auto setup"; "": the state's own word
	Note  string // the line below: "Record held", "Single", what Busy does
	Stale bool   // the traces are old: they and the readings dim together
}

// Timebase is the head's time cell.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
type Timebase struct {
	Div    Value // "time.tdiv"
	Delay  Value // "time.trig_pos", as seconds from the trigger to the centre
	Zoomed Value // of the zoom's plot, "time.zoomed"; no ID: no zoom
	Roll   bool
}

// StripCols is how many columns a miniature of the record has.
const StripCols = 192

// Memory is the head's memory cell. Its strip is a miniature of the record;
// the window drawn on it is View.Window and nothing else.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-404
type Memory struct {
	Rate  Value    // samples a second
	Depth Value    // samples in the record
	Mode  string   // in the depth's place, what the record went through: "Avg 16 · 150 kHz"
	Strip [2]Strip // the selected channel; in Bus two lines
}

// Strip is one trace of the miniature: its least and greatest place in each
// column, in divisions.
// TRLC-LINKS: REQ-DSO-404
type Strip struct {
	On        bool
	Ch        int
	Outline   bool // a column covers more than half a period
	Low, High [StripCols]float32
}

// Trigger is the trigger that is set, for the head, the tags and the drawer.
// TRLC-LINKS: REQ-DSO-403
type Trigger struct {
	Type, Mode string
	Icon       string // "edge", "pulse", ... of its type, with ".rise", ".fall" or ".both" where it has a side; "bus"
	Source     int    // the channel
	Level      Value
	At         float64 // its place in the record, below 0 or above 1 off it; a selection never moves it
}

// Channel is a channel's dock cell, trace and grip. Whether it is on is in
// State.On, once.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-410
type Channel struct {
	Scale    Value // V/div
	Position Value
	Ground   float64  // where zero volts are on the plot, in divisions
	Coupling string   // "DC", "AC", "GND"
	Probe    string   // "10×"
	Probed   float64  // the probe factor of now over the record's; 0: the same
	Limit    string   // the bandwidth limit, "20M"; "": none, or the scope has none
	Readings [2]Value // places 1 and 2
	Clipped  bool     // samples stand at the converter's end: the levels are not known
	Away     int      // Clipped, all of them: +1 the trace is above the screen, -1 below
	Used     float64  // the share of the converter's range in use, 0 to 1
	Invert   bool
}

// Alarm is the word on a channel whose levels are not known, "" when they are.
// TRLC-LINKS: REQ-DSO-403
func (c *Channel) Alarm() string {
	switch {
	case c.Away != 0:
		return "Off screen"
	case c.Clipped:
		return "Clipped"
	}
	return ""
}

// Extra is the result in the dock cell beside the channels. State.Extra says
// whether there is one.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
type Extra struct {
	ID     string // "cursors", "math", "ref1", "bus", "mask", "marker"
	Badge  string // "B", "R1"
	Title  string // "I²C", "B − A"
	Colour string // a token's name
	Word   string // a verdict: "Passing", "Failed"; "": none
	Bad    bool   // the verdict is a failure
	Values [4]Labelled
	Note   [2]string // why the verdict is none, and what to do; it stands in the counts' place
}

// Labelled is a value with a word of its own. Without a value's ID its place
// is empty.
// TRLC-LINKS: REQ-DSO-403
type Labelled struct {
	Label string
	Value Value
}

// Line is a trace that is no channel's: maths, a reference.
// TRLC-LINKS: REQ-DSO-403
type Line struct {
	ID     string // "math", "ref1": its drawer's or its result's
	Badge  string // "M", "R1": it has a tag at its zero, which can be tapped (GripsOf); "": another line of the same has it
	Colour string // a token's name
	Dashed bool
	Ground float64    // its zero on the plot, in divisions
	Window [2]float64 // the part of the record that Low and High cover
	Low    []float32  // each column's least place, in divisions
	High   []float32  // and its greatest; empty: Low is a line's points
}

// Axis is what a mark measures along.
// TRLC-LINKS: REQ-DSO-403
type Axis uint8

// The axes.
const (
	TimeAxis Axis = iota
	LevelAxis
)

// Mark is something on the plot that belongs to a value: a cursor and its
// flag, the ticks of a rise time, the mask's "Failed here", a peak's name.
// TRLC-LINKS: REQ-DSO-403
type Mark struct {
	ID       string // a grip's target: "cursor.a"; "": it cannot be dragged
	Text     string // "A", "Rise time"
	Value    Value
	Axis     Axis
	From, To [2]float64 // time, level; the same place twice: a point
	Colour   string     // a token's name
	Active   bool       // the one that Adjust or a finger moves
}

// Dragged is what a finger moves on the plot now: its value stands beside it,
// and a channel's trace is shown where it was, as one of View.Lines with the ID
// GhostID.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-405
type Dragged struct {
	ID     string // the grip's; "": nothing is dragged
	Value  Value
	Colour string // a token's name
}

// GhostID is the Line that shows where a dragged trace was.
const GhostID = "ghost"

// UndoStep is a step as the list shows it. Age is how long ago it was made, in
// seconds; negative: unknown.
// TRLC-LINKS: REQ-DSO-407
type UndoStep struct {
	Name, From, To string
	Age            float64
}

// UndoList is the steps of package history, both parts beginning at the bar
// "The settings now": Done[0] is what Undo takes back, Undone[0] what Redo does
// again. The drawer shows DrawerRows places of the whole list, the bar one of
// them, from place Top on (Scroll, At).
// TRLC-LINKS: REQ-DSO-407
type UndoList struct {
	Done, Undone []UndoStep
	Top          int
}

// undoAbove is how many undone steps stand over the bar when the list opens.
const undoAbove = 3

// Scroll sets Top to n places below where the list opens, up for n below 0, and
// returns the n that there is room for.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func (l *UndoList) Scroll(n int) int {
	rest := max(len(l.Undone)-undoAbove, 0)
	l.Top = max(min(rest+n, len(l.Undone)+1+len(l.Done)-DrawerRows), 0)
	return l.Top - rest
}

// At is what stands in place k of the drawer, from 0: Done[n-1] for n over 0,
// Undone[-n-1] for n below 0, the bar for 0; ok is false below the list's end.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func (l *UndoList) At(k int) (n int, ok bool) {
	n = l.Top + k - len(l.Undone)
	return n, k >= 0 && k < DrawerRows && n >= -len(l.Undone) && n <= len(l.Done)
}

// CellKind is what a cell of the byte lane is.
// TRLC-LINKS: REQ-DSO-401
type CellKind uint8

// The kinds of cell.
const (
	CellData CellKind = iota
	CellAddress
	CellDirection // R or W
	CellAck
	CellNoAnswer
	CellBad // a framing, parity or checksum error
)

// BusCell is a byte or a bit of a packet in the byte lane.
// TRLC-LINKS: REQ-DSO-401
type BusCell struct {
	Text string // "51", "W"
	Kind CellKind
	Part [2]float64 // of the record
}

// BusRow is a packet.
// TRLC-LINKS: REQ-DSO-403
type BusRow struct {
	Num        int   // in the list of all packets, from 1
	At         Value // from the record's trigger; choosing a packet moves none
	Address    string
	Direction  string    // "read", "write"; "": the bus has none
	Data       string    // "00 20 A5 5A"
	Meaning    [2]string // "24xx EEPROM", "write A5 5A at 0x0020"
	Error      string    // "No answer"; "": none
	Part       [2]float64
	Cell, Next int // its cells: BusList.Cells[Cell:Next]
}

// BusList is the Bus workspace: packets, bytes and trace are one selection,
// Chosen.
// TRLC-LINKS: REQ-DSO-403
type BusList struct {
	Protocol   string // "": no bus is set up
	Rows       []BusRow
	Cells      []BusCell // of all rows, row by row
	Chosen     int       // the place in Rows, from 1
	First      int       // the row that a finger moved to the top, from 1; 0: the list follows Chosen
	Total      int       // packets in the record, shown or not
	Errors     int       // of Total
	ErrorsOnly bool
	Cut        string    // what the decoder had to leave out; "": nothing
	Empty      string    // why there is no row
	Actions    []Control // the chosen row's; "Next like this" is the last, the refused have Off
}

// HistoryBars is how many bars a measurement's history has.
const HistoryBars = 32

// MeasureRow is a measurement.
// TRLC-LINKS: REQ-DSO-403
type MeasureRow struct {
	ID                                  string               // "meas.1.pkpk"
	Name                                string               // "Peak-peak"
	Colour                              string               // its channel's token, or maths'
	Now, Mean, Minimum, Maximum, Spread Value                // Spread: the deviation
	Place                               int                  // 1 or 2 in the dock cell; 0: not there
	Bars                                [HistoryBars]float32 // the latest last, 0.1 to 1 of the range; 0: none
}

// MeasureTable is the Measure workspace. It has no limit on rows.
// TRLC-LINKS: REQ-DSO-403
type MeasureTable struct {
	Rows     []MeasureRow
	Chosen   int // the place in Rows, from 1
	First    int // as BusList has it
	Captures uint64
	Actions  []Control // Remove, Reset statistics
}

// Peak is a line of the spectrum.
// TRLC-LINKS: REQ-DSO-403
type Peak struct {
	Name             string // "H1", "S1"
	Frequency, Level Value
}

// Spectrum is the FFT workspace.
// TRLC-LINKS: REQ-DSO-403
type Spectrum struct {
	Source       int // the channel
	Span, Centre Value
	Top, PerDiv  Value     // the level at the top of the plot, and of a division
	Levels       []float32 // in divisions below the top, evenly over Span
	Peaks        []Peak
	Chosen       int    // the peak the marker is on, from 1
	First        int    // as BusList has it
	Empty        string // why there is no spectrum
	Hint         string // what helps when the spectrum shows no tone, "" nothing
}

// MaskPhase is what the mask test does.
// TRLC-LINKS: REQ-DSO-403
type MaskPhase uint8

// The phases.
const (
	MaskNone MaskPhase = iota
	MaskBuilding
	MaskTesting
	MaskPaused
	MaskFailed // stopped at a failure
)

// MaskSide is on which sides of the mask a column of the record lies.
// TRLC-LINKS: REQ-DSO-403
type MaskSide uint8

// The sides; a column may lie on both.
const (
	MaskAbove MaskSide = 1 << iota
	MaskBelow
)

// MaskTest is the Mask workspace. Its verdict is in Extra.
// TRLC-LINKS: REQ-DSO-403
type MaskTest struct {
	Phase          MaskPhase
	Channel        int
	Built, Of      int // captures, while it is built
	Tested, Failed uint64
	Low, High      []float32  // the mask over View.Window, in divisions
	Left           []MaskSide // for each of these columns, where the record on the screen left it
	FailedAt       [2]float64 // the part of the record that left the mask
}

// maxKnobMarks is how many values carry a knob's mark at once: scale and
// position, time/div and delay, the trigger level, the zoom's or the
// spectrum's two, Adjust's one, and room.
const maxKnobMarks = 12

// KnobMark says which knob turns the value with that id.
// TRLC-LINKS: REQ-DSO-408
type KnobMark struct {
	ID   string // a Value's
	Knob Knob
}

// KnobMarks are the values that a knob turns now. The zero value has none. It
// is a small table and no map, so that filling it allocates nothing.
// TRLC-LINKS: REQ-DSO-408, REQ-DSO-416
type KnobMarks struct {
	n     int
	marks [maxKnobMarks]KnobMark
}

// Set gives the value id the mark of knob k, or takes it away (NoKnob). It
// reports false when the table is full or id is empty: then the value has no
// mark.
// TRLC-LINKS: REQ-DSO-408, REQ-DSO-416
func (m *KnobMarks) Set(id string, k Knob) bool {
	if id == "" {
		return false
	}
	for i := range m.marks[:m.n] {
		if m.marks[i].ID != id {
			continue
		}
		if k == NoKnob {
			m.n--
			m.marks[i] = m.marks[m.n]
			m.marks[m.n] = KnobMark{}
		} else {
			m.marks[i].Knob = k
		}
		return true
	}
	if k == NoKnob {
		return true
	}
	if m.n == len(m.marks) {
		return false
	}
	m.marks[m.n] = KnobMark{ID: id, Knob: k}
	m.n++
	return true
}

// Of is the knob that turns the value id, NoKnob when none does.
// TRLC-LINKS: REQ-DSO-408, REQ-DSO-416
func (m *KnobMarks) Of(id string) Knob {
	for i := range m.marks[:m.n] {
		if m.marks[i].ID == id {
			return m.marks[i].Knob
		}
	}
	return NoKnob
}

// All are the marks, in no order; they belong to m.
// TRLC-LINKS: REQ-DSO-408, REQ-DSO-416
func (m *KnobMarks) All() []KnobMark { return m.marks[:m.n] }
