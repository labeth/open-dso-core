package touchui

import (
	"go/parser"
	"go/token"
	"image"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// What nobody has set is the design's default: a squeezed drawer, nothing
// claimed of the board, traces by the FPGA, no knob's mark, a value that is
// there and fresh.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402
func TestZeroValuesAreTheDefaults(t *testing.T) {
	var v View
	if v.State.Fit != Squeezed {
		t.Errorf("an unset drawer fit is %d, want Squeezed", v.State.Fit)
	}
	if b := v.State.Board; b.NarrowPlane || b.FastTraces {
		t.Errorf("an unset board claims %+v", b)
	}
	var f Frame
	if f.Traces != ByFPGA || f.Drawer != (image.Rectangle{}) {
		t.Errorf("an unset frame has traces by %d and drawer %v", f.Traces, f.Drawer)
	}
	var c Control
	if c.Knob != NoKnob || c.Off != "" || c.Value.Why != "" || c.Value.Stale {
		t.Errorf("an unset control is %+v", c)
	}
	if v.Drawer.ID != "" || v.Notice.ID != "" || len(v.Undo.Done) != 0 || len(v.Knobs.All()) != 0 {
		t.Error("an unset view shows a drawer, a notice, a step or a knob's mark")
	}
	if v.Bus.Chosen != 0 || v.Measure.Chosen != 0 || v.FFT.Chosen != 0 || v.Extra.ID != "" {
		t.Error("an unset view has a choice or a result")
	}
}

// A State can be compared and be a map's key, so that a caller may keep the
// Frame of the state it had.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func TestAStateIsComparable(t *testing.T) {
	a := State{On: [4]bool{true}}
	b := a
	if a != b {
		t.Error("a copied state differs")
	}
	b.Fit = Still
	if a == b {
		t.Error("the drawer fit does not count")
	}
	if n := len(map[State]bool{a: true, b: true}); n != 2 {
		t.Errorf("%d states of 2 in a map", n)
	}
}

// The contracts lean on nothing of this module but each other, so that the
// panel, the renderer and a board can all use them.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-407
func TestTheContractsImportNoOtherPackage(t *testing.T) {
	for _, dir := range []string{".", "../gesture", "../history"} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: no Go files (%v)", dir, err)
		}
		for _, name := range files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, im := range f.Imports {
				path, err := strconv.Unquote(im.Path.Value)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(path, ".") && (dir != "." || !strings.HasSuffix(path, "/uimodel/gesture")) {
					t.Errorf("%s imports %s", name, path)
				}
			}
		}
	}
}
