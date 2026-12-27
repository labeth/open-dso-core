// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"testing"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/streamwire"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// pagedStream is a stopped stream of three lines.
type pagedStream struct {
	viewStream
	line string
}

// TRLC-LINKS: REQ-DSO-018
func (s *pagedStream) Snapshot() streamwire.View {
	return streamwire.View{State: streamwire.Stopped, Lines: 3, TriggerLine: -1}
}

// TRLC-LINKS: REQ-DSO-018
func (s *pagedStream) Window(int, int) streamwire.Page {
	return streamwire.Page{Lines: []string{s.line, s.line, s.line}, Total: 3}
}

// A second stream that ended with as many lines as the one before shows its own.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-168
func TestAnotherStreamsLinesAreItsOwn(t *testing.T) {
	c, _, _ := newC(t)
	s := &pagedStream{line: "one"}
	c.mu.Lock()
	c.stream, c.ui.ws, c.decProto, c.decMode = s, wsview.Bus, framecalc.ProtoUART, decModeStream
	c.mu.Unlock()
	page := func() string {
		var hud render.HUD
		c.FillStreamHUD(&hud)
		if len(hud.StreamPage.Lines) == 0 {
			t.Fatal("no lines")
		}
		return hud.StreamPage.Lines[0]
	}
	if got := page(); got != "one" {
		t.Fatalf("the first stream's line is %q", got)
	}
	s.line = "two"
	c.RefuseStream("a start of its own")
	c.startStream()
	if got := page(); got != "two" {
		t.Errorf("the second stream's line is %q", got)
	}
}
