// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"image"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// shellTexts are the texts of scene s in look look, as its first picture draws
// them: no pane or reading held where an earlier scene had it.
// TRLC-LINKS: REQ-DSO-309
func shellTexts(s rendertest.Scene, look design.Look) ([]render.TextRun, *render.Image565) {
	s.HUD.UI.Layout.Skin, s.HUD.UI.Layout.Typeface = look.Skin, look.Typeface
	sf := render.NewImage565(&render.Metrics800x480)
	render.ResetShellHold()
	return render.RecordTexts(sf, func() { render.Render(sf, s.Frame, s.HUD) }), sf
}

// shellScene is the frame's scene of that name.
// TRLC-LINKS: REQ-DSO-309
func shellScene(t *testing.T, name string) rendertest.Scene {
	t.Helper()
	for _, s := range rendertest.ShellScenes() {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no scene %s", name)
	return rendertest.Scene{}
}

// lookPix is look look's token as the display has it.
// TRLC-LINKS: REQ-DSO-322
func lookPix(t *testing.T, look design.Look, name string) uint16 {
	t.Helper()
	c, ok := design.Skins[look.Skin].Colour(name)
	if !ok {
		t.Fatalf("no token %s", name)
	}
	return on565(c)
}

// busyScene is the Scope with everything that waits or works at once.
// TRLC-LINKS: REQ-DSO-309
func busyScene() rendertest.Scene {
	h := rendertest.DesignHUD()
	h.Busy, h.BusyPct, h.AutosetBusy = "READ", 42, true
	h.UI.HasProgress, h.UI.Progress, h.Notice = true, 0.4, "Averaging 26 of 64"
	return rendertest.Scene{Name: "busy", Frame: rendertest.DesignFrame(), HUD: h}
}

// Each accent has one job in every skin: the trigger's colour is on the
// trigger's own marks and texts only, never on what waits, works or is merely
// said; the selection's is no text's, but the lit key's and the open tab's.
// TRLC-LINKS: REQ-DSO-334
func TestOneJobAColour(t *testing.T) {
	trigger := regexp.MustCompile(`^(T|0|Now: .*|CH[1-4]|[^a-z]*[mµn]?V|UART.*|SPI.*|.*any byte.*|55 AA)$`)
	picked := map[string]bool{"Trig": true, "Bus": true, "File": true} // the open tab
	for n, sk := range design.Skins {
		for _, s := range append(rendertest.ShellScenes(), busyScene()) {
			runs, _ := shellTexts(s, design.Look{Skin: n})
			trig, accent := render.PlainToken("trigger"), render.PlainToken("accent")
			for _, r := range runs {
				if r.C == trig && !trigger.MatchString(r.S) {
					t.Errorf("%s in %s: %q is in the trigger's colour", s.Name, sk.Name, r.S)
				}
				if r.C == accent && accent != render.PlainToken("text") && accent != render.PlainToken("fft-cursor") && !regexp.MustCompile(`^F[1-5]$`).MatchString(r.S) && !picked[r.S] {
					t.Errorf("%s in %s: %q is in the selection's colour", s.Name, sk.Name, r.S)
				}
			}
		}
	}
}

// No two colours that mean something are one: the trigger, the selection, a
// running and a stopped record, and the channels, in every skin. Birch has no
// accent: what is selected is a block of its ink, as a running record is said.
// TRLC-LINKS: REQ-DSO-334, REQ-DSO-322
func TestRolesShareNoColour(t *testing.T) {
	roles := []string{"trigger", "accent", "run", "stop", "c1", "c2", "c3", "c4"}
	for _, sk := range design.Skins {
		seen := map[design.RGB]string{}
		for _, r := range roles {
			c, ok := sk.Colour(r)
			if !ok {
				t.Fatalf("%s has no %s", sk.Name, r)
			}
			ink := r == "run" && strings.HasPrefix(sk.Name, "birch")
			if o, taken := seen[c]; taken && (!ink || o != "accent") {
				t.Errorf("%s: %s and %s are one colour", sk.Name, o, r)
			}
			seen[c] = r
		}
	}
}

// The key column holds its tags, whole words, in every typeface and every
// scheme, whichever of them is selected: two columns are clear on each side
// of the letters, of the rail's line, the selection's mark and the edge.
// TRLC-LINKS: REQ-DSO-334, REQ-DSO-324
func TestTheKeyColumnHoldsItsTags(t *testing.T) {
	const left, gap = 800 - render.ShellRailW, 2
	for skin, sk := range design.Skins {
		if sk.Mode != 0 || sk.CVD { // its colours differ, not the selection's shape
			continue
		}
		for face, tf := range design.Typefaces {
			for ws := range wsview.Short {
				s := rendertest.ShellScenes()[0]
				s.HUD.UI.WS = wsview.WS(ws)
				runs, sf := shellTexts(s, design.Look{Skin: skin, Typeface: face})
				at := sk.Name + "/" + tf.Name + ", " + wsview.Short[ws] + " selected"
				tags := 0
				for _, r := range runs {
					if r.X < left || r.Y < 24 || r.Y > 456 {
						continue
					}
					tags++
					if want := [2]string{"F" + strconv.Itoa((tags+1)/2), wsview.Short[(tags-1)/2]}[(tags-1)%2]; r.S != want {
						t.Fatalf("%s: %q where %q belongs", at, r.S, want)
					}
					if r.Ink.Min.X < left+1+gap || r.Ink.Max.X > 800-gap {
						t.Errorf("%s: %q spans %d–%d in the column %d–800", at, r.S, r.Ink.Min.X, r.Ink.Max.X, left)
						continue
					}
					ground := on565Pixel(sf, r.Ink.Min.X-1, r.Ink.Min.Y-1)
					for y := r.Ink.Min.Y - gap; y < r.Ink.Max.Y+gap; y++ {
						for x := r.Ink.Min.X - gap; x < r.Ink.Max.X+gap; x++ {
							if !image.Pt(x, y).In(r.Ink) && on565Pixel(sf, x, y) != ground {
								t.Fatalf("%s: %q at %v is not clear at %d,%d", at, r.S, r.Ink, x, y)
							}
						}
					}
				}
				if tags != 10 {
					t.Fatalf("%s: %d texts in the key column", at, tags)
				}
			}
		}
	}
}

// The spectrum says the marked peak's frequency once, in the table, with the
// channel over it; its name is beside the peak, whose tip is under the top
// of the axis.
// TRLC-LINKS: REQ-DSO-216, REQ-DSO-320
func TestTheSpectrumSaysAPeakOnce(t *testing.T) {
	look := design.DefaultLook(800)
	s := shellScene(t, "shell_ws_spectrum")
	runs, sf := shellTexts(s, design.DefaultLook(800))
	once, chan1, top, tag := 0, false, false, image.Rectangle{}
	for _, r := range runs {
		if strings.Contains(r.S, "1.00 MHz") && r.Y > 24 {
			once++
		}
		chan1 = chan1 || r.S == "CH1" && r.Y > 24 && r.Y < 48
		top = top || r.S == "10 dB"
		if r.S == "H1" && r.Y > 100 {
			tag = r.Ink
		}
	}
	if once != 1 || !chan1 || !top || tag.Empty() {
		t.Fatalf("1.00 MHz %d times, the table's channel %v, the axis to 10 dB %v, the marker's name at %v", once, chan1, top, tag)
	}
	c2, highest := lookPix(t, look, "c2"), 480 // CH2 has 25/70 of the source's volts: its peak is 8.9 dB under 0, not on it
	for y := 130; y < 400; y++ {
		for x := 40; x < 760; x++ {
			if on565Pixel(sf, x, y) == c2 {
				highest = min(highest, y)
			}
		}
	}
	if highest < 174 || highest > 182 {
		t.Errorf("CH2's highest peak's tip is at row %d", highest)
	}
}

// The eye's table counts the folded bits; the line over it does not again.
// TRLC-LINKS: REQ-DSO-214
func TestTheEyeCountsItsBitsOnce(t *testing.T) {
	runs, _ := shellTexts(shellScene(t, "shell_ws_bus_eye"), design.DefaultLook(800))
	count, captures := 0, false
	for _, r := range runs {
		if strings.Contains(r.S, "212") {
			count++
		}
		captures = captures || r.S == "9 captures"
	}
	if count != 1 || !captures {
		t.Fatalf("212 UI written %d times, the captures %v", count, captures)
	}
}

// The stream says its state and counts on one line, faults in the fault's
// colour, and leaves the keys' jobs to the foot.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestTheStreamIsOneLineOfCounts(t *testing.T) {
	s := shellScene(t, "shell_ws_bus_stream")
	b := *s.HUD.UI.Bus
	b.Msg = append(b.Msg[:0:0], b.Msg...)
	b.Msg[1].Text = "37961 units  8.78k/s  errors 25671  lost 0"
	s.HUD.UI.Bus = &b
	runs, _ := shellTexts(s, design.DefaultLook(800))
	bad, lines := false, 0
	for _, r := range runs {
		if strings.Contains(r.S, "Run/Stop") || strings.HasPrefix(r.S, "Adjust:") {
			t.Errorf("the pane explains the keys: %q", r.S)
		}
		switch {
		case r.S == "errors 25671":
			bad = r.C == render.PlainToken("danger-fg")
		case r.S == "lost 0" && r.C != render.PlainToken("text") && r.C != render.PlainToken("fg"):
			t.Errorf("%q is in %v", r.S, r.C)
		}
		if strings.Contains(r.S, "48 69 20 55") {
			lines++
		}
	}
	if !bad || lines != render.ShellStreamRows {
		t.Errorf("25671 errors in the fault's colour: %v; %d lines of %d", bad, lines, render.ShellStreamRows)
	}
}

