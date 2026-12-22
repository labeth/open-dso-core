// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"testing"
)

// On a scope without the audio or the decoded stream (the DL+) the SOUND
// and Stream views' knobs change no hidden setting: they say why.
// TRLC-LINKS: REQ-DSO-313, REQ-DSO-213
func TestAbsentViewsKnobsSayWhy(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	c.stream = nil
	c.hw = absentHW{why: map[string]string{featSound: "WHY-SOUND", featStream: "WHY-STREAM"}}
	r.show(toneFrame(""))
	boardKey(c, KeyF3, KeyF3, KeyF3, KeyF3)
	if c.snap().hasSound || c.snap().hasStream {
		t.Fatal("the rig has a stream")
	}
	snd := c.snd.Settings()
	for name, do := range map[string]func(){
		"Adjust":        func() { boardKnob(c, KnobAdjust, 1) },
		"Position":      func() { boardKnob(c, KnobHorizPos, 1) },
		"Adjust push":   func() { boardKey(c, KeyAdjustPush) },
		"Position push": func() { boardKey(c, KeyHorizPosPush) },
	} {
		c.toast("", 0)
		do()
		if n := c.PanelStatus().Notice; !strings.Contains(n, "WHY-SOUND") {
			t.Errorf("SOUND %s: notice %q", name, n)
		}
	}
	if c.snd.Settings() != snd {
		t.Errorf("SOUND's settings changed: %+v", c.snd.Settings())
	}
	boardKey(c, KeyF2, KeyF2, KeyF2)
	trig := c.decTrig
	boardKnob(c, KnobAdjust, 1)
	if n := c.PanelStatus().Notice; c.decTrig != trig || !strings.Contains(n, "WHY-STREAM") {
		t.Errorf("Stream Adjust: stops %d->%d, notice %q", trig, c.decTrig, n)
	}
}
