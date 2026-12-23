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
	start := design.DefaultLook(800)
	if v := c.View(); v.Layout.Skin != start.Skin || v.Layout.Typeface != start.Typeface || rowText(c, "sys.skin") != "Flint" || rowText(c, "sys.mode") != "Night" ||
		rowText(c, "sys.typeface") != "Condensed" || rowText(c, "sys.cvd") != "Off" {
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
	scheme, mode, cvd, face := design.Skins[start.Skin].Scheme, 0, false, start.Typeface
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
	if sh := c.View().Sheet; sh.Guide != nil || sh.Side.Value != "Flint" {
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
// restart, left alone by the Default Setup key and by a recalled setup, put
// back by a factory reset, and the default for a name nothing has.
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
	press(t, a, KeyDefaultSetup)
	kept(a, "the Default Setup key")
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
	fresh := func(c *Controller, what string) {
		t.Helper()
		if v, sc := c.View(), c.SettingsView().Screen; v.Layout.Skin != design.SkinIndex("flint-night") || v.Layout.Typeface != design.TypefaceIndex("condensed") || sc.Skin != "flint-night" || sc.Typeface != "condensed" {
			t.Fatalf("%s: %+v, saved %+v", what, v.Layout, sc)
		}
	}
	fresh(b, "unknown names")
	saved.Screen.Skin, saved.Screen.Typeface = "flint-day-cvd", "serif"
	b.ApplySettingsView(saved)
	kept(b, "the names again")
	if res := b.SheetAction("sys.default", ""); !res.OK {
		t.Fatalf("Factory reset: %+v", res)
	}
	fresh(b, "a factory reset")
	for id, want := range map[string]string{"sys.skin": "Flint", "sys.mode": "Night", "sys.cvd": "Off", "sys.typeface": "Condensed"} {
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
	if got := rowText(c, "sys.typeface"); got != "Condensed" {
		t.Fatalf("Birch chosen: the typeface is %q", got)
	}
	long := func() string { return rowByID["sys.typeface"].longText(c.snap()) }
	if got := long(); got != "Condensed · Birch goes with Serif" {
		t.Fatalf("the row says %q", got)
	}
	c.SheetSet("sys.typeface", nil, "Serif")
	if got := long(); got != "Serif · goes with Birch" {
		t.Fatalf("the row says %q", got)
	}
}

// What an instrument looks like at power-on: one with nothing saved in the
// default look; one whose saved settings name no look as it did, in Leaf, Night
// and Standard, whether that was picked or never touched, its file unchanged; a
// pick of Leaf stays Leaf; and a larger screen in Leaf, also after a factory
// reset.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-324
func TestTheLookAtPowerOn(t *testing.T) {
	look := func(c *Controller) string {
		v := c.View().Layout
		return design.Skins[v.Skin].Name + " " + design.Typefaces[v.Typeface].Name
	}
	fresh, _, _ := newC(t)
	if got := look(fresh); got != "flint-night condensed" {
		t.Errorf("nothing saved: %s", got)
	}
	old := fresh.SettingsView()
	old.Screen = settings.Screen{Set: true, SaverMin: 15, OffMin: 60} // as Leaf in Night was kept
	b, _, _ := newC(t)
	b.ApplySettingsView(old)
	if got, sc := look(b), b.SettingsView().Screen; got != "night standard" || sc != old.Screen {
		t.Errorf("an older file: %s, saved again as %+v", got, sc)
	}
	fresh.SheetSet("sys.skin", nil, "Leaf")
	fresh.SheetSet("sys.typeface", nil, "Standard")
	c, _, _ := newC(t)
	c.ApplySettingsView(fresh.SettingsView())
	if got := look(c); got != "night standard" {
		t.Errorf("Leaf and Standard picked: %s", got)
	}
	unset := old
	unset.Screen = settings.Screen{} // a file with no word of the screen
	d, _, _ := newC(t)
	d.ApplySettingsView(unset)
	if got := look(d); got != "flint-night condensed" {
		t.Errorf("a file that names no look: %s", got)
	}
	big, _, _ := newC(t)
	big.SetScreen(1024, 600)
	if got := look(big); got != "night standard" {
		t.Errorf("a 1024 x 600 screen: %s", got)
	}
	big.SheetSet("sys.skin", nil, "Copper")
	big.SheetAction("sys.default", "")
	if got := look(big); got != "night standard" {
		t.Errorf("a 1024 x 600 screen after a factory reset: %s", got)
	}
}