// Nothing is written over Sound's trace: the plot is the same whatever the
// figures say, and its levels stand right of the trace.
// TRLC-LINKS: REQ-DSO-272, REQ-DSO-273
func TestSoundWritesNothingOverItsTrace(t *testing.T) {
	look := design.DefaultLook(800)
	for _, name := range []string{"shell_ws_sound_mod", "shell_ws_sound_take"} {
		s := shellScene(t, name)
		runs, sf := shellTexts(s, design.DefaultLook(800))
		right := 0
		for y := 285; y < 430; y++ {
			for x := range 760 {
				if c := on565Pixel(sf, x, y); c == lookPix(t, look, "c1") || c == lookPix(t, look, "c2") {
					right = max(right, x)
				}
			}
		}
		levels := 0
		for _, r := range runs {
			if r.Y > 262 && r.Y < 440 && strings.HasSuffix(r.S, "V") {
				if levels++; r.Ink.Min.X <= right {
					t.Errorf("%s: %q at %v, the trace runs to %d", name, r.S, r.Ink, right)
				}
			} else if r.Y > 285 && r.Y < 400 && r.X < 760 {
				t.Errorf("%s: %q is over the trace at %v", name, r.S, r.Ink)
			}
		}
		if levels < 2 {
			t.Errorf("%s: %d levels", name, levels)
		}
	}
}

