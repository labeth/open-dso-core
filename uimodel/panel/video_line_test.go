// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import "testing"

// The Line row takes the lines the chosen standard has; from PAL to NTSC a
// line past the 525th becomes the last.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-212
func TestTheVideoLineRowFollowsTheStandard(t *testing.T) {
	c, _, _ := newC(t)
	set := func(id, v string) bool { return c.SheetSet(id, nil, v).OK }
	if !set("trig.type", "Video") || !set("trig.video_line", "600") {
		t.Fatal("PAL refuses line 600")
	}
	if !set("trig.video_std", "NTSC") || rowText(c, "trig.video_line") != "525" {
		t.Fatalf("NTSC with line %s", rowText(c, "trig.video_line"))
	}
	if set("trig.video_line", "600") {
		t.Fatal("NTSC takes line 600")
	}
}
