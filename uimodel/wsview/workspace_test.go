package wsview

import (
	"testing"

	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The touch layout's names mean this package's workspaces, both ways, and a
// number that is none is Scope.
// TRLC-LINKS: REQ-DSO-401
func TestWorkspacesOfTheTouchLayout(t *testing.T) {
	want := map[WS]touchui.Workspace{Scope: touchui.Scope, Bus: touchui.Bus, Spectrum: touchui.FFT, Measure: touchui.Measure, Compare: touchui.Mask}
	if len(want) != Count {
		t.Fatalf("%d workspaces of %d are named", len(want), Count)
	}
	for w, u := range want {
		if w.Workspace() != u || WSOf(u) != w {
			t.Errorf("%s is %d there and %d back", IDs[w], w.Workspace(), WSOf(u))
		}
	}
	if WS(-1).Workspace() != touchui.Scope || WS(Count).Workspace() != touchui.Scope || WSOf(Count) != Scope {
		t.Error("a number that is no workspace is not Scope")
	}
}
