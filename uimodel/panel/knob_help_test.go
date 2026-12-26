// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// A help text that says which knob does a thing names the one that does it:
// the fine marker, the packets and the transcript are Adjust's, never
// Position's.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-213
func TestHelpNamesTheKnobThatDoesIt(t *testing.T) {
	for _, x := range []struct{ id, says, not string }{
		{"view.marker", "Adjust steps it peak to peak; pushed", "Position"},
		{"time.zoom_pos", "follows Adjust", "it moves packet"},
		{"bus.stream_screen", "Adjust, once pushed, scrolls it", "Position"},
	} {
		r := rowByID[x.id]
		if text := r.help + " " + r.knob; !strings.Contains(text, x.says) || strings.Contains(text, x.not) {
			t.Errorf("%s: %q", x.id, text)
		}
	}
	// what the knobs do, the texts' ground
	s := &sv{viewMode: viewFFT}
	s.ui.ws = wsview.Spectrum
	if _, second := adjustJobs(s); second != "fine marker" {
		t.Errorf("Adjust's push in SPECTRUM: %q", second)
	}
}
