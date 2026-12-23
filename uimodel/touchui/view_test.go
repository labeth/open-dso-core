package touchui

import (
	"strconv"
	"testing"
)

// fill builds a busy picture's view: every list has rows, every knob a mark.
// TRLC-LINKS: REQ-DSO-416
func fill(v *View, ids []string) {
	v.Reset()
	v.State = State{Workspace: Bus, Drawer: true, On: [4]bool{true, true, true, true}, Extra: true}
	v.Drawer.ID = "bus"
	for _, id := range ids {
		v.Drawer.Rows = append(v.Drawer.Rows, Control{Row: id})
		v.Bus.Rows = append(v.Bus.Rows, BusRow{Address: id, Cell: len(v.Bus.Cells), Next: len(v.Bus.Cells) + 2})
		v.Bus.Cells = append(v.Bus.Cells, BusCell{Text: id}, BusCell{Kind: CellAck})
		v.Bus.Actions = append(v.Bus.Actions, Control{Kind: Action, Label: id})
		v.Measure.Rows = append(v.Measure.Rows, MeasureRow{ID: id})
		v.Measure.Actions = append(v.Measure.Actions, Control{Kind: Remove})
		v.Lines = append(v.Lines, Line{ID: id})
		v.Marks = append(v.Marks, Mark{ID: id})
		v.Undo.Done = append(v.Undo.Done, UndoStep{Name: id})
		v.Undo.Undone = append(v.Undo.Undone, UndoStep{Name: id})
		v.FFT.Peaks = append(v.FFT.Peaks, Peak{Name: id})
		v.FFT.Levels = append(v.FFT.Levels, 1)
		v.Mask.Low = append(v.Mask.Low, -1)
		v.Mask.High = append(v.Mask.High, 1)
		v.Knobs.Set(id, Adjust)
	}
}

// A view that is filled again for the next picture allocates nothing, and
// nothing of the last picture is left in it.
// TRLC-LINKS: REQ-DSO-416
func TestAViewIsFilledAgainWithoutGarbage(t *testing.T) {
	ids := []string{"ch1.vdiv", "ch1.offset", "time.tdiv", "time.trig_pos"}
	var v View
	fill(&v, ids)
	if n := testing.AllocsPerRun(100, func() { fill(&v, ids) }); n != 0 {
		t.Errorf("%v allocations a picture", n)
	}
	v.Reset()
	n := len(v.Lines) + len(v.Marks) + len(v.Drawer.Rows) + len(v.Undo.Done) + len(v.Undo.Undone) +
		len(v.Bus.Rows) + len(v.Bus.Cells) + len(v.Bus.Actions) + len(v.Measure.Rows) + len(v.Measure.Actions) +
		len(v.FFT.Peaks) + len(v.FFT.Levels) + len(v.Mask.Low) + len(v.Mask.High) + len(v.Knobs.All())
	if n != 0 || v.Drawer.ID != "" || v.State != (State{}) {
		t.Errorf("%d rows, drawer %q, state %+v left after Reset", n, v.Drawer.ID, v.State)
	}
}

// A value has the mark of one knob, the last one given; a full table refuses.
// TRLC-LINKS: REQ-DSO-408, REQ-DSO-416
func TestKnobMarks(t *testing.T) {
	var m KnobMarks
	if m.Of("time.tdiv") != NoKnob || m.Set("", Adjust) {
		t.Error("an empty table marks a value")
	}
	for i := range maxKnobMarks {
		if !m.Set(strconv.Itoa(i), Vertical) {
			t.Fatalf("no room for mark %d", i)
		}
	}
	if m.Set("more", Adjust) || m.Of("more") != NoKnob {
		t.Error("a full table took a mark")
	}
	if !m.Set("3", Horizontal) || m.Of("3") != Horizontal || len(m.All()) != maxKnobMarks {
		t.Error("a second mark on a value did not take the first one's place")
	}
	if !m.Set("0", NoKnob) || m.Of("0") != NoKnob || m.Of(strconv.Itoa(maxKnobMarks-1)) != Vertical {
		t.Error("taking one mark away touched another")
	}
	if !m.Set("more", Adjust) || m.Of("more") != Adjust {
		t.Error("no room after a mark was taken away")
	}
}

// Two frames can be compared, and none has room for a slice that LayoutOf
// would have to allocate.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func TestAFrameIsComparable(t *testing.T) {
	var a, b Frame
	b.Cells[CellTools].Max.X = 1
	if a == b || CellTools != CellCount-1 || HeadLeave != HeadCount-1 || int(HeadRun) != int(Mask)+1 {
		t.Error("frames, or the places in them, do not fit")
	}
}