// A settings sheet has one left edge a column, and its preview shows the
// trigger's level.
// TRLC-LINKS: REQ-DSO-212
func TestTheSheetHasOneEdgeAColumn(t *testing.T) {
	look := design.Look{}
	s := shellScene(t, "shell_ws_sheet")
	runs, sf := shellTexts(s, design.Look{})
	level := false
	for _, r := range runs {
		if r.Y < 60 || r.Y > 454 || r.X > 800-92 {
			continue
		}
		switch {
		case r.S == "T":
			level = on565Pixel(sf, r.Ink.Min.X-3, r.Ink.Min.Y) == lookPix(t, look, "trigger")
		case r.X < 200 && r.X != 22, r.X > 366 && r.X != 386:
			t.Errorf("%q starts at %d", r.S, r.X)
		}
	}
	if !level {
		t.Error("the preview has no trigger level")
	}
}

// Every figure's sign is a minus and every micro a µ.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-311
func TestOneMinusAndOneMicro(t *testing.T) {
	wrong := regexp.MustCompile(`(^|[ (=:])-[0-9]|[0-9 /]us\b`)
	for _, s := range rendertest.ShellScenes() {
		runs, _ := shellTexts(s, design.Look{})
		for _, r := range runs {
			if wrong.MatchString(r.S) {
				t.Errorf("%s: %q", s.Name, r.S)
			}
		}
	}
}

