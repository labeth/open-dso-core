// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/settings"
)

// The rows of the look, reached and set with the keys: each choice is on an
// F-key, changes its own part at once and leaves the others, and the picture
// and the status name it.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-324
func TestLookRowsWithTheKeys(t *testing.T) {
	c, _, _ := newC(t)
	if v := c.View(); v.Layout.Skin != 0 || v.Layout.Typeface != 0 || rowText(c, "sys.skin") != "Leaf" || rowText(c, "sys.mode") != "Night" ||
		rowText(c, "sys.typeface") != "Standard" || rowText(c, "sys.cvd") != "Off" {
		t.Fatalf("power-on: %+v", v.Layout)
	}
	press(t, c, "help") // the SYS tab
	to := func(id string) {
		t.Helper()
		for range 20 {
			if curRow(&c.ui).id == id {
				return
			}
			turn(c, "adjust", 1)
		}
		t.Fatalf("Adjust does not reach %s: on %s", id, curRow(&c.ui).id)
	}
	scheme, mode, cvd, face := 0, 0, false, 0
	check := func(what string) {
		t.Helper()
		v := c.View()
		if want := design.SkinOf(scheme, mode, cvd); v.Layout.Skin != want || v.Layout.Typeface != face || v.Sheet == nil {
			t.Fatalf("%s: skin %s in typeface %d, want %s in %d", what, design.Skins[v.Layout.Skin].Name, v.Layout.Typeface, design.Skins[want].Name, face)
		}
		if d, _ := c.Snapshot(); d.Skin != skinName(v.Layout.Skin) || d.Typeface != typefaceName(face) {
			t.Fatalf("%s: the status names %q and %q", what, d.Skin, d.Typeface)
		}
	}
	keys := []string{"F1", "F2", "F3", "F4", "F5"}
	if c.View().Sheet.Guide == nil {
		t.Fatal("the Help row shows no guide")
	}
	press(t, c, "display") // the VIEW tab, where how the screen looks is set
	to("sys.skin")
	if sh := c.View().Sheet; sh.Guide != nil || sh.Side.Value != "Leaf" {
		t.Fatalf("the Colours row's side: %+v, guide %d lines", sh.Side, len(sh.Guide))
	}
	for i := range design.Schemes {
		press(t, c, keys[i])
		scheme = i
		check("Colours " + keys[i])
	}
	turn(c, "adjust", 1)
	for i := range design.Modes {
		press(t, c, keys[i])
		mode = i
		check("Mode " + keys[i])
	}
	to("sys.cvd")
	press(t, c, "F2")
	cvd = true
	check("Colour-blind traces on")
	to("sys.typeface")
	for i := range design.Typefaces {
		press(t, c, keys[i])
		face = i
		check("Typeface " + keys[i])
	}
	press(t, c, "menu")
	press(t, c, "display")
	if v := c.View(); v.Sheet != nil || !v.Layout.Focus || v.Layout.Skin != len(design.Skins)-1 || v.Layout.Typeface != face {
		t.Fatalf("the focus view: %+v", v.Layout)
	}
}

// The look is the instrument's: set by a page as any row, kept over a
// restart, left alone by Default Setup and by a recalled setup, and the
// default for a file that has none or a name nothing has.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-324
func TestLookIsKept(t *testing.T) {
	a, _, _ := newC(t)
	set := func(id, label string) {
		t.Helper()
		if res := a.SheetSet(id, nil, label); !res.OK || rowText(a, id) != label {
			t.Fatalf("%s %s: %+v, the row %q", id, label, res, rowText(a, id))
		}
	}
	for _, s := range design.Schemes {
		for _, m := range design.Modes {
			set("sys.skin", s)
			set("sys.mode", m)
		}
	}
	for _, f := range design.Typefaces {
		set("sys.typeface", f.Label)
	}
	for _, id := range []string{"sys.skin", "sys.mode", "sys.typeface", "sys.cvd"} {
		if res := a.SheetSet(id, nil, "Plaid"); res.OK {
			t.Fatalf("%s took a choice there is not", id)
		}
	}
	set("sys.skin", "Flint")
	set("sys.mode", "Day")
	set("sys.cvd", "On")
	set("sys.typeface", "Serif")
	kept := func(c *Controller, what string) {
		t.Helper()
		if v := c.View(); design.Skins[v.Layout.Skin].Name != "flint-day-cvd" || design.Typefaces[v.Layout.Typeface].Name != "serif" {
			t.Fatalf("%s: %+v", what, v.Layout)
		}
	}
	if res := a.SheetAction("sys.default", ""); !res.OK {
		t.Fatalf("Default setup: %+v", res)
	}
	kept(a, "Default setup")
	saved := a.SettingsView()
	if saved.Screen.Skin != "flint-day-cvd" || saved.Screen.Typeface != "serif" {
		t.Fatalf("saved %+v", saved.Screen)
	}
	b, _, _ := newC(t)
	b.ApplySettingsView(saved)
	kept(b, "a restart")
	setup := saved
	setup.Screen = settings.Screen{} // what a setup memory holds
	b.ApplySettingsView(setup)
	kept(b, "a recalled setup")
	saved.Screen.Skin, saved.Screen.Typeface = "plaid", "runes"
	b.ApplySettingsView(saved)
	if v := b.View(); v.Layout.Skin != 0 || v.Layout.Typeface != 0 || b.SettingsView().Screen.Skin != "" || b.SettingsView().Screen.Typeface != "" {
		t.Fatalf("unknown names: %+v", v.Layout)
	}
	for id, want := range map[string]string{"sys.skin": "Leaf", "sys.mode": "Night", "sys.cvd": "Off", "sys.typeface": "Standard"} {
		if err := rowByID[id].def(a); err != nil || rowText(a, id) != want {
			t.Fatalf("%s: its default: %v, %q", id, err, rowText(a, id))
		}
	}
}

// The Typeface row says which typeface goes with the colours; choosing
// colours never changes the letters.
// TRLC-LINKS: REQ-DSO-324
func TestTypefaceIsOnlySuggested(t *testing.T) {
	c, _, _ := newC(t)
	c.SheetSet("sys.skin", nil, "Birch")
	if got := rowText(c, "sys.typeface"); got != "Standard" {
		t.Fatalf("Birch chosen: the typeface is %q", got)
	}
	long := func() string { return rowByID["sys.typeface"].longText(c.snap()) }
	if got := long(); got != "Standard · Birch goes with Serif" {
		t.Fatalf("the row says %q", got)
	}
	c.SheetSet("sys.typeface", nil, "Serif")
	if got := long(); got != "Serif · goes with Birch" {
		t.Fatalf("the row says %q", got)
	}
}
