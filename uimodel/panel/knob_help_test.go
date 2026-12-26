// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/analysis"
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

// The eye says how it is cleared: BUS's key again and F5 there; Adjust's push
// is the sample point's.
// TRLC-LINKS: REQ-DSO-215, REQ-DSO-211
func TestTheEyeSaysTheKeysThatClearIt(t *testing.T) {
	if why := eyeWhyText(analysis.EyeUIInconsistent, 0); !strings.Contains(why, "F2, then F5") || strings.Contains(why, "Adjust") {
		t.Errorf("%q", why)
	}
}

// The help of a key and of a knob's push says what they do in every
// workspace: a channel key switches its channel, never opens its tab; the
// Position push is no centre in SPECTRUM's Sound view; Display opens the VIEW
// tab where there is no focus view; Sound's Adjust push has its job; and a
// saved setup names what it leaves out.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-211
func TestHelpOfKeysAndPushesIsTrueEverywhere(t *testing.T) {
	keys, sound := guideText(guideKeyPage()), guideText(guideWS(wsview.Spectrum, 2))
	for _, x := range []struct{ what, text, says, not string }{
		{"channel row", rowByID["ch1.on"].knob, "key switches the channel on or off", "key opens this tab"},
		{"trigger position", rowByID["time.trig_pos"].knob, "Sound", "always"},
		{"setup 1", rowByID["file.setup1"].help, "but the colours, the typeface, the screen saver and the mask", "stores every setting and"},
		{"key page, Horizontal push", keys, "Sound: a take to its trigger", "centre, always"},
		{"key page, Display", keys, "the VIEW tab", "again or F1-F5: back\n"},
		{"SPECTRUM's page", sound, "clear, arm, swap inputs, take a point", ""},
	} {
		if !strings.Contains(x.text, x.says) || x.not != "" && strings.Contains(x.text, x.not) {
			t.Errorf("%s: %q", x.what, x.text)
		}
	}
	c, _, _ := newC(t)
	c.mu.Lock()
	c.chDisp[0] = true
	c.mu.Unlock()
	tapKey(c, KeyCh1)
	if c.ui.open || c.chDisp[0] {
		t.Errorf("the 1 key: menu open %v, channel shown %v", c.ui.open, c.chDisp[0])
	}
}