// The head's dividers stand at the same columns whatever it says.
// TRLC-LINKS: REQ-DSO-333
func TestTheHeadsDividersStandStill(t *testing.T) {
	look := design.DefaultLook(800)
	var want []int
	for i, set := range []func(h *render.HUD){
		func(*render.HUD) {},
		func(h *render.HUD) { h.TdivS = 2.5e-9 },
		func(h *render.HUD) { h.TdivS, h.SampleS = 50, 1.0/3 },
		func(h *render.HUD) { h.Zoom = 10 },
		func(h *render.HUD) { h.TrigLvlV = -123.4e-3 },
		func(h *render.HUD) { h.Ch[1].Show = false },
		func(h *render.HUD) { h.Running = false },
	} {
		h := rendertest.DesignHUD()
		set(&h)
		_, sf := shellTexts(rendertest.Scene{Frame: rendertest.DesignFrame(), HUD: h}, design.DefaultLook(800))
		var at []int
		for x := 600; x < 720; x++ {
			whole := true
			for y := 6; y < 17; y++ {
				whole = whole && on565Pixel(sf, x, y) == lookPix(t, look, "divider")
			}
			if whole {
				at = append(at, x)
			}
		}
		if want == nil {
			want = at
		}
		if len(at) != 2 || len(want) != 2 || at[0] != want[0] || at[1] != want[1] {
			t.Errorf("head %d: dividers at %v, first at %v", i, at, want)
		}
	}
}

// Wherever a knob is named in the foot its push is told too, when it has a
// job, and the key's next view is always named.
// TRLC-LINKS: REQ-DSO-333, REQ-DSO-213
func TestTheFootTellsEveryPush(t *testing.T) {
	for _, s := range rendertest.ShellScenes() {
		pn := s.HUD.UI
		if pn.Sheet != nil || pn.Confirm != nil || pn.Layout.Focus || pn.Picker != nil {
			continue
		}
		runs, _ := shellTexts(s, design.DefaultLook(800))
		pushes, again := 0, false
		for _, r := range runs {
			if r.Y >= 456 {
				pushes += strings.Count(r.S, "⤓")
				again = again || strings.Contains(r.S, " again")
			}
		}
		if pushes < 2 || !again {
			t.Errorf("%s: %d pushes in the foot, the key's next view %v", s.Name, pushes, again)
		}
	}
}

// A packet that the record cuts, or that is read on a clipped trace, says so
// where the others say OK, in the warning's colour and whole.
// TRLC-LINKS: REQ-DSO-214
func TestADoubtfulPacketSaysSo(t *testing.T) {
	for _, word := range []string{"Cut", "Clipped"} {
		s := busScene(t)
		b := *s.HUD.UI.Bus
		b.Lines = slices.Clone(b.Lines)
		b.Lines[1].Doubt, b.Lines[1].Sel = word, false
		s.HUD.UI.Bus = &b
		runs, _ := shellTexts(s, design.DefaultLook(800))
		if !slices.ContainsFunc(runs, func(r render.TextRun) bool { return r.S == word && r.C == render.PlainToken("warn") }) {
			t.Errorf("no %q in the list", word)
		}
	}
}
